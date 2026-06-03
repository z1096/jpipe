package pool

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSession is a stand-in for *session.Session for pool unit tests.
type fakeSession struct {
	id       string
	closedAt int32
	cmdCount int32
}

func (f *fakeSession) Close() error    { atomic.StoreInt32(&f.closedAt, 1); return nil }
func (f *fakeSession) IsClosed() bool  { return atomic.LoadInt32(&f.closedAt) == 1 }
func (f *fakeSession) IncCmd()         { atomic.AddInt32(&f.cmdCount, 1) }
func (f *fakeSession) CmdCount() int32 { return atomic.LoadInt32(&f.cmdCount) }

// Spawner builds a fakeSession. It records every call.
type fakeSpawner struct {
	mu      sync.Mutex
	created []string
	failKey string
}

func (sp *fakeSpawner) spawn(ctx context.Context, key string) (Closer, error) {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if key == sp.failKey {
		return nil, assertErr("spawn failed")
	}
	sp.created = append(sp.created, key)
	return &fakeSession{id: key}, nil
}

type assertErr string

func (e assertErr) Error() string { return string(e) }

func TestPool_GetOrCreate_SpawnsOnce(t *testing.T) {
	sp := &fakeSpawner{}
	p := New(Config{
		MaxConcurrent: 4,
		IdleTimeout:   time.Hour,
		Spawn:         sp.spawn,
	})
	defer p.Stop()

	ctx := context.Background()
	c1, reused1, err := p.GetOrCreate(ctx, "5ejs/a")
	require.NoError(t, err)
	assert.False(t, reused1)

	c2, reused2, err := p.GetOrCreate(ctx, "5ejs/a")
	require.NoError(t, err)
	assert.True(t, reused2)
	assert.Same(t, c1, c2)
	assert.Equal(t, []string{"5ejs/a"}, sp.created)
}

func TestPool_GetOrCreate_ConcurrentSameKey(t *testing.T) {
	sp := &fakeSpawner{}
	p := New(Config{
		MaxConcurrent: 4,
		IdleTimeout:   time.Hour,
		Spawn:         sp.spawn,
	})
	defer p.Stop()

	const N = 20
	var wg sync.WaitGroup
	for i := 0; i < N; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := p.GetOrCreate(context.Background(), "shared")
			require.NoError(t, err)
		}()
	}
	wg.Wait()
	assert.Equal(t, 1, len(sp.created), "spawn should have been called exactly once")
}

func TestPool_GetOrCreate_DifferentKeys(t *testing.T) {
	sp := &fakeSpawner{}
	p := New(Config{
		MaxConcurrent: 4,
		IdleTimeout:   time.Hour,
		Spawn:         sp.spawn,
	})
	defer p.Stop()

	_, _, err := p.GetOrCreate(context.Background(), "k1")
	require.NoError(t, err)
	_, _, err = p.GetOrCreate(context.Background(), "k2")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"k1", "k2"}, sp.created)
}

func TestPool_MaxConcurrent_EvictsIdle(t *testing.T) {
	sp := &fakeSpawner{}
	p := New(Config{
		MaxConcurrent: 2,
		IdleTimeout:   time.Hour,
		Spawn:         sp.spawn,
	})
	defer p.Stop()

	c1, _, _ := p.GetOrCreate(context.Background(), "a")
	c2, _, _ := p.GetOrCreate(context.Background(), "b")
	// Pool is full. New key 'c' must evict the oldest idle (a).
	_, _, err := p.GetOrCreate(context.Background(), "c")
	require.NoError(t, err)

	assert.True(t, c1.(*fakeSession).IsClosed(), "oldest idle should be closed")
	assert.False(t, c2.(*fakeSession).IsClosed())
}

func TestPool_Close_ClosesAll(t *testing.T) {
	sp := &fakeSpawner{}
	p := New(Config{
		MaxConcurrent: 4,
		IdleTimeout:   time.Hour,
		Spawn:         sp.spawn,
	})

	c, _, _ := p.GetOrCreate(context.Background(), "x")
	p.Stop()
	assert.True(t, c.(*fakeSession).IsClosed())
}

func TestPool_DeleteByKey(t *testing.T) {
	sp := &fakeSpawner{}
	p := New(Config{
		MaxConcurrent: 4,
		IdleTimeout:   time.Hour,
		Spawn:         sp.spawn,
	})
	defer p.Stop()

	c, _, _ := p.GetOrCreate(context.Background(), "x")
	ok := p.Delete("x")
	assert.True(t, ok)
	assert.True(t, c.(*fakeSession).IsClosed())

	// Re-creating spawns fresh
	_, reused, _ := p.GetOrCreate(context.Background(), "x")
	assert.False(t, reused)
}

func TestPool_List(t *testing.T) {
	sp := &fakeSpawner{}
	p := New(Config{
		MaxConcurrent: 4,
		IdleTimeout:   time.Hour,
		Spawn:         sp.spawn,
	})
	defer p.Stop()

	_, _, _ = p.GetOrCreate(context.Background(), "k1")
	_, _, _ = p.GetOrCreate(context.Background(), "k2")
	entries := p.List()
	assert.Len(t, entries, 2)
}

func TestPool_GetOrCreate_AfterStop_Errors(t *testing.T) {
	sp := &fakeSpawner{}
	p := New(Config{
		MaxConcurrent: 4,
		IdleTimeout:   time.Hour,
		Spawn:         sp.spawn,
	})
	p.Stop()
	_, _, err := p.GetOrCreate(context.Background(), "k")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "stopped")
}

func TestPool_Stop_Idempotent(t *testing.T) {
	sp := &fakeSpawner{}
	p := New(Config{
		MaxConcurrent: 4,
		IdleTimeout:   time.Hour,
		Spawn:         sp.spawn,
	})
	p.Stop()
	p.Stop() // second call must not panic
}

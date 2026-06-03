// Package pool maintains keyed sessions to bastion-fronted assets, with
// idle eviction and a hard concurrency cap.
//
// The pool is the only thing aware of session lifetimes. The HTTP server
// asks for a session by (jumper, asset) key; if one exists and isn't dead
// the pool returns it, otherwise it spawns a new one. When the cap is
// reached the oldest idle session is evicted to make room.
package pool

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
)

// Closer is the contract pool needs from a session: a way to release it.
// The real session.Session satisfies this; tests can provide fakes.
type Closer interface {
	Close() error
}

// SpawnFn produces a new session for a key. Slow operation; only one call
// per key happens concurrently (the pool's per-key creation lock).
type SpawnFn func(ctx context.Context, key string) (Closer, error)

// Config configures pool behavior.
type Config struct {
	MaxConcurrent int
	IdleTimeout   time.Duration
	Spawn         SpawnFn
}

type entry struct {
	key        string
	sess       Closer
	createdAt  time.Time
	lastUsedAt time.Time
	cmdCount   int
}

// Pool is the keyed session store.
type Pool struct {
	cfg    Config
	mu     sync.Mutex
	items  map[string]*entry
	create map[string]*sync.Mutex // per-key creation locks

	stopped  bool
	stopOnce sync.Once
	stopCh   chan struct{}
	stopWg   sync.WaitGroup
}

// New returns a pool that immediately starts a background eviction loop.
func New(cfg Config) *Pool {
	p := &Pool{
		cfg:    cfg,
		items:  make(map[string]*entry),
		create: make(map[string]*sync.Mutex),
		stopCh: make(chan struct{}),
	}
	p.stopWg.Add(1)
	go p.evictLoop()
	return p
}

// Stop closes every live session and shuts down the background loop.
// It is idempotent: subsequent calls are no-ops.
func (p *Pool) Stop() {
	p.stopOnce.Do(func() {
		// Mark stopped first so GetOrCreate fast-paths fail immediately.
		p.mu.Lock()
		p.stopped = true
		p.mu.Unlock()

		close(p.stopCh)
		p.stopWg.Wait()

		p.mu.Lock()
		defer p.mu.Unlock()
		for k, e := range p.items {
			_ = e.sess.Close()
			delete(p.items, k)
		}
	})
}

// GetOrCreate returns the session for key, creating one if necessary.
// reused is true when an existing session was returned.
func (p *Pool) GetOrCreate(ctx context.Context, key string) (sess Closer, reused bool, err error) {
	// Fast path: existing entry under the pool lock.
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return nil, false, errors.New("pool: stopped")
	}
	if e, ok := p.items[key]; ok {
		e.lastUsedAt = time.Now()
		e.cmdCount++
		p.mu.Unlock()
		return e.sess, true, nil
	}
	// Get / create the per-key creation lock so concurrent creators serialize.
	lk, ok := p.create[key]
	if !ok {
		lk = &sync.Mutex{}
		p.create[key] = lk
	}
	p.mu.Unlock()

	// Hold the per-key creation lock.
	lk.Lock()
	defer lk.Unlock()

	// Re-check: someone may have created it while we waited for the lock.
	// Also check stopped here so a goroutine that raced past the fast path
	// does not proceed to Spawn into an already-stopped pool.
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return nil, false, errors.New("pool: stopped")
	}
	if e, ok := p.items[key]; ok {
		e.lastUsedAt = time.Now()
		e.cmdCount++
		p.mu.Unlock()
		return e.sess, true, nil
	}
	p.mu.Unlock()

	// Make room if at cap by evicting oldest idle.
	if err := p.maybeEvictForCapacity(); err != nil {
		return nil, false, err
	}

	// Spawn outside the pool lock — can be slow.
	s, err := p.cfg.Spawn(ctx, key)
	if err != nil {
		return nil, false, err
	}

	p.mu.Lock()
	now := time.Now()
	p.items[key] = &entry{
		key:        key,
		sess:       s,
		createdAt:  now,
		lastUsedAt: now,
		cmdCount:   1,
	}
	p.mu.Unlock()
	return s, false, nil
}

// Delete forcibly removes a session by key. Returns true if a session was
// removed.
func (p *Pool) Delete(key string) bool {
	p.mu.Lock()
	e, ok := p.items[key]
	if !ok {
		p.mu.Unlock()
		return false
	}
	delete(p.items, key)
	p.mu.Unlock()
	_ = e.sess.Close()
	return true
}

// Entry is a snapshot of a pool entry for diagnostics.
type Entry struct {
	Key      string
	IdleSec  int
	CmdCount int
}

// List returns a snapshot of every live entry.
func (p *Pool) List() []Entry {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	out := make([]Entry, 0, len(p.items))
	for _, e := range p.items {
		out = append(out, Entry{
			Key:      e.key,
			IdleSec:  int(now.Sub(e.lastUsedAt).Seconds()),
			CmdCount: e.cmdCount,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// maybeEvictForCapacity evicts the oldest idle entry when the pool is at cap.
// It currently always returns nil; the error return is reserved for the
// pool_exhausted error that Task 7 (HTTP layer) will introduce.
func (p *Pool) maybeEvictForCapacity() error {
	p.mu.Lock()
	if len(p.items) < p.cfg.MaxConcurrent {
		p.mu.Unlock()
		return nil
	}
	// Find the oldest by lastUsedAt and evict.
	var victim *entry
	for _, e := range p.items {
		if victim == nil || e.lastUsedAt.Before(victim.lastUsedAt) {
			victim = e
		}
	}
	if victim != nil {
		delete(p.items, victim.key)
	}
	p.mu.Unlock()
	if victim != nil {
		_ = victim.sess.Close()
	}
	return nil
}

func (p *Pool) evictLoop() {
	defer p.stopWg.Done()
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-p.stopCh:
			return
		case <-tick.C:
			p.evictIdle()
		}
	}
}

func (p *Pool) evictIdle() {
	p.mu.Lock()
	now := time.Now()
	var victims []*entry
	for k, e := range p.items {
		if now.Sub(e.lastUsedAt) > p.cfg.IdleTimeout {
			victims = append(victims, e)
			delete(p.items, k)
		}
	}
	p.mu.Unlock()
	for _, v := range victims {
		_ = v.sess.Close()
	}
}

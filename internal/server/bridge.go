package server

import (
	"context"
	"errors"
	"time"

	"jpipe/internal/pool"
	"jpipe/internal/session"
)

// SessionSpawner is the function the server uses to spawn a real session
// for a (jumper, asset) key. It is provided by the CLI/serve glue (Task 10)
// where it has access to config.
type SessionSpawner func(ctx context.Context, jumper, asset string) (*session.Session, error)

// PoolBridge wraps *pool.Pool to satisfy PoolAPI.
type PoolBridge struct {
	p     *pool.Pool
	spawn SessionSpawner
}

// NewPoolBridge wires a pool.Pool to a SessionSpawner. The Pool is created
// here so the bridge fully owns its lifecycle.
func NewPoolBridge(maxConcurrent int, idleTimeout time.Duration, spawn SessionSpawner) *PoolBridge {
	pb := &PoolBridge{spawn: spawn}
	pb.p = pool.New(pool.Config{
		MaxConcurrent: maxConcurrent,
		IdleTimeout:   idleTimeout,
		Spawn: func(ctx context.Context, key string) (pool.Closer, error) {
			jumper, asset, err := splitKey(key)
			if err != nil {
				return nil, err
			}
			s, err := spawn(ctx, jumper, asset)
			if err != nil {
				return nil, err
			}
			return s, nil
		},
	})
	return pb
}

func (pb *PoolBridge) GetOrCreateSession(ctx context.Context, key string) (Sessioner, bool, error) {
	c, reused, err := pb.p.GetOrCreate(ctx, key)
	if err != nil {
		return nil, false, err
	}
	s, ok := c.(*session.Session)
	if !ok {
		return nil, false, errors.New("pool returned unexpected session type")
	}
	return s, reused, nil
}

func (pb *PoolBridge) Delete(key string) bool { return pb.p.Delete(key) }
func (pb *PoolBridge) List() []pool.Entry      { return pb.p.List() }
func (pb *PoolBridge) Stop()                   { pb.p.Stop() }

func splitKey(key string) (jumper, asset string, err error) {
	for i := 0; i < len(key); i++ {
		if key[i] == '/' {
			if i == 0 || i == len(key)-1 {
				return "", "", errors.New("invalid key: " + key)
			}
			return key[:i], key[i+1:], nil
		}
	}
	return "", "", errors.New("invalid key (no slash): " + key)
}

// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/checkpoint
// +----------------------------------------------------------------------
package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/darkerjoe/liongo-modules/browser/workflow"
)

// MemoryCheckpointStore is a concurrency-safe in-memory CheckpointStore. It is
// useful for tests and single-process runs; applications that need resume
// across restarts must provide a durable implementation.
type MemoryCheckpointStore struct {
	mu   sync.Mutex
	data map[string]json.RawMessage
}

// NewMemoryCheckpointStore creates an empty in-memory checkpoint store.
func NewMemoryCheckpointStore() *MemoryCheckpointStore {
	return &MemoryCheckpointStore{data: make(map[string]json.RawMessage)}
}

// Load returns a copy of the stored checkpoint.
func (s *MemoryCheckpointStore) Load(ctx context.Context, key string) (json.RawMessage, bool, error) {
	if err := contextErr(ctx); err != nil {
		return nil, false, err
	}
	if key == "" {
		return nil, false, fmt.Errorf("%w: checkpoint key is required", ErrInvalidInput)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.data[key]
	if !ok {
		return nil, false, nil
	}
	return append(json.RawMessage(nil), state...), true, nil
}

// Save stores a copy of a valid JSON checkpoint.
func (s *MemoryCheckpointStore) Save(ctx context.Context, key string, state json.RawMessage) error {
	if err := contextErr(ctx); err != nil {
		return err
	}
	if key == "" {
		return fmt.Errorf("%w: checkpoint key is required", ErrInvalidInput)
	}
	if len(bytes.TrimSpace(state)) == 0 || !json.Valid(state) {
		return fmt.Errorf("%w: checkpoint state must be valid non-empty JSON", ErrInvalidInput)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[key] = append(json.RawMessage(nil), state...)
	return nil
}

// Delete removes a checkpoint.
func (s *MemoryCheckpointStore) Delete(ctx context.Context, key string) error {
	if err := contextErr(ctx); err != nil {
		return err
	}
	if key == "" {
		return fmt.Errorf("%w: checkpoint key is required", ErrInvalidInput)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, key)
	return nil
}

func contextErr(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}

type checkpointState struct {
	store workflow.CheckpointStore
	key   string

	mu     sync.Mutex
	loaded json.RawMessage
}

func newCheckpointState(store workflow.CheckpointStore, key string, loaded json.RawMessage) *checkpointState {
	return &checkpointState{
		store:  store,
		key:    key,
		loaded: append(json.RawMessage(nil), loaded...),
	}
}

func (c *checkpointState) checkpointKey() string {
	if c == nil {
		return ""
	}
	return c.key
}

func (c *checkpointState) checkpoint() json.RawMessage {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.loaded) == 0 {
		return nil
	}
	return append(json.RawMessage(nil), c.loaded...)
}

func (c *checkpointState) save(ctx context.Context, state json.RawMessage) error {
	if c == nil || c.store == nil || c.key == "" {
		return workflow.ErrCheckpointUnavailable
	}
	if err := c.store.Save(ctx, c.key, state); err != nil {
		return err
	}
	c.mu.Lock()
	c.loaded = append(json.RawMessage(nil), state...)
	c.mu.Unlock()
	return nil
}

func (c *checkpointState) delete(ctx context.Context) error {
	if c == nil || c.store == nil || c.key == "" {
		return workflow.ErrCheckpointUnavailable
	}
	if err := c.store.Delete(ctx, c.key); err != nil {
		return err
	}
	c.mu.Lock()
	c.loaded = nil
	c.mu.Unlock()
	return nil
}

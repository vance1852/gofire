package worker

import (
	"context"
	"fmt"
	"sync"
)

type HandlerRegistry struct {
	mu       sync.RWMutex
	handlers map[string]Handler
}

func NewRegistry() *HandlerRegistry { return &HandlerRegistry{handlers: map[string]Handler{}} }
func (r *HandlerRegistry) Register(kind string, handler Handler) error {
	if kind == "" || handler == nil {
		return fmt.Errorf("handler registration invalid")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.handlers[kind]; exists {
		return fmt.Errorf("handler already registered")
	}
	r.handlers[kind] = handler
	return nil
}
func (r *HandlerRegistry) Run(ctx context.Context, kind string, job repositoryJob) error { return nil }

type repositoryJob struct{ Kind string }

func (r *HandlerRegistry) Has(kind string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.handlers[kind]
	return ok
}

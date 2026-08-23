package platform

import (
	"context"
	"sync"
)

type ShutdownGroup struct {
	once  sync.Once
	hooks []func(context.Context) error
}

func (g *ShutdownGroup) Add(hook func(context.Context) error) {
	if hook != nil {
		g.hooks = append(g.hooks, hook)
	}
}
func (g *ShutdownGroup) Close(ctx context.Context) error {
	var first error
	g.once.Do(func() {
		for i := len(g.hooks) - 1; i >= 0; i-- {
			if err := g.hooks[i](ctx); err != nil && first == nil {
				first = err
			}
		}
	})
	return first
}

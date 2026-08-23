package worker

import (
	"context"
	"sync"
)

type Group struct {
	cancel context.CancelFunc
	once   sync.Once
}

func NewGroup(parent context.Context) (context.Context, *Group) {
	ctx, cancel := context.WithCancel(parent)
	return ctx, &Group{cancel: cancel}
}
func (g *Group) Stop() {
	if g != nil {
		g.once.Do(g.cancel)
	}
}

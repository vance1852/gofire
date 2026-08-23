package worker

import (
	"context"
	"sync"
	"time"
)

type Schedule struct {
	Name  string
	Every time.Duration
	Run   func(context.Context) error
}
type Scheduler struct {
	schedules []Schedule
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

func (s *Scheduler) Add(schedule Schedule) {
	if schedule.Every <= 0 || schedule.Run == nil {
		return
	}
	s.schedules = append(s.schedules, schedule)
}
func (s *Scheduler) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	for _, schedule := range s.schedules {
		item := schedule
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			ticker := time.NewTicker(item.Every)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					_ = item.Run(ctx)
				}
			}
		}()
	}
}
func (s *Scheduler) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	s.wg.Wait()
}

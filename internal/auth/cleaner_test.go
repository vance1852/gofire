package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCleanerRunOnceUsesAuthenticationCleanupBoundary(t *testing.T) {
	store := &fakeStore{cleanupResult: CleanupResult{Sessions: 3, LoginAttempts: 2}}
	cleaner := Cleaner{
		Service:   NewService(store, time.Hour),
		Interval:  time.Minute,
		Retention: 24 * time.Hour,
		BatchSize: 50,
	}
	result, err := cleaner.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result != store.cleanupResult || store.cleanupRetention != 24*time.Hour || store.cleanupLimit != 50 {
		t.Fatalf("result=%#v retention=%s limit=%d", result, store.cleanupRetention, store.cleanupLimit)
	}
}

func TestCleanerRejectsInvalidConfiguration(t *testing.T) {
	cleaner := Cleaner{}
	if !errors.Is(cleaner.Validate(), ErrInvalidConfig) {
		t.Fatalf("validation error=%v", cleaner.Validate())
	}
}

func TestCleanerStopsWithoutCleanupWhenAlreadyCanceled(t *testing.T) {
	store := &fakeStore{}
	cleaner := Cleaner{Service: NewService(store, time.Hour), Interval: time.Minute, Retention: time.Hour, BatchSize: 1}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := cleaner.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if store.cleanupLimit != 0 {
		t.Fatalf("cleanup ran after cancellation with limit=%d", store.cleanupLimit)
	}
}

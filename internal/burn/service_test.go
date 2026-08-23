package burn

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

func TestNewServiceEnforcesRecoveryLeaseBounds(t *testing.T) {
	repository := Repository{DB: &sql.DB{}}
	service, err := NewService(repository, 0)
	if err != nil {
		t.Fatal(err)
	}
	if service.leaseTTL != DefaultRecoveryLeaseTTL {
		t.Fatalf("default lease TTL=%s", service.leaseTTL)
	}
	for _, leaseTTL := range []time.Duration{time.Millisecond, MaxRecoveryLeaseTTL + time.Second} {
		if _, err = NewService(repository, leaseTTL); err == nil {
			t.Fatalf("accepted lease TTL %s", leaseTTL)
		}
	}
}

func TestServiceStopsBeforePersistenceOnCancellation(t *testing.T) {
	service, err := NewService(Repository{DB: &sql.DB{}}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	actor := Actor{UserID: 7, PlantID: 4, Role: ActorOperator}
	if _, err = service.Complete(ctx, actor, 1, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("completion error=%v", err)
	}
	if _, _, err = service.Abort(ctx, actor, 1, 1, "shutdown"); !errors.Is(err, context.Canceled) {
		t.Fatalf("abort error=%v", err)
	}
}

func TestServiceRejectsUntrustedActorClaims(t *testing.T) {
	service, err := NewService(Repository{DB: &sql.DB{}}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	actors := []Actor{
		{PlantID: 1, Role: ActorOperator},
		{UserID: 1, Role: ActorOperator},
		{UserID: 1, PlantID: 1, Role: "maintenance"},
	}
	for _, actor := range actors {
		if _, err = service.RaiseAlarm(context.Background(), actor, 1, "PRESSURE", Critical, "pressure is high"); !errors.Is(err, ErrActorForbidden) {
			t.Fatalf("actor=%#v error=%v", actor, err)
		}
	}
}

func TestServiceRoutesTerminalTransitionsThroughLifecycleCommands(t *testing.T) {
	service, err := NewService(Repository{DB: &sql.DB{}}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	actor := Actor{UserID: 7, PlantID: 4, Role: ActorOperator}
	for _, status := range []Status{Completed, Aborted} {
		if _, err = service.Move(context.Background(), actor, 1, 1, status); !errors.Is(err, ErrLifecycleCommandRequired) {
			t.Fatalf("terminal transition %s error=%v", status, err)
		}
	}
}

func TestRecoveryTokensAreOpaqueAndDigested(t *testing.T) {
	first, firstDigest, err := newRecoveryToken()
	if err != nil {
		t.Fatal(err)
	}
	second, secondDigest, err := newRecoveryToken()
	if err != nil {
		t.Fatal(err)
	}
	if first == "" || second == "" || first == second {
		t.Fatalf("tokens first=%q second=%q", first, second)
	}
	if string(firstDigest) == first || string(secondDigest) == second {
		t.Fatal("plaintext token was used as its persistence value")
	}
	calculated, err := recoveryTokenDigest(first)
	if err != nil {
		t.Fatal(err)
	}
	if !sameDigest(firstDigest, calculated) || sameDigest(firstDigest, secondDigest) {
		t.Fatal("token digest comparison is inconsistent")
	}
}

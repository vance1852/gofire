package intake

import (
	"context"
	"errors"
	"testing"
	"time"
)

type capacityRepositoryStub struct {
	openActor       Actor
	openWindowInput OpenCapacityWindowInput
	scheduleActor   Actor
	scheduleInput   ScheduleCapacityInput
	cancelActor     Actor
	cancelInput     CancelCapacityInput
	scheduleResult  CapacityReservation
	scheduleReplay  bool
	scheduleErr     error
	calls           int
}

func (r *capacityRepositoryStub) OpenWindow(_ context.Context, actor Actor, in OpenCapacityWindowInput) (CapacityWindow, error) {
	r.openActor = actor
	r.openWindowInput = in
	r.calls++
	return CapacityWindow{ID: 1, PlantID: actor.PlantID, CapacityGrams: in.CapacityGrams}, nil
}

func (r *capacityRepositoryStub) Schedule(_ context.Context, actor Actor, in ScheduleCapacityInput) (CapacityReservation, bool, error) {
	r.scheduleActor = actor
	r.scheduleInput = in
	r.calls++
	return r.scheduleResult, r.scheduleReplay, r.scheduleErr
}

func (r *capacityRepositoryStub) Cancel(_ context.Context, actor Actor, in CancelCapacityInput) (CapacityReservation, bool, error) {
	r.cancelActor = actor
	r.cancelInput = in
	r.calls++
	return CapacityReservation{ID: in.ReservationID, PlantID: actor.PlantID, Status: CapacityCancelled}, false, nil
}

func (r *capacityRepositoryStub) Reservation(_ context.Context, actor Actor, id int64) (CapacityReservation, error) {
	r.calls++
	return CapacityReservation{ID: id, PlantID: actor.PlantID}, nil
}

func (r *capacityRepositoryStub) Window(_ context.Context, actor Actor, id int64) (CapacityWindow, error) {
	r.calls++
	return CapacityWindow{ID: id, PlantID: actor.PlantID}, nil
}

func TestCapacityServiceNormalizesScheduleAndPreservesErrorChain(t *testing.T) {
	repository := &capacityRepositoryStub{scheduleErr: ErrCapacityExceeded}
	service := CapacityService{Repository: repository}
	actor := Actor{UserID: 3, PlantID: 7, Role: CapacityRoleOperator}
	_, err := service.Schedule(context.Background(), actor, ScheduleCapacityInput{
		RequestID:   " request-42 ",
		WindowID:    1,
		ContractID:  2,
		RequestKey:  " request-1 ",
		ExternalRef: " truck-42 ",
		Grams:       12_125,
	})
	if !errors.Is(err, ErrCapacityExceeded) {
		t.Fatalf("error=%v", err)
	}
	if repository.scheduleActor != actor {
		t.Fatalf("actor=%#v", repository.scheduleActor)
	}
	if repository.scheduleInput.RequestID != "request-42" || repository.scheduleInput.RequestKey != "request-1" || repository.scheduleInput.ExternalRef != "truck-42" {
		t.Fatalf("input was not normalized: %#v", repository.scheduleInput)
	}
}

func TestCapacityServiceRejectsInvalidGramsBeforeRepository(t *testing.T) {
	repository := &capacityRepositoryStub{}
	service := CapacityService{Repository: repository}
	_, err := service.Schedule(context.Background(), Actor{UserID: 3, PlantID: 7, Role: CapacityRoleOperator}, ScheduleCapacityInput{
		RequestID: "request-42", WindowID: 1, ContractID: 2, RequestKey: "request-1", ExternalRef: "truck-42", Grams: 0,
	})
	if !errors.Is(err, ErrCapacityInvalidInput) {
		t.Fatalf("error=%v", err)
	}
	if repository.calls != 0 {
		t.Fatalf("repository calls=%d", repository.calls)
	}
}

func TestCapacityServiceRestrictsWindowManagementRole(t *testing.T) {
	repository := &capacityRepositoryStub{}
	service := CapacityService{Repository: repository}
	now := time.Now().UTC()
	_, err := service.OpenWindow(context.Background(), Actor{UserID: 3, PlantID: 7, Role: CapacityRoleOperator}, OpenCapacityWindowInput{
		RequestID: "window-1", StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour), CapacityGrams: 1000,
	})
	if !errors.Is(err, ErrCapacityActorNotEligible) {
		t.Fatalf("error=%v", err)
	}
	if repository.calls != 0 {
		t.Fatalf("repository calls=%d", repository.calls)
	}
}

func TestCapacityServiceHonorsCancelledContext(t *testing.T) {
	repository := &capacityRepositoryStub{}
	service := CapacityService{Repository: repository}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := service.Cancel(ctx, Actor{UserID: 2, PlantID: 7, Role: CapacityRoleOperator}, CancelCapacityInput{
		RequestID: "cancel-request", ReservationID: 1, ExpectedVersion: 1, RequestKey: "cancel-1",
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v", err)
	}
	if repository.calls != 0 {
		t.Fatalf("repository calls=%d", repository.calls)
	}
}

func TestCapacityServiceReturnsReplayFlag(t *testing.T) {
	repository := &capacityRepositoryStub{
		scheduleResult: CapacityReservation{ID: 44, Status: CapacityReserved},
		scheduleReplay: true,
	}
	service := CapacityService{Repository: repository}
	result, err := service.Schedule(context.Background(), Actor{UserID: 3, PlantID: 7, Role: CapacityRoleOperator}, ScheduleCapacityInput{
		RequestID: "request-42", WindowID: 1, ContractID: 2, RequestKey: "request-1", ExternalRef: "truck-42", Grams: 10_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Replayed || result.Reservation.ID != 44 {
		t.Fatalf("result=%#v", result)
	}
}

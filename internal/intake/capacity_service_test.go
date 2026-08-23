package intake

import (
	"context"
	"errors"
	"testing"
	"time"
)

type capacityRepositoryStub struct {
	openWindowInput OpenCapacityWindowInput
	scheduleInput   ScheduleCapacityInput
	cancelInput     CancelCapacityInput
	scheduleResult  CapacityReservation
	scheduleReplay  bool
	scheduleErr     error
	calls           int
}

func (r *capacityRepositoryStub) OpenWindow(_ context.Context, in OpenCapacityWindowInput, _ time.Time) (CapacityWindow, error) {
	r.openWindowInput = in
	r.calls++
	return CapacityWindow{ID: 1, CapacityKG: in.CapacityKG}, nil
}

func (r *capacityRepositoryStub) Schedule(_ context.Context, in ScheduleCapacityInput, _ time.Time) (CapacityReservation, bool, error) {
	r.scheduleInput = in
	r.calls++
	return r.scheduleResult, r.scheduleReplay, r.scheduleErr
}

func (r *capacityRepositoryStub) Cancel(_ context.Context, in CancelCapacityInput, _ time.Time) (CapacityReservation, bool, error) {
	r.cancelInput = in
	r.calls++
	return CapacityReservation{ID: in.ReservationID, Status: CapacityCancelled}, false, nil
}

func (r *capacityRepositoryStub) Reservation(_ context.Context, id int64) (CapacityReservation, error) {
	r.calls++
	return CapacityReservation{ID: id}, nil
}

func (r *capacityRepositoryStub) Window(_ context.Context, id int64) (CapacityWindow, error) {
	r.calls++
	return CapacityWindow{ID: id}, nil
}

func TestCapacityServiceNormalizesScheduleAndPreservesErrorChain(t *testing.T) {
	repository := &capacityRepositoryStub{scheduleErr: ErrCapacityExceeded}
	service := CapacityService{Repository: repository, Clock: func() time.Time { return time.Unix(100, 0) }}
	_, err := service.Schedule(context.Background(), ScheduleCapacityInput{
		WindowID:    1,
		ContractID:  2,
		OwnerID:     3,
		RequestKey:  " request-1 ",
		ExternalRef: " truck-42 ",
		Kilograms:   12.125,
	})
	if !errors.Is(err, ErrCapacityExceeded) {
		t.Fatalf("error=%v", err)
	}
	if repository.scheduleInput.RequestKey != "request-1" || repository.scheduleInput.ExternalRef != "truck-42" {
		t.Fatalf("input was not normalized: %#v", repository.scheduleInput)
	}
}

func TestCapacityServiceRejectsInvalidPrecisionBeforeRepository(t *testing.T) {
	repository := &capacityRepositoryStub{}
	service := CapacityService{Repository: repository}
	_, err := service.Schedule(context.Background(), ScheduleCapacityInput{
		WindowID: 1, ContractID: 2, OwnerID: 3, RequestKey: "request-1", ExternalRef: "truck-42", Kilograms: 1.0009,
	})
	if !errors.Is(err, ErrCapacityInvalidInput) {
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
	_, err := service.Cancel(ctx, CancelCapacityInput{ReservationID: 1, OwnerID: 2, ExpectedVersion: 1, RequestKey: "cancel-1"})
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
	result, err := service.Schedule(context.Background(), ScheduleCapacityInput{
		WindowID: 1, ContractID: 2, OwnerID: 3, RequestKey: "request-1", ExternalRef: "truck-42", Kilograms: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Replayed || result.Reservation.ID != 44 {
		t.Fatalf("result=%#v", result)
	}
}

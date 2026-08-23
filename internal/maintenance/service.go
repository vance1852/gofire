package maintenance

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

type Service struct {
	Repository Repository
}

func NewService(repository Repository) (*Service, error) {
	if repository.DB == nil {
		return nil, ErrRepositoryUnavailable
	}
	return &Service{Repository: repository}, nil
}

func (s *Service) RegisterAsset(ctx context.Context, actor Actor, code, description, requestID string) (Asset, error) {
	if err := s.ready(ctx, actor); err != nil {
		return Asset{}, err
	}
	code = strings.TrimSpace(code)
	description = strings.TrimSpace(description)
	if len(code) < 1 || len(code) > 96 || len(description) > 500 {
		return Asset{}, fmt.Errorf("%w: asset code or description is invalid", ErrInvalidInput)
	}
	requestID, err := normalizeRequestID(requestID)
	if err != nil {
		return Asset{}, err
	}
	asset, err := s.Repository.RegisterAsset(ctx, actor, code, description, requestID)
	if err != nil {
		return Asset{}, fmt.Errorf("register maintenance asset: %w", err)
	}
	return asset, nil
}

func (s *Service) ConfigureTechnician(ctx context.Context, actor Actor, technicianID int64, active bool, maxActive int, requestID string) error {
	if err := s.ready(ctx, actor); err != nil {
		return err
	}
	if technicianID <= 0 || maxActive < 1 || maxActive > 20 {
		return fmt.Errorf("%w: technician configuration is invalid", ErrInvalidInput)
	}
	requestID, err := normalizeRequestID(requestID)
	if err != nil {
		return err
	}
	if err := s.Repository.ConfigureTechnician(ctx, actor, technicianID, active, maxActive, requestID); err != nil {
		return fmt.Errorf("configure maintenance technician: %w", err)
	}
	return nil
}

func (s *Service) SetPartStock(ctx context.Context, actor Actor, partCode string, onHand, expectedVersion int64, requestID string) error {
	if err := s.ready(ctx, actor); err != nil {
		return err
	}
	partCode = strings.TrimSpace(partCode)
	if len(partCode) < 1 || len(partCode) > 64 || onHand < 0 || expectedVersion < 0 {
		return fmt.Errorf("%w: part stock input is invalid", ErrInvalidInput)
	}
	requestID, err := normalizeRequestID(requestID)
	if err != nil {
		return err
	}
	if err := s.Repository.SetPartStock(ctx, actor, partCode, onHand, expectedVersion, requestID); err != nil {
		return fmt.Errorf("set maintenance part stock: %w", err)
	}
	return nil
}

func (s *Service) Create(ctx context.Context, actor Actor, input CreateWorkOrderInput) (WorkOrder, error) {
	if err := s.ready(ctx, actor); err != nil {
		return WorkOrder{}, err
	}
	normalized, err := normalizeCreateInput(input)
	if err != nil {
		return WorkOrder{}, err
	}
	order, err := s.Repository.Create(ctx, actor, normalized)
	if err != nil {
		return WorkOrder{}, fmt.Errorf("create maintenance work order: %w", err)
	}
	return order, nil
}

func (s *Service) Assign(ctx context.Context, actor Actor, input AssignWorkOrderInput) (WorkOrder, error) {
	if err := s.ready(ctx, actor); err != nil {
		return WorkOrder{}, err
	}
	if input.WorkOrderID <= 0 || input.ExpectedVersion <= 0 || input.TechnicianID <= 0 {
		return WorkOrder{}, fmt.Errorf("%w: assignment identifiers are invalid", ErrInvalidInput)
	}
	requestID, err := normalizeRequestID(input.RequestID)
	if err != nil {
		return WorkOrder{}, err
	}
	input.RequestID = requestID
	order, err := s.Repository.Assign(ctx, actor, input)
	if err != nil {
		return WorkOrder{}, fmt.Errorf("assign maintenance work order: %w", err)
	}
	return order, nil
}

func (s *Service) Start(ctx context.Context, actor Actor, input MoveWorkOrderInput) (WorkOrder, error) {
	return s.move(ctx, actor, input, "start", s.Repository.Start)
}

func (s *Service) Block(ctx context.Context, actor Actor, input MoveWorkOrderInput) (WorkOrder, error) {
	input.Reason = strings.TrimSpace(input.Reason)
	if len(input.Reason) < 1 || len(input.Reason) > 500 {
		return WorkOrder{}, fmt.Errorf("%w: blocking reason is required", ErrInvalidInput)
	}
	return s.move(ctx, actor, input, "block", s.Repository.Block)
}

func (s *Service) Resume(ctx context.Context, actor Actor, input MoveWorkOrderInput) (WorkOrder, error) {
	return s.move(ctx, actor, input, "resume", s.Repository.Resume)
}

func (s *Service) Complete(ctx context.Context, actor Actor, input MoveWorkOrderInput) (WorkOrder, error) {
	return s.move(ctx, actor, input, "complete", s.Repository.Complete)
}

func (s *Service) Cancel(ctx context.Context, actor Actor, input MoveWorkOrderInput) (WorkOrder, error) {
	input.Reason = strings.TrimSpace(input.Reason)
	if len(input.Reason) < 1 || len(input.Reason) > 500 {
		return WorkOrder{}, fmt.Errorf("%w: cancellation reason is required", ErrInvalidInput)
	}
	return s.move(ctx, actor, input, "cancel", s.Repository.Cancel)
}

func (s *Service) RecordCheck(ctx context.Context, actor Actor, input RecordCheckInput) (WorkOrder, error) {
	if err := s.ready(ctx, actor); err != nil {
		return WorkOrder{}, err
	}
	input.CheckKey = strings.TrimSpace(input.CheckKey)
	input.Finding = strings.TrimSpace(input.Finding)
	if input.WorkOrderID <= 0 || input.ExpectedVersion <= 0 || len(input.CheckKey) < 1 || len(input.CheckKey) > 64 {
		return WorkOrder{}, fmt.Errorf("%w: inspection input is invalid", ErrInvalidInput)
	}
	if !input.Passed && input.Finding == "" {
		return WorkOrder{}, fmt.Errorf("%w: a failed check requires a finding", ErrInvalidInput)
	}
	requestID, err := normalizeRequestID(input.RequestID)
	if err != nil {
		return WorkOrder{}, err
	}
	input.RequestID = requestID
	order, err := s.Repository.RecordCheck(ctx, actor, input)
	if err != nil {
		return WorkOrder{}, fmt.Errorf("record maintenance check: %w", err)
	}
	return order, nil
}

func (s *Service) WorkOrder(ctx context.Context, actor Actor, id int64) (WorkOrder, error) {
	if err := s.ready(ctx, actor); err != nil {
		return WorkOrder{}, err
	}
	if id <= 0 {
		return WorkOrder{}, fmt.Errorf("%w: work order is required", ErrInvalidInput)
	}
	order, err := s.Repository.WorkOrder(ctx, actor, id)
	if err != nil {
		return WorkOrder{}, fmt.Errorf("load maintenance work order: %w", err)
	}
	return order, nil
}

func (s *Service) Events(ctx context.Context, actor Actor, id int64) ([]Event, error) {
	if err := s.ready(ctx, actor); err != nil {
		return nil, err
	}
	if id <= 0 {
		return nil, fmt.Errorf("%w: work order is required", ErrInvalidInput)
	}
	events, err := s.Repository.Events(ctx, actor, id)
	if err != nil {
		return nil, fmt.Errorf("load maintenance events: %w", err)
	}
	return events, nil
}

type moveRepositoryFn func(context.Context, Actor, MoveWorkOrderInput) (WorkOrder, error)

func (s *Service) move(ctx context.Context, actor Actor, input MoveWorkOrderInput, action string, move moveRepositoryFn) (WorkOrder, error) {
	if err := s.ready(ctx, actor); err != nil {
		return WorkOrder{}, err
	}
	if input.WorkOrderID <= 0 || input.ExpectedVersion <= 0 {
		return WorkOrder{}, fmt.Errorf("%w: transition identifiers are invalid", ErrInvalidInput)
	}
	requestID, err := normalizeRequestID(input.RequestID)
	if err != nil {
		return WorkOrder{}, err
	}
	input.RequestID = requestID
	order, err := move(ctx, actor, input)
	if err != nil {
		return WorkOrder{}, fmt.Errorf("%s maintenance work order: %w", action, err)
	}
	return order, nil
}

func (s *Service) ready(ctx context.Context, actor Actor) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil || s.Repository.DB == nil {
		return ErrRepositoryUnavailable
	}
	return actor.validate()
}

func normalizeCreateInput(input CreateWorkOrderInput) (CreateWorkOrderInput, error) {
	input.AssetCode = strings.TrimSpace(input.AssetCode)
	if len(input.AssetCode) < 1 || len(input.AssetCode) > 96 || !validPriority(input.Priority) {
		return CreateWorkOrderInput{}, fmt.Errorf("%w: work order asset or priority is invalid", ErrInvalidInput)
	}
	requestID, err := normalizeRequestID(input.RequestID)
	if err != nil {
		return CreateWorkOrderInput{}, err
	}
	input.RequestID = requestID
	if len(input.Checks) == 0 || len(input.Checks) > 50 || len(input.Parts) > 100 {
		return CreateWorkOrderInput{}, fmt.Errorf("%w: work order requires 1 to 50 checks and at most 100 parts", ErrInvalidInput)
	}
	checks := make(map[string]CheckRequirement, len(input.Checks))
	for _, check := range input.Checks {
		check.Key = strings.TrimSpace(check.Key)
		if len(check.Key) < 1 || len(check.Key) > 64 {
			return CreateWorkOrderInput{}, fmt.Errorf("%w: check key is invalid", ErrInvalidInput)
		}
		if _, exists := checks[check.Key]; exists {
			return CreateWorkOrderInput{}, fmt.Errorf("%w: duplicate check %q", ErrInvalidInput, check.Key)
		}
		checks[check.Key] = check
	}
	input.Checks = input.Checks[:0]
	for _, check := range checks {
		input.Checks = append(input.Checks, check)
	}
	sort.Slice(input.Checks, func(i, j int) bool { return input.Checks[i].Key < input.Checks[j].Key })

	parts := make(map[string]PartRequirement, len(input.Parts))
	for _, part := range input.Parts {
		part.Code = strings.TrimSpace(part.Code)
		if len(part.Code) < 1 || len(part.Code) > 64 || part.Quantity <= 0 {
			return CreateWorkOrderInput{}, fmt.Errorf("%w: part requirement is invalid", ErrInvalidInput)
		}
		if _, exists := parts[part.Code]; exists {
			return CreateWorkOrderInput{}, fmt.Errorf("%w: duplicate part %q", ErrInvalidInput, part.Code)
		}
		parts[part.Code] = part
	}
	input.Parts = input.Parts[:0]
	for _, part := range parts {
		input.Parts = append(input.Parts, part)
	}
	sort.Slice(input.Parts, func(i, j int) bool { return input.Parts[i].Code < input.Parts[j].Code })
	return input, nil
}

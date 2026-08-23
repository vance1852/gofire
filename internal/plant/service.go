package plant

import (
	"context"
	"fmt"
)

type Service struct{ Repository Repository }

func (s Service) Register(ctx context.Context, code, name, zone string) (Plant, error) {
	if err := ctx.Err(); err != nil {
		return Plant{}, err
	}
	if err := ValidateCode(code); err != nil {
		return Plant{}, err
	}
	if err := ValidateTimezone(zone); err != nil {
		return Plant{}, err
	}
	return s.Repository.Create(ctx, code, name, zone)
}
func (s Service) Require(ctx context.Context, id int64) (Plant, error) {
	if id <= 0 {
		return Plant{}, fmt.Errorf("plant id is required")
	}
	return s.Repository.Get(ctx, id)
}

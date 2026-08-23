package plant

import (
	"context"
	"testing"
)

type fakePlantRepo struct{}

func (fakePlantRepo) Create(context.Context, string, string, string) (Plant, error) {
	return Plant{ID: 1}, nil
}
func (fakePlantRepo) Get(context.Context, int64) (Plant, error) { return Plant{ID: 1}, nil }
func TestPlantService(t *testing.T) {
	s := Service{Repository: Repository{}}
	_ = s
	var _ = fakePlantRepo{}
}

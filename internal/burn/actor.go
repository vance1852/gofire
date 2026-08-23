package burn

import "fmt"

type ActorRole string

const (
	ActorOperator ActorRole = "operator"
	ActorAdmin    ActorRole = "admin"
)

type Actor struct {
	UserID  int64
	PlantID int64
	Role    ActorRole
}

func (a Actor) validate() error {
	if a.UserID <= 0 || a.PlantID <= 0 {
		return fmt.Errorf("burn actor identity is incomplete: %w", ErrActorForbidden)
	}
	if a.Role != ActorOperator && a.Role != ActorAdmin {
		return fmt.Errorf("burn actor role %q cannot operate a furnace: %w", a.Role, ErrActorForbidden)
	}
	return nil
}

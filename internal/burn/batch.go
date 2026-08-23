package burn

import (
	"database/sql"
	"time"
)

type Event struct {
	Type    string
	Payload []byte
	At      time.Time
	ActorID int64
}
type Repository struct{ DB *sql.DB }

package compliance

import (
	"fmt"
	"time"
)

type ArchiveEntry struct {
	Key       string
	CreatedAt time.Time
	Size      int64
	Checksum  string
}

func ValidateArchiveEntry(e ArchiveEntry) error {
	if e.Key == "" || e.CreatedAt.IsZero() || e.Size < 0 || e.Checksum == "" {
		return fmt.Errorf("archive entry incomplete")
	}
	return nil
}
func ArchiveReady(entries []ArchiveEntry, now time.Time, retention time.Duration) bool {
	for _, e := range entries {
		if !now.After(e.CreatedAt.Add(retention)) {
			return false
		}
	}
	return true
}
func SortArchive(entries []ArchiveEntry) []ArchiveEntry {
	out := append([]ArchiveEntry(nil), entries...)
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].CreatedAt.Before(out[i].CreatedAt) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

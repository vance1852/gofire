package compliance

import (
	"github.com/vance1852/gofire/internal/emission"
	"testing"
	"time"
)

func TestReportRejectsInvalid(t *testing.T) {
	now := time.Now()
	if _, err := BuildReport("", Window{}, nil, nil, now); err == nil {
		t.Fatal("invalid report accepted")
	}
	if _, err := BuildReport("P", Window{Start: now, End: now.Add(time.Hour)}, nil, []emission.Incident{{Pollutant: "NOx", Count: 1}}, now); err != nil {
		t.Fatal(err)
	}
}
func TestArchive(t *testing.T) {
	now := time.Now()
	entry := ArchiveEntry{Key: "x", CreatedAt: now.Add(-time.Hour), Size: 1, Checksum: "c"}
	if ValidateArchiveEntry(entry) != nil || !ArchiveReady([]ArchiveEntry{entry}, now, 30*time.Minute) {
		t.Fatal("archive check failed")
	}
	if ValidateArchiveEntry(ArchiveEntry{}) == nil {
		t.Fatal("empty archive accepted")
	}
}

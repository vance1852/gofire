package compliance

import (
	"github.com/vance1852/gofire/internal/emission"
	"strings"
	"testing"
	"time"
)

func TestReportBuilder(t *testing.T) {
	now := time.Now()
	period := Window{Start: now, End: now.Add(24 * time.Hour)}
	r, err := BuildReport("P", period, []Metric{{Name: "NOx", Value: 1, Target: 2, Unit: "x", At: now}}, []emission.Incident{{Pollutant: "NOx", Peak: 3, Count: 1}}, now)
	if err != nil || r.Status != "attention" {
		t.Fatalf("%#v %v", r, err)
	}
	if !strings.Contains(RenderReport(r), "Plant P") || ReportFilename(r) == "" {
		t.Fatal("render failed")
	}
	data, err := EncodeReport(r)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeReport(data)
	if err != nil || decoded.PlantCode != "P" {
		t.Fatalf("%#v %v", decoded, err)
	}
}

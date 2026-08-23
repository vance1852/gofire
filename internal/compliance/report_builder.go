package compliance

import (
	"fmt"
	"github.com/vance1852/gofire/internal/emission"
	"sort"
	"strings"
	"time"
)

type ReportSection struct {
	Title string
	Rows  []string
}
type ComplianceReport struct {
	PlantCode   string
	Period      Window
	Status      string
	Sections    []ReportSection
	GeneratedAt time.Time
}

func BuildReport(plant string, period Window, metrics []Metric, incidents []emission.Incident, now time.Time) (ComplianceReport, error) {
	if plant == "" || !period.Valid() {
		return ComplianceReport{}, fmt.Errorf("report identity invalid")
	}
	if now.IsZero() {
		return ComplianceReport{}, fmt.Errorf("report time required")
	}
	status := "compliant"
	if len(incidents) > 0 {
		status = "attention"
	}
	sections := []ReportSection{{Title: "Emission metrics", Rows: metricRows(metrics)}, {Title: "Exceedance incidents", Rows: incidentRows(incidents)}}
	return ComplianceReport{PlantCode: plant, Period: period, Status: status, Sections: sections, GeneratedAt: now}, nil
}
func metricRows(metrics []Metric) []string {
	ordered := Rank(metrics)
	rows := make([]string, 0, len(ordered))
	for _, m := range ordered {
		rows = append(rows, fmt.Sprintf("%s %.3f/% .3f %s", m.Name, m.Value, m.Target, m.Unit))
	}
	return rows
}
func incidentRows(incidents []emission.Incident) []string {
	ordered := append([]emission.Incident(nil), incidents...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Pollutant < ordered[j].Pollutant })
	rows := make([]string, 0, len(ordered))
	for _, i := range ordered {
		rows = append(rows, fmt.Sprintf("%s peak %.3f count %d", i.Pollutant, i.Peak, i.Count))
	}
	return rows
}
func RenderReport(r ComplianceReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Plant %s\n", r.PlantCode)
	fmt.Fprintf(&b, "Status: %s\n", r.Status)
	for _, section := range r.Sections {
		fmt.Fprintf(&b, "[%s]\n", section.Title)
		for _, row := range section.Rows {
			fmt.Fprintf(&b, "- %s\n", row)
		}
	}
	return b.String()
}
func ReportFilename(r ComplianceReport) string {
	return fmt.Sprintf("%s-%s-%s.txt", r.PlantCode, r.Period.Start.Format("20060102"), r.Period.End.Add(-time.Second).Format("20060102"))
}

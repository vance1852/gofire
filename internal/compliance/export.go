package compliance

import (
	"encoding/json"
	"fmt"
)

type ExportEnvelope struct {
	Schema string           `json:"schema"`
	Report ComplianceReport `json:"report"`
}

func EncodeReport(r ComplianceReport) ([]byte, error) {
	return json.Marshal(ExportEnvelope{Schema: "gofire.compliance.v1", Report: r})
}
func DecodeReport(data []byte) (ComplianceReport, error) {
	var envelope ExportEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ComplianceReport{}, err
	}
	if envelope.Schema != "gofire.compliance.v1" {
		return ComplianceReport{}, fmt.Errorf("unsupported report schema")
	}
	return envelope.Report, nil
}

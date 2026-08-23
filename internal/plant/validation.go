package plant

import (
	"fmt"
	"strings"
)

func ValidateCode(code string) error {
	code = strings.TrimSpace(code)
	if len(code) < 2 || len(code) > 32 {
		return fmt.Errorf("plant code length is invalid")
	}
	for _, r := range code {
		if !((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-') {
			return fmt.Errorf("plant code contains invalid character")
		}
	}
	return nil
}
func ValidateTimezone(zone string) error {
	if strings.TrimSpace(zone) == "" {
		return fmt.Errorf("timezone is required")
	}
	return nil
}

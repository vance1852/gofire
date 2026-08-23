package audit

import "fmt"

type Summary struct{ Total, Success, Failure int }

func (s Summary) Validate() error {
	if s.Total < 0 || s.Success < 0 || s.Failure < 0 || s.Success+s.Failure > s.Total {
		return fmt.Errorf("audit summary invalid")
	}
	return nil
}
func (s Summary) SuccessRate() float64 {
	if s.Total == 0 {
		return 1
	}
	return float64(s.Success) / float64(s.Total)
}

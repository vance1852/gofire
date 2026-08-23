package maintenance

import "fmt"

type Risk struct{ Probability, Impact int }

func (r Risk) Validate() error {
	if r.Probability < 1 || r.Probability > 5 || r.Impact < 1 || r.Impact > 5 {
		return fmt.Errorf("risk outside range")
	}
	return nil
}
func (r Risk) Score() int { return r.Probability * r.Impact }
func (r Risk) Level() string {
	score := r.Score()
	if score >= 15 {
		return "high"
	}
	if score >= 8 {
		return "medium"
	}
	return "low"
}

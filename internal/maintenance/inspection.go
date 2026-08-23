package maintenance

import "fmt"

type Inspection struct {
	Asset, Inspector string
	Passed           bool
	Findings         []string
}

func (i Inspection) Validate() error {
	if i.Asset == "" || i.Inspector == "" {
		return fmt.Errorf("inspection incomplete")
	}
	return nil
}
func (i Inspection) RequiresWork() bool { return !i.Passed || len(i.Findings) > 0 }
func (i Inspection) FindingCount() int  { return len(i.Findings) }

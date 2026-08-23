package ash

import "fmt"

type Label struct {
	LotID          int64
	Code, IssuedBy string
}

func (l Label) Validate() error {
	if l.LotID <= 0 || l.Code == "" || l.IssuedBy == "" {
		return fmt.Errorf("label invalid")
	}
	return nil
}
func (l Label) Text() string { return fmt.Sprintf("ASH-%d-%s", l.LotID, l.Code) }

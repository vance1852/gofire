package dispatch

import "fmt"

type Document struct {
	Number, Kind string
	Signed       bool
	Hash         string
}

func (d Document) Validate() error {
	if d.Number == "" || d.Kind == "" || d.Hash == "" {
		return fmt.Errorf("document incomplete")
	}
	return nil
}
func (d Document) Ready() bool { return d.Validate() == nil && d.Signed }
func Sign(d Document) Document { d.Signed = true; return d }

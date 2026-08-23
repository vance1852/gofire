package repository

import "fmt"

type Versioned struct{ Version int64 }

func (v Versioned) Validate() error {
	if v.Version < 1 {
		return fmt.Errorf("version invalid")
	}
	return nil
}
func (v Versioned) Next() Versioned   { v.Version++; return v }
func SameVersion(a, b Versioned) bool { return a.Version == b.Version }

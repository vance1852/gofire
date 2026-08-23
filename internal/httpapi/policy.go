package httpapi

import "fmt"

type APIPolicy struct {
	MaxBody, MaxPage int64
	RequireRequestID bool
}

func (p APIPolicy) Validate() error {
	if p.MaxBody < 1 || p.MaxPage < 1 {
		return fmt.Errorf("api policy invalid")
	}
	return nil
}
func (p APIPolicy) AcceptsBody(size int64) bool { return p.Validate() == nil && size <= p.MaxBody }
func (p APIPolicy) PageSize(size int64) int64 {
	if size < 1 {
		return 1
	}
	if size > p.MaxPage {
		return p.MaxPage
	}
	return size
}

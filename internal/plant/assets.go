package plant

import "fmt"

type Asset struct {
	Code, Name, Category string
	Active               bool
}

func (a Asset) Validate() error {
	if a.Code == "" || a.Name == "" || a.Category == "" {
		return fmt.Errorf("asset fields incomplete")
	}
	return nil
}
func IndexAssets(assets []Asset) map[string]Asset {
	out := map[string]Asset{}
	for _, a := range assets {
		out[a.Code] = a
	}
	return out
}
func ActiveAssets(assets []Asset) []Asset {
	out := make([]Asset, 0)
	for _, a := range assets {
		if a.Active {
			out = append(out, a)
		}
	}
	return out
}

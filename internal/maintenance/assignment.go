package maintenance

import "fmt"

type Technician struct {
	ID      int64
	Name    string
	Skills  map[string]bool
	Active  bool
	Current int
}

func (t Technician) CanTake(asset string) bool { return t.Active && t.Skills[asset] && t.Current < 3 }
func AssignTechnician(techs []Technician, asset string) (Technician, error) {
	for i := range techs {
		if techs[i].CanTake(asset) {
			techs[i].Current++
			return techs[i], nil
		}
	}
	return Technician{}, fmt.Errorf("no technician available")
}
func ReleaseTechnician(t Technician) Technician {
	if t.Current > 0 {
		t.Current--
	}
	return t
}
func SkillCoverage(techs []Technician, assets []string) bool {
	for _, asset := range assets {
		found := false
		for _, t := range techs {
			if t.CanTake(asset) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

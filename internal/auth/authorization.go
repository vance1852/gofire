package auth

import "fmt"

type Permission string

const (
	PermissionIntake      Permission = "intake:write"
	PermissionBurn        Permission = "burn:operate"
	PermissionEmission    Permission = "emission:write"
	PermissionAsh         Permission = "ash:release"
	PermissionMaintenance Permission = "maintenance:write"
	PermissionReport      Permission = "report:read"
)

var rolePermissions = map[Role]map[Permission]bool{RoleOperator: {PermissionIntake: true, PermissionBurn: true}, RoleCompliance: {PermissionEmission: true, PermissionReport: true}, RoleMaintenance: {PermissionMaintenance: true}, RoleAdmin: {PermissionIntake: true, PermissionBurn: true, PermissionEmission: true, PermissionAsh: true, PermissionMaintenance: true, PermissionReport: true}}

func Authorize(role Role, permission Permission) error {
	if rolePermissions[role][permission] {
		return nil
	}
	return fmt.Errorf("role %s lacks permission %s", role, permission)
}
func Permissions(role Role) []Permission {
	set := rolePermissions[role]
	out := make([]Permission, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	return out
}

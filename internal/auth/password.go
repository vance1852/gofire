package auth

import (
	"fmt"
	"strings"
)

func ValidatePassword(value string) error {
	if len(value) < 12 {
		return fmt.Errorf("password must contain at least 12 characters")
	}
	if strings.EqualFold(value, "passwordpassword") {
		return fmt.Errorf("password is too common")
	}
	return nil
}
func SameRole(actual Role, allowed ...Role) bool {
	for _, role := range allowed {
		if actual == role {
			return true
		}
	}
	return false
}

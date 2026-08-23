package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const dummyPasswordHash = "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"
const migratedLongPasswordPrefix = "$gofire$bcrypt-sha256$"

func ValidatePassword(value string) error {
	if !utf8.ValidString(value) {
		return fmt.Errorf("password must be valid UTF-8")
	}
	if len(value) < 12 {
		return fmt.Errorf("password must contain at least 12 UTF-8 bytes")
	}
	if len(value) > 72 {
		return fmt.Errorf("password must contain at most 72 UTF-8 bytes")
	}
	if strings.EqualFold(value, "passwordpassword") {
		return fmt.Errorf("password is too common")
	}
	return nil
}

func verifyStoredPassword(hash, value string) (valid, legacy bool) {
	if legacyDigest, err := hex.DecodeString(hash); err == nil && len(legacyDigest) == sha256.Size {
		digest := sha256.Sum256([]byte(value))
		valid := subtle.ConstantTimeCompare(legacyDigest, digest[:]) == 1
		if !valid {
			consumeDummyPasswordHash(value)
		}
		return valid, true
	}
	if strings.HasPrefix(hash, migratedLongPasswordPrefix) {
		digest := sha256.Sum256([]byte(value))
		digestText := hex.EncodeToString(digest[:])
		return compareStoredBcrypt(strings.TrimPrefix(hash, migratedLongPasswordPrefix), digestText, value), false
	}
	return compareStoredBcrypt(hash, value, value), false
}

func compareStoredBcrypt(hash, candidate, original string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(candidate))
	if err == nil {
		return true
	}
	if !errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		consumeDummyPasswordHash(original)
	}
	return false
}

func hashMigratedPassword(value string) (string, error) {
	if len(value) <= 72 {
		hash, err := bcrypt.GenerateFromPassword([]byte(value), bcrypt.DefaultCost)
		return string(hash), err
	}
	digest := sha256.Sum256([]byte(value))
	hash, err := bcrypt.GenerateFromPassword([]byte(hex.EncodeToString(digest[:])), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return migratedLongPasswordPrefix + string(hash), nil
}

func validLoginPassword(value string) bool {
	return value != "" && len(value) <= 4096 && utf8.ValidString(value)
}

func consumeDummyPasswordHash(value string) {
	if len(value) > 72 {
		digest := sha256.Sum256([]byte(value))
		value = hex.EncodeToString(digest[:])
	}
	_ = bcrypt.CompareHashAndPassword([]byte(dummyPasswordHash), []byte(value))
}

func SameRole(actual Role, allowed ...Role) bool {
	for _, role := range allowed {
		if actual == role {
			return true
		}
	}
	return false
}

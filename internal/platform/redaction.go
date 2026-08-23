package platform

import "strings"

func RedactDSN(value string) string {
	for _, key := range []string{"password=", "Password=", "pwd="} {
		start := strings.Index(strings.ToLower(value), strings.ToLower(key))
		if start >= 0 {
			end := strings.IndexAny(value[start+len(key):], " ;&")
			if end < 0 {
				end = len(value) - start - len(key)
			}
			value = value[:start+len(key)] + "***" + value[start+len(key)+end:]
		}
	}
	return value
}
func SafeHeader(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 128 {
		return value[:128]
	}
	return value
}

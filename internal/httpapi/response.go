package httpapi

import "net/http"

func AllowMethods(w http.ResponseWriter, methods ...string) {
	value := ""
	for i, m := range methods {
		if i > 0 {
			value += ", "
		}
		value += m
	}
	w.Header().Set("Allow", value)
}
func CachePrivate(w http.ResponseWriter) { w.Header().Set("Cache-Control", "private, no-store") }
func RequestAccepted(status int) bool {
	return status == http.StatusAccepted || status == http.StatusCreated
}

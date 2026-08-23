package httpapi

import "net/http"

func IsClientError(status int) bool { return status >= 400 && status < 500 }
func IsServerError(status int) bool { return status >= 500 }
func StatusText(status int) string  { return http.StatusText(status) }

package httpapi

import (
	"io"
	"net/http"
)

func LimitBody(next http.Handler, max int64) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, max)
		next.ServeHTTP(w, r)
	})
}
func ReadAll(r *http.Request, max int64) ([]byte, error) {
	return io.ReadAll(http.MaxBytesReader(nil, r.Body, max))
}

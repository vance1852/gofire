package httpapi

import (
	"github.com/vance1852/gofire/internal/repository"
	"net/http"
	"strconv"
)

func PageFromRequest(r *http.Request) (repository.Page, error) {
	return repository.ParsePage(r.URL.Query().Get("limit"), r.URL.Query().Get("offset"), r.URL.Query().Get("sort"))
}
func HeaderPage(w http.ResponseWriter, page repository.Page, total int) {
	w.Header().Set("X-Page-Limit", strconv.Itoa(page.Limit))
	w.Header().Set("X-Page-Offset", strconv.Itoa(page.Offset))
	w.Header().Set("X-Total-Count", strconv.Itoa(total))
}

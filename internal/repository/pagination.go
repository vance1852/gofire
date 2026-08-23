package repository

import (
	"fmt"
	"strconv"
	"strings"
)

type Page struct {
	Limit, Offset int
	Sort          string
	Desc          bool
}

func ParsePage(limitValue, offsetValue, sortValue string) (Page, error) {
	limit := 50
	offset := 0
	if limitValue != "" {
		n, err := strconv.Atoi(limitValue)
		if err != nil || n < 1 || n > 200 {
			return Page{}, fmt.Errorf("limit must be between 1 and 200")
		}
		limit = n
	}
	if offsetValue != "" {
		n, err := strconv.Atoi(offsetValue)
		if err != nil || n < 0 {
			return Page{}, fmt.Errorf("offset cannot be negative")
		}
		offset = n
	}
	sortValue = strings.TrimSpace(sortValue)
	desc := false
	if strings.HasPrefix(sortValue, "-") {
		desc = true
		sortValue = strings.TrimPrefix(sortValue, "-")
	}
	if sortValue == "" {
		sortValue = "created_at"
	}
	allowed := map[string]bool{"created_at": true, "status": true, "id": true}
	if !allowed[sortValue] {
		return Page{}, fmt.Errorf("unsupported sort")
	}
	return Page{Limit: limit, Offset: offset, Sort: sortValue, Desc: desc}, nil
}

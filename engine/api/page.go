package api

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// PageParams defines uniform pagination, sorting, and filtering query parameters.
type PageParams struct {
	Page   int
	Limit  int
	Sort   string
	Order  string // asc | desc
	Query  string
	Status string
}

// ParsePage parses page, limit, sort, order, q, and status with strict bounds.
func ParsePage(r *http.Request, defaultLimit int, allowedSorts map[string]bool, defaultSort string) PageParams {
	if defaultLimit <= 0 {
		defaultLimit = 50
	}
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > 200 {
		limit = 200
	}
	sortKey := strings.ToLower(strings.TrimSpace(q.Get("sort")))
	if !allowedSorts[sortKey] {
		sortKey = defaultSort
	}
	order := strings.ToLower(strings.TrimSpace(q.Get("order")))
	if order != "asc" && order != "desc" {
		order = "desc"
	}
	return PageParams{
		Page:   page,
		Limit:  limit,
		Sort:   sortKey,
		Order:  order,
		Query:  strings.ToLower(strings.TrimSpace(q.Get("q"))),
		Status: strings.ToLower(strings.TrimSpace(q.Get("status"))),
	}
}

// SlicePage applies uniform offset pagination and returns the slice window plus metadata.
func SlicePage[T any](items []T, p PageParams) (window []T, meta map[string]any) {
	total := len(items)
	start := (p.Page - 1) * p.Limit
	if start > total {
		start = total
	}
	end := start + p.Limit
	if end > total {
		end = total
	}
	window = make([]T, end-start)
	copy(window, items[start:end])
	return window, map[string]any{
		"total":    total,
		"page":     p.Page,
		"limit":    p.Limit,
		"has_more": end < total,
		"sort":     p.Sort,
		"order":    p.Order,
	}
}

func sortSlice[T any](items []T, order string, less func(a, b T) bool) {
	sort.SliceStable(items, func(i, j int) bool {
		if order == "asc" {
			return less(items[i], items[j])
		}
		return less(items[j], items[i])
	})
}

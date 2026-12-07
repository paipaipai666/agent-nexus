package server

import (
	"net/http"
	"strconv"
)

type PageParams struct {
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

func ParsePageParams(r *http.Request) PageParams {
	params := PageParams{Offset: 0, Limit: 20}
	if value, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && value >= 0 {
		params.Offset = value
	}
	if value, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && value >= 1 {
		if value > 100 {
			value = 100
		}
		params.Limit = value
	}
	return params
}

func Paginate(items []any, params PageParams) map[string]any {
	total := len(items)
	start := params.Offset
	if start > total {
		start = total
	}
	end := start + params.Limit
	if end > total {
		end = total
	}
	page := append([]any(nil), items[start:end]...)
	return map[string]any{
		"items": page, "total": total, "offset": params.Offset,
		"limit": params.Limit, "has_more": params.Offset+params.Limit < total,
	}
}

package server

import (
	"net/http/httptest"
	"testing"
)

func TestPaginationAndRateLimiter(t *testing.T) {
	request := httptest.NewRequest("GET", "/api/x?offset=1&limit=2", nil)
	params := ParsePageParams(request)
	if params.Offset != 1 || params.Limit != 2 {
		t.Fatalf("params = %+v", params)
	}
	page := Paginate([]any{"a", "b", "c", "d"}, params)
	if page["total"] != 4 || page["has_more"] != true || len(page["items"].([]any)) != 2 {
		t.Fatalf("page = %+v", page)
	}
	clamped := ParsePageParams(httptest.NewRequest("GET", "/api/x?limit=1000", nil))
	if clamped.Limit != 100 {
		t.Fatalf("clamped = %+v", clamped)
	}
	limiter := NewRateLimiter(2)
	if limiter.Check("client") != nil || limiter.Check("client") != nil {
		t.Fatal("first two requests rejected")
	}
	if limiter.Check("client") != ErrRateLimited {
		t.Fatal("third request not limited")
	}
}

func TestAuthToken(t *testing.T) {
	SetToken("")
	SetToken("fixed")
	if GetToken() != "fixed" {
		t.Fatalf("token = %q", GetToken())
	}
	generated := GenerateToken()
	if len(generated) < 20 || GetToken() != generated {
		t.Fatalf("generated = %q", generated)
	}
}

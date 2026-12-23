package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestListTagsZeroLimitReturnsCompleteSet(t *testing.T) {
	server, cleanup := newTestBrowseServer(t)
	defer cleanup()

	limited := httptest.NewRecorder()
	server.Handler().ServeHTTP(limited, authedRequest(http.MethodGet, "/api/v1/tags?counts=true&limit=1"))
	if limited.Code != http.StatusOK {
		t.Fatalf("expected limited tags 200, got %d: %s", limited.Code, limited.Body.String())
	}
	var limitedResponse TagListResponse
	if err := json.Unmarshal(limited.Body.Bytes(), &limitedResponse); err != nil {
		t.Fatalf("decode limited tags response: %v", err)
	}
	if len(limitedResponse.Tags) != 1 {
		t.Fatalf("expected one limited tag, got %+v", limitedResponse.Tags)
	}

	complete := httptest.NewRecorder()
	server.Handler().ServeHTTP(complete, authedRequest(http.MethodGet, "/api/v1/tags?counts=true&limit=0"))
	if complete.Code != http.StatusOK {
		t.Fatalf("expected complete tags 200, got %d: %s", complete.Code, complete.Body.String())
	}
	var completeResponse TagListResponse
	if err := json.Unmarshal(complete.Body.Bytes(), &completeResponse); err != nil {
		t.Fatalf("decode complete tags response: %v", err)
	}
	if len(completeResponse.Tags) <= len(limitedResponse.Tags) {
		t.Fatalf("limit=0 should return the complete tag set, limited=%d complete=%d", len(limitedResponse.Tags), len(completeResponse.Tags))
	}
	if len(completeResponse.Tags) != 3 {
		t.Fatalf("expected all three indexed tag rows, got %+v", completeResponse.Tags)
	}
}

func TestListTagsReportsTotalBeyondLimit(t *testing.T) {
	server, cleanup := newTestBrowseServer(t)
	defer cleanup()

	for _, base := range []string{"/api/v1/tags?counts=true&", "/api/v1/tags?"} {
		target := base + "limit=1"
		rec := httptest.NewRecorder()
		server.Handler().ServeHTTP(rec, authedRequest(http.MethodGet, target))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d: %s", target, rec.Code, rec.Body.String())
		}
		var limited TagListResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &limited); err != nil {
			t.Fatalf("%s: decode: %v", target, err)
		}

		rec = httptest.NewRecorder()
		server.Handler().ServeHTTP(rec, authedRequest(http.MethodGet, base+"limit=500"))
		var complete TagListResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &complete); err != nil {
			t.Fatalf("%s: decode complete: %v", target, err)
		}

		if len(limited.Tags) != 1 {
			t.Fatalf("%s: expected one tag, got %+v", target, limited.Tags)
		}
		if len(complete.Tags) <= 1 {
			t.Fatalf("%s: fixture needs more than one tag, got %+v", target, complete.Tags)
		}
		if limited.Total != len(complete.Tags) || complete.Total != len(complete.Tags) {
			t.Fatalf("%s: expected total %d, got limited=%d complete=%d", target, len(complete.Tags), limited.Total, complete.Total)
		}
	}
}

type limitRecordingTagLibrary struct {
	emptyLibrary
	limits *[]int
}

func (l limitRecordingTagLibrary) ListTags(_ context.Context, _ bool, limit int, _ []string) ([]TagDTO, error) {
	*l.limits = append(*l.limits, limit)
	return nil, nil
}

func TestListTagsLimitParsing(t *testing.T) {
	var limits []int
	cfg := DefaultConfig(filepath.Join(t.TempDir(), "gooru.db"))
	cfg.Auth.Enabled = false
	server := NewServerWithLibrary(cfg, limitRecordingTagLibrary{limits: &limits})
	cases := map[string]int{
		"":           200,
		"&limit=0":   0,
		"&limit=7":   7,
		"&limit=900": 500,
		"&limit=-3":  200,
		"&limit=abc": 200,
	}
	for query, want := range cases {
		limits = limits[:0]
		rec := httptest.NewRecorder()
		server.Handler().ServeHTTP(rec, authedRequest(http.MethodGet, "/api/v1/tags?counts=true"+query))
		if rec.Code != http.StatusOK {
			t.Fatalf("%q: expected 200, got %d: %s", query, rec.Code, rec.Body.String())
		}
		if len(limits) != 1 || limits[0] != want {
			t.Fatalf("%q: expected library limit %d, got %v", query, want, limits)
		}
	}
}

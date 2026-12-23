package serve

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gooru.local/types"
)

func TestSearchHandoff(t *testing.T) {
	cfg := DefaultConfig("")
	cfg.Auth.Enabled = false
	cfg.UI.SearchEngines = []string{"saucenao", "bing", "yandex"}
	server, _ := newDownloadTestServer(t, cfg, map[string]types.FileInfo{"one": {PublicID: "one", Path: "/library/one.jpg"}})
	get := func(path, site string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		if site != "" {
			request.Header.Set("Sec-Fetch-Site", site)
		}
		recorder := httptest.NewRecorder()
		server.Handler().ServeHTTP(recorder, request)
		return recorder
	}

	page := get("/api/v1/files/one/search/saucenao", "same-origin")
	policy := page.Header().Get("Content-Security-Policy")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `action="https://saucenao.com/search.php"`) || !strings.Contains(page.Body.String(), `"/api/v1/files/one/preview?v=`) {
		t.Fatalf("%d %s", page.Code, page.Body)
	}
	if !strings.Contains(policy, "form-action https://saucenao.com;") || page.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("policy = %q", policy)
	}
	if policy := get("/api/v1/files/one/search/yandex", "same-origin").Header().Get("Content-Security-Policy"); !strings.Contains(policy, "form-action 'none'; connect-src https://yandex.com/images-apphost/image-download;") {
		t.Fatalf("upload policy = %q", policy)
	}
	if app := get("/", "").Header().Get("Content-Security-Policy"); !strings.Contains(app, "form-action 'self'") {
		t.Fatalf("the app's own policy = %q", app)
	}
	for _, test := range []struct {
		path, site string
		code       int
	}{
		{"/api/v1/files/one/search/bing", "none", http.StatusOK},
		{"/api/v1/files/one/search/bing", "cross-site", http.StatusForbidden},
		{"/api/v1/files/one/search/bing", "same-site", http.StatusForbidden},
		{"/api/v1/files/one/search/iqdb", "same-origin", http.StatusNotFound}, // not enabled
		{"/api/v1/files/one/search/other", "same-origin", http.StatusNotFound},
		{"/api/v1/files/two/search/bing", "same-origin", http.StatusNotFound},
	} {
		if response := get(test.path, test.site); response.Code != test.code {
			t.Errorf("%s from %s = %d, want %d", test.path, test.site, response.Code, test.code)
		}
	}
}

func TestSearchHandoffUsesTheOpenComicPage(t *testing.T) {
	server := newMediaTestServer(t, types.FileInfo{ID: 7, Path: "/library/comic.cbz", Hash: "comic"})
	server.cfg.UI.SearchEngines = []string{"saucenao"}
	id := fallbackPublicFileID(7)
	search := func(query string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		server.Handler().ServeHTTP(rec, authedRequest(http.MethodGet, "/api/v1/files/"+id+"/search/saucenao"+query))
		return rec
	}
	page := search("?page=2")
	if body := page.Body.String(); page.Code != http.StatusOK || !strings.Contains(body, `"/api/v1/comics/`+id+`/2?v=`) || strings.Contains(body, "/thumbnail") {
		t.Fatalf("page search: %d %s", page.Code, body)
	}
	if cover := search("").Body.String(); !strings.Contains(cover, "/thumbnail?v=") || strings.Contains(cover, "/comics/") {
		t.Fatalf("cover search: %s", cover)
	}
	for _, query := range []string{"?page=-1", "?page=x"} {
		if got := search(query).Code; got != http.StatusBadRequest {
			t.Fatalf("%s: status %d", query, got)
		}
	}
}

func TestCustomLinkValidation(t *testing.T) {
	for address, valid := range map[string]bool{
		"https://a.test/?q={tag:artist}&n={name}": true,
		"http://a.test/{tags}":                    true,
		"a.test/{name}":                           false,
		"javascript:alert('{name}')":              false,
		"https://{tag:site}/":                     false,
		"https://a.test?{name}":                   true,
		"https://a.test\\{name}":                  false,
		"https://a.test/{artist}":                 false,
		"https://a.test/{tag:}":                   false,
		"https://a.test/{name":                    false,
		"https://a.test/a b":                      false,
	} {
		if err := validateCustomLinks([]CustomLink{{Name: "x", URL: address}}); (err == nil) != valid {
			t.Errorf("%s: %v", address, err)
		}
	}
	if err := validateCustomLinks([]CustomLink{{Name: "x", URL: "https://a.test"}, {Name: " x", URL: "https://b.test"}}); err == nil {
		t.Error("two links with one name were accepted")
	}
}

func TestExternalLinksNeedASignIn(t *testing.T) {
	server, _, cleanup := newAuthenticatedBrowseServer(t)
	defer cleanup()
	for _, path := range []string{"/api/v1/external-links", "/api/v1/files/one/search/bing"} {
		recorder := httptest.NewRecorder()
		server.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusUnauthorized {
			t.Errorf("%s = %d", path, recorder.Code)
		}
	}
}

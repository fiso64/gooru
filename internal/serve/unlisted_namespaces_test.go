package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestUnlistedNamespaces(t *testing.T) {
	server, cleanup := newTestBrowseServer(t)
	defer cleanup()
	library := server.library.(*GooruLibrary)
	page, err := library.ListFilesPage(t.Context(), "", Page{Limit: 50})
	files := page.Items
	if err != nil || len(files) == 0 {
		t.Fatalf("files = %v, %v", files, err)
	}
	for _, tag := range []string{"url:https://danbooru.donmai.us/posts/12", "URL:https://danbooru.donmai.us/posts/13", "source:danbooru"} {
		if _, err := library.client.TagFiles([]string{files[0].Path}, []string{tag}, nil, false); err != nil {
			t.Fatal(err)
		}
	}
	get := func(target string, response any) {
		t.Helper()
		rec := httptest.NewRecorder()
		server.Handler().ServeHTTP(rec, authedRequest(http.MethodGet, target))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", target, rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), response); err != nil {
			t.Fatal(err)
		}
	}
	names := func(tags []TagDTO) (names []string) {
		for _, tag := range tags {
			names = append(names, strings.ToLower(tag.Name))
		}
		return names
	}
	link := "url:https://danbooru.donmai.us/posts/12"

	for _, counts := range []string{"true", "false"} {
		var listed, all TagListResponse
		get("/api/v1/tags?limit=0&counts="+counts, &listed)
		get("/api/v1/tags?limit=0&unlisted=true&counts="+counts, &all)
		if got := names(listed.Tags); slices.Contains(got, link) || !slices.Contains(got, "url") || !slices.Contains(got, "source:danbooru") {
			t.Errorf("listed with counts=%s: %v", counts, got)
		}
		if got := names(all.Tags); !slices.Contains(got, link) || len(got) != len(listed.Tags)+2 {
			t.Errorf("all with counts=%s: %v", counts, got)
		}
		if listed.Total != len(listed.Tags) || all.Total != len(all.Tags) {
			t.Errorf("totals with counts=%s: %d of %d, %d of %d", counts, listed.Total, len(listed.Tags), all.Total, len(all.Tags))
		}
		if len(listed.Unlisted) != 1 || listed.Unlisted[0].Tags != 2 {
			t.Errorf("unlisted = %+v", listed.Unlisted)
		}
	}
	for prefix, found := range map[string]bool{"https": false, "ur": false, "%": false, "url:": true, "url:https": true, "url:%donmai": true} {
		var response SuggestionsResponse
		get("/api/v1/search/suggestions?q="+url.QueryEscape(prefix), &response)
		if got := names(response.Items); slices.Contains(got, link) != found {
			t.Errorf("suggestions for %q: %v", prefix, got)
		}
	}
	var response SuggestionsResponse
	get("/api/v1/search/suggestions?q=ur", &response)
	if got := names(response.Items); !slices.Contains(got, "url:") {
		t.Errorf("suggestions for ur: %v", got)
	}
	for _, text := range []string{"url", "url:*", link} {
		if count, err := library.client.CountFilesByQuery(text, false); err != nil || count != 1 {
			t.Errorf("%s finds %d, %v", text, count, err)
		}
	}
	if count, err := library.client.CountFilesByQuery("-url", false); err != nil || count != len(files)-1 {
		t.Errorf("-url finds %d, %v", count, err)
	}
}

func TestUnlistedNamespacesConfig(t *testing.T) {
	cfg := DefaultConfig(t.TempDir() + "/gooru.db")
	cfg.UI.UnlistedNamespaces = []string{" url: ", "URL", "pool"}
	if err := cfg.Validate(); err != nil || !slices.Equal(cfg.UI.UnlistedNamespaces, []string{"url", "pool"}) {
		t.Fatalf("namespaces = %q, %v", cfg.UI.UnlistedNamespaces, err)
	}
	for _, namespace := range []string{"", "a b", "url:https"} {
		cfg.UI.UnlistedNamespaces = []string{namespace}
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "ui.unlisted_namespaces[0]") {
			t.Errorf("%q: %v", namespace, err)
		}
	}
}

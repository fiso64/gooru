package serve

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"gooru.local/types"
)

type renameLibrary struct {
	Library
	err     error
	renamed []string
	during  func()
}

func (l *renameLibrary) RenameTag(oldName, newName string) error {
	if l.during != nil {
		l.during()
	}
	if l.err == nil {
		l.renamed = append(l.renamed, oldName+">"+newName)
	}
	return l.err
}

func (l *renameLibrary) MergeTag(oldName, newName string) error {
	l.err = nil
	return l.RenameTag(oldName, "merge:"+newName)
}

func TestRenameTagKeepsItHidden(t *testing.T) {
	setup := func(yaml string) (*Server, *renameLibrary) {
		c, cfg, memory := mustConfiguration(t, "auth: {enabled: false}\nuploads: {enabled: false}\n"+yaml, nil)
		library := &renameLibrary{}
		server := NewServerWithLibrary(cfg, library)
		server.SetConfiguration(c, memory, nil)
		return server, library
	}
	rename := func(server *Server, from, to string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		server.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/tags/rename", strings.NewReader(`{"from":"`+from+`","to":"`+to+`"}`)))
		return recorder
	}

	t.Run("under its new name at every moment", func(t *testing.T) {
		server, library := setup("ui: {hidden_tags: [other, secret]}\n")
		library.during = func() {
			if hidden := server.config().UI.HiddenTags; !slices.Contains(hidden, "secret") || !slices.Contains(hidden, "private") {
				t.Errorf("hidden while renaming = %v", hidden)
			}
		}
		if response := rename(server, "secret", "private"); response.Code != http.StatusNoContent {
			t.Fatalf("%d %s", response.Code, response.Body)
		}
		if hidden := server.config().UI.HiddenTags; !slices.Equal(hidden, []string{"other", "private"}) {
			t.Fatalf("hidden = %v", hidden)
		}
	})
	t.Run("and unchanged when the rename fails", func(t *testing.T) {
		server, library := setup("ui: {hidden_tags: [secret]}\n")
		library.err = types.ErrTagExists
		if response := rename(server, "secret", "private"); response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "tag_exists") {
			t.Fatalf("%d %s", response.Code, response.Body)
		}
		if hidden := server.config().UI.HiddenTags; !slices.Equal(hidden, []string{"secret"}) {
			t.Fatalf("hidden = %v", hidden)
		}
	})
	t.Run("and after merging it into a tag that was not", func(t *testing.T) {
		server, library := setup("ui: {hidden_tags: [secret]}\n")
		library.err = types.ErrTagExists
		recorder := httptest.NewRecorder()
		server.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/tags/rename", strings.NewReader(`{"from":"secret","to":"plain","merge":true}`)))
		if recorder.Code != http.StatusNoContent || !slices.Equal(library.renamed, []string{"secret>merge:plain"}) {
			t.Fatalf("%d %s, renamed = %v", recorder.Code, recorder.Body, library.renamed)
		}
		if hidden := server.config().UI.HiddenTags; !slices.Equal(hidden, []string{"plain"}) {
			t.Fatalf("hidden = %v", hidden)
		}
	})
	t.Run("or refuses where the config file decides", func(t *testing.T) {
		for _, policy := range []string{SettingsPreferConfig, SettingsConfigOnly} {
			server, library := setup("server: {settings_policy: " + policy + "}\nui: {hidden_tags: [secret]}\n")
			if response := rename(server, "secret", "private"); response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "hidden_tag_locked") {
				t.Fatalf("%d %s", response.Code, response.Body)
			}
			if response := rename(server, "plain", "simple"); response.Code != http.StatusNoContent {
				t.Fatalf("%d %s", response.Code, response.Body)
			}
			if !slices.Equal(library.renamed, []string{"plain>simple"}) {
				t.Fatalf("renamed = %v", library.renamed)
			}
		}
	})
}

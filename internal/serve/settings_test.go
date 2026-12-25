package serve

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

type memorySettings struct {
	values map[string]string
	err    error
}

func (m *memorySettings) UpdateServerSettings(set map[string]string, unset []string) error {
	if m.err != nil {
		return m.err
	}
	for _, name := range unset {
		delete(m.values, name)
	}
	maps.Copy(m.values, set)
	return nil
}

func testConfiguration(t *testing.T, yaml string, stored StoredSettings) (*Configuration, Config, *memorySettings, error) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "serve.yaml")
	base := "database:\n  path: " + filepath.Join(dir, "gooru.db") + "\n"
	if !strings.Contains(yaml, "uploads:") {
		base += "uploads:\n  targets:\n    - {id: main, name: Main, path: " + filepath.Join(dir, "uploads") + "}\n"
	}
	if err := os.WriteFile(path, []byte(base+strings.ReplaceAll(yaml, "$DIR", dir)), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, value := range stored.Values {
		stored.Values[name] = strings.ReplaceAll(value, "$DIR", dir)
	}
	c, cfg, err := LoadConfiguration(path, "", Overrides{}, func(Config) (StoredSettings, error) { return stored, nil })
	if err != nil {
		return nil, Config{}, nil, err
	}
	memory := &memorySettings{values: maps.Clone(stored.Values)}
	if memory.values == nil {
		memory.values = map[string]string{}
	}
	c.store = memory
	return c, cfg, memory, nil
}

func mustConfiguration(t *testing.T, yaml string, values map[string]string) (*Configuration, Config, *memorySettings) {
	t.Helper()
	c, cfg, memory, err := testConfiguration(t, yaml, StoredSettings{Values: values})
	if err != nil {
		t.Fatal(err)
	}
	return c, cfg, memory
}

func change(name, value string) []SettingChange {
	return []SettingChange{{Name: name, Value: json.RawMessage(value)}}
}

func described(t *testing.T, c *Configuration, name string) SettingDTO {
	t.Helper()
	for _, setting := range c.Describe().Settings {
		if setting.Name == name {
			return setting
		}
	}
	t.Fatalf("setting %s is not described", name)
	return SettingDTO{}
}

func TestSettingsPolicyDecidesBetweenFileAndStored(t *testing.T) {
	stored := map[string]string{"ui.grid_size": "300", "ui.items_per_page": "25"}
	for _, tc := range []struct {
		policy          string
		gridSize, items int
		source, lock    string
	}{
		{SettingsPreferUI, 300, 25, "stored", ""},
		{SettingsPreferConfig, 150, 25, "file", lockConfigured},
		{SettingsConfigOnly, 150, DefaultItemsPerPage, "file", lockPolicy},
	} {
		t.Run(tc.policy, func(t *testing.T) {
			c, cfg, _ := mustConfiguration(t, "server: {settings_policy: "+tc.policy+"}\nui: {grid_size: 150}\n", maps.Clone(stored))
			if cfg.UI.GridSize != tc.gridSize || cfg.UI.ItemsPerPage != tc.items {
				t.Fatalf("grid size, items = %d, %d", cfg.UI.GridSize, cfg.UI.ItemsPerPage)
			}
			setting := described(t, c, "ui.grid_size")
			if setting.Source != tc.source || setting.Locked != tc.lock || setting.Value != tc.gridSize {
				t.Fatalf("setting = %+v", setting)
			}
			err := c.Update(change("ui.grid_size", "400"))
			if (err == nil) != (tc.lock == "") {
				t.Fatalf("update error = %v", err)
			}
			if tc.policy == SettingsConfigOnly && !errors.Is(err, ErrSettingsConfigOnly) {
				t.Fatalf("update error = %v", err)
			}
		})
	}
}

func TestStoredThemeKeepsThemeDependentDefaults(t *testing.T) {
	c, cfg, _ := mustConfiguration(t, "ui: {grid_size: 222}\n", map[string]string{"ui.theme": `"booru-dark"`})
	if cfg.UI.GridType != "fit" || cfg.UI.PaginationMode != "paged" || cfg.UI.GridSize != 222 || cfg.UI.FontStyleConfigured {
		t.Fatalf("ui = %+v", cfg.UI)
	}
	if value := described(t, c, "ui.font_style").Value; value != "" {
		t.Fatalf("native font shown as %q", value)
	}
	// The preset that is also the ordinary default must still be selectable.
	if err := c.Update(change("ui.font_style", `"comic"`)); err != nil {
		t.Fatal(err)
	}
	if !c.running.UI.FontStyleConfigured || described(t, c, "ui.font_style").Value != "comic" {
		t.Fatalf("ui = %+v", c.running.UI)
	}
}

func TestInvalidStoredSettingsAreSkippedOneByOne(t *testing.T) {
	c, cfg, memory := mustConfiguration(t, "", map[string]string{
		"ui.grid_size":   "300",
		"ui.grid_type":   `"spiral"`,
		"ui.hidden_tags": `["-bad"]`,
		"server.listen":  `"0.0.0.0:80"`,
		"ui.from_future": "1",
		"ui.theme":       "not json",
	})
	if cfg.UI.GridSize != 300 || cfg.UI.GridType != DefaultGridType || cfg.Server.Listen != DefaultListenAddress {
		t.Fatalf("config = %+v", cfg)
	}
	want := []string{"server.listen", "ui.from_future", "ui.grid_type", "ui.hidden_tags", "ui.theme"}
	if got := c.Ignored(); !slices.Equal(got, want) {
		t.Fatalf("ignored = %v", got)
	}
	if err := c.Update(change("ui.grid_size", "310")); err != nil {
		t.Fatal(err)
	}
	if _, kept := memory.values["ui.from_future"]; !kept {
		t.Fatal("changing one setting removed another version's setting")
	}
}

func TestUpdateIsAtomicAndDropsValuesThatChangeNothing(t *testing.T) {
	c, _, memory := mustConfiguration(t, "ui: {grid_size: 150}\n", nil)
	err := c.Update([]SettingChange{
		{Name: "ui.grid_size", Value: json.RawMessage("300")},
		{Name: "ui.hidden_tags", Value: json.RawMessage(`["-bad"]`)},
	})
	if err == nil || len(memory.values) != 0 || c.running.UI.GridSize != 150 {
		t.Fatalf("partial update: %v %v", err, memory.values)
	}
	memory.err = errors.New("disk full")
	if err := c.Update(change("ui.grid_size", "300")); err == nil || c.running.UI.GridSize != 150 {
		t.Fatalf("unsaved change took effect: %v", err)
	}
	memory.err = nil
	if err := c.Update(change("ui.grid_size", "300")); err != nil {
		t.Fatal(err)
	}
	if got := described(t, c, "ui.grid_size"); got.Value != 300 || got.Fallback != 150 || !got.Stored || got.RestartRequired {
		t.Fatalf("setting = %+v", got)
	}
	if err := c.Update(change("ui.grid_size", "150")); err != nil || len(memory.values) != 0 {
		t.Fatalf("value equal to the file's was kept: %v %v", err, memory.values)
	}
}

func TestSmartSearchIsOfferedUntilAnswered(t *testing.T) {
	const name = "smart_search.enabled"
	c, _, memory := mustConfiguration(t, "", nil)
	if !c.unanswered(name) {
		t.Fatal("a new server does not ask")
	}
	if err := c.Update(change(name, "false")); err != nil || memory.values[name] != "false" || c.unanswered(name) {
		t.Fatalf("no is not remembered: %v %v", err, memory.values)
	}
	if c, _, _ := mustConfiguration(t, "", memory.values); c.unanswered(name) {
		t.Fatal("asks again after a restart")
	}
	for _, yaml := range []string{"smart_search: {enabled: false}\n", "server: {settings_policy: config_only}\n"} {
		if c, _, _ := mustConfiguration(t, yaml, nil); c.unanswered(name) {
			t.Fatalf("asks despite %s", yaml)
		}
	}
	if (*Configuration)(nil).unanswered(name) {
		t.Fatal("asks without settings")
	}
}

func TestUpdateRejectsUnusableValues(t *testing.T) {
	c, _, memory := mustConfiguration(t, "", nil)
	for name, value := range map[string]string{
		"ui.grid_size":                "10",
		"ui.items_per_page":           `"60"`,
		"ui.theme":                    `"neon"`,
		"ui.accent_color":             `"red"`,
		"ui.hover_play_gifs":          "null",
		"uploads.max_file_size_bytes": "-1",
		"media.thumbnail_sizes":       "[]",
		"uploads.targets":             `[{"id":"a","name":"A","path":"relative"}]`,
		"server.listen":               `"0.0.0.0:80"`,
		"encryption.enabled":          "true",
		"ui.unknown":                  "1",
	} {
		if err := c.Update(change(name, value)); err == nil {
			t.Errorf("%s accepted %s", name, value)
		}
	}
	if len(memory.values) != 0 {
		t.Fatalf("stored = %v", memory.values)
	}
}

func TestUploadFolderChangesWaitForRestartAndDetailsDoNot(t *testing.T) {
	c, cfg, _ := mustConfiguration(t, "", nil)
	target := cfg.Uploads.Targets[0]
	target.Name, target.DefaultTags = "Renamed", []string{"inbox"}
	encode := func(targets ...UploadTarget) string {
		data, err := json.Marshal(targets)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if err := c.Update(change(uploadTargetsSetting, encode(target))); err != nil {
		t.Fatal(err)
	}
	if c.running.Uploads.Targets[0].Name != "Renamed" || c.Describe().RestartRequired {
		t.Fatalf("running = %+v", c.running.Uploads)
	}
	other := UploadTarget{ID: "other", Name: "Other", Path: filepath.Join(t.TempDir(), "other")}
	if err := c.Update(change(uploadTargetsSetting, encode(target, other))); err != nil {
		t.Fatal(err)
	}
	if len(c.running.Uploads.Targets) != 1 || !described(t, c, uploadTargetsSetting).RestartRequired || !c.Describe().RestartRequired {
		t.Fatalf("running = %+v", c.running.Uploads)
	}
}

func TestEncryptionLocksUploadFoldersButNotTheirDetails(t *testing.T) {
	storedTargets := `[{"id":"main","name":"Stored","path":"$DIR/stored"}]`
	t.Run("paths come from the file and details from the settings", func(t *testing.T) {
		// Also with encryption.enabled off: this is the run that decrypts.
		c, cfg, _, err := testConfiguration(t, "", StoredSettings{DatabaseEncrypted: true, Values: map[string]string{uploadTargetsSetting: storedTargets}})
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.Uploads.Targets) != 1 || filepath.Base(cfg.Uploads.Targets[0].Path) != "uploads" || cfg.Uploads.Targets[0].Name != "Stored" {
			t.Fatalf("targets = %+v", cfg.Uploads.Targets)
		}
		if got := described(t, c, uploadTargetsSetting); got.Locked != "" || !got.FoldersLocked {
			t.Fatalf("setting = %+v", got)
		}
		checkFolderDetails(t, c)
		// The file has the same folders, so only the details go back.
		if err := c.Update([]SettingChange{{Name: uploadTargetsSetting, Unset: true}}); err != nil {
			t.Fatal(err)
		}
		if got := c.running.Uploads.Targets[0]; got.Name != "Main" || got.AddedAtStrategy != "queue" || len(got.DefaultTags) != 0 {
			t.Fatalf("folder after reset = %+v", got)
		}
	})
	t.Run("stored folders stay in use when the file sets none", func(t *testing.T) {
		c, cfg, _, err := testConfiguration(t, "uploads: {enabled: false}\n", StoredSettings{DatabaseEncrypted: true, Values: map[string]string{uploadTargetsSetting: storedTargets}})
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.Uploads.Targets) != 1 || cfg.Uploads.Targets[0].Name != "Stored" {
			t.Fatalf("targets = %+v", cfg.Uploads.Targets)
		}
		checkFolderDetails(t, c)
		if err := c.Update([]SettingChange{{Name: uploadTargetsSetting, Unset: true}}); err == nil {
			t.Fatal("a reset removed the folder")
		}
	})
	t.Run("the config file still wins under prefer_config", func(t *testing.T) {
		c, cfg, _, err := testConfiguration(t, "server: {settings_policy: prefer_config}\n", StoredSettings{DatabaseEncrypted: true, Values: map[string]string{uploadTargetsSetting: storedTargets}})
		if err != nil {
			t.Fatal(err)
		}
		if got := described(t, c, uploadTargetsSetting); cfg.Uploads.Targets[0].Name != "Main" || got.Locked != lockConfigured || got.FoldersLocked {
			t.Fatalf("targets = %+v, setting = %+v", cfg.Uploads.Targets, got)
		}
	})
	t.Run("turning encryption on refuses differing folders", func(t *testing.T) {
		t.Setenv("GOORU_ENCRYPTION_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
		_, _, _, err := testConfiguration(t, "encryption: {enabled: true}\n", StoredSettings{Values: map[string]string{uploadTargetsSetting: storedTargets}})
		if err == nil || !strings.Contains(err.Error(), "cannot turn on encryption") {
			t.Fatalf("error = %v", err)
		}
	})
}

// checkFolderDetails changes the details of the only folder, and tries to change more.
func checkFolderDetails(t *testing.T, c *Configuration) {
	t.Helper()
	update := func(folders ...UploadTarget) error {
		data, err := json.Marshal(folders)
		if err != nil {
			t.Fatal(err)
		}
		return c.Update(change(uploadTargetsSetting, string(data)))
	}
	folder := c.running.Uploads.Targets[0]
	folder.Name, folder.AddedAtStrategy, folder.DefaultTags = "Renamed", "modtime", []string{"inbox"}
	if err := update(folder); err != nil {
		t.Fatal(err)
	}
	if got := c.running.Uploads.Targets; !reflect.DeepEqual(got, []UploadTarget{folder}) || c.Describe().RestartRequired {
		t.Fatalf("folders = %+v, want %+v without a restart", got, folder)
	}
	moved, renamed, added := folder, folder, folder
	moved.Path += "-moved"
	renamed.ID = "renamed"
	added.ID, added.Path = "added", added.Path+"-added"
	for name, folders := range map[string][]UploadTarget{"moved": {moved}, "other ID": {renamed}, "added": {folder, added}, "removed": {}} {
		var refused *SettingError
		if err := update(folders...); !errors.As(err, &refused) || !refused.Locked {
			t.Fatalf("%s: error = %v", name, err)
		}
	}
	if got := c.running.Uploads.Targets; !reflect.DeepEqual(got, []UploadTarget{folder}) {
		t.Fatalf("refused changes were applied: %+v", got)
	}
}

func TestMergeKeepsAnchorsAndPlainScalars(t *testing.T) {
	merged, err := mergeSettings([]byte("logging: &shared {level: info}\nui: *shared\nauth: {enabled: yes}\n"), map[string]string{"ui.level": `"warn"`})
	if err != nil {
		t.Fatal(err)
	}
	values, err := fileValues(merged)
	if err != nil {
		t.Fatal(err)
	}
	if values["ui.level"] != "warn" || values["logging.level"] != "info" || !strings.Contains(string(merged), "enabled: yes") {
		t.Fatalf("merged:\n%s", merged)
	}
}

func TestEveryOptionHasASettingAndDocumentation(t *testing.T) {
	doc, err := os.ReadFile("../../docs/CONFIG.md")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	config := reflect.TypeOf(Config{})
	for i := 0; i < config.NumField(); i++ {
		section := config.Field(i)
		for j := 0; j < section.Type.NumField(); j++ {
			if tag := section.Type.Field(j).Tag.Get("yaml"); tag != "-" {
				names = append(names, section.Tag.Get("yaml")+"."+tag)
			}
		}
	}
	for _, name := range names {
		if _, ok := findSetting(name); !ok {
			t.Errorf("%s is missing from settingDefinitions", name)
		}
		if !strings.Contains(string(doc), "`"+name+"`") {
			t.Errorf("%s is missing from docs/CONFIG.md", name)
		}
	}
	if len(settingDefinitions) != len(names) {
		t.Errorf("%d settings for %d options", len(settingDefinitions), len(names))
	}
}

func TestSettingsRouteAppliesChangesLive(t *testing.T) {
	c, cfg, memory := mustConfiguration(t, "auth: {enabled: false}\nuploads: {enabled: false}\n", nil)
	server := NewServer(cfg)
	server.SetConfiguration(c, memory, nil)
	handler := server.Handler()
	request := func(method, path, body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(method, path, strings.NewReader(body)))
		return recorder
	}
	// Readers must be safe beside changes (run with -race).
	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() {
			for range 20 {
				request(http.MethodGet, "/api/v1/ui-config", "")
			}
		})
	}
	response := request(http.MethodPatch, "/api/v1/settings", `{"changes":[{"name":"ui.grid_size","value":321},{"name":"media.thumbnail_sizes","value":[128]}]}`)
	wait.Wait()
	if response.Code != http.StatusOK {
		t.Fatalf("%d %s", response.Code, response.Body)
	}
	var ui UIConfigResponse
	if err := json.Unmarshal(request(http.MethodGet, "/api/v1/ui-config", "").Body.Bytes(), &ui); err != nil {
		t.Fatal(err)
	}
	if ui.GridSize != 321 || !slices.Equal(ui.ThumbnailSizes, []int{128}) || !slices.Equal(server.media.mediaConfig().ThumbnailSizes, []int{128}) {
		t.Fatalf("ui config = %+v", ui)
	}
	refused := request(http.MethodPatch, "/api/v1/settings", `{"changes":[{"name":"ui.grid_size","value":1}]}`)
	if refused.Code != http.StatusBadRequest || !strings.Contains(refused.Body.String(), `"name":"ui.grid_size"`) {
		t.Fatalf("%d %s", refused.Code, refused.Body)
	}
}

func TestSettingsRequireAnAdministrator(t *testing.T) {
	cfg := DefaultConfig(filepath.Join(t.TempDir(), "gooru.db"))
	server := NewServer(cfg)
	for _, method := range []string{http.MethodGet, http.MethodPatch} {
		recorder := httptest.NewRecorder()
		server.Handler().ServeHTTP(recorder, httptest.NewRequest(method, "/api/v1/settings", strings.NewReader("{}")))
		if recorder.Code == http.StatusOK {
			t.Fatalf("%s succeeded without a session", method)
		}
	}
}

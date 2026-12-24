package serve

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync/atomic"
)

// Why a setting cannot be changed in the web interface.
const (
	lockFileOnly   = "file_only"
	lockPolicy     = "policy"
	lockConfigured = "configured"
	lockEncryption = "encryption"
)

var lockMessages = map[string]string{
	lockFileOnly:   "this setting can only be changed in the config file",
	lockPolicy:     ErrSettingsConfigOnly.Error(),
	lockConfigured: "this setting is set in the config file, which takes precedence (server.settings_policy is prefer_config)",
	lockEncryption: "while encryption is on, this setting can only be changed in the config file",
}

type SettingDTO struct {
	Name        string      `json:"name"`
	Label       string      `json:"label"`
	Description string      `json:"description"`
	Group       string      `json:"group"`
	Type        SettingType `json:"type"`
	Choices     []string    `json:"choices,omitempty"`
	Min         *int64      `json:"min,omitempty"`
	Max         *int64      `json:"max,omitempty"`
	Unit        string      `json:"unit,omitempty"`
	Value       any         `json:"value"`
	// Fallback is the value without the one stored here.
	Fallback any    `json:"fallback"`
	Source   string `json:"source"`
	InFile   bool   `json:"in_file"`
	Stored   bool   `json:"stored"`
	// Locked is empty for settings that can be changed here.
	Locked string `json:"locked,omitempty"`
	// FoldersLocked is set while upload folders can be changed here, but not
	// added, moved or removed.
	FoldersLocked   bool `json:"folders_locked,omitempty"`
	RestartRequired bool `json:"restart_required"`
}

type SettingsResponse struct {
	Policy          string       `json:"policy"`
	RestartRequired bool         `json:"restart_required"`
	Settings        []SettingDTO `json:"settings"`
}

func (c *Configuration) lock(definition settingDefinition) string {
	policy := c.resolved.Server.SettingsPolicy
	switch {
	case definition.FileOnly:
		return lockFileOnly
	case policy == SettingsConfigOnly:
		return lockPolicy
	// Turning uploads off removes the automatic folder, which holds encrypted files.
	case c.protectedStorage && definition.Name == "uploads.enabled" && !c.setInFile(uploadTargetsSetting):
		return lockEncryption
	case c.fileWins(definition.Name, policy):
		return lockConfigured
	default:
		return ""
	}
}

func (c *Configuration) source(definition settingDefinition) string {
	name := definition.Name
	if name == "server.listen" && c.overrides.Listen != "" || name == "server.public_url" && c.overrides.PublicURL != "" ||
		name == "database.path" && c.overrides.DatabasePath != "" {
		return "command_line"
	}
	if _, stored := c.stored[name]; stored && !c.fileWins(name, c.resolved.Server.SettingsPolicy) {
		return "stored"
	}
	if c.setInFile(name) {
		return "file"
	}
	return "default"
}

// unanswered reports whether nobody has decided on a setting that can be changed here.
func (c *Configuration) unanswered(name string) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	definition, ok := findSetting(name)
	_, stored := c.stored[name]
	return ok && !stored && !c.setInFile(name) && c.lock(definition) == ""
}

// Describe reports every setting for the settings page.
func (c *Configuration) Describe() SettingsResponse {
	c.mu.Lock()
	defer c.mu.Unlock()
	response := SettingsResponse{Policy: c.resolved.Server.SettingsPolicy, Settings: make([]SettingDTO, 0, len(settingDefinitions))}
	for _, definition := range settingDefinitions {
		value := settingValue(c.resolved, definition.Name)
		_, stored := c.stored[definition.Name]
		setting := SettingDTO{
			Name: definition.Name, Label: definition.Label, Description: definition.Description, Group: definition.Group,
			Type: definition.Type, Choices: definition.Choices, Unit: definition.Unit,
			Value: value, Fallback: value, Source: c.source(definition), InFile: c.setInFile(definition.Name), Stored: stored,
			Locked: c.lock(definition), RestartRequired: !sameSetting(c.resolved, c.running, definition.Name),
		}
		setting.FoldersLocked = definition.Name == uploadTargetsSetting && c.protectedStorage && setting.Locked == ""
		if definition.Max > 0 {
			minimum, maximum := definition.Min, definition.Max
			setting.Min, setting.Max = &minimum, &maximum
		}
		if stored {
			rest := make(map[string]string, len(c.stored))
			for name, other := range c.stored {
				if name != definition.Name {
					rest[name] = other
				}
			}
			if without, _, err := c.bind(rest, make([]byte, 32)); err == nil {
				setting.Fallback = settingValue(without, definition.Name)
			}
		}
		response.RestartRequired = response.RestartRequired || setting.RestartRequired
		response.Settings = append(response.Settings, setting)
	}
	return response
}

// SetConfiguration lets administrators change settings while the server runs.
// It must be called before the server handles requests. onChange receives the
// configuration in effect after each change, without encryption keys.
func (s *Server) SetConfiguration(configuration *Configuration, store SettingsStore, onChange func(Config)) {
	s.configuration = configuration
	if library, ok := s.library.(*GooruLibrary); ok {
		s.library = newHiddenTagLibrary(library, nil)
	}
	apply := func(running Config) {
		live := s.cfg
		live.UI, live.Media, live.Uploads, live.Logging = running.UI, running.Media, running.Uploads, running.Logging
		live.SmartSearch = running.SmartSearch
		s.live.Store(&live)
		s.media.live.Store(&live.Media)
		if library, ok := s.library.(*hiddenTagLibrary); ok {
			library.setTags(live.UI.HiddenTags)
		}
	}
	configuration.mu.Lock()
	defer configuration.mu.Unlock()
	apply(configuration.running)
	configuration.store = store
	configuration.onChange = func(running Config) {
		apply(running)
		s.smartSearch.configure()
		if onChange != nil {
			onChange(running)
		}
	}
}

// liveConfig holds the settings that can change while the server runs.
type liveConfig struct{ atomic.Pointer[Config] }

// config is the configuration in effect now. Handlers use it for settings that
// apply without a restart: ui, media, uploads and logging.
func (s *Server) config() *Config {
	if live := s.live.Load(); live != nil {
		return live
	}
	return &s.cfg
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	if s.configuration == nil {
		writeError(w, http.StatusServiceUnavailable, "settings_unavailable", "settings are not available", nil)
		return
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPatch:
		var body struct {
			Changes []SettingChange `json:"changes"`
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&body); err != nil || len(body.Changes) == 0 {
			writeError(w, http.StatusBadRequest, "invalid_request", "changes are required", nil)
			return
		}
		if err := s.configuration.Update(body.Changes); err != nil {
			var refused *SettingError
			switch {
			case errors.Is(err, ErrSettingsConfigOnly):
				writeError(w, http.StatusForbidden, "settings_config_only", err.Error(), nil)
			case errors.As(err, &refused):
				writeError(w, http.StatusBadRequest, "invalid_setting", err.Error(), map[string]string{"name": refused.Name})
			default:
				slog.Error("failed to store settings", "error", err)
				writeError(w, http.StatusInternalServerError, "internal_error", "failed to store settings", nil)
			}
			return
		}
	default:
		w.Header().Set("Allow", "GET, PATCH")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", nil)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.configuration.Describe())
}

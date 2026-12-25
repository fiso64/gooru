package serve

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"

	"gooru.local/internal/securekey"
	"gopkg.in/yaml.v3"
)

// Settings policies decide between the config file and stored settings, the
// ones changed in the web interface.
const (
	SettingsPreferUI     = "prefer_ui"
	SettingsPreferConfig = "prefer_config"
	SettingsConfigOnly   = "config_only"
)

const uploadTargetsSetting = "uploads.targets"

// StoredSettings is what the database holds before configuration is resolved.
type StoredSettings struct {
	// Values are JSON by setting name.
	Values map[string]string
	// DatabaseEncrypted reports the database's state on disk. It differs from
	// encryption.enabled while protected mode is being turned on or off.
	DatabaseEncrypted bool
}

// SettingChange stores a value for a setting, or removes the stored one.
type SettingChange struct {
	Name  string          `json:"name"`
	Value json.RawMessage `json:"value,omitempty"`
	Unset bool            `json:"unset,omitempty"`
}

// SettingsStore persists settings changed in the web interface.
type SettingsStore interface {
	UpdateServerSettings(set map[string]string, unset []string) error
}

// ErrSettingsConfigOnly reports a change that the settings policy forbids.
var ErrSettingsConfigOnly = errors.New("settings can only be changed in the config file (server.settings_policy is config_only)")

var errFoldersLocked = errors.New("while encryption is on, upload folders can only be added, moved or removed in the config file")

// SettingError reports a change that was refused.
type SettingError struct {
	Name string
	Err  error
	// Locked is set when no value would have been accepted.
	Locked bool
}

func (e *SettingError) Error() string { return e.Err.Error() }
func (e *SettingError) Unwrap() error { return e.Err }

// Configuration layers the config file and stored settings. Stored settings are
// merged into the file's YAML before anything is parsed, so nothing downstream
// knows which source a value came from. It never holds encryption keys.
type Configuration struct {
	path      string
	dbPath    string
	overrides Overrides
	file      []byte
	inFile    map[string]any

	mu      sync.Mutex
	stored  map[string]string
	ignored []string
	// protectedStorage is set while managed uploads are encrypted on disk.
	protectedStorage bool
	// resolved is what a restart would use, running what is in effect.
	resolved Config
	running  Config
	store    SettingsStore
	onChange func(Config)
}

// LoadConfiguration resolves the config file with the settings that readStored
// returns. The file must be valid by itself: readStored is given it to find and
// open the database, and it is what remains when stored settings are not used.
func LoadConfiguration(path, dbPath string, overrides Overrides, readStored func(Config) (StoredSettings, error)) (*Configuration, Config, error) {
	c := &Configuration{path: path, dbPath: dbPath, overrides: overrides, stored: map[string]string{}, inFile: map[string]any{}}
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, Config{}, fmt.Errorf("read config %q: %w", path, err)
		}
		c.file = data
		if err := rejectDeprecatedAuthTokenConfig(data); err != nil {
			return nil, Config{}, fmt.Errorf("parse config %q: %w", path, err)
		}
	}
	cfg, automatic, err := c.bind(nil, nil)
	if err != nil {
		return nil, Config{}, err
	}
	if c.inFile, err = fileValues(c.file); err != nil {
		return nil, Config{}, fmt.Errorf("parse config %q: %w", path, err)
	}
	c.resolved = cfg

	if readStored != nil && cfg.Server.SettingsPolicy != SettingsConfigOnly {
		stored, err := readStored(cfg)
		if err != nil {
			return nil, Config{}, err
		}
		c.protectedStorage = cfg.Encryption.Enabled || stored.DatabaseEncrypted
		if len(stored.Values) > 0 {
			key := cfg.Encryption.Key
			cfg, automatic = c.applyStored(stored.Values, key)
			if err := c.checkEncryptionTransition(cfg, stored, key); err != nil {
				return nil, Config{}, err
			}
		}
	} else {
		c.protectedStorage = cfg.Encryption.Enabled
	}
	if automatic {
		if err := cfg.prepareAutomaticUploads(path); err != nil {
			return nil, Config{}, err
		}
	}
	c.resolved = withoutKey(cfg)
	c.running = c.resolved
	return c, cfg, nil
}

// applyStored keeps the stored settings that still work. One that does not,
// after an upgrade or a change to the config file, is skipped by itself so it
// cannot keep the server from starting.
func (c *Configuration) applyStored(values map[string]string, key []byte) (Config, bool) {
	usable := make(map[string]string, len(values))
	for name, value := range values {
		definition, ok := findSetting(name)
		if !ok || definition.FileOnly {
			c.ignored = append(c.ignored, name)
			continue
		}
		if _, err := decodeSetting(definition, []byte(value)); err != nil {
			c.ignored = append(c.ignored, name)
			continue
		}
		usable[name] = value
	}
	cfg, automatic, err := c.bind(usable, key)
	if err != nil {
		candidates := usable
		usable = map[string]string{}
		cfg, automatic, _ = c.bind(usable, key)
		for _, name := range slices.Sorted(maps.Keys(candidates)) {
			usable[name] = candidates[name]
			next, nextAutomatic, err := c.bind(usable, key)
			if err != nil {
				delete(usable, name)
				c.ignored = append(c.ignored, name)
				continue
			}
			cfg, automatic = next, nextAutomatic
		}
	}
	slices.Sort(c.ignored)
	c.stored = usable
	return cfg, automatic
}

// checkEncryptionTransition refuses to turn encryption on while the config file
// and the web interface name different upload folders. In protected mode the
// file's paths are used, so the others would stay unencrypted unnoticed.
func (c *Configuration) checkEncryptionTransition(cfg Config, stored StoredSettings, key []byte) error {
	raw, isStored := c.stored[uploadTargetsSetting]
	if !cfg.Encryption.Enabled || stored.DatabaseEncrypted || !isStored || !c.setInFile(uploadTargetsSetting) || cfg.Server.SettingsPolicy != SettingsPreferUI {
		return nil
	}
	definition, _ := findSetting(uploadTargetsSetting)
	targets, err := decodeSetting(definition, []byte(raw))
	if err != nil || sameUploadRoots(targets.([]UploadTarget), cfg.Uploads.Targets) {
		return nil
	}
	return errors.New("cannot turn on encryption: uploads.targets in the config file differs from the upload folders set in the web interface. " +
		"Start once with encryption.enabled: false and reset them under Settings, or make the config file match")
}

// Ignored names stored settings that were skipped.
func (c *Configuration) Ignored() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.ignored)
}

func (c *Configuration) setInFile(name string) bool {
	_, ok := c.inFile[name]
	return ok
}

// fileWins reports whether the config file's value is used over a stored one.
func (c *Configuration) fileWins(name string, policy string) bool {
	return c.setInFile(name) && policy == SettingsPreferConfig
}

// withFolderDetails returns the folders with everything but their paths taken
// from the stored folders of the same ID.
func withFolderDetails(folders []UploadTarget, stored string) ([]UploadTarget, error) {
	var details []UploadTarget
	if err := json.Unmarshal([]byte(stored), &details); err != nil {
		return nil, err
	}
	result := slices.Clone(folders)
	for i, folder := range result {
		for _, detail := range details {
			if strings.TrimSpace(detail.ID) == strings.TrimSpace(folder.ID) {
				detail.Path = folder.Path
				result[i] = detail
			}
		}
	}
	return result, nil
}

// bind resolves the file with the given stored settings. Without a key, the one
// the config names is loaded.
func (c *Configuration) bind(stored map[string]string, key []byte) (Config, bool, error) {
	policy := c.resolved.Server.SettingsPolicy
	effective := make(map[string]string, len(stored))
	for name, value := range stored {
		if !c.fileWins(name, policy) {
			effective[name] = value
		}
	}
	// In protected mode the file decides which folders there are, as these are
	// the encrypted ones. Stored settings only add the details.
	folderDetails := ""
	if c.protectedStorage && c.setInFile(uploadTargetsSetting) {
		folderDetails = effective[uploadTargetsSetting]
		delete(effective, uploadTargetsSetting)
	}
	data := c.file
	if len(effective) > 0 {
		merged, err := mergeSettings(c.file, effective)
		if err != nil {
			return Config{}, false, err
		}
		data = merged
	}
	cfg := DefaultConfig(c.dbPath)
	if c.path != "" || len(effective) > 0 {
		decoder := yaml.NewDecoder(bytes.NewReader(data))
		decoder.KnownFields(true)
		if err := decoder.Decode(&cfg); err != nil {
			return Config{}, false, fmt.Errorf("parse config %q: %w", c.path, err)
		}
	}
	if folderDetails != "" {
		folders, err := withFolderDetails(cfg.Uploads.Targets, folderDetails)
		if err != nil {
			return Config{}, false, fmt.Errorf("read stored upload folders: %w", err)
		}
		cfg.Uploads.Targets = folders
	}
	if c.overrides.Listen != "" {
		cfg.Server.Listen = c.overrides.Listen
	}
	if c.overrides.PublicURL != "" {
		cfg.Server.PublicURL = c.overrides.PublicURL
	}
	if c.overrides.DatabasePath != "" {
		cfg.Database.Path = c.overrides.DatabasePath
	}
	if c.overrides.AuthToken != "" {
		return Config{}, false, errors.New("--auth-token is no longer supported; create a DB-backed admin with 'gooru user create-admin'")
	}
	automatic, err := resolveImplicitUploadDefaults(&cfg, data, c.path)
	if err != nil {
		return Config{}, false, fmt.Errorf("parse upload defaults: %w", err)
	}
	if automatic {
		if err := verifyManagedUploadStateOwner(c.path); err != nil {
			return Config{}, false, err
		}
	}
	if key != nil && cfg.Encryption.Enabled {
		cfg.Encryption.KeyFile = strings.TrimSpace(cfg.Encryption.KeyFile)
		cfg.Encryption.Key = key
	} else if err := cfg.ResolveSecrets(); err != nil {
		return Config{}, false, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, false, err
	}
	return cfg, automatic, nil
}

func (cfg *Config) prepareAutomaticUploads(configPath string) error {
	if err := prepareDefaultUploadDir(cfg.Uploads.Targets[0].Path); err != nil {
		return err
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("validate default upload target: %w", err)
	}
	return nil
}

func withoutKey(cfg Config) Config {
	cfg.Encryption.Key = nil
	return cfg
}

// Update applies the changes together: either all are stored and in effect, or
// none is. Most apply at once; Describe tells which wait for a restart.
func (c *Configuration) Update(changes []SettingChange) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	policy := c.resolved.Server.SettingsPolicy
	if policy == SettingsConfigOnly {
		return ErrSettingsConfigOnly
	}
	if c.store == nil {
		return errors.New("settings storage is not configured")
	}
	// Validation only checks that a key is present; the real one stays with the
	// code that opens storage.
	placeholder := make([]byte, securekey.Size)
	next := maps.Clone(c.stored)
	touched := map[string]struct{}{}
	for _, change := range changes {
		definition, ok := findSetting(change.Name)
		if !ok {
			return &SettingError{Name: change.Name, Err: fmt.Errorf("unknown setting %q", change.Name)}
		}
		lock := c.lock(definition)
		if lock == lockEncryption || lock != "" && !change.Unset {
			return &SettingError{Name: change.Name, Err: errors.New(lockMessages[lock]), Locked: true}
		}
		touched[change.Name] = struct{}{}
		delete(next, change.Name)
		if change.Unset {
			continue
		}
		value, err := decodeSetting(definition, change.Value)
		if err != nil {
			return &SettingError{Name: change.Name, Err: err}
		}
		if change.Name == uploadTargetsSetting && c.protectedStorage && !sameUploadRoots(c.resolved.Uploads.Targets, value.([]UploadTarget)) {
			return &SettingError{Name: change.Name, Err: errFoldersLocked, Locked: true}
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return &SettingError{Name: change.Name, Err: err}
		}
		without, _, withoutErr := c.bind(next, placeholder)
		next[change.Name] = string(encoded)
		with, _, withErr := c.bind(next, placeholder)
		// A stored value says "different from the config file". One that changes
		// nothing would only pin the setting against later edits to the file.
		if !definition.Asked && withoutErr == nil && withErr == nil && sameSetting(without, with, change.Name) {
			delete(next, change.Name)
		}
	}
	resolved, automatic, err := c.bind(next, placeholder)
	if err != nil {
		name := ""
		if len(changes) == 1 {
			name = changes[0].Name
		}
		return &SettingError{Name: name, Err: err}
	}
	// Removing an upload folder would leave its encrypted files unreadable, and
	// adding one would encrypt files already registered there.
	if c.protectedStorage && !sameUploadRoots(c.resolved.Uploads.Targets, resolved.Uploads.Targets) {
		return &SettingError{Name: uploadTargetsSetting, Err: errFoldersLocked, Locked: true}
	}
	if automatic {
		if err := resolved.prepareAutomaticUploads(c.path); err != nil {
			return &SettingError{Name: uploadTargetsSetting, Err: err}
		}
	}

	set := map[string]string{}
	var unset []string
	for name := range touched {
		if value, ok := next[name]; ok {
			set[name] = value
		} else {
			unset = append(unset, name)
		}
	}
	if err := c.store.UpdateServerSettings(set, unset); err != nil {
		return err
	}
	c.stored = next
	c.ignored = slices.DeleteFunc(c.ignored, func(name string) bool { _, ok := touched[name]; return ok })
	c.resolved = withoutKey(resolved)
	c.running = c.applicable(c.resolved)
	if c.onChange != nil {
		c.onChange(c.running)
	}
	return nil
}

// applicable is next, as far as a running server can take it on. Its upload
// folders are fixed: storage ownership is reconciled when it starts.
func (c *Configuration) applicable(next Config) Config {
	running := c.running
	running.UI = next.UI
	running.Media = next.Media
	running.Logging = next.Logging
	running.SmartSearch = next.SmartSearch
	running.Uploads.MaxFileSizeBytes = next.Uploads.MaxFileSizeBytes
	running.Uploads.PreserveModTime = next.Uploads.PreserveModTime
	running.Uploads.BooruTags = next.Uploads.BooruTags
	if sameUploadRoots(running.Uploads.Targets, next.Uploads.Targets) {
		running.Uploads.Enabled = next.Uploads.Enabled
		running.Uploads.Targets = next.Uploads.Targets
	}
	return running
}

func sameUploadRoots(left, right []UploadTarget) bool {
	roots := func(targets []UploadTarget) map[string]string {
		result := make(map[string]string, len(targets))
		for _, target := range targets {
			result[strings.TrimSpace(target.ID)] = strings.TrimSpace(target.Path)
		}
		return result
	}
	return maps.Equal(roots(left), roots(right))
}

func sameSetting(left, right Config, name string) bool {
	return reflect.DeepEqual(settingValue(left, name), settingValue(right, name))
}

// decodeSetting reads a JSON value as the option's own type.
func decodeSetting(definition settingDefinition, data []byte) (any, error) {
	if trimmed := bytes.TrimSpace(data); len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, fmt.Errorf("%s needs a value", definition.Name)
	}
	target := reflect.New(settingField(&Config{}, definition.Name).Type())
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target.Interface()); err != nil {
		return nil, fmt.Errorf("%s has the wrong type of value", definition.Name)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, fmt.Errorf("%s has the wrong type of value", definition.Name)
	}
	value := target.Elem()
	var numbers []int64
	switch definition.Type {
	case SettingInt, SettingBytes:
		numbers = append(numbers, value.Int())
	case SettingInts:
		for i := 0; i < value.Len(); i++ {
			numbers = append(numbers, value.Index(i).Int())
		}
	case SettingChoice:
		if !slices.Contains(definition.Choices, value.String()) {
			return nil, fmt.Errorf("%s must be one of: %s", definition.Name, strings.Join(definition.Choices, ", "))
		}
	}
	for _, number := range numbers {
		if number < definition.Min || definition.Max > 0 && number > definition.Max {
			return nil, fmt.Errorf("%s must be between %d and %d", definition.Name, definition.Min, definition.Max)
		}
	}
	return value.Interface(), nil
}

// fileValues returns the options the config file sets, by name.
func fileValues(data []byte) (map[string]any, error) {
	var sections map[string]map[string]any
	if err := yaml.Unmarshal(data, &sections); err != nil {
		return nil, err
	}
	values := map[string]any{}
	for section, options := range sections {
		for option, value := range options {
			values[section+"."+option] = value
		}
	}
	return values, nil
}

// mergeSettings writes stored values into the config file's YAML. It edits
// nodes instead of decoded values so the file's own scalars keep their meaning.
func mergeSettings(file []byte, stored map[string]string) ([]byte, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(file, &document); err != nil {
		return nil, err
	}
	if document.Kind == 0 {
		document = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	root := document.Content[0]
	for _, name := range slices.Sorted(maps.Keys(stored)) {
		var value yaml.Node
		// JSON is YAML.
		if err := yaml.Unmarshal([]byte(stored[name]), &value); err != nil {
			return nil, err
		}
		section, option, _ := strings.Cut(name, ".")
		options := mappingValue(root, section)
		switch {
		case options == nil:
			options = &yaml.Node{Kind: yaml.MappingNode}
			setMappingValue(root, section, options)
		case options.Kind == yaml.AliasNode:
			// Change this section only, not everything sharing the anchor.
			copied := *options.Alias
			copied.Anchor = ""
			copied.Content = slices.Clone(copied.Content)
			options = &copied
			setMappingValue(root, section, options)
		case options.Kind != yaml.MappingNode:
			options = &yaml.Node{Kind: yaml.MappingNode}
			setMappingValue(root, section, options)
		}
		setMappingValue(options, option, value.Content[0])
	}
	return yaml.Marshal(&document)
}

func mappingValue(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func setMappingValue(mapping *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content[i+1] = value
			return
		}
	}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, value)
}

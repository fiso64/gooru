package serve

import (
	"reflect"
	"strings"
)

type SettingType string

const (
	SettingBool          SettingType = "bool"
	SettingInt           SettingType = "int"
	SettingBytes         SettingType = "bytes"
	SettingString        SettingType = "string"
	SettingChoice        SettingType = "choice"
	SettingColor         SettingType = "color"
	SettingStrings       SettingType = "strings"
	SettingInts          SettingType = "ints"
	SettingTags          SettingType = "tags"
	SettingNamespaces    SettingType = "namespaces"
	SettingUploadTargets SettingType = "upload_targets"
	// Any number of the choices, and links with a name and an address.
	SettingChoices SettingType = "choices"
	SettingLinks   SettingType = "links"
)

// settingDefinition describes one YAML option for the settings page. Names are
// the option's path in the config file.
type settingDefinition struct {
	Name        string
	Label       string
	Description string
	Group       string
	Type        SettingType
	Choices     []string
	// Bounds enforced on stored values. Max 0 means no upper bound.
	Min, Max int64
	Unit     string
	// FileOnly settings decide who can reach the server, which host resources it
	// uses, or how stored settings are found. The web interface only shows them.
	FileOnly bool
	// Asked settings are a question in the web interface until they are answered,
	// so a stored value is kept even if it is the default.
	Asked bool
}

const (
	groupAppearance = "Appearance"
	groupLibrary    = "Library"
	groupViewer     = "Viewer"
	groupUploads    = "Uploads"
	groupMedia      = "Media processing"
	groupServer     = "Server"
	groupSecurity   = "Sign-in & encryption"
)

const maxStoredBytes = int64(1) << 50

// settingDefinitions is ordered as the settings page shows it.
var settingDefinitions = []settingDefinition{
	{Name: "ui.theme", Label: "Theme", Group: groupAppearance, Type: SettingChoice, Choices: []string{"default", "booru-light", "booru-dark"},
		Description: "Booru themes bring their own grid, paging and font unless you set those."},
	{Name: "ui.accent_color", Label: "Accent color", Group: groupAppearance, Type: SettingColor,
		Description: "Booru themes only use it for the logo and tab icon."},
	{Name: "ui.font_style", Label: "Font style", Group: groupAppearance, Type: SettingChoice, Choices: []string{"comic", "modern", "editorial"},
		Description: ""},

	{Name: "ui.grid_type", Label: "Grid layout", Group: groupLibrary, Type: SettingChoice, Choices: []string{"square", "fit", "tile"},
		Description: ""},
	{Name: "ui.grid_size", Label: "Thumbnail size", Group: groupLibrary, Type: SettingInt, Min: MinGridSize, Max: MaxGridSize, Unit: "px",
		Description: ""},
	{Name: "ui.pagination_mode", Label: "Browsing", Group: groupLibrary, Type: SettingChoice, Choices: []string{"infinite", "paged"},
		Description: ""},
	{Name: "ui.items_per_page", Label: "Files per page", Group: groupLibrary, Type: SettingInt, Min: 1, Max: MaxPageLimit,
		Description: ""},
	{Name: "ui.hidden_tags", Label: "Hidden tags", Group: groupLibrary, Type: SettingTags,
		Description: "Files with these tags only show up when you search for the tag."},
	{Name: "ui.unlisted_namespaces", Label: "Unlisted namespaces", Group: groupLibrary, Type: SettingNamespaces,
		Description: "Their tags, such as links, are left out of completions and the Tags page. Files still show them, and searching for them still works."},
	{Name: "ui.hover_play_gifs", Label: "Play GIFs on hover", Group: groupLibrary, Type: SettingBool,
		Description: ""},
	{Name: "ui.hover_play_videos", Label: "Play videos on hover", Group: groupLibrary, Type: SettingBool,
		Description: ""},
	{Name: "smart_search.enabled", Label: "Smart search", Group: groupLibrary, Type: SettingBool, Asked: true,
		Description: "Find pictures by describing them, or by another picture. Runs on this server. Turning it on downloads a 1.4 GB model, then looks at every file once."},

	{Name: "ui.viewer_fit_mode", Label: "Size when opened", Group: groupViewer, Type: SettingChoice, Choices: []string{"fit_window", "fit_down_only", "original_size_if_fit", "actual"},
		Description: ""},
	{Name: "ui.viewer_actual_size_fit_cap", Label: "Shrink oversized media", Group: groupViewer, Type: SettingBool,
		Description: "In actual size, media larger than the window opens fitted."},
	{Name: "ui.viewer_scaling", Label: "Scaling", Group: groupViewer, Type: SettingChoice, Choices: []string{"smooth", "nearest"},
		Description: "Nearest keeps pixel art sharp."},
	{Name: "ui.load_full_media_by_default", Label: "Open originals", Group: groupViewer, Type: SettingBool,
		Description: "Slower to load than previews."},
	{Name: "ui.fullscreen_media_by_default", Label: "Open in fullscreen", Group: groupViewer, Type: SettingBool,
		Description: ""},
	{Name: "ui.immersive_viewer", Label: "Immersive viewer", Group: groupViewer, Type: SettingBool,
		Description: "Fills the viewer with a background made from the file, with controls that look like glass."},
	{Name: "ui.immersive_background", Label: "Immersive background", Group: groupViewer, Type: SettingChoice, Choices: []string{"extend", "blur", "blur_more"},
		Description: "Continues the picture beyond its edges, or fills the background with a blurred copy. Videos and GIFs always use Blur more."},
	{Name: "ui.immersive_fullscreen", Label: "Immersive fullscreen", Group: groupViewer, Type: SettingBool,
		Description: "Uses the immersive viewer in fullscreen too. When off, the background there is black."},

	{Name: "ui.search_engines", Label: "Reverse image search", Group: groupViewer, Type: SettingChoices, Choices: searchEngineIDs(),
		Description: "Adds these to the viewer. Choosing one there sends it a small copy of the picture."},
	{Name: "ui.custom_links", Label: "Custom links", Group: groupViewer, Type: SettingLinks,
		Description: "Open another site from the viewer, with the file's name or tags filled in."},

	{Name: "uploads.enabled", Label: "Allow uploads", Group: groupUploads, Type: SettingBool,
		Description: ""},
	{Name: "uploads.targets", Label: "Upload folders", Group: groupUploads, Type: SettingUploadTargets,
		Description: "Gooru can also delete files in these folders."},
	{Name: "uploads.max_file_size_bytes", Label: "Largest file", Group: groupUploads, Type: SettingBytes, Max: maxStoredBytes,
		Description: "0 means no limit."},
	{Name: "uploads.preserve_modtime", Label: "Keep file modification times", Group: groupUploads, Type: SettingBool,
		Description: ""},
	{Name: "uploads.booru_tags", Label: "Tags from booru posts", Group: groupUploads, Type: SettingChoices, Choices: booruTagKinds,
		Description: "Added when you paste a link to a Danbooru or Gelbooru post."},

	{Name: "media.thumbnail_sizes", Label: "Thumbnail sizes", Group: groupMedia, Type: SettingInts, Min: 1, Max: 4096, Unit: "px",
		Description: "The first is made in the background."},
	{Name: "media.thumbnail_format", Label: "Thumbnail format", Group: groupMedia, Type: SettingChoice, Choices: []string{"jpeg", "png"},
		Description: "PNG keeps transparency but takes more space."},
	{Name: "media.preview_enabled", Label: "Viewer previews", Group: groupMedia, Type: SettingBool,
		Description: "When off, the viewer always loads originals."},
	{Name: "media.preview_size", Label: "Preview size", Group: groupMedia, Type: SettingInt, Min: 1, Max: 16384, Unit: "px",
		Description: ""},
	{Name: "media.preview_jpeg_quality", Label: "Preview quality", Group: groupMedia, Type: SettingInt, Min: 1, Max: 100,
		Description: ""},
	{Name: "logging.level", Label: "Log level", Group: groupServer, Type: SettingChoice, Choices: []string{"debug", "info", "warn", "error"},
		Description: ""},
	{Name: "server.settings_policy", Label: "Settings policy", Group: groupServer, Type: SettingChoice, Choices: []string{SettingsPreferUI, SettingsPreferConfig, SettingsConfigOnly}, FileOnly: true,
		Description: "Whether changes made here or the config file wins."},
	{Name: "server.listen", Label: "Listen address", Group: groupServer, Type: SettingString, FileOnly: true,
		Description: "Address and port the server accepts connections on."},
	{Name: "server.public_url", Label: "Public URL", Group: groupServer, Type: SettingString, FileOnly: true,
		Description: "Address the server is reached at from outside."},
	{Name: "server.cors_origins", Label: "CORS origins", Group: groupServer, Type: SettingStrings, FileOnly: true,
		Description: "Other sites allowed to use the API from a browser."},
	{Name: "server.expose_paths", Label: "Expose file paths", Group: groupServer, Type: SettingBool, FileOnly: true,
		Description: "Include full file paths in API responses."},
	{Name: "server.max_request_body_bytes", Label: "Largest request", Group: groupServer, Type: SettingBytes, FileOnly: true,
		Description: "Does not limit uploads. 0 means no limit."},
	{Name: "server.frontend_dir", Label: "Web interface folder", Group: groupServer, Type: SettingString, FileOnly: true,
		Description: "Where the built web interface is served from."},
	{Name: "database.path", Label: "Database", Group: groupServer, Type: SettingString, FileOnly: true,
		Description: "The library's database. Settings changed here are kept in it."},

	{Name: "auth.enabled", Label: "Require sign-in", Group: groupSecurity, Type: SettingBool, FileOnly: true,
		Description: "When off, anyone who can reach the server has full access."},
	{Name: "auth.session_ttl", Label: "Session length", Group: groupSecurity, Type: SettingString, FileOnly: true,
		Description: "How long a sign-in lasts."},
	{Name: "auth.cookie_name", Label: "Cookie name", Group: groupSecurity, Type: SettingString, FileOnly: true,
		Description: "Name of the session cookie."},
	{Name: "auth.cookie_secure", Label: "Secure cookie", Group: groupSecurity, Type: SettingChoice, Choices: []string{"auto", "true", "false"}, FileOnly: true,
		Description: "Whether the session cookie is only sent over HTTPS."},
	{Name: "auth.cookie_same_site", Label: "SameSite cookie", Group: groupSecurity, Type: SettingChoice, Choices: []string{"lax", "strict", "none"}, FileOnly: true,
		Description: "Whether the session cookie is sent from other sites."},
	{Name: "auth.allow_unsafe_no_auth_non_loopback", Label: "Allow network access without sign-in", Group: groupSecurity, Type: SettingBool, FileOnly: true,
		Description: "Only for trusted development environments."},
	{Name: "encryption.enabled", Label: "Encryption", Group: groupSecurity, Type: SettingBool, FileOnly: true,
		Description: "Encrypt the database, uploads and thumbnails on disk."},
	{Name: "encryption.key_file", Label: "Key file", Group: groupSecurity, Type: SettingString, FileOnly: true,
		Description: "File holding the encryption key. Empty when the key comes from the environment."},
	{Name: "encryption.opaque_url_state", Label: "Hide searches in URLs", Group: groupSecurity, Type: SettingBool, FileOnly: true,
		Description: "With encryption on, keep searches out of the address bar and history."},

	{Name: "media.cache_dir", Label: "Cache folder", Group: groupMedia, Type: SettingString, FileOnly: true,
		Description: "Where thumbnails and previews are kept. Empty uses the standard location."},
	{Name: "tools.ffmpeg_path", Label: "ffmpeg", Group: groupMedia, Type: SettingString, FileOnly: true,
		Description: "Program used for video thumbnails."},
	{Name: "tools.ffprobe_path", Label: "ffprobe", Group: groupMedia, Type: SettingString, FileOnly: true,
		Description: "Program used to read media details."},
}

func findSetting(name string) (settingDefinition, bool) {
	for _, definition := range settingDefinitions {
		if definition.Name == name {
			return definition, true
		}
	}
	return settingDefinition{}, false
}

// settingField finds an option's field in cfg by its YAML path.
func settingField(cfg *Config, name string) reflect.Value {
	value := reflect.ValueOf(cfg).Elem()
	for _, part := range strings.Split(name, ".") {
		found := false
		for i := 0; i < value.NumField(); i++ {
			if value.Type().Field(i).Tag.Get("yaml") == part {
				value, found = value.Field(i), true
				break
			}
		}
		if !found {
			return reflect.Value{}
		}
	}
	return value
}

// settingValue is the option's value as the settings page shows it.
func settingValue(cfg Config, name string) any {
	if name == "ui.font_style" && isBooruUITheme(cfg.UI.Theme) && !cfg.UI.FontStyleConfigured {
		// The theme's own typography is in use, not the default preset.
		return ""
	}
	field := settingField(&cfg, name)
	if field.Kind() == reflect.Slice && field.IsNil() {
		return reflect.MakeSlice(field.Type(), 0, 0).Interface()
	}
	return field.Interface()
}

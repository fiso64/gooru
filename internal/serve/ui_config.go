package serve

import "net/http"

const (
	UICapabilityPreviewImages = "preview_images"
	UICapabilitySmartSearch   = "smart_search"
	// Nobody has decided yet whether to use smart search.
	UICapabilitySmartSearchOffer = "smart_search_offer"
)

type UIConfigResponse struct {
	UITheme                  string   `json:"ui_theme"`
	AccentColor              string   `json:"accent_color,omitempty"`
	FontStyle                string   `json:"font_style"`
	FontStyleConfigured      bool     `json:"font_style_configured"`
	LoadFullMediaByDefault   bool     `json:"load_full_media_by_default"`
	FullscreenMediaByDefault bool     `json:"fullscreen_media_by_default"`
	ImmersiveViewer          bool     `json:"immersive_viewer"`
	ImmersiveFullscreen      bool     `json:"immersive_fullscreen"`
	ImmersiveBackground      string   `json:"immersive_background"`
	HoverPlayVideos          bool     `json:"hover_play_videos"`
	HoverPlayGIFs            bool     `json:"hover_play_gifs"`
	ViewerFitMode            string   `json:"viewer_fit_mode"`
	ViewerActualSizeFitCap   bool     `json:"viewer_actual_size_fit_cap"`
	ViewerScaling            string   `json:"viewer_scaling"`
	GridSize                 int      `json:"grid_size"`
	GridType                 string   `json:"grid_type"`
	PaginationMode           string   `json:"pagination_mode"`
	ItemsPerPage             int      `json:"items_per_page"`
	ThumbnailSizes           []int    `json:"thumbnail_sizes"`
	ProtectedMode            bool     `json:"protected_mode"`
	OpaqueURLState           bool     `json:"opaque_url_state"`
	Capabilities             []string `json:"capabilities"`
}

func (s *Server) handleUIConfig(w http.ResponseWriter, r *http.Request) {
	capabilities := make([]string, 0, 1)
	if s.config().Media.PreviewEnabled {
		capabilities = append(capabilities, UICapabilityPreviewImages)
	}
	if s.smartSearch.enabled() {
		capabilities = append(capabilities, UICapabilitySmartSearch)
	} else if s.smartSearch.available() && s.configuration.unanswered("smart_search.enabled") {
		capabilities = append(capabilities, UICapabilitySmartSearchOffer)
	}
	writeJSON(w, http.StatusOK, UIConfigResponse{
		UITheme:                  s.config().UI.Theme,
		AccentColor:              s.config().UI.AccentColor,
		FontStyle:                s.config().UI.FontStyle,
		FontStyleConfigured:      s.config().UI.FontStyleConfigured,
		LoadFullMediaByDefault:   s.config().UI.LoadFullMediaByDefault,
		FullscreenMediaByDefault: s.config().UI.FullscreenMediaByDefault,
		ImmersiveViewer:          s.config().UI.ImmersiveViewer,
		ImmersiveFullscreen:      s.config().UI.ImmersiveFullscreen,
		ImmersiveBackground:      s.config().UI.ImmersiveBackground,
		HoverPlayVideos:          s.config().UI.HoverPlayVideos,
		HoverPlayGIFs:            s.config().UI.HoverPlayGIFs,
		ViewerFitMode:            s.config().UI.ViewerFitMode,
		ViewerActualSizeFitCap:   s.config().UI.ViewerActualSizeFitCap,
		ViewerScaling:            s.config().UI.ViewerScaling,
		GridSize:                 s.config().UI.GridSize,
		GridType:                 s.config().UI.GridType,
		PaginationMode:           s.config().UI.PaginationMode,
		ItemsPerPage:             s.config().UI.ItemsPerPage,
		ThumbnailSizes:           s.config().Media.ThumbnailSizes,
		ProtectedMode:            s.cfg.Encryption.Enabled,
		OpaqueURLState:           s.cfg.Encryption.Enabled && s.cfg.Encryption.OpaqueURLState,
		Capabilities:             capabilities,
	})
}

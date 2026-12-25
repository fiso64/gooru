package serve

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"

	"gooru.local/types"
)

const hiddenTagsSetting = "ui.hidden_tags"

type tagRenameLibrary interface {
	RenameTag(oldName, newName string) error
	MergeTag(oldName, newName string) error
}

func (l *GooruLibrary) RenameTag(oldName, newName string) error {
	return l.client.RenameTag(oldName, newName)
}

func (l *GooruLibrary) MergeTag(oldName, newName string) error {
	return l.client.MergeTag(oldName, newName)
}

type TagRenameRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Merge allows To to be another tag, which From is merged into.
	Merge bool `json:"merge"`
}

type tagRenames struct{ sync.Mutex }

func (s *Server) handleRenameTag(w http.ResponseWriter, r *http.Request) {
	library, ok := s.library.(tagRenameLibrary)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "service_unavailable", "tag renaming is not configured", nil)
		return
	}
	var request TagRenameRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "request body must be valid JSON", nil)
		return
	}
	request.From, request.To = strings.TrimSpace(request.From), strings.TrimSpace(request.To)

	s.tagRenames.Lock()
	defer s.tagRenames.Unlock()
	// Tags are hidden by name. Hide the new name before it exists, so the files
	// never show up in between.
	hidden := s.config().UI.HiddenTags
	carryHidden := request.From != request.To && slices.Contains(hidden, request.From) && !slices.Contains(hidden, request.To)
	if carryHidden {
		if err := s.setHiddenTags(append(slices.Clone(hidden), request.To)); err != nil {
			var refused *SettingError
			switch {
			case errors.Is(err, errSettingsUnavailable), errors.Is(err, ErrSettingsConfigOnly), errors.As(err, &refused) && refused.Locked:
				writeError(w, http.StatusConflict, "hidden_tag_locked", "this tag is hidden in the config file; add the new name to ui.hidden_tags there first, so its files stay hidden", nil)
			case errors.As(err, &refused):
				writeError(w, http.StatusBadRequest, "invalid_tag", err.Error(), nil)
			default:
				slog.Error("failed to keep renamed tag hidden", "error", err)
				writeError(w, http.StatusInternalServerError, "internal_error", "failed to rename tag", nil)
			}
			return
		}
	}

	apply := library.RenameTag
	if request.Merge {
		apply = library.MergeTag
	}
	err := apply(request.From, request.To)
	if carryHidden {
		// Drop whichever name is not in use now. A leftover hides nothing else.
		unused := request.From
		if err != nil {
			unused = request.To
		}
		remaining := slices.DeleteFunc(slices.Clone(s.config().UI.HiddenTags), func(tag string) bool { return tag == unused })
		if cleanupErr := s.setHiddenTags(remaining); cleanupErr != nil {
			slog.Warn("failed to remove unused hidden tag after rename", "error", cleanupErr)
		}
	}
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, types.ErrInvalidTag):
		writeError(w, http.StatusBadRequest, "invalid_tag", err.Error(), nil)
	case errors.Is(err, types.ErrTagExists):
		writeError(w, http.StatusConflict, "tag_exists", err.Error(), nil)
	case errors.Is(err, types.ErrTagNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error(), nil)
	default:
		slog.Error("failed to rename tag", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to rename tag", nil)
	}
}

var errSettingsUnavailable = errors.New("settings are not available")

func (s *Server) setHiddenTags(tags []string) error {
	if s.configuration == nil {
		return errSettingsUnavailable
	}
	value, err := json.Marshal(tags)
	if err != nil {
		return err
	}
	return s.configuration.Update([]SettingChange{{Name: hiddenTagsSetting, Value: value}})
}

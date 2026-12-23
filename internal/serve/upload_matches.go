package serve

import (
	"log/slog"
	"net/http"

	"gooru.local/types"
)

const maxUploadMatchValues = 10_000

// uploadMatchRequest asks which files are in the library already, before any
// of them is uploaded. Sizes come first: most files are ruled out by them, and
// only the others need to be read for their hash.
type uploadMatchRequest struct {
	Sizes  []int64  `json:"sizes"`
	Hashes []string `json:"hashes"`
}

type uploadMatchResponse struct {
	HashingStrategy types.HashingStrategy `json:"hashing_strategy"`
	Sizes           []int64               `json:"sizes"`
	Files           []uploadMatchDTO      `json:"files"`
}

type uploadMatchDTO struct {
	ContentID string   `json:"content_id"`
	ID        string   `json:"id"`
	Tags      []string `json:"tags"`
}

type uploadMatchLibrary interface {
	MatchUploads(sizes []int64, hashes []string) (uploadMatchResponse, error)
}

func (l *GooruLibrary) MatchUploads(sizes []int64, hashes []string) (uploadMatchResponse, error) {
	response := uploadMatchResponse{Files: []uploadMatchDTO{}}
	var err error
	if response.HashingStrategy, err = l.client.HashingStrategy(); err != nil {
		return uploadMatchResponse{}, err
	}
	if response.Sizes, err = l.client.GetTrackedSizes(sizes); err != nil {
		return uploadMatchResponse{}, err
	}
	files, err := l.client.GetFileInfosByContentHashes(hashes)
	if err != nil {
		return uploadMatchResponse{}, err
	}
	for hash, file := range files {
		response.Files = append(response.Files, uploadMatchDTO{ContentID: hash, ID: file.PublicID, Tags: nonNilStrings(file.Tags)})
	}
	return response, nil
}

func (s *Server) handleUploadMatches(w http.ResponseWriter, r *http.Request) {
	library, ok := s.library.(uploadMatchLibrary)
	if !ok {
		writeError(w, http.StatusNotImplemented, "not_supported", "the library cannot look up uploads", nil)
		return
	}
	var request uploadMatchRequest
	if err := decodeSingleJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "request body must be valid JSON", nil)
		return
	}
	if len(request.Sizes) > maxUploadMatchValues || len(request.Hashes) > maxUploadMatchValues {
		writeError(w, http.StatusBadRequest, "invalid_request", "too many sizes or hashes in one request", nil)
		return
	}
	response, err := library.MatchUploads(request.Sizes, request.Hashes)
	if err != nil {
		slog.Error("failed to look up uploads", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to look up the files", nil)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

package serve

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"gooru.local/types"
)

func matchUploads(t *testing.T, server *Server, request uploadMatchRequest) uploadMatchResponse {
	t.Helper()
	body, _ := json.Marshal(request)
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/upload-matches", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("match uploads: %d %s", rec.Code, rec.Body)
	}
	var response uploadMatchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	return response
}

func TestUploadMatchesFindsFilesBySizeAndHash(t *testing.T) {
	for name, encrypted := range map[string]bool{"plain": false, "encrypted": true} {
		t.Run(name, func(t *testing.T) {
			server, client, uploads := newReplaceTestServer(t, encrypted)
			content := []byte("some text in the library")
			file := uploadForReplace(t, server, client, uploads, "a.txt", content, "one", "two")
			size := int64(len(content))

			sizes := matchUploads(t, server, uploadMatchRequest{Sizes: []int64{size, size + 1}})
			if sizes.HashingStrategy != types.StrategyFull || !reflect.DeepEqual(sizes.Sizes, []int64{size}) || len(sizes.Files) != 0 {
				t.Fatalf("size matches = %+v", sizes)
			}
			hashes := matchUploads(t, server, uploadMatchRequest{Hashes: []string{file.ContentID, "unknown"}})
			want := []uploadMatchDTO{{ContentID: file.ContentID, ID: file.ID, Tags: file.Tags}}
			if !reflect.DeepEqual(hashes.Files, want) || len(file.Tags) != 2 {
				t.Fatalf("hash matches = %+v, want %+v", hashes.Files, want)
			}
		})
	}
}

func TestUploadMatchesRejectsHugeRequests(t *testing.T) {
	server, _, _ := newReplaceTestServer(t, false)
	body, _ := json.Marshal(uploadMatchRequest{Sizes: make([]int64, maxUploadMatchValues+1)})
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/upload-matches", bytes.NewReader(body)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestDuplicateUploadReportsTheTagsOfTheLibraryFile(t *testing.T) {
	server, client, uploads := newReplaceTestServer(t, false)
	content := []byte("same text twice")
	uploadForReplace(t, server, client, uploads, "a.txt", content, "one")
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, uploadBinaryRequest(t, map[string][]byte{"b.txt": content}, []string{"two"}))
	var response UploadImportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Files) != 1 {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	if got := response.Files[0]; got.Status != "duplicate_existing" || !reflect.DeepEqual(got.Tags, []string{"one", "two"}) {
		t.Fatalf("duplicate = %+v", got)
	}
}

package serve

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"gooru.local/types"
)

func TestOriginalIsCachedOnlyUnderTheAddressOfItsContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.jpg")
	if err := os.WriteFile(path, []byte("picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	file := types.FileInfo{Path: path, Hash: "h", Size: info.Size(), ModTime: info.ModTime().Unix(), PublicID: "file_a"}
	service := NewMediaService(Config{Media: MediaConfig{CacheDir: t.TempDir()}})
	get := func(file types.FileInfo, version string) string {
		response := httptest.NewRecorder()
		service.ServeContent(response, httptest.NewRequest(http.MethodGet, "/api/v1/files/file_a/content?v="+version, nil), file)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d", response.Code)
		}
		return response.Header().Get("Cache-Control")
	}
	if got := get(file, service.contentVersion(file)); got != "private, max-age=31536000, immutable" {
		t.Errorf("current address: Cache-Control = %q", got)
	}
	if got := get(file, "old"); got != "" {
		t.Errorf("other address: Cache-Control = %q", got)
	}
	changed := file
	changed.Size++
	if got := get(changed, service.contentVersion(changed)); got != "" {
		t.Errorf("file changed behind the library: Cache-Control = %q", got)
	}
}

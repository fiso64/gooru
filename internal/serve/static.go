package serve

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

func (s *Server) handleFrontend(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "not_found", "route not found", nil)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", nil)
		return
	}
	root := strings.TrimSpace(s.cfg.Server.FrontendDir)
	if root == "" {
		writeError(w, http.StatusNotFound, "not_found", "resource not found", nil)
		return
	}

	assetPath := cleanAssetPath(r.URL.Path)
	if serveStaticFile(w, r, root, assetPath) {
		return
	}
	if strings.Contains(filepath.Base(assetPath), ".") {
		writeError(w, http.StatusNotFound, "not_found", "resource not found", nil)
		return
	}
	if serveStaticFile(w, r, root, "index.html") {
		return
	}
	writeError(w, http.StatusNotFound, "not_found", "resource not found", nil)
}

func cleanAssetPath(urlPath string) string {
	clean := strings.TrimPrefix(path.Clean("/"+urlPath), "/")
	if clean == "." || clean == "" {
		return "index.html"
	}
	return clean
}

func serveStaticFile(w http.ResponseWriter, r *http.Request, root string, assetPath string) bool {
	filename, ok := safeJoin(root, assetPath)
	if !ok {
		return false
	}
	file, err := os.Open(filename)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		return false
	}
	if assetPath == "index.html" {
		w.Header().Set("Cache-Control", "no-cache")
		data, err := os.ReadFile(filename)
		if err != nil {
			return false
		}
		sum := sha256.Sum256(data)
		w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
		// index.html is mutable across frontend deployments. Its content-derived
		// ETag is authoritative; omitting Last-Modified avoids treating equal
		// mtimes from reproducible/store builds as proof that content is unchanged.
		http.ServeContent(w, r, info.Name(), time.Time{}, bytes.NewReader(data))
		return true
	} else if strings.HasPrefix(assetPath, "_app/immutable/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=300")
	}
	if compressed := openCompressed(w, r, root, assetPath); compressed != nil {
		defer compressed.Close()
		http.ServeContent(w, r, info.Name(), info.ModTime(), compressed)
		return true
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
	return true
}

// openCompressed returns the copy of an asset that the frontend build compressed,
// if there is one the browser accepts, and sets the headers for it.
func openCompressed(w http.ResponseWriter, r *http.Request, root, assetPath string) *os.File {
	accepted := strings.ToLower(r.Header.Get("Accept-Encoding"))
	for _, encoding := range []struct{ name, extension string }{{"br", ".br"}, {"gzip", ".gz"}} {
		if !acceptsEncoding(accepted, encoding.name) {
			continue
		}
		filename, ok := safeJoin(root, assetPath+encoding.extension)
		if !ok {
			continue
		}
		file, err := os.Open(filename)
		if err != nil {
			continue
		}
		contentType := mime.TypeByExtension(filepath.Ext(assetPath))
		if contentType == "" {
			// Otherwise the type would be guessed from the compressed bytes.
			_ = file.Close()
			return nil
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Encoding", encoding.name)
		w.Header().Add("Vary", "Accept-Encoding")
		return file
	}
	return nil
}

func acceptsEncoding(accepted, name string) bool {
	for _, part := range strings.Split(accepted, ",") {
		encoding, quality, _ := strings.Cut(part, ";")
		if strings.TrimSpace(encoding) == name {
			return !strings.HasPrefix(strings.ReplaceAll(quality, " ", ""), "q=0") || strings.Contains(quality, "0.")
		}
	}
	return false
}

func safeJoin(root string, assetPath string) (string, bool) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	filename := filepath.Join(rootAbs, filepath.FromSlash(assetPath))
	fileAbs, err := filepath.Abs(filename)
	if err != nil {
		return "", false
	}
	if fileAbs != rootAbs && !strings.HasPrefix(fileAbs, rootAbs+string(filepath.Separator)) {
		return "", false
	}

	rootResolved, err := filepath.EvalSymlinks(filepath.Clean(rootAbs))
	if err != nil {
		return "", false
	}
	fileResolved, err := filepath.EvalSymlinks(filepath.Clean(fileAbs))
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(rootResolved, fileResolved)
	if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return fileResolved, true
}

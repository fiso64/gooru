package serve

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"gooru.local/internal/filesource"
)

// Files downloaded from pasted links wait here until they are uploaded or
// dropped. The page releases what it no longer shows, also when it is closed or
// reloaded. The expiry only covers pages that could not do that, and a restart
// clears everything.
const (
	urlImportDirName = ".gooru-url-imports"
	urlImportTTL     = 24 * time.Hour
	maxURLImports    = 1000

	urlImportHeaderTimeout    = 30 * time.Second
	urlImportStallTimeout     = 60 * time.Second
	urlImportProgressInterval = 250 * time.Millisecond

	// An upload part of this type holds the id of a downloaded file instead of
	// the file itself.
	urlImportPartType = "application/vnd.gooru.url-import"
)

type urlImport struct {
	id      string
	ownerID string
	name    string
	path    string
	size    int64
	kind    string
	modTime time.Time
	tags    []string
	expiry  *time.Timer
}

type urlImportStore struct {
	mu      sync.Mutex
	entries map[string]*urlImport
	// downloading counts files on their way, which are not among the entries yet.
	downloading int
	client      *http.Client
	files       func(dir string) (*filesource.Resolver, error)
}

func newURLImportStore(cfg Config) *urlImportStore {
	store := &urlImportStore{
		entries: make(map[string]*urlImport),
		client:  newURLImportClient(requirePublicAddress),
		files:   func(string) (*filesource.Resolver, error) { return filesource.NewFilesystem(), nil },
	}
	if cfg.Encryption.Enabled {
		store.files = func(dir string) (*filesource.Resolver, error) {
			return filesource.NewProtected(cfg.Encryption.Key, []string{dir})
		}
	}
	return store
}

// reserve makes room for a file before it is downloaded.
func (s *urlImportStore) reserve() (release func(), err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.entries)+s.downloading >= maxURLImports {
		return nil, urlImportError{http.StatusConflict, "too_many_url_imports", "too many downloaded files are waiting to be uploaded"}
	}
	s.downloading++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.downloading--
	}, nil
}

func (s *urlImportStore) add(entry *urlImport) error {
	id := make([]byte, 24)
	if _, err := rand.Read(id); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry.id = base64.RawURLEncoding.EncodeToString(id)
	s.entries[entry.id] = entry
	entry.expiry = time.AfterFunc(urlImportTTL, func() { s.remove(entry.ownerID, entry.id) })
	return nil
}

// get returns a downloaded file and puts off its expiry.
func (s *urlImportStore) get(ownerID, id string) (*urlImport, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[id]
	if !ok || entry.ownerID != ownerID {
		return nil, false
	}
	entry.expiry.Reset(urlImportTTL)
	return entry, true
}

func (s *urlImportStore) remove(ownerID, id string) {
	s.mu.Lock()
	entry, ok := s.entries[id]
	if ok && entry.ownerID == ownerID {
		delete(s.entries, id)
		entry.expiry.Stop()
	}
	s.mu.Unlock()
	if ok && entry.ownerID == ownerID {
		if err := os.Remove(entry.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("failed to remove downloaded file", "error", err)
		}
	}
}

// removeLeftoverURLImports clears files a previous run left behind. Nothing
// refers to them any more, because the list of downloads is kept in memory.
func removeLeftoverURLImports(targets []UploadTarget) {
	for _, target := range targets {
		if strings.TrimSpace(target.Path) == "" {
			continue
		}
		if err := os.RemoveAll(filepath.Join(target.Path, urlImportDirName)); err != nil {
			slog.Warn("failed to remove leftover downloads", "error", err)
		}
	}
}

func prepareURLImportDir(root string) (string, error) {
	dir := filepath.Join(root, urlImportDirName)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("download directory is not a directory")
	}
	return dir, nil
}

type urlImportError struct {
	status  int
	code    string
	message string
}

func (e urlImportError) Error() string { return e.message }

func downloadError(format string, args ...any) urlImportError {
	return urlImportError{http.StatusBadGateway, "download_failed", fmt.Sprintf(format, args...)}
}

var (
	errPrivateAddress   = errors.New("address is not public")
	errDownloadStalled  = errors.New("download stalled")
	errURLImportTooBig  = urlImportError{http.StatusRequestEntityTooLarge, "payload_too_large", "the file is larger than the upload limit"}
	errURLImportNoMedia = urlImportError{http.StatusUnprocessableEntity, "not_media", "the link does not lead to an image, video, audio file or comic"}
)

func newURLImportClient(check func(network, address string, _ syscall.RawConn) error) *http.Client {
	return &http.Client{Transport: &http.Transport{
		// The address check must see the real destination, so no proxy.
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second, Control: check}).DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: urlImportHeaderTimeout,
		IdleConnTimeout:       30 * time.Second,
		MaxIdleConns:          10,
	}}
}

// requirePublicAddress keeps links, and redirects, from reaching this computer
// or its network. It runs after name resolution, on the address dialed.
func requirePublicAddress(_, address string, _ syscall.RawConn) error {
	parsed, err := netip.ParseAddrPort(address)
	if err != nil || !isPublicAddress(parsed.Addr()) {
		return errPrivateAddress
	}
	return nil
}

var nonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT, also used by VPNs
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), // these three can embed private IPv4 addresses
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2002::/16"),
}

func isPublicAddress(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	if !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return false
	}
	for _, prefix := range nonPublicPrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

type urlImportRequest struct {
	URL string `json:"url"`
}

type urlImportReleaseRequest struct {
	IDs []string `json:"ids"`
}

type URLImportDTO struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	Type       string `json:"type"`
	ModifiedMS int64  `json:"modified_ms,omitempty"`
	// From the post the link led to, for the user to look over.
	Tags []string `json:"tags,omitempty"`
	// Tells whether the library has the file already.
	ContentID string `json:"content_id,omitempty"`
}

// urlImportEvent is one line of the response to a download request.
type urlImportEvent struct {
	Name     string        `json:"name,omitempty"`
	Received int64         `json:"received,omitempty"`
	Total    int64         `json:"total,omitempty"`
	File     *URLImportDTO `json:"file,omitempty"`
	Error    *APIError     `json:"error,omitempty"`
}

func (s *Server) handleURLImports(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		s.handleURLImportDownload(w, r)
	case http.MethodDelete:
		var request urlImportReleaseRequest
		if err := decodeSingleJSON(r, &request); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "request body must be valid JSON", nil)
			return
		}
		for _, id := range request.IDs {
			s.urlImports.remove(fileSelectionOwnerID(r), id)
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Allow", "POST, DELETE")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", nil)
	}
}

func (s *Server) handleURLImportDownload(w http.ResponseWriter, r *http.Request) {
	var request urlImportRequest
	if err := decodeSingleJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "request body must be valid JSON", nil)
		return
	}
	target, err := s.uploadTarget("")
	if err != nil {
		writeError(w, http.StatusForbidden, "uploads_disabled", err.Error(), nil)
		return
	}
	release, err := s.urlImports.reserve()
	if err != nil {
		writeError(w, http.StatusConflict, "too_many_url_imports", err.Error(), nil)
		return
	}
	defer release()
	// The other site may take longer to answer than the write timeout allows.
	// Each write sets its own deadline again.
	controller := http.NewResponseController(w)
	_ = controller.SetWriteDeadline(time.Time{})

	streaming := false
	send := func(event urlImportEvent) {
		if !streaming {
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.Header().Set("Cache-Control", "no-store")
			streaming = true
		}
		_ = json.NewEncoder(w).Encode(event)
		_ = controller.Flush()
	}
	entry, err := s.downloadURLImport(r.Context(), target, strings.TrimSpace(request.URL), send)
	if err == nil {
		entry.ownerID = fileSelectionOwnerID(r)
		if err = s.urlImports.add(entry); err != nil {
			_ = os.Remove(entry.path)
		}
	}
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		var known urlImportError
		if !errors.As(err, &known) {
			slog.Error("failed to store downloaded file", "error", err)
			known = urlImportError{http.StatusInternalServerError, "internal_error", "failed to store the downloaded file"}
		}
		if streaming {
			send(urlImportEvent{Error: &APIError{Code: known.code, Message: known.message}})
		} else {
			writeError(w, known.status, known.code, known.message, nil)
		}
		return
	}
	file := &URLImportDTO{ID: entry.id, Name: entry.name, Size: entry.size, Type: entry.kind, Tags: entry.tags, ContentID: s.hashURLImport(entry.path)}
	if !entry.modTime.IsZero() {
		file.ModifiedMS = entry.modTime.UnixMilli()
	}
	send(urlImportEvent{File: file})
	if r.Context().Err() != nil {
		s.urlImports.remove(entry.ownerID, entry.id)
	}
}

func (s *Server) downloadURLImport(ctx context.Context, target UploadTarget, address string, send func(urlImportEvent)) (*urlImport, error) {
	parsed, err := url.Parse(address)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return nil, urlImportError{http.StatusBadRequest, "invalid_url", "enter a link that starts with http:// or https://"}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	post, err := s.booruPost(ctx, parsed)
	if err != nil {
		return nil, err
	}
	address = parsed.String()
	if post != nil {
		address = post.fileURL
	}
	request, err := newURLImportRequest(ctx, address)
	if err != nil {
		return nil, err
	}
	if post != nil {
		// Gelbooru only gives files to its own pages.
		request.Header.Set("Referer", post.page)
	}
	response, err := s.urlImports.client.Do(request)
	if err != nil {
		return nil, describeDownloadError(err)
	}
	defer response.Body.Close()
	if err := checkDownloadStatus(response); err != nil {
		return nil, err
	}
	limit := s.config().Uploads.MaxFileSizeBytes
	if limit > 0 && response.ContentLength > limit {
		return nil, errURLImportTooBig
	}

	stall := time.AfterFunc(urlImportStallTimeout, func() { cancel(errDownloadStalled) })
	defer stall.Stop()
	body := bufio.NewReader(response.Body)
	head, err := body.Peek(512)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, describeReadError(ctx)
	}
	name := urlImportName(response)
	if post != nil {
		name = post.name + path.Ext(name)
	}
	kind, ok := urlImportType(head, response.Header.Get("Content-Type"), name)
	if !ok {
		return nil, errURLImportNoMedia
	}
	name, err = safeUploadName(urlImportNameForType(name, kind))
	if err != nil {
		return nil, errURLImportNoMedia
	}

	dir, err := prepareURLImportDir(target.Path)
	if err != nil {
		return nil, err
	}
	dst, err := os.CreateTemp(dir, "download-*")
	if err != nil {
		return nil, err
	}
	total := max(response.ContentLength, 0)
	send(urlImportEvent{Name: name, Total: total})
	source := &urlImportBody{source: body, onRead: func(received int64) {
		stall.Reset(urlImportStallTimeout)
		send(urlImportEvent{Received: received, Total: total})
	}, touch: func() { stall.Reset(urlImportStallTimeout) }, reported: time.Now()}
	size, copyErr := s.persistUploadedFile(dst, source)
	closeErr := dst.Close()
	if copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		_ = os.Remove(dst.Name())
		switch {
		case errors.Is(copyErr, errUploadTooLarge):
			return nil, errURLImportTooBig
		case source.failed:
			return nil, describeReadError(ctx)
		}
		return nil, copyErr
	}
	entry := &urlImport{name: name, path: dst.Name(), size: size, kind: kind}
	if modified, err := http.ParseTime(response.Header.Get("Last-Modified")); err == nil {
		entry.modTime = modified
	}
	if post != nil {
		entry.tags = post.libraryTags(s.config().Uploads.BooruTags)
	}
	return entry, nil
}

// hashURLImport returns the content hash of a download, or nothing if it could
// not be computed: the upload itself finds duplicates too.
func (s *Server) hashURLImport(path string) string {
	library, ok := s.library.(*GooruLibrary)
	if !ok {
		return ""
	}
	files, err := s.urlImports.files(filepath.Dir(path))
	if err != nil {
		return ""
	}
	source, err := files.Open(path)
	if err != nil {
		return ""
	}
	defer source.Close()
	hash, err := library.client.HashContent(source, source.Size())
	if err != nil {
		return ""
	}
	return hash
}

func newURLImportRequest(ctx context.Context, address string) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, urlImportError{http.StatusBadRequest, "invalid_url", "the link is not valid"}
	}
	// Sites behind Cloudflare let this through, but not the name of a browser.
	request.Header.Set("User-Agent", "Mozilla/5.0 (compatible; Gooru)")
	request.Header.Set("Accept", "image/*,video/*,audio/*,*/*;q=0.8")
	return request, nil
}

func checkDownloadStatus(response *http.Response) error {
	switch {
	case response.StatusCode == http.StatusOK:
		return nil
	case response.Header.Get("Cf-Mitigated") == "challenge":
		return downloadError("the site only lets browsers in right now")
	case response.StatusCode == http.StatusTooManyRequests:
		return downloadError("the site got too many requests; try again later")
	}
	return downloadError("the site answered %d %s", response.StatusCode, http.StatusText(response.StatusCode))
}

type urlImportBody struct {
	source   io.Reader
	onRead   func(received int64)
	touch    func()
	received int64
	reported time.Time
	failed   bool
}

func (b *urlImportBody) Read(p []byte) (int, error) {
	n, err := b.source.Read(p)
	b.received += int64(n)
	b.failed = err != nil && !errors.Is(err, io.EOF)
	b.touch()
	if time.Since(b.reported) >= urlImportProgressInterval {
		b.reported = time.Now()
		b.onRead(b.received)
	}
	return n, err
}

func describeDownloadError(err error) error {
	var dns *net.DNSError
	var timeout net.Error
	switch {
	case errors.Is(err, errPrivateAddress):
		return urlImportError{http.StatusForbidden, "private_address", "links to this computer or a private network are not allowed"}
	case errors.As(err, &dns) && dns.IsNotFound:
		return downloadError("the site could not be found")
	case errors.As(err, &timeout) && timeout.Timeout():
		return downloadError("the site took too long to answer")
	}
	return downloadError("could not connect to the site")
}

func describeReadError(ctx context.Context) error {
	if errors.Is(context.Cause(ctx), errDownloadStalled) {
		return downloadError("the download stopped responding")
	}
	return downloadError("the connection was lost during the download")
}

func urlImportName(response *http.Response) string {
	if _, params, err := mime.ParseMediaType(response.Header.Get("Content-Disposition")); err == nil && params["filename"] != "" {
		return params["filename"]
	}
	return path.Base(response.Request.URL.Path)
}

// urlImportType decides what a download is. Sites often send a wrong or generic
// type, and answer with a web page where a file was expected, so the content
// comes first. A declared type still settles formats that look alike.
func urlImportType(head []byte, declared, name string) (string, bool) {
	sniffed, _, _ := mime.ParseMediaType(http.DetectContentType(head))
	declared, _, _ = mime.ParseMediaType(declared)
	byName, _, _ := mime.ParseMediaType(mime.TypeByExtension(strings.ToLower(filepath.Ext(name))))
	const comic = "application/vnd.comicbook+zip"
	switch {
	case isMediaType(sniffed):
		if sameTypeClass(declared, sniffed) {
			return declared, true
		}
		return sniffed, true
	case sniffed == "application/ogg":
		if isMediaType(declared) {
			return declared, true
		}
		return "audio/ogg", true
	case sniffed == "application/zip":
		return comic, declared == comic || declared == "application/x-cbz" || byName == comic
	case sniffed == "text/html" || bytes.Contains(bytes.ToLower(head), []byte("<html")):
		return "", false
	case strings.HasPrefix(sniffed, "text/") && declared != "image/svg+xml":
		return "", false
	case isMediaType(declared):
		return declared, true
	case isMediaType(byName):
		return byName, true
	}
	return "", false
}

func isMediaType(value string) bool {
	return strings.HasPrefix(value, "image/") || strings.HasPrefix(value, "video/") || strings.HasPrefix(value, "audio/")
}

func sameTypeClass(a, b string) bool {
	class, _, _ := strings.Cut(b, "/")
	return strings.HasPrefix(a, class+"/")
}

var urlImportExtensions = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif", "image/webp": ".webp", "image/avif": ".avif",
	"image/bmp": ".bmp", "image/svg+xml": ".svg", "video/mp4": ".mp4", "video/webm": ".webm", "video/x-matroska": ".mkv",
	"video/quicktime": ".mov", "audio/mpeg": ".mp3", "audio/mp4": ".m4a", "audio/ogg": ".ogg", "audio/flac": ".flac",
	"audio/wav": ".wav", "audio/wave": ".wav", "application/vnd.comicbook+zip": ".cbz",
}

// urlImportNameForType makes a usable file name: the library recognizes files
// by extension, which links like /media/abc?format=jpg do not have.
func urlImportNameForType(name, kind string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"|?*`, r) {
			return '_'
		}
		return r
	}, strings.ToValidUTF8(name, "_"))
	name = strings.TrimLeft(strings.TrimSpace(name), "./\\")
	if name == "" {
		name = "download"
	}
	ext := filepath.Ext(name)
	byName, _, _ := mime.ParseMediaType(mime.TypeByExtension(strings.ToLower(ext)))
	if byName == "" || !sameTypeClass(byName, kind) {
		ext = urlImportExtensions[kind]
		if ext == "" {
			if known, _ := mime.ExtensionsByType(kind); len(known) > 0 {
				ext = known[0]
			}
		}
		name += ext
	}
	base := strings.TrimSuffix(name, ext)
	for len(base) > 150 {
		runes := []rune(base)
		base = string(runes[:len(runes)-1])
	}
	return base + ext
}

func (s *Server) handleURLImportContent(w http.ResponseWriter, r *http.Request) {
	id, isContent := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/url-imports/"), "/content")
	entry, ok := s.urlImports.get(fileSelectionOwnerID(r), id)
	if !isContent || !ok {
		writeError(w, http.StatusNotFound, "not_found", "downloaded file not found", nil)
		return
	}
	files, err := s.urlImports.files(filepath.Dir(entry.path))
	if err == nil {
		var source *filesource.Source
		if source, err = files.Open(entry.path); err == nil {
			defer source.Close()
			w.Header().Set("Content-Type", entry.kind)
			w.Header().Set("Cache-Control", "private, no-cache")
			// The content comes from another site and must not act as part of ours.
			w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; sandbox")
			http.ServeContent(w, r, "", source.ModTime(), source)
			return
		}
	}
	slog.Error("failed to open downloaded file", "error", err)
	writeError(w, http.StatusInternalServerError, "internal_error", "failed to open the downloaded file", nil)
}

// receiveUploadPart stages one file of an upload: sent by the browser, or
// downloaded from a link before.
func (s *Server) receiveUploadPart(r *http.Request, target UploadTarget, name string, part *multipart.Part) (streamedUpload, error) {
	if kind, _, _ := mime.ParseMediaType(part.Header.Get("Content-Type")); kind != urlImportPartType {
		return s.streamUploadPart(target, name, part)
	}
	id, err := io.ReadAll(io.LimitReader(part, 256))
	if err != nil {
		return streamedUpload{}, uploadFileError{name: name, err: err}
	}
	entry, ok := s.urlImports.get(fileSelectionOwnerID(r), string(id))
	if !ok {
		return streamedUpload{name: name, status: "error", error: "the downloaded file is gone, paste the link again"}, nil
	}
	staged := filepath.Join(target.Path, ".gooru-upload-"+rand.Text())
	if err := os.Link(entry.path, staged); err == nil {
		return streamedUpload{name: entry.name, path: staged, size: entry.size}, nil
	}
	// Some filesystems have no hard links.
	files, err := s.urlImports.files(filepath.Dir(entry.path))
	if err != nil {
		return streamedUpload{}, uploadFileError{name: name, err: errors.New("failed to read the downloaded file")}
	}
	source, err := files.Open(entry.path)
	if err != nil {
		return streamedUpload{}, uploadFileError{name: name, err: errors.New("failed to read the downloaded file")}
	}
	defer source.Close()
	return s.streamUploadPart(target, entry.name, source)
}

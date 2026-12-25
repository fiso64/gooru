package serve

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"image"
	"image/jpeg"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/image/draw"
	"gooru.local/types"
)

// searchEngine is a reverse image search that takes an image from a browser,
// either from a plain form or through an upload address.
type searchEngine struct {
	ID     string
	Name   string
	Action string
	// Field takes the image: as a file, or as Base64 text for engines whose own
	// page sends it that way.
	Field  string
	Base64 bool
	// Hosts the form may lead to. Browsers check redirects against them too.
	Hosts []string
	// Upload takes the image as the request body instead of the form and answers
	// with an ID, which is appended to Results.
	Upload  string
	Results string
}

var searchEngines = []searchEngine{
	{ID: "saucenao", Name: "SauceNAO", Action: "https://saucenao.com/search.php", Field: "file", Hosts: []string{"https://saucenao.com"}},
	{ID: "iqdb", Name: "IQDB", Action: "https://iqdb.org/", Field: "file", Hosts: []string{"https://iqdb.org"}},
	{ID: "google_lens", Name: "Google Lens", Action: "https://lens.google.com/v3/upload", Field: "encoded_image", Hosts: []string{"https://*.google.com"}},
	{ID: "bing", Name: "Bing", Action: "https://www.bing.com/images/search?view=detailv2&iss=sbiupload&FORM=SBIHMP", Field: "imageBin", Base64: true, Hosts: []string{"https://*.bing.com"}},
	// Yandex also takes a form, but its results page then drops the picture.
	{ID: "yandex", Name: "Yandex", Upload: "https://yandex.com/images-apphost/image-download?cbird=111&images_avatars_size=preview&images_avatars_namespace=images-cbir",
		Results: "https://yandex.com/images/search?rpt=imageview&cbir_id="},
}

func searchEngineIDs() []string {
	ids := make([]string, len(searchEngines))
	for i, engine := range searchEngines {
		ids[i] = engine.ID
	}
	return ids
}

// CustomLink opens another site with details of the viewed file filled in.
type CustomLink struct {
	Name string `yaml:"name" json:"name"`
	URL  string `yaml:"url" json:"url"`
}

const maxCustomLinks = 50

var linkPlaceholder = regexp.MustCompile(`\{([^{}]*)\}`)

func validateCustomLinks(links []CustomLink) error {
	if len(links) > maxCustomLinks {
		return fmt.Errorf("ui.custom_links can have at most %d links", maxCustomLinks)
	}
	for i := range links {
		link := &links[i]
		link.Name, link.URL = strings.TrimSpace(link.Name), strings.TrimSpace(link.URL)
		if link.Name == "" {
			return fmt.Errorf("ui.custom_links[%d]: name is required", i)
		}
		if slices.ContainsFunc(links[:i], func(other CustomLink) bool { return other.Name == link.Name }) {
			return fmt.Errorf("there is more than one link named %q", link.Name)
		}
		for _, match := range linkPlaceholder.FindAllStringSubmatch(link.URL, -1) {
			namespace, isTag := strings.CutPrefix(match[1], "tag:")
			if match[1] != "name" && match[1] != "tags" && (!isTag || namespace == "") {
				return fmt.Errorf("link %q: unknown placeholder %s; use {name}, {tags} or {tag:artist}", link.Name, match[0])
			}
		}
		filled := linkPlaceholder.ReplaceAllString(link.URL, "x")
		parsed, err := url.Parse(filled)
		if err != nil || parsed.Scheme != "http" && parsed.Scheme != "https" || parsed.Hostname() == "" || strings.ContainsAny(filled, "{} \t\r\n") {
			return fmt.Errorf("link %q: enter an address that starts with http:// or https://", link.Name)
		}
		// A file's details must not decide which site is opened.
		authority, _, _ := strings.Cut(strings.SplitN(link.URL, "://", 2)[1], "/")
		authority, _, _ = strings.Cut(authority, "?")
		if strings.Contains(authority, "{") {
			return fmt.Errorf("link %q: placeholders only work after the site's name", link.Name)
		}
	}
	return nil
}

// normalizeChoices returns the chosen values in the order of the choices.
func normalizeChoices(values, choices []string) ([]string, error) {
	wanted := make(map[string]bool, len(values))
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if !slices.Contains(choices, value) {
			return nil, fmt.Errorf("unknown value %q; choose from: %s", value, strings.Join(choices, ", "))
		}
		wanted[value] = true
	}
	chosen := make([]string, 0, len(wanted))
	for _, choice := range choices {
		if wanted[choice] {
			chosen = append(chosen, choice)
		}
	}
	return chosen, nil
}

type SearchEngineDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ExternalLinksResponse struct {
	SearchEngines []SearchEngineDTO `json:"search_engines"`
	CustomLinks   []CustomLink      `json:"custom_links"`
}

// handleExternalLinks is separate from the interface configuration, which can be
// read without signing in: custom links can say a lot about a library.
func (s *Server) handleExternalLinks(w http.ResponseWriter, _ *http.Request) {
	ui := s.config().UI
	response := ExternalLinksResponse{SearchEngines: []SearchEngineDTO{}, CustomLinks: append([]CustomLink{}, ui.CustomLinks...)}
	for _, engine := range searchEngines {
		if slices.Contains(ui.SearchEngines, engine.ID) {
			response.SearchEngines = append(response.SearchEngines, SearchEngineDTO{ID: engine.ID, Name: engine.Name})
		}
	}
	writeJSON(w, http.StatusOK, response)
}

// The page hands a picture of the file to a search engine, the way its own
// upload form would. The picture comes with the page: browsers that protect
// against fingerprinting return noise when a page reads a canvas.
var searchHandoffPage = template.Must(template.New("search").Parse(`<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width">
<title>{{.Engine.Name}}</title>
<style nonce="{{.Nonce}}">
  :root { color-scheme: light dark; }
  body { display: grid; place-items: center; min-height: 90vh; margin: 0; padding: 0 20px; font: 16px system-ui, sans-serif; text-align: center; }
</style>
{{if not .Picture}}<p role="status">There is no picture of this file to search with.</p>
{{else}}<p id="status" role="status">Sending the picture to {{.Engine.Name}}…</p>
<noscript>This page needs JavaScript.</noscript>
{{if not .Engine.Upload}}<form method="post" action="{{.Engine.Action}}" enctype="multipart/form-data" hidden>
  {{if .Engine.Base64}}<input type="hidden" name="{{.Engine.Field}}">{{else}}<input type="file" name="{{.Engine.Field}}">{{end}}
</form>{{end}}
<script nonce="{{.Nonce}}">
  // A JPEG in Base64.
  const picture = {{.Picture}};
  const bytes = () => Uint8Array.from(atob(picture), (character) => character.charCodeAt(0));

  {{if .Engine.Upload}}
  // Runs in a sandboxed frame, whose requests do not tell where Gooru is.
  function relay() {
    addEventListener('message', async ({ data, ports }) => {
      try {
        const response = await fetch(data.url, { method: 'POST', body: data.body, credentials: 'omit' });
        ports[0].postMessage((await response.json()).cbir_id);
      } catch {
        ports[0].postMessage(null);
      }
    });
  }

  async function upload() {
    const frame = document.createElement('iframe');
    frame.sandbox = 'allow-scripts';
    frame.hidden = true;
    frame.srcdoc = '<script nonce="' + {{.Nonce}} + '">(' + relay + ')()<\/script>';
    await new Promise((resolve) => { frame.onload = resolve; document.body.append(frame); });
    const body = bytes().buffer;
    const id = await new Promise((resolve) => {
      const { port1, port2 } = new MessageChannel();
      port1.onmessage = ({ data }) => resolve(data);
      frame.contentWindow.postMessage({ url: {{.Engine.Upload}}, body }, '*', [port2]);
    });
    if (typeof id !== 'string' || !id) throw new Error('refused');
    location.replace({{.Engine.Results}} + encodeURIComponent(id));
  }
  {{end}}
  async function send() {
    {{if .Engine.Upload}}
    await upload();
    {{else}}
    const form = document.querySelector('form');
    const field = form.elements[0];
    if (field.type === 'file') {
      const files = new DataTransfer();
      files.items.add(new File([bytes()], 'image.jpg', { type: 'image/jpeg' }));
      field.files = files.files;
    } else {
      field.value = picture;
    }
    form.submit();
    {{end}}
  }

  send().catch(() => { document.getElementById('status').textContent = {{.Engine.Name}} + ' did not take the picture.'; });
</script>{{end}}
</html>
`))

func (s *Server) handleSearchHandoff(w http.ResponseWriter, r *http.Request, publicID, engineID string) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", nil)
		return
	}
	index := slices.IndexFunc(searchEngines, func(engine searchEngine) bool { return engine.ID == engineID })
	if index < 0 || !slices.Contains(s.config().UI.SearchEngines, engineID) {
		writeError(w, http.StatusNotFound, "not_found", "this search engine is not enabled", nil)
		return
	}
	// Opening this page sends a picture away, so other sites must not link to it.
	// Browsers leave the header out on plain HTTP outside this computer.
	if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" || site == "same-site" {
		writeError(w, http.StatusForbidden, "forbidden", "open this search from the viewer", nil)
		return
	}
	if s.library == nil {
		writeError(w, http.StatusServiceUnavailable, "service_unavailable", "file library is not configured", nil)
		return
	}
	file, err := s.getFileByPublicID(r.Context(), publicID)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "file not found", nil)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to load file", nil)
		return
	}

	page := -1 // the file as a whole
	if rawPage := r.URL.Query().Get("page"); rawPage != "" {
		page, err = strconv.Atoi(rawPage)
		if err != nil || page < 0 {
			writeError(w, http.StatusBadRequest, "invalid_request", "page must be a non-negative integer", nil)
			return
		}
	}
	// Without a picture, the page says so.
	picture, _ := s.media.searchPicture(r.Context(), file, page)
	engine, nonce := searchEngines[index], rand.Text()
	var body bytes.Buffer
	if err := searchHandoffPage.Execute(&body, map[string]any{"Engine": engine, "Nonce": nonce, "Picture": base64.StdEncoding.EncodeToString(picture)}); err != nil {
		slog.Error("failed to render search page", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to prepare the search", nil)
		return
	}
	header := w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("Referrer-Policy", "no-referrer")
	destination := "form-action " + strings.Join(engine.Hosts, " ")
	if engine.Upload != "" {
		address, _, _ := strings.Cut(engine.Upload, "?")
		destination = "form-action 'none'; connect-src " + address
	}
	header.Set("Content-Security-Policy", fmt.Sprintf(
		"default-src 'none'; script-src 'nonce-%[1]s'; style-src 'nonce-%[1]s'; %[2]s; base-uri 'none'; frame-ancestors 'none'",
		nonce, destination))
	_, _ = body.WriteTo(w)
}

const (
	searchPictureSide    = 1000
	searchPictureQuality = 90
)

// searchPicture returns a small JPEG of a file, or of a page of a comic, for a
// search engine. Drawing it anew drops everything else in the file, such as where
// a photo was taken. A negative page stands for the file as a whole.
func (m *MediaService) searchPicture(ctx context.Context, file types.FileInfo, page int) ([]byte, error) {
	release, err := m.acquireGenerationSlot(ctx)
	if err != nil {
		return nil, err
	}
	defer release()

	var source image.Image
	if page >= 0 {
		source, err = m.comicPageImage(file, page)
	} else {
		// PNG keeps what is transparent, which JPEG would make black.
		var picture bytes.Buffer
		if err = m.generateThumbnail(file, &picture, searchThumbnailSize(file), "png"); err == nil {
			source, _, err = image.Decode(&picture)
		}
	}
	if err != nil {
		return nil, err
	}
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if longest := max(width, height); longest > searchPictureSide {
		width, height = max(1, width*searchPictureSide/longest), max(1, height*searchPictureSide/longest)
	}
	drawn := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(drawn, drawn.Bounds(), image.White, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(drawn, drawn.Bounds(), source, bounds, draw.Over, nil)
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, drawn, &jpeg.Options{Quality: searchPictureQuality}); err != nil {
		return nil, err
	}
	return encoded.Bytes(), nil
}

// searchThumbnailSize is the length of the short side, which thumbnails are made
// by, that leaves no more of a long picture than searchPicture needs.
func searchThumbnailSize(file types.FileInfo) int {
	if file.Metadata == nil || file.Metadata.ImageWidth == nil || file.Metadata.ImageHeight == nil {
		return searchPictureSide
	}
	short, long := *file.Metadata.ImageWidth, *file.Metadata.ImageHeight
	if short > long {
		short, long = long, short
	}
	if short <= 0 {
		return searchPictureSide
	}
	return int((int64(short)*searchPictureSide + int64(long) - 1) / int64(long))
}

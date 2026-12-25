package serve

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gooru.local/types"
)

func TestSearchHandoff(t *testing.T) {
	cfg := DefaultConfig("")
	cfg.Auth.Enabled = false
	cfg.UI.SearchEngines = []string{"saucenao", "bing", "yandex"}
	var picture bytes.Buffer
	if err := png.Encode(&picture, plainPicture(4, 4, color.White)); err != nil {
		t.Fatal(err)
	}
	server, _ := newDownloadTestServer(t, cfg, map[string]types.FileInfo{
		"one":  {PublicID: "one", Path: writeNamedMediaFile(t, "one.png", picture.Bytes())},
		"gone": {PublicID: "gone", Path: "/library/gone.jpg"},
	})
	get := func(path, site string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		if site != "" {
			request.Header.Set("Sec-Fetch-Site", site)
		}
		recorder := httptest.NewRecorder()
		server.Handler().ServeHTTP(recorder, request)
		return recorder
	}

	page := get("/api/v1/files/one/search/saucenao", "same-origin")
	policy := page.Header().Get("Content-Security-Policy")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `action="https://saucenao.com/search.php"`) {
		t.Fatalf("%d %s", page.Code, page.Body)
	}
	if body := get("/api/v1/files/gone/search/saucenao", "same-origin").Body.String(); !strings.Contains(body, "There is no picture of this file") || strings.Contains(body, "<form") {
		t.Fatalf("without a picture: %s", body)
	}
	if !strings.Contains(policy, "form-action https://saucenao.com;") || page.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("policy = %q", policy)
	}
	if policy := get("/api/v1/files/one/search/yandex", "same-origin").Header().Get("Content-Security-Policy"); !strings.Contains(policy, "form-action 'none'; connect-src https://yandex.com/images-apphost/image-download;") {
		t.Fatalf("upload policy = %q", policy)
	}
	if app := get("/", "").Header().Get("Content-Security-Policy"); !strings.Contains(app, "form-action 'self'") {
		t.Fatalf("the app's own policy = %q", app)
	}
	for _, test := range []struct {
		path, site string
		code       int
	}{
		{"/api/v1/files/one/search/bing", "none", http.StatusOK},
		{"/api/v1/files/one/search/bing", "cross-site", http.StatusForbidden},
		{"/api/v1/files/one/search/bing", "same-site", http.StatusForbidden},
		{"/api/v1/files/one/search/iqdb", "same-origin", http.StatusNotFound}, // not enabled
		{"/api/v1/files/one/search/other", "same-origin", http.StatusNotFound},
		{"/api/v1/files/two/search/bing", "same-origin", http.StatusNotFound},
	} {
		if response := get(test.path, test.site); response.Code != test.code {
			t.Errorf("%s from %s = %d, want %d", test.path, test.site, response.Code, test.code)
		}
	}
}

// handedOver returns the picture in the search page of a file.
func handedOver(t *testing.T, file types.FileInfo, query string) (*httptest.ResponseRecorder, image.Image) {
	t.Helper()
	server := newMediaTestServer(t, file)
	server.cfg.UI.SearchEngines = []string{"saucenao"}
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, authedRequest(http.MethodGet, "/api/v1/files/"+fallbackPublicFileID(file.ID)+"/search/saucenao"+query))
	match := regexp.MustCompile(`const picture = ("[^"]+");`).FindStringSubmatch(rec.Body.String())
	if match == nil {
		return rec, nil
	}
	var encoded string
	if err := json.Unmarshal([]byte(match[1]), &encoded); err != nil {
		t.Fatal(err)
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("Exif")) {
		t.Error("the picture still has metadata")
	}
	picture, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return rec, picture
}

func isNear(got color.Color, want color.RGBA) bool {
	r, g, b, _ := got.RGBA()
	near := func(a uint32, b uint8) bool { return max(int(a>>8), int(b))-min(int(a>>8), int(b)) < 12 }
	return near(r, want.R) && near(g, want.G) && near(b, want.B)
}

func plainPicture(width, height int, fill color.Color) image.Image {
	picture := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.Draw(picture, picture.Bounds(), image.NewUniform(fill), image.Point{}, draw.Src)
	return picture
}

func TestSearchPictureIsSmallAndHasNoMetadata(t *testing.T) {
	var clear, photo bytes.Buffer
	if err := png.Encode(&clear, plainPicture(300, 4000, color.Transparent)); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&photo, plainPicture(60, 40, color.RGBA{200, 30, 30, 255}), nil); err != nil {
		t.Fatal(err)
	}
	// Held sideways: the picture is upright only when turned.
	exif := []byte("\xff\xe1\x00\x22Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00")
	turned := slices.Concat(photo.Bytes()[:2], exif, photo.Bytes()[2:])
	width, height := 300, 4000
	for _, test := range []struct {
		name     string
		data     []byte
		metadata *types.MediaMetadata
		size     image.Point
		fill     color.RGBA
	}{
		{"clear.png", clear.Bytes(), nil, image.Pt(75, 1000), color.RGBA{255, 255, 255, 255}},
		{"clear.png", clear.Bytes(), &types.MediaMetadata{ImageWidth: &width, ImageHeight: &height}, image.Pt(75, 1000), color.RGBA{255, 255, 255, 255}},
		{"photo.jpg", turned, nil, image.Pt(40, 60), color.RGBA{200, 30, 30, 255}},
	} {
		file := types.FileInfo{ID: 7, Path: writeNamedMediaFile(t, test.name, test.data), Hash: "x", Metadata: test.metadata}
		rec, picture := handedOver(t, file, "")
		if picture == nil {
			t.Fatalf("%s: %d %s", test.name, rec.Code, rec.Body)
		}
		if size := picture.Bounds().Size(); size != test.size || !isNear(picture.At(size.X/2, size.Y/2), test.fill) {
			t.Errorf("%s: %v, %v", test.name, size, picture.At(size.X/2, size.Y/2))
		}
	}
}

func TestSearchHandoffUsesTheOpenComicPage(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	colors := []color.RGBA{{200, 30, 30, 255}, {30, 30, 200, 255}}
	for i, fill := range colors {
		entry, err := writer.Create(fmt.Sprintf("%d.png", i))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(entry, plainPicture(20, 30, fill)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	comic := types.FileInfo{ID: 7, Path: writeNamedMediaFile(t, "comic.cbz", archive.Bytes()), Hash: "comic", Size: int64(archive.Len())}
	for query, want := range map[string]color.RGBA{"": colors[0], "?page=0": colors[0], "?page=1": colors[1]} {
		rec, picture := handedOver(t, comic, query)
		if picture == nil || !isNear(picture.At(10, 15), want) {
			t.Errorf("%q: %d, picture %v", query, rec.Code, picture)
		}
	}
	// The cover must not stand in for a page that is not there.
	if rec, picture := handedOver(t, comic, "?page=2"); picture != nil || !strings.Contains(rec.Body.String(), "There is no picture of this file") {
		t.Errorf("missing page: %d %s", rec.Code, rec.Body)
	}
	for _, query := range []string{"?page=-1", "?page=x"} {
		if rec, _ := handedOver(t, comic, query); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", query, rec.Code)
		}
	}
}

func TestCustomLinkValidation(t *testing.T) {
	for address, valid := range map[string]bool{
		"https://a.test/?q={tag:artist}&n={name}": true,
		"http://a.test/{tags}":                    true,
		"a.test/{name}":                           false,
		"javascript:alert('{name}')":              false,
		"https://{tag:site}/":                     false,
		"https://a.test?{name}":                   true,
		"https://a.test\\{name}":                  false,
		"https://a.test/{artist}":                 false,
		"https://a.test/{tag:}":                   false,
		"https://a.test/{name":                    false,
		"https://a.test/a b":                      false,
	} {
		if err := validateCustomLinks([]CustomLink{{Name: "x", URL: address}}); (err == nil) != valid {
			t.Errorf("%s: %v", address, err)
		}
	}
	if err := validateCustomLinks([]CustomLink{{Name: "x", URL: "https://a.test"}, {Name: " x", URL: "https://b.test"}}); err == nil {
		t.Error("two links with one name were accepted")
	}
}

func TestExternalLinksNeedASignIn(t *testing.T) {
	server, _, cleanup := newAuthenticatedBrowseServer(t)
	defer cleanup()
	for _, path := range []string{"/api/v1/external-links", "/api/v1/files/one/search/bing"} {
		recorder := httptest.NewRecorder()
		server.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusUnauthorized {
			t.Errorf("%s = %d", path, recorder.Code)
		}
	}
}

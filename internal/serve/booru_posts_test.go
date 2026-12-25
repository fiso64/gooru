package serve

import (
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"image/color"
)

type answerRequests func(*http.Request) (status int, body string)

func (answer answerRequests) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := answer(r)
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: r}, nil
}

const danbooruAnswer = `{"rating":"s","file_ext":"png","file_url":"https://cdn.donmai.us/original/ab.png","tag_string_artist":"some_one",
"tag_string_character":"","tag_string_copyright":"k-on! need_for_speed:_underground_2","tag_string_general":"1girl :d car @_@","tag_string_meta":"highres"}`

const gelbooruAnswer = `<ul><li class="tag-type-artist"><span><a href="index.php?page=wiki&amp;s=list&amp;search=some_one">?</a></span><a href="index.php?page=post&amp;s=list&amp;tags=some_one">some one</a></li><li class="tag-type-metadata"><a href="index.php?page=post&amp;s=list&amp;tags=highres">highres</a></li><li class="tag-type-general"><a href="index.php?page=post&amp;s=list&amp;tags=rachel%27s_car">rachel's car</a></li></ul>
<li>Rating: General<br /></li><li><a href="https://img4.gelbooru.com/images/9e/92/ab.png" target="_blank">Original image</a></li>`

func TestImportsBooruPosts(t *testing.T) {
	server, _, _ := newURLImportTestServer(t, false)
	picture := string(tinyPNG(t, 7, 5, color.RGBA{R: 31, G: 101, B: 211, A: 255}))
	server.urlImports.client = &http.Client{Transport: answerRequests(func(r *http.Request) (int, string) {
		switch r.URL.String() {
		case "https://danbooru.donmai.us/posts/12.json":
			return http.StatusOK, danbooruAnswer
		case "https://danbooru.donmai.us/posts/13.json":
			return http.StatusOK, `{"rating":"e","file_ext":"png"}`
		case "https://gelbooru.com/index.php?page=post&s=view&id=12":
			return http.StatusOK, gelbooruAnswer
		case "https://gelbooru.com/index.php?page=post&s=view&id=13":
			return http.StatusOK, "<html>a list of posts</html>"
		case "https://cdn.donmai.us/original/ab.png":
			return http.StatusOK, picture
		case "https://img4.gelbooru.com/images/9e/92/ab.png":
			if r.Referer() != "https://gelbooru.com/index.php?page=post&s=view&id=12" {
				return http.StatusForbidden, ""
			}
			return http.StatusOK, picture
		}
		return http.StatusNotFound, ""
	})}

	for _, test := range []struct {
		link, name string
		kinds      []string
		tags       []string
	}{
		{"https://danbooru.donmai.us/posts/12?q=car", "danbooru_12.png", DefaultConfig("").Uploads.BooruTags,
			[]string{"artist:some_one", "copyright:k-on!", "copyright:need_for_speed:_underground_2", "1girl", "car", "source:danbooru", "url:https://danbooru.donmai.us/posts/12"}},
		{"https://danbooru.donmai.us/posts/12", "danbooru_12.png", []string{"meta", "rating"}, []string{"meta:highres", "rating:sensitive"}},
		{"https://gelbooru.com/index.php?page=post&s=view&id=12&tags=car", "gelbooru_12.png", booruTagKinds,
			[]string{"artist:some_one", "rachel's_car", "meta:highres", "rating:general", "source:gelbooru", "url:https://gelbooru.com/index.php?page=post&s=view&id=12"}},
		{"https://gelbooru.com/index.php?page=post&s=view&id=12", "gelbooru_12.png", nil, nil},
	} {
		cfg := *server.config()
		cfg.Uploads.BooruTags = test.kinds
		server.live.Store(&cfg)
		_, result := importURL(t, server, test.link)
		if result.File == nil || result.File.Name != test.name || !slices.Equal(result.File.Tags, test.tags) {
			t.Errorf("%s %v = %+v %+v", test.link, test.kinds, result.File, result.Error)
		}
	}
	for link, message := range map[string]string{
		"https://danbooru.donmai.us/posts/13":                   "without an account",
		"https://danbooru.donmai.us/posts/14":                   "no such post",
		"https://gelbooru.com/index.php?page=post&s=view&id=13": "without an account",
	} {
		if _, result := importURL(t, server, link); result.Error == nil || !strings.Contains(result.Error.Message, message) {
			t.Errorf("%s = %+v", link, result)
		}
	}
}

func TestRecognizesBooruPosts(t *testing.T) {
	for link, want := range map[string]bool{
		"https://danbooru.donmai.us/posts/12819141?q=car":              true,
		"https://danbooru.donmai.us/posts/12/":                         true,
		"https://danbooru.donmai.us/posts?tags=car":                    false,
		"https://danbooru.donmai.us/posts/random":                      false,
		"https://example.com/posts/12":                                 false,
		"https://www.gelbooru.com/index.php?page=post&s=view&id=5":     true,
		"https://gelbooru.com/index.php?page=post&s=list&tags=all":     false,
		"https://gelbooru.com/index.php?page=post&s=view&id=5%2f..%2f": false,
	} {
		parsed, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.ContainsFunc(booruSites, func(site booruSite) bool { _, ok := site.post(parsed); return ok }); got != want {
			t.Errorf("%s = %v", link, got)
		}
	}
}

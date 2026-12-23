package serve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gooru.local/internal/query"
)

// Kinds of tags a post can bring along, as uploads.booru_tags names them. All
// but general become the namespace of their tags. The source is the site, and
// the link to the post as a url tag.
const (
	booruArtist    = "artist"
	booruCharacter = "character"
	booruCopyright = "copyright"
	booruGeneral   = "general"
	booruMeta      = "meta"
	booruRating    = "rating"
	booruSource    = "source"
)

var booruTagKinds = []string{booruArtist, booruCharacter, booruCopyright, booruGeneral, booruMeta, booruRating, booruSource}

const (
	booruPostTimeout = 30 * time.Second
	maxBooruPostSize = 4 << 20
)

// booruPost is what a post page on another site leads to.
type booruPost struct {
	name    string // without extension
	site    string
	page    string
	fileURL string
	tags    map[string][]string
}

type booruSite struct {
	name string
	// post returns the ID of the post a link leads to, if it does.
	post  func(*url.URL) (string, bool)
	page  string // of a post, up to its ID
	data  string // address of a post's data, with its ID as %s
	parse func(data []byte) (booruPost, error)
}

var booruSites = []booruSite{
	{
		name:  "Danbooru",
		post:  danbooruPostID,
		page:  "https://danbooru.donmai.us/posts/",
		data:  "https://danbooru.donmai.us/posts/%s.json",
		parse: parseDanbooruPost,
	},
	{
		// Its API needs an account, so this reads the page.
		name:  "Gelbooru",
		post:  gelbooruPostID,
		page:  "https://gelbooru.com/index.php?page=post&s=view&id=",
		data:  "https://gelbooru.com/index.php?page=post&s=view&id=%s",
		parse: parseGelbooruPost,
	},
}

var errNoBooruFile = errors.New("post has no file")

// booruPost looks up the post a link leads to. It returns nil for other links.
func (s *Server) booruPost(ctx context.Context, link *url.URL) (*booruPost, error) {
	for _, site := range booruSites {
		id, ok := site.post(link)
		if !ok {
			continue
		}
		ctx, cancel := context.WithTimeout(ctx, booruPostTimeout)
		defer cancel()
		request, err := newURLImportRequest(ctx, fmt.Sprintf(site.data, id))
		if err != nil {
			return nil, err
		}
		response, err := s.urlImports.client.Do(request)
		if err != nil {
			return nil, describeDownloadError(err)
		}
		defer response.Body.Close()
		if response.StatusCode == http.StatusNotFound {
			return nil, downloadError("%s has no such post", site.name)
		}
		if err := checkDownloadStatus(response); err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(response.Body, maxBooruPostSize))
		if err != nil {
			return nil, describeReadError(ctx)
		}
		post, err := site.parse(data)
		if errors.Is(err, errNoBooruFile) {
			return nil, downloadError("%s does not show this post without an account, or it does not exist", site.name)
		}
		if err != nil {
			return nil, downloadError("could not read the post; %s may have changed", site.name)
		}
		post.name = strings.ToLower(site.name) + "_" + id
		post.site = strings.ToLower(site.name)
		post.page = site.page + id
		return &post, nil
	}
	return nil, nil
}

func isPostID(id string) bool {
	_, err := strconv.ParseUint(id, 10, 63)
	return err == nil
}

func danbooruPostID(link *url.URL) (string, bool) {
	id, found := strings.CutPrefix(path.Clean(link.Path), "/posts/")
	return id, found && isPostID(id) && strings.EqualFold(link.Hostname(), "danbooru.donmai.us")
}

func parseDanbooruPost(data []byte) (booruPost, error) {
	var answer struct {
		FileURL   string `json:"file_url"`
		SampleURL string `json:"large_file_url"`
		FileExt   string `json:"file_ext"`
		Rating    string `json:"rating"`
		Artist    string `json:"tag_string_artist"`
		Character string `json:"tag_string_character"`
		Copyright string `json:"tag_string_copyright"`
		General   string `json:"tag_string_general"`
		Meta      string `json:"tag_string_meta"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return booruPost{}, err
	}
	if answer.FileExt == "zip" {
		// The frames of an animation. The sample is the same as a video.
		answer.FileURL = answer.SampleURL
	}
	if answer.FileURL == "" {
		return booruPost{}, errNoBooruFile
	}
	post := booruPost{fileURL: answer.FileURL, tags: map[string][]string{
		booruArtist:    strings.Fields(answer.Artist),
		booruCharacter: strings.Fields(answer.Character),
		booruCopyright: strings.Fields(answer.Copyright),
		booruGeneral:   strings.Fields(answer.General),
		booruMeta:      strings.Fields(answer.Meta),
	}}
	ratings := map[string]string{"g": "general", "s": "sensitive", "q": "questionable", "e": "explicit"}
	if rating := ratings[answer.Rating]; rating != "" {
		post.tags[booruRating] = []string{rating}
	}
	return post, nil
}

func gelbooruPostID(link *url.URL) (string, bool) {
	host := strings.TrimPrefix(strings.ToLower(link.Hostname()), "www.")
	values := link.Query()
	id := values.Get("id")
	return id, host == "gelbooru.com" && values.Get("page") == "post" && values.Get("s") == "view" && isPostID(id)
}

var (
	gelbooruFile   = regexp.MustCompile(`<a href="([^"]+)"[^>]*>Original image</a>`)
	gelbooruTag    = regexp.MustCompile(`<li class="tag-type-([a-z]+)">.*?[?&;]tags=([^"&]+)"`)
	gelbooruRating = regexp.MustCompile(`<li>Rating: ([A-Za-z]+)`)
)

func parseGelbooruPost(data []byte) (booruPost, error) {
	file := gelbooruFile.FindSubmatch(data)
	if file == nil {
		return booruPost{}, errNoBooruFile
	}
	post := booruPost{fileURL: html.UnescapeString(string(file[1])), tags: map[string][]string{}}
	for _, match := range gelbooruTag.FindAllSubmatch(data, -1) {
		tag, err := url.QueryUnescape(html.UnescapeString(string(match[2])))
		if err != nil {
			continue
		}
		kind := string(match[1])
		if kind == "metadata" {
			kind = booruMeta
		}
		post.tags[kind] = append(post.tags[kind], tag)
	}
	if len(post.tags) == 0 {
		return booruPost{}, errors.New("no tags found")
	}
	if rating := gelbooruRating.FindSubmatch(data); rating != nil {
		post.tags[booruRating] = []string{strings.ToLower(string(rating[1]))}
	}
	return post, nil
}

// libraryTags returns the post's tags of the given kinds, as far as Gooru can
// hold them: emoticons such as ":d" would be read as a namespace.
func (p booruPost) libraryTags(kinds []string) []string {
	var tags []string
	for _, kind := range booruTagKinds {
		if !slices.Contains(kinds, kind) {
			continue
		}
		values := p.tags[kind]
		if kind == booruSource {
			values = []string{p.site}
		}
		for _, tag := range values {
			// As in "k-on!", which cannot end a tag here.
			tag = strings.TrimRight(tag, "-!:")
			if tag != "" && kind != booruGeneral {
				tag = kind + ":" + tag
			}
			if query.ValidateTag(tag) == nil && !slices.Contains(tags, tag) {
				tags = append(tags, tag)
			}
		}
		if link := "url:" + p.page; kind == booruSource && query.ValidateTag(link) == nil {
			tags = append(tags, link)
		}
	}
	return tags
}

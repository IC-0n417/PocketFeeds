package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	stdsort "sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
)

const (
	screenWidth       = 640
	screenHeight      = 480
	bytesPerPixel     = 4
	version           = "0.1.1"
	userAgent         = "PocketFeeds/0.1.1 (Miyoo Mini Plus; read-only Reddit client; contact: github.com/IC-0n417)"
	maxFeedBytes      = 2 << 20
	maxThreadBytes    = 5 << 20
	maxMediaBytes     = 4 << 20
	maxEmbedBytes     = 384 << 10
	maxFeedPosts      = 500
	maxCacheAge       = 24 * time.Hour
	autoRefreshAge    = 30 * time.Minute
	minFetchGap       = 30 * time.Second
	maxTreeEmbedCalls = 4
	maxSessionEmbeds  = 8
	cacheVersion      = 4
	sidebarWidth      = 148
	contentLeft       = sidebarWidth
	feedTop           = 60
	feedBottom        = 480
	cardGap           = 8
	feedCardWidth     = screenWidth - contentLeft - 16
	feedCardHeight    = 268
	feedCardStep      = feedCardHeight + cardGap
	feedScrollStep    = 72
	thumbWidth        = feedCardWidth - 16
	thumbHeight       = 176
	detailMediaWidth  = feedCardWidth - 32
	detailMediaHeight = 230
)

const (
	keyEsc       = 1
	keyE         = 18
	keyT         = 20
	keyEnter     = 28
	keyLeftCtrl  = 29
	keyLeftShift = 42
	keyLeftAlt   = 56
	keySpace     = 57
	keyUp        = 103
	keyLeft      = 105
	keyRight     = 106
	keyDown      = 108
	keyBackspace = 14
)

type atomFeed struct {
	Title   string      `xml:"title"`
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	ID      string     `xml:"id"`
	Title   string     `xml:"title"`
	Updated time.Time  `xml:"updated"`
	Author  atomAuthor `xml:"author"`
	Links   []atomLink `xml:"link"`
	Content atomText   `xml:"content"`
	Thumb   atomThumb  `xml:"thumbnail"`
	Parent  atomParent `xml:"in-reply-to"`
}

type atomAuthor struct {
	Name string `xml:"name"`
}
type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
}
type atomText struct {
	Type string `xml:"type,attr"`
	Body string `xml:",chardata"`
}
type atomThumb struct {
	URL string `xml:"url,attr"`
}

type atomParent struct {
	Ref string `xml:"ref,attr"`
}

type post struct {
	ID        string    `json:"id"`
	Subreddit string    `json:"subreddit,omitempty"`
	Title     string    `json:"title"`
	Author    string    `json:"author"`
	Link      string    `json:"link"`
	Text      string    `json:"text"`
	Updated   time.Time `json:"updated"`
	ThumbURL  string    `json:"thumb_url,omitempty"`
	Type      string    `json:"type,omitempty"`
	Outbound  string    `json:"outbound_url,omitempty"`
	MediaURLs []string  `json:"media_urls,omitempty"`
}

type thumbnailImage struct {
	width  int
	height int
	pixels []uint32
}

type thumbnailResult struct {
	id    string
	image *thumbnailImage
}

type mediaResult struct {
	url   string
	image *thumbnailImage
}

type feedMoreResult struct {
	subreddit string
	sort      string
	posts     []post
	added     int
	hasMore   bool
	err       error
}

type feedRefreshResult struct {
	subreddit string
	sort      string
	posts     []post
	err       error
}

type commentTreeResult struct {
	postID   string
	comments []comment
	err      error
}

type comment struct {
	ID       string    `json:"id"`
	ParentID string    `json:"parent_id,omitempty"`
	Depth    int       `json:"depth,omitempty"`
	Author   string    `json:"author"`
	Text     string    `json:"text"`
	Updated  time.Time `json:"updated"`
}

type cacheFile struct {
	Version   int       `json:"version"`
	FetchedAt time.Time `json:"fetched_at"`
	Partial   bool      `json:"partial,omitempty"`
	Posts     []post    `json:"posts"`
}

type commentCacheFile struct {
	FetchedAt time.Time `json:"fetched_at"`
	Comments  []comment `json:"comments"`
}

type threadCacheFile struct {
	FetchedAt time.Time `json:"fetched_at"`
	Post      post      `json:"post"`
	Comments  []comment `json:"comments"`
}

type redditListing struct {
	Data redditListingData `json:"data"`
}

type redditListingData struct {
	Children []redditThing `json:"children"`
}

type redditThing struct {
	Kind string          `json:"kind"`
	Data redditThingData `json:"data"`
}

type redditThingData struct {
	ID                  string                         `json:"id"`
	Name                string                         `json:"name"`
	ParentID            string                         `json:"parent_id"`
	Author              string                         `json:"author"`
	Body                string                         `json:"body"`
	CreatedUTC          float64                        `json:"created_utc"`
	Title               string                         `json:"title"`
	Selftext            string                         `json:"selftext"`
	Subreddit           string                         `json:"subreddit"`
	Permalink           string                         `json:"permalink"`
	URL                 string                         `json:"url"`
	URLOverriddenByDest string                         `json:"url_overridden_by_dest"`
	Thumbnail           string                         `json:"thumbnail"`
	PostHint            string                         `json:"post_hint"`
	IsSelf              bool                           `json:"is_self"`
	IsGallery           bool                           `json:"is_gallery"`
	GalleryData         redditGalleryData              `json:"gallery_data"`
	MediaMetadata       map[string]redditMediaMetadata `json:"media_metadata"`
	Preview             redditPreview                  `json:"preview"`
	Replies             json.RawMessage                `json:"replies"`
}

type redditGalleryData struct {
	Items []redditGalleryItem `json:"items"`
}

type redditGalleryItem struct {
	MediaID string `json:"media_id"`
}

type redditMediaMetadata struct {
	Source   redditMediaSource   `json:"s"`
	Previews []redditMediaSource `json:"p"`
}

type redditMediaSource struct {
	URL    string `json:"u"`
	Width  int    `json:"x"`
	Height int    `json:"y"`
}

type redditPreview struct {
	Images []redditPreviewImage `json:"images"`
}

type redditPreviewImage struct {
	Source      redditMediaSource   `json:"source"`
	Resolutions []redditMediaSource `json:"resolutions"`
}

type keyboardLayout struct {
	code string
	name string
	rows []string
}

var keyboardLayouts = []keyboardLayout{
	{code: "EN", name: "ENGLISH", rows: []string{"QWERTYUIOP", "ASDFGHJKL", "ZXCVBNM"}},
	{code: "DE", name: "DEUTSCH", rows: []string{"QWERTZUIOPÜ", "ASDFGHJKLÖÄ", "YXCVBNMẞ"}},
	{code: "RU", name: "RUSSIAN", rows: []string{"ЙЦУКЕНГШЩЗХ", "ФЫВАПРОЛДЖЭ", "ЯЧСМИТЬБЮЁ"}},
	{code: "ES", name: "ESPANOL", rows: []string{"QWERTYUIOP", "ASDFGHJKLÑ", "ZXCVBNM", "ÁÉÍÓÚÜ"}},
	{code: "FR", name: "FRANCAIS", rows: []string{"AZERTYUIOP", "QSDFGHJKLM", "WXCVBN", "ÉÈÀÇÙ"}},
}

var keyboardUtilityRows = []string{"1234567890", " -_.?"}

type framebuffer struct {
	file *os.File
	pix  []byte
	back []byte
	flip bool
}

func openFramebuffer() (*framebuffer, error) {
	f, err := os.OpenFile("/dev/fb0", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	length := screenWidth * screenHeight * bytesPerPixel
	pix, err := syscall.Mmap(int(f.Fd()), 0, length, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		f.Close()
		return nil, err
	}
	return &framebuffer{file: f, pix: pix, back: make([]byte, length), flip: true}, nil
}

func (fb *framebuffer) close() {
	if fb.pix != nil {
		_ = syscall.Munmap(fb.pix)
	}
	if fb.file != nil {
		_ = fb.file.Close()
	}
}

func color(r, g, b uint8) uint32 { return uint32(b) | uint32(g)<<8 | uint32(r)<<16 | 0xff<<24 }

func redditOrange() uint32 { return color(255, 86, 0) }

func (fb *framebuffer) pixel(x, y int, c uint32) {
	if x < 0 || y < 0 || x >= screenWidth || y >= screenHeight {
		return
	}
	if fb.flip {
		x, y = screenWidth-1-x, screenHeight-1-y
	}
	i := (y*screenWidth + x) * bytesPerPixel
	fb.back[i], fb.back[i+1], fb.back[i+2], fb.back[i+3] = byte(c), byte(c>>8), byte(c>>16), byte(c>>24)
}

func (fb *framebuffer) colorAt(x, y int) uint32 {
	if x < 0 || y < 0 || x >= screenWidth || y >= screenHeight {
		return color(255, 255, 255)
	}
	if fb.flip {
		x, y = screenWidth-1-x, screenHeight-1-y
	}
	i := (y*screenWidth + x) * bytesPerPixel
	return uint32(fb.back[i]) | uint32(fb.back[i+1])<<8 | uint32(fb.back[i+2])<<16 | uint32(fb.back[i+3])<<24
}

func (fb *framebuffer) rect(x, y, w, h int, c uint32) {
	for py := y; py < y+h; py++ {
		for px := x; px < x+w; px++ {
			fb.pixel(px, py, c)
		}
	}
}

func (fb *framebuffer) clippedRect(x, y, w, h, clipTop, clipBottom int, c uint32) {
	if y < clipTop {
		h -= clipTop - y
		y = clipTop
	}
	if y+h > clipBottom {
		h = clipBottom - y
	}
	if w > 0 && h > 0 {
		fb.rect(x, y, w, h, c)
	}
}
func (fb *framebuffer) clear(c uint32) { fb.rect(0, 0, screenWidth, screenHeight, c) }
func (fb *framebuffer) present()       { copy(fb.pix, fb.back) }

func (fb *framebuffer) border(x, y, w, h, thickness int, c uint32) {
	fb.rect(x, y, w, thickness, c)
	fb.rect(x, y+h-thickness, w, thickness, c)
	fb.rect(x, y, thickness, h, c)
	fb.rect(x+w-thickness, y, thickness, h, c)
}

func (fb *framebuffer) centeredText(center, y, scale int, value string, c uint32) {
	fb.text(center-len([]rune(displayText(value)))*6*scale/2, y, scale, value, c)
}

var glyphs = map[rune][7]byte{
	'A': {14, 17, 17, 31, 17, 17, 17}, 'B': {30, 17, 17, 30, 17, 17, 30}, 'C': {14, 17, 16, 16, 16, 17, 14},
	'D': {30, 17, 17, 17, 17, 17, 30}, 'E': {31, 16, 16, 30, 16, 16, 31}, 'F': {31, 16, 16, 30, 16, 16, 16},
	'G': {14, 17, 16, 23, 17, 17, 15}, 'H': {17, 17, 17, 31, 17, 17, 17}, 'I': {14, 4, 4, 4, 4, 4, 14},
	'J': {7, 2, 2, 2, 18, 18, 12}, 'K': {17, 18, 20, 24, 20, 18, 17}, 'L': {16, 16, 16, 16, 16, 16, 31},
	'M': {17, 27, 21, 21, 17, 17, 17}, 'N': {17, 25, 21, 19, 17, 17, 17}, 'O': {14, 17, 17, 17, 17, 17, 14},
	'P': {30, 17, 17, 30, 16, 16, 16}, 'Q': {14, 17, 17, 17, 21, 18, 13}, 'R': {30, 17, 17, 30, 20, 18, 17},
	'S': {15, 16, 16, 14, 1, 1, 30}, 'T': {31, 4, 4, 4, 4, 4, 4}, 'U': {17, 17, 17, 17, 17, 17, 14},
	'V': {17, 17, 17, 17, 17, 10, 4}, 'W': {17, 17, 17, 21, 21, 21, 10}, 'X': {17, 17, 10, 4, 10, 17, 17},
	'Y': {17, 17, 10, 4, 4, 4, 4}, 'Z': {31, 1, 2, 4, 8, 16, 31},
	'0': {14, 17, 19, 21, 25, 17, 14}, '1': {4, 12, 4, 4, 4, 4, 14}, '2': {14, 17, 1, 2, 4, 8, 31},
	'3': {30, 1, 1, 14, 1, 1, 30}, '4': {2, 6, 10, 18, 31, 2, 2}, '5': {31, 16, 16, 30, 1, 1, 30},
	'6': {14, 16, 16, 30, 17, 17, 14}, '7': {31, 1, 2, 4, 8, 8, 8}, '8': {14, 17, 17, 14, 17, 17, 14},
	'9': {14, 17, 17, 15, 1, 1, 14}, ' ': {}, '?': {14, 17, 1, 2, 4, 0, 4}, '-': {0, 0, 0, 31, 0, 0, 0},
	'_': {0, 0, 0, 0, 0, 0, 31}, '.': {0, 0, 0, 0, 0, 12, 12}, ':': {0, 12, 12, 0, 12, 12, 0},
	'/': {1, 2, 2, 4, 8, 8, 16}, '(': {2, 4, 8, 8, 8, 4, 2}, ')': {8, 4, 2, 2, 2, 4, 8},
	'+': {0, 4, 4, 31, 4, 4, 0}, '!': {4, 4, 4, 4, 4, 0, 4}, '#': {10, 31, 10, 10, 31, 10, 0},
}

func init() {
	for target, source := range map[rune]rune{
		'А': 'A', 'В': 'B', 'Е': 'E', 'К': 'K', 'М': 'M', 'Н': 'H', 'О': 'O', 'Р': 'P', 'С': 'C', 'Т': 'T', 'Х': 'X',
	} {
		glyphs[target] = glyphs[source]
	}
	for character, glyph := range map[rune][7]byte{
		'Б': {30, 16, 16, 30, 17, 17, 30}, 'Г': {31, 16, 16, 16, 16, 16, 16}, 'Д': {14, 10, 10, 10, 17, 31, 17},
		'Ё': {10, 0, 31, 16, 30, 16, 31}, 'Ж': {21, 21, 14, 4, 14, 21, 21}, 'З': {14, 17, 1, 6, 1, 17, 14},
		'И': {17, 17, 19, 21, 25, 17, 17}, 'Й': {10, 4, 17, 19, 21, 25, 17}, 'Л': {3, 5, 9, 17, 17, 17, 17},
		'П': {31, 17, 17, 17, 17, 17, 17}, 'У': {17, 17, 10, 4, 8, 16, 14}, 'Ф': {4, 14, 21, 21, 14, 4, 4},
		'Ц': {17, 17, 17, 17, 17, 31, 1}, 'Ч': {17, 17, 17, 15, 1, 1, 1}, 'Ш': {21, 21, 21, 21, 21, 21, 31},
		'Щ': {21, 21, 21, 21, 21, 31, 1}, 'Ъ': {24, 8, 8, 14, 9, 9, 14}, 'Ы': {17, 17, 17, 29, 21, 21, 29},
		'Ь': {16, 16, 16, 30, 17, 17, 30}, 'Э': {14, 17, 1, 7, 1, 17, 14}, 'Ю': {18, 21, 21, 29, 21, 21, 18},
		'Я': {15, 17, 17, 15, 5, 9, 17}, 'Ä': {10, 0, 14, 17, 31, 17, 17}, 'Ö': {10, 0, 14, 17, 17, 17, 14},
		'Ü': {10, 0, 17, 17, 17, 17, 14}, 'ẞ': {30, 17, 17, 30, 17, 17, 30}, 'Ñ': {10, 5, 17, 25, 21, 19, 17},
		'Á': {2, 4, 14, 17, 31, 17, 17}, 'É': {2, 4, 31, 16, 30, 16, 31}, 'Í': {2, 4, 14, 4, 4, 4, 14},
		'Ó': {2, 4, 14, 17, 17, 17, 14}, 'Ú': {2, 4, 17, 17, 17, 17, 14}, 'È': {8, 4, 31, 16, 30, 16, 31},
		'À': {8, 4, 14, 17, 31, 17, 17}, 'Ç': {14, 17, 16, 16, 17, 14, 4}, 'Ù': {8, 4, 17, 17, 17, 17, 14},
	} {
		glyphs[character] = glyph
	}
}

func displayText(s string) string {
	var b strings.Builder
	for _, r := range s {
		r = unicode.ToUpper(r)
		if _, ok := glyphs[r]; ok {
			b.WriteRune(r)
		} else if r >= 32 && r <= 126 {
			b.WriteRune(r)
		} else {
			b.WriteRune('?')
		}
	}
	return b.String()
}

func (fb *framebuffer) text(x, y, scale int, s string, c uint32) {
	for _, r := range displayText(s) {
		g, ok := glyphs[r]
		if !ok {
			g = glyphs['?']
		}
		for row, bits := range g {
			for col := 0; col < 5; col++ {
				if bits&(1<<uint(4-col)) != 0 {
					fb.rect(x+col*scale, y+row*scale, scale, scale, c)
				}
			}
		}
		x += 6 * scale
	}
}

func truncate(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-3]) + "..."
}

func wrap(s string, width int) []string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return nil
	}
	lines := []string{}
	line := ""
	for _, word := range words {
		if len([]rune(word)) > width {
			word = truncate(word, width)
		}
		candidate := word
		if line != "" {
			candidate = line + " " + word
		}
		if len([]rune(candidate)) > width {
			lines = append(lines, line)
			line = word
		} else {
			line = candidate
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

type inputEvent struct{ code uint16 }

func readInput(path string) (<-chan inputEvent, *os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	ch := make(chan inputEvent, 64)
	go func() {
		defer close(ch)
		buf := make([]byte, 16)
		for {
			if _, err := io.ReadFull(f, buf); err != nil {
				return
			}
			typ := binary.LittleEndian.Uint16(buf[8:10])
			code := binary.LittleEndian.Uint16(buf[10:12])
			value := int32(binary.LittleEndian.Uint32(buf[12:16]))
			navigationRepeat := value == 2 && (code == keyUp || code == keyDown || code == keyLeft || code == keyRight)
			if typ == 1 && (value == 1 || navigationRepeat) {
				ch <- inputEvent{code: code}
			}
		}
	}()
	return ch, f, nil
}

var (
	tagRE            = regexp.MustCompile(`(?s)<[^>]*>`)
	hrefRE           = regexp.MustCompile(`(?i)\bhref\s*=\s*["']([^"']+)["']`)
	srcRE            = regexp.MustCompile(`(?i)\bsrc\s*=\s*["']([^"']+)["']`)
	thingIDRE        = regexp.MustCompile(`(?i)t[13]_[a-z0-9]+`)
	parentIDRE       = regexp.MustCompile(`(?i)"parent_id"\s*:\s*"(t[13]_[a-z0-9]+)"`)
	imageExtensionRE = regexp.MustCompile(`(?i)\.(jpe?g|png|gif|webp)(?:$|[?#])`)
)

func cleanHTML(s string) string {
	s = strings.ReplaceAll(s, "<br>", "\n")
	s = strings.ReplaceAll(s, "<br/>", "\n")
	s = tagRE.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(html.UnescapeString(s)), " ")
}

func safePublicURL(value string) string {
	value = html.UnescapeString(strings.TrimSpace(value))
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return ""
	}
	u.Fragment = ""
	return u.String()
}

func allowedMediaURL(value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "i.redd.it" || host == "preview.redd.it" || host == "external-preview.redd.it" ||
		strings.HasSuffix(host, ".redd.it") || host == "i.imgur.com" || host == "imgur.com" || strings.HasSuffix(host, ".imgur.com")
}

func likelyImageURL(value string) bool {
	return allowedMediaURL(value) && imageExtensionRE.MatchString(value)
}

func attributeURLs(body string, expression *regexp.Regexp) []string {
	matches := expression.FindAllStringSubmatch(body, 64)
	result := make([]string, 0, len(matches))
	seen := make(map[string]bool)
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		value := safePublicURL(match[1])
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

func isRedditGalleryURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && allowedPostHost(u.Hostname()) && strings.HasPrefix(strings.ToLower(u.Path), "/gallery/")
}

func appendUniqueURL(values []string, candidate string) []string {
	if candidate == "" {
		return values
	}
	for _, value := range values {
		if value == candidate {
			return values
		}
	}
	return append(values, candidate)
}

func classifyPost(entry atomEntry, link string) post {
	result := post{
		ID:        entry.ID,
		Subreddit: subredditFromLink(link),
		Title:     cleanHTML(entry.Title),
		Author:    strings.TrimPrefix(entry.Author.Name, "/u/"),
		Link:      link,
		Text:      cleanHTML(entry.Content.Body),
		Updated:   entry.Updated,
		ThumbURL:  safePublicURL(entry.Thumb.URL),
		Type:      "text",
	}
	if result.ThumbURL != "" && !allowedMediaURL(result.ThumbURL) {
		result.ThumbURL = ""
	}
	for _, candidate := range attributeURLs(entry.Content.Body, hrefRE) {
		if likelyImageURL(candidate) {
			result.MediaURLs = appendUniqueURL(result.MediaURLs, candidate)
			if result.Outbound == "" {
				result.Outbound = candidate
			}
			continue
		}
		parsed, err := url.Parse(candidate)
		if err != nil {
			continue
		}
		if allowedPostHost(parsed.Hostname()) {
			if isRedditGalleryURL(candidate) {
				result.Outbound = candidate
			}
			continue
		}
		if result.Outbound == "" {
			result.Outbound = candidate
		}
	}
	for _, candidate := range attributeURLs(entry.Content.Body, srcRE) {
		if allowedMediaURL(candidate) {
			result.MediaURLs = appendUniqueURL(result.MediaURLs, candidate)
		}
	}
	if isRedditGalleryURL(result.Outbound) || len(result.MediaURLs) > 1 {
		result.Type = "gallery"
	} else if len(result.MediaURLs) > 0 || likelyImageURL(result.Outbound) {
		result.Type = "image"
	} else if result.Outbound != "" {
		result.Type = "link"
	}
	return result
}

func normalizedThingID(value string) string {
	return strings.ToLower(thingIDRE.FindString(value))
}

func assignCommentDepths(comments []comment, postID string) {
	indexes := make(map[string]int, len(comments))
	for index := range comments {
		comments[index].ID = normalizedThingID(comments[index].ID)
		comments[index].ParentID = normalizedThingID(comments[index].ParentID)
		indexes[comments[index].ID] = index
	}
	postID = normalizedThingID(postID)
	resolved := make(map[int]bool, len(comments))
	visiting := make(map[int]bool, len(comments))
	var resolve func(int) int
	resolve = func(index int) int {
		if resolved[index] {
			return comments[index].Depth
		}
		if visiting[index] {
			return 0
		}
		visiting[index] = true
		depth := 0
		parent := comments[index].ParentID
		if parent != "" && parent != postID {
			if parentIndex, ok := indexes[parent]; ok {
				depth = resolve(parentIndex) + 1
			}
		}
		if depth > 8 {
			depth = 8
		}
		comments[index].Depth = depth
		delete(visiting, index)
		resolved[index] = true
		return depth
	}
	for index := range comments {
		resolve(index)
	}
}

func entryLink(e atomEntry) string {
	for _, link := range e.Links {
		if link.Rel == "alternate" || link.Rel == "" {
			return link.Href
		}
	}
	return ""
}

func allowedPostHost(host string) bool {
	return strings.EqualFold(host, "www.reddit.com") || strings.EqualFold(host, "reddit.com") || strings.EqualFold(host, "old.reddit.com")
}

func allowedNetworkURL(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	host := u.Hostname()
	if allowedPostHost(host) || strings.EqualFold(host, "embed.reddit.com") {
		return true
	}
	return allowedMediaURL(u.String())
}

func safeRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 3 {
		return errors.New("TOO MANY REDIRECTS")
	}
	if !allowedNetworkURL(req.URL) {
		return errors.New("UNSAFE REDIRECT BLOCKED")
	}
	return nil
}

func subredditFromLink(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) >= 2 && strings.EqualFold(parts[0], "r") && validSubreddit(parts[1]) {
		return parts[1]
	}
	return ""
}

func postsFromAtom(body []byte) ([]post, error) {
	var feed atomFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, err
	}
	posts := make([]post, 0, len(feed.Entries))
	for _, e := range feed.Entries {
		link := entryLink(e)
		u, err := url.Parse(link)
		if err != nil || !allowedPostHost(u.Hostname()) {
			continue
		}
		thumbURL := html.UnescapeString(e.Thumb.URL)
		if thumbURL != "" {
			thumb, parseErr := url.Parse(thumbURL)
			if parseErr != nil || thumb.Scheme != "https" || (!strings.HasSuffix(strings.ToLower(thumb.Hostname()), ".redd.it") && !strings.EqualFold(thumb.Hostname(), "preview.redd.it")) {
				thumbURL = ""
			}
		}
		entry := classifyPost(e, link)
		entry.ThumbURL = thumbURL
		posts = append(posts, entry)
	}
	if len(posts) == 0 {
		return nil, errors.New("feed contains no readable posts")
	}
	return posts, nil
}

func commentsFromAtom(body []byte, postID string) ([]comment, error) {
	var feed atomFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, err
	}
	comments := make([]comment, 0, len(feed.Entries))
	for _, entry := range feed.Entries {
		if entry.ID == postID || !strings.HasPrefix(entry.ID, "t1_") {
			continue
		}
		text := cleanHTML(entry.Content.Body)
		if text == "" {
			continue
		}
		comments = append(comments, comment{ID: entry.ID, ParentID: entry.Parent.Ref, Author: strings.TrimPrefix(entry.Author.Name, "/u/"), Text: text, Updated: entry.Updated})
	}
	assignCommentDepths(comments, postID)
	return comments, nil
}

func bestMediaSource(sources []redditMediaSource, fallback redditMediaSource) string {
	best := ""
	bestWidth := 0
	for _, source := range sources {
		candidate := safePublicURL(source.URL)
		if !allowedMediaURL(candidate) {
			continue
		}
		if source.Width <= 1280 && source.Width >= bestWidth {
			best, bestWidth = candidate, source.Width
		}
	}
	if best != "" {
		return best
	}
	candidate := safePublicURL(fallback.URL)
	if allowedMediaURL(candidate) {
		return candidate
	}
	return ""
}

func enrichPostFromReddit(existing post, data redditThingData) post {
	result := existing
	if data.Name != "" {
		result.ID = data.Name
	} else if data.ID != "" {
		result.ID = "t3_" + data.ID
	}
	if data.Title != "" {
		result.Title = data.Title
	}
	if data.Author != "" {
		result.Author = data.Author
	}
	if validSubreddit(data.Subreddit) {
		result.Subreddit = data.Subreddit
	}
	if data.Permalink != "" {
		result.Link = "https://old.reddit.com" + data.Permalink
	}
	if data.CreatedUTC > 0 {
		result.Updated = time.Unix(int64(data.CreatedUTC), 0)
	}
	result.Text = strings.TrimSpace(data.Selftext)
	result.MediaURLs = nil
	result.Outbound = safePublicURL(data.URLOverriddenByDest)
	if result.Outbound == "" {
		result.Outbound = safePublicURL(data.URL)
	}
	if parsed, err := url.Parse(result.Outbound); err == nil && allowedPostHost(parsed.Hostname()) && !isRedditGalleryURL(result.Outbound) {
		result.Outbound = ""
	}
	if data.IsGallery {
		for _, item := range data.GalleryData.Items {
			metadata, ok := data.MediaMetadata[item.MediaID]
			if !ok {
				continue
			}
			candidate := bestMediaSource(metadata.Previews, metadata.Source)
			result.MediaURLs = appendUniqueURL(result.MediaURLs, candidate)
		}
	}
	if len(result.MediaURLs) == 0 && len(data.Preview.Images) > 0 {
		preview := data.Preview.Images[0]
		candidate := bestMediaSource(preview.Resolutions, preview.Source)
		result.MediaURLs = appendUniqueURL(result.MediaURLs, candidate)
	}
	if len(result.MediaURLs) == 0 && allowedMediaURL(result.Outbound) {
		result.MediaURLs = appendUniqueURL(result.MediaURLs, result.Outbound)
	}
	thumbnail := safePublicURL(data.Thumbnail)
	if allowedMediaURL(thumbnail) {
		result.ThumbURL = thumbnail
	}
	switch {
	case data.IsGallery || len(result.MediaURLs) > 1:
		result.Type = "gallery"
	case data.IsSelf:
		result.Type = "text"
	case len(result.MediaURLs) > 0 || data.PostHint == "image":
		result.Type = "image"
	case result.Outbound != "":
		result.Type = "link"
	default:
		result.Type = "text"
	}
	return result
}

func appendRedditComments(target []comment, listing redditListing, depth int) []comment {
	for _, thing := range listing.Data.Children {
		if thing.Kind != "t1" || strings.TrimSpace(thing.Data.Body) == "" {
			continue
		}
		id := thing.Data.Name
		if id == "" && thing.Data.ID != "" {
			id = "t1_" + thing.Data.ID
		}
		entry := comment{
			ID:       id,
			ParentID: thing.Data.ParentID,
			Depth:    depth,
			Author:   thing.Data.Author,
			Text:     thing.Data.Body,
		}
		if thing.Data.CreatedUTC > 0 {
			entry.Updated = time.Unix(int64(thing.Data.CreatedUTC), 0)
		}
		target = append(target, entry)
		replies := bytes.TrimSpace(thing.Data.Replies)
		if len(replies) > 0 && replies[0] == '{' {
			var childListing redditListing
			if json.Unmarshal(replies, &childListing) == nil {
				target = appendRedditComments(target, childListing, depth+1)
			}
		}
	}
	return target
}

func threadFromJSON(body []byte, existing post) (post, []comment, error) {
	var listings []redditListing
	if err := json.Unmarshal(body, &listings); err != nil || len(listings) == 0 || len(listings[0].Data.Children) == 0 {
		return existing, nil, errors.New("THREAD FORMAT CHANGED")
	}
	postThing := listings[0].Data.Children[0]
	if postThing.Kind != "t3" {
		return existing, nil, errors.New("THREAD HAS NO POST")
	}
	enriched := enrichPostFromReddit(existing, postThing.Data)
	comments := []comment{}
	if len(listings) > 1 {
		comments = appendRedditComments(comments, listings[1], 0)
	}
	assignCommentDepths(comments, enriched.ID)
	return enriched, comments, nil
}

func decodeThumbnail(data []byte) (*thumbnailImage, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width*config.Height > 1024*1024 {
		return nil, errors.New("INVALID THUMBNAIL")
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return quantizeThumbnail(decoded, thumbWidth, thumbHeight), nil
}

func quantizeThumbnail(source image.Image, width, height int) *thumbnailImage {
	bounds := source.Bounds()
	result := &thumbnailImage{width: width, height: height, pixels: make([]uint32, width*height)}
	sourceWidth, sourceHeight := bounds.Dx(), bounds.Dy()
	background := color(246, 247, 248)
	for i := range result.pixels {
		result.pixels[i] = background
	}
	drawWidth, drawHeight := width, sourceHeight*width/sourceWidth
	if drawHeight > height {
		drawHeight = height
		drawWidth = sourceWidth * height / sourceHeight
	}
	offsetX, offsetY := (width-drawWidth)/2, (height-drawHeight)/2
	for y := 0; y < drawHeight; y++ {
		sy := bounds.Min.Y + y*sourceHeight/drawHeight
		for x := 0; x < drawWidth; x++ {
			sx := bounds.Min.X + x*sourceWidth/drawWidth
			r, g, b, _ := source.At(sx, sy).RGBA()
			result.pixels[(offsetY+y)*width+offsetX+x] = color(uint8(r>>8)&0xf8, uint8(g>>8)&0xfc, uint8(b>>8)&0xf8)
		}
	}
	return result
}

func (fb *framebuffer) drawThumbnail(x, y int, thumb *thumbnailImage) {
	if thumb == nil {
		return
	}
	for py := 0; py < thumb.height; py++ {
		for px := 0; px < thumb.width; px++ {
			fb.pixel(x+px, y+py, thumb.pixels[py*thumb.width+px])
		}
	}
}

type feedClient struct {
	http        *http.Client
	directory   string
	baseURL     string
	curlPath    string
	lastFetch   map[string]time.Time
	retryAfter  time.Time
	budgetMu    sync.Mutex
	embedBudget int
}

func newFeedClient(directory string) *feedClient {
	return &feedClient{
		http:        &http.Client{Timeout: 18 * time.Second, CheckRedirect: safeRedirect},
		directory:   directory,
		baseURL:     "https://www.reddit.com",
		curlPath:    "/mnt/SDCARD/.tmp_update/bin/curl",
		lastFetch:   make(map[string]time.Time),
		embedBudget: maxSessionEmbeds,
	}
}

func (c *feedClient) takeEmbedBudget() bool {
	c.budgetMu.Lock()
	defer c.budgetMu.Unlock()
	if c.embedBudget <= 0 {
		return false
	}
	c.embedBudget--
	return true
}

func safeContentType(value string) string {
	value = strings.TrimSpace(strings.SplitN(value, ";", 2)[0])
	if len(value) > 40 {
		value = value[:40]
	}
	for _, r := range value {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("/.-+", r) {
			return "unknown"
		}
	}
	if value == "" {
		return "unknown"
	}
	return value
}

func logHTTPResult(transport string, attempt, status int, proto, contentType string, started time.Time) {
	proto = strings.ReplaceAll(strings.TrimSpace(proto), " ", "_")
	if proto == "" {
		proto = "unknown"
	}
	log.Printf("feed transport=%s attempt=%d status=%d proto=%s type=%s elapsed_ms=%d",
		transport, attempt, status, proto, safeContentType(contentType), time.Since(started).Milliseconds())
}

func (c *feedClient) fetchWithCurl(endpoint string) ([]post, int, bool, error) {
	if c.curlPath == "" {
		return nil, 0, false, errors.New("curl disabled")
	}
	if _, err := os.Stat(c.curlPath); err != nil {
		return nil, 0, false, err
	}
	tmp, err := os.CreateTemp(c.directory, ".rss-curl-*")
	if err != nil {
		return nil, 0, true, err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	started := time.Now()
	cmd := exec.Command(c.curlPath,
		"--silent", "--show-error", "--max-time", "18", "--connect-timeout", "8",
		"--cacert", filepath.Join(c.directory, "cacert.pem"),
		"--user-agent", userAgent,
		"--header", "Accept: application/atom+xml,application/xml;q=0.9",
		"--output", tmpPath,
		"--write-out", "%{http_code}|%{http_version}|%{content_type}",
		endpoint,
	)
	meta, runErr := cmd.Output()
	parts := strings.SplitN(strings.TrimSpace(string(meta)), "|", 3)
	status, proto, contentType := 0, "unknown", "unknown"
	if len(parts) > 0 {
		status, _ = strconv.Atoi(parts[0])
	}
	if len(parts) > 1 {
		proto = parts[1]
	}
	if len(parts) > 2 {
		contentType = parts[2]
	}
	logHTTPResult("curl", 1, status, proto, contentType, started)
	if runErr != nil {
		return nil, status, true, errors.New("ONION CURL FAILED")
	}
	if status != http.StatusOK {
		return nil, status, true, fmt.Errorf("SERVICE HTTP %d", status)
	}
	info, err := os.Stat(tmpPath)
	if err != nil || info.Size() < 1 || info.Size() > maxFeedBytes {
		return nil, status, true, errors.New("INVALID CURL RESPONSE")
	}
	body, err := os.ReadFile(tmpPath)
	if err != nil {
		return nil, status, true, errors.New("CANNOT READ CURL RESPONSE")
	}
	posts, err := postsFromAtom(body)
	if err != nil {
		return nil, status, true, errors.New("FEED FORMAT CHANGED")
	}
	return posts, status, true, nil
}

func (c *feedClient) fetchRaw(endpoint, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", accept)
	resp, err := c.http.Do(req)
	if err == nil && resp.StatusCode == http.StatusOK {
		defer resp.Body.Close()
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if readErr == nil && int64(len(body)) <= limit {
			return body, nil
		}
	}
	if resp != nil {
		_ = resp.Body.Close()
	}
	if c.curlPath == "" {
		return nil, errors.New("RESOURCE UNAVAILABLE")
	}
	tmp, err := os.CreateTemp(c.directory, ".resource-curl-*")
	if err != nil {
		return nil, err
	}
	path := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(path)
	cmd := exec.Command(c.curlPath, "--silent", "--show-error", "--max-time", "18", "--connect-timeout", "8",
		"--cacert", filepath.Join(c.directory, "cacert.pem"), "--user-agent", userAgent, "--header", "Accept: "+accept,
		"--output", path, "--write-out", "%{http_code}", endpoint)
	meta, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(meta)) != "200" {
		return nil, errors.New("RESOURCE UNAVAILABLE")
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() < 1 || info.Size() > limit {
		return nil, errors.New("INVALID RESOURCE")
	}
	return os.ReadFile(path)
}

func commentFeedURLs(link string) ([]string, error) {
	u, err := url.Parse(link)
	if err != nil || !allowedPostHost(u.Hostname()) {
		return nil, errors.New("INVALID POST LINK")
	}
	u.Scheme = "https"
	u.RawQuery, u.Fragment = "", ""
	u.Path = strings.TrimRight(u.Path, "/") + "/.rss"
	u.RawQuery = "limit=100"
	u.Host = "old.reddit.com"
	oldURL := u.String()
	u.Host = "www.reddit.com"
	result := []string{oldURL, u.String()}
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	for index := 0; index+1 < len(segments); index++ {
		if strings.EqualFold(segments[index], "comments") && validRedditBase36ID(segments[index+1]) {
			shortPath := "/comments/" + strings.ToLower(segments[index+1]) + "/.rss"
			for _, host := range []string{"old.reddit.com", "www.reddit.com"} {
				short := &url.URL{Scheme: "https", Host: host, Path: shortPath, RawQuery: "limit=100"}
				if short.String() != result[0] && short.String() != result[1] {
					result = append(result, short.String())
				}
			}
			break
		}
	}
	return result, nil
}

func validRedditBase36ID(value string) bool {
	if len(value) < 3 || len(value) > 12 {
		return false
	}
	for _, r := range strings.ToLower(value) {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

func (c *feedClient) fetchCommentsEndpoint(p post, endpointIndex int) ([]comment, error) {
	cacheID := strings.TrimPrefix(normalizedThingID(p.ID), "t3_")
	if cacheID == "" {
		return nil, errors.New("INVALID POST ID")
	}
	endpoints, err := commentFeedURLs(p.Link)
	if err != nil {
		return nil, err
	}
	if endpointIndex < 0 || endpointIndex >= len(endpoints) {
		return nil, errors.New("COMMENTS ENDPOINT UNAVAILABLE")
	}
	body, err := c.fetchRaw(endpoints[endpointIndex], "application/atom+xml,application/xml;q=0.9", maxFeedBytes)
	if err != nil {
		return nil, err
	}
	comments, err := commentsFromAtom(body, p.ID)
	if err != nil {
		return nil, err
	}
	cachePath := filepath.Join(c.directory, "comments-"+cacheID+".json")
	if data, marshalErr := json.Marshal(commentCacheFile{FetchedAt: time.Now().UTC(), Comments: comments}); marshalErr == nil {
		_ = os.WriteFile(cachePath, data, 0600)
	}
	return comments, nil
}

func (c *feedClient) fetchComments(p post) ([]comment, error) {
	cacheID := strings.TrimPrefix(normalizedThingID(p.ID), "t3_")
	if cacheID == "" {
		return nil, errors.New("INVALID POST ID")
	}
	cachePath := filepath.Join(c.directory, "comments-"+cacheID+".json")
	var fallback []comment
	if data, err := os.ReadFile(cachePath); err == nil {
		var cached commentCacheFile
		if json.Unmarshal(data, &cached) == nil {
			fallback = cached.Comments
			if time.Since(cached.FetchedAt) < maxCacheAge {
				return cached.Comments, nil
			}
		}
	}
	comments, err := c.fetchCommentsEndpoint(p, 0)
	if err == nil {
		return comments, nil
	}
	if len(fallback) > 0 {
		log.Printf("comments source=stale-cache count=%d", len(fallback))
		return fallback, nil
	}
	log.Printf("comments unavailable: %v", err)
	return nil, err
}

func threadJSONURL(link string) (string, error) {
	u, err := url.Parse(link)
	if err != nil || !allowedPostHost(u.Hostname()) {
		return "", errors.New("INVALID POST LINK")
	}
	// The public JSON listing is available on www even when old.reddit serves
	// the RSS page but refuses its JSON variant on the same network.
	u.Scheme, u.Host = "https", "www.reddit.com"
	u.Fragment = ""
	u.Path = strings.TrimRight(u.Path, "/") + ".json"
	query := u.Query()
	query.Set("raw_json", "1")
	query.Set("limit", "100")
	query.Set("depth", "8")
	u.RawQuery = query.Encode()
	return u.String(), nil
}

func threadCachePath(directory, postID string) string {
	id := strings.TrimPrefix(normalizedThingID(postID), "t3_")
	if id == "" {
		id = "unknown"
	}
	return filepath.Join(directory, "thread-"+id+".json")
}

func saveThreadCache(path string, p post, comments []comment) {
	data, err := json.Marshal(threadCacheFile{FetchedAt: time.Now().UTC(), Post: p, Comments: comments})
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0600) == nil {
		_ = os.Rename(tmp, path)
	}
}

func commentEmbedURL(link, commentID string) (string, error) {
	u, err := url.Parse(link)
	commentID = strings.TrimPrefix(normalizedThingID(commentID), "t1_")
	if err != nil || !allowedPostHost(u.Hostname()) || commentID == "" {
		return "", errors.New("INVALID COMMENT LINK")
	}
	u.Scheme, u.Host = "https", "embed.reddit.com"
	u.RawQuery, u.Fragment = "", ""
	u.Path = strings.TrimRight(u.Path, "/") + "/" + commentID + "/"
	return u.String(), nil
}

func (c *feedClient) fetchEmbedTail(endpoint string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Range", "bytes=-48000")
	client := *c.http
	client.Timeout = 7 * time.Second
	resp, requestErr := client.Do(req)
	if requestErr == nil && (resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent) {
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxEmbedBytes+1))
		_ = resp.Body.Close()
		if readErr == nil && len(body) <= maxEmbedBytes {
			return body, nil
		}
	} else if resp != nil {
		_ = resp.Body.Close()
	}
	if c.curlPath == "" {
		return nil, errors.New("COMMENT CONTEXT UNAVAILABLE")
	}
	tmp, err := os.CreateTemp(c.directory, ".embed-curl-*")
	if err != nil {
		return nil, err
	}
	path := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(path)
	cmd := exec.Command(c.curlPath, "--silent", "--show-error", "--max-time", "7", "--connect-timeout", "4",
		"--cacert", filepath.Join(c.directory, "cacert.pem"), "--user-agent", userAgent, "--header", "Accept: text/html",
		"--range", "-48000", "--output", path, "--write-out", "%{http_code}", endpoint)
	status, runErr := cmd.Output()
	code := strings.TrimSpace(string(status))
	if runErr != nil || (code != "200" && code != "206") {
		return nil, errors.New("COMMENT CONTEXT UNAVAILABLE")
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() < 1 || info.Size() > maxEmbedBytes {
		return nil, errors.New("INVALID COMMENT CONTEXT")
	}
	return os.ReadFile(path)
}

func parentFromEmbed(body []byte, commentID string) (string, bool) {
	commentID = normalizedThingID(commentID)
	decoded := html.UnescapeString(string(body))
	marker := `"id":"` + commentID + `"`
	start := strings.Index(strings.ToLower(decoded), strings.ToLower(marker))
	if start < 0 {
		return "", false
	}
	end := start + 700
	if end > len(decoded) {
		end = len(decoded)
	}
	if match := parentIDRE.FindStringSubmatch(decoded[start:end]); len(match) > 1 {
		return normalizedThingID(match[1]), true
	}
	return "", true
}

func orderCommentTree(comments []comment, postID string) []comment {
	postID = normalizedThingID(postID)
	children := make(map[string][]int)
	for index, entry := range comments {
		parent := normalizedThingID(entry.ParentID)
		if parent == "" {
			parent = postID
		}
		children[parent] = append(children[parent], index)
	}
	ordered := make([]comment, 0, len(comments))
	seen := make(map[int]bool, len(comments))
	var appendChildren func(string)
	appendChildren = func(parent string) {
		for _, index := range children[parent] {
			if seen[index] {
				continue
			}
			seen[index] = true
			ordered = append(ordered, comments[index])
			appendChildren(normalizedThingID(comments[index].ID))
		}
	}
	appendChildren(postID)
	for index, entry := range comments {
		if !seen[index] {
			ordered = append(ordered, entry)
		}
	}
	return ordered
}

func (c *feedClient) resolveCommentTree(p post, comments []comment) ([]comment, bool) {
	resolved := append([]comment(nil), comments...)
	indexes := make([]int, 0, len(resolved))
	for index := range resolved {
		if len(indexes) < maxTreeEmbedCalls && resolved[index].ParentID == "" {
			indexes = append(indexes, index)
		}
	}
	changed := false
	requests := 0
	for _, index := range indexes {
		if !c.takeEmbedBudget() {
			break
		}
		requests++
		endpoint, err := commentEmbedURL(p.Link, resolved[index].ID)
		if err != nil {
			continue
		}
		body, err := c.fetchEmbedTail(endpoint)
		if err != nil {
			// One failed embed request is enough evidence that this fallback is
			// unavailable. Stop immediately instead of spending Reddit's request
			// limit on the rest of the thread.
			break
		}
		parent, ok := parentFromEmbed(body, resolved[index].ID)
		if !ok {
			continue
		}
		if parent == "" {
			parent = normalizedThingID(p.ID)
		}
		resolved[index].ParentID = parent
		changed = true
	}
	if changed {
		assignCommentDepths(resolved, p.ID)
		resolved = orderCommentTree(resolved, p.ID)
		saveThreadCache(threadCachePath(c.directory, p.ID), p, resolved)
	}
	nested := 0
	for _, entry := range resolved {
		if entry.Depth > 0 {
			nested++
		}
	}
	log.Printf("comment tree source=embed comments=%d lookups=%d resolved=%t nested=%d", len(resolved), requests, changed, nested)
	return resolved, changed
}

func (c *feedClient) fetchThread(p post) (post, []comment, error) {
	cachePath := threadCachePath(c.directory, p.ID)
	var fallback *threadCacheFile
	if data, err := os.ReadFile(cachePath); err == nil {
		var cached threadCacheFile
		if json.Unmarshal(data, &cached) == nil && cached.Post.Title != "" {
			fallback = &cached
			// A flat RSS fallback is useful immediately, but it must not block a
			// later one-request JSON retry which restores the real tree.
			if time.Since(cached.FetchedAt) < maxCacheAge && commentsHaveTree(cached.Comments) {
				return cached.Post, cached.Comments, nil
			}
		}
	}
	// RSS and its local cache are the fast path. The richer JSON tree is loaded
	// asynchronously after these comments are already visible.
	comments, err := c.fetchComments(p)
	if err != nil {
		if fallback != nil {
			log.Printf("thread source=stale-cache comments=%d", len(fallback.Comments))
			return fallback.Post, fallback.Comments, nil
		}
		return p, nil, err
	}
	// Do not promote a flat RSS result to a complete thread cache: the
	// background JSON/parent pass may still replace it with the real tree.
	log.Printf("comment tree source=rss comments=%d", len(comments))
	return p, comments, nil
}

func commentsHaveTree(comments []comment) bool {
	for _, entry := range comments {
		if entry.ParentID != "" || entry.Depth > 0 {
			return true
		}
	}
	return false
}

func (c *feedClient) fetchThreadJSON(p post) (post, []comment, error) {
	endpoint, err := threadJSONURL(p.Link)
	if err != nil {
		return p, nil, err
	}
	body, err := c.fetchRaw(endpoint, "application/json", maxThreadBytes)
	if err != nil {
		return p, nil, err
	}
	enriched, comments, err := threadFromJSON(body, p)
	if err != nil {
		return p, nil, err
	}
	saveThreadCache(threadCachePath(c.directory, p.ID), enriched, comments)
	return enriched, comments, nil
}

func decodeMedia(data []byte) (*thumbnailImage, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 8*1024*1024 {
		return nil, errors.New("INVALID IMAGE")
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return quantizeThumbnail(decoded, detailMediaWidth, detailMediaHeight), nil
}

func (c *feedClient) fetchMedia(p post, mediaURL string, index int) (*thumbnailImage, error) {
	mediaURL = safePublicURL(mediaURL)
	if !allowedMediaURL(mediaURL) {
		return nil, errors.New("UNSUPPORTED IMAGE HOST")
	}
	sum := sha256.Sum256([]byte(mediaURL))
	id := strings.TrimPrefix(normalizedThingID(p.ID), "t3_")
	cachePath := filepath.Join(c.directory, fmt.Sprintf("media-%s-%d-%x.img", id, index, sum[:5]))
	if info, err := os.Stat(cachePath); err == nil && info.Size() > 0 && info.Size() <= maxMediaBytes {
		if body, readErr := os.ReadFile(cachePath); readErr == nil {
			if decoded, decodeErr := decodeMedia(body); decodeErr == nil {
				return decoded, nil
			}
		}
	}
	body, err := c.fetchRaw(mediaURL, "image/jpeg,image/png,image/gif,image/*;q=0.8", maxMediaBytes)
	if err != nil {
		return nil, err
	}
	decoded, err := decodeMedia(body)
	if err == nil {
		_ = os.WriteFile(cachePath, body, 0600)
	}
	return decoded, err
}

func (c *feedClient) fetchThumbnail(p post) (*thumbnailImage, error) {
	if p.ThumbURL == "" {
		return nil, errors.New("NO THUMBNAIL")
	}
	cacheID := strings.TrimPrefix(normalizedThingID(p.ID), "t3_")
	if cacheID == "" {
		return nil, errors.New("INVALID POST ID")
	}
	cachePath := filepath.Join(c.directory, "thumb-"+cacheID+".img")
	if body, err := os.ReadFile(cachePath); err == nil {
		if decoded, decodeErr := decodeThumbnail(body); decodeErr == nil {
			return decoded, nil
		}
	}
	body, err := c.fetchRaw(p.ThumbURL, "image/jpeg,image/*;q=0.8", 900<<10)
	if err != nil {
		return nil, err
	}
	decoded, err := decodeThumbnail(body)
	if err == nil {
		_ = os.WriteFile(cachePath, body, 0600)
	}
	return decoded, err
}

func feedEndpoints(baseURL, subreddit, sort string) []string {
	baseURL = strings.TrimRight(baseURL, "/")
	root := baseURL + "/r/" + subreddit
	paths := []string{root + ".rss", root + "/.rss"}
	query := "?limit=100"
	if sort == "new" {
		paths = []string{root + "/new.rss", root + "/new/.rss"}
	} else if sort == "top" {
		paths = []string{root + "/top.rss", root + "/top/.rss"}
		query = "?t=week&limit=100"
	}
	result := []string{paths[0] + query, paths[1] + query}
	parsedBase, _ := url.Parse(baseURL)
	if strings.EqualFold(parsedBase.Hostname(), "www.reddit.com") || strings.EqualFold(parsedBase.Hostname(), "reddit.com") {
		oldRoot := "https://old.reddit.com/r/" + subreddit
		oldPath := oldRoot + "/.rss"
		if sort == "top" {
			oldPath = oldRoot + "/top/.rss"
		}
		result = []string{paths[0] + query, oldPath + query, paths[1] + query}
	}
	return result
}

func feedPageEndpoint(baseURL, subreddit, sort, after string, count int) (string, error) {
	endpoints := feedEndpoints(baseURL, subreddit, sort)
	if len(endpoints) == 0 {
		return "", errors.New("NO FEED ENDPOINT")
	}
	u, err := url.Parse(endpoints[0])
	if err != nil {
		return "", err
	}
	query := u.Query()
	query.Set("limit", "100")
	query.Set("after", normalizedThingID(after))
	query.Set("count", strconv.Itoa(count))
	u.RawQuery = query.Encode()
	return u.String(), nil
}

func postIdentity(entry post) string {
	if id := normalizedThingID(entry.ID); id != "" {
		return id
	}
	return strings.ToLower(strings.TrimSpace(entry.Link))
}

func mergePostPage(existing, page []post, preferPage bool) ([]post, int) {
	result := make([]post, 0, len(existing)+len(page))
	seen := make(map[string]bool, len(existing)+len(page))
	appendPosts := func(posts []post) {
		for _, entry := range posts {
			key := postIdentity(entry)
			if key == "" || seen[key] || len(result) >= maxFeedPosts {
				continue
			}
			seen[key] = true
			result = append(result, entry)
		}
	}
	if preferPage {
		appendPosts(page)
		appendPosts(existing)
	} else {
		appendPosts(existing)
		appendPosts(page)
	}
	added := len(result) - len(existing)
	if added < 0 {
		added = 0
	}
	return result, added
}

func validSubreddit(s string) bool {
	if len(s) < 1 || len(s) > 21 {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return false
		}
	}
	return true
}

func (c *feedClient) cachePath(subreddit, sort string) string {
	return filepath.Join(c.directory, "cache-"+strings.ToLower(subreddit)+"-"+sort+".json")
}

func (c *feedClient) loadCache(subreddit, sort string) ([]post, time.Time, bool, error) {
	data, err := os.ReadFile(c.cachePath(subreddit, sort))
	if err != nil {
		return nil, time.Time{}, false, err
	}
	var cache cacheFile
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil, time.Time{}, false, err
	}
	if cache.Version != cacheVersion && cache.Version != 3 && cache.Version != 2 {
		return nil, time.Time{}, false, errors.New("old cache format")
	}
	if cache.Version == 2 {
		for index := range cache.Posts {
			if cache.Posts[index].Subreddit == "" {
				cache.Posts[index].Subreddit = subredditFromLink(cache.Posts[index].Link)
			}
		}
	}
	// Versions 2 and 3 could contain only the community's small share of a
	// combined feed. Keep those posts as an offline fallback, but refresh the
	// selected community once so it can receive the full 100-entry feed.
	partial := cache.Partial || cache.Version < cacheVersion
	return cache.Posts, cache.FetchedAt, partial, nil
}

func (c *feedClient) saveCache(subreddit, sort string, posts []post) {
	c.saveCacheState(subreddit, sort, posts, false)
}

func (c *feedClient) savePartialCache(subreddit, sort string, posts []post) {
	c.saveCacheState(subreddit, sort, posts, true)
}

func (c *feedClient) saveCacheState(subreddit, sort string, posts []post, partial bool) {
	data, err := json.Marshal(cacheFile{Version: cacheVersion, FetchedAt: time.Now().UTC(), Partial: partial, Posts: posts})
	if err != nil {
		return
	}
	path := c.cachePath(subreddit, sort)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0600) == nil {
		_ = os.Rename(tmp, path)
	}
}

func (c *feedClient) cacheNeedsExpansion(subreddit, sort string) bool {
	_, fetchedAt, partial, err := c.loadCache(subreddit, sort)
	return err == nil && partial && time.Since(fetchedAt) < maxCacheAge
}

func (c *feedClient) cacheNeedsRefresh(subreddit, sort string, age time.Duration) bool {
	_, fetchedAt, _, err := c.loadCache(subreddit, sort)
	if err != nil || fetchedAt.IsZero() {
		return false
	}
	return time.Since(fetchedAt) >= age
}

func ordinarySubreddits(subreddits []string) []string {
	result := make([]string, 0, len(subreddits))
	seen := make(map[string]bool)
	for _, subreddit := range subreddits {
		key := strings.ToLower(subreddit)
		if key == "all" || key == "popular" || seen[key] || !validSubreddit(subreddit) {
			continue
		}
		seen[key] = true
		result = append(result, subreddit)
	}
	return result
}

func postsForSubreddit(posts []post, subreddit string) []post {
	result := make([]post, 0, len(posts))
	for _, entry := range posts {
		if strings.EqualFold(entry.Subreddit, subreddit) {
			result = append(result, entry)
		}
	}
	return result
}

func multiFeedEndpoint(baseURL string, communities []string) string {
	baseURL = strings.TrimRight(baseURL, "/")
	parsed, _ := url.Parse(baseURL)
	if strings.EqualFold(parsed.Hostname(), "www.reddit.com") || strings.EqualFold(parsed.Hostname(), "reddit.com") {
		baseURL = "https://old.reddit.com"
	}
	return baseURL + "/r/" + strings.Join(communities, "+") + "/.rss?limit=100"
}

func (c *feedClient) checkCommunity(name string) (string, []post, error) {
	name = normalizeSubredditInput(name)
	if !validSubreddit(name) {
		return "", nil, errors.New("INVALID COMMUNITY NAME")
	}
	endpoint := multiFeedEndpoint(c.baseURL, []string{name})
	body, err := c.fetchRaw(endpoint, "application/atom+xml,application/xml;q=0.9", maxFeedBytes)
	if err != nil {
		return "", nil, errors.New("COMMUNITY CHECK UNAVAILABLE")
	}
	posts, err := postsFromAtom(body)
	if err != nil || len(posts) == 0 {
		return "", nil, errors.New("COMMUNITY NOT FOUND OR EMPTY")
	}
	canonical := name
	for _, entry := range posts {
		if validSubreddit(entry.Subreddit) {
			canonical = entry.Subreddit
			break
		}
	}
	c.saveCache(canonical, "hot", posts)
	return canonical, posts, nil
}

// seedCommunityCaches uses one multi-community RSS request and splits it into
// local feeds. Reddit often permits the first anonymous request from a device
// and rate-limits immediate follow-ups, so requesting every community
// separately makes the sidebar appear broken even though every name is valid.
func (c *feedClient) seedCommunityCaches(subreddits []string) bool {
	communities := ordinarySubreddits(subreddits)
	if len(communities) == 0 {
		return false
	}
	missing := false
	for _, subreddit := range communities {
		_, fetchedAt, _, err := c.loadCache(subreddit, "hot")
		if err != nil || time.Since(fetchedAt) >= maxCacheAge {
			missing = true
			break
		}
	}
	if !missing {
		return false
	}
	endpoint := multiFeedEndpoint(c.baseURL, communities)
	body, err := c.fetchRaw(endpoint, "application/atom+xml,application/xml;q=0.9", maxFeedBytes)
	if err != nil {
		log.Printf("community seed failed: %v", err)
		return false
	}
	posts, err := postsFromAtom(body)
	if err != nil {
		log.Printf("community seed format failed: %v", err)
		return false
	}
	for _, subreddit := range communities {
		if filtered := postsForSubreddit(posts, subreddit); len(filtered) > 0 {
			c.savePartialCache(subreddit, "hot", filtered)
		}
	}
	// Home and Popular remain useful without requiring a second request. They
	// show the combined public feeds configured in subreddits.txt.
	c.saveCache("all", "hot", posts)
	c.saveCache("popular", "hot", posts)
	return true
}

func (c *feedClient) fetch(subreddit, sort string, force bool) ([]post, bool, error) {
	if !validSubreddit(subreddit) {
		return nil, false, errors.New("invalid subreddit")
	}
	if sort == "new" {
		posts, cached, err := c.fetch(subreddit, "hot", force)
		if err != nil {
			return nil, cached, err
		}
		posts = append([]post(nil), posts...)
		stdsort.SliceStable(posts, func(i, j int) bool { return posts[i].Updated.After(posts[j].Updated) })
		return posts, cached, nil
	}
	cached, _, _, cacheErr := c.loadCache(subreddit, sort)
	// Never spend the first anonymous request of a session refreshing content
	// which is already readable. START still forces a refresh; normal browsing
	// reserves the request for comments or an explicit next page.
	if !force && cacheErr == nil {
		return cached, true, nil
	}
	// A combined Home cache gives an immediate community view. The full
	// 100-entry request is deferred until the user reaches the end of this feed,
	// avoiding a second Reddit request immediately after startup.
	if !force && sort == "hot" && !strings.EqualFold(subreddit, "all") && !strings.EqualFold(subreddit, "popular") {
		if home, homeFetchedAt, _, homeErr := c.loadCache("all", "hot"); homeErr == nil && time.Since(homeFetchedAt) < maxCacheAge {
			if filtered := postsForSubreddit(home, subreddit); len(filtered) > 0 {
				c.savePartialCache(subreddit, sort, filtered)
				return filtered, true, nil
			}
		}
	}
	if time.Now().Before(c.retryAfter) {
		if cacheErr == nil {
			if force {
				return cached, true, errors.New("RATE LIMIT - SHOWING CACHE")
			}
			return cached, true, nil
		}
		return nil, false, fmt.Errorf("SERVICE PAUSED UNTIL %s", c.retryAfter.Format("15:04"))
	}
	requestKey := strings.ToLower(subreddit) + ":" + sort
	if last := c.lastFetch[requestKey]; !last.IsZero() && time.Since(last) < minFetchGap {
		if cacheErr == nil {
			if force {
				remaining := int((minFetchGap-time.Since(last))/time.Second) + 1
				return cached, true, fmt.Errorf("WAIT %d SEC - SHOWING CACHE", remaining)
			}
			return cached, true, nil
		}
		return nil, false, errors.New("PLEASE WAIT 30 SECONDS")
	}
	var lastErr error
	endpoints := feedEndpoints(c.baseURL, subreddit, sort)
	for attempt, endpoint := range endpoints {
		req, _ := http.NewRequest(http.MethodGet, endpoint, nil)
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Accept", "application/atom+xml,application/xml;q=0.9")
		started := time.Now()
		c.lastFetch[requestKey] = started
		resp, err := c.http.Do(req)
		if err != nil {
			log.Printf("feed transport=go attempt=%d error=network elapsed_ms=%d", attempt+1, time.Since(started).Milliseconds())
			lastErr = errors.New("NETWORK UNAVAILABLE")
			posts, curlStatus, tried, curlErr := c.fetchWithCurl(endpoint)
			if curlErr == nil {
				c.saveCache(subreddit, sort, posts)
				return posts, false, nil
			}
			if tried {
				lastErr = curlErr
				if curlStatus == http.StatusTooManyRequests {
					lastErr = errors.New("RATE LIMIT - TRY LATER")
					c.retryAfter = time.Now().Add(10 * time.Minute)
					break
				}
				if attempt+1 < len(endpoints) {
					continue
				}
			}
			break
		}
		logHTTPResult("go", attempt+1, resp.StatusCode, resp.Proto, resp.Header.Get("Content-Type"), started)
		if resp.StatusCode == http.StatusTooManyRequests {
			_ = resp.Body.Close()
			lastErr = errors.New("RATE LIMIT - TRY LATER")
			wait := 10 * time.Minute
			if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 && seconds <= 3600 {
				wait = time.Duration(seconds) * time.Second
			}
			c.retryAfter = time.Now().Add(wait)
			break
		}
		if resp.StatusCode == http.StatusForbidden {
			_ = resp.Body.Close()
			lastErr = errors.New("NETWORK ACCESS REFUSED (403)")
			posts, curlStatus, tried, curlErr := c.fetchWithCurl(endpoint)
			if curlErr == nil {
				c.saveCache(subreddit, sort, posts)
				return posts, false, nil
			}
			if tried {
				if curlStatus == http.StatusForbidden {
					lastErr = errors.New("NETWORK ACCESS REFUSED (403)")
				} else if curlStatus == http.StatusTooManyRequests {
					lastErr = errors.New("RATE LIMIT - TRY LATER")
				} else {
					lastErr = curlErr
				}
				if curlStatus != http.StatusTooManyRequests && attempt+1 < len(endpoints) {
					continue
				}
				if curlStatus == http.StatusTooManyRequests {
					c.retryAfter = time.Now().Add(10 * time.Minute)
				}
				break
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			status := resp.StatusCode
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("SERVICE HTTP %d", status)
			break
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxFeedBytes+1))
		_ = resp.Body.Close()
		if readErr != nil || len(body) > maxFeedBytes {
			lastErr = errors.New("INVALID FEED RESPONSE")
			break
		}
		posts, parseErr := postsFromAtom(body)
		if parseErr != nil {
			lastErr = errors.New("FEED FORMAT CHANGED")
			break
		}
		c.saveCache(subreddit, sort, posts)
		return posts, false, nil
	}
	if cacheErr == nil {
		if force && lastErr != nil {
			return cached, true, fmt.Errorf("%v - SHOWING CACHE", lastErr)
		}
		return cached, true, nil
	}
	if lastErr == nil {
		lastErr = errors.New("SERVICE UNAVAILABLE")
	}
	log.Printf("feed request failed: %v", lastErr)
	return nil, false, lastErr
}

func (c *feedClient) fetchMore(subreddit, sort string, current []post) ([]post, int, bool, error) {
	if !validSubreddit(subreddit) || len(current) == 0 {
		return current, 0, false, errors.New("CANNOT LOAD NEXT PAGE")
	}
	_, _, partial, cacheErr := c.loadCache(subreddit, sort)
	if cacheErr == nil && partial {
		page, cached, err := c.fetch(subreddit, sort, true)
		if err != nil {
			return current, 0, true, err
		}
		if cached {
			return current, 0, true, errors.New("MORE POSTS TEMPORARILY UNAVAILABLE")
		}
		merged, added := mergePostPage(current, page, true)
		c.saveCache(subreddit, sort, merged)
		return merged, added, len(page) > 0 && len(merged) < maxFeedPosts, nil
	}
	if time.Now().Before(c.retryAfter) {
		return current, 0, true, fmt.Errorf("SERVICE PAUSED UNTIL %s", c.retryAfter.Format("15:04"))
	}
	after := postIdentity(current[len(current)-1])
	if after == "" {
		return current, 0, false, errors.New("NEXT PAGE CURSOR UNAVAILABLE")
	}
	requestKey := strings.ToLower(subreddit) + ":" + sort + ":page"
	if last := c.lastFetch[requestKey]; !last.IsZero() && time.Since(last) < minFetchGap {
		return current, 0, true, errors.New("PLEASE WAIT 30 SECONDS")
	}
	endpoint, err := feedPageEndpoint(c.baseURL, subreddit, sort, after, len(current))
	if err != nil {
		return current, 0, false, err
	}
	c.lastFetch[requestKey] = time.Now()
	body, err := c.fetchRaw(endpoint, "application/atom+xml,application/xml;q=0.9", maxFeedBytes)
	if err != nil {
		return current, 0, true, errors.New("NEXT PAGE UNAVAILABLE")
	}
	page, err := postsFromAtom(body)
	if err != nil {
		return current, 0, false, errors.New("NEXT PAGE FORMAT CHANGED")
	}
	merged, added := mergePostPage(current, page, false)
	if added > 0 {
		c.saveCache(subreddit, sort, merged)
	}
	hasMore := len(page) > 0 && added > 0 && len(merged) < maxFeedPosts
	log.Printf("feed page received=%d added=%d total=%d", len(page), added, len(merged))
	return merged, added, hasMore, nil
}

func (c *feedClient) search(query string) ([]post, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("ENTER A SEARCH QUERY")
	}
	if len([]rune(query)) > 128 {
		return nil, errors.New("SEARCH QUERY TOO LONG")
	}
	endpoints := []string{
		"https://old.reddit.com/search.rss?q=" + url.QueryEscape(query) + "&sort=relevance&t=all&limit=25",
		"https://www.reddit.com/search.rss?q=" + url.QueryEscape(query) + "&sort=relevance&t=all&limit=25",
	}
	var body []byte
	var err error
	for _, endpoint := range endpoints {
		body, err = c.fetchRaw(endpoint, "application/atom+xml,application/xml;q=0.9", maxFeedBytes)
		if err == nil {
			break
		}
	}
	if err != nil {
		return nil, errors.New("SEARCH UNAVAILABLE")
	}
	posts, err := postsFromAtom(body)
	if err != nil {
		return nil, errors.New("SEARCH FORMAT CHANGED")
	}
	return posts, nil
}

type app struct {
	fb                *framebuffer
	client            *feedClient
	subreddits        []string
	subIndex          int
	sortIndex         int
	posts             []post
	selected          int
	page              int
	feedScroll        int
	feedTarget        int
	detail            bool
	detailLine        int
	detailTarget      int
	magnifier         bool
	magnifierX        int
	magnifierY        int
	magnifierTargetX  int
	magnifierTargetY  int
	loading           bool
	loadingMore       bool
	feedHasMore       bool
	feedMoreResults   chan feedMoreResult
	refreshingFeed    bool
	feedRefreshResult chan feedRefreshResult
	communities       bool
	communitySelected int
	comments          []comment
	commentsError     string
	commentRetrying   bool
	commentTreeResult chan commentTreeResult
	galleryIndex      int
	thumbnails        map[string]*thumbnailImage
	thumbnailQueued   map[string]bool
	thumbnailResults  chan thumbnailResult
	mediaImages       map[string]*thumbnailImage
	mediaQueued       map[string]bool
	mediaFailed       map[string]bool
	mediaResults      chan mediaResult
	status            string
	keyboard          bool
	kbRow             int
	kbCol             int
	kbLayout          int
	query             string
	searchMode        bool
	addingCommunity   bool
	keyboardError     string
}

var sorts = []string{"hot", "new", "top"}

func loadSubreddits(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return []string{"all", "popular", "MiyooMini", "SBCGaming", "retrogaming", "linux_gaming"}
	}
	result := []string{"all", "popular"}
	seen := map[string]bool{"all": true, "popular": true}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "r/"))
		key := strings.ToLower(line)
		if validSubreddit(line) && !seen[key] {
			result = append(result, line)
			seen[key] = true
		}
	}
	if len(result) == 0 {
		return []string{"all", "popular", "MiyooMini"}
	}
	return result
}

func saveSubreddits(path string, subreddits []string) error {
	var data strings.Builder
	for index, subreddit := range subreddits {
		if index < 2 || !validSubreddit(subreddit) {
			continue
		}
		data.WriteString(subreddit)
		data.WriteByte('\n')
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(data.String()), 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func normalizeSubredditInput(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && strings.EqualFold(value[:2], "r/") {
		value = value[2:]
	}
	return strings.TrimSpace(value)
}

func (a *app) load(force bool) bool {
	a.loadingMore = false
	a.feedHasMore = false
	a.loading = true
	a.status = "LOADING RSS..."
	a.render()
	posts, cached, err := a.client.fetch(a.subreddits[a.subIndex], sorts[a.sortIndex], force)
	a.loading = false
	if err != nil {
		a.status = truncate(err.Error(), 60)
		// Keep the previous feed visible when another community is temporarily
		// rate-limited. A network error must not blank the whole application.
		return false
	}
	if sorts[a.sortIndex] == "new" {
		stdsort.SliceStable(posts, func(i, j int) bool { return posts[i].Updated.After(posts[j].Updated) })
	}
	a.posts, a.selected, a.page, a.feedScroll, a.feedTarget = posts, 0, 0, 0, 0
	a.feedHasMore = !a.searchMode && len(posts) > 0 && len(posts) < maxFeedPosts
	a.status = fmt.Sprintf("%d POSTS", len(posts))
	if cached {
		a.status += " - CACHED"
	}
	a.queueAllThumbnails()
	if cached && !force && a.client.cacheNeedsRefresh(a.subreddits[a.subIndex], sorts[a.sortIndex], autoRefreshAge) {
		a.queueFeedRefresh(true)
	}
	return true
}

func (a *app) queueFeedRefresh(background bool) bool {
	if a.client == nil || a.searchMode || a.detail {
		return false
	}
	if a.refreshingFeed || a.loadingMore {
		if !background {
			a.status = "NETWORK REQUEST IN PROGRESS"
		}
		return false
	}
	if a.feedRefreshResult == nil {
		a.feedRefreshResult = make(chan feedRefreshResult, 1)
	}
	subreddit, sort := a.subreddits[a.subIndex], sorts[a.sortIndex]
	a.refreshingFeed = true
	if background {
		a.status = fmt.Sprintf("%d POSTS - REFRESHING", len(a.posts))
	} else {
		a.status = "REFRESHING..."
	}
	go func() {
		posts, _, err := a.client.fetch(subreddit, sort, true)
		a.feedRefreshResult <- feedRefreshResult{subreddit: subreddit, sort: sort, posts: posts, err: err}
	}()
	return true
}

func (a *app) search() bool {
	a.loadingMore, a.feedHasMore = false, false
	a.loading = true
	a.status = "SEARCHING..."
	a.render()
	posts, err := a.client.search(a.query)
	a.loading = false
	if err != nil {
		a.status = truncate(err.Error(), 60)
		return false
	}
	a.posts, a.selected, a.page, a.feedScroll, a.feedTarget = posts, 0, 0, 0, 0
	a.searchMode = true
	a.status = fmt.Sprintf("%d RESULTS", len(posts))
	a.queueAllThumbnails()
	return true
}

func (a *app) startCommunityAdd() {
	a.addingCommunity = true
	a.keyboard = true
	a.communities = false
	a.keyboardError = ""
	a.query = ""
	a.kbLayout, a.kbRow, a.kbCol = 0, 0, 0
}

func (a *app) addCommunity() bool {
	name := normalizeSubredditInput(a.query)
	if !validSubreddit(name) {
		a.keyboardError = "USE 1-21 LETTERS, NUMBERS OR _"
		return false
	}
	for index, existing := range a.subreddits {
		if strings.EqualFold(existing, name) {
			a.keyboard, a.addingCommunity, a.keyboardError = false, false, ""
			a.query, a.communities = "", false
			a.subIndex, a.communitySelected, a.sortIndex = index, index, 0
			return a.load(false)
		}
	}
	if a.client == nil {
		a.keyboardError = "COMMUNITY CHECK UNAVAILABLE"
		return false
	}
	a.keyboardError = "CHECKING RSS..."
	a.render()
	canonical, posts, err := a.client.checkCommunity(name)
	if err != nil {
		a.keyboardError = err.Error()
		return false
	}
	for index, existing := range a.subreddits {
		if strings.EqualFold(existing, canonical) {
			a.keyboard, a.addingCommunity, a.keyboardError = false, false, ""
			a.query, a.communities = "", false
			a.subIndex, a.communitySelected, a.sortIndex = index, index, 0
			a.posts, a.selected, a.feedScroll, a.feedTarget = posts, 0, 0, 0
			a.status = fmt.Sprintf("%d POSTS", len(posts))
			a.queueAllThumbnails()
			return true
		}
	}
	updated := append(append([]string(nil), a.subreddits...), canonical)
	if err := saveSubreddits(filepath.Join(a.client.directory, "subreddits.txt"), updated); err != nil {
		a.keyboardError = "CANNOT SAVE COMMUNITY"
		return false
	}
	a.subreddits = updated
	a.subIndex, a.communitySelected, a.sortIndex = len(updated)-1, len(updated)-1, 0
	a.posts, a.selected, a.page, a.feedScroll, a.feedTarget = posts, 0, 0, 0, 0
	a.status = fmt.Sprintf("%d POSTS", len(posts))
	a.keyboard, a.addingCommunity, a.keyboardError = false, false, ""
	a.query, a.searchMode, a.communities = "", false, false
	a.queueAllThumbnails()
	return true
}

func (a *app) queueAllThumbnails() {
	if a.client == nil {
		return
	}
	if a.thumbnails == nil {
		a.thumbnails = make(map[string]*thumbnailImage)
	}
	if a.thumbnailQueued == nil {
		a.thumbnailQueued = make(map[string]bool)
	}
	if a.thumbnailResults == nil {
		a.thumbnailResults = make(chan thumbnailResult, 64)
	}
	pending := make([]post, 0, len(a.posts))
	for _, p := range a.posts {
		if p.ThumbURL == "" || p.ThumbURL == "demo" {
			continue
		}
		if _, exists := a.thumbnails[p.ID]; exists {
			continue
		}
		if a.thumbnailQueued[p.ID] {
			continue
		}
		a.thumbnailQueued[p.ID] = true
		pending = append(pending, p)
	}
	if len(pending) == 0 {
		return
	}
	go func(posts []post) {
		for _, p := range posts {
			thumb, err := a.client.fetchThumbnail(p)
			if err == nil {
				a.thumbnailResults <- thumbnailResult{id: p.ID, image: thumb}
			} else {
				a.thumbnailResults <- thumbnailResult{id: p.ID}
			}
		}
	}(pending)
}

func mediaURLsForPost(p post) []string {
	result := make([]string, 0, len(p.MediaURLs)+1)
	for _, candidate := range p.MediaURLs {
		if allowedMediaURL(candidate) {
			result = appendUniqueURL(result, candidate)
		}
	}
	if len(result) == 0 && allowedMediaURL(p.ThumbURL) {
		result = append(result, p.ThumbURL)
	}
	return result
}

func (a *app) queueCurrentMedia() {
	if a.client == nil || a.selected < 0 || a.selected >= len(a.posts) {
		return
	}
	p := a.posts[a.selected]
	urls := mediaURLsForPost(p)
	if len(urls) == 0 {
		return
	}
	if a.galleryIndex < 0 || a.galleryIndex >= len(urls) {
		a.galleryIndex = 0
	}
	mediaURL := urls[a.galleryIndex]
	if a.mediaImages == nil {
		a.mediaImages = make(map[string]*thumbnailImage)
	}
	if a.mediaQueued == nil {
		a.mediaQueued = make(map[string]bool)
	}
	if a.mediaFailed == nil {
		a.mediaFailed = make(map[string]bool)
	}
	if a.mediaResults == nil {
		a.mediaResults = make(chan mediaResult, 8)
	}
	if a.mediaImages[mediaURL] != nil || a.mediaQueued[mediaURL] || a.mediaFailed[mediaURL] {
		return
	}
	a.mediaQueued[mediaURL] = true
	go func(entry post, candidate string, index int) {
		image, err := a.client.fetchMedia(entry, candidate, index)
		if err != nil {
			a.mediaResults <- mediaResult{url: candidate}
			return
		}
		a.mediaResults <- mediaResult{url: candidate, image: image}
	}(p, mediaURL, a.galleryIndex)
}

func (a *app) cycleGallery(delta int) bool {
	if a.selected < 0 || a.selected >= len(a.posts) {
		return false
	}
	urls := mediaURLsForPost(a.posts[a.selected])
	if len(urls) < 2 {
		return false
	}
	a.galleryIndex = (a.galleryIndex + delta + len(urls)) % len(urls)
	a.queueCurrentMedia()
	return true
}

func (a *app) openThread() {
	if a.selected < 0 || a.selected >= len(a.posts) || a.client == nil {
		if a.selected >= 0 && a.selected < len(a.posts) {
			a.detail, a.detailLine, a.detailTarget = true, 0, 0
		}
		return
	}
	a.detail, a.detailLine, a.detailTarget = true, 0, 0
	a.comments, a.commentsError = nil, ""
	a.commentRetrying = false
	a.galleryIndex = 0
	a.loading = true
	a.render()
	enriched, comments, err := a.client.fetchThread(a.posts[a.selected])
	a.loading = false
	if err != nil {
		a.status = "RETRYING COMMENTS..."
		a.commentsError = a.status
		a.queueCurrentMedia()
		a.queueCommentRecovery(a.posts[a.selected])
		return
	}
	a.posts[a.selected] = enriched
	a.comments = comments
	a.queueCurrentMedia()
	a.queueCommentTree(enriched, comments)
}

func (a *app) queueCommentRecovery(p post) {
	if a.client == nil || a.commentRetrying {
		return
	}
	if a.commentTreeResult == nil {
		a.commentTreeResult = make(chan commentTreeResult, 1)
	}
	a.commentRetrying = true
	go func() {
		var lastErr error
		for attempt, delay := range []time.Duration{12 * time.Second, 35 * time.Second} {
			timer := time.NewTimer(delay)
			<-timer.C
			// Rotate hosts and use the short /comments/<id> form without firing
			// several requests back-to-back after a rate limit.
			comments, err := a.client.fetchCommentsEndpoint(p, attempt+1)
			if err == nil {
				a.commentTreeResult <- commentTreeResult{postID: normalizedThingID(p.ID), comments: comments}
				return
			}
			lastErr = err
		}
		a.commentTreeResult <- commentTreeResult{postID: normalizedThingID(p.ID), err: lastErr}
	}()
}

func (a *app) queueCommentTree(p post, comments []comment) {
	if a.client == nil {
		return
	}
	unresolved := len(comments) == 0
	for _, entry := range comments {
		if entry.ParentID == "" {
			unresolved = true
			break
		}
	}
	if !unresolved {
		return
	}
	if a.commentTreeResult == nil {
		a.commentTreeResult = make(chan commentTreeResult, 1)
	}
	copyComments := append([]comment(nil), comments...)
	go func() {
		// Prefer the complete tree from one JSON request. It is deliberately
		// asynchronous so an unavailable JSON endpoint cannot hide RSS comments.
		_, tree, jsonErr := a.client.fetchThreadJSON(p)
		if jsonErr == nil {
			a.commentTreeResult <- commentTreeResult{postID: normalizedThingID(p.ID), comments: tree}
			return
		}
		log.Printf("thread json unavailable: %v", jsonErr)
		if len(copyComments) == 0 {
			return
		}
		resolved, changed := a.client.resolveCommentTree(p, copyComments)
		if changed {
			a.commentTreeResult <- commentTreeResult{postID: normalizedThingID(p.ID), comments: resolved}
		}
	}()
}

func (a *app) requestMore() bool {
	if a.client == nil || a.searchMode || a.loadingMore || a.refreshingFeed || !a.feedHasMore || len(a.posts) == 0 {
		return false
	}
	subreddit, sort := a.subreddits[a.subIndex], sorts[a.sortIndex]
	if a.feedMoreResults == nil {
		a.feedMoreResults = make(chan feedMoreResult, 1)
	}
	a.loadingMore = true
	a.feedHasMore = false
	current := append([]post(nil), a.posts...)
	go func() {
		posts, added, hasMore, err := a.client.fetchMore(subreddit, sort, current)
		a.feedMoreResults <- feedMoreResult{subreddit: subreddit, sort: sort, posts: posts, added: added, hasMore: hasMore, err: err}
	}()
	return true
}

func (a *app) maybeRequestMore() {
	if a.feedHasMore && len(a.posts) > 0 && a.selected >= len(a.posts)-2 {
		a.requestMore()
	}
}

func (a *app) visiblePosts() []post {
	return a.posts
}

func (a *app) renderHeader() {
	white, ink, orange, search, divider, muted := color(255, 255, 255), color(26, 26, 27), redditOrange(), color(246, 247, 248), color(204, 204, 204), color(87, 111, 118)
	a.fb.rect(0, 0, screenWidth, 52, white)
	a.fb.text(10, 17, 2, "POCKETFEEDS", orange)
	a.fb.rect(160, 8, 470, 36, search)
	a.fb.rect(160, 8, 470, 2, divider)
	a.fb.rect(160, 42, 470, 2, divider)
	a.fb.rect(160, 8, 2, 36, divider)
	a.fb.rect(628, 8, 2, 36, divider)
	// X is the console key which gives focus to the search field. The icon on
	// the right remains a familiar search symbol instead of looking like a
	// close button.
	a.fb.rect(588, 8, 2, 36, divider)
	a.fb.rect(601, 15, 8, 2, orange)
	a.fb.rect(599, 17, 2, 9, orange)
	a.fb.rect(609, 17, 2, 9, orange)
	a.fb.rect(601, 26, 8, 2, orange)
	a.fb.rect(609, 26, 3, 3, orange)
	a.fb.rect(612, 29, 3, 3, orange)
	searchText, searchInk := "PRESS BUTTON X TO START SEARCH", muted
	if a.detail {
		searchText = "PRESS BUTTON X TO USE MAGNIFIER"
		if a.magnifier {
			searchText = "DPAD MOVE LENS - X CLOSE"
		}
	} else if strings.TrimSpace(a.query) != "" {
		searchText, searchInk = truncate(a.query, 43), ink
	}
	a.fb.text(177, 21, 1, searchText, searchInk)
	right := ""
	if a.loading {
		right = "LOADING"
	}
	if right != "" {
		a.fb.text(580-len([]rune(right))*6, 21, 1, right, ink)
	}
	a.fb.rect(0, 50, screenWidth, 2, divider)
}

func (a *app) renderFooter(items ...string) {
	// Keep controls in the README and leave the screen to the content.
}

func (a *app) renderTabs() {
	white, ink, orange, pale, muted := color(255, 255, 255), color(26, 26, 27), redditOrange(), color(255, 237, 228), color(87, 111, 118)
	a.fb.rect(contentLeft, 52, screenWidth-contentLeft, 48, white)
	a.fb.rect(contentLeft+14, 60, 34, 32, orange)
	a.fb.text(contentLeft+25, 68, 2, "R", white)
	title := "R/" + truncate(a.subreddits[a.subIndex], 25)
	subtitle := "PUBLIC COMMUNITY"
	if a.searchMode {
		title, subtitle = "SEARCH RESULTS", truncate(a.query, 38)
	} else if strings.EqualFold(a.subreddits[a.subIndex], "all") {
		subtitle = "ALL PUBLIC COMMUNITIES"
	} else if strings.EqualFold(a.subreddits[a.subIndex], "popular") {
		subtitle = "POPULAR PUBLIC POSTS"
	}
	a.fb.text(contentLeft+60, 59, 2, title, ink)
	a.fb.text(contentLeft+60, 80, 1, subtitle, muted)
	a.fb.rect(contentLeft, 100, screenWidth-contentLeft, 37, white)
	labels := []string{"HOT", "NEW", "TOP"}
	for i, label := range labels {
		x := contentLeft + 18 + i*92
		fill, textColor := white, muted
		if i == a.sortIndex {
			fill, textColor = pale, orange
		}
		a.fb.rect(x, 105, 78, 27, fill)
		if i == a.sortIndex {
			a.fb.rect(x, 130, 78, 2, orange)
		}
		a.fb.text(x+27, 113, 1, label, textColor)
	}
	a.fb.rect(contentLeft, 135, screenWidth-contentLeft, 2, color(204, 204, 204))
}

func (a *app) renderSidebar() {
	white, ink, muted, orange, pale, divider := color(255, 255, 255), color(26, 26, 27), color(87, 111, 118), redditOrange(), color(255, 237, 228), color(204, 204, 204)
	a.fb.rect(0, 52, sidebarWidth, screenHeight-52, white)
	a.fb.rect(sidebarWidth-2, 52, 2, screenHeight-52, divider)
	rows := []struct {
		index int
		name  string
		icon  string
		y     int
	}{{0, "HOME", "H", 62}, {1, "POPULAR", "P", 98}}
	for _, row := range rows {
		fill, textColor := white, ink
		if row.index == a.subIndex {
			fill = color(246, 247, 248)
		}
		if a.communities && row.index == a.communitySelected {
			fill, textColor = pale, orange
		}
		a.fb.rect(8, row.y, 132, 30, fill)
		a.fb.text(17, row.y+9, 1, row.icon, textColor)
		a.fb.text(37, row.y+9, 1, row.name, textColor)
	}
	a.fb.rect(10, 136, 126, 2, divider)
	a.fb.text(14, 148, 1, "COMMUNITIES", muted)
	start := 2
	if a.communitySelected >= 9 {
		start = a.communitySelected - 6
	}
	for idx, row := start, 0; idx <= len(a.subreddits) && row < 7; idx, row = idx+1, row+1 {
		y := 170 + row*40
		fill, textColor := white, ink
		if idx < len(a.subreddits) && idx == a.subIndex {
			fill = color(246, 247, 248)
		}
		if a.communities && idx == a.communitySelected {
			fill, textColor = pale, orange
		}
		a.fb.rect(8, y, 132, 34, fill)
		if idx == len(a.subreddits) {
			a.fb.border(14, y+6, 22, 22, 2, orange)
			a.fb.text(22, y+13, 1, "+", orange)
			a.fb.text(44, y+12, 1, "ADD COMMUNITY", textColor)
		} else {
			a.fb.rect(14, y+6, 22, 22, orange)
			a.fb.text(22, y+13, 1, "R", white)
			a.fb.text(44, y+12, 1, truncate(a.subreddits[idx], 15), textColor)
		}
	}
	if a.communities {
		a.fb.rect(sidebarWidth-4, 52, 4, screenHeight-52, orange)
	}
}

func (a *app) keyboardRows() []string {
	if a.kbLayout < 0 || a.kbLayout >= len(keyboardLayouts) {
		a.kbLayout = 0
	}
	rows := append([]string(nil), keyboardLayouts[a.kbLayout].rows...)
	return append(rows, keyboardUtilityRows...)
}

func (a *app) keyboardRowLength(row int) int {
	return len([]rune(a.keyboardRows()[row]))
}

func (a *app) switchKeyboardLayout(delta int) {
	oldLetterRows := len(keyboardLayouts[a.kbLayout].rows)
	utilityRow := a.kbRow - oldLetterRows
	a.kbLayout = (a.kbLayout + delta + len(keyboardLayouts)) % len(keyboardLayouts)
	newLetterRows := len(keyboardLayouts[a.kbLayout].rows)
	if utilityRow >= 0 {
		a.kbRow = newLetterRows + utilityRow
	} else if a.kbRow >= newLetterRows {
		a.kbRow = newLetterRows - 1
	}
	if a.kbRow >= len(a.keyboardRows()) {
		a.kbRow = len(a.keyboardRows()) - 1
	}
	a.kbCol %= a.keyboardRowLength(a.kbRow)
}

func (a *app) renderKeyboard() {
	black, white, orange, divider, background := color(15, 15, 15), color(255, 255, 255), redditOrange(), color(215, 215, 215), color(247, 247, 247)
	a.fb.clear(background)
	a.fb.rect(0, 0, screenWidth, 94, white)
	a.fb.rect(0, 92, screenWidth, 2, divider)
	title := "SEARCH"
	if a.addingCommunity {
		title = "ADD COMMUNITY"
	}
	a.fb.text(18, 17, 2, title, black)
	if a.keyboardError != "" {
		a.fb.text(210, 20, 1, truncate(a.keyboardError, 45), orange)
	}
	layout := keyboardLayouts[a.kbLayout]
	a.fb.rect(529, 9, 95, 28, background)
	a.fb.border(529, 9, 95, 28, 1, divider)
	a.fb.centeredText(576, 20, 1, layout.code+" "+layout.name, black)
	a.fb.rect(16, 44, 608, 40, color(248, 248, 248))
	a.fb.border(16, 44, 608, 40, 1, divider)
	queryX, queryWidth := 28, 47
	if a.addingCommunity {
		a.fb.text(28, 56, 2, "R/", orange)
		queryX, queryWidth = 56, 42
	}
	a.fb.text(queryX, 56, 2, truncate(a.query, queryWidth), black)
	rows := a.keyboardRows()
	letterRows := len(layout.rows)
	for row, chars := range rows {
		characters := []rune(chars)
		keyWidth, keyHeight, keyGap := 44, 40, 6
		rowWidth := len(characters)*keyWidth + (len(characters)-1)*keyGap
		startX := (screenWidth - rowWidth) / 2
		keyTop := 100 + row*46
		if row == letterRows {
			keyTop = 298
		} else if row == letterRows+1 {
			keyTop = 347
		}
		for col, character := range characters {
			x := startX + col*(keyWidth+keyGap)
			fill, textColor, border := white, black, divider
			if row == a.kbRow && col == a.kbCol {
				fill, textColor, border = orange, white, orange
			}
			a.fb.rect(x, keyTop, keyWidth, keyHeight, fill)
			a.fb.border(x, keyTop, keyWidth, keyHeight, 2, border)
			label := string(character)
			if character == ' ' {
				label = "SP"
			}
			a.fb.centeredText(x+keyWidth/2, keyTop+11, 2, label, textColor)
		}
	}
	a.fb.rect(0, 429, screenWidth, 51, white)
	a.fb.rect(0, 429, screenWidth, 2, divider)
	a.fb.text(13, 449, 1, "A TYPE", black)
	spaceHelp := "Y SPACE"
	if a.addingCommunity {
		spaceHelp = ""
	}
	a.fb.text(100, 449, 1, spaceHelp, black)
	a.fb.text(201, 449, 1, "B ERASE", black)
	languageHelp, startHelp := "L1/R1 LANG", "START SEARCH"
	if a.addingCommunity {
		languageHelp, startHelp = "", "START ADD"
	}
	a.fb.text(292, 449, 1, languageHelp, black)
	a.fb.text(416, 449, 1, startHelp, black)
	a.fb.text(548, 449, 1, "MENU BACK", black)
	a.fb.present()
}

func (a *app) renderEmptyState() {
	white, ink, muted, orange, pale := color(255, 255, 255), color(26, 26, 27), color(120, 124, 126), redditOrange(), color(255, 237, 228)
	status := strings.ToUpper(a.status)
	code, title, help := "OFFLINE", "FEED UNAVAILABLE", "CHECK WI-FI OR TRY AGAIN LATER"
	if strings.Contains(status, "403") {
		code, title, help = "ERROR 403", "ACCESS RESTRICTED", "NETWORK REQUEST WAS REFUSED"
	} else if strings.Contains(status, "RATE") || strings.Contains(status, "429") {
		code, title, help = "ERROR 429", "REQUEST LIMIT", "WAIT BEFORE REFRESHING THE FEED"
	}
	a.fb.rect(128, 126, 384, 44, ink)
	a.fb.text(224, 139, 2, code, white)
	a.fb.text(164, 191, 3, title, ink)
	a.fb.rect(68, 242, 504, 116, white)
	a.fb.rect(68, 242, 504, 3, ink)
	a.fb.rect(68, 355, 504, 3, ink)
	a.fb.rect(68, 242, 3, 116, ink)
	a.fb.rect(569, 242, 3, 116, ink)
	a.fb.rect(91, 263, 458, 32, pale)
	a.fb.text(105, 274, 1, truncate(status, 71), orange)
	a.fb.text(105, 314, 1, help, muted)
}

func (a *app) renderLoading() {
	bg, white, orange, divider := color(218, 224, 230), color(255, 255, 255), redditOrange(), color(204, 204, 204)
	a.fb.clear(bg)
	a.renderHeader()
	a.renderSidebar()
	for _, y := range []int{feedTop, feedTop + feedCardStep} {
		x := contentLeft + 8
		a.fb.rect(x, y, feedCardWidth, feedCardHeight, white)
		a.fb.rect(x+8, y+8, thumbWidth, thumbHeight, divider)
		a.fb.rect(x+16, y+214, 132, 8, divider)
		a.fb.rect(x+16, y+232, feedCardWidth-48, 10, divider)
		a.fb.rect(x+16, y+251, feedCardWidth-132, 8, divider)
	}
	a.fb.rect(contentLeft+8, feedTop, 5, feedCardHeight, orange)
	a.renderFooter("B BACK")
	a.fb.present()
}

func (a *app) renderList() {
	bg, white, ink, muted, orange, divider := color(218, 224, 230), color(255, 255, 255), color(26, 26, 27), color(95, 111, 115), redditOrange(), color(204, 204, 204)
	a.fb.clear(bg)
	if len(a.posts) == 0 {
		a.renderHeader()
		a.renderSidebar()
		a.renderEmptyState()
		a.renderFooter("A RETRY", "B EXIT", "X COMMUNITIES", "START RETRY")
		a.fb.present()
		return
	}
	first := a.feedScroll / feedCardStep
	if first > 0 {
		first--
	}
	last := first + 3
	if last >= len(a.posts) {
		last = len(a.posts) - 1
	}
	for i := first; i <= last && i >= 0; i++ {
		p := a.posts[i]
		x := contentLeft + 8
		y := feedTop + i*feedCardStep - a.feedScroll
		a.fb.rect(x, y, feedCardWidth, feedCardHeight, white)
		border := divider
		if i == a.selected {
			border = orange
			a.fb.rect(x, y, 5, feedCardHeight, orange)
		}
		a.fb.rect(x, y, feedCardWidth, 2, border)
		a.fb.rect(x, y+feedCardHeight-2, feedCardWidth, 2, border)
		a.fb.rect(x, y, 2, feedCardHeight, border)
		a.fb.rect(x+feedCardWidth-2, y, 2, feedCardHeight, border)
		thumb := a.thumbnails[p.ID]
		if thumb == nil && p.ThumbURL == "demo" {
			thumb = demoThumbnail(i)
		}
		if thumb != nil {
			a.fb.drawThumbnail(x+8, y+8, thumb)
		} else {
			a.fb.rect(x+8, y+8, thumbWidth, thumbHeight, bg)
			a.fb.text(x+90, y+92, 2, "NO PREVIEW", muted)
		}
		kind := postTypeLabel(p)
		a.fb.text(x+14, y+192, 1, kind, orange)
		meta := ""
		if p.Subreddit != "" {
			meta = "R/" + truncate(p.Subreddit, 13) + "  "
		}
		meta += "U/" + truncate(p.Author, 18)
		if !p.Updated.IsZero() {
			meta += "  " + p.Updated.Local().Format("02 JAN 15:04")
		}
		metaX := x + 14 + (len(kind)+2)*6
		a.fb.text(metaX, y+192, 1, truncate(meta, 55-len(kind)), muted)
		title := wrap(p.Title, 38)
		for line := 0; line < 2 && line < len(title); line++ {
			a.fb.text(x+14, y+211+line*17, 2, truncate(title[line], 38), ink)
		}
		a.fb.text(x+14, y+251, 1, "A / Y  POST + COMMENTS", orange)
		a.fb.text(x+feedCardWidth-52, y+251, 1, fmt.Sprintf("%d/%d", i+1, len(a.posts)), muted)
	}
	// Cards deliberately render first. Fixed Reddit-like chrome is redrawn over
	// them, clipping the continuously scrolling feed to its viewport.
	a.renderHeader()
	a.renderSidebar()
	if a.loadingMore {
		a.fb.rect(contentLeft, 450, screenWidth-contentLeft, 30, white)
		a.fb.rect(contentLeft, 450, screenWidth-contentLeft, 2, divider)
		a.fb.centeredText(contentLeft+(screenWidth-contentLeft)/2, 461, 1, "LOADING MORE POSTS...", orange)
	}
	a.renderFooter("A OPEN", "Y COMMENTS", "X SUBS", "UP/DN SCROLL", "B EXIT")
	a.fb.present()
}

func demoThumbnail(seed int) *thumbnailImage {
	return demoImage(thumbWidth, thumbHeight, seed)
}

func demoImage(width, height, seed int) *thumbnailImage {
	thumb := &thumbnailImage{width: width, height: height, pixels: make([]uint32, width*height)}
	palette := [][3]uint8{{255, 69, 0}, {82, 42, 110}, {31, 92, 138}}
	base := palette[seed%len(palette)]
	for y := 0; y < thumb.height; y++ {
		for x := 0; x < thumb.width; x++ {
			shade := uint8((x/17+y/17)%2) * 18
			r := base[0]
			g, b := base[1]+shade, base[2]+shade
			thumb.pixels[y*thumb.width+x] = color(r, g, b)
		}
	}
	return thumb
}

func postTypeLabel(p post) string {
	kind := strings.ToUpper(strings.TrimSpace(p.Type))
	if kind == "" {
		switch {
		case len(p.MediaURLs) > 1:
			kind = "GALLERY"
		case len(p.MediaURLs) == 1:
			kind = "IMAGE"
		case p.Outbound != "":
			kind = "LINK"
		default:
			kind = "TEXT"
		}
	}
	return kind
}

func outboundDomain(value string) string {
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" {
		return "EXTERNAL LINK"
	}
	return strings.ToUpper(strings.TrimPrefix(u.Hostname(), "www."))
}

func (a *app) threadPostLines() (post, []string, []string, bool) {
	visible := a.visiblePosts()
	if a.selected < 0 || a.selected >= len(visible) {
		return post{}, nil, nil, false
	}
	p := visible[a.selected]
	body := p.Text
	if body == "" && p.Type != "image" && p.Type != "gallery" && p.Type != "link" {
		body = "This RSS entry has no text body."
	}
	return p, wrap(p.Title, 38), wrap(body, 68), true
}

func threadPostHeight(p post, titleLines, bodyLines []string) int {
	height := 58 + len(titleLines)*18
	if len(bodyLines) > 0 {
		height += 14 + len(bodyLines)*14
	}
	if p.Type == "link" && p.Outbound != "" {
		height += 42
	}
	if len(mediaURLsForPost(p)) > 0 {
		height += detailMediaHeight + 28
	}
	return height + 10
}

func commentLayout(entry comment) (indent, characters, height int, lines []string) {
	depth := entry.Depth
	if depth < 0 {
		depth = 0
	} else if depth > 6 {
		depth = 6
	}
	indent = depth * 14
	characters = 68 - depth*2
	if characters < 48 {
		characters = 48
	}
	lines = wrap(entry.Text, characters)
	height = 42 + len(lines)*14
	return
}

func (a *app) threadContentHeight() int {
	p, titleLines, bodyLines, ok := a.threadPostLines()
	if !ok {
		return feedBottom - feedTop
	}
	height := threadPostHeight(p, titleLines, bodyLines) + 38 + 8
	if len(a.comments) == 0 {
		return height + 100
	}
	for _, entry := range a.comments {
		_, _, commentHeight, _ := commentLayout(entry)
		height += commentHeight + 8
	}
	return height + 8
}

func (a *app) maxThreadScroll() int {
	maxScroll := a.threadContentHeight() - (feedBottom - feedTop)
	if maxScroll < 0 {
		return 0
	}
	return maxScroll
}

func (a *app) clampThreadScroll() {
	maxScroll := a.maxThreadScroll()
	if a.detailLine < 0 {
		a.detailLine = 0
	} else if a.detailLine > maxScroll {
		a.detailLine = maxScroll
	}
	if a.detailTarget < 0 {
		a.detailTarget = 0
	} else if a.detailTarget > maxScroll {
		a.detailTarget = maxScroll
	}
}

func (a *app) scrollThread(delta int) {
	a.detailTarget += delta
	a.clampThreadScroll()
}

func (a *app) advanceThreadScroll() bool {
	delta := a.detailTarget - a.detailLine
	if delta == 0 {
		return false
	}
	step := delta / 4
	if step > 52 {
		step = 52
	} else if step < -52 {
		step = -52
	}
	if step == 0 {
		step = delta
	}
	a.detailLine += step
	return true
}

func (a *app) toggleMagnifier() {
	a.magnifier = !a.magnifier
	if a.magnifier && (a.magnifierX == 0 || a.magnifierY == 0) {
		a.magnifierX = contentLeft + (screenWidth-contentLeft)/2
		a.magnifierY = (feedTop + feedBottom) / 2
	}
	if a.magnifier {
		a.magnifierTargetX, a.magnifierTargetY = a.magnifierX, a.magnifierY
	}
}

func (a *app) moveMagnifier(dx, dy int) {
	a.magnifierTargetX += dx
	a.magnifierTargetY += dy
	const radius = 58
	if a.magnifierTargetX < contentLeft+radius+6 {
		a.magnifierTargetX = contentLeft + radius + 6
	} else if a.magnifierTargetX > screenWidth-radius-10 {
		a.magnifierTargetX = screenWidth - radius - 10
	}
	if a.magnifierTargetY < feedTop+radius+6 {
		a.magnifierTargetY = feedTop + radius + 6
	} else if a.magnifierTargetY > feedBottom-radius-10 {
		a.magnifierTargetY = feedBottom - radius - 10
	}
}

func smoothCoordinate(current, target int) (int, bool) {
	delta := target - current
	if delta == 0 {
		return current, false
	}
	step := delta / 4
	if step > 18 {
		step = 18
	} else if step < -18 {
		step = -18
	}
	if step == 0 {
		step = delta
	}
	return current + step, true
}

func (a *app) advanceMagnifier() bool {
	if !a.magnifier {
		return false
	}
	nextX, movedX := smoothCoordinate(a.magnifierX, a.magnifierTargetX)
	nextY, movedY := smoothCoordinate(a.magnifierY, a.magnifierTargetY)
	a.magnifierX, a.magnifierY = nextX, nextY
	return movedX || movedY
}

func (a *app) renderMagnifier() {
	// A 3:2 mapping gives a gentler 1.5x magnification than the former 2x
	// lens while retaining crisp pixel-art sampling.
	const radius, sourceRadius = 58, 39
	cx, cy := a.magnifierX, a.magnifierY
	if cx == 0 || cy == 0 {
		return
	}
	// Capture the source before drawing the lens because the enlarged result
	// overlaps the pixels it samples.
	size := sourceRadius*2 + 1
	source := make([]uint32, size*size)
	for sy := -sourceRadius; sy <= sourceRadius; sy++ {
		for sx := -sourceRadius; sx <= sourceRadius; sx++ {
			source[(sy+sourceRadius)*size+sx+sourceRadius] = a.fb.colorAt(cx+sx, cy+sy)
		}
	}
	outer, inner := radius*radius, (radius-4)*(radius-4)
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			distance := dx*dx + dy*dy
			if distance > outer {
				continue
			}
			if distance >= inner {
				a.fb.pixel(cx+dx, cy+dy, redditOrange())
				continue
			}
			sx, sy := dx*2/3+sourceRadius, dy*2/3+sourceRadius
			if sx >= 0 && sx < size && sy >= 0 && sy < size {
				a.fb.pixel(cx+dx, cy+dy, source[sy*size+sx])
			}
		}
	}
	// Pixel-art handle makes the overlay clearly read as a movable magnifier.
	for step := 0; step < 22; step++ {
		a.fb.rect(cx+40+step, cy+40+step, 6, 6, redditOrange())
	}
}

func (a *app) renderDetail() {
	bg, white, ink, muted, orange, pale, divider := color(218, 224, 230), color(255, 255, 255), color(26, 26, 27), color(95, 111, 115), redditOrange(), color(255, 237, 228), color(204, 204, 204)
	a.fb.clear(bg)
	p, titleLines, bodyLines, ok := a.threadPostLines()
	if !ok {
		a.renderHeader()
		a.renderSidebar()
		a.fb.present()
		return
	}
	a.clampThreadScroll()
	x, width := contentLeft+8, feedCardWidth
	y := feedTop - a.detailLine
	postHeight := threadPostHeight(p, titleLines, bodyLines)
	if y+postHeight > feedTop && y < feedBottom {
		a.fb.clippedRect(x, y, width, postHeight, feedTop, feedBottom, white)
		a.fb.clippedRect(x, y, 5, postHeight, feedTop, feedBottom, orange)
		meta := postTypeLabel(p) + "   R/" + truncate(p.Subreddit, 14) + "   U/" + truncate(p.Author, 18)
		a.fb.text(x+16, y+13, 1, meta, orange)
		titleY := y + 34
		for line, text := range titleLines {
			a.fb.text(x+16, titleY+line*18, 2, truncate(text, 38), ink)
		}
		contentY := titleY + len(titleLines)*18 + 14
		if len(bodyLines) > 0 {
			a.fb.rect(x+16, contentY-8, width-32, 2, divider)
			for line, text := range bodyLines {
				a.fb.text(x+16, contentY+line*14, 1, truncate(text, 68), ink)
			}
			contentY += len(bodyLines)*14 + 14
		}
		if p.Type == "link" && p.Outbound != "" {
			a.fb.rect(x+16, contentY, width-32, 34, pale)
			a.fb.rect(x+16, contentY, 4, 34, orange)
			a.fb.text(x+30, contentY+11, 1, "LINK  "+truncate(outboundDomain(p.Outbound), 55), ink)
			contentY += 42
		}
		mediaURLs := mediaURLsForPost(p)
		if len(mediaURLs) > 0 {
			if a.galleryIndex < 0 || a.galleryIndex >= len(mediaURLs) {
				a.galleryIndex = 0
			}
			mediaURL := mediaURLs[a.galleryIndex]
			a.fb.rect(x+16, contentY, detailMediaWidth, detailMediaHeight, color(246, 247, 248))
			if media := a.mediaImages[mediaURL]; media != nil {
				a.fb.drawThumbnail(x+16, contentY, media)
			} else {
				message := "LOADING IMAGE"
				if a.mediaFailed[mediaURL] {
					message = "IMAGE UNAVAILABLE"
				}
				a.fb.centeredText(x+16+detailMediaWidth/2, contentY+detailMediaHeight/2-6, 1, message, muted)
			}
			badge := fmt.Sprintf("%d/%d", a.galleryIndex+1, len(mediaURLs))
			if len(mediaURLs) > 1 {
				badge = "LEFT/RIGHT  " + badge
			}
			a.fb.rect(x+26, contentY+10, len(badge)*6+16, 24, ink)
			a.fb.text(x+34, contentY+18, 1, badge, white)
		}
	}
	y += postHeight + 8
	commentHeaderHeight := 38
	if y+commentHeaderHeight > feedTop && y < feedBottom {
		a.fb.clippedRect(x, y, width, commentHeaderHeight, feedTop, feedBottom, white)
		a.fb.text(x+16, y+11, 2, fmt.Sprintf("COMMENTS  %d", len(a.comments)), ink)
	}
	y += commentHeaderHeight + 8
	if len(a.comments) == 0 {
		message := "THIS POST HAS NO PUBLIC COMMENTS YET"
		if a.commentsError != "" {
			message = strings.ToUpper(a.commentsError)
		}
		a.fb.clippedRect(x, y, width, 92, feedTop, feedBottom, white)
		a.fb.clippedRect(x, y, 5, 92, feedTop, feedBottom, orange)
		title := "NO COMMENTS YET"
		if a.commentsError != "" {
			title = "COMMENTS UNAVAILABLE"
		}
		a.fb.text(x+16, y+20, 2, title, ink)
		a.fb.text(x+16, y+57, 1, truncate(message, 68), muted)
	} else {
		for _, entry := range a.comments {
			indent, characters, height, lines := commentLayout(entry)
			cardX, cardWidth := x+indent, width-indent
			if y+height > feedTop && y < feedBottom {
				for level := 0; level < entry.Depth && level < 6; level++ {
					a.fb.clippedRect(x+6+level*14, y-4, 2, height+12, feedTop, feedBottom, divider)
				}
				a.fb.clippedRect(cardX, y, cardWidth, height, feedTop, feedBottom, white)
				a.fb.clippedRect(cardX, y, 4, height, feedTop, feedBottom, orange)
				a.fb.text(cardX+14, y+11, 1, "U/"+truncate(entry.Author, 38-entry.Depth*2), orange)
				if !entry.Updated.IsZero() {
					a.fb.text(cardX+cardWidth-54, y+11, 1, entry.Updated.Local().Format("02 JAN"), muted)
				}
				for line, text := range lines {
					a.fb.text(cardX+14, y+28+line*14, 1, truncate(text, characters), ink)
				}
			}
			y += height + 8
		}
	}
	// The fixed chrome clips the continuously scrolling thread to the same
	// right-hand viewport as the feed.
	a.renderHeader()
	a.renderSidebar()
	if a.magnifier {
		a.renderMagnifier()
	}
	a.fb.present()
}

func (a *app) renderCommunities() {
	bg, white, ink, muted, orange, pale := color(218, 224, 230), color(255, 255, 255), color(26, 26, 27), color(95, 111, 115), redditOrange(), color(255, 237, 228)
	a.fb.clear(bg)
	a.renderHeader()
	a.fb.text(18, 70, 2, "COMMUNITY LIST", ink)
	a.fb.rect(18, 92, 604, 2, ink)
	start := 0
	if a.communitySelected >= 6 {
		start = a.communitySelected - 5
	}
	for row := 0; row < 6 && start+row < len(a.subreddits); row++ {
		idx := start + row
		y := 106 + row*58
		fill, border := white, ink
		if idx == a.communitySelected {
			fill, border = pale, orange
		}
		a.fb.rect(18, y, 604, 50, fill)
		a.fb.rect(18, y, 604, 2, border)
		a.fb.rect(18, y+48, 604, 2, border)
		a.fb.rect(18, y, 2, 50, border)
		a.fb.rect(620, y, 2, 50, border)
		a.fb.rect(34, y+10, 30, 30, border)
		a.fb.text(44, y+18, 2, "#", white)
		a.fb.text(82, y+8, 2, "R/"+truncate(a.subreddits[idx], 31), ink)
		description := "PUBLIC COMMUNITY"
		if strings.EqualFold(a.subreddits[idx], "all") {
			description = "ALL PUBLIC COMMUNITIES"
		} else if strings.EqualFold(a.subreddits[idx], "popular") {
			description = "POPULAR PUBLIC POSTS"
		}
		a.fb.text(82, y+32, 1, description, muted)
		if idx == a.subIndex {
			a.fb.text(548, y+20, 1, "ACTIVE", orange)
		}
	}
	a.renderFooter("A SELECT", "B BACK", "DPAD MOVE")
	a.fb.present()
}

func (a *app) render() {
	if a.keyboard {
		a.renderKeyboard()
	} else if a.loading {
		a.renderLoading()
	} else if a.communities {
		a.renderList()
	} else if a.detail {
		a.renderDetail()
	} else {
		a.renderList()
	}
}

func (a *app) setFeedTarget(target int) {
	if target < 0 {
		target = 0
	}
	maxScroll := (len(a.posts) - 1) * feedCardStep
	if maxScroll < 0 {
		maxScroll = 0
	}
	if target > maxScroll {
		target = maxScroll
	}
	a.feedTarget = target
	if len(a.posts) > 0 {
		a.selected = (a.feedTarget + feedCardStep/2) / feedCardStep
		if a.selected >= len(a.posts) {
			a.selected = len(a.posts) - 1
		}
	}
}

func (a *app) scrollFeed(delta int) {
	a.setFeedTarget(a.feedTarget + delta)
}

func (a *app) advanceFeedScroll() bool {
	delta := a.feedTarget - a.feedScroll
	if delta == 0 {
		return false
	}
	step := delta / 4
	if step > 52 {
		step = 52
	} else if step < -52 {
		step = -52
	}
	if step == 0 {
		step = delta
	}
	a.feedScroll += step
	return true
}

func (a *app) handle(e inputEvent) bool {
	if a.keyboard {
		rows := a.keyboardRows()
		rowLen := a.keyboardRowLength(a.kbRow)
		switch e.code {
		case keyLeft:
			a.kbCol = (a.kbCol - 1 + rowLen) % rowLen
		case keyRight:
			a.kbCol = (a.kbCol + 1) % rowLen
		case keyUp:
			a.kbRow = (a.kbRow - 1 + len(rows)) % len(rows)
			a.kbCol %= a.keyboardRowLength(a.kbRow)
		case keyDown:
			a.kbRow = (a.kbRow + 1) % len(rows)
			a.kbCol %= a.keyboardRowLength(a.kbRow)
		case keySpace:
			maxLength := 45
			if a.addingCommunity {
				maxLength = 21
			}
			if len([]rune(a.query)) < maxLength {
				a.query += string([]rune(rows[a.kbRow])[a.kbCol])
				a.keyboardError = ""
			}
		case keyLeftAlt:
			if !a.addingCommunity && len([]rune(a.query)) < 45 {
				a.query += " "
			}
		case keyLeftCtrl, keyBackspace:
			runes := []rune(a.query)
			if len(runes) > 0 {
				a.query = string(runes[:len(runes)-1])
			}
			a.keyboardError = ""
		case keyEnter:
			if strings.TrimSpace(a.query) != "" {
				if a.addingCommunity {
					a.addCommunity()
				} else {
					a.keyboard = false
					a.search()
				}
			}
		case keyE:
			if !a.addingCommunity {
				a.switchKeyboardLayout(-1)
			}
		case keyT:
			if !a.addingCommunity {
				a.switchKeyboardLayout(1)
			}
		case keyEsc:
			a.keyboard = false
			if a.addingCommunity {
				a.addingCommunity, a.keyboardError, a.query = false, "", ""
				a.communities = true
				a.communitySelected = len(a.subreddits)
			}
		}
		return true
	}
	if a.communities {
		switch e.code {
		case keyUp:
			if a.communitySelected > 0 {
				a.communitySelected--
			}
		case keyDown:
			if a.communitySelected < len(a.subreddits) {
				a.communitySelected++
			}
		case keySpace:
			if a.communitySelected == len(a.subreddits) {
				a.startCommunityAdd()
				return true
			}
			previous, previousSort := a.subIndex, a.sortIndex
			a.subIndex = a.communitySelected
			// Community caches are seeded for the Hot feed. Do not carry a Top
			// selection over and immediately trigger another rate-limited request.
			a.sortIndex = 0
			a.communities = false
			if !a.load(false) {
				a.subIndex = previous
				a.sortIndex = previousSort
				a.communitySelected = previous
			}
		case keyRight, keyLeftCtrl, keyEsc:
			a.communities = false
		case keyLeftShift:
			a.communities = false
			a.keyboard = true
		}
		return true
	}
	if a.detail {
		switch e.code {
		case keyUp:
			if a.magnifier {
				a.moveMagnifier(0, -20)
			} else {
				a.scrollThread(-48)
			}
		case keyDown:
			if a.magnifier {
				a.moveMagnifier(0, 20)
			} else {
				a.scrollThread(48)
			}
		case keyLeft:
			if a.magnifier {
				a.moveMagnifier(-20, 0)
			} else {
				a.cycleGallery(-1)
			}
		case keyRight:
			if a.magnifier {
				a.moveMagnifier(20, 0)
			} else {
				a.cycleGallery(1)
			}
		case keyE:
			a.scrollThread(-240)
		case keyT:
			a.scrollThread(240)
		case keyLeftShift:
			a.toggleMagnifier()
		case keyLeftCtrl, keyEsc:
			a.detail, a.detailLine, a.detailTarget = false, 0, 0
			a.magnifier = false
			a.galleryIndex = 0
			a.comments, a.commentsError = nil, ""
			a.commentRetrying = false
		}
		return true
	}
	// Keep the feed request and a thread/comment request from competing for the
	// same anonymous Reddit allowance. Scrolling remains responsive while the
	// bottom loader is visible.
	if a.loadingMore && e.code != keyUp && e.code != keyDown && e.code != keyE && e.code != keyT {
		return true
	}
	switch e.code {
	case keyUp:
		a.scrollFeed(-feedScrollStep)
	case keyDown:
		a.scrollFeed(feedScrollStep)
		a.maybeRequestMore()
	case keyLeft:
		a.communities = true
		a.communitySelected = a.subIndex
	case keyRight:
		a.sortIndex = (a.sortIndex + 1) % len(sorts)
		a.load(false)
	case keyE:
		a.scrollFeed(-feedCardStep)
	case keyT:
		a.scrollFeed(feedCardStep)
		a.maybeRequestMore()
	case keyLeftShift:
		a.keyboard = true
	case keySpace:
		if len(a.posts) > 0 {
			a.openThread()
		} else {
			a.queueFeedRefresh(false)
		}
	case keyEnter:
		a.queueFeedRefresh(false)
	case keyLeftAlt:
		a.openThread()
	case keyLeftCtrl, keyEsc:
		if a.searchMode {
			a.searchMode = false
			a.query = ""
			a.load(false)
			return true
		}
		return false
	}
	return true
}

func appDir() string {
	if exe, err := os.Executable(); err == nil {
		return filepath.Dir(exe)
	}
	return "/mnt/SDCARD/App/PocketFeeds"
}

func main() {
	directory := appDir()
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("PocketFeeds " + version)
		return
	}
	if len(os.Args) > 3 && os.Args[1] == "--render-preview" {
		fb := &framebuffer{back: make([]byte, screenWidth*screenHeight*bytesPerPixel)}
		demoPosts := []post{
			{ID: "demo1", Subreddit: "MiyooMini", Title: "A new Miyoo Mini Plus update: what changed?", Author: "retro_fan", Updated: time.Now().Add(-2 * time.Hour), Text: "PocketFeeds is a compact public RSS reader built for controller navigation.", ThumbURL: "demo"},
			{ID: "demo2", Subreddit: "SBCGaming", Title: "Best OnionOS settings for a small handheld", Author: "tech_wizard", Updated: time.Now().Add(-5 * time.Hour), ThumbURL: "demo"},
			{Subreddit: "retrogaming", Title: "My retro handheld collection in 2026", Author: "pixel_purist", Updated: time.Now().Add(-24 * time.Hour)},
			{Subreddit: "linux_gaming", Title: "How to run classic games through DOSBox", Author: "old_schooler", Updated: time.Now().Add(-48 * time.Hour)},
			{Subreddit: "opensource", Title: "Community projects worth following", Author: "open_source", Updated: time.Now().Add(-72 * time.Hour)},
		}
		a := &app{fb: fb, subreddits: []string{"all", "popular", "MiyooMini", "SBCGaming", "retrogaming", "linux_gaming"}, posts: demoPosts, status: "5 POSTS"}
		switch os.Args[2] {
		case "detail":
			a.detail = true
		case "communities":
			a.communities = true
			a.communitySelected = 1
		case "loading":
			a.loading = true
		case "403":
			a.posts = nil
			a.status = "NETWORK ACCESS REFUSED (403)"
		case "429":
			a.posts = nil
			a.status = "RATE LIMIT - TRY LATER"
		case "comments":
			a.detail = true
			a.comments = []comment{
				{Author: "retro_fan", Text: "This looks great on the Miyoo Mini Plus screen.", Updated: time.Now().Add(-time.Hour)},
				{Author: "pixel_purist", Text: "The larger square cards make the preview much easier to read.", Updated: time.Now().Add(-2 * time.Hour)},
				{Author: "open_source", Text: "Thanks for keeping the reader public and read-only.", Updated: time.Now().Add(-3 * time.Hour)},
			}
		case "tree":
			a.detail = true
			a.comments = []comment{
				{ID: "t1_root", ParentID: "t3_demo1", Depth: 0, Author: "retro_fan", Text: "This is a top-level comment with a normal reply thread.", Updated: time.Now().Add(-time.Hour)},
				{ID: "t1_child", ParentID: "t1_root", Depth: 1, Author: "pixel_purist", Text: "This reply is indented and connected to its parent.", Updated: time.Now().Add(-45 * time.Minute)},
				{ID: "t1_grandchild", ParentID: "t1_child", Depth: 2, Author: "open_source", Text: "A second-level reply remains readable on the small screen.", Updated: time.Now().Add(-30 * time.Minute)},
				{ID: "t1_second", ParentID: "t3_demo1", Depth: 0, Author: "handheld_user", Text: "Another top-level branch starts at the left edge.", Updated: time.Now().Add(-15 * time.Minute)},
			}
		case "gallery":
			a.detail = true
			a.posts[0].Type = "gallery"
			a.posts[0].Text = "A gallery post keeps its caption together with the discussion."
			a.posts[0].MediaURLs = []string{"https://preview.redd.it/demo-one.jpg", "https://preview.redd.it/demo-two.jpg", "https://preview.redd.it/demo-three.jpg"}
			a.mediaImages = map[string]*thumbnailImage{a.posts[0].MediaURLs[0]: demoImage(detailMediaWidth, detailMediaHeight, 1)}
		case "zoom":
			a.detail, a.magnifier = true, true
			a.magnifierX, a.magnifierY = 390, 265
			a.magnifierTargetX, a.magnifierTargetY = a.magnifierX, a.magnifierY
			a.comments = []comment{
				{Author: "retro_fan", Text: "This is the optional magnified reading mode.", Updated: time.Now().Add(-time.Hour)},
			}
		case "scroll":
			a.selected = 1
			a.feedScroll = 145
			a.feedTarget = 145
		case "keyboard":
			a.keyboard = true
			a.query = "MIYOO MINI"
		case "add-community":
			a.keyboard = true
			a.addingCommunity = true
			a.query = "SBCGAMING"
		case "add-sidebar":
			a.communities = true
			a.communitySelected = len(a.subreddits)
		}
		a.render()
		out, err := os.Create(os.Args[3])
		if err != nil {
			log.Fatal(err)
		}
		defer out.Close()
		if err := binary.Write(out, binary.LittleEndian, fb.back); err != nil {
			log.Fatal(err)
		}
		return
	}
	if f, err := os.OpenFile(filepath.Join(directory, "pocketfeeds.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); err == nil {
		defer f.Close()
		log.SetOutput(f)
	}
	fb, err := openFramebuffer()
	if err != nil {
		log.Fatal(err)
	}
	defer fb.close()
	events, input, err := readInput("/dev/input/event0")
	if err != nil {
		log.Fatal(err)
	}
	defer input.Close()
	client := newFeedClient(directory)
	subreddits := loadSubreddits(filepath.Join(directory, "subreddits.txt"))
	a := &app{fb: fb, client: client, subreddits: subreddits, status: "STARTING", loading: true}
	a.render()
	if home, _, _, cacheErr := client.loadCache("all", "hot"); cacheErr != nil || len(home) == 0 {
		client.seedCommunityCaches(subreddits)
	}
	a.loading = false
	a.load(false)
	a.render()
	animation := time.NewTicker(16 * time.Millisecond)
	defer animation.Stop()
	running := true
	for running {
		select {
		case event, ok := <-events:
			if !ok {
				running = false
				break
			}
			running = a.handle(event)
			if running {
				a.render()
			}
		case result := <-a.thumbnailResults:
			if result.image != nil {
				a.thumbnails[result.id] = result.image
				a.render()
			} else {
				delete(a.thumbnailQueued, result.id)
			}
		case result := <-a.mediaResults:
			delete(a.mediaQueued, result.url)
			if result.image != nil {
				a.mediaImages[result.url] = result.image
			} else {
				a.mediaFailed[result.url] = true
			}
			if a.detail {
				a.render()
			}
		case result := <-a.feedRefreshResult:
			a.refreshingFeed = false
			currentSubreddit, currentSort := a.subreddits[a.subIndex], sorts[a.sortIndex]
			if strings.EqualFold(result.subreddit, currentSubreddit) && result.sort == currentSort && !a.searchMode && !a.detail {
				if result.err != nil {
					a.status = truncate(result.err.Error(), 60)
				} else {
					selectedID := ""
					if a.selected >= 0 && a.selected < len(a.posts) {
						selectedID = postIdentity(a.posts[a.selected])
					}
					a.posts = result.posts
					a.selected = 0
					for index, entry := range a.posts {
						if selectedID != "" && postIdentity(entry) == selectedID {
							a.selected = index
							break
						}
					}
					a.feedHasMore = len(a.posts) > 0 && len(a.posts) < maxFeedPosts
					a.status = fmt.Sprintf("%d POSTS - UPDATED", len(a.posts))
					a.queueAllThumbnails()
				}
				a.render()
			}
		case result := <-a.feedMoreResults:
			currentSubreddit, currentSort := a.subreddits[a.subIndex], sorts[a.sortIndex]
			if strings.EqualFold(result.subreddit, currentSubreddit) && result.sort == currentSort && !a.searchMode {
				a.loadingMore = false
				if result.err != nil {
					a.status = truncate(result.err.Error(), 60)
					a.feedHasMore = result.hasMore
				} else if result.added > 0 {
					a.posts = result.posts
					a.status = fmt.Sprintf("%d POSTS", len(a.posts))
					a.feedHasMore = result.hasMore
					a.queueAllThumbnails()
				} else if result.hasMore {
					a.feedHasMore = true
					a.status = fmt.Sprintf("%d POSTS - PRESS DOWN FOR NEXT PAGE", len(a.posts))
				} else {
					a.status = "NO MORE POSTS AVAILABLE"
				}
				a.render()
			}
		case result := <-a.commentTreeResult:
			if a.detail && a.selected >= 0 && a.selected < len(a.posts) && normalizedThingID(a.posts[a.selected].ID) == result.postID {
				if result.err != nil {
					a.commentRetrying = false
					a.commentsError = "COMMENTS UNAVAILABLE - REOPEN TO RETRY"
					a.status = a.commentsError
					a.render()
					break
				}
				a.comments = result.comments
				a.commentsError = ""
				a.commentRetrying = false
				a.clampThreadScroll()
				a.render()
				if len(result.comments) > 0 && !commentsHaveTree(result.comments) {
					a.queueCommentTree(a.posts[a.selected], result.comments)
				}
			}
		case <-animation.C:
			moved := false
			if a.detail {
				moved = a.advanceThreadScroll()
				if a.advanceMagnifier() {
					moved = true
				}
			} else {
				moved = a.advanceFeedScroll()
			}
			if moved {
				a.render()
			}
		}
	}
	fb.clear(color(0, 0, 0))
	fb.present()
}

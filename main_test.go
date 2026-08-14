package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testAtom = `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><entry><id>t3_test</id><title>Test post</title><updated>2026-08-13T12:00:00Z</updated><author><name>/u/tester</name></author><link rel="alternate" href="https://www.reddit.com/r/MiyooMini/comments/test/post/"/><content type="html">body</content></entry></feed>`

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func TestPostsFromAtom(t *testing.T) {
	feed := `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom" xmlns:media="http://search.yahoo.com/mrss/"><title>Miyoo Mini</title><entry><id>t3_test</id><title>Test &amp; post</title><updated>2026-08-13T12:00:00Z</updated><author><name>/u/tester</name></author><link rel="alternate" href="https://www.reddit.com/r/MiyooMini/comments/test/post/"/><content type="html">&lt;p&gt;Hello &amp;amp; welcome&lt;/p&gt;</content><media:thumbnail url="https://preview.redd.it/test.jpg?width=140&amp;height=105"/></entry></feed>`
	posts, err := postsFromAtom([]byte(feed))
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 1 || posts[0].Subreddit != "MiyooMini" || posts[0].Title != "Test & post" || posts[0].Author != "tester" || posts[0].Text != "Hello & welcome" || !strings.Contains(posts[0].ThumbURL, "preview.redd.it") {
		t.Fatalf("unexpected posts: %+v", posts)
	}
}

func TestPostsFromAtomClassifiesTextLinkImageAndGallery(t *testing.T) {
	feed := `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom" xmlns:media="http://search.yahoo.com/mrss/">
	<entry><id>t3_text</id><title>Text</title><author><name>/u/a</name></author><link href="https://www.reddit.com/r/test/comments/text/post/"/><content type="html">A plain self post</content></entry>
	<entry><id>t3_link</id><title>Link</title><author><name>/u/a</name></author><link href="https://www.reddit.com/r/test/comments/link/post/"/><content type="html">&lt;a href="https://example.com/article"&gt;article&lt;/a&gt;</content></entry>
	<entry><id>t3_image</id><title>Image</title><author><name>/u/a</name></author><link href="https://www.reddit.com/r/test/comments/image/post/"/><content type="html">&lt;a href="https://i.redd.it/photo.jpg"&gt;image&lt;/a&gt;</content><media:thumbnail url="https://preview.redd.it/photo.jpg"/></entry>
	<entry><id>t3_gallery</id><title>Gallery</title><author><name>/u/a</name></author><link href="https://www.reddit.com/r/test/comments/gallery/post/"/><content type="html">&lt;a href="https://www.reddit.com/gallery/gallery"&gt;gallery&lt;/a&gt;&lt;img src="https://preview.redd.it/one.jpg"/&gt;&lt;img src="https://preview.redd.it/two.jpg"/&gt;</content></entry>
	</feed>`
	posts, err := postsFromAtom([]byte(feed))
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 4 || posts[0].Type != "text" || posts[1].Type != "link" || posts[2].Type != "image" || posts[3].Type != "gallery" {
		t.Fatalf("unexpected post types: %+v", posts)
	}
	if posts[1].Outbound != "https://example.com/article" || len(posts[2].MediaURLs) != 1 || len(posts[3].MediaURLs) != 2 {
		t.Fatalf("media/link extraction failed: %+v", posts)
	}
}

func TestCommentsFromAtomBuildsReplyDepths(t *testing.T) {
	feed := `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom" xmlns:thr="http://purl.org/syndication/thread/1.0">
	<entry><id>t1_root</id><author><name>/u/root</name></author><content>Root</content><thr:in-reply-to ref="t3_post"/></entry>
	<entry><id>t1_child</id><author><name>/u/child</name></author><content>Child</content><thr:in-reply-to ref="t1_root"/></entry>
	<entry><id>t1_grandchild</id><author><name>/u/grandchild</name></author><content>Grandchild</content><thr:in-reply-to ref="https://reddit.com/comments/post/comment/t1_child"/></entry>
	</feed>`
	comments, err := commentsFromAtom([]byte(feed), "t3_post")
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 3 || comments[0].Depth != 0 || comments[1].Depth != 1 || comments[2].Depth != 2 {
		t.Fatalf("unexpected tree: %+v", comments)
	}
}

func TestThreadJSONParsesGalleryAndNestedComments(t *testing.T) {
	body := `[{
	  "data":{"children":[{"kind":"t3","data":{"id":"post","name":"t3_post","title":"Gallery post","author":"poster","subreddit":"MiyooMini","permalink":"/r/MiyooMini/comments/post/gallery_post/","is_gallery":true,"gallery_data":{"items":[{"media_id":"first"},{"media_id":"second"}]},"media_metadata":{"first":{"s":{"u":"https://i.redd.it/first.jpg","x":1600},"p":[{"u":"https://preview.redd.it/first.jpg","x":640}]},"second":{"s":{"u":"https://i.redd.it/second.jpg","x":1600},"p":[{"u":"https://preview.redd.it/second.jpg","x":640}]}}}}]}
	},{
	  "data":{"children":[{"kind":"t1","data":{"id":"root","name":"t1_root","parent_id":"t3_post","author":"root","body":"Root reply","replies":{"data":{"children":[{"kind":"t1","data":{"id":"child","name":"t1_child","parent_id":"t1_root","author":"child","body":"Nested reply","replies":""}}]}}}}]}
	}]`
	post, comments, err := threadFromJSON([]byte(body), post{ID: "t3_post", Title: "old"})
	if err != nil {
		t.Fatal(err)
	}
	if post.Type != "gallery" || len(post.MediaURLs) != 2 || !strings.Contains(post.MediaURLs[0], "first.jpg") {
		t.Fatalf("gallery was not parsed: %+v", post)
	}
	if len(comments) != 2 || comments[0].Depth != 0 || comments[1].Depth != 1 || comments[1].ParentID != "t1_root" {
		t.Fatalf("comment tree was not parsed: %+v", comments)
	}
}

func TestMediaURLAllowlist(t *testing.T) {
	for _, allowed := range []string{"https://i.redd.it/a.jpg", "https://preview.redd.it/a.png", "https://i.imgur.com/a.gif"} {
		if !allowedMediaURL(allowed) {
			t.Fatalf("expected %q to be allowed", allowed)
		}
	}
	for _, blocked := range []string{"http://i.redd.it/a.jpg", "https://127.0.0.1/a.jpg", "file:///etc/passwd", "https://example.com/a.jpg"} {
		if allowedMediaURL(blocked) {
			t.Fatalf("expected %q to be blocked", blocked)
		}
	}
}

func TestSafeRedirectRejectsUnexpectedDestinations(t *testing.T) {
	allowed, _ := http.NewRequest(http.MethodGet, "https://preview.redd.it/image.jpg", nil)
	if err := safeRedirect(allowed, []*http.Request{{}}); err != nil {
		t.Fatalf("allowed redirect rejected: %v", err)
	}
	for _, endpoint := range []string{"http://www.reddit.com/r/test", "https://127.0.0.1/private", "https://example.com/file"} {
		req, _ := http.NewRequest(http.MethodGet, endpoint, nil)
		if err := safeRedirect(req, nil); err == nil {
			t.Fatalf("unsafe redirect allowed: %s", endpoint)
		}
	}
}

func TestCommentCacheRejectsInvalidPostID(t *testing.T) {
	client := newFeedClient(t.TempDir())
	if _, err := client.fetchComments(post{ID: "t3_../../escape", Link: "https://old.reddit.com/r/test/comments/test/post/"}); err == nil {
		t.Fatal("invalid post id accepted for comment cache")
	}
}

func TestThreadJSONURLIsRestrictedToReddit(t *testing.T) {
	got, err := threadJSONURL("https://www.reddit.com/r/MiyooMini/comments/abc/post/")
	if err != nil || !strings.HasPrefix(got, "https://www.reddit.com/r/MiyooMini/comments/abc/post.json?") || !strings.Contains(got, "raw_json=1") {
		t.Fatalf("url=%q err=%v", got, err)
	}
	if _, err := threadJSONURL("https://example.com/r/MiyooMini/comments/abc/post/"); err == nil {
		t.Fatal("non-Reddit thread URL was accepted")
	}
}

func TestEmbedCommentContextFindsParentAndTopLevel(t *testing.T) {
	reply := []byte(`&quot;comment&quot;:{&quot;id&quot;:&quot;t1_child&quot;,&quot;post_id&quot;:&quot;t3_post&quot;,&quot;parent_id&quot;:&quot;t1_root&quot;}`)
	parent, ok := parentFromEmbed(reply, "t1_child")
	if !ok || parent != "t1_root" {
		t.Fatalf("parent=%q ok=%v", parent, ok)
	}
	topLevel := []byte(`&quot;comment&quot;:{&quot;id&quot;:&quot;t1_root&quot;,&quot;post_id&quot;:&quot;t3_post&quot;}`)
	parent, ok = parentFromEmbed(topLevel, "t1_root")
	if !ok || parent != "" {
		t.Fatalf("top-level parent=%q ok=%v", parent, ok)
	}
}

func TestEmbedTailRequestsOnlyThePageSuffix(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=-48000" {
			t.Errorf("Range=%q", r.Header.Get("Range"))
		}
		w.WriteHeader(http.StatusPartialContent)
		fmt.Fprint(w, `&quot;comment&quot;:{&quot;id&quot;:&quot;t1_child&quot;,&quot;parent_id&quot;:&quot;t1_root&quot;}`)
	}))
	defer server.Close()
	client := newFeedClient(t.TempDir())
	client.curlPath = ""
	body, err := client.fetchEmbedTail(server.URL)
	if err != nil || !strings.Contains(string(body), "parent_id") {
		t.Fatalf("body=%q err=%v", body, err)
	}
}

func TestCommentTreeOrderingKeepsRepliesWithParents(t *testing.T) {
	comments := []comment{
		{ID: "t1_child", ParentID: "t1_root", Text: "child"},
		{ID: "t1_second", ParentID: "t3_post", Text: "second root"},
		{ID: "t1_root", ParentID: "t3_post", Text: "first root"},
		{ID: "t1_grandchild", ParentID: "t1_child", Text: "grandchild"},
	}
	assignCommentDepths(comments, "t3_post")
	ordered := orderCommentTree(comments, "t3_post")
	if len(ordered) != 4 || ordered[0].ID != "t1_second" || ordered[1].ID != "t1_root" || ordered[2].ID != "t1_child" || ordered[3].ID != "t1_grandchild" {
		t.Fatalf("unexpected order: %+v", ordered)
	}
	if ordered[2].Depth != 1 || ordered[3].Depth != 2 {
		t.Fatalf("unexpected depths: %+v", ordered)
	}
}

func TestTreeAndGalleryRenderAndNavigate(t *testing.T) {
	mediaURLs := []string{"https://preview.redd.it/one.jpg", "https://preview.redd.it/two.jpg"}
	a := &app{
		fb:         &framebuffer{back: make([]byte, screenWidth*screenHeight*bytesPerPixel)},
		detail:     true,
		subreddits: []string{"MiyooMini"},
		posts: []post{{
			ID: "t3_post", Subreddit: "MiyooMini", Title: "Gallery", Author: "poster", Type: "gallery", MediaURLs: mediaURLs,
		}},
		comments: []comment{
			{ID: "t1_root", ParentID: "t3_post", Depth: 0, Author: "root", Text: "Root comment"},
			{ID: "t1_child", ParentID: "t1_root", Depth: 1, Author: "child", Text: "Nested reply"},
		},
		mediaImages: map[string]*thumbnailImage{mediaURLs[0]: demoImage(detailMediaWidth, detailMediaHeight, 0)},
	}
	a.renderDetail()
	a.handle(inputEvent{code: keyRight})
	if a.galleryIndex != 1 {
		t.Fatalf("gallery index=%d", a.galleryIndex)
	}
	a.renderDetail()
}

func TestThumbnailContainDoesNotCropPortraitImage(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 2, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 2; x++ {
			source.Set(x, y, image.White)
		}
	}
	got := quantizeThumbnail(source, 8, 4)
	background := color(246, 247, 248)
	if got.pixels[0] != background || got.pixels[3] == background || got.pixels[4] == background || got.pixels[7] != background {
		t.Fatal("portrait image was cropped instead of letterboxed")
	}
}

func TestCommentsFromAtom(t *testing.T) {
	feed := `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><entry><id>t3_post</id><author><name>/u/op</name></author><content>post body</content></entry><entry><id>t1_comment</id><author><name>/u/reply</name></author><content type="html">&lt;p&gt;Useful reply&lt;/p&gt;</content></entry></feed>`
	comments, err := commentsFromAtom([]byte(feed), "t3_post")
	if err != nil || len(comments) != 1 || comments[0].Author != "reply" || comments[0].Text != "Useful reply" {
		t.Fatalf("comments=%+v err=%v", comments, err)
	}
}

func TestCommentsFromAtomAcceptsEmptyDiscussion(t *testing.T) {
	feed := `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><entry><id>t3_post</id><author><name>/u/op</name></author><content>post body</content></entry></feed>`
	comments, err := commentsFromAtom([]byte(feed), "t3_post")
	if err != nil || len(comments) != 0 {
		t.Fatalf("comments=%+v err=%v", comments, err)
	}
}

func TestPostsFromAtomRejectsNonRedditLinks(t *testing.T) {
	feed := `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><entry><id>x</id><title>x</title><link href="https://example.com/x"/><content>body</content></entry></feed>`
	_, err := postsFromAtom([]byte(feed))
	if err == nil || !strings.Contains(err.Error(), "no readable posts") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidSubreddit(t *testing.T) {
	for _, valid := range []string{"MiyooMini", "SBC_Gaming", "r4"} {
		if !validSubreddit(valid) {
			t.Fatalf("valid subreddit rejected: %q", valid)
		}
	}
	for _, invalid := range []string{"", "../etc", "a+b", "this_name_is_far_too_long_for_reddit"} {
		if validSubreddit(invalid) {
			t.Fatalf("invalid subreddit accepted: %q", invalid)
		}
	}
}

func TestCommunityListAlwaysStartsWithGlobalFeeds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "subreddits.txt")
	if err := os.WriteFile(path, []byte("MiyooMini\nall\nSBCGaming\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got := loadSubreddits(path)
	if len(got) != 4 || got[0] != "all" || got[1] != "popular" || got[2] != "MiyooMini" || got[3] != "SBCGaming" {
		t.Fatalf("unexpected communities: %#v", got)
	}
}

func TestFeedEndpointsUseStableRSSFormFirst(t *testing.T) {
	got := feedEndpoints("https://www.reddit.com", "MiyooMini", "hot")
	if len(got) != 3 || got[0] != "https://www.reddit.com/r/MiyooMini.rss?limit=100" || got[1] != "https://old.reddit.com/r/MiyooMini/.rss?limit=100" {
		t.Fatalf("unexpected endpoints: %#v", got)
	}
}

func TestCombinedFeedCanSeedEachCommunity(t *testing.T) {
	posts := []post{
		{ID: "one", Subreddit: "MiyooMini"},
		{ID: "two", Subreddit: "SBCGaming"},
		{ID: "three", Subreddit: "sbcgaming"},
	}
	got := postsForSubreddit(posts, "SBCGaming")
	if len(got) != 2 || got[0].ID != "two" || got[1].ID != "three" {
		t.Fatalf("unexpected filtered posts: %#v", got)
	}
	communities := ordinarySubreddits([]string{"all", "popular", "MiyooMini", "SBCGaming", "miyoomini"})
	if len(communities) != 2 || communities[0] != "MiyooMini" || communities[1] != "SBCGaming" {
		t.Fatalf("unexpected community list: %#v", communities)
	}
}

func TestCommentFeedUsesStableOldRedditRSS(t *testing.T) {
	got, err := commentFeedURLs("https://www.reddit.com/r/MiyooMini/comments/test/a_post/?utm_source=x#comments")
	if err != nil || len(got) != 4 || got[0] != "https://old.reddit.com/r/MiyooMini/comments/test/a_post/.rss?limit=100" || got[1] != "https://www.reddit.com/r/MiyooMini/comments/test/a_post/.rss?limit=100" || got[2] != "https://old.reddit.com/comments/test/.rss?limit=100" || got[3] != "https://www.reddit.com/comments/test/.rss?limit=100" {
		t.Fatalf("got=%q err=%v", got, err)
	}
}

func TestFeedPageUsesAfterCursorAndMergesWithoutDuplicates(t *testing.T) {
	endpoint, err := feedPageEndpoint("https://www.reddit.com", "MiyooMini", "hot", "t3_last", 21)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Query().Get("after") != "t3_last" || u.Query().Get("count") != "21" || u.Query().Get("limit") != "100" {
		t.Fatalf("endpoint=%q err=%v", endpoint, err)
	}
	existing := []post{{ID: "t3_one"}, {ID: "t3_two"}}
	page := []post{{ID: "t3_two"}, {ID: "t3_three"}}
	merged, added := mergePostPage(existing, page, false)
	if added != 1 || len(merged) != 3 || merged[2].ID != "t3_three" {
		t.Fatalf("merged=%#v added=%d", merged, added)
	}
}

func TestFetchMoreRequestsThePageAfterLastPost(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Query().Get("after") != "t3_two" || r.URL.Query().Get("count") != "2" {
			t.Fatalf("unexpected cursor: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/atom+xml")
		_, _ = fmt.Fprint(w, testAtom)
	}))
	defer server.Close()
	client := newFeedClient(t.TempDir())
	client.baseURL, client.curlPath = server.URL, ""
	existing := []post{{ID: "t3_one", Link: "https://www.reddit.com/r/MiyooMini/comments/one/post/"}, {ID: "t3_two", Link: "https://www.reddit.com/r/MiyooMini/comments/two/post/"}}
	client.saveCache("MiyooMini", "hot", existing)
	posts, added, hasMore, err := client.fetchMore("MiyooMini", "hot", existing)
	if err != nil || requests != 1 || added != 1 || len(posts) != 3 || !hasMore {
		t.Fatalf("posts=%d added=%d more=%v requests=%d err=%v", len(posts), added, hasMore, requests, err)
	}
}

func TestSeedCommunityCachesUsesOneCombinedRequest(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/atom+xml")
		_, _ = fmt.Fprint(w, `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><entry><id>t3_one</id><title>One</title><author><name>/u/a</name></author><link href="https://old.reddit.com/r/MiyooMini/comments/one/post/"/><content>one</content></entry><entry><id>t3_two</id><title>Two</title><author><name>/u/b</name></author><link href="https://old.reddit.com/r/SBCGaming/comments/two/post/"/><content>two</content></entry></feed>`)
	}))
	defer server.Close()
	client := newFeedClient(t.TempDir())
	client.baseURL, client.curlPath = server.URL, ""
	if !client.seedCommunityCaches([]string{"all", "MiyooMini", "SBCGaming"}) || requests != 1 {
		t.Fatalf("seeded request count=%d", requests)
	}
	for _, subreddit := range []string{"MiyooMini", "SBCGaming"} {
		posts, _, partial, err := client.loadCache(subreddit, "hot")
		if err != nil || len(posts) != 1 || !partial {
			t.Fatalf("%s posts=%#v partial=%v err=%v", subreddit, posts, partial, err)
		}
	}
}

func TestCommunityDefersExpansionUntilRequested(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Query().Get("limit") != "100" {
			t.Fatalf("unexpected limit: %q", r.URL.Query().Get("limit"))
		}
		w.Header().Set("Content-Type", "application/atom+xml")
		_, _ = fmt.Fprint(w, testAtom)
	}))
	defer server.Close()
	client := newFeedClient(t.TempDir())
	client.baseURL = server.URL
	client.saveCache("all", "hot", []post{
		{ID: "one", Subreddit: "MiyooMini"},
		{ID: "two", Subreddit: "SBCGaming"},
	})
	posts, cached, err := client.fetch("SBCGaming", "hot", false)
	if err != nil || !cached || len(posts) != 1 || requests != 0 || !client.cacheNeedsExpansion("SBCGaming", "hot") {
		t.Fatalf("posts=%#v cached=%v requests=%d err=%v", posts, cached, requests, err)
	}
	posts, cached, err = client.fetch("SBCGaming", "hot", true)
	if err != nil || cached || len(posts) != 1 || requests != 1 || client.cacheNeedsExpansion("SBCGaming", "hot") {
		t.Fatalf("expanded posts=%#v cached=%v requests=%d err=%v", posts, cached, requests, err)
	}
}

func TestBottomScrollStartsDeferredLoad(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/atom+xml")
		_, _ = fmt.Fprint(w, testAtom)
	}))
	defer server.Close()
	client := newFeedClient(t.TempDir())
	client.baseURL, client.curlPath = server.URL, ""
	client.savePartialCache("MiyooMini", "hot", []post{{ID: "t3_one", Subreddit: "MiyooMini"}, {ID: "t3_two", Subreddit: "MiyooMini"}})
	a := &app{
		fb:              &framebuffer{back: make([]byte, screenWidth*screenHeight*bytesPerPixel)},
		client:          client,
		subreddits:      []string{"MiyooMini"},
		posts:           []post{{ID: "t3_one"}, {ID: "t3_two"}},
		selected:        1,
		feedHasMore:     true,
		feedMoreResults: make(chan feedMoreResult, 1),
	}
	a.maybeRequestMore()
	if !a.loadingMore || a.feedHasMore {
		t.Fatalf("deferred loading state missing: loading=%v more=%v", a.loadingMore, a.feedHasMore)
	}
	result := <-a.feedMoreResults
	if result.err != nil || result.added != 1 || len(result.posts) != 3 || !result.hasMore {
		t.Fatalf("unexpected deferred result: posts=%d added=%d more=%v err=%v", len(result.posts), result.added, result.hasMore, result.err)
	}
}

func TestStaleCommentsRemainAvailableWhenRedditFails(t *testing.T) {
	directory := t.TempDir()
	cached := commentCacheFile{
		FetchedAt: time.Now().Add(-2 * maxCacheAge),
		Comments:  []comment{{ID: "t1_reply", Author: "reader", Text: "cached reply"}},
	}
	data, err := json.Marshal(cached)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "comments-test.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	client := newFeedClient(directory)
	client.curlPath = ""
	client.http = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("offline")
	})}
	p := post{ID: "t3_test", Title: "Post", Link: "https://old.reddit.com/r/MiyooMini/comments/test/post/"}
	_, comments, err := client.fetchThread(p)
	if err != nil || len(comments) != 1 || comments[0].Text != "cached reply" {
		t.Fatalf("comments=%#v err=%v", comments, err)
	}
}

func TestJSONTreeRetryReplacesFlatComments(t *testing.T) {
	directory := t.TempDir()
	p := post{ID: "t3_post", Title: "Post", Link: "https://old.reddit.com/r/MiyooMini/comments/post/thread/"}
	flat := []comment{{ID: "t1_flat", Author: "reader", Text: "flat"}}
	saveThreadCache(threadCachePath(directory, p.ID), p, flat)
	if commentsHaveTree(flat) {
		t.Fatal("flat RSS comments were incorrectly marked as a complete tree")
	}
	body := `[{"data":{"children":[{"kind":"t3","data":{"id":"post","name":"t3_post","title":"Post","author":"poster","subreddit":"MiyooMini","permalink":"/r/MiyooMini/comments/post/thread/"}}]}},{"data":{"children":[{"kind":"t1","data":{"id":"root","name":"t1_root","parent_id":"t3_post","author":"root","body":"Root","replies":{"data":{"children":[{"kind":"t1","data":{"id":"child","name":"t1_child","parent_id":"t1_root","author":"child","body":"Child","replies":""}}]}}}}]}}]`
	client := newFeedClient(directory)
	client.curlPath = ""
	client.http = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Host != "www.reddit.com" {
			t.Fatalf("tree retry used %q", request.URL.Host)
		}
		return &http.Response{StatusCode: http.StatusOK, Proto: "HTTP/1.1", Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	_, comments, err := client.fetchThreadJSON(p)
	if err != nil || len(comments) != 2 || comments[1].Depth != 1 || comments[1].ParentID != "t1_root" {
		t.Fatalf("comments=%#v err=%v", comments, err)
	}
}

func TestCommentURLAcceptsOldRedditPostLinks(t *testing.T) {
	if !allowedPostHost("old.reddit.com") {
		t.Fatal("old Reddit post links must remain valid for RSS comments")
	}
}

func TestFetchFallsBackAfterForbidden(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if requests == 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/atom+xml")
		_, _ = fmt.Fprint(w, testAtom)
	}))
	defer server.Close()

	client := newFeedClient(t.TempDir())
	client.baseURL = server.URL
	posts, cached, err := client.fetch("MiyooMini", "hot", true)
	if err != nil || cached || len(posts) != 1 || requests != 2 {
		t.Fatalf("posts=%d cached=%v requests=%d err=%v", len(posts), cached, requests, err)
	}
}

func TestFetchExplainsForbidden(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()

	client := newFeedClient(t.TempDir())
	client.baseURL = server.URL
	client.curlPath = ""
	_, _, err := client.fetch("MiyooMini", "hot", true)
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRateLimitStopsAfterFirstEndpoint(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	client := newFeedClient(t.TempDir())
	client.baseURL, client.curlPath = server.URL, ""
	_, _, err := client.fetch("MiyooMini", "hot", true)
	if err == nil || !strings.Contains(err.Error(), "RATE") || requests != 1 {
		t.Fatalf("requests=%d err=%v", requests, err)
	}
}

func TestForcedRefreshReportsCachedFallbackAndCooldown(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	directory := t.TempDir()
	client := newFeedClient(directory)
	client.baseURL, client.curlPath = server.URL, ""
	client.saveCache("MiyooMini", "hot", []post{{ID: "t3_cached", Subreddit: "MiyooMini", Title: "Cached"}})

	posts, cached, err := client.fetch("MiyooMini", "hot", true)
	if !cached || len(posts) != 1 || err == nil || !strings.Contains(err.Error(), "SHOWING CACHE") || requests != 1 {
		t.Fatalf("first refresh posts=%d cached=%v requests=%d err=%v", len(posts), cached, requests, err)
	}
	posts, cached, err = client.fetch("MiyooMini", "hot", true)
	if !cached || len(posts) != 1 || err == nil || !strings.Contains(err.Error(), "RATE LIMIT") || requests != 1 {
		t.Fatalf("cooldown posts=%d cached=%v requests=%d err=%v", len(posts), cached, requests, err)
	}
}

func TestCacheNeedsRefreshUsesAge(t *testing.T) {
	directory := t.TempDir()
	client := newFeedClient(directory)
	path := client.cachePath("MiyooMini", "hot")
	data, err := json.Marshal(cacheFile{Version: cacheVersion, FetchedAt: time.Now().Add(-autoRefreshAge - time.Minute), Posts: []post{{ID: "t3_old"}}})
	if err != nil || os.WriteFile(path, data, 0600) != nil {
		t.Fatal("could not write old cache")
	}
	if !client.cacheNeedsRefresh("MiyooMini", "hot", autoRefreshAge) {
		t.Fatal("old cache was not marked for refresh")
	}
	client.saveCache("MiyooMini", "hot", []post{{ID: "t3_fresh"}})
	if client.cacheNeedsRefresh("MiyooMini", "hot", autoRefreshAge) {
		t.Fatal("fresh cache was marked for refresh")
	}
}

func TestEmbedTreeResolutionHasPerThreadAndSessionBudgets(t *testing.T) {
	requests := 0
	client := newFeedClient(t.TempDir())
	client.curlPath = ""
	client.http = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		id := strings.Trim(strings.TrimSuffix(request.URL.Path, "/"), "/")
		id = id[strings.LastIndex(id, "/")+1:]
		body := fmt.Sprintf(`{"id":"t1_%s","parent_id":"t3_post"}`, id)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
	p := post{ID: "t3_post", Link: "https://old.reddit.com/r/test/comments/post/thread/"}
	comments := make([]comment, 10)
	for index := range comments {
		comments[index] = comment{ID: fmt.Sprintf("t1_c%d", index), Text: "comment"}
	}
	for run := 0; run < 3; run++ {
		client.resolveCommentTree(p, comments)
	}
	if requests != maxSessionEmbeds || requests > maxTreeEmbedCalls*2 {
		t.Fatalf("embed requests=%d per-tree=%d session=%d", requests, maxTreeEmbedCalls, maxSessionEmbeds)
	}
}

func TestStartQueuesAsynchronousRefresh(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/atom+xml")
		_, _ = fmt.Fprint(w, testAtom)
	}))
	defer server.Close()
	client := newFeedClient(t.TempDir())
	client.baseURL, client.curlPath = server.URL, ""
	a := &app{client: client, subreddits: []string{"MiyooMini"}, posts: []post{{ID: "t3_cached"}}}
	if !a.handle(inputEvent{code: keyEnter}) || !a.refreshingFeed || a.status != "REFRESHING..." {
		t.Fatalf("refreshing=%v status=%q", a.refreshingFeed, a.status)
	}
	select {
	case result := <-a.feedRefreshResult:
		if result.err != nil || len(result.posts) != 1 {
			t.Fatalf("posts=%d err=%v", len(result.posts), result.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("refresh did not complete")
	}
}

func TestCurlFallbackAfterForbidden(t *testing.T) {
	if os.Getenv("GOOS") == "windows" {
		t.Skip("shell helper is POSIX-only")
	}
	directory := t.TempDir()
	helper := filepath.Join(directory, "curl-test")
	script := "#!/bin/sh\nout=\nwhile [ $# -gt 0 ]; do\n  if [ \"$1\" = \"--output\" ]; then out=$2; shift 2; else shift; fi\ndone\nprintf '%s' '" + testAtom + "' > \"$out\"\nprintf '200|1.1|application/atom+xml'\n"
	if err := os.WriteFile(helper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	client := newFeedClient(directory)
	client.baseURL = server.URL
	client.curlPath = helper
	posts, cached, err := client.fetch("MiyooMini", "hot", true)
	if err != nil || cached || len(posts) != 1 {
		t.Fatalf("posts=%d cached=%v err=%v", len(posts), cached, err)
	}
}

func TestCurlFallbackAfterNetworkError(t *testing.T) {
	if os.Getenv("GOOS") == "windows" {
		t.Skip("shell helper is POSIX-only")
	}
	directory := t.TempDir()
	helper := filepath.Join(directory, "curl-network-test")
	script := "#!/bin/sh\nout=\nwhile [ $# -gt 0 ]; do\n  if [ \"$1\" = \"--output\" ]; then out=$2; shift 2; else shift; fi\ndone\nprintf '%s' '" + testAtom + "' > \"$out\"\nprintf '200|1.1|application/atom+xml'\n"
	if err := os.WriteFile(helper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	client := newFeedClient(directory)
	client.curlPath = helper
	client.http = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("network route unavailable")
	})}
	posts, cached, err := client.fetch("MiyooMini", "hot", true)
	if err != nil || cached || len(posts) != 1 {
		t.Fatalf("posts=%d cached=%v err=%v", len(posts), cached, err)
	}
}

func TestSafeContentType(t *testing.T) {
	if got := safeContentType("application/atom+xml; charset=UTF-8"); got != "application/atom+xml" {
		t.Fatalf("got %q", got)
	}
	if got := safeContentType("text/html\nsecret"); got != "unknown" {
		t.Fatalf("unsafe type was logged: %q", got)
	}
}

func TestRedditStyleScreensRender(t *testing.T) {
	fb := &framebuffer{back: make([]byte, screenWidth*screenHeight*bytesPerPixel)}
	a := &app{fb: fb, subreddits: []string{"MiyooMini"}, status: "REDDIT BLOCKED THIS NETWORK (403)"}
	a.renderList()
	a.posts = []post{{Title: "A test post", Author: "tester", Text: "A short body"}}
	a.renderList()
	a.detail = true
	a.renderDetail()
	a.comments = []comment{{Author: "reply", Text: "A real comment from the post discussion."}}
	a.renderDetail()
}

func TestPostAndCommentsUseOneThreadScreen(t *testing.T) {
	a := &app{
		subreddits: []string{"MiyooMini"},
		posts:      []post{{Title: "A post", Text: "Post text"}},
		comments: []comment{
			{Author: "one", Text: strings.Repeat("large comment ", 40)},
			{Author: "two", Text: strings.Repeat("another reply ", 40)},
		},
	}
	a.handle(inputEvent{code: keySpace})
	if !a.detail {
		t.Fatal("A did not open the combined post and comments screen")
	}
	a.handle(inputEvent{code: keyDown})
	if a.detailTarget <= 0 || a.detailLine != 0 {
		t.Fatalf("combined thread target was not queued: target=%d line=%d", a.detailTarget, a.detailLine)
	}
	a.handle(inputEvent{code: keyDown})
	queued := a.detailTarget
	if queued <= 48 || !a.advanceThreadScroll() || a.detailLine <= 0 || a.detailLine >= queued {
		t.Fatalf("thread scroll was not smooth/responsive: target=%d line=%d", queued, a.detailLine)
	}
}

func TestInteractiveMagnifierMovesOverThread(t *testing.T) {
	a := &app{
		detail:     true,
		subreddits: []string{"MiyooMini"},
		posts:      []post{{Title: "A post", Text: "readable post text"}},
	}
	a.handle(inputEvent{code: keyLeftShift})
	if !a.magnifier || a.magnifierX == 0 || a.magnifierY == 0 {
		t.Fatalf("magnifier did not open: enabled=%v x=%d y=%d", a.magnifier, a.magnifierX, a.magnifierY)
	}
	oldX, oldY := a.magnifierX, a.magnifierY
	a.handle(inputEvent{code: keyRight})
	a.handle(inputEvent{code: keyDown})
	if a.magnifierX != oldX || a.magnifierY != oldY || a.magnifierTargetX <= oldX || a.magnifierTargetY <= oldY || a.detailTarget != 0 {
		t.Fatalf("D-pad did not queue lens movement: x=%d y=%d target_x=%d target_y=%d", a.magnifierX, a.magnifierY, a.magnifierTargetX, a.magnifierTargetY)
	}
	if !a.advanceMagnifier() || a.magnifierX <= oldX || a.magnifierX >= a.magnifierTargetX || a.magnifierY <= oldY || a.magnifierY >= a.magnifierTargetY {
		t.Fatalf("lens did not ease toward target: x=%d y=%d target_x=%d target_y=%d", a.magnifierX, a.magnifierY, a.magnifierTargetX, a.magnifierTargetY)
	}
	a.handle(inputEvent{code: keyLeftShift})
	if a.magnifier {
		t.Fatal("second X press did not close the magnifier")
	}
}

func TestLiveRedditRSS(t *testing.T) {
	if os.Getenv("POCKETFEEDS_LIVE_TEST") != "1" {
		t.Skip("set POCKETFEEDS_LIVE_TEST=1 to contact Reddit")
	}
	client := newFeedClient(t.TempDir())
	posts, cached, err := client.fetch("MiyooMini", "hot", true)
	if err != nil {
		t.Fatal(err)
	}
	if cached || len(posts) == 0 {
		t.Fatalf("cached=%v posts=%d", cached, len(posts))
	}
	for _, post := range posts {
		if post.ThumbURL == "" {
			continue
		}
		thumbnail, err := client.fetchThumbnail(post)
		if err != nil {
			t.Fatalf("thumbnail: %v", err)
		}
		if thumbnail.width != thumbWidth || thumbnail.height != thumbHeight {
			t.Fatalf("thumbnail size: %dx%d", thumbnail.width, thumbnail.height)
		}
		return
	}
	t.Fatal("live feed had no thumbnails")
}

func TestLiveRedditSearch(t *testing.T) {
	if os.Getenv("POCKETFEEDS_LIVE_TEST") != "1" {
		t.Skip("set POCKETFEEDS_LIVE_TEST=1 to contact Reddit")
	}
	client := newFeedClient(t.TempDir())
	posts, err := client.search("miyoo mini")
	if err != nil || len(posts) == 0 {
		t.Fatalf("posts=%d err=%v", len(posts), err)
	}
}

func TestLiveEmbedCommentParent(t *testing.T) {
	if os.Getenv("POCKETFEEDS_LIVE_TEST") != "1" {
		t.Skip("set POCKETFEEDS_LIVE_TEST=1 to contact Reddit")
	}
	client := newFeedClient(t.TempDir())
	client.curlPath = ""
	for _, test := range []struct {
		id, path, parent string
	}{
		{"t1_nyf4x1i", "nyf4x1i", ""},
		{"t1_nyf9nnw", "nyf9nnw", "t1_nyf4x1i"},
	} {
		endpoint := "https://embed.reddit.com/r/MiyooMini/comments/1q7dll9/official_miyoo_sites_for_buying/" + test.path + "/"
		body, err := client.fetchEmbedTail(endpoint)
		if err != nil {
			t.Fatal(err)
		}
		parent, ok := parentFromEmbed(body, test.id)
		if !ok || parent != test.parent {
			t.Fatalf("id=%s parent=%q ok=%v bytes=%d", test.id, parent, ok, len(body))
		}
	}
}

func TestLiveResolvedCommentTree(t *testing.T) {
	if os.Getenv("POCKETFEEDS_LIVE_TREE_TEST") != "1" {
		t.Skip("set POCKETFEEDS_LIVE_TREE_TEST=1 to resolve a public Reddit thread")
	}
	client := newFeedClient(t.TempDir())
	client.curlPath = ""
	p := post{ID: "t3_1q7dll9", Link: "https://old.reddit.com/r/MiyooMini/comments/1q7dll9/official_miyoo_sites_for_buying/", Title: "Official Miyoo Sites For Buying"}
	comments := []comment{
		{ID: "t1_nyf4x1i", Author: "shortstraw4_2", Text: "root"},
		{ID: "t1_nyf9nnw", Author: "retrokezins", Text: "reply"},
	}
	resolved, changed := client.resolveCommentTree(p, comments)
	parents, nested := 0, 0
	for _, entry := range resolved {
		if entry.ParentID != "" {
			parents++
		}
		if entry.Depth > 0 {
			nested++
		}
	}
	if !changed || parents != len(resolved) || nested == 0 {
		t.Fatalf("comments=%d parents=%d nested=%d changed=%v", len(resolved), parents, nested, changed)
	}
}

func TestFeedDownQueuesResponsiveScroll(t *testing.T) {
	fb := &framebuffer{back: make([]byte, screenWidth*screenHeight*bytesPerPixel)}
	a := &app{
		fb:         fb,
		subreddits: []string{"MiyooMini"},
		posts:      []post{{Title: "First"}, {Title: "Second"}, {Title: "Third"}},
	}
	a.handle(inputEvent{code: keyDown})
	if a.feedTarget != feedScrollStep || a.feedScroll != 0 {
		t.Fatalf("target=%d scroll=%d", a.feedTarget, a.feedScroll)
	}
	a.handle(inputEvent{code: keyDown})
	if a.feedTarget != feedScrollStep*2 || !a.advanceFeedScroll() || a.feedScroll == 0 {
		t.Fatalf("second press was ignored: target=%d scroll=%d", a.feedTarget, a.feedScroll)
	}
}

func TestSidebarNavigationIsVisibleAndResponsive(t *testing.T) {
	a := &app{subreddits: []string{"all", "popular", "MiyooMini"}, communities: true}
	a.handle(inputEvent{code: keyDown})
	if a.communitySelected != 1 {
		t.Fatalf("communitySelected=%d", a.communitySelected)
	}
	a.handle(inputEvent{code: keyRight})
	if a.communities {
		t.Fatal("right did not return focus to the feed")
	}
}

func TestAddCommunityRowOpensDedicatedKeyboard(t *testing.T) {
	a := &app{
		subreddits:        []string{"all", "popular", "MiyooMini"},
		communities:       true,
		communitySelected: 3,
		query:             "old search",
	}
	a.handle(inputEvent{code: keySpace})
	if !a.keyboard || !a.addingCommunity || a.communities || a.query != "" {
		t.Fatalf("add mode did not open cleanly: keyboard=%v add=%v communities=%v query=%q", a.keyboard, a.addingCommunity, a.communities, a.query)
	}
}

func TestSaveSubredditsPersistsLocalFavorites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "subreddits.txt")
	want := []string{"all", "popular", "MiyooMini", "SBCGaming"}
	if err := saveSubreddits(path, want); err != nil {
		t.Fatal(err)
	}
	got := loadSubreddits(path)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestCheckCommunityUsesRSSAndReturnsCanonicalName(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/r/sbcgaming/.rss" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/atom+xml")
		fmt.Fprint(w, strings.ReplaceAll(testAtom, "MiyooMini", "SBCGaming"))
	}))
	defer server.Close()

	client := newFeedClient(t.TempDir())
	client.baseURL, client.curlPath = server.URL, ""
	name, posts, err := client.checkCommunity("r/sbcgaming")
	if err != nil {
		t.Fatal(err)
	}
	if name != "SBCGaming" || len(posts) != 1 || posts[0].Subreddit != "SBCGaming" {
		t.Fatalf("name=%q posts=%+v", name, posts)
	}
}

func TestAddCommunityPersistsAndSelectsIt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/atom+xml")
		fmt.Fprint(w, strings.ReplaceAll(testAtom, "MiyooMini", "SBCGaming"))
	}))
	defer server.Close()

	directory := t.TempDir()
	client := newFeedClient(directory)
	client.baseURL, client.curlPath = server.URL, ""
	a := &app{
		fb:              &framebuffer{back: make([]byte, screenWidth*screenHeight*bytesPerPixel)},
		client:          client,
		subreddits:      []string{"all", "popular", "MiyooMini"},
		query:           "sbcgaming",
		keyboard:        true,
		addingCommunity: true,
	}
	if !a.addCommunity() {
		t.Fatalf("add failed: %s", a.keyboardError)
	}
	if a.keyboard || a.addingCommunity || a.subIndex != 3 || a.subreddits[3] != "SBCGaming" || len(a.posts) != 1 {
		t.Fatalf("unexpected app state: keyboard=%v add=%v index=%d subreddits=%v posts=%d", a.keyboard, a.addingCommunity, a.subIndex, a.subreddits, len(a.posts))
	}
	got := loadSubreddits(filepath.Join(directory, "subreddits.txt"))
	if len(got) != 4 || got[3] != "SBCGaming" {
		t.Fatalf("saved favorites=%v", got)
	}
}

func TestPocketStreamStyleKeyboardTyping(t *testing.T) {
	a := &app{keyboard: true}
	a.handle(inputEvent{code: keySpace})
	if a.query != "Q" {
		t.Fatalf("query=%q", a.query)
	}
	a.handle(inputEvent{code: keyLeftAlt})
	if a.query != "Q " {
		t.Fatalf("space query=%q", a.query)
	}
	a.handle(inputEvent{code: keyLeftCtrl})
	if a.query != "Q" {
		t.Fatalf("erase query=%q", a.query)
	}
	a.handle(inputEvent{code: keyT})
	if keyboardLayouts[a.kbLayout].code != "DE" {
		t.Fatalf("layout=%s", keyboardLayouts[a.kbLayout].code)
	}
}

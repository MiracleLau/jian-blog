package web_test

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"myblog/internal/model"
)

func idFromLocation(t *testing.T, location string) uint {
	t.Helper()
	rest := strings.TrimPrefix(location, "/admin/contents/")
	raw := strings.SplitN(rest, "/", 2)[0]
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		t.Fatalf("location %q: %v", location, err)
	}
	return uint(id)
}

func TestMarkdownContentLifecycle(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	resp := e.request(t, http.MethodGet, "/admin/contents", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "还没有文章") {
		t.Fatalf("empty list = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodGet, "/admin/contents/new?kind=post&format=markdown", nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `id="markdown"`) {
		t.Fatalf("new markdown page = %d", resp.StatusCode)
	}

	markdown := "## 小节\n\n中文正文。\n\n<script>alert(1)</script>"
	resp = e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind":     "post",
		"format":   "markdown",
		"title":    "Go 博客",
		"path":     "/notes/go",
		"summary":  "摘要",
		"status":   "published",
		"markdown": markdown,
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create = %d", resp.StatusCode)
	}
	id := idFromLocation(t, resp.Header.Get("Location"))

	var item model.Content
	if err := e.db.First(&item, id).Error; err != nil {
		t.Fatalf("read content: %v", err)
	}
	if item.Status != model.StatusPublished || item.PublishedAt == nil {
		t.Errorf("publish state = %s / %v", item.Status, item.PublishedAt)
	}
	if !strings.Contains(item.HTML, "<h2") || !strings.Contains(item.Text, "中文正文") {
		t.Errorf("derived fields = %+v", item)
	}
	if strings.Contains(strings.ToLower(item.HTML), "<script") {
		t.Errorf("markdown HTML not sanitized: %s", item.HTML)
	}

	resp = e.request(t, http.MethodGet, fmt.Sprintf("/admin/contents/%d/edit", id), nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Go 博客") || !strings.Contains(body, "中文正文") {
		t.Fatalf("edit page = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodGet, "/admin/contents", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, "Go 博客") || !strings.Contains(body, "已发布") {
		t.Errorf("list missing content")
	}

	// Changing a published path writes a 301.
	resp = e.request(t, http.MethodPost, fmt.Sprintf("/admin/contents/%d", id), e.form(t, map[string]string{
		"kind":     "post",
		"format":   "markdown",
		"title":    "Go 博客",
		"path":     "/posts/go",
		"status":   "published",
		"markdown": "更新后的正文",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("update = %d", resp.StatusCode)
	}
	var redirect model.Redirect
	if err := e.db.Where("from_path = ?", "/notes/go").First(&redirect).Error; err != nil {
		t.Fatalf("redirect missing: %v", err)
	}
	if redirect.ToPath != "/posts/go" || redirect.Code != 301 {
		t.Errorf("redirect = %+v", redirect)
	}

	resp = e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind":     "post",
		"format":   "markdown",
		"title":    "冲突",
		"path":     "/posts/go",
		"status":   "draft",
		"markdown": "x",
	}))
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(body, "路径已被占用") {
		t.Fatalf("path conflict = %d", resp.StatusCode)
	}
}

func TestPublicContentRoutes(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	create := func(kind, title, path, status, markdown string) uint {
		resp := e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
			"kind": kind, "format": "markdown", "title": title,
			"path": path, "status": status, "markdown": markdown,
		}))
		readBody(t, resp)
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("create %s = %d", title, resp.StatusCode)
		}
		return idFromLocation(t, resp.Header.Get("Location"))
	}

	postID := create("post", "公开文章", "/notes/go", "published", "正文包含中文与<script>alert(1)</script>")
	create("post", "草稿文章", "/drafts/hidden", "draft", "草稿正文")
	create("page", "关于页面", "/about", "published", "关于正文")

	resp := e.request(t, http.MethodGet, "/notes/go", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "公开文章") || !strings.Contains(body, "正文包含中文") {
		t.Fatalf("single = %d", resp.StatusCode)
	}
	if strings.Contains(body, "<script>") {
		t.Error("public page contains an executable script")
	}

	resp = e.request(t, http.MethodGet, "/", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, "公开文章") || strings.Contains(body, "草稿文章") {
		t.Errorf("home listing leaked drafts or missed posts")
	}
	resp = e.request(t, http.MethodGet, "/page/1", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("page 1 = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodGet, "/drafts/hidden", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("draft visible = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodGet, "/about", nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "关于页面") || !strings.Contains(body, "关于正文") {
		t.Errorf("page route = %d", resp.StatusCode)
	}

	form := map[string]string{
		"kind": "post", "format": "markdown", "title": "公开文章",
		"path": "/posts/go", "status": "published", "markdown": "正文包含中文与<script>alert(1)</script>",
	}
	resp = e.request(t, http.MethodPost, fmt.Sprintf("/admin/contents/%d", postID), e.form(t, form))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("move = %d", resp.StatusCode)
	}
	resp = e.request(t, http.MethodGet, "/notes/go", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusMovedPermanently || resp.Header.Get("Location") != "/posts/go" {
		t.Errorf("redirect = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp = e.request(t, http.MethodGet, "/posts/go", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("new path = %d", resp.StatusCode)
	}
}

func TestDeleteContent(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	resp := e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind": "post", "format": "markdown", "title": "待删除",
		"path": "/delete-me", "status": "draft", "markdown": "x",
	}))
	readBody(t, resp)
	id := idFromLocation(t, resp.Header.Get("Location"))

	resp = e.request(t, http.MethodPost, fmt.Sprintf("/admin/contents/%d/delete", id), e.form(t, nil))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("delete = %d", resp.StatusCode)
	}
	resp = e.request(t, http.MethodGet, fmt.Sprintf("/admin/contents/%d/edit", id), nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("edit after delete = %d, want 404", resp.StatusCode)
	}
	var count int64
	if err := e.db.Model(&model.Content{}).Where("id = ?", id).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Error("content still visible after delete")
	}
}

func pngUpload(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 20, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 20; x++ {
			img.Set(x, y, color.RGBA{R: 30, G: 120, B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png: %v", err)
	}
	return buf.Bytes()
}

func (e *testEnv) upload(t *testing.T, data []byte, filename string, withCSRF bool) *http.Response {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("image", filename)
	if err != nil {
		t.Fatalf("multipart: %v", err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("multipart write: %v", err)
	}
	_ = writer.Close()

	req, err := http.NewRequest(http.MethodPost, e.ts.URL+"/admin/api/media", &body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if withCSRF {
		req.Header.Set("X-CSRF-Token", e.csrf(t))
	}
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	return resp
}

func TestMediaUploadAndServe(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	resp := e.upload(t, pngUpload(t), "pic.png", false)
	readBody(t, resp)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("upload without csrf = %d", resp.StatusCode)
	}

	resp = e.upload(t, pngUpload(t), "pic.png", true)
	var payload struct {
		Success int    `json:"success"`
		Error   string `json:"error"`
		File    struct {
			URL   string `json:"url"`
			Thumb string `json:"thumb"`
		} `json:"file"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("upload json: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || payload.Success != 1 || payload.File.URL == "" {
		t.Fatalf("upload = %d %+v", resp.StatusCode, payload)
	}

	resp = e.request(t, http.MethodGet, "/admin/media", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, payload.File.URL) || !strings.Contains(body, "复制地址") {
		t.Errorf("media library = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodGet, payload.File.URL, nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" || len(body) == 0 {
		t.Errorf("serve upload = %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("upload cache = %q", cc)
	}

	resp = e.upload(t, []byte("<svg onload=alert(1)>"), "x.svg", true)
	readBody(t, resp)
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("svg upload = %d, want 415", resp.StatusCode)
	}

	var count int64
	if err := e.db.Model(&model.Media{}).Count(&count).Error; err != nil || count != 1 {
		t.Errorf("media rows = %d (%v)", count, err)
	}
}

func TestUploadFormBodyRejectedWithoutHeader(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	// A multipart request with the token only in the body must not pass CSRF.
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("csrf_token", e.csrf(t))
	part, _ := writer.CreateFormFile("image", "a.png")
	_, _ = part.Write(pngUpload(t))
	_ = writer.Close()
	req, _ := http.NewRequest(http.MethodPost, e.ts.URL+"/admin/api/media", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	readBody(t, resp)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("body-only csrf = %d, want 403", resp.StatusCode)
	}
}

func TestContentTaxonomy(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	resp := e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind": "post", "format": "markdown", "title": "分类文章",
		"path": "/taxonomy", "status": "published", "summary": "摘要",
		"cover": "/uploads/cover.png", "category": "随笔", "tags": "Go, 笔记",
		"markdown": "## 小节\n\n正文带 **粗体** 和 [链接](https://example.com)。",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create = %d", resp.StatusCode)
	}
	id := idFromLocation(t, resp.Header.Get("Location"))

	var item model.Content
	if err := e.db.First(&item, id).Error; err != nil {
		t.Fatalf("read content: %v", err)
	}
	if item.Format != model.FormatMarkdown || item.CategoryID == nil || item.Cover != "/uploads/cover.png" {
		t.Errorf("content fields = %+v", item)
	}
	if !strings.Contains(item.HTML, "<h2") || !strings.Contains(item.Text, "正文带") {
		t.Errorf("derived fields = %q / %q", item.HTML, item.Text)
	}
	var tagCount int64
	if err := e.db.Model(&model.Tag{}).Count(&tagCount).Error; err != nil || tagCount != 2 {
		t.Errorf("tags = %d (%v)", tagCount, err)
	}
	if tags, err := e.contentTags(id); err != nil || len(tags) != 2 {
		t.Errorf("content tags = %v (%v)", tags, err)
	}

	resp = e.request(t, http.MethodGet, fmt.Sprintf("/admin/contents/%d/edit", id), nil)
	body := readBody(t, resp)
	if !strings.Contains(body, "随笔") || !strings.Contains(body, "Go, 笔记") || !strings.Contains(body, "Markdown") {
		t.Error("edit page missing taxonomy or markdown editor")
	}
	if strings.Contains(body, "块编辑") || strings.Contains(body, "转为") {
		t.Error("edit page still offers block editing")
	}
}

func TestDraftPreviewAndBulkActions(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	create := func(title, path string) uint {
		resp := e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
			"kind": "post", "format": "markdown", "title": title,
			"path": path, "status": "draft", "markdown": "预览正文",
		}))
		readBody(t, resp)
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("create %s = %d", title, resp.StatusCode)
		}
		return idFromLocation(t, resp.Header.Get("Location"))
	}
	first := create("草稿甲", "/draft/a")
	second := create("草稿乙", "/draft/b")

	resp := e.request(t, http.MethodGet, fmt.Sprintf("/admin/contents/%d/preview", first), nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "草稿甲") || !strings.Contains(body, "预览正文") {
		t.Fatalf("preview = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("X-Robots-Tag"); !strings.Contains(got, "noindex") {
		t.Errorf("preview robots = %q", got)
	}
	resp = e.request(t, http.MethodGet, "/draft/a", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("draft leaked publicly = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodPost, "/admin/contents/bulk", url.Values{
		"csrf_token": {e.csrf(t)},
		"action":     {"publish"},
		"ids":        {strconv.FormatUint(uint64(first), 10), strconv.FormatUint(uint64(second), 10)},
	})
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("bulk publish = %d", resp.StatusCode)
	}
	var published int64
	if err := e.db.Model(&model.Content{}).Where("status = ? AND published_at IS NOT NULL", model.StatusPublished).Count(&published).Error; err != nil || published != 2 {
		t.Errorf("published = %d (%v)", published, err)
	}

	resp = e.request(t, http.MethodPost, "/admin/contents/bulk", url.Values{
		"csrf_token": {e.csrf(t)},
		"action":     {"delete"},
		"ids":        {strconv.FormatUint(uint64(first), 10), strconv.FormatUint(uint64(second), 10)},
	})
	readBody(t, resp)
	var remaining int64
	if err := e.db.Model(&model.Content{}).Count(&remaining).Error; err != nil || remaining != 0 {
		t.Errorf("remaining = %d (%v)", remaining, err)
	}
}

func TestMenusAdminAndPublicNav(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	resp := e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind": "page", "format": "markdown", "title": "关于",
		"path": "/about", "status": "published", "markdown": "关于正文",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create page = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodPost, "/admin/categories", e.form(t, map[string]string{
		"name": "随笔", "slug": "notes",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create category = %d", resp.StatusCode)
	}

	menus := e.form(t, nil)
	menus.Add("primary_title", "首页")
	menus.Add("primary_url", "/")
	menus.Add("primary_depth", "0")
	menus.Add("primary_title", "关于")
	menus.Add("primary_url", "/about")
	menus.Add("primary_depth", "0")
	menus.Add("primary_title", "外部")
	menus.Add("primary_url", "https://example.com")
	menus.Add("primary_depth", "1")
	menus.Add("footer_title", "隐私")
	menus.Add("footer_url", "/privacy")
	menus.Add("footer_depth", "0")
	resp = e.request(t, http.MethodPost, "/admin/menus", menus)
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("save menus = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodGet, "/about", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `href="/about" class="active"`) {
		t.Errorf("about nav active state missing")
	}
	if !strings.Contains(body, "https://example.com") || !strings.Contains(body, `href="/privacy"`) {
		t.Errorf("custom menu links missing")
	}
	if !strings.Contains(body, `class="subnav"`) {
		t.Error("submenu markup missing")
	}

	resp = e.request(t, http.MethodGet, "/admin/menus", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, `name="primary_title" value="关于"`) || !strings.Contains(body, `name="footer_url" value="/privacy"`) {
		t.Error("menu editor did not load saved items")
	}
	if !strings.Contains(body, `name="primary_depth" value="1"`) {
		t.Error("menu editor lost the child depth")
	}
	if !strings.Contains(body, `data-title="关于" data-url="/about"`) {
		t.Error("quick add missing the published page")
	}
	if !strings.Contains(body, `data-title="随笔" data-url="/category/notes"`) {
		t.Error("quick add missing the category")
	}

	unsafe := e.form(t, nil)
	unsafe.Add("primary_title", "坏")
	unsafe.Add("primary_url", "javascript:alert(1)")
	unsafe.Add("primary_depth", "0")
	resp = e.request(t, http.MethodPost, "/admin/menus", unsafe)
	readBody(t, resp)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unsafe menu link = %d, want 400", resp.StatusCode)
	}

	partial := e.form(t, nil)
	partial.Add("primary_title", "只有标题")
	partial.Add("primary_url", "")
	partial.Add("primary_depth", "0")
	resp = e.request(t, http.MethodPost, "/admin/menus", partial)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, "同时填写标题和链接") {
		t.Errorf("partial menu row = %d", resp.StatusCode)
	}
}

func TestPublicSearchTaxonomyAndArchive(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	resp := e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind": "post", "format": "markdown", "title": "中文搜索文章",
		"path": "/searchable", "status": "published", "category": "笔记", "tags": "Go",
		"markdown": "正文里有独一无二的关键词：海风与灯塔。",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodGet, "/search?q="+url.QueryEscape("海风"), nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "中文搜索文章") {
		t.Errorf("search = %d", resp.StatusCode)
	}
	resp = e.request(t, http.MethodGet, "/search?q="+url.QueryEscape("不存在的词"), nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "没有找到") {
		t.Errorf("empty search = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodGet, "/category/"+url.PathEscape("笔记"), nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "中文搜索文章") || !strings.Contains(body, "分类：笔记") {
		t.Errorf("category = %d", resp.StatusCode)
	}
	resp = e.request(t, http.MethodGet, "/tag/go", nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "中文搜索文章") || !strings.Contains(body, "标签：Go") {
		t.Errorf("tag = %d", resp.StatusCode)
	}
	resp = e.request(t, http.MethodGet, "/archive", nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "中文搜索文章") {
		t.Errorf("archive = %d", resp.StatusCode)
	}
	resp = e.request(t, http.MethodGet, "/category/missing", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("missing category = %d", resp.StatusCode)
	}
}

func TestFeedSitemapRobotsAndSEO(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	create := func(kind, title, path, status string) {
		resp := e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
			"kind": kind, "format": "markdown", "title": title,
			"path": path, "status": status, "category": "笔记", "tags": "Go",
			"markdown": "正文",
		}))
		readBody(t, resp)
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("create %s = %d", title, resp.StatusCode)
		}
	}
	create("post", "订阅文章", "/feed-post", "published")
	create("post", "草稿不上订阅", "/feed-draft", "draft")
	create("page", "关于我们", "/about", "published")

	resp := e.request(t, http.MethodGet, "/feed.xml", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "xml") {
		t.Fatalf("feed = %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if !strings.Contains(body, "订阅文章") || strings.Contains(body, "草稿不上订阅") {
		t.Error("feed content does not match published posts")
	}
	var feed struct {
		Channel struct {
			Items []struct {
				Title string `xml:"title"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal([]byte(body), &feed); err != nil || len(feed.Channel.Items) != 1 {
		t.Errorf("feed xml = %d items (%v)", len(feed.Channel.Items), err)
	}

	resp = e.request(t, http.MethodGet, "/sitemap.xml", nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "/feed-post") ||
		!strings.Contains(body, "/about") || !strings.Contains(body, "/category/") {
		t.Errorf("sitemap = %d", resp.StatusCode)
	}
	if strings.Contains(body, "/feed-draft") {
		t.Error("sitemap leaked a draft")
	}

	resp = e.request(t, http.MethodGet, "/robots.txt", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, "Disallow: /admin/") || !strings.Contains(body, "Sitemap:") {
		t.Errorf("robots = %q", body)
	}

	resp = e.request(t, http.MethodGet, "/feed-post", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, "application/ld+json") || !strings.Contains(body, `rel="canonical"`) ||
		!strings.Contains(body, "og:title") {
		t.Error("article page missing SEO metadata")
	}
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "'nonce-") {
		t.Error("CSP has no script nonce")
	}

	resp = e.request(t, http.MethodGet, "/search?q=正文", nil)
	readBody(t, resp)
	if got := resp.Header.Get("X-Robots-Tag"); !strings.Contains(got, "noindex") {
		t.Errorf("search robots = %q", got)
	}
}

// contentTags returns tag IDs linked to a content row.
func (e *testEnv) contentTags(contentID uint) ([]uint, error) {
	var ids []uint
	err := e.db.Model(&model.ContentTag{}).Where("content_id = ?", contentID).Pluck("tag_id", &ids).Error
	return ids, err
}

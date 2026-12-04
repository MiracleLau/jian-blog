package web_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"myblog/internal/model"
)

func TestCoverRoute(t *testing.T) {
	e := newEnv(t, 5)

	resp := e.request(t, http.MethodGet, "/covers/0123456789abcdef", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "<svg") {
		t.Fatalf("cover = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "image/svg+xml") {
		t.Errorf("content-type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("cache-control = %q", cc)
	}

	resp = e.request(t, http.MethodGet, "/covers/not-a-seed", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("invalid seed = %d, want 404", resp.StatusCode)
	}
}

func TestMediaListAPI(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	item := model.Media{
		Path: "/uploads/pick.png", ThumbPath: "/uploads/pick-thumb.png",
		MIME: "image/png", OriginalName: "pick.png", Width: 800, Height: 600,
		CreatedAt: time.Now().UTC(),
	}
	if err := e.db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}

	resp := e.request(t, http.MethodGet, "/admin/api/media?per_page=10", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("media list = %d %s", resp.StatusCode, body)
	}
	var payload struct {
		Items      []struct{ Path, Thumb, Name string } `json:"items"`
		Page       int                                  `json:"page"`
		TotalPages int                                  `json:"totalPages"`
		Total      int64                                `json:"total"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("json: %v", err)
	}
	if payload.Total != 1 || len(payload.Items) != 1 || payload.Items[0].Path != item.Path {
		t.Fatalf("payload = %+v", payload)
	}
	if payload.Page != 1 || payload.TotalPages != 1 {
		t.Fatalf("pagination = %+v", payload)
	}
}

func TestEditorCoverPickerMarkup(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	resp := e.request(t, http.MethodGet, "/admin/contents/new?kind=post", nil)
	body := readBody(t, resp)
	for _, want := range []string{`id="cover-pick"`, `id="cover-dialog"`, `id="cover-grid"`} {
		if !strings.Contains(body, want) {
			t.Errorf("editor missing %s", want)
		}
	}
}

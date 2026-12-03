package web_test

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"myblog/internal/content"
	"myblog/internal/model"

	"gorm.io/gorm"
)

// TestPublicPerformance seeds 1,000 posts and checks the public hot paths
// stay under the P3 budget on a normal local machine.
func TestPublicPerformance(t *testing.T) {
	if testing.Short() {
		t.Skip("performance seed is skipped in -short mode")
	}
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	store := content.New(e.db)
	for i := 0; i < 1000; i++ {
		_, err := store.Create(t.Context(), content.Input{
			Kind: model.KindPost, Title: fmt.Sprintf("性能文章 %04d", i),
			Path: fmt.Sprintf("/perf/%04d", i), Format: model.FormatMarkdown,
			Markdown: "正文内容 " + fmt.Sprint(i), Summary: "摘要 " + fmt.Sprint(i),
			Status: model.StatusPublished, AuthorID: 1,
		})
		if err != nil {
			t.Fatalf("seed %d: %v", i, err)
		}
	}

	var queries int64
	count := func(*gorm.DB) { atomic.AddInt64(&queries, 1) }
	e.db.Callback().Query().After("gorm:query").Register("perf:count", count)
	e.db.Callback().Row().After("gorm:row").Register("perf:count", count)

	cases := []struct {
		path  string
		limit int64
	}{
		{"/", 10},
		{"/perf/0500", 10},
		{"/search?q=性能", 10},
		{"/archive", 10},
	}
	for _, tc := range cases {
		// Warm up caches and template parse.
		resp := e.request(t, http.MethodGet, tc.path, nil)
		readBody(t, resp)
		var worst time.Duration
		for i := 0; i < 10; i++ {
			atomic.StoreInt64(&queries, 0)
			start := time.Now()
			resp := e.request(t, http.MethodGet, tc.path, nil)
			readBody(t, resp)
			elapsed := time.Since(start)
			if elapsed > worst {
				worst = elapsed
			}
			if got := atomic.LoadInt64(&queries); got > tc.limit {
				t.Errorf("%s issued %d queries, want <= %d", tc.path, got, tc.limit)
			}
		}
		t.Logf("%s p95-ish max = %s", tc.path, worst)
		if worst > 200*time.Millisecond {
			t.Errorf("%s max latency = %s, want < 200ms", tc.path, worst)
		}
	}
}

package render_test

import (
	"encoding/json"
	"strings"
	"testing"

	"myblog/internal/render"
)

func tocItems(t *testing.T, raw string) []render.TOCItem {
	t.Helper()
	var items []render.TOCItem
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		t.Fatalf("toc json: %v (raw=%q)", err, raw)
	}
	return items
}

func TestPlainText(t *testing.T) {
	got := render.PlainText(`<h2>标题</h2><p>正文 &amp; 说明</p><script>alert(1)</script>`)
	if got != "标题正文 & 说明" {
		t.Fatalf("plain text = %q", got)
	}
}

func TestMarkdownRenderingAndSanitizing(t *testing.T) {
	source := "# 标题\n\n" +
		"## 小节\n\n" +
		"中文正文，包含 `code`。\n\n" +
		"| 列 | 值 |\n| --- | --- |\n| a | b |\n\n" +
		"```go\nfunc main() {}\n```\n\n" +
		"[坏链接](javascript:alert(1))\n\n" +
		"<script>alert(1)</script>\n\n" +
		"<img src=x onerror=alert(1)>\n"

	got, err := render.Markdown(source)
	if err != nil {
		t.Fatalf("markdown: %v", err)
	}
	for _, want := range []string{"<h1", "<h2", "<table", "<pre", "中文正文"} {
		if !strings.Contains(got.HTML, want) {
			t.Errorf("HTML missing %q", want)
		}
	}
	for _, bad := range []string{"<script", "onerror", "javascript:"} {
		if strings.Contains(strings.ToLower(got.HTML), bad) {
			t.Errorf("HTML contains %q: %s", bad, got.HTML)
		}
	}
	if strings.Contains(got.HTML, "<html") || strings.Contains(got.HTML, "<style") {
		t.Error("markdown HTML is a standalone document")
	}
	if !strings.Contains(got.HTML, `class="kd"`) {
		t.Error("markdown code block is not highlighted")
	}
	if !strings.Contains(got.Text, "中文正文") {
		t.Errorf("text missing body: %q", got.Text)
	}
	items := tocItems(t, got.TOCJSON)
	if len(items) != 1 || items[0].Level != 2 || items[0].Text != "小节" || items[0].ID == "" {
		t.Errorf("toc = %+v", items)
	}
}

func TestEmptyInput(t *testing.T) {
	md, err := render.Markdown("")
	if err != nil || md.HTML != "" || strings.TrimSpace(md.TOCJSON) != "[]" {
		t.Errorf("empty markdown = %+v, %v", md, err)
	}
}

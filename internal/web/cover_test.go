package web

import (
	"strings"
	"testing"

	"myblog/internal/model"
)

func TestCoverForPrefersExplicit(t *testing.T) {
	item := &model.Content{
		Path:  "/post",
		Cover: "/uploads/manual.png",
		HTML:  `<p><img src="/uploads/body.png"></p>`,
	}
	if got := coverFor(item); got != "/uploads/manual.png" {
		t.Fatalf("cover = %q", got)
	}
}

func TestCoverForUsesFirstBodyImage(t *testing.T) {
	item := &model.Content{
		Path: "/post",
		HTML: `<p>前文</p><img data-src="/lazy.png"><img src='https://example.com/a.png?x=1&amp;y=2'>`,
	}
	if got := coverFor(item); got != "https://example.com/a.png?x=1&y=2" {
		t.Fatalf("cover = %q", got)
	}
}

func TestCoverForSkipsUnsafeBodyImage(t *testing.T) {
	item := &model.Content{
		Path: "/post",
		HTML: `<img src="data:image/png;base64,AAAA"><img src="/uploads/ok.png">`,
	}
	if got := coverFor(item); got != "/uploads/ok.png" {
		t.Fatalf("cover = %q", got)
	}
}

func TestCoverForGeneratesStablePath(t *testing.T) {
	first := coverFor(&model.Content{Path: "/first"})
	second := coverFor(&model.Content{Path: "/first"})
	other := coverFor(&model.Content{Path: "/second"})
	if first != second {
		t.Fatalf("generated cover not stable: %q != %q", first, second)
	}
	if first == other {
		t.Fatal("different paths got the same generated cover")
	}
	if !strings.HasPrefix(first, "/covers/") || len(first) != len("/covers/")+16 {
		t.Fatalf("generated cover path = %q", first)
	}
}

func TestCoverSVG(t *testing.T) {
	body := string(coverSVG("0123456789abcdef"))
	if !strings.Contains(body, "<svg") || !strings.Contains(body, "hsl(") {
		t.Fatalf("unexpected svg: %q", body)
	}
}

package web

import (
	"html/template"
	"testing"

	"myblog/internal/theme"
)

func TestResolveTemplateHierarchy(t *testing.T) {
	tmpl := template.New("t")
	for _, name := range []string{"index", "single", "category-x"} {
		if _, err := tmpl.New("templates/" + name + ".html").Parse(name); err != nil {
			t.Fatal(err)
		}
	}
	th := &theme.Theme{Templates: tmpl}

	cases := []struct {
		candidates []string
		want       string
	}{
		{[]string{"single-slug", "single", "index"}, "single"},
		{[]string{"category-x", "category", "archive", "index"}, "category-x"},
		{[]string{"category-y", "category", "archive", "index"}, "index"},
		{[]string{"page", "single", "index"}, "single"},
		{[]string{"missing", "index"}, "index"},
		{[]string{"missing"}, ""},
	}
	for _, tc := range cases {
		if got := resolveTemplate(th, tc.candidates); got != tc.want {
			t.Errorf("resolve %v = %q, want %q", tc.candidates, got, tc.want)
		}
	}
}

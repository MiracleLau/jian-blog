// Package render turns Markdown text into stored HTML, plain text and a table
// of contents. All HTML is sanitized here.
package render

import (
	"bytes"
	"encoding/json"
	"html"
	"regexp"
	"strings"

	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

type Derived struct {
	HTML     string
	Markdown string
	Text     string
	TOCJSON  string
	Warnings []string
}

type TOCItem struct {
	Level int    `json:"level"`
	ID    string `json:"id"`
	Text  string `json:"text"`
}

var mdEngine = goldmark.New(
	goldmark.WithExtensions(
		extension.GFM,
		highlighting.NewHighlighting(
			highlighting.WithStyle("github"),
			highlighting.WithFormatOptions(chromahtml.WithClasses(true)),
		),
	),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
)

var sanitizer = newSanitizer()

func newSanitizer() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowRelativeURLs(true)
	p.AllowTables()
	p.AllowAttrs("id").Matching(regexp.MustCompile(`^[\p{L}\p{N}_-]+$`)).
		OnElements("h2", "h3", "h4", "h5", "h6")
	p.AllowAttrs("class").OnElements("pre", "code", "span", "div", "table", "th", "td")
	return p
}

var plainTextPolicy = bluemonday.StrictPolicy()

// PlainText returns the visible text of an HTML fragment. It is used for search
// and excerpts only; the fragment itself is stored and rendered unchanged.
func PlainText(source string) string {
	return strings.TrimSpace(html.UnescapeString(plainTextPolicy.Sanitize(source)))
}

// Markdown renders and sanitizes a Markdown document.
func Markdown(source string) (Derived, error) {
	raw := []byte(source)
	doc := mdEngine.Parser().Parse(text.NewReader(raw))
	var buf bytes.Buffer
	if err := mdEngine.Renderer().Render(&buf, raw, doc); err != nil {
		return Derived{}, err
	}
	return Derived{
		HTML:     sanitizer.Sanitize(buf.String()),
		Markdown: source,
		Text:     extractText(raw, doc),
		TOCJSON:  tocJSON(raw, doc),
	}, nil
}

func extractText(source []byte, doc ast.Node) string {
	var b strings.Builder
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			switch n.(type) {
			case *ast.Paragraph, *ast.Heading, *ast.ListItem, *ast.Blockquote,
				*ast.FencedCodeBlock, *ast.CodeBlock, *ast.HTMLBlock:
				b.WriteByte('\n')
			}
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Text:
			b.Write(node.Segment.Value(source))
			if node.SoftLineBreak() || node.HardLineBreak() {
				b.WriteByte('\n')
			}
		case *ast.String:
			b.Write(node.Value)
		case *ast.FencedCodeBlock:
			b.Write(node.Text(source))
			b.WriteByte('\n')
		case *ast.CodeBlock:
			b.Write(node.Text(source))
			b.WriteByte('\n')
		}
		return ast.WalkContinue, nil
	})
	return strings.Join(strings.Fields(b.String()), " ")
}

func tocJSON(source []byte, doc ast.Node) string {
	items := make([]TOCItem, 0, 8)
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		heading, ok := n.(*ast.Heading)
		if !ok || !entering || heading.Level < 2 || heading.Level > 4 {
			return ast.WalkContinue, nil
		}
		id, _ := heading.AttributeString("id")
		idText := ""
		switch v := id.(type) {
		case []byte:
			idText = string(v)
		case string:
			idText = v
		}
		title := strings.TrimSpace(string(heading.Text(source)))
		if idText == "" || title == "" {
			return ast.WalkContinue, nil
		}
		items = append(items, TOCItem{Level: heading.Level, ID: idText, Text: title})
		return ast.WalkContinue, nil
	})
	return marshalTOC(items)
}

func marshalTOC(items []TOCItem) string {
	if items == nil {
		items = []TOCItem{}
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(b)
}

var tagPattern = regexp.MustCompile(`(?s)<[^>]*>`)

// inline sanitizes Editor.js inline HTML and keeps its allowed formatting.
func inline(raw string) string {
	return strings.TrimSpace(sanitizer.Sanitize(raw))
}

// plainText strips tags from Editor.js inline HTML for search and Markdown.
func plainText(raw string) string {
	return strings.TrimSpace(html.UnescapeString(tagPattern.ReplaceAllString(raw, "")))
}

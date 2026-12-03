package web

import (
	"encoding/xml"
	"net/http"
	"strings"
	"time"

	contentstore "myblog/internal/content"
	"myblog/internal/model"
)

type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title         string    `xml:"title"`
	Link          string    `xml:"link"`
	Description   string    `xml:"description"`
	Language      string    `xml:"language"`
	LastBuildDate string    `xml:"lastBuildDate"`
	Items         []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string  `xml:"title"`
	Link        string  `xml:"link"`
	GUID        rssGUID `xml:"guid"`
	Description string  `xml:"description"`
	PubDate     string  `xml:"pubDate"`
}

type rssGUID struct {
	IsPermaLink string `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

func (s *Server) handleFeed(w http.ResponseWriter, r *http.Request) {
	result, err := s.content.List(r.Context(), contentstore.ListFilter{
		Kind:          model.KindPost,
		PublishedOnly: true,
		Page:          1,
		PerPage:       50,
	})
	if err != nil {
		s.log.Error("feed content", "error", err)
		http.Error(w, "feed unavailable", http.StatusInternalServerError)
		return
	}
	feed := rssFeed{Version: "2.0"}
	feed.Channel = rssChannel{
		Title:         s.siteTitle(r),
		Link:          s.cfg.BaseURL + "/",
		Description:   "最近发布的文章",
		Language:      "zh-CN",
		LastBuildDate: time.Now().UTC().Format(time.RFC1123Z),
	}
	for i := range result.Items {
		item := &result.Items[i]
		description := item.Summary
		if strings.TrimSpace(description) == "" {
			description = excerpt(item.Text, 160)
		}
		published := item.CreatedAt
		if item.PublishedAt != nil {
			published = *item.PublishedAt
		}
		link := s.cfg.BaseURL + item.Path
		feed.Channel.Items = append(feed.Channel.Items, rssItem{
			Title:       item.Title,
			Link:        link,
			GUID:        rssGUID{IsPermaLink: "true", Value: link},
			Description: description,
			PubDate:     published.UTC().Format(time.RFC1123Z),
		})
	}
	writeXML(w, feed)
}

type sitemapURLSet struct {
	XMLName xml.Name     `xml:"urlset"`
	Xmlns   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

func (s *Server) handleSitemap(w http.ResponseWriter, r *http.Request) {
	set := sitemapURLSet{Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	entries := []sitemapURL{
		{Loc: s.cfg.BaseURL + "/"},
		{Loc: s.cfg.BaseURL + "/archive"},
	}
	for _, kind := range []string{model.KindPost, model.KindPage} {
		result, err := s.content.List(r.Context(), contentstore.ListFilter{
			Kind:          kind,
			PublishedOnly: true,
			Page:          1,
			PerPage:       100,
		})
		if err != nil {
			s.log.Error("sitemap content", "error", err)
			http.Error(w, "sitemap unavailable", http.StatusInternalServerError)
			return
		}
		for _, item := range result.Items {
			entries = append(entries, sitemapURL{
				Loc:     s.cfg.BaseURL + item.Path,
				LastMod: item.UpdatedAt.UTC().Format("2006-01-02"),
			})
		}
	}
	var categories []model.Category
	if err := s.db.WithContext(r.Context()).Find(&categories).Error; err == nil {
		for _, category := range categories {
			entries = append(entries, sitemapURL{Loc: s.cfg.BaseURL + "/category/" + category.Slug})
		}
	}
	var tags []model.Tag
	if err := s.db.WithContext(r.Context()).Find(&tags).Error; err == nil {
		for _, tag := range tags {
			entries = append(entries, sitemapURL{Loc: s.cfg.BaseURL + "/tag/" + tag.Slug})
		}
	}
	set.URLs = entries
	writeXML(w, set)
}

func (s *Server) handleRobots(w http.ResponseWriter, r *http.Request) {
	body := "User-agent: *\n" +
		"Disallow: /admin/\n" +
		"Disallow: /preview/\n" +
		"Disallow: /search\n" +
		"Sitemap: " + s.cfg.BaseURL + "/sitemap.xml\n"
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(body))
}

func writeXML(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write([]byte(xml.Header))
	encoder := xml.NewEncoder(w)
	encoder.Indent("", "  ")
	_ = encoder.Encode(value)
}

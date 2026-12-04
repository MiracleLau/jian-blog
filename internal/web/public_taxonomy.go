package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	contentstore "myblog/internal/content"
	"myblog/internal/model"
	"myblog/internal/version"
)

const publicPerPage = 10

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	pageNo := publicPage(r)
	result, err := s.content.List(r.Context(), contentstore.ListFilter{
		Kind:          model.KindPost,
		Query:         query,
		PublishedOnly: true,
		Page:          pageNo,
		PerPage:       publicPerPage,
	})
	if err != nil {
		s.log.Error("search content", "error", err)
		s.renderError(w, http.StatusInternalServerError, "搜索失败")
		return
	}
	totalPages := totalPages(result)
	title := "搜索"
	if query != "" {
		title = "搜索：" + query
	}
	data := s.publicListData(r, result, totalPages, title)
	data.Canonical = s.cfg.BaseURL + "/search"
	if query != "" {
		data.Canonical += "?q=" + url.QueryEscape(query)
	}
	data.PrevURL = searchPageURL(query, result.Page-1)
	data.NextURL = searchPageURL(query, result.Page+1)
	if result.Page <= 1 {
		data.PrevURL = ""
	}
	if result.Page >= totalPages {
		data.NextURL = ""
	}
	s.renderThemeCandidates(w, r, []string{"search", "index"}, data)
}

func searchPageURL(query string, page int) string {
	if page < 1 {
		return ""
	}
	values := url.Values{}
	if query != "" {
		values.Set("q", query)
	}
	if page > 1 {
		values.Set("page", strconv.Itoa(page))
	}
	if len(values) == 0 {
		return "/search"
	}
	return "/search?" + values.Encode()
}

func (s *Server) handleArchive(w http.ResponseWriter, r *http.Request) {
	pageNo := publicPage(r)
	result, err := s.content.List(r.Context(), contentstore.ListFilter{
		Kind:          model.KindPost,
		PublishedOnly: true,
		Page:          pageNo,
		PerPage:       publicPerPage,
	})
	if err != nil {
		s.log.Error("archive content", "error", err)
		s.renderError(w, http.StatusInternalServerError, "无法读取归档")
		return
	}
	total := totalPages(result)
	data := s.publicListData(r, result, total, "归档")
	data.Canonical = s.cfg.BaseURL + "/archive"
	data.PrevURL = pagePathURL("/archive", result.Page-1)
	data.NextURL = pagePathURL("/archive", result.Page+1)
	if result.Page <= 1 {
		data.PrevURL = ""
	}
	if result.Page >= total {
		data.NextURL = ""
	}
	s.renderThemeCandidates(w, r, []string{"archive", "index"}, data)
}

func pagePathURL(base string, page int) string {
	if page < 1 {
		return ""
	}
	if page == 1 {
		return base
	}
	return base + "?page=" + strconv.Itoa(page)
}

func (s *Server) handleCategory(w http.ResponseWriter, r *http.Request) {
	s.renderTaxonomy(w, r, "category")
}

func (s *Server) handleTag(w http.ResponseWriter, r *http.Request) {
	s.renderTaxonomy(w, r, "tag")
}

func (s *Server) renderTaxonomy(w http.ResponseWriter, r *http.Request, kind string) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	pageNo := publicPage(r)
	filter := contentstore.ListFilter{
		Kind:          model.KindPost,
		PublishedOnly: true,
		Page:          pageNo,
		PerPage:       publicPerPage,
	}
	var name string
	if kind == "category" {
		category, err := s.content.CategoryBySlug(r.Context(), slug)
		if err != nil {
			s.handleNotFound(w, r)
			return
		}
		ids, err := s.content.CategoryDescendants(r.Context(), category.ID)
		if err != nil {
			s.log.Error("category descendants", "error", err)
			s.renderError(w, http.StatusInternalServerError, "无法读取分类")
			return
		}
		filter.CategoryIDs = ids
		name = category.Name
	} else {
		tag, err := s.content.TagBySlug(r.Context(), slug)
		if err != nil {
			s.handleNotFound(w, r)
			return
		}
		filter.TagID = &tag.ID
		name = tag.Name
	}

	result, err := s.content.List(r.Context(), filter)
	if err != nil {
		s.log.Error("taxonomy content", "error", err)
		s.renderError(w, http.StatusInternalServerError, "无法读取内容")
		return
	}
	total := totalPages(result)
	label := "分类："
	candidates := []string{"category-" + slug, "category", "taxonomy", "archive", "index"}
	if kind == "tag" {
		label = "标签："
		candidates = []string{"tag-" + slug, "tag", "taxonomy", "archive", "index"}
	}
	data := s.publicListData(r, result, total, label+name)
	data.Canonical = s.cfg.BaseURL + r.URL.Path
	data.PrevURL = pagePathURL(r.URL.Path, result.Page-1)
	data.NextURL = pagePathURL(r.URL.Path, result.Page+1)
	if result.Page <= 1 {
		data.PrevURL = ""
	}
	if result.Page >= total {
		data.NextURL = ""
	}
	s.renderThemeCandidates(w, r, candidates, data)
}

func (s *Server) publicListData(r *http.Request, result contentstore.ListResult, totalPages int, title string) publicData {
	data := publicData{
		SiteTitle:   s.siteTitle(r),
		Title:       title,
		Description: s.siteDescription(r),
		Year:       time.Now().Year(),
		Version:    version.Version,
		Page:       result.Page,
		TotalPages: totalPages,
		Posts:      make([]themePost, 0, len(result.Items)),
		Query:      strings.TrimSpace(r.URL.Query().Get("q")),
	}
	for i := range result.Items {
		data.Posts = append(data.Posts, s.themePost(&result.Items[i]))
	}
	return data
}

func totalPages(result contentstore.ListResult) int {
	total := int((result.Total + int64(result.PerPage) - 1) / int64(result.PerPage))
	if total < 1 {
		total = 1
	}
	return total
}

func publicPage(r *http.Request) int {
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 1 {
		return 1
	}
	return page
}

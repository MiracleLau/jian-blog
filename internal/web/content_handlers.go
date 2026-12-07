package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"myblog/internal/auth"
	contentstore "myblog/internal/content"
	"myblog/internal/model"
	"myblog/internal/render"
)

type contentsPage struct {
	adminPage
	Items      []model.Content
	Total      int64
	TotalAll   int64
	Published  int64
	Drafts     int64
	Page       int
	TotalPages int
	Query      string
	Status     string
	Kind       string
	PrevURL    string
	NextURL    string
}

type editorPage struct {
	adminPage
	ID              uint
	IsNew           bool
	Kind            string
	ActionURL       string
	DeleteURL       string
	ContentTitle    string
	ContentPath     string
	Summary         string
	Cover           string
	CategoryName    string
	CategoryID      uint
	Categories      []categoryOption
	TagNames        string
	Status          string
	PublishValue    string
	Visibility      string
	HasPassword     bool
	Format          string
	Markdown        string
	Pinned          bool
	Templates       []templateOption
	Template        string
	Version         int64
	AutosaveURL     string
	Revisions       []model.Revision
	PreviewURL      string
	TemplateMissing bool
}

type templateOption struct {
	Key         string
	Name        string
	Description string
}

type contentForm struct {
	Kind         string
	ContentTitle string
	ContentPath  string
	Summary      string
	Cover        string
	CategoryName string
	CategoryID   uint
	TagNames     string
	Status       string
	PublishValue string
	Visibility   string
	Password     string
	Format       string
	Markdown     string
	Pinned       bool
	Template     string
	Version      int64
	PublishedAt  *time.Time
}

func contentActive(kind string) string {
	if kind == model.KindPage {
		return "pages"
	}
	return "contents"
}

func (s *Server) handleContents(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if kind != model.KindPage {
		kind = model.KindPost
	}
	status := r.URL.Query().Get("status")
	switch status {
	case model.StatusDraft, model.StatusPublished, model.StatusScheduled:
	default:
		status = ""
	}
	pageNo := atoiDefault(r.URL.Query().Get("page"), 1)

	result, err := s.content.List(r.Context(), contentstore.ListFilter{
		Kind:        kind,
		Status:      status,
		Query:       strings.TrimSpace(r.URL.Query().Get("q")),
		PinnedFirst: true,
		Page:        pageNo,
		PerPage:     20,
	})
	if err != nil {
		s.log.Error("list contents", "error", err)
		http.Error(w, "无法读取内容列表", http.StatusInternalServerError)
		return
	}

	totalPages := int((result.Total + int64(result.PerPage) - 1) / int64(result.PerPage))
	if totalPages < 1 {
		totalPages = 1
	}
	page := contentsPage{
		adminPage:  s.adminPage(r, kindText(kind), contentActive(kind)),
		Items:      result.Items,
		Total:      result.Total,
		Page:       result.Page,
		TotalPages: totalPages,
		Query:      strings.TrimSpace(r.URL.Query().Get("q")),
		Status:     status,
		Kind:       kind,
	}
	count := func(filterStatus string) int64 {
		counted, countErr := s.content.List(r.Context(), contentstore.ListFilter{
			Kind: kind, Status: filterStatus, Page: 1, PerPage: 1,
		})
		if countErr != nil {
			s.log.Error("count contents", "error", countErr, "status", filterStatus)
			return 0
		}
		return counted.Total
	}
	page.TotalAll = count("")
	page.Published = count(model.StatusPublished)
	page.Drafts = count(model.StatusDraft)
	page.Notice = strings.TrimSpace(r.URL.Query().Get("notice"))
	if result.Page > 1 {
		page.PrevURL = contentsURL(kind, status, page.Query, result.Page-1)
	}
	if result.Page < totalPages {
		page.NextURL = contentsURL(kind, status, page.Query, result.Page+1)
	}
	s.admin.render(w, http.StatusOK, "contents", page)
}

func contentsURL(kind, status, query string, page int) string {
	values := url.Values{}
	if kind != "" {
		values.Set("kind", kind)
	}
	if status != "" {
		values.Set("status", status)
	}
	if query != "" {
		values.Set("q", query)
	}
	if page > 1 {
		values.Set("page", strconv.Itoa(page))
	}
	if len(values) == 0 {
		return "/admin/contents"
	}
	return "/admin/contents?" + values.Encode()
}

func (s *Server) handleContentNew(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if kind != model.KindPage {
		kind = model.KindPost
	}
	format := r.URL.Query().Get("format")
	if kind != model.KindPage || format != model.FormatHTML {
		format = model.FormatMarkdown
	}
	page := editorPage{
		adminPage:  s.adminPage(r, "新建"+kindText(kind), contentActive(kind)),
		IsNew:      true,
		Kind:       kind,
		Format:     format,
		Status:     model.StatusDraft,
		ActionURL:  "/admin/contents",
		Categories: s.editorCategories(r.Context(), nil),
		Templates:  s.pageTemplateOptions(),
	}
	s.admin.render(w, http.StatusOK, "editor", page)
}

func (s *Server) handleContentCreate(w http.ResponseWriter, r *http.Request) {
	user, _, ok := auth.FromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	form, parseErr := s.parseContentForm(r)
	page := s.editorPageFromForm(r, form, true, "/admin/contents", "")

	if parseErr != nil {
		page.Error = parseErr.Error()
		s.admin.render(w, http.StatusBadRequest, "editor", page)
		return
	}
	in, warnings, err := s.deriveInput(r.Context(), form, user.ID, nil)
	for _, warning := range warnings {
		s.log.Warn("render content", "warning", warning)
	}
	if err != nil {
		page.Error = renderErrorMessage(err)
		s.admin.render(w, http.StatusBadRequest, "editor", page)
		return
	}
	item, err := s.content.Create(r.Context(), in)
	if err != nil {
		status, message := contentErrorMessage(err)
		if status >= 500 {
			s.log.Error("create content", "error", err)
		}
		page.Error = message
		s.admin.render(w, status, "editor", page)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/contents/%d/edit?notice=%s", item.ID,
		url.QueryEscape("已保存。")), http.StatusSeeOther)
}

func (s *Server) handleContentEdit(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		s.admin.render(w, http.StatusNotFound, "notfound", s.adminPage(r, "页面不存在", "notfound"))
		return
	}
	item, err := s.content.Get(r.Context(), id)
	if err != nil {
		s.admin.render(w, http.StatusNotFound, "notfound", s.adminPage(r, "内容不存在", "notfound"))
		return
	}
	page := s.editorPageFromContent(r, item)
	page.Notice = strings.TrimSpace(r.URL.Query().Get("notice"))
	s.admin.render(w, http.StatusOK, "editor", page)
}

func (s *Server) handleContentUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		s.admin.render(w, http.StatusNotFound, "notfound", s.adminPage(r, "页面不存在", "notfound"))
		return
	}
	existing, err := s.content.Get(r.Context(), id)
	if err != nil {
		s.admin.render(w, http.StatusNotFound, "notfound", s.adminPage(r, "内容不存在", "notfound"))
		return
	}
	form, parseErr := s.parseContentForm(r)
	form.Kind = existing.Kind
	action := fmt.Sprintf("/admin/contents/%d", id)
	page := s.editorPageFromForm(r, form, false, action, fmt.Sprintf("/admin/contents/%d/delete", id))

	if parseErr != nil {
		page.Error = parseErr.Error()
		s.admin.render(w, http.StatusBadRequest, "editor", page)
		return
	}
	in, warnings, err := s.deriveInput(r.Context(), form, existing.AuthorID, existing)
	for _, warning := range warnings {
		s.log.Warn("render content", "warning", warning)
	}
	if err != nil {
		page.Error = renderErrorMessage(err)
		s.admin.render(w, http.StatusBadRequest, "editor", page)
		return
	}
	item, err := s.content.Update(r.Context(), id, in)
	if err != nil {
		status, message := contentErrorMessage(err)
		if status >= 500 {
			s.log.Error("update content", "error", err)
		}
		page.Error = message
		s.admin.render(w, status, "editor", page)
		return
	}
	if err := s.content.SaveRevision(r.Context(), model.Revision{
		ContentID: existing.ID, Title: existing.Title, Format: existing.Format,
		Markdown: existing.Markdown, HTML: existing.HTML, Note: "保存前快照",
	}, 20); err != nil {
		s.log.Error("snapshot before update", "error", err, "id", id)
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/contents/%d/edit?notice=%s", item.ID,
		url.QueryEscape("已保存。")), http.StatusSeeOther)
}

func (s *Server) handleContentPreview(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	item, err := s.content.Get(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	s.renderContent(w, r, item, true)
}

func (s *Server) handleRevisionRestore(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	revisionID, err := strconv.ParseUint(r.PathValue("revision"), 10, 64)
	if err != nil || revisionID == 0 {
		http.NotFound(w, r)
		return
	}
	item, err := s.content.Get(r.Context(), id)
	if err != nil {
		s.admin.render(w, http.StatusNotFound, "notfound", s.adminPage(r, "内容不存在", "notfound"))
		return
	}
	rev, err := s.content.Revision(r.Context(), id, uint(revisionID))
	if err != nil {
		s.admin.render(w, http.StatusNotFound, "notfound", s.adminPage(r, "版本不存在", "notfound"))
		return
	}
	format := rev.Format
	if format == "" {
		format = model.FormatMarkdown
	}
	in := contentstore.Input{
		Kind: item.Kind, Title: rev.Title, Path: item.Path, Format: format,
		Markdown: rev.Markdown, Summary: item.Summary,
		Cover: item.Cover, Status: item.Status, PublishedAt: item.PublishedAt,
		Pinned: item.Pinned, Template: item.Template, MetaJSON: item.MetaJSON,
		Visibility: item.Visibility, PasswordHash: item.PasswordHash,
		AuthorID: item.AuthorID, Version: atoi64(r.FormValue("version")),
	}
	page := s.editorPageFromContent(r, item)
	switch format {
	case model.FormatHTML:
		in.HTML = rev.Markdown
		in.Text = render.PlainText(rev.Markdown)
	case model.FormatMarkdown:
		derived, renderErr := render.Markdown(rev.Markdown)
		if renderErr != nil {
			page.Error = renderErrorMessage(renderErr)
			s.admin.render(w, http.StatusBadRequest, "editor", page)
			return
		}
		in.HTML, in.Text, in.TOCJSON = derived.HTML, derived.Text, derived.TOCJSON
	}
	if err := s.content.SaveRevision(r.Context(), model.Revision{
		ContentID: item.ID, Title: item.Title, Format: item.Format,
		Markdown: item.Markdown, HTML: item.HTML,
		Note: "恢复前快照",
	}, 20); err != nil {
		s.log.Error("snapshot before restore", "error", err, "id", id)
	}
	if _, err := s.content.Update(r.Context(), id, in); err != nil {
		status, message := contentErrorMessage(err)
		page.Error = message
		s.admin.render(w, status, "editor", page)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/contents/%d/edit?notice=%s", id,
		url.QueryEscape("已恢复所选版本。")), http.StatusSeeOther)
}

func (s *Server) handleContentsBulk(w http.ResponseWriter, r *http.Request) {
	kind := r.FormValue("kind")
	if kind != model.KindPage {
		kind = model.KindPost
	}
	ids := make([]uint, 0, 20)
	for _, raw := range r.Form["ids"] {
		value, err := strconv.ParseUint(raw, 10, 64)
		if err == nil && value > 0 {
			ids = append(ids, uint(value))
		}
	}
	if len(ids) == 0 {
		http.Redirect(w, r, "/admin/contents?notice="+url.QueryEscape("没有选择内容。"), http.StatusSeeOther)
		return
	}
	action := r.FormValue("action")
	switch action {
	case "publish", "draft":
		status := model.StatusDraft
		if action == "publish" {
			status = model.StatusPublished
			now := time.Now().UTC()
			if err := s.db.WithContext(r.Context()).Model(&model.Content{}).
				Where("id IN ?", ids).Where("published_at IS NULL").
				Update("published_at", now).Error; err != nil {
				s.log.Error("bulk publish", "error", err)
				http.Error(w, "批量操作失败", http.StatusInternalServerError)
				return
			}
		}
		if err := s.db.WithContext(r.Context()).Model(&model.Content{}).
			Where("id IN ?", ids).
			Updates(map[string]any{"status": status, "updated_at": time.Now().UTC()}).Error; err != nil {
			s.log.Error("bulk status", "error", err)
			http.Error(w, "批量操作失败", http.StatusInternalServerError)
			return
		}
	case "delete":
		for _, id := range ids {
			if err := s.content.Delete(r.Context(), id); err != nil && !errors.Is(err, contentstore.ErrNotFound) {
				s.log.Error("bulk delete", "error", err, "id", id)
				http.Error(w, "批量删除失败", http.StatusInternalServerError)
				return
			}
		}
	default:
		http.Error(w, "未知的批量操作", http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, contentsURL(kind, "", "", 1)+"&notice="+url.QueryEscape("已处理 "+strconv.Itoa(len(ids))+" 条内容。"), http.StatusSeeOther)
}

func (s *Server) handleContentDelete(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	kind := model.KindPost
	if existing, getErr := s.content.Get(r.Context(), id); getErr == nil {
		kind = existing.Kind
	}
	if err := s.content.Delete(r.Context(), id); err != nil && !errors.Is(err, contentstore.ErrNotFound) {
		s.log.Error("delete content", "error", err, "id", id)
		http.Error(w, "删除失败", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, contentsURL(kind, "", "", 1)+"&notice="+url.QueryEscape("已删除。"), http.StatusSeeOther)
}

func (s *Server) parseContentForm(r *http.Request) (contentForm, error) {
	form := contentForm{
		Kind:         r.FormValue("kind"),
		ContentTitle: strings.TrimSpace(r.FormValue("title")),
		ContentPath:  strings.TrimSpace(r.FormValue("path")),
		Summary:      strings.TrimSpace(r.FormValue("summary")),
		Cover:        strings.TrimSpace(r.FormValue("cover")),
		CategoryName: strings.TrimSpace(r.FormValue("category")),
		CategoryID:   atoiUint(r.FormValue("category_id")),
		TagNames:     strings.TrimSpace(r.FormValue("tags")),
		Status:       r.FormValue("status"),
		PublishValue: strings.TrimSpace(r.FormValue("published_at")),
		Visibility:   r.FormValue("visibility"),
		Password:     r.FormValue("password"),
		Format:       r.FormValue("format"),
		Markdown:     r.FormValue("markdown"),
		Pinned:       r.FormValue("pinned") != "",
		Template:     strings.TrimSpace(r.FormValue("template")),
		Version:      atoi64(r.FormValue("version")),
	}
	if form.Status == "" {
		form.Status = model.StatusDraft
	}
	if form.PublishValue != "" {
		parsed, err := time.ParseInLocation("2006-01-02T15:04", form.PublishValue, time.Local)
		if err != nil {
			parsed, err = time.ParseInLocation("2006-01-02T15:04:05", form.PublishValue, time.Local)
		}
		if err != nil {
			return form, fmt.Errorf("发布时间格式不正确")
		}
		form.PublishedAt = &parsed
	}
	return form, nil
}

func (s *Server) deriveInput(ctx context.Context, form contentForm, authorID uint, existing *model.Content) (contentstore.Input, []string, error) {
	format := form.Format
	if format == "" {
		format = model.FormatMarkdown
	}
	in := contentstore.Input{
		Kind:        form.Kind,
		Title:       form.ContentTitle,
		Path:        form.ContentPath,
		Format:      format,
		Summary:     form.Summary,
		Cover:       form.Cover,
		Status:      form.Status,
		PublishedAt: form.PublishedAt,
		Visibility:  publicVisibility(form.Visibility),
		Pinned:      form.Pinned,
		AuthorID:    authorID,
		Template:    form.Template,
		SetTemplate: true,
		Version:     form.Version,
	}
	if in.Visibility == model.VisibilityPassword {
		switch {
		case form.Password != "":
			if n := len([]rune(form.Password)); n < 6 || n > 128 {
				return in, nil, fmt.Errorf("%w: 文章密码需要 6–128 个字符", contentstore.ErrInvalidInput)
			}
			hash, err := auth.HashPassword(form.Password)
			if err != nil {
				return in, nil, err
			}
			in.PasswordHash = hash
		case existing != nil && existing.Visibility == model.VisibilityPassword && existing.PasswordHash != "":
			in.PasswordHash = existing.PasswordHash
		default:
			return in, nil, fmt.Errorf("%w: 密码文章需要设置密码", contentstore.ErrInvalidInput)
		}
	}
	if form.CategoryID > 0 {
		var category model.Category
		if err := s.db.WithContext(ctx).First(&category, form.CategoryID).Error; err != nil {
			return in, nil, fmt.Errorf("所选分类不存在")
		}
		id := category.ID
		in.CategoryID = &id
		in.SetCategory = true
	} else {
		categoryID, err := s.content.ResolveCategory(ctx, form.CategoryName)
		if err != nil {
			return in, nil, err
		}
		in.CategoryID = categoryID
		in.SetCategory = true
	}
	tagIDs, err := s.content.ResolveTags(ctx, splitTagNames(form.TagNames))
	if err != nil {
		return in, nil, err
	}
	in.TagIDs = tagIDs

	in.Markdown = form.Markdown
	switch format {
	case model.FormatHTML:
		in.HTML = form.Markdown
		in.Text = render.PlainText(form.Markdown)
	case model.FormatMarkdown:
		derived, renderErr := render.Markdown(form.Markdown)
		if renderErr != nil {
			return in, nil, renderErr
		}
		in.HTML = derived.HTML
		in.Text = derived.Text
		in.TOCJSON = derived.TOCJSON
		return in, derived.Warnings, nil
	default:
		return in, nil, fmt.Errorf("未知内容格式 %q", format)
	}
	return in, nil, nil
}

func (s *Server) editorPageFromContent(r *http.Request, item *model.Content) editorPage {
	page := editorPage{
		adminPage:    s.adminPage(r, "编辑"+kindText(item.Kind), contentActive(item.Kind)),
		ID:           item.ID,
		IsNew:        false,
		Kind:         item.Kind,
		ActionURL:    fmt.Sprintf("/admin/contents/%d", item.ID),
		DeleteURL:    fmt.Sprintf("/admin/contents/%d/delete", item.ID),
		ContentTitle: item.Title,
		ContentPath:  strings.TrimPrefix(item.Path, "/"),
		Summary:      item.Summary,
		Cover:        item.Cover,
		Status:       item.Status,
		Visibility:   publicVisibility(item.Visibility),
		HasPassword:  item.PasswordHash != "",
		Format:       item.Format,
		Markdown:     item.Markdown,
		Pinned:       item.Pinned,
		Templates:    s.pageTemplateOptions(),
		Template:     item.Template,
		Version:      item.UpdatedAt.UnixNano(),
		AutosaveURL:  fmt.Sprintf("/admin/contents/%d/autosave", item.ID),
	}
	page.PreviewURL = s.previewURL(item.ID)
	if revisions, err := s.content.Revisions(r.Context(), item.ID, 20); err == nil {
		page.Revisions = revisions
	}
	if item.Template != "" {
		page.TemplateMissing = true
		for _, option := range page.Templates {
			if option.Key == item.Template {
				page.TemplateMissing = false
				break
			}
		}
	}
	page.Categories = s.editorCategories(r.Context(), item.CategoryID)
	if item.CategoryID != nil {
		page.CategoryID = *item.CategoryID
		var category model.Category
		if err := s.db.WithContext(r.Context()).First(&category, *item.CategoryID).Error; err == nil {
			page.CategoryName = category.Name
		}
	}
	if tags, err := s.content.TagsFor(r.Context(), item.ID); err == nil {
		names := make([]string, 0, len(tags))
		for _, tag := range tags {
			names = append(names, tag.Name)
		}
		page.TagNames = strings.Join(names, ", ")
	}
	if item.PublishedAt != nil {
		page.PublishValue = item.PublishedAt.Local().Format("2006-01-02T15:04")
	}
	return page
}

func (s *Server) editorPageFromForm(r *http.Request, form contentForm, isNew bool, action, deleteURL string) editorPage {
	title := "编辑" + kindText(form.Kind)
	if isNew {
		title = "新建" + kindText(form.Kind)
	}
	var selected *uint
	if form.CategoryID > 0 {
		id := form.CategoryID
		selected = &id
	}
	format := form.Format
	if format == "" {
		format = model.FormatMarkdown
	}
	page := editorPage{
		adminPage:    s.adminPage(r, title, contentActive(form.Kind)),
		IsNew:        isNew,
		Kind:         form.Kind,
		ActionURL:    action,
		DeleteURL:    deleteURL,
		ContentTitle: form.ContentTitle,
		ContentPath:  strings.TrimPrefix(form.ContentPath, "/"),
		Summary:      form.Summary,
		Cover:        form.Cover,
		CategoryName: form.CategoryName,
		CategoryID:   form.CategoryID,
		Categories:   s.editorCategories(r.Context(), selected),
		TagNames:     form.TagNames,
		Status:       form.Status,
		PublishValue: form.PublishValue,
		Visibility:   publicVisibility(form.Visibility),
		Format:       format,
		Markdown:     form.Markdown,
		Pinned:       form.Pinned,
		Templates:    s.pageTemplateOptions(),
		Template:     form.Template,
		Version:      form.Version,
	}
	return page
}

func (s *Server) pageTemplateOptions() []templateOption {
	th := s.themes.Current()
	if th == nil {
		return nil
	}
	options := make([]templateOption, 0, len(th.Manifest.PageTemplates))
	for key, page := range th.Manifest.PageTemplates {
		options = append(options, templateOption{Key: key, Name: page.Name, Description: page.Description})
	}
	sort.Slice(options, func(i, j int) bool { return options[i].Key < options[j].Key })
	return options
}

func splitTagNames(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；'
	})
}

func publicVisibility(value string) string {
	switch value {
	case model.VisibilityPassword, model.VisibilityPrivate:
		return value
	default:
		return model.VisibilityPublic
	}
}

func contentErrorMessage(err error) (int, string) {
	switch {
	case errors.Is(err, contentstore.ErrPathInUse):
		return http.StatusConflict, "路径已被占用，请换一个。"
	case errors.Is(err, contentstore.ErrReservedPath):
		return http.StatusBadRequest, "该路径属于系统保留前缀，请换一个。"
	case errors.Is(err, contentstore.ErrInvalidPath):
		return http.StatusBadRequest, "路径格式不正确。"
	case errors.Is(err, contentstore.ErrConflict):
		return http.StatusConflict, "这条内容已在其他地方修改，请复制改动后刷新页面。"
	case errors.Is(err, contentstore.ErrInvalidInput):
		return http.StatusBadRequest, "请检查标题、格式和发布时间；定时文章需要未来的时间。"
	default:
		return http.StatusInternalServerError, "保存失败，请稍后重试。"
	}
}

func renderErrorMessage(err error) string {
	if errors.Is(err, contentstore.ErrInvalidInput) {
		return strings.TrimPrefix(err.Error(), contentstore.ErrInvalidInput.Error()+": ")
	}
	return "内容无法渲染：" + err.Error()
}

func parseID(r *http.Request) (uint, error) {
	value, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil || value == 0 {
		return 0, fmt.Errorf("invalid id")
	}
	return uint(value), nil
}

func atoi64(raw string) int64 {
	value, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || value < 0 {
		return 0
	}
	return value
}

func atoiUint(raw string) uint {
	value, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0
	}
	return uint(value)
}

func atoiDefault(raw string, fallback int) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return fallback
	}
	return n
}

// handleContentAutosave saves the body of an existing content row without
// touching path, status, taxonomy or publish time. A stale version gets 409.
func (s *Server) handleContentAutosave(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	existing, err := s.content.Get(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = existing.Title
	}
	format := strings.TrimSpace(r.FormValue("format"))
	if format != model.FormatMarkdown && format != model.FormatHTML {
		format = existing.Format
	}
	if format == model.FormatHTML && existing.Kind != model.KindPage {
		format = model.FormatMarkdown
	}
	in := contentstore.Input{
		Kind: existing.Kind, Title: title, Path: existing.Path, Format: format,
		Summary: existing.Summary, Cover: existing.Cover, Status: existing.Status,
		PublishedAt: existing.PublishedAt, Pinned: existing.Pinned,
		Template: existing.Template, MetaJSON: existing.MetaJSON,
		Visibility: existing.Visibility, PasswordHash: existing.PasswordHash,
		AuthorID: existing.AuthorID, Version: atoi64(r.FormValue("version")),
	}
	in.Markdown = r.FormValue("markdown")
	if format == model.FormatHTML {
		in.HTML = in.Markdown
		in.Text = render.PlainText(in.Markdown)
	} else {
		derived, renderErr := render.Markdown(in.Markdown)
		if renderErr == nil {
			in.HTML, in.Text, in.TOCJSON = derived.HTML, derived.Text, derived.TOCJSON
		}
	}
	item, err := s.content.Update(r.Context(), id, in)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		if errors.Is(err, contentstore.ErrConflict) {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"ok":false,"error":"内容已在其他地方修改，请刷新页面。"}`))
			return
		}
		s.log.Error("autosave content", "error", err, "id", id)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"ok":false,"error":"自动保存失败。"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok": true, "version": item.UpdatedAt.UnixNano(),
		"savedAt": item.UpdatedAt.Local().Format("15:04:05"),
	})
}

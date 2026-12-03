package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	contentstore "myblog/internal/content"
	"myblog/internal/model"
)

type categoryOption struct {
	ID       uint
	Label    string
	Selected bool
}

type categoryRow struct {
	ID          uint
	Label       string
	Slug        string
	Description string
	ParentName  string
	PostCount   int64
}

type categoryForm struct {
	ID          uint
	Name        string
	Slug        string
	Description string
	ParentID    string
}

type categoryPage struct {
	adminPage
	Rows    []categoryRow
	Options []categoryOption
	Form    categoryForm
	Editing bool
}

func (s *Server) handleCategories(w http.ResponseWriter, r *http.Request) {
	editID := uint(0)
	if parsed, err := strconv.ParseUint(r.URL.Query().Get("edit"), 10, 64); err == nil {
		editID = uint(parsed)
	}
	page, err := s.buildCategoryPage(r, editID)
	if err != nil {
		s.log.Error("categories page", "error", err)
		http.Error(w, "无法读取分类", http.StatusInternalServerError)
		return
	}
	page.Notice = r.URL.Query().Get("notice")
	s.admin.render(w, http.StatusOK, "categories", page)
}

func (s *Server) handleCategoryCreate(w http.ResponseWriter, r *http.Request) {
	in, form, err := parseCategoryForm(r)
	if err != nil {
		s.renderCategoryError(w, r, 0, form, err)
		return
	}
	if _, err := s.content.CreateCategory(r.Context(), in); err != nil {
		s.renderCategoryError(w, r, 0, form, err)
		return
	}
	http.Redirect(w, r, "/admin/categories?notice="+url.QueryEscape("已创建分类。"), http.StatusSeeOther)
}

func (s *Server) handleCategoryUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		http.NotFound(w, r)
		return
	}
	in, form, err := parseCategoryForm(r)
	if err != nil {
		s.renderCategoryError(w, r, uint(id), form, err)
		return
	}
	if _, err := s.content.UpdateCategory(r.Context(), uint(id), in); err != nil {
		s.renderCategoryError(w, r, uint(id), form, err)
		return
	}
	http.Redirect(w, r, "/admin/categories?notice="+url.QueryEscape("已保存分类。"), http.StatusSeeOther)
}

func (s *Server) handleCategoryDelete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		http.NotFound(w, r)
		return
	}
	if err := s.content.DeleteCategory(r.Context(), uint(id)); err != nil {
		s.log.Warn("delete category", "error", err, "id", id)
		http.Redirect(w, r, "/admin/categories?notice="+url.QueryEscape("删除失败："+err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/categories?notice="+url.QueryEscape("已删除分类；文章和子分类已移到上一级。"), http.StatusSeeOther)
}

func (s *Server) buildCategoryPage(r *http.Request, editID uint) (categoryPage, error) {
	nodes, err := s.content.CategoryTree(r.Context())
	if err != nil {
		return categoryPage{}, err
	}
	names := make(map[uint]string, len(nodes))
	for _, node := range nodes {
		names[node.ID] = node.Name
	}
	page := categoryPage{
		adminPage: s.adminPage(r, "分类", "categories"),
		Options:   categoryOptions(nodes, nil),
	}
	for _, node := range nodes {
		row := categoryRow{
			ID: node.ID, Label: indentLabel(node.Depth, node.Name), Slug: node.Slug,
			Description: node.Description, PostCount: node.PostCount,
		}
		if node.ParentID != nil {
			row.ParentName = names[*node.ParentID]
		}
		page.Rows = append(page.Rows, row)
	}
	if editID > 0 {
		var category model.Category
		if err := s.db.WithContext(r.Context()).First(&category, editID).Error; err != nil {
			return categoryPage{}, err
		}
		page.Editing = true
		page.Form = categoryForm{
			ID: category.ID, Name: category.Name, Slug: category.Slug,
			Description: category.Description,
		}
		if category.ParentID != nil {
			page.Form.ParentID = strconv.FormatUint(uint64(*category.ParentID), 10)
		}
		exclude := map[uint]bool{category.ID: true}
		if descendants, err := s.content.CategoryDescendants(r.Context(), category.ID); err == nil {
			for _, id := range descendants {
				exclude[id] = true
			}
		}
		page.Options = categoryOptions(nodes, exclude)
	}
	return page, nil
}

func (s *Server) renderCategoryError(w http.ResponseWriter, r *http.Request, editID uint, form categoryForm, err error) {
	page, pageErr := s.buildCategoryPage(r, editID)
	if pageErr != nil {
		http.Error(w, "无法读取分类", http.StatusInternalServerError)
		return
	}
	page.Form = form
	page.Editing = editID > 0
	page.Error = err.Error()
	if editID > 0 {
		exclude := map[uint]bool{editID: true}
		if descendants, descErr := s.content.CategoryDescendants(r.Context(), editID); descErr == nil {
			for _, id := range descendants {
				exclude[id] = true
			}
		}
		if nodes, nodesErr := s.content.CategoryTree(r.Context()); nodesErr == nil {
			page.Options = categoryOptions(nodes, exclude)
		}
	}
	s.admin.render(w, http.StatusBadRequest, "categories", page)
}

func parseCategoryForm(r *http.Request) (contentstore.CategoryInput, categoryForm, error) {
	form := categoryForm{
		Name:        strings.TrimSpace(r.FormValue("name")),
		Slug:        strings.TrimSpace(r.FormValue("slug")),
		Description: strings.TrimSpace(r.FormValue("description")),
		ParentID:    strings.TrimSpace(r.FormValue("parent_id")),
	}
	in := contentstore.CategoryInput{
		Name: form.Name, Slug: form.Slug, Description: form.Description,
	}
	if form.ParentID != "" && form.ParentID != "0" {
		value, err := strconv.ParseUint(form.ParentID, 10, 64)
		if err != nil {
			return in, form, fmt.Errorf("父分类无效")
		}
		id := uint(value)
		in.ParentID = &id
	}
	return in, form, nil
}

// categoryOptions flattens the tree for selects, skipping excluded ids.
func categoryOptions(nodes []contentstore.CategoryNode, exclude map[uint]bool) []categoryOption {
	options := make([]categoryOption, 0, len(nodes))
	for _, node := range nodes {
		if exclude[node.ID] {
			continue
		}
		options = append(options, categoryOption{ID: node.ID, Label: indentLabel(node.Depth, node.Name)})
	}
	return options
}

func indentLabel(depth int, name string) string {
	return strings.Repeat("· ", depth) + name
}

// editorCategories lists categories for the editor select.
func (s *Server) editorCategories(ctx context.Context, current *uint) []categoryOption {
	nodes, err := s.content.CategoryTree(ctx)
	if err != nil {
		s.log.Error("list categories", "error", err)
		return nil
	}
	options := make([]categoryOption, 0, len(nodes))
	for _, node := range nodes {
		options = append(options, categoryOption{
			ID: node.ID, Label: indentLabel(node.Depth, node.Name),
			Selected: current != nil && *current == node.ID,
		})
	}
	return options
}

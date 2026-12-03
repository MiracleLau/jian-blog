package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"myblog/internal/media"
	"myblog/internal/model"
)

const mediaPerPage = 40

type mediaPage struct {
	adminPage
	Items      []model.Media
	Total      int64
	Orphans    int
	Page       int
	TotalPages int
	PrevURL    string
	NextURL    string
}

func (s *Server) handleMediaLibrary(w http.ResponseWriter, r *http.Request) {
	pageNo := atoiDefault(r.URL.Query().Get("page"), 1)
	items, total, err := s.media.List(r.Context(), pageNo, mediaPerPage)
	if err != nil {
		s.log.Error("list media", "error", err)
		http.Error(w, "无法读取媒体库", http.StatusInternalServerError)
		return
	}
	totalPages := int((total + int64(mediaPerPage) - 1) / int64(mediaPerPage))
	if totalPages < 1 {
		totalPages = 1
	}
	if pageNo > totalPages && total > 0 {
		http.Redirect(w, r, "/admin/media?page="+strconv.Itoa(totalPages), http.StatusSeeOther)
		return
	}
	orphans, err := s.media.Orphans(r.Context())
	if err != nil {
		s.log.Error("scan orphan media", "error", err)
	}
	page := mediaPage{
		adminPage:  s.adminPage(r, "素材", "media"),
		Items:      items,
		Total:      total,
		Orphans:    len(orphans),
		Page:       pageNo,
		TotalPages: totalPages,
	}
	if pageNo > 1 {
		page.PrevURL = "/admin/media?page=" + strconv.Itoa(pageNo-1)
	}
	if pageNo < totalPages {
		page.NextURL = "/admin/media?page=" + strconv.Itoa(pageNo+1)
	}
	page.Notice = r.URL.Query().Get("notice")
	s.admin.render(w, http.StatusOK, "media", page)
}

func (s *Server) handleMediaDelete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		http.NotFound(w, r)
		return
	}
	notice := "已删除文件。"
	if err := s.media.Delete(r.Context(), uint(id)); err != nil {
		switch {
		case errors.Is(err, media.ErrInUse):
			notice = "这个文件仍被文章、修订或主题引用，未删除。"
		case errors.Is(err, media.ErrNotFound):
			notice = "文件不存在或已删除。"
		default:
			s.log.Error("delete media", "error", err, "id", id)
			notice = "删除失败，请稍后重试。"
		}
	}
	http.Redirect(w, r, "/admin/media?notice="+url.QueryEscape(notice), http.StatusSeeOther)
}

func (s *Server) handleMediaOrphansDelete(w http.ResponseWriter, r *http.Request) {
	notice := "没有需要清理的文件。"
	deleted, err := s.media.DeleteOrphans(r.Context())
	if err != nil {
		s.log.Error("delete orphan media", "error", err, "deleted", deleted)
		notice = fmt.Sprintf("清理了 %d 个文件后出错，其余请重试。", deleted)
	} else if deleted > 0 {
		notice = fmt.Sprintf("已清理 %d 个无主文件。", deleted)
	}
	http.Redirect(w, r, "/admin/media?notice="+url.QueryEscape(notice), http.StatusSeeOther)
}

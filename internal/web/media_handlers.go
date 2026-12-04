package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"myblog/internal/media"
)

type mediaListItem struct {
	Path   string `json:"path"`
	Thumb  string `json:"thumb"`
	Name   string `json:"name"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type mediaListResponse struct {
	Items      []mediaListItem `json:"items"`
	Page       int             `json:"page"`
	TotalPages int             `json:"totalPages"`
	Total      int64           `json:"total"`
}

func (s *Server) handleMediaList(w http.ResponseWriter, r *http.Request) {
	if s.media == nil {
		writeUploadError(w, http.StatusServiceUnavailable, "媒体库未启用")
		return
	}
	page := atoiDefault(r.URL.Query().Get("page"), 1)
	if page < 1 {
		page = 1
	}
	perPage := atoiDefault(r.URL.Query().Get("per_page"), mediaPerPage)
	if perPage < 1 {
		perPage = mediaPerPage
	}
	if perPage > 80 {
		perPage = 80
	}
	items, total, err := s.media.List(r.Context(), page, perPage)
	if err != nil {
		s.log.Error("list media", "error", err)
		writeUploadError(w, http.StatusInternalServerError, "无法读取媒体库")
		return
	}
	totalPages := int((total + int64(perPage) - 1) / int64(perPage))
	if totalPages < 1 {
		totalPages = 1
	}
	if page > totalPages && total > 0 {
		page = totalPages
		items, _, err = s.media.List(r.Context(), page, perPage)
		if err != nil {
			s.log.Error("list media", "error", err)
			writeUploadError(w, http.StatusInternalServerError, "无法读取媒体库")
			return
		}
	}
	resp := mediaListResponse{Items: []mediaListItem{}, Page: page, TotalPages: totalPages, Total: total}
	for _, item := range items {
		resp.Items = append(resp.Items, mediaListItem{
			Path: item.Path, Thumb: item.ThumbPath, Name: item.OriginalName,
			Width: item.Width, Height: item.Height,
		})
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(resp)
}

type uploadResponse struct {
	Success int `json:"success"`
	File    *struct {
		URL   string `json:"url"`
		Thumb string `json:"thumb"`
		Name  string `json:"name"`
		Size  int64  `json:"size"`
	} `json:"file,omitempty"`
	Error string `json:"error,omitempty"`
}

func (s *Server) handleMediaUpload(w http.ResponseWriter, r *http.Request) {
	if s.media == nil {
		writeUploadError(w, http.StatusServiceUnavailable, "上传未启用")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, media.MaxSize+(1<<20))
	if err := r.ParseMultipartForm(media.MaxSize + (1 << 20)); err != nil {
		writeUploadError(w, http.StatusRequestEntityTooLarge, "文件过大")
		return
	}
	file, header, err := r.FormFile("image")
	if err != nil {
		writeUploadError(w, http.StatusBadRequest, "缺少图片文件")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, media.MaxSize+1))
	if err != nil {
		writeUploadError(w, http.StatusBadRequest, "读取文件失败")
		return
	}
	if len(data) > media.MaxSize {
		writeUploadError(w, http.StatusRequestEntityTooLarge, "图片不能超过 10MB")
		return
	}

	item, err := s.media.Save(r.Context(), data, header.Filename)
	if err != nil {
		switch {
		case errors.Is(err, media.ErrTooLarge):
			writeUploadError(w, http.StatusRequestEntityTooLarge, "图片不能超过 10MB")
		case errors.Is(err, media.ErrUnsupported):
			writeUploadError(w, http.StatusUnsupportedMediaType, "只支持 JPEG、PNG、GIF 图片")
		default:
			s.log.Error("save media", "error", err)
			writeUploadError(w, http.StatusInternalServerError, "上传失败")
		}
		return
	}

	resp := uploadResponse{Success: 1}
	resp.File = &struct {
		URL   string `json:"url"`
		Thumb string `json:"thumb"`
		Name  string `json:"name"`
		Size  int64  `json:"size"`
	}{URL: item.Path, Thumb: item.ThumbPath, Name: item.OriginalName, Size: item.Size}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(resp)
}

func writeUploadError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(uploadResponse{Success: 0, Error: message})
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	rest := r.PathValue("path")
	if rest == "" {
		http.NotFound(w, r)
		return
	}
	clean := path.Clean("/" + rest)
	if clean == "/" || strings.Contains(clean, "..") {
		http.NotFound(w, r)
		return
	}
	base := filepath.Join(s.cfg.DataDir, "uploads")
	filePath := filepath.Join(base, filepath.FromSlash(strings.TrimPrefix(clean, "/")))
	if !strings.HasPrefix(filePath, base+string(os.PathSeparator)) {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(filePath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

package web

import (
	"fmt"
	"net/http"
	"os"
	"time"

	"myblog/internal/backup"
)

func (s *Server) handleBackupPage(w http.ResponseWriter, r *http.Request) {
	page := s.adminPage(r, "备份与导出", "backup")
	page.Notice = r.URL.Query().Get("notice")
	s.admin.render(w, http.StatusOK, "backup", page)
}

func (s *Server) handleBackupDownload(w http.ResponseWriter, r *http.Request) {
	file, err := os.CreateTemp(s.cfg.DataDir, "backup-*.zip")
	if err != nil {
		s.log.Error("create backup file", "error", err)
		http.Error(w, "无法创建备份", http.StatusInternalServerError)
		return
	}
	name := file.Name()
	file.Close()
	defer os.Remove(name)
	if err := backup.Create(r.Context(), s.db, s.cfg.DataDir, name); err != nil {
		s.log.Error("create backup", "error", err)
		http.Error(w, "备份失败", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q",
		"myblog-backup-"+time.Now().Format("20060102-1504")+".zip"))
	http.ServeFile(w, r, name)
}

func (s *Server) handleMarkdownExport(w http.ResponseWriter, r *http.Request) {
	file, err := os.CreateTemp(s.cfg.DataDir, "export-*.zip")
	if err != nil {
		s.log.Error("create export file", "error", err)
		http.Error(w, "无法创建导出文件", http.StatusInternalServerError)
		return
	}
	name := file.Name()
	file.Close()
	defer os.Remove(name)
	if err := backup.ExportMarkdown(r.Context(), s.db, s.cfg.DataDir, name); err != nil {
		s.log.Error("export markdown", "error", err)
		http.Error(w, "导出失败", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q",
		"myblog-markdown-"+time.Now().Format("20060102-1504")+".zip"))
	http.ServeFile(w, r, name)
}

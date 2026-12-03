package web_test

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
)

func TestBackupDownloads(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	resp := e.request(t, http.MethodGet, "/admin/backup", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "下载备份 zip") {
		t.Fatalf("backup page = %d", resp.StatusCode)
	}

	for _, path := range []string{"/admin/backup/download", "/admin/backup/export"} {
		resp = e.request(t, http.MethodGet, path, nil)
		body = readBody(t, resp)
		if resp.StatusCode != http.StatusOK || !bytes.HasPrefix([]byte(body), []byte("PK")) {
			t.Errorf("%s = %d, not a zip", path, resp.StatusCode)
		}
		if !strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") {
			t.Errorf("%s content disposition = %q", path, resp.Header.Get("Content-Disposition"))
		}
	}
}

package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

func TestMain(m *testing.M) { vips.Startup(nil); code := m.Run(); vips.Shutdown(); os.Exit(code) }
func request(t *testing.T, s *Server, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, "http://localhost"+path, bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}
func projectResponse(t *testing.T, w *httptest.ResponseRecorder, status int) model.Project {
	t.Helper()
	if w.Code != status {
		t.Fatalf("HTTP %d, want %d: %s", w.Code, status, w.Body.String())
	}
	var p model.Project
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}
func TestRevisionPersistenceAndPortableRestore(t *testing.T) {
	dir := t.TempDir()
	s, err := New(dir, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	p := projectResponse(t, request(t, s, "POST", "/api/projects", map[string]string{"name": "Duplex test"}), 201)
	p = projectResponse(t, request(t, s, "POST", fmt.Sprintf("/api/projects/%s/sample?revision=%d", p.ID, p.Revision), nil), 200)
	if len(p.Cards) != 9 {
		t.Fatalf("sample cards: %d", len(p.Cards))
	}
	old := p
	p.Cards = append([]model.Card(nil), p.Cards...)
	p.Cards[0].Quantity = 3
	p.Cards[0].Back.Artwork = p.Cards[2].Front.Artwork
	p.Cards[0].Front.WhiteMode = "alpha"
	p.Cards[0].Front.BleedMode = "source"
	p.Cards[0].Front.SourceCrop = &model.SourceCrop{X: 8, Y: 12, Width: 320, Height: 448}
	p.DPI = 900
	p = projectResponse(t, request(t, s, "PATCH", "/api/projects/"+p.ID, p), 200)
	if p.Revision != 3 {
		t.Fatalf("revision: %d", p.Revision)
	}
	stale := request(t, s, "PATCH", "/api/projects/"+p.ID, old)
	if stale.Code != 409 {
		t.Fatalf("stale save accepted: %d %s", stale.Code, stale.Body)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = New(dir, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got := projectResponse(t, request(t, s, "GET", "/api/projects/"+p.ID, nil), 200)
	if got.DefaultBack != p.DefaultBack || got.Cards[0].Back.Artwork != p.Cards[2].Front.Artwork || got.Cards[0].Quantity != 3 || got.Cards[0].Front.WhiteMode != "alpha" || got.DPI != 900 || got.Revision != 3 {
		t.Fatalf("lost edits after restart: %+v", got)
	}
	if got.Cards[0].Front.SourceCrop == nil || *got.Cards[0].Front.SourceCrop != *p.Cards[0].Front.SourceCrop || got.Cards[0].Front.BleedMode != "source" {
		t.Fatal("native source trim lost after restart")
	}
	backup := request(t, s, "GET", "/api/projects/"+p.ID+"/backup", nil)
	if backup.Code != 200 {
		t.Fatalf("backup: %d %s", backup.Code, backup.Body)
	}
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	part, err := mw.CreateFormFile("files", "project.zip")
	if err != nil {
		t.Fatal(err)
	}
	part.Write(backup.Body.Bytes())
	mw.Close()
	r := httptest.NewRequest("POST", "http://localhost/api/restore", &form)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	restored := projectResponse(t, w, 201)
	if restored.ID == p.ID || restored.Revision != 1 || restored.DefaultBack != p.DefaultBack || restored.Cards[0].ID != p.Cards[0].ID || restored.Cards[0].Quantity != 3 || restored.Cards[0].Back.Artwork != p.Cards[0].Back.Artwork || restored.DPI != 900 {
		t.Fatalf("restore changed identities or content: %+v", restored)
	}
	if restored.Cards[0].Front.SourceCrop == nil || *restored.Cards[0].Front.SourceCrop != *p.Cards[0].Front.SourceCrop || restored.Cards[0].Front.BleedMode != "source" {
		t.Fatal("native source trim lost in portable restore")
	}
	unknown := p
	unknown.DefaultBack = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	bad := request(t, s, "PATCH", "/api/projects/"+p.ID, unknown)
	if bad.Code != 400 {
		t.Fatalf("unknown asset accepted: %d", bad.Code)
	}
	unchanged := projectResponse(t, request(t, s, "GET", "/api/projects/"+p.ID, nil), 200)
	if unchanged.Revision != p.Revision || unchanged.DefaultBack != p.DefaultBack {
		t.Fatal("failed save changed persisted project")
	}
	production := request(t, s, "POST", "/api/exports", map[string]any{"project_id": p.ID, "revision": p.Revision, "draft": false})
	if production.Code != 422 {
		t.Fatalf("unverified production export accepted: %d", production.Code)
	}
}
func TestRejectCrossOriginAndDNSRebinding(t *testing.T) {
	s, err := New(t.TempDir(), t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, tc := range []struct{ name, host, origin, fetch string }{{"rebinding", "attacker.example:8080", "", ""}, {"origin", "localhost:8080", "https://attacker.example", ""}, {"fetch", "localhost:8080", "", "cross-site"}} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "http://"+tc.host+"/api/projects", bytes.NewBufferString(`{"name":"unauthorized"}`))
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("Sec-Fetch-Site", tc.fetch)
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code != http.StatusForbidden {
				t.Fatalf("unsafe request accepted: %d", w.Code)
			}
		})
	}
	p, err := s.listProjects()
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 0 {
		t.Fatal("rejected requests created projects")
	}
}

func TestRasterLimitsDoNotMutateProject(t *testing.T) {
	s, err := New(t.TempDir(), t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p := projectResponse(t, request(t, s, "POST", "/api/projects", map[string]string{"name": "High DPI"}), 201)
	p.DPI = 1200
	p = projectResponse(t, request(t, s, "PATCH", "/api/projects/"+p.ID, p), 200)
	for _, name := range []string{"dpi_range", "canvas_limit"} {
		t.Run(name, func(t *testing.T) {
			invalid := p
			if name == "dpi_range" {
				invalid.DPI = 1201
			} else {
				invalid.Profile.PageWidth = 500000
				invalid.Profile.PageHeight = 500000
			}
			response := request(t, s, "PATCH", "/api/projects/"+p.ID, invalid)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("unsafe raster accepted: HTTP %d: %s", response.Code, response.Body)
			}
			got := projectResponse(t, request(t, s, "GET", "/api/projects/"+p.ID, nil), 200)
			if got.Revision != p.Revision || got.DPI != 1200 || got.Profile.PageWidth != p.Profile.PageWidth || got.Profile.PageHeight != p.Profile.PageHeight {
				t.Fatalf("rejected raster settings changed project: %+v", got)
			}
		})
	}
}

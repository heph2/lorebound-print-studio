package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCrossSiteDocumentNavigationAndAPIIsolation(t *testing.T) {
	web := t.TempDir()
	const page = "<!doctype html><title>Studio fixture</title>"
	if err := os.WriteFile(filepath.Join(web, "index.html"), []byte(page), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := New(t.TempDir(), web, "https://studio.lorebound.shop")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	handler := s.Handler()
	for _, tc := range []struct {
		name, method, path, site, mode, dest, origin string
		status                                       int
	}{
		{"Access landing", "GET", "/", "cross-site", "navigate", "document", "", 200},
		{"safe HEAD navigation", "HEAD", "/", "cross-site", "navigate", "document", "", 200},
		{"API navigation", "GET", "/api/projects", "cross-site", "navigate", "document", "", 403},
		{"API root navigation", "GET", "/api", "cross-site", "navigate", "document", "", 403},
		{"API mutation disguised as navigation", "POST", "/api/projects", "cross-site", "navigate", "document", "https://studio.lorebound.shop", 403},
		{"document mutation", "POST", "/", "cross-site", "navigate", "document", "", 403},
		{"cross-site fetch", "GET", "/", "cross-site", "cors", "empty", "", 403},
		{"embedded frame", "GET", "/", "cross-site", "navigate", "iframe", "", 403},
		{"missing navigation metadata", "GET", "/", "cross-site", "", "", "", 403},
		{"foreign Origin still rejected", "GET", "/", "cross-site", "navigate", "document", "https://attacker.example", 403},
		{"API after landing", "GET", "/api/projects", "same-origin", "cors", "empty", "https://studio.lorebound.shop", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "https://studio.lorebound.shop"+tc.path, nil)
			r.Header.Set("Sec-Fetch-Site", tc.site)
			r.Header.Set("Sec-Fetch-Mode", tc.mode)
			r.Header.Set("Sec-Fetch-Dest", tc.dest)
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("HTTP %d, want %d: %s", w.Code, tc.status, w.Body.String())
			}
			if tc.status == http.StatusOK && tc.method == http.MethodGet && tc.path == "/" && w.Body.String() != page {
				t.Fatal("landing page was not served")
			}
		})
	}
	projects, err := s.listProjects()
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 0 {
		t.Fatal("rejected cross-site navigation created a project")
	}
}

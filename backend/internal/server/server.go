package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/heph2/lorebound-print-studio/backend/internal/engine"
	"github.com/heph2/lorebound-print-studio/backend/internal/importer"
	"github.com/heph2/lorebound-print-studio/backend/internal/jig"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
	"github.com/heph2/lorebound-print-studio/backend/internal/registration"
)

const Version = "0.1.0"
const maxUpload = 128 << 20

var hashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

type Server struct {
	db                                  *sql.DB
	assetDir, exportDir, webDir, origin string
	mu                                  sync.Mutex
	jobs                                map[string]*jobState
	queue                               chan string
	previews                            chan struct{}
	ctx                                 context.Context
	stop                                context.CancelFunc
	wg                                  sync.WaitGroup
}
type jobState struct {
	job      model.Job
	snapshot model.Project
	cancel   context.CancelFunc
}

func New(dataDir, webDir, origin string) (*Server, error) {
	db, err := openDB(dataDir)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{db: db, assetDir: filepath.Join(dataDir, "assets"), exportDir: filepath.Join(dataDir, "exports"), webDir: webDir, origin: strings.TrimRight(origin, "/"), jobs: map[string]*jobState{}, queue: make(chan string, 4), previews: make(chan struct{}, 2), ctx: ctx, stop: cancel}
	if origin != "" {
		u, e := url.Parse(origin)
		if e != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.Path != "" {
			db.Close()
			cancel()
			return nil, errors.New("APP_ORIGIN must be an http(s) origin without path")
		}
	}
	if err = s.restoreBridges(); err != nil {
		db.Close()
		cancel()
		return nil, err
	}
	if err = s.restoreBrowserCuts(); err != nil {
		db.Close()
		cancel()
		return nil, err
	}
	if err = s.restoreJobs(); err != nil {
		db.Close()
		cancel()
		return nil, err
	}
	s.wg.Add(1)
	go s.worker()
	return s, nil
}
func (s *Server) Close() error { s.stop(); s.wg.Wait(); return s.db.Close() }
func jsonResponse(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("response interrupted: %v", err)
	}
}
func fail(w http.ResponseWriter, status int, code, message string) {
	jsonResponse(w, status, map[string]string{"code": code, "message": message})
}
func failure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errConflict):
		fail(w, 409, "revision_conflict", err.Error())
	case errors.Is(err, errNotFound):
		fail(w, 404, "not_found", err.Error())
	default:
		fail(w, 400, "invalid_request", err.Error())
	}
}
func decode(r *http.Request, v any) error {
	d := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return errors.New("one JSON object required")
	}
	return nil
}
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(w, 200, map[string]string{"status": "ok", "version": Version})
	})
	m.HandleFunc("GET /api/projects", s.projects)
	m.HandleFunc("POST /api/projects", s.projects)
	m.HandleFunc("GET /api/projects/{id}", s.project)
	m.HandleFunc("PATCH /api/projects/{id}", s.project)
	m.HandleFunc("DELETE /api/projects/{id}", s.project)
	m.HandleFunc("POST /api/projects/{id}/duplicate", s.duplicate)
	m.HandleFunc("POST /api/projects/{id}/imports", s.importFiles)
	m.HandleFunc("POST /api/projects/{id}/sample", s.sample)
	m.HandleFunc("GET /api/assets", s.assets)
	m.HandleFunc("POST /api/assets", s.assets)
	m.HandleFunc("GET /api/assets/{id}", s.asset)
	m.HandleFunc("GET /api/assets/{id}/preview", s.assetPreview)
	m.HandleFunc("GET /api/registration-profiles", func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(w, http.StatusOK, registration.Catalog())
	})
	m.HandleFunc("GET /api/registration-profiles/{id}/{file}", s.registrationFile)
	m.HandleFunc("GET /api/jig-profiles", func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(w, http.StatusOK, jig.Catalog())
	})
	m.HandleFunc("POST /api/layout", s.layout)
	m.HandleFunc("POST /api/preflight", s.preflight)
	m.HandleFunc("POST /api/exports", s.export)
	m.HandleFunc("GET /api/jobs/{id}", s.job)
	m.HandleFunc("GET /api/jobs/{id}/events", s.jobEvents)
	m.HandleFunc("POST /api/jobs/{id}/cancel", s.cancelJob)
	m.HandleFunc("GET /api/jobs/{id}/download", s.download)
	m.HandleFunc("GET /api/projects/{id}/backup", s.backup)
	m.HandleFunc("POST /api/restore", s.restore)
	s.bridgeRoutes(m)
	s.browserCutRoutes(m)
	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { fail(w, 404, "not_found", "unknown API endpoint") })
	fs := http.FileServer(http.Dir(s.webDir))
	m.Handle("/", fs)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'self'")
		if !s.validHost(r.Host) {
			fail(w, 403, "invalid_host", "host is not allowed; configure APP_ORIGIN for reverse-proxy hosting")
			return
		}
		isAPI := r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/")
		if isAPI && !strings.HasPrefix(r.URL.Path, "/api/bridge-agent/") {
			for _, authorization := range r.Header.Values("Authorization") {
				parts := strings.Fields(authorization)
				if len(parts) != 0 && strings.EqualFold(parts[0], "Bearer") {
					fail(w, http.StatusForbidden, "agent_scope", "Bearer credentials are accepted only on bridge-agent endpoints")
					return
				}
			}
		}
		// Access returns the browser from another site. Only a safe top-level
		// document navigation may cross that boundary, never API requests.
		documentNavigation := !isAPI &&
			(r.Method == http.MethodGet || r.Method == http.MethodHead) &&
			r.Header.Get("Sec-Fetch-Mode") == "navigate" &&
			r.Header.Get("Sec-Fetch-Dest") == "document"
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" && !documentNavigation {
			fail(w, 403, "cross_origin", "cross-site requests disabled")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			expected := "http://" + r.Host
			if r.TLS != nil {
				expected = "https://" + r.Host
			}
			if origin != expected && origin != s.origin {
				fail(w, 403, "cross_origin", "same-origin requests only")
				return
			}
		}
		if isAPI {
			w.Header().Set("Cache-Control", "no-store")
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
		m.ServeHTTP(w, r)
	})
}
func (s *Server) validHost(host string) bool {
	if s.origin != "" {
		u, _ := url.Parse(s.origin)
		if host == u.Host {
			return true
		}
	}
	h := host
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		h = parsed
	}
	h = strings.Trim(h, "[]")
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}
func (s *Server) projects(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		p, err := s.listProjects()
		if err != nil {
			failure(w, err)
			return
		}
		jsonResponse(w, 200, p)
		return
	}
	var input struct {
		Name string `json:"name"`
	}
	if err := decode(r, &input); err != nil {
		failure(w, err)
		return
	}
	p := model.DefaultProject()
	if strings.TrimSpace(input.Name) != "" {
		p.Name = strings.TrimSpace(input.Name)
	}
	s.mu.Lock()
	p, err := s.saveProject(p, true)
	s.mu.Unlock()
	if err != nil {
		failure(w, err)
		return
	}
	jsonResponse(w, 201, p)
}
func (s *Server) project(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if r.Method == "GET" {
		p, err := s.getProject(id)
		if err != nil {
			failure(w, err)
			return
		}
		jsonResponse(w, 200, p)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var p model.Project
	var err error
	if r.Method == "DELETE" {
		p, err = s.getProject(id)
		if err == nil {
			p.Archived = true
		}
	} else {
		err = decode(r, &p)
		if err == nil && p.ID != id {
			err = errors.New("project ID does not match URL")
		}
	}
	if err == nil {
		p, err = s.saveProject(p, false)
	}
	if err != nil {
		failure(w, err)
		return
	}
	jsonResponse(w, 200, p)
}
func (s *Server) duplicate(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.getProject(r.PathValue("id"))
	if err == nil {
		p.Name += " · copia"
		p.Archived = false
		for i := range p.Cards {
			p.Cards[i].ID = uuid.NewString()
		}
		p, err = s.saveProject(p, true)
	}
	if err != nil {
		failure(w, err)
		return
	}
	jsonResponse(w, 201, p)
}
func readUploads(r *http.Request) ([]importer.File, error) {
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		return nil, err
	}
	if r.MultipartForm == nil {
		return nil, errors.New("multipart files required")
	}
	var headers []*multipart.FileHeader
	for key, files := range r.MultipartForm.File {
		if key != "files" {
			return nil, errors.New("file field must be named files")
		}
		headers = append(headers, files...)
	}
	if len(headers) == 0 || len(headers) > 1000 {
		return nil, errors.New("upload 1–1000 files")
	}
	var out []importer.File
	total := int64(0)
	for _, h := range headers {
		f, err := h.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(f, maxUpload+1))
		f.Close()
		if err != nil {
			return nil, err
		}
		total += int64(len(b))
		if total > maxUpload {
			return nil, errors.New("upload exceeds 128 MiB")
		}
		out = append(out, importer.File{Name: h.Filename, Data: b})
	}
	return out, nil
}
func cleanupUploads(r *http.Request) {
	if r.MultipartForm != nil {
		r.MultipartForm.RemoveAll()
	}
}
func (s *Server) assets(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		assets, err := s.assetMap()
		if err != nil {
			failure(w, err)
			return
		}
		out := make([]model.Asset, 0, len(assets))
		for _, a := range assets {
			out = append(out, a)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
		jsonResponse(w, 200, out)
		return
	}
	defer cleanupUploads(r)
	files, err := readUploads(r)
	if err != nil {
		failure(w, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []model.Asset{}
	for _, f := range files {
		a, err := s.storeAsset(f.Name, f.Data)
		if err != nil {
			failure(w, fmt.Errorf("%s: %w", f.Name, err))
			return
		}
		out = append(out, a)
	}
	jsonResponse(w, 201, out)
}
func (s *Server) asset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !hashPattern.MatchString(id) {
		failure(w, errNotFound)
		return
	}
	a, err := s.getAsset(id)
	if err != nil {
		failure(w, err)
		return
	}
	w.Header().Set("Content-Type", a.Mime)
	w.Header().Set("Content-Disposition", "inline")
	http.ServeFile(w, r, filepath.Join(s.assetDir, id))
}
func (s *Server) assetPreview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !hashPattern.MatchString(id) {
		failure(w, errNotFound)
		return
	}
	if _, err := s.getAsset(id); err != nil {
		failure(w, err)
		return
	}
	select {
	case s.previews <- struct{}{}:
		defer func() { <-s.previews }()
	case <-r.Context().Done():
		return
	case <-s.ctx.Done():
		return
	}
	b, err := engine.Preview(filepath.Join(s.assetDir, id))
	if err != nil {
		failure(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(b)
}
func revisionQuery(r *http.Request, p model.Project) error {
	n, err := strconv.Atoi(r.URL.Query().Get("revision"))
	if err != nil {
		return errors.New("revision query parameter required")
	}
	if n != p.Revision {
		return errConflict
	}
	return nil
}
func (s *Server) importFiles(w http.ResponseWriter, r *http.Request) {
	defer cleanupUploads(r)
	files, err := readUploads(r)
	if err != nil {
		failure(w, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.getProject(r.PathValue("id"))
	if err == nil {
		err = revisionQuery(r, p)
	}
	if err != nil {
		failure(w, err)
		return
	}
	existing, err := s.assetMap()
	if err != nil {
		failure(w, err)
		return
	}
	reused := []string{}
	store := func(name string, data []byte) (model.Asset, error) {
		a, e := s.storeAsset(name, data)
		if e == nil {
			if _, ok := existing[a.ID]; ok {
				reused = append(reused, "Asset già presente in libreria, riutilizzato: "+name)
			}
		}
		return a, e
	}
	result, err := importer.Import(r.Context(), files, store)
	if err != nil {
		failure(w, err)
		return
	}
	result.Warnings = append(result.Warnings, reused...)
	p.Cards = append(p.Cards, result.Cards...)
	p, err = s.saveProject(p, false)
	if err != nil {
		failure(w, err)
		return
	}
	jsonResponse(w, 200, map[string]any{"project": p, "assets": result.Assets, "warnings": result.Warnings})
}
func (s *Server) layout(w http.ResponseWriter, r *http.Request) {
	var p model.Project
	if err := decode(r, &p); err != nil {
		failure(w, err)
		return
	}
	if err := validateProject(p); err != nil {
		failure(w, err)
		return
	}
	out, err := engine.Layout(p)
	if err != nil {
		failure(w, err)
		return
	}
	jsonResponse(w, 200, out)
}
func (s *Server) preflight(w http.ResponseWriter, r *http.Request) {
	var p model.Project
	if err := decode(r, &p); err != nil {
		failure(w, err)
		return
	}
	if err := validateProject(p); err != nil {
		jsonResponse(w, 200, []model.Finding{{Code: "invalid_project", Severity: "error", Message: err.Error(), Field: "settings"}})
		return
	}
	a, err := s.projectAssetMap(p)
	if err != nil {
		failure(w, err)
		return
	}
	out := engine.Preflight(p, a)
	if out == nil {
		out = []model.Finding{}
	}
	jsonResponse(w, 200, out)
}

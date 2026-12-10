package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/heph2/lorebound-print-studio/backend/internal/engine"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

func (s *Server) persistJob(st *jobState) error {
	b, err := json.Marshal(st.job)
	if err != nil {
		return err
	}
	snap, err := json.Marshal(st.snapshot)
	if err != nil {
		return err
	}
	_, err = s.db.Exec("INSERT INTO jobs(id,project_id,document,snapshot) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET document=excluded.document", st.job.ID, st.job.ProjectID, b, snap)
	return err
}
func (s *Server) restoreJobs() error {
	rows, err := s.db.Query("SELECT document,snapshot FROM jobs ORDER BY rowid DESC")
	if err != nil {
		return err
	}
	for rows.Next() {
		var b, snap []byte
		var st jobState
		if err = rows.Scan(&b, &snap); err != nil {
			rows.Close()
			return err
		}
		if err = json.Unmarshal(b, &st.job); err == nil {
			err = json.Unmarshal(snap, &st.snapshot)
		}
		if err != nil {
			rows.Close()
			return err
		}
		s.jobs[st.job.ID] = &st
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, st := range s.jobs {
		if st.job.Status == "queued" || st.job.Status == "running" {
			st.job.Status = "failed"
			st.job.Message = "Interrotto dal riavvio: avvia un nuovo export"
			st.job.Error = "server restarted before completion"
			if err = s.persistJob(st); err != nil {
				return err
			}
			os.Remove(filepath.Join(s.exportDir, st.job.ID+".pending.zip"))
		}
	}
	return nil
}
func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProjectID string `json:"project_id"`
		Revision  int    `json:"revision"`
		Draft     bool   `json:"draft"`
	}
	if err := decode(r, &in); err != nil {
		failure(w, err)
		return
	}
	if !in.Draft {
		fail(w, 422, "hardware_unverified", "Only draft exports are available. Silhouette and Omni workflows require physical validation.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.getProject(in.ProjectID)
	if err != nil {
		failure(w, err)
		return
	}
	if p.Revision != in.Revision {
		failure(w, errConflict)
		return
	}
	if p.Archived {
		failure(w, errors.New("archived project cannot be exported"))
		return
	}
	if err = validateProject(p); err != nil {
		failure(w, err)
		return
	}
	a, err := s.projectAssetMap(p)
	if err != nil {
		failure(w, err)
		return
	}
	findings := engine.Preflight(p, a)
	for _, f := range findings {
		if f.Severity == "error" {
			fail(w, 422, f.Code, f.Message)
			return
		}
	}
	if len(s.queue) == cap(s.queue) {
		fail(w, 429, "queue_full", "Export queue is full; wait for a job to finish.")
		return
	}
	st := &jobState{job: model.Job{ID: uuid.NewString(), ProjectID: p.ID, Revision: p.Revision, Status: "queued", Message: "In coda", CreatedAt: now()}, snapshot: p}
	if err = s.persistJob(st); err != nil {
		failure(w, err)
		return
	}
	s.jobs[st.job.ID] = st
	s.queue <- st.job.ID
	jsonResponse(w, 202, st.job)
}
func (s *Server) worker() {
	defer s.wg.Done()
	for {
		select {
		case <-s.ctx.Done():
			return
		case id := <-s.queue:
			s.mu.Lock()
			st := s.jobs[id]
			if st.job.Status == "cancelled" {
				s.mu.Unlock()
				continue
			}
			ctx, cancel := context.WithCancel(s.ctx)
			st.cancel = cancel
			st.job.Status = "running"
			st.job.Message = "Rendering bozza"
			err := s.persistJob(st)
			snapshot := st.snapshot
			s.mu.Unlock()
			if err != nil {
				cancel()
				s.finishJob(id, "failed", err)
				continue
			}
			assets, err := s.projectAssetMap(snapshot)
			tmp := filepath.Join(s.exportDir, id+".pending.zip")
			final := filepath.Join(s.exportDir, id+".zip")
			if err == nil {
				err = engine.Render(ctx, snapshot, assets, s.assetDir, tmp, func(progress float64, message string) {
					s.mu.Lock()
					defer s.mu.Unlock()
					if st.job.Status == "cancelled" {
						return
					}
					st.job.Progress = progress
					st.job.Message = message
					if e := s.persistJob(st); e != nil {
						log.Printf("job persistence error: %v", e)
					}
				})
			}
			if err == nil {
				err = ctx.Err()
			}
			// Publish and cancellation are serialized. A cancelled job can never acquire a download URL.
			s.mu.Lock()
			if st.job.Status == "cancelled" || errors.Is(err, context.Canceled) {
				st.job.Status = "cancelled"
				st.job.Message = "Annullato"
				st.job.DownloadURL = ""
			} else if err != nil {
				st.job.Status = "failed"
				st.job.Error = err.Error()
				st.job.Message = "Export fallito"
			} else if err = os.Rename(tmp, final); err != nil {
				st.job.Status = "failed"
				st.job.Error = err.Error()
				st.job.Message = "Pubblicazione export fallita"
			} else {
				st.job.Status = "completed"
				st.job.Progress = 1
				st.job.Message = "Bozza pronta"
				st.job.DownloadURL = "/api/jobs/" + id + "/download"
			}
			st.cancel = nil
			if e := s.persistJob(st); e != nil {
				log.Printf("job persistence error: %v", e)
			}
			s.mu.Unlock()
			cancel()
			os.Remove(tmp)
		}
	}
}
func (s *Server) finishJob(id, status string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.jobs[id]
	st.job.Status = status
	st.job.Error = err.Error()
	st.job.Message = "Export fallito"
	if e := s.persistJob(st); e != nil {
		log.Printf("job persistence error: %v", e)
	}
}
func (s *Server) getJob(id string) (model.Job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.jobs[id]
	if !ok {
		return model.Job{}, false
	}
	return st.job, true
}
func (s *Server) job(w http.ResponseWriter, r *http.Request) {
	j, ok := s.getJob(r.PathValue("id"))
	if !ok {
		failure(w, errNotFound)
		return
	}
	jsonResponse(w, 200, j)
}
func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.jobs[r.PathValue("id")]
	if !ok {
		failure(w, errNotFound)
		return
	}
	if st.job.Status == "queued" || st.job.Status == "running" {
		st.job.Status = "cancelled"
		st.job.Message = "Annullato"
		if st.cancel != nil {
			st.cancel()
		}
		if err := s.persistJob(st); err != nil {
			failure(w, err)
			return
		}
	}
	jsonResponse(w, 200, st.job)
}
func (s *Server) jobEvents(w http.ResponseWriter, r *http.Request) {
	j, ok := s.getJob(r.PathValue("id"))
	if !ok {
		failure(w, errNotFound)
		return
	}
	f, ok := w.(http.Flusher)
	if !ok {
		fail(w, 500, "stream_unavailable", "SSE unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		b, _ := json.Marshal(j)
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return
		}
		f.Flush()
		if j.Status == "completed" || j.Status == "cancelled" || j.Status == "failed" {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		}
		j, ok = s.getJob(j.ID)
		if !ok {
			return
		}
	}
}
func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	j, ok := s.getJob(r.PathValue("id"))
	if !ok {
		failure(w, errNotFound)
		return
	}
	if j.Status != "completed" {
		fail(w, 409, "job_not_ready", "Export is not completed")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="lorebound-`+j.ID+`.zip"`)
	http.ServeFile(w, r, filepath.Join(s.exportDir, j.ID+".zip"))
}

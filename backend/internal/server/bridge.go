package server

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/heph2/lorebound-print-studio/backend/internal/engine"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

var errBridgeTransition = errors.New("invalid bridge job transition")

func bridgeConflict(message string) error { return fmt.Errorf("%w: %s", errBridgeTransition, message) }
func bridgeFailure(w http.ResponseWriter, err error) {
	if errors.Is(err, errBridgeTransition) {
		fail(w, http.StatusConflict, "job_conflict", err.Error())
		return
	}
	failure(w, err)
}

func boundedBridgeText(value string, maximum int, nonempty bool) bool {
	return utf8.ValidString(value) && len(value) <= maximum && (!nonempty || strings.TrimSpace(value) != "") && strings.IndexFunc(value, unicode.IsControl) < 0
}

func (s *Server) bridgeRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/bridges", s.bridges)
	m.HandleFunc("POST /api/bridges", s.bridges)
	m.HandleFunc("DELETE /api/bridges/{id}", s.revokeBridge)
	m.HandleFunc("GET /api/bridges/{id}/jobs", s.bridgeJobs)
	m.HandleFunc("POST /api/bridges/{id}/scan", s.createBridgeJob)
	m.HandleFunc("POST /api/bridges/{id}/probe", s.createBridgeJob)
	m.HandleFunc("POST /api/bridges/{id}/prepare", s.createBridgeJob)
	m.HandleFunc("GET /api/cut-jobs/{id}", s.cutJob)
	m.HandleFunc("POST /api/cut-jobs/{id}/confirm", s.confirmCutJob)
	m.HandleFunc("POST /api/cut-jobs/{id}/cancel", s.cancelCutJob)
	m.HandleFunc("POST /api/bridge-agent/poll", s.pollBridge)
	m.HandleFunc("GET /api/bridge-agent/jobs/{id}", s.agentCutJob)
	m.HandleFunc("POST /api/bridge-agent/jobs/{id}/events", s.bridgeJobEvent)
}

func (s *Server) bridges(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		rows, err := s.db.Query("SELECT " + bridgeColumns + " FROM bridges ORDER BY rowid DESC")
		if err != nil {
			bridgeFailure(w, err)
			return
		}
		defer rows.Close()
		bridges := []Bridge{}
		for rows.Next() {
			bridge, err := scanBridge(rows)
			if err != nil {
				bridgeFailure(w, err)
				return
			}
			bridges = append(bridges, bridge)
		}
		if err = rows.Err(); err != nil {
			bridgeFailure(w, err)
			return
		}
		jsonResponse(w, http.StatusOK, bridges)
		return
	}
	var input struct {
		Name string `json:"name"`
	}
	if err := decode(r, &input); err != nil {
		bridgeFailure(w, err)
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if !boundedBridgeText(input.Name, 200, true) {
		failure(w, errors.New("bridge name must contain 1..200 UTF-8 bytes without control characters"))
		return
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		fail(w, 500, "pair_failed", "could not generate bridge credentials")
		return
	}
	token := "lbs_bridge_" + base64.RawURLEncoding.EncodeToString(secret[:])
	bridge := Bridge{ID: uuid.NewString(), Name: input.Name}
	if _, err := s.db.Exec("INSERT INTO bridges(id,name,token_hash) VALUES(?,?,?)", bridge.ID, bridge.Name, bridgeTokenHash(token)); err != nil {
		bridgeFailure(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, struct {
		Bridge Bridge `json:"bridge"`
		Token  string `json:"token"`
	}{bridge, token})
}

func (s *Server) revokeBridge(w http.ResponseWriter, r *http.Request) {
	tx, err := s.db.Begin()
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	defer tx.Rollback()
	bridge, err := scanBridge(tx.QueryRow("SELECT "+bridgeColumns+" FROM bridges WHERE id=?", r.PathValue("id")))
	if err == nil {
		_, err = tx.Exec("UPDATE bridges SET revoked=1,armed=0 WHERE id=?", bridge.ID)
	}
	if err == nil {
		_, err = tx.Exec("UPDATE cut_jobs SET status='cancelled',message='Bridge revoked before dispatch' WHERE bridge_id=? AND status IN ('prepared','queued')", bridge.ID)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) bridgeJobs(w http.ResponseWriter, r *http.Request) {
	if _, err := s.getBridge(r.PathValue("id")); err != nil {
		bridgeFailure(w, err)
		return
	}
	if err := expireCutJobs(s.db); err != nil {
		bridgeFailure(w, err)
		return
	}
	rows, err := s.db.Query("SELECT "+cutJobColumns+" FROM cut_jobs WHERE bridge_id=? ORDER BY rowid DESC LIMIT 50", r.PathValue("id"))
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	defer rows.Close()
	jobs := []CutJob{}
	for rows.Next() {
		job, err := scanCutJob(rows)
		if err != nil {
			bridgeFailure(w, err)
			return
		}
		jobs = append(jobs, job)
	}
	if err = rows.Err(); err != nil {
		bridgeFailure(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, jobs)
}

func savedCutProject(tx *sql.Tx, id string, revision int) (model.Project, error) {
	var raw []byte
	var current int
	var p model.Project
	err := tx.QueryRow("SELECT revision,document FROM projects WHERE id=?", id).Scan(&current, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return p, errNotFound
	}
	if err != nil {
		return p, err
	}
	if current != revision {
		return p, errConflict
	}
	if err = json.Unmarshal(raw, &p); err != nil {
		return p, err
	}
	if p.Revision != current || p.Archived || p.Profile.Jig == "" {
		return p, bridgeConflict("project must be a current, non-archived jig pre-cut project")
	}
	return p, nil
}

func (s *Server) createBridgeJob(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	var device *engine.CutDevice
	var transport string
	var projectID string
	var revision, sheet int
	var settings engine.CutSettings
	switch kind {
	case "scan":
		var input struct {
			Transport string `json:"transport"`
		}
		if err := decode(r, &input); err != nil {
			bridgeFailure(w, err)
			return
		}
		if input.Transport != "ble" && input.Transport != "bluetooth" {
			failure(w, errors.New("transport must be ble or bluetooth"))
			return
		}
		transport = input.Transport
	case "probe":
		var input struct {
			Device *engine.CutDevice `json:"device"`
		}
		if err := decode(r, &input); err != nil {
			bridgeFailure(w, err)
			return
		}
		device = input.Device
	case "prepare":
		var input struct {
			ProjectID string             `json:"project_id"`
			Revision  int                `json:"revision"`
			CutSheet  int                `json:"cut_sheet"`
			Device    *engine.CutDevice  `json:"device"`
			Settings  engine.CutSettings `json:"settings"`
		}
		if err := decode(r, &input); err != nil {
			bridgeFailure(w, err)
			return
		}
		projectID, revision, sheet, device, settings = input.ProjectID, input.Revision, input.CutSheet, input.Device, input.Settings
	}
	if kind != "scan" {
		if device == nil {
			failure(w, errors.New("device is required"))
			return
		}
		if err := engine.ValidateCutDevice(*device); err != nil {
			bridgeFailure(w, err)
			return
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	defer tx.Rollback()
	bridge, err := scanBridge(tx.QueryRow("SELECT "+bridgeColumns+" FROM bridges WHERE id=?", r.PathValue("id")))
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	if bridge.Revoked {
		bridgeFailure(w, bridgeConflict("bridge is revoked; pair a new bridge"))
		return
	}
	created := time.Now().UTC()
	job := CutJob{ID: uuid.NewString(), BridgeID: bridge.ID, Kind: kind, Status: "queued", CreatedAt: created.Format(time.RFC3339Nano), ExpiresAt: created.Add(bridgeJobLifetime).Format(time.RFC3339Nano), Device: device, Transport: transport}
	status := http.StatusAccepted
	if kind == "prepare" {
		project, err := savedCutProject(tx, projectID, revision)
		if err != nil {
			bridgeFailure(w, err)
			return
		}
		plan, err := engine.BuildCutPlan(project, sheet, *device, settings)
		if err != nil {
			bridgeFailure(w, err)
			return
		}
		raw, err := json.Marshal(plan)
		if err != nil {
			bridgeFailure(w, err)
			return
		}
		sum := sha256.Sum256(raw)
		job.Kind, job.Status, job.Payload, job.PayloadJSON, job.PayloadSHA256 = "cut", "prepared", &plan, string(raw), hex.EncodeToString(sum[:])
		status = http.StatusCreated
	}
	if err = insertCutJob(tx, job); err == nil {
		err = tx.Commit()
	}
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	jsonResponse(w, status, job)
}

func (s *Server) cutJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.getCutJob(r.PathValue("id"))
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, job)
}

func (s *Server) confirmCutJob(w http.ResponseWriter, r *http.Request) {
	var input struct {
		PayloadSHA256 string `json:"payload_sha256"`
		Confirm       bool   `json:"confirm"`
	}
	if err := decode(r, &input); err != nil {
		bridgeFailure(w, err)
		return
	}
	if !input.Confirm || !hashPattern.MatchString(input.PayloadSHA256) {
		failure(w, errors.New("explicit confirmation and payload_sha256 are required"))
		return
	}
	// Persist expiry outside the transaction even when the confirmation fails.
	if err := expireCutJobs(s.db); err != nil {
		bridgeFailure(w, err)
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	defer tx.Rollback()
	job, err := scanCutJob(tx.QueryRow("SELECT "+cutJobColumns+" FROM cut_jobs WHERE id=?", r.PathValue("id")))
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	if job.Kind != "cut" || job.Status != "prepared" || job.Payload == nil || job.PayloadSHA256 != input.PayloadSHA256 {
		bridgeFailure(w, bridgeConflict("plan must be prepared, unexpired and match the confirmed hash; repeated confirmation is not allowed"))
		return
	}
	bridge, err := scanBridge(tx.QueryRow("SELECT "+bridgeColumns+" FROM bridges WHERE id=?", job.BridgeID))
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	if !bridge.Online || !bridge.Armed || !sameCutDevice(bridge.Device, job.Device) {
		bridgeFailure(w, bridgeConflict("bridge must be online and armed for the plan's selected device"))
		return
	}
	if _, err = savedCutProject(tx, job.Payload.ProjectID, job.Payload.Revision); err != nil {
		bridgeFailure(w, err)
		return
	}
	result, err := tx.Exec("UPDATE cut_jobs SET status='queued' WHERE id=? AND status='prepared' AND expires_unix>?", job.ID, time.Now().UnixMilli())
	if err == nil {
		var changed int64
		changed, err = result.RowsAffected()
		if err == nil && changed != 1 {
			err = bridgeConflict("plan expired or was already confirmed")
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	job.Status = "queued"
	jsonResponse(w, http.StatusAccepted, job)
}

func (s *Server) cancelCutJob(w http.ResponseWriter, r *http.Request) {
	var input struct{}
	if err := decode(r, &input); err != nil {
		bridgeFailure(w, err)
		return
	}
	if err := expireCutJobs(s.db); err != nil {
		bridgeFailure(w, err)
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	defer tx.Rollback()
	job, err := scanCutJob(tx.QueryRow("SELECT "+cutJobColumns+" FROM cut_jobs WHERE id=?", r.PathValue("id")))
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	if job.Status != "prepared" && job.Status != "queued" {
		bridgeFailure(w, bridgeConflict("only undispatched jobs can be cancelled; for an in-flight cut use the machine's physical Pause/Cancel button"))
		return
	}
	job.Status, job.Message = "cancelled", "Cancelled before dispatch"
	if _, err = tx.Exec("UPDATE cut_jobs SET status=?,message=? WHERE id=?", job.Status, job.Message, job.ID); err == nil {
		err = tx.Commit()
	}
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, job)
}

func sameCutDevice(a, b *engine.CutDevice) bool {
	return a != nil && b != nil && a.ID == b.ID && a.Transport == b.Transport
}

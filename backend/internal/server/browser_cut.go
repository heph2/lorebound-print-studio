package server

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/heph2/lorebound-print-studio/backend/internal/engine"
)

const browserSessionHeader = "X-LBS-Cutter-Session"
const browserTokenPrefix = "lbs_browser_"

var errBrowserCapability = errors.New("an active browser cutter session capability is required")
var browserFirmwarePattern = regexp.MustCompile(`(?i)^CAMEO\s+5(?:\s+(?:ALPHA(?:\s+PLUS)?|PLUS))?\s+V[0-9]+(?:\.[0-9]+)+(?:\s*)$`)

func validBrowserFirmware(firmware string) bool {
	if !boundedBridgeText(firmware, 96, true) {
		return false
	}
	for i := range firmware {
		if firmware[i] > 127 {
			return false
		}
	}
	return browserFirmwarePattern.MatchString(firmware)
}

func browserCutFailure(w http.ResponseWriter, err error) {
	if errors.Is(err, errBrowserCapability) {
		fail(w, http.StatusUnauthorized, "cutter_session_required", errBrowserCapability.Error())
		return
	}
	bridgeFailure(w, err)
}

func (s *Server) browserCutRoutes(m *http.ServeMux) {
	m.HandleFunc("POST /api/browser-cutter/sessions", s.createBrowserSession)
	m.HandleFunc("POST /api/browser-cutter/sessions/{id}/close", s.closeBrowserSession)
	m.HandleFunc("POST /api/browser-cutter/sessions/{id}/prepare", s.prepareBrowserCut)
	m.HandleFunc("GET /api/browser-cut-jobs", s.browserCutJobs)
	m.HandleFunc("GET /api/browser-cut-jobs/{id}", s.browserCutJob)
	m.HandleFunc("POST /api/browser-cut-jobs/{id}/start", s.startBrowserCut)
	m.HandleFunc("POST /api/browser-cut-jobs/{id}/events", s.browserCutEvent)
	m.HandleFunc("POST /api/browser-cut-jobs/{id}/cancel", s.cancelBrowserCut)
	m.HandleFunc("POST /api/browser-cut-jobs/{id}/abandon", s.abandonBrowserCut)
}

func authenticateBrowserSession(tx *sql.Tx, r *http.Request, expectedID string) (BrowserCutSession, error) {
	values := r.Header.Values(browserSessionHeader)
	if len(values) != 1 || len(values[0]) != len(browserTokenPrefix)+43 || !strings.HasPrefix(values[0], browserTokenPrefix) {
		return BrowserCutSession{}, errBrowserCapability
	}
	token := values[0]
	secret, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, browserTokenPrefix))
	if err != nil || len(secret) != 32 || browserTokenPrefix+base64.RawURLEncoding.EncodeToString(secret) != token {
		return BrowserCutSession{}, errBrowserCapability
	}
	session, err := scanBrowserSession(tx.QueryRow("SELECT "+browserSessionColumns+" FROM browser_cut_sessions WHERE token_hash=? AND closed=0 AND expires_unix>?", browserSessionTokenHash(token), time.Now().UnixMilli()))
	if errors.Is(err, errNotFound) || (err == nil && expectedID != "" && expectedID != session.ID) {
		return BrowserCutSession{}, errBrowserCapability
	}
	return session, err
}

func (s *Server) createBrowserSession(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Device   engine.CutDevice `json:"device"`
		Firmware string           `json:"firmware"`
	}
	if err := decode(r, &input); err != nil {
		browserCutFailure(w, err)
		return
	}
	if err := engine.ValidateCutDevice(input.Device); err != nil {
		browserCutFailure(w, err)
		return
	}
	if input.Device.Transport != "ble" || strings.Contains(input.Device.ID, browserTokenPrefix) || strings.Contains(input.Device.Name, browserTokenPrefix) || !validBrowserFirmware(input.Firmware) {
		browserCutFailure(w, errors.New("browser cutting requires an opaque BLE device identifier and a bounded Cameo 5 family firmware version"))
		return
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		fail(w, http.StatusInternalServerError, "session_failed", "could not generate cutter session credentials")
		return
	}
	token := browserTokenPrefix + base64.RawURLEncoding.EncodeToString(secret[:])
	expires := time.Now().UTC().Add(browserSessionLifetime)
	session := BrowserCutSession{ID: uuid.NewString(), Device: input.Device, Firmware: input.Firmware, ExpiresAt: expires.Format(time.RFC3339Nano)}
	device, err := json.Marshal(session.Device)
	if err == nil {
		_, err = s.db.Exec("INSERT INTO browser_cut_sessions(id,token_hash,device_json,firmware,expires_at,expires_unix) VALUES(?,?,?,?,?,?)", session.ID, browserSessionTokenHash(token), string(device), session.Firmware, session.ExpiresAt, expires.UnixMilli())
	}
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, struct {
		Session BrowserCutSession `json:"session"`
		Token   string            `json:"token"`
	}{session, token})
}

func (s *Server) closeBrowserSession(w http.ResponseWriter, r *http.Request) {
	var input struct{}
	if err := decode(r, &input); err != nil {
		browserCutFailure(w, err)
		return
	}
	if err := s.expireBrowserCuts(); err != nil {
		browserCutFailure(w, err)
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	defer tx.Rollback()
	session, err := authenticateBrowserSession(tx, r, r.PathValue("id"))
	if err == nil {
		_, err = tx.Exec("UPDATE browser_cut_sessions SET closed=1 WHERE id=?", session.ID)
	}
	if err == nil {
		err = expireBrowserCuts(tx)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) prepareBrowserCut(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ProjectID string             `json:"project_id"`
		Revision  int                `json:"revision"`
		CutSheet  int                `json:"cut_sheet"`
		Settings  engine.CutSettings `json:"settings"`
	}
	if err := decode(r, &input); err != nil {
		browserCutFailure(w, err)
		return
	}
	if err := s.expireBrowserCuts(); err != nil {
		browserCutFailure(w, err)
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	defer tx.Rollback()
	session, err := authenticateBrowserSession(tx, r, r.PathValue("id"))
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	project, err := savedCutProject(tx, input.ProjectID, input.Revision)
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	plan, err := engine.BuildCutPlan(project, input.CutSheet, session.Device, input.Settings)
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	created := time.Now().UTC()
	sum := sha256.Sum256(raw)
	job := BrowserCutJob{ID: uuid.NewString(), SessionID: session.ID, Kind: "cut", Status: "prepared", CreatedAt: created.Format(time.RFC3339Nano), ExpiresAt: created.Add(bridgeJobLifetime).Format(time.RFC3339Nano), PayloadSHA256: hex.EncodeToString(sum[:]), PayloadJSON: string(raw), Payload: &plan, Device: &session.Device, Result: json.RawMessage("null")}
	if _, err = authenticateBrowserSession(tx, r, session.ID); err == nil {
		err = insertBrowserCutJob(tx, job)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, job)
}

func (s *Server) browserCutJobs(w http.ResponseWriter, r *http.Request) {
	if err := s.expireBrowserCuts(); err != nil {
		browserCutFailure(w, err)
		return
	}
	rows, err := s.db.Query("SELECT " + browserCutJobColumns + " FROM browser_cut_jobs ORDER BY rowid DESC LIMIT 50")
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	defer rows.Close()
	jobs := []BrowserCutJob{}
	for rows.Next() {
		job, err := scanBrowserCutJob(rows)
		if err != nil {
			browserCutFailure(w, err)
			return
		}
		jobs = append(jobs, job)
	}
	if err = rows.Err(); err != nil {
		browserCutFailure(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, jobs)
}

func (s *Server) browserCutJob(w http.ResponseWriter, r *http.Request) {
	if err := s.expireBrowserCuts(); err != nil {
		browserCutFailure(w, err)
		return
	}
	job, err := scanBrowserCutJob(s.db.QueryRow("SELECT "+browserCutJobColumns+" FROM browser_cut_jobs WHERE id=?", r.PathValue("id")))
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, job)
}

func (s *Server) startBrowserCut(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Confirm       bool   `json:"confirm"`
		PayloadSHA256 string `json:"payload_sha256"`
	}
	if err := decode(r, &input); err != nil {
		browserCutFailure(w, err)
		return
	}
	if !input.Confirm || !hashPattern.MatchString(input.PayloadSHA256) {
		browserCutFailure(w, errors.New("explicit confirmation and payload_sha256 are required"))
		return
	}
	if err := s.expireBrowserCuts(); err != nil {
		browserCutFailure(w, err)
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	defer tx.Rollback()
	session, err := authenticateBrowserSession(tx, r, "")
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	job, err := scanBrowserCutJob(tx.QueryRow("SELECT "+browserCutJobColumns+" FROM browser_cut_jobs WHERE id=? AND session_id=?", r.PathValue("id"), session.ID))
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	sum := sha256.Sum256([]byte(job.PayloadJSON))
	if job.Status != "prepared" || job.Payload == nil || job.PayloadSHA256 != input.PayloadSHA256 || job.PayloadSHA256 != hex.EncodeToString(sum[:]) || !sameCutDevice(job.Device, &session.Device) || job.Payload.Device != session.Device {
		browserCutFailure(w, bridgeConflict("plan must be prepared, unexpired and match this session and the confirmed hash; repeated start is not allowed"))
		return
	}
	if _, err = savedCutProject(tx, job.Payload.ProjectID, job.Payload.Revision); err != nil {
		browserCutFailure(w, err)
		return
	}
	result, err := tx.Exec(`UPDATE browser_cut_jobs SET status='running' WHERE id=? AND status='prepared' AND expires_unix>?
 AND EXISTS (SELECT 1 FROM browser_cut_sessions WHERE id=? AND closed=0 AND expires_unix>?)
 AND NOT EXISTS (SELECT 1 FROM browser_cut_jobs WHERE session_id=? AND status='running')`, job.ID, time.Now().UnixMilli(), session.ID, time.Now().UnixMilli(), session.ID)
	if err == nil {
		var changed int64
		changed, err = result.RowsAffected()
		if err == nil && changed != 1 {
			err = bridgeConflict("plan or session expired, start already acknowledged, or this session already has a running cut")
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	// The durable ACK precedes all browser-side device activity. Lost responses
	// remain running until explicit uncertainty recovery, never a second start.
	job.Status = "running"
	jsonResponse(w, http.StatusAccepted, job)
}

func validateBrowserCutResult(status string, raw json.RawMessage, session BrowserCutSession) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		if status == "completed" {
			return errors.New("completion requires the device result")
		}
		return nil
	}
	if status != "completed" || len(raw) > 32768 || trimmed[0] != '{' {
		return errors.New("only completed status accepts a bounded device result object")
	}
	var result struct {
		Model    string `json:"model"`
		Firmware string `json:"firmware"`
		Status   string `json:"status"`
	}
	if err := decodeBridgeResult(raw, &result); err != nil {
		return err
	}
	if !boundedBridgeText(result.Model, 256, true) || !cameo5ResultModel.MatchString(result.Model) || !validBrowserFirmware(result.Firmware) || result.Firmware != session.Firmware || result.Status != "ready" {
		return errors.New("cut completion requires this session's Cameo 5 firmware, a supported model and physical ready status")
	}
	return nil
}

func (s *Server) browserCutEvent(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Status  string          `json:"status"`
		Message string          `json:"message"`
		Result  json.RawMessage `json:"result"`
	}
	if err := decode(r, &input); err != nil {
		browserCutFailure(w, err)
		return
	}
	if !boundedBridgeText(input.Message, 1024, false) || strings.Contains(input.Message, browserTokenPrefix) {
		browserCutFailure(w, errors.New("message must be bounded and must not contain credentials"))
		return
	}
	if err := s.expireBrowserCuts(); err != nil {
		browserCutFailure(w, err)
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	defer tx.Rollback()
	session, err := authenticateBrowserSession(tx, r, "")
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	job, err := scanBrowserCutJob(tx.QueryRow("SELECT "+browserCutJobColumns+" FROM browser_cut_jobs WHERE id=? AND session_id=?", r.PathValue("id"), session.ID))
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	if job.Status != "running" || (input.Status != "completed" && input.Status != "failed" && input.Status != "uncertain") {
		browserCutFailure(w, bridgeConflict("events may only finish a running cut; no terminal job may be restarted"))
		return
	}
	if err = validateBrowserCutResult(input.Status, input.Result, session); err != nil {
		browserCutFailure(w, err)
		return
	}
	if len(input.Result) == 0 {
		input.Result = json.RawMessage("null")
	}
	job.Status, job.Message, job.Result = input.Status, input.Message, input.Result
	if _, err = authenticateBrowserSession(tx, r, session.ID); err == nil {
		_, err = tx.Exec("UPDATE browser_cut_jobs SET status=?,message=?,result_json=? WHERE id=? AND status='running'", job.Status, job.Message, string(job.Result), job.ID)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, job)
}

func (s *Server) cancelBrowserCut(w http.ResponseWriter, r *http.Request) {
	s.recordBrowserCutRecovery(w, r, false)
}

func (s *Server) abandonBrowserCut(w http.ResponseWriter, r *http.Request) {
	s.recordBrowserCutRecovery(w, r, true)
}

func (s *Server) recordBrowserCutRecovery(w http.ResponseWriter, r *http.Request, abandon bool) {
	var input struct{}
	if err := decode(r, &input); err != nil {
		browserCutFailure(w, err)
		return
	}
	if err := s.expireBrowserCuts(); err != nil {
		browserCutFailure(w, err)
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	defer tx.Rollback()
	job, err := scanBrowserCutJob(tx.QueryRow("SELECT "+browserCutJobColumns+" FROM browser_cut_jobs WHERE id=?", r.PathValue("id")))
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	if abandon {
		if job.Status == "prepared" {
			browserCutFailure(w, bridgeConflict("a prepared plan must be cancelled, not abandoned"))
			return
		}
		if job.Status == "running" {
			job.Status, job.Message = "uncertain", "Browser cut abandoned after start ACK; check the machine and use its physical Pause/Cancel button if needed. This records uncertainty, not physical cancellation"
		}
	} else {
		if job.Status != "prepared" {
			browserCutFailure(w, bridgeConflict("only prepared plans can be cancelled; for an in-flight cut use the machine's physical Pause/Cancel button"))
			return
		}
		job.Status, job.Message = "cancelled", "Cancelled before browser start ACK"
	}
	if _, err = tx.Exec("UPDATE browser_cut_jobs SET status=?,message=? WHERE id=?", job.Status, job.Message, job.ID); err == nil {
		err = tx.Commit()
	}
	if err != nil {
		browserCutFailure(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, job)
}

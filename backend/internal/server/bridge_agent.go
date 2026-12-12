package server

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/heph2/lorebound-print-studio/backend/internal/engine"
)

func (s *Server) authenticateBridge(w http.ResponseWriter, r *http.Request) (Bridge, string, bool) {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		fail(w, 401, "bridge_auth", "a bridge Bearer token is required")
		return Bridge{}, "", false
	}
	parts := strings.Fields(values[0])
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || !strings.HasPrefix(parts[1], "lbs_bridge_") || len(parts[1]) != 54 {
		fail(w, 401, "bridge_auth", "invalid bridge credentials")
		return Bridge{}, "", false
	}
	bridge, err := scanBridge(s.db.QueryRow("SELECT "+bridgeColumns+" FROM bridges WHERE token_hash=? AND revoked=0", bridgeTokenHash(parts[1])))
	if err != nil {
		fail(w, 401, "bridge_auth", "invalid or revoked bridge credentials")
		return Bridge{}, "", false
	}
	return bridge, parts[1], true
}

func (s *Server) agentCutJob(w http.ResponseWriter, r *http.Request) {
	bridge, _, ok := s.authenticateBridge(w, r)
	if !ok {
		return
	}
	job, err := scanCutJob(s.db.QueryRow("SELECT "+cutJobColumns+" FROM cut_jobs WHERE id=? AND bridge_id=?", r.PathValue("id"), bridge.ID))
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, job)
}

func liveBridge(tx *sql.Tx, id string) error {
	var found string
	if err := tx.QueryRow("SELECT id FROM bridges WHERE id=? AND revoked=0", id).Scan(&found); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return bridgeConflict("bridge has been revoked")
		}
		return err
	}
	return nil
}

func (s *Server) pollBridge(w http.ResponseWriter, r *http.Request) {
	bridge, token, ok := s.authenticateBridge(w, r)
	if !ok {
		return
	}
	var input struct {
		Armed   bool              `json:"armed"`
		BusyJob string            `json:"busy_job"`
		Device  *engine.CutDevice `json:"device"`
	}
	if err := decode(r, &input); err != nil {
		bridgeFailure(w, err)
		return
	}
	if input.BusyJob != "" {
		if _, err := uuid.Parse(input.BusyJob); err != nil {
			failure(w, errors.New("busy_job must be empty or a job UUID"))
			return
		}
	}
	if input.Armed && input.Device == nil {
		failure(w, errors.New("arming requires an explicitly selected device"))
		return
	}
	if input.Device != nil {
		if err := engine.ValidateCutDevice(*input.Device); err != nil {
			bridgeFailure(w, err)
			return
		}
		if strings.Contains(input.Device.ID, token) || strings.Contains(input.Device.Name, token) {
			failure(w, errors.New("credentials cannot be stored as device data"))
			return
		}
	}
	device, err := json.Marshal(input.Device)
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	defer tx.Rollback()
	if err = liveBridge(tx, bridge.ID); err != nil {
		bridgeFailure(w, err)
		return
	}
	if err = expireCutJobs(tx); err != nil {
		bridgeFailure(w, err)
		return
	}
	if _, err = tx.Exec("UPDATE bridges SET last_seen=?,armed=?,device_json=? WHERE id=?", now(), input.Armed, string(device), bridge.ID); err != nil {
		bridgeFailure(w, err)
		return
	}
	var active int
	if err = tx.QueryRow("SELECT count(*) FROM cut_jobs WHERE bridge_id=? AND status IN ('claimed','running')", bridge.ID).Scan(&active); err != nil {
		bridgeFailure(w, err)
		return
	}
	var claimed *CutJob
	if active == 0 && input.BusyJob == "" {
		// Fully close rows before writes on SQLite's single connection.
		rows, err := tx.Query("SELECT "+cutJobColumns+" FROM cut_jobs WHERE bridge_id=? AND status='queued' ORDER BY rowid", bridge.ID)
		if err != nil {
			bridgeFailure(w, err)
			return
		}
		jobs := []CutJob{}
		for rows.Next() {
			job, err := scanCutJob(rows)
			if err != nil {
				rows.Close()
				bridgeFailure(w, err)
				return
			}
			jobs = append(jobs, job)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			bridgeFailure(w, err)
			return
		}
		for _, job := range jobs {
			if job.Kind == "cut" {
				if !input.Armed || !sameCutDevice(input.Device, job.Device) {
					continue
				}
				if job.Payload == nil {
					bridgeFailure(w, errors.New("stored cut payload is missing"))
					return
				}
				if _, err = savedCutProject(tx, job.Payload.ProjectID, job.Payload.Revision); err != nil {
					if !errors.Is(err, errConflict) && !errors.Is(err, errNotFound) && !errors.Is(err, errBridgeTransition) {
						bridgeFailure(w, err)
						return
					}
					if _, err = tx.Exec("UPDATE cut_jobs SET status='cancelled',message='Project changed after confirmation; prepare and confirm a new plan' WHERE id=?", job.ID); err != nil {
						bridgeFailure(w, err)
						return
					}
					continue
				}
			}
			result, err := tx.Exec("UPDATE cut_jobs SET status='claimed' WHERE id=? AND status='queued' AND expires_unix>?", job.ID, time.Now().UnixMilli())
			if err != nil {
				bridgeFailure(w, err)
				return
			}
			changed, err := result.RowsAffected()
			if err != nil {
				bridgeFailure(w, err)
				return
			}
			if changed != 1 {
				continue
			}
			job.Status = "claimed"
			claimed = &job
			break
		}
	}
	if err = tx.Commit(); err != nil {
		bridgeFailure(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, struct {
		BridgeID string  `json:"bridge_id"`
		Job      *CutJob `json:"job"`
	}{bridge.ID, claimed})
}

func decodeBridgeResult(raw json.RawMessage, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("one result object is required")
	}
	return nil
}

var cameo5ResultModel = regexp.MustCompile(`(?i)^(silhouette[ _-]?)?cameo[ _-]?5([ _-]?(plus|alpha([ _-]?plus)?))?$`)

func validateBridgeResult(job CutJob, status string, raw json.RawMessage, token string) error {
	isNull := len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
	if isNull {
		if status == "completed" {
			return errors.New("completion requires the device result")
		}
		return nil
	}
	if status != "completed" {
		return errors.New("result is accepted only with completed status")
	}
	if len(raw) > 32768 || len(bytes.TrimSpace(raw)) == 0 || bytes.TrimSpace(raw)[0] != '{' {
		return errors.New("result must be a bounded object")
	}
	if job.Kind == "scan" {
		var result struct {
			Devices *[]engine.CutDevice `json:"devices"`
		}
		if err := decodeBridgeResult(raw, &result); err != nil {
			return err
		}
		if result.Devices == nil || len(*result.Devices) > 64 {
			return errors.New("scan requires at most 64 devices")
		}
		for _, device := range *result.Devices {
			if err := engine.ValidateCutDevice(device); err != nil {
				return err
			}
			if strings.Contains(device.ID, token) || strings.Contains(device.Name, token) {
				return errors.New("credentials cannot be stored in results")
			}
			if device.Transport != job.Transport {
				return errors.New("scan result transport does not match request")
			}
		}
		return nil
	}
	var result struct {
		Model    string `json:"model"`
		Firmware string `json:"firmware"`
		Status   string `json:"status"`
	}
	if err := decodeBridgeResult(raw, &result); err != nil {
		return err
	}
	if !boundedBridgeText(result.Model, 256, true) || !boundedBridgeText(result.Firmware, 256, true) || !boundedBridgeText(result.Status, 256, true) {
		return errors.New("model, firmware and status must be nonempty bounded strings")
	}
	if strings.Contains(result.Model, token) || strings.Contains(result.Firmware, token) || strings.Contains(result.Status, token) {
		return errors.New("credentials cannot be stored in results")
	}
	if job.Kind == "cut" && (result.Status != "ready" || !cameo5ResultModel.MatchString(result.Model)) {
		return errors.New("cut completion requires a verified Cameo 5 family model, firmware and physical ready status")
	}
	return nil
}

func (s *Server) bridgeJobEvent(w http.ResponseWriter, r *http.Request) {
	bridge, token, ok := s.authenticateBridge(w, r)
	if !ok {
		return
	}
	var input struct {
		Status  string          `json:"status"`
		Message string          `json:"message"`
		Result  json.RawMessage `json:"result"`
	}
	if err := decode(r, &input); err != nil {
		bridgeFailure(w, err)
		return
	}
	if !boundedBridgeText(input.Message, 1024, false) || strings.Contains(input.Message, token) {
		failure(w, errors.New("message must be bounded and must not contain credentials"))
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	defer tx.Rollback()
	if err = liveBridge(tx, bridge.ID); err != nil {
		bridgeFailure(w, err)
		return
	}
	job, err := scanCutJob(tx.QueryRow("SELECT "+cutJobColumns+" FROM cut_jobs WHERE id=? AND bridge_id=?", r.PathValue("id"), bridge.ID))
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	allowed := (job.Status == "claimed" && (input.Status == "running" || input.Status == "failed" || input.Status == "uncertain")) || (job.Status == "running" && (input.Status == "completed" || input.Status == "failed" || input.Status == "uncertain"))
	if !allowed {
		bridgeFailure(w, bridgeConflict("events must advance an active job; ACK running before device activity, and report uncertain after any device interaction"))
		return
	}
	if err = validateBridgeResult(job, input.Status, input.Result, token); err != nil {
		bridgeFailure(w, err)
		return
	}
	if len(input.Result) == 0 {
		input.Result = json.RawMessage("null")
	}
	job.Status, job.Message, job.Result = input.Status, input.Message, input.Result
	if _, err = tx.Exec("UPDATE cut_jobs SET status=?,message=?,result_json=? WHERE id=? AND bridge_id=?", job.Status, job.Message, string(job.Result), job.ID, bridge.ID); err == nil {
		err = tx.Commit()
	}
	if err != nil {
		bridgeFailure(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, job)
}

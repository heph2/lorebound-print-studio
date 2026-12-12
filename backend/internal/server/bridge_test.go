package server

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/heph2/lorebound-print-studio/backend/internal/engine"
	"github.com/heph2/lorebound-print-studio/backend/internal/jig"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

func newBridgeServer(t *testing.T) *Server {
	t.Helper()
	s, err := New(t.TempDir(), t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func bridgeRequest(t *testing.T, s *Server, method, path, token string, body any) *httptest.ResponseRecorder {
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
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func bridgeStatus(t *testing.T, w *httptest.ResponseRecorder, status int) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("HTTP %d, want %d: %s", w.Code, status, w.Body.String())
	}
}

func pairedBridge(t *testing.T, s *Server) (Bridge, string) {
	t.Helper()
	w := request(t, s, "POST", "/api/bridges", map[string]string{"name": "Local Cameo"})
	bridgeStatus(t, w, 201)
	var paired struct {
		Bridge Bridge `json:"bridge"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &paired); err != nil {
		t.Fatal(err)
	}
	if paired.Bridge.ID == "" || len(paired.Token) != 54 || paired.Bridge.Online || paired.Bridge.Armed {
		t.Fatal("invalid pair response", paired.Bridge)
	}
	return paired.Bridge, paired.Token
}

func bridgeDevice() engine.CutDevice {
	return engine.CutDevice{ID: "AA:BB:CC:DD:EE:FF", Name: "Silhouette_Cameo5", Transport: "ble"}
}
func bridgeSettings() engine.CutSettings {
	return engine.CutSettings{Speed: 3, Force: 10, Depth: 3, Passes: 1, Tool: "autoblade", Mat: "cameo_12x12"}
}

func savedBridgeProject(t *testing.T, s *Server, quantity int) model.Project {
	t.Helper()
	p := projectResponse(t, request(t, s, "POST", "/api/projects", map[string]string{"name": "Precut bridge"}), 201)
	p.Profile.Jig = jig.ID
	p.Profile.PageWidth, p.Profile.PageHeight = 324000, 107900
	p.Profile.Margin, p.Profile.Gap = 0, 0
	p.Geometry.Bleed = 0
	p.Cards = []model.Card{{ID: uuid.NewString(), Name: "Blank", Quantity: quantity, Front: model.DefaultSide(), Back: model.DefaultSide()}}
	return projectResponse(t, request(t, s, "PATCH", "/api/projects/"+p.ID, p), 200)
}

func bridgeJobResponse(t *testing.T, w *httptest.ResponseRecorder, status int) CutJob {
	t.Helper()
	bridgeStatus(t, w, status)
	var job CutJob
	if err := json.Unmarshal(w.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	return job
}

func prepareBridgeJob(t *testing.T, s *Server, bridge Bridge, p model.Project, sheet int) CutJob {
	t.Helper()
	return bridgeJobResponse(t, request(t, s, "POST", "/api/bridges/"+bridge.ID+"/prepare", map[string]any{"project_id": p.ID, "revision": p.Revision, "cut_sheet": sheet, "device": bridgeDevice(), "settings": bridgeSettings()}), 201)
}

func pollBridgeJob(t *testing.T, s *Server, token string, armed bool, device *engine.CutDevice, busy string) *CutJob {
	t.Helper()
	w := bridgeRequest(t, s, "POST", "/api/bridge-agent/poll", token, map[string]any{"armed": armed, "busy_job": busy, "device": device})
	bridgeStatus(t, w, 200)
	var response struct {
		BridgeID string  `json:"bridge_id"`
		Job      *CutJob `json:"job"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.BridgeID == "" {
		t.Fatal("poll omitted bridge identity")
	}
	return response.Job
}

func bridgeEvent(t *testing.T, s *Server, token string, job CutJob, status string, result any) *httptest.ResponseRecorder {
	t.Helper()
	return bridgeRequest(t, s, "POST", "/api/bridge-agent/jobs/"+job.ID+"/events", token, map[string]any{"status": status, "message": "device event", "result": result})
}

func confirmBridgeJob(t *testing.T, s *Server, job CutJob) *httptest.ResponseRecorder {
	t.Helper()
	return request(t, s, "POST", "/api/cut-jobs/"+job.ID+"/confirm", map[string]any{"payload_sha256": job.PayloadSHA256, "confirm": true})
}

func TestBridgeReadOnlyDiscoveryAndConfirmedCutFlow(t *testing.T) {
	s := newBridgeServer(t)
	bridge, token := pairedBridge(t, s)
	device := bridgeDevice()
	scan := bridgeJobResponse(t, request(t, s, "POST", "/api/bridges/"+bridge.ID+"/scan", map[string]string{"transport": "ble"}), 202)
	if scan.Kind != "scan" || scan.Transport != "ble" || scan.Payload != nil || scan.PayloadJSON != "" {
		t.Fatal("scan contains a cut plan", scan)
	}
	claimed := pollBridgeJob(t, s, token, false, nil, "")
	if claimed == nil || claimed.ID != scan.ID || claimed.Status != "claimed" {
		t.Fatal("read-only scan not claimed")
	}
	bridgeStatus(t, bridgeEvent(t, s, token, scan, "completed", map[string]any{"devices": []engine.CutDevice{device}}), 409)
	bridgeStatus(t, bridgeEvent(t, s, token, scan, "running", nil), 200)
	bridgeStatus(t, bridgeEvent(t, s, token, scan, "completed", map[string]any{"devices": []engine.CutDevice{device}}), 200)
	probe := bridgeJobResponse(t, request(t, s, "POST", "/api/bridges/"+bridge.ID+"/probe", map[string]any{"device": device}), 202)
	if claimed = pollBridgeJob(t, s, token, false, nil, ""); claimed == nil || claimed.ID != probe.ID {
		t.Fatal("read-only probe not claimed")
	}
	bridgeStatus(t, bridgeEvent(t, s, token, probe, "running", nil), 200)
	bridgeStatus(t, bridgeEvent(t, s, token, probe, "completed", map[string]string{"model": "Silhouette_Cameo5", "firmware": "1.23", "status": "ready"}), 200)
	p := savedBridgeProject(t, s, 12)
	job := prepareBridgeJob(t, s, bridge, p, 2)
	if job.Kind != "cut" || job.Status != "prepared" || job.Payload == nil || len(job.Payload.Paths) != 3 || !sameCutDevice(job.Device, &device) {
		t.Fatalf("incorrect partial blank plan: %+v", job)
	}
	sum := sha256.Sum256([]byte(job.PayloadJSON))
	if job.PayloadSHA256 != hex.EncodeToString(sum[:]) {
		t.Fatal("raw JSON hash differs")
	}
	var decoded engine.CutPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &decoded); err != nil || !reflect.DeepEqual(decoded, *job.Payload) {
		t.Fatal("raw/decoded plan mismatch", err)
	}
	expires, err := time.Parse(time.RFC3339Nano, job.ExpiresAt)
	if err != nil {
		t.Fatal(err)
	}
	created, err := time.Parse(time.RFC3339Nano, job.CreatedAt)
	if err != nil || expires.Sub(created) != 120*time.Second {
		t.Fatal("cut preparation lifetime is not 120 seconds")
	}
	bridgeStatus(t, confirmBridgeJob(t, s, job), 409)
	if pollBridgeJob(t, s, token, true, &device, "") != nil {
		t.Fatal("prepared cut dispatched without confirmation")
	}
	bridgeStatus(t, request(t, s, "POST", "/api/cut-jobs/"+job.ID+"/confirm", map[string]any{"confirm": true, "payload_sha256": strings.Repeat("0", 64)}), 409)
	bridgeStatus(t, confirmBridgeJob(t, s, job), 202)
	bridgeStatus(t, confirmBridgeJob(t, s, job), 409)
	if pollBridgeJob(t, s, token, false, &device, "") != nil {
		t.Fatal("unarmed client received cut")
	}
	other := device
	other.ID = "other-host-device"
	if pollBridgeJob(t, s, token, true, &other, "") != nil {
		t.Fatal("different device received cut")
	}
	other = device
	other.Transport = "bluetooth"
	if pollBridgeJob(t, s, token, true, &other, "") != nil {
		t.Fatal("different transport received cut")
	}
	claimed = pollBridgeJob(t, s, token, true, &device, "")
	if claimed == nil || claimed.ID != job.ID {
		t.Fatal("confirmed cut not claimed")
	}
	bridgeStatus(t, request(t, s, "POST", "/api/cut-jobs/"+job.ID+"/cancel", map[string]any{}), 409)
	bridgeStatus(t, bridgeEvent(t, s, token, job, "completed", map[string]string{"model": "CAMEO5", "firmware": "1.0", "status": "ready"}), 409)
	bridgeStatus(t, bridgeEvent(t, s, token, job, "running", nil), 200)
	bridgeStatus(t, bridgeEvent(t, s, token, job, "completed", map[string]string{"model": "CAMEO4", "firmware": "1.0", "status": "ready"}), 400)
	bridgeStatus(t, bridgeEvent(t, s, token, job, "completed", map[string]string{"model": "CAMEO5", "firmware": "1.0", "status": "busy"}), 400)
	completed := bridgeJobResponse(t, bridgeEvent(t, s, token, job, "completed", map[string]string{"model": "Silhouette_Cameo5_Alpha_Plus", "firmware": "1.0", "status": "ready"}), 200)
	if completed.Status != "completed" || completed.PayloadJSON != job.PayloadJSON {
		t.Fatal("completion mutated plan")
	}
	bridgeStatus(t, bridgeEvent(t, s, token, job, "running", nil), 409)
	if pollBridgeJob(t, s, token, true, &device, "") != nil {
		t.Fatal("terminal cut was redelivered")
	}
	listed := request(t, s, "GET", "/api/bridges/"+bridge.ID+"/jobs", nil)
	bridgeStatus(t, listed, 200)
	if strings.Contains(listed.Body.String(), token) {
		t.Fatal("jobs leaked pairing secret")
	}
}

func TestBridgeTokensAreHashedScopedAndRevocable(t *testing.T) {
	s := newBridgeServer(t)
	a, tokenA := pairedBridge(t, s)
	b, tokenB := pairedBridge(t, s)
	var persisted []byte
	if err := s.db.QueryRow("SELECT token_hash FROM bridges WHERE id=?", a.ID).Scan(&persisted); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(persisted, bridgeTokenHash(tokenA)) || bytes.Contains(persisted, []byte(tokenA)) {
		t.Fatal("pair secret was not persisted as SHA256 only")
	}
	// A reverse proxy can forward its own Basic header after authenticating the
	// operator; scoped bridge Bearer protection must not break that deployment.
	basic := httptest.NewRequest("GET", "http://localhost/api/projects", nil)
	basic.SetBasicAuth("operator", "proxy-validated")
	response := httptest.NewRecorder()
	s.Handler().ServeHTTP(response, basic)
	bridgeStatus(t, response, 200)
	for _, path := range []string{"/api/bridges", "/api/projects", "/api/health", "/api/bridges/" + b.ID + "/jobs"} {
		bridgeStatus(t, bridgeRequest(t, s, "GET", path, tokenA, nil), 403)
	}
	bridgeStatus(t, bridgeRequest(t, s, "POST", "/api/bridges", tokenA, map[string]string{"name": "stolen scope"}), 403)
	bridgeStatus(t, bridgeRequest(t, s, "DELETE", "/api/bridges/"+b.ID, tokenA, nil), 403)
	bridgeStatus(t, bridgeRequest(t, s, "POST", "/api/bridge-agent/poll", "", map[string]any{}), 401)
	bridgeStatus(t, bridgeRequest(t, s, "POST", "/api/bridge-agent/poll", "lbs_bridge_"+strings.Repeat("x", 43), map[string]any{}), 401)
	job := bridgeJobResponse(t, request(t, s, "POST", "/api/bridges/"+a.ID+"/scan", map[string]string{"transport": "ble"}), 202)
	bridgeStatus(t, bridgeRequest(t, s, "GET", "/api/bridge-agent/jobs/"+job.ID, tokenA, nil), 200)
	bridgeStatus(t, bridgeRequest(t, s, "GET", "/api/bridge-agent/jobs/"+job.ID, tokenB, nil), 404)
	if pollBridgeJob(t, s, tokenB, false, nil, "") != nil {
		t.Fatal("cross-bridge job claimed")
	}
	bridgeStatus(t, bridgeEvent(t, s, tokenB, job, "running", nil), 404)
	if pollBridgeJob(t, s, tokenA, false, nil, "") == nil {
		t.Fatal("own scan unavailable")
	}
	bridgeStatus(t, bridgeRequest(t, s, "POST", "/api/bridge-agent/jobs/"+job.ID+"/events", tokenA, map[string]any{"status": "running", "message": tokenA, "result": nil}), 400)
	pending := bridgeJobResponse(t, request(t, s, "POST", "/api/bridges/"+a.ID+"/probe", map[string]any{"device": bridgeDevice()}), 202)
	bridgeStatus(t, request(t, s, "DELETE", "/api/bridges/"+a.ID, nil), 204)
	bridgeStatus(t, bridgeRequest(t, s, "POST", "/api/bridge-agent/poll", tokenA, map[string]any{}), 401)
	bridgeStatus(t, bridgeEvent(t, s, tokenA, job, "running", nil), 401)
	active := bridgeJobResponse(t, request(t, s, "GET", "/api/cut-jobs/"+job.ID, nil), 200)
	if active.Status != "claimed" {
		t.Fatal("revocation falsely claimed to cancel dispatched hardware activity")
	}
	cancelled := bridgeJobResponse(t, request(t, s, "GET", "/api/cut-jobs/"+pending.ID, nil), 200)
	if cancelled.Status != "cancelled" {
		t.Fatal("revocation did not cancel undispatched job")
	}
	listed := request(t, s, "GET", "/api/bridges", nil)
	bridgeStatus(t, listed, 200)
	if strings.Contains(listed.Body.String(), tokenA) || strings.Contains(listed.Body.String(), tokenB) || strings.Contains(listed.Body.String(), hex.EncodeToString(persisted)) {
		t.Fatal("bridge listing leaked credentials")
	}
}

func TestBridgeClaimIsAtomicAndActiveJobBlocksDispatch(t *testing.T) {
	s := newBridgeServer(t)
	bridge, token := pairedBridge(t, s)
	first := bridgeJobResponse(t, request(t, s, "POST", "/api/bridges/"+bridge.ID+"/scan", map[string]string{"transport": "ble"}), 202)
	second := bridgeJobResponse(t, request(t, s, "POST", "/api/bridges/"+bridge.ID+"/scan", map[string]string{"transport": "ble"}), 202)
	handler := s.Handler()
	var wg sync.WaitGroup
	responses := make(chan *httptest.ResponseRecorder, 12)
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest("POST", "http://localhost/api/bridge-agent/poll", strings.NewReader(`{"armed":false,"busy_job":"","device":null}`))
			r.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			responses <- w
		}()
	}
	wg.Wait()
	close(responses)
	claims := 0
	for w := range responses {
		bridgeStatus(t, w, 200)
		var response struct {
			Job *CutJob `json:"job"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if response.Job != nil {
			claims++
			if response.Job.ID != first.ID {
				t.Fatal("newer job dispatched while first was active")
			}
		}
	}
	if claims != 1 {
		t.Fatal("atomic poll dispatched same work more than once", claims)
	}
	if pollBridgeJob(t, s, token, false, nil, uuid.NewString()) != nil {
		t.Fatal("busy_job bypassed active-job gate")
	}
	bridgeStatus(t, bridgeEvent(t, s, token, first, "running", nil), 200)
	if pollBridgeJob(t, s, token, false, nil, "") != nil {
		t.Fatal("running job did not block next job")
	}
	bridgeStatus(t, bridgeEvent(t, s, token, first, "uncertain", nil), 200)
	claimed := pollBridgeJob(t, s, token, false, nil, "")
	if claimed == nil || claimed.ID != second.ID {
		t.Fatal("next job unavailable after terminal transition")
	}
	bridgeStatus(t, bridgeEvent(t, s, token, first, "completed", map[string]any{"devices": []engine.CutDevice{}}), 409)
}

func TestBridgeSavedRevisionAndStrictInputValidation(t *testing.T) {
	s := newBridgeServer(t)
	bridge, token := pairedBridge(t, s)
	p := savedBridgeProject(t, s, 12)
	device := bridgeDevice()
	pollBridgeJob(t, s, token, true, &device, "")
	job := prepareBridgeJob(t, s, bridge, p, 1)
	bridgeStatus(t, bridgeRequest(t, s, "POST", "/api/cut-jobs/"+job.ID+"/confirm", token, map[string]any{"confirm": true, "payload_sha256": job.PayloadSHA256}), 403)
	p.Name = "Changed saved project"
	p = projectResponse(t, request(t, s, "PATCH", "/api/projects/"+p.ID, p), 200)
	bridgeStatus(t, confirmBridgeJob(t, s, job), 409)
	job = prepareBridgeJob(t, s, bridge, p, 2)
	bridgeStatus(t, confirmBridgeJob(t, s, job), 202)
	p.Name = "Changed after queuing"
	p = projectResponse(t, request(t, s, "PATCH", "/api/projects/"+p.ID, p), 200)
	if pollBridgeJob(t, s, token, true, &device, "") != nil {
		t.Fatal("stale saved revision reached hardware")
	}
	cancelled := bridgeJobResponse(t, request(t, s, "GET", "/api/cut-jobs/"+job.ID, nil), 200)
	if cancelled.Status != "cancelled" {
		t.Fatal("stale queued revision was not invalidated")
	}
	base := map[string]any{"project_id": p.ID, "revision": p.Revision, "cut_sheet": 1, "device": device, "settings": bridgeSettings()}
	for _, extra := range []string{"svg", "commands", "payload", "paths"} {
		input := map[string]any{}
		for k, v := range base {
			input[k] = v
		}
		input[extra] = "untrusted device instructions"
		bridgeStatus(t, request(t, s, "POST", "/api/bridges/"+bridge.ID+"/prepare", input), 400)
	}
	for _, sheet := range []int{-1, 0, 3} {
		input := map[string]any{}
		for k, v := range base {
			input[k] = v
		}
		input["cut_sheet"] = sheet
		bridgeStatus(t, request(t, s, "POST", "/api/bridges/"+bridge.ID+"/prepare", input), 400)
	}
	badSettings := bridgeSettings()
	badSettings.Speed = 11
	base["settings"] = badSettings
	bridgeStatus(t, request(t, s, "POST", "/api/bridges/"+bridge.ID+"/prepare", base), 400)
	base["settings"] = bridgeSettings()
	base["revision"] = p.Revision - 1
	bridgeStatus(t, request(t, s, "POST", "/api/bridges/"+bridge.ID+"/prepare", base), 409)
	base["revision"] = p.Revision
	p.Profile.Jig = ""
	p.Profile.PageWidth, p.Profile.PageHeight = 210000, 297000
	p.Profile.Margin = 5000
	p = projectResponse(t, request(t, s, "PATCH", "/api/projects/"+p.ID, p), 200)
	base["revision"] = p.Revision
	bridgeStatus(t, request(t, s, "POST", "/api/bridges/"+bridge.ID+"/prepare", base), 409)
	bridgeStatus(t, request(t, s, "POST", "/api/bridges/"+bridge.ID+"/probe", map[string]any{"device": nil}), 400)
	bridgeStatus(t, request(t, s, "POST", "/api/bridges/"+bridge.ID+"/scan", map[string]string{"transport": "usb"}), 400)
	bridgeStatus(t, bridgeRequest(t, s, "POST", "/api/bridge-agent/poll", token, map[string]any{"armed": true, "device": nil, "busy_job": ""}), 400)
}

func TestBridgeExpiryCancellationAndImmutablePayload(t *testing.T) {
	s := newBridgeServer(t)
	bridge, token := pairedBridge(t, s)
	p := savedBridgeProject(t, s, 1)
	device := bridgeDevice()
	pollBridgeJob(t, s, token, true, &device, "")
	job := prepareBridgeJob(t, s, bridge, p, 1)
	if _, err := s.db.Exec("UPDATE cut_jobs SET payload_json='{}' WHERE id=?", job.ID); err == nil {
		t.Fatal("persisted plan can be modified")
	}
	if _, err := s.db.Exec("UPDATE cut_jobs SET payload_sha256='wrong' WHERE id=?", job.ID); err == nil {
		t.Fatal("persisted plan hash can be modified")
	}
	cancelled := bridgeJobResponse(t, request(t, s, "POST", "/api/cut-jobs/"+job.ID+"/cancel", map[string]any{}), 200)
	if cancelled.Status != "cancelled" {
		t.Fatal("prepared job not cancelled")
	}
	bridgeStatus(t, confirmBridgeJob(t, s, job), 409)
	job = prepareBridgeJob(t, s, bridge, p, 1)
	bridgeStatus(t, confirmBridgeJob(t, s, job), 202)
	bridgeStatus(t, request(t, s, "POST", "/api/cut-jobs/"+job.ID+"/cancel", map[string]any{}), 200)
	if pollBridgeJob(t, s, token, true, &device, "") != nil {
		t.Fatal("cancelled job dispatched")
	}
	for _, status := range []string{"prepared", "queued"} {
		expired := job
		expired.ID = uuid.NewString()
		expired.Status = status
		expired.CreatedAt = time.Now().Add(-121 * time.Second).UTC().Format(time.RFC3339Nano)
		expired.ExpiresAt = time.Now().Add(-time.Second).UTC().Format(time.RFC3339Nano)
		tx, err := s.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if err = insertCutJob(tx, expired); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
		bridgeStatus(t, confirmBridgeJob(t, s, expired), 409)
		got := bridgeJobResponse(t, request(t, s, "GET", "/api/cut-jobs/"+expired.ID, nil), 200)
		if got.Status != "expired" {
			t.Fatal("expired job remains dispatchable", got.Status)
		}
	}
	if pollBridgeJob(t, s, token, true, &device, "") != nil {
		t.Fatal("expired job dispatched")
	}
}

func TestBridgeResultSchemasAndMonotonicFailures(t *testing.T) {
	s := newBridgeServer(t)
	bridge, token := pairedBridge(t, s)
	job := bridgeJobResponse(t, request(t, s, "POST", "/api/bridges/"+bridge.ID+"/scan", map[string]string{"transport": "ble"}), 202)
	pollBridgeJob(t, s, token, false, nil, "")
	bridgeStatus(t, bridgeEvent(t, s, token, job, "running", nil), 200)
	for _, result := range []any{nil, []any{}, map[string]any{"devices": nil}, map[string]any{"devices": []any{}, "commands": "unsafe"}, map[string]any{"devices": []engine.CutDevice{{ID: "x", Transport: "bluetooth"}}}, map[string]any{"devices": make([]engine.CutDevice, 65)}} {
		bridgeStatus(t, bridgeEvent(t, s, token, job, "completed", result), 400)
	}
	bridgeStatus(t, bridgeRequest(t, s, "POST", "/api/bridge-agent/jobs/"+job.ID+"/events", token, map[string]any{"status": "uncertain", "message": strings.Repeat("x", 1025), "result": nil}), 400)
	bridgeStatus(t, bridgeEvent(t, s, token, job, "uncertain", nil), 200)
	bridgeStatus(t, bridgeEvent(t, s, token, job, "failed", nil), 409)
	for _, ack := range []bool{false, true} {
		probe := bridgeJobResponse(t, request(t, s, "POST", "/api/bridges/"+bridge.ID+"/probe", map[string]any{"device": bridgeDevice()}), 202)
		pollBridgeJob(t, s, token, false, nil, "")
		if ack {
			bridgeStatus(t, bridgeEvent(t, s, token, probe, "running", nil), 200)
		}
		bridgeStatus(t, bridgeEvent(t, s, token, probe, "failed", nil), 200)
		bridgeStatus(t, bridgeEvent(t, s, token, probe, "running", nil), 409)
	}
}

func TestBridgeRestartClearsArmingAndNeverRedeliversActive(t *testing.T) {
	for _, running := range []bool{false, true} {
		t.Run(map[bool]string{false: "claimed", true: "running"}[running], func(t *testing.T) {
			dir := t.TempDir()
			s, err := New(dir, t.TempDir(), "")
			if err != nil {
				t.Fatal(err)
			}
			bridge, token := pairedBridge(t, s)
			device := bridgeDevice()
			p := savedBridgeProject(t, s, 1)
			pollBridgeJob(t, s, token, true, &device, "")
			active := prepareBridgeJob(t, s, bridge, p, 1)
			bridgeStatus(t, confirmBridgeJob(t, s, active), 202)
			pollBridgeJob(t, s, token, true, &device, "")
			if running {
				bridgeStatus(t, bridgeEvent(t, s, token, active, "running", nil), 200)
			}
			pending := prepareBridgeJob(t, s, bridge, p, 1)
			if err = s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err = New(dir, t.TempDir(), "")
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			got := bridgeJobResponse(t, request(t, s, "GET", "/api/cut-jobs/"+active.ID, nil), 200)
			if got.Status != "uncertain" || got.PayloadJSON != active.PayloadJSON {
				t.Fatal("restart lost immutable plan or retried active cut", got.Status)
			}
			var bridges []Bridge
			w := request(t, s, "GET", "/api/bridges", nil)
			bridgeStatus(t, w, 200)
			if err = json.Unmarshal(w.Body.Bytes(), &bridges); err != nil {
				t.Fatal(err)
			}
			if len(bridges) != 1 || bridges[0].Armed || bridges[0].Online || bridges[0].LastSeen != "" {
				t.Fatal("arming survived restart", bridges)
			}
			bridgeStatus(t, confirmBridgeJob(t, s, pending), 409)
			if pollBridgeJob(t, s, token, false, &device, "") != nil {
				t.Fatal("active cut redelivered after restart")
			}
			bridgeStatus(t, bridgeEvent(t, s, token, active, "completed", map[string]string{"model": "CAMEO5", "firmware": "1.0", "status": "ready"}), 409)
			if gotP := projectResponse(t, request(t, s, "GET", "/api/projects/"+p.ID, nil), 200); !reflect.DeepEqual(p, gotP) {
				t.Fatal("bridge recovery mutated saved project")
			}
		})
	}
}

func TestBridgeMigrationIsTransactionalAndPreservesLegacyProject(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "studio.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	legacy := model.DefaultProject()
	legacy.ID = uuid.NewString()
	legacy.Revision = 1
	raw, _ := json.Marshal(legacy)
	_, err = db.Exec("CREATE TABLE migrations(version INTEGER PRIMARY KEY);INSERT INTO migrations VALUES(1);CREATE TABLE projects(id TEXT PRIMARY KEY,revision INTEGER NOT NULL,document BLOB NOT NULL);CREATE TABLE cut_jobs(incompatible TEXT)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO projects VALUES(?,?,?)", legacy.ID, legacy.Revision, raw); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if opened, err := New(dir, t.TempDir(), ""); err == nil {
		opened.Close()
		t.Fatal("incompatible migration unexpectedly succeeded")
	}
	db, err = sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='bridges'").Scan(&count); err != nil || count != 0 {
		t.Fatal("failed migration left a partial bridges table", count, err)
	}
	if err = db.QueryRow("SELECT count(*) FROM migrations WHERE version=2").Scan(&count); err != nil || count != 0 {
		t.Fatal("failed migration committed version 2", count, err)
	}
	if _, err = db.Exec("DROP TABLE cut_jobs"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := New(dir, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.db.QueryRow("SELECT count(*) FROM migrations WHERE version=2").Scan(&count); err != nil || count != 1 {
		t.Fatal("migration 2 missing", count, err)
	}
	got := projectResponse(t, request(t, s, "GET", "/api/projects/"+legacy.ID, nil), 200)
	if !reflect.DeepEqual(legacy, got) {
		t.Fatal("legacy project changed during migration")
	}
}

func TestBridgeConcurrentConfirmationQueuesOnlyOneCut(t *testing.T) {
	s := newBridgeServer(t)
	bridge, token := pairedBridge(t, s)
	device := bridgeDevice()
	p := savedBridgeProject(t, s, 1)
	job := prepareBridgeJob(t, s, bridge, p, 1)
	pollBridgeJob(t, s, token, true, &device, "")
	raw, err := json.Marshal(map[string]any{"confirm": true, "payload_sha256": job.PayloadSHA256})
	if err != nil {
		t.Fatal(err)
	}
	handler := s.Handler()
	var wg sync.WaitGroup
	responses := make(chan *httptest.ResponseRecorder, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest("POST", "http://localhost/api/cut-jobs/"+job.ID+"/confirm", bytes.NewReader(raw))
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			responses <- w
		}()
	}
	wg.Wait()
	close(responses)
	accepted := 0
	for w := range responses {
		if w.Code == 202 {
			accepted++
		} else {
			bridgeStatus(t, w, 409)
		}
	}
	if accepted != 1 {
		t.Fatal("duplicate concurrent confirmations queued cuts", accepted)
	}
	claimed := pollBridgeJob(t, s, token, true, &device, "")
	if claimed == nil || claimed.ID != job.ID {
		t.Fatal("confirmed cut not available")
	}
	if pollBridgeJob(t, s, token, true, &device, "") != nil {
		t.Fatal("concurrently confirmed cut dispatched twice")
	}
}

func TestBridgeOfflineHeartbeatCannotAuthorizeConfirmation(t *testing.T) {
	s := newBridgeServer(t)
	bridge, token := pairedBridge(t, s)
	device := bridgeDevice()
	p := savedBridgeProject(t, s, 1)
	job := prepareBridgeJob(t, s, bridge, p, 1)
	pollBridgeJob(t, s, token, true, &device, "")
	if _, err := s.db.Exec("UPDATE bridges SET last_seen=? WHERE id=?", time.Now().Add(-16*time.Second).UTC().Format(time.RFC3339Nano), bridge.ID); err != nil {
		t.Fatal(err)
	}
	bridgeStatus(t, confirmBridgeJob(t, s, job), 409)
	var bridges []Bridge
	w := request(t, s, "GET", "/api/bridges", nil)
	bridgeStatus(t, w, 200)
	if err := json.Unmarshal(w.Body.Bytes(), &bridges); err != nil {
		t.Fatal(err)
	}
	if len(bridges) != 1 || bridges[0].Online || bridges[0].Armed {
		t.Fatal("stale heartbeat exposes armed machine", bridges)
	}
	pollBridgeJob(t, s, token, true, &device, "")
	bridgeStatus(t, confirmBridgeJob(t, s, job), 202)
}

func TestBridgeAgentCannotBypassHostAndOriginProtections(t *testing.T) {
	s := newBridgeServer(t)
	_, token := pairedBridge(t, s)
	for _, tc := range []struct{ host, origin, fetch string }{
		{host: "attacker.example"}, {host: "localhost", origin: "https://attacker.example"}, {host: "localhost", fetch: "cross-site"},
	} {
		r := httptest.NewRequest("POST", "http://localhost/api/bridge-agent/poll", strings.NewReader(`{"armed":false,"busy_job":"","device":null}`))
		r.Host = tc.host
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Sec-Fetch-Site", tc.fetch)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		bridgeStatus(t, w, 403)
	}
}

func TestBridgeEscapedCredentialsCannotEnterDeviceResults(t *testing.T) {
	s := newBridgeServer(t)
	bridge, token := pairedBridge(t, s)
	job := bridgeJobResponse(t, request(t, s, "POST", "/api/bridges/"+bridge.ID+"/scan", map[string]string{"transport": "ble"}), 202)
	pollBridgeJob(t, s, token, false, nil, "")
	bridgeStatus(t, bridgeEvent(t, s, token, job, "running", nil), 200)
	escaped := `\u006c` + token[1:]
	raw := `{"status":"completed","message":"","result":{"devices":[{"id":"local","name":"` + escaped + `","transport":"ble"}]}}`
	r := httptest.NewRequest("POST", "http://localhost/api/bridge-agent/jobs/"+job.ID+"/events", strings.NewReader(raw))
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	bridgeStatus(t, w, 400)
	got := bridgeJobResponse(t, request(t, s, "GET", "/api/cut-jobs/"+job.ID, nil), 200)
	if got.Status != "running" || string(got.Result) != "null" {
		t.Fatal("rejected secret-bearing result changed job")
	}
}

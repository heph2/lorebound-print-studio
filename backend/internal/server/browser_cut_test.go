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
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

func browserRequest(t *testing.T, s *Server, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, "http://localhost"+path, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set(browserSessionHeader, token)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func newBrowserSession(t *testing.T, s *Server) (BrowserCutSession, string) {
	t.Helper()
	device := engine.CutDevice{ID: "opaque-chrome-origin-device-id", Name: "CAMEO 5", Transport: "ble"}
	w := browserRequest(t, s, "POST", "/api/browser-cutter/sessions", "", map[string]any{"device": device, "firmware": "CAMEO 5 V1.02"})
	bridgeStatus(t, w, 201)
	var response struct {
		Session BrowserCutSession `json:"session"`
		Token   string            `json:"token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Session.ID == "" || response.Session.Device != device || response.Session.Firmware != "CAMEO 5 V1.02" || len(response.Token) != 55 || !strings.HasPrefix(response.Token, browserTokenPrefix) {
		t.Fatal("invalid browser session response")
	}
	expires, err := time.Parse(time.RFC3339Nano, response.Session.ExpiresAt)
	if err != nil || time.Until(expires) > browserSessionLifetime || time.Until(expires) < browserSessionLifetime-time.Minute {
		t.Fatal("browser session must last 15 minutes", err)
	}
	return response.Session, response.Token
}

func browserJobResponse(t *testing.T, w *httptest.ResponseRecorder, status int) BrowserCutJob {
	t.Helper()
	bridgeStatus(t, w, status)
	var job BrowserCutJob
	if err := json.Unmarshal(w.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	return job
}

func prepareBrowserJob(t *testing.T, s *Server, session BrowserCutSession, token string, p model.Project, sheet int) BrowserCutJob {
	t.Helper()
	return browserJobResponse(t, browserRequest(t, s, "POST", "/api/browser-cutter/sessions/"+session.ID+"/prepare", token, map[string]any{"project_id": p.ID, "revision": p.Revision, "cut_sheet": sheet, "settings": bridgeSettings()}), 201)
}

func startBrowserJob(t *testing.T, s *Server, token string, job BrowserCutJob) *httptest.ResponseRecorder {
	t.Helper()
	return browserRequest(t, s, "POST", "/api/browser-cut-jobs/"+job.ID+"/start", token, map[string]any{"confirm": true, "payload_sha256": job.PayloadSHA256})
}

func browserEvent(t *testing.T, s *Server, token string, job BrowserCutJob, status string, result any) *httptest.ResponseRecorder {
	t.Helper()
	return browserRequest(t, s, "POST", "/api/browser-cut-jobs/"+job.ID+"/events", token, map[string]any{"status": status, "message": "device event", "result": result})
}

func browserReadyResult() map[string]string {
	return map[string]string{"model": "Silhouette_Cameo5", "firmware": "CAMEO 5 V1.02", "status": "ready"}
}

func TestBrowserCutImmutableSavedPlanAndOnceOnlyFlow(t *testing.T) {
	s := newBridgeServer(t)
	session, token := newBrowserSession(t, s)
	p := savedBridgeProject(t, s, 12)
	job := prepareBrowserJob(t, s, session, token, p, 2)
	if job.SessionID != session.ID || job.Kind != "cut" || job.Status != "prepared" || job.Payload == nil || job.Device == nil || *job.Device != session.Device || len(job.Payload.Paths) != 3 || string(job.Result) != "null" {
		t.Fatal("browser preparation does not describe the selected partial cut sheet", job)
	}
	plan, err := engine.BuildCutPlan(p, 2, session.Device, bridgeSettings())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	if job.PayloadJSON != string(raw) || job.PayloadSHA256 != hex.EncodeToString(sum[:]) || !reflect.DeepEqual(*job.Payload, plan) {
		t.Fatal("browser plan differs from the exact existing Go cut-plan representation")
	}
	created, err := time.Parse(time.RFC3339Nano, job.CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	expires, err := time.Parse(time.RFC3339Nano, job.ExpiresAt)
	if err != nil || expires.Sub(created) != bridgeJobLifetime {
		t.Fatal("browser plan lifetime must be 120 seconds", err)
	}
	for _, field := range []string{"id", "session_id", "kind", "created_at", "expires_at", "expires_unix", "payload_sha256", "payload_json", "device_json"} {
		if _, err := s.db.Exec("UPDATE browser_cut_jobs SET "+field+"="+field+" WHERE id=?", job.ID); err == nil {
			t.Fatal("browser immutable field can be updated", field)
		}
	}
	bridgeStatus(t, browserEvent(t, s, token, job, "completed", browserReadyResult()), 409)
	bridgeStatus(t, startBrowserJob(t, s, "", job), 401)
	bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cut-jobs/"+job.ID+"/start", token, map[string]any{"confirm": true, "payload_sha256": strings.Repeat("0", 64)}), 409)
	running := browserJobResponse(t, startBrowserJob(t, s, token, job), 202)
	if running.Status != "running" || running.PayloadJSON != job.PayloadJSON {
		t.Fatal("start ACK must be durable running and preserve the preview plan")
	}
	stored := browserJobResponse(t, browserRequest(t, s, "GET", "/api/browser-cut-jobs/"+job.ID, "", nil), 200)
	if stored.Status != "running" {
		t.Fatal("start response preceded durable running state")
	}
	bridgeStatus(t, startBrowserJob(t, s, token, job), 409)
	bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cut-jobs/"+job.ID+"/cancel", "", map[string]any{}), 409)
	completed := browserJobResponse(t, browserEvent(t, s, token, job, "completed", browserReadyResult()), 200)
	if completed.Status != "completed" || completed.PayloadJSON != job.PayloadJSON || string(completed.Result) == "null" {
		t.Fatal("browser completion lost the immutable plan or verified result")
	}
	bridgeStatus(t, browserEvent(t, s, token, job, "uncertain", nil), 409)
	bridgeStatus(t, startBrowserJob(t, s, token, job), 409)
	reconciled := browserJobResponse(t, browserRequest(t, s, "POST", "/api/browser-cut-jobs/"+job.ID+"/abandon", "", map[string]any{}), 200)
	if !reflect.DeepEqual(completed, reconciled) {
		t.Fatal("abandon changed an already terminal job")
	}
	if _, err := s.db.Exec("UPDATE browser_cut_jobs SET status='prepared' WHERE id=?", job.ID); err == nil {
		t.Fatal("durable terminal job can be made startable again")
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM bridges").Scan(&count); err != nil || count != 0 {
		t.Fatal("browser session created a native bridge", count, err)
	}
	if err := s.db.QueryRow("SELECT count(*) FROM cut_jobs").Scan(&count); err != nil || count != 0 {
		t.Fatal("browser job entered native bridge dispatch", count, err)
	}
	if got := projectResponse(t, request(t, s, "GET", "/api/projects/"+p.ID, nil), 200); !reflect.DeepEqual(got, p) {
		t.Fatal("browser cutting modified the saved project")
	}
}

func TestBrowserSessionCapabilitiesAreHashedAndBoundToOwnership(t *testing.T) {
	s := newBridgeServer(t)
	a, tokenA := newBrowserSession(t, s)
	b, tokenB := newBrowserSession(t, s)
	p := savedBridgeProject(t, s, 1)
	job := prepareBrowserJob(t, s, a, tokenA, p, 1)
	var stored []byte
	if err := s.db.QueryRow("SELECT token_hash FROM browser_cut_sessions WHERE id=?", a.ID).Scan(&stored); err != nil || !bytes.Equal(stored, browserSessionTokenHash(tokenA)) || bytes.Contains(stored, []byte(tokenA)) {
		t.Fatal("session credential must be persisted as SHA256 only", err)
	}
	input := map[string]any{"project_id": p.ID, "revision": p.Revision, "cut_sheet": 1, "settings": bridgeSettings()}
	bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cutter/sessions/"+a.ID+"/prepare", "", input), 401)
	bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cutter/sessions/"+a.ID+"/prepare", tokenB, input), 401)
	bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cutter/sessions/"+a.ID+"/close", tokenB, map[string]any{}), 401)
	bridgeStatus(t, startBrowserJob(t, s, tokenB, job), 404)
	bridgeStatus(t, browserEvent(t, s, tokenB, job, "completed", browserReadyResult()), 404)
	for _, token := range []string{"lbs_browser_" + strings.Repeat("x", 43), " " + tokenA, tokenA + " ", "Bearer " + tokenA, tokenA + "," + tokenB} {
		bridgeStatus(t, startBrowserJob(t, s, token, job), 401)
	}
	r := httptest.NewRequest("POST", "http://localhost/api/browser-cut-jobs/"+job.ID+"/start", strings.NewReader(`{"confirm":true,"payload_sha256":"`+job.PayloadSHA256+`"}`))
	r.Header.Add(browserSessionHeader, tokenA)
	r.Header.Add(browserSessionHeader, tokenA)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	bridgeStatus(t, w, 401)
	bridgeStatus(t, startBrowserJob(t, s, tokenA, job), 202)
	bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cut-jobs/"+job.ID+"/events", tokenA, map[string]any{"status": "uncertain", "message": tokenA, "result": nil}), 400)
	escaped := `\u006c` + tokenA[1:]
	r = httptest.NewRequest("POST", "http://localhost/api/browser-cut-jobs/"+job.ID+"/events", strings.NewReader(`{"status":"uncertain","message":"`+escaped+`","result":null}`))
	r.Header.Set(browserSessionHeader, tokenA)
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	bridgeStatus(t, w, 400)
	for _, path := range []string{"/api/browser-cut-jobs", "/api/browser-cut-jobs/" + job.ID} {
		w = browserRequest(t, s, "GET", path, "", nil)
		bridgeStatus(t, w, 200)
		if strings.Contains(w.Body.String(), tokenA) || strings.Contains(w.Body.String(), tokenB) || strings.Contains(w.Body.String(), hex.EncodeToString(stored)) {
			t.Fatal("read-only browser history leaked a credential")
		}
	}
	bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cutter/sessions/"+b.ID+"/close", tokenB, map[string]any{}), 204)
	bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cutter/sessions/"+b.ID+"/prepare", tokenB, input), 401)
	if _, err := s.db.Exec("UPDATE browser_cut_sessions SET closed=0 WHERE id=?", b.ID); err == nil {
		t.Fatal("closed session can be reopened")
	}
}

func TestBrowserCutStrictSavedRevisionFirmwareAndResultValidation(t *testing.T) {
	s := newBridgeServer(t)
	session, token := newBrowserSession(t, s)
	p := savedBridgeProject(t, s, 1)
	job := prepareBrowserJob(t, s, session, token, p, 1)
	p.Name = "Saved after preparing"
	p = projectResponse(t, request(t, s, "PATCH", "/api/projects/"+p.ID, p), 200)
	bridgeStatus(t, startBrowserJob(t, s, token, job), 409)
	base := map[string]any{"project_id": p.ID, "revision": p.Revision, "cut_sheet": 1, "settings": bridgeSettings()}
	for _, extra := range []string{"device", "payload", "paths", "commands", "svg", "firmware"} {
		input := map[string]any{}
		for k, v := range base {
			input[k] = v
		}
		input[extra] = "untrusted"
		bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cutter/sessions/"+session.ID+"/prepare", token, input), 400)
	}
	badSettings := bridgeSettings()
	badSettings.Force = 34
	for _, invalid := range []struct {
		revision int
		sheet    int
		settings engine.CutSettings
		status   int
	}{{p.Revision - 1, 1, bridgeSettings(), 409}, {p.Revision, 0, bridgeSettings(), 400}, {p.Revision, 1, badSettings, 400}} {
		bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cutter/sessions/"+session.ID+"/prepare", token, map[string]any{"project_id": p.ID, "revision": invalid.revision, "cut_sheet": invalid.sheet, "settings": invalid.settings}), invalid.status)
	}
	for _, firmware := range []string{"", "BLE", "1.02", "CAMEO 5", "CAMEO 4 V1.02", "CAMEO 50 V1.02", "CAMEO 5 V1", "CAMEO 5 V1.02\n", "CAMEO 5 V" + strings.Repeat("1", 97) + ".0"} {
		bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cutter/sessions", "", map[string]any{"device": session.Device, "firmware": firmware}), 400)
	}
	for _, firmware := range []string{"CAMEO 5 PLUS V1.02", "CAMEO 5 ALPHA V1.02", "CAMEO 5 ALPHA PLUS V1.02"} {
		bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cutter/sessions", "", map[string]any{"device": session.Device, "firmware": firmware}), 201)
	}
	badDevice := session.Device
	badDevice.Transport = "bluetooth"
	badDevice.ID = "AA:BB:CC:DD:EE:FF"
	bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cutter/sessions", "", map[string]any{"device": badDevice, "firmware": session.Firmware}), 400)
	badDevice = session.Device
	badDevice.Name = token
	bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cutter/sessions", "", map[string]any{"device": badDevice, "firmware": session.Firmware}), 400)
	job = prepareBrowserJob(t, s, session, token, p, 1)
	for _, input := range []map[string]any{{"confirm": false, "payload_sha256": job.PayloadSHA256}, {"confirm": true}, {"confirm": true, "payload_sha256": strings.ToUpper(job.PayloadSHA256)}, {"confirm": true, "payload_sha256": job.PayloadSHA256, "commands": "unsafe"}} {
		bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cut-jobs/"+job.ID+"/start", token, input), 400)
	}
	bridgeStatus(t, startBrowserJob(t, s, token, job), 202)
	for _, result := range []any{nil, []any{}, map[string]string{"model": "CAMEO4", "firmware": session.Firmware, "status": "ready"}, map[string]string{"model": "CAMEO5", "firmware": "1.02", "status": "ready"}, map[string]string{"model": "CAMEO5", "firmware": "CAMEO 5 V1.03", "status": "ready"}, map[string]string{"model": "CAMEO5", "firmware": session.Firmware, "status": "busy"}, map[string]string{"model": "CAMEO5", "firmware": session.Firmware, "status": "ready", "commands": "unsafe"}} {
		bridgeStatus(t, browserEvent(t, s, token, job, "completed", result), 400)
	}
	for _, status := range []string{"failed", "uncertain"} {
		bridgeStatus(t, browserEvent(t, s, token, job, status, browserReadyResult()), 400)
	}
	for _, status := range []string{"prepared", "running", "queued", "cancelled", "expired"} {
		bridgeStatus(t, browserEvent(t, s, token, job, status, nil), 409)
	}
	bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cut-jobs/"+job.ID+"/events", token, map[string]any{"status": "uncertain", "message": strings.Repeat("x", 1025), "result": nil}), 400)
	bridgeStatus(t, browserEvent(t, s, token, job, "failed", nil), 200)
	bridgeStatus(t, browserEvent(t, s, token, job, "completed", browserReadyResult()), 409)
	bridgeStatus(t, startBrowserJob(t, s, token, job), 409)
	p.Profile.Jig = ""
	p.Profile.PageWidth, p.Profile.PageHeight, p.Profile.Margin = 210000, 297000, 5000
	p = projectResponse(t, request(t, s, "PATCH", "/api/projects/"+p.ID, p), 200)
	base["revision"] = p.Revision
	bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cutter/sessions/"+session.ID+"/prepare", token, base), 409)
}

func TestBrowserConcurrentStartOnceAndOneRunningPerSession(t *testing.T) {
	for _, sameJob := range []bool{true, false} {
		t.Run(map[bool]string{true: "duplicate", false: "different-plans"}[sameJob], func(t *testing.T) {
			s := newBridgeServer(t)
			session, token := newBrowserSession(t, s)
			p := savedBridgeProject(t, s, 1)
			first := prepareBrowserJob(t, s, session, token, p, 1)
			jobs := make([]BrowserCutJob, 8)
			for i := range jobs {
				jobs[i] = first
				if !sameJob {
					jobs[i] = prepareBrowserJob(t, s, session, token, p, 1)
				}
			}
			handler := s.Handler()
			responses := make(chan *httptest.ResponseRecorder, len(jobs))
			var wg sync.WaitGroup
			for _, job := range jobs {
				wg.Add(1)
				go func(job BrowserCutJob) {
					defer wg.Done()
					r := httptest.NewRequest("POST", "http://localhost/api/browser-cut-jobs/"+job.ID+"/start", strings.NewReader(`{"confirm":true,"payload_sha256":"`+job.PayloadSHA256+`"}`))
					r.Header.Set(browserSessionHeader, token)
					w := httptest.NewRecorder()
					handler.ServeHTTP(w, r)
					responses <- w
				}(job)
			}
			wg.Wait()
			close(responses)
			accepted := 0
			var active BrowserCutJob
			for w := range responses {
				if w.Code == 202 {
					accepted++
					active = browserJobResponse(t, w, 202)
				} else {
					bridgeStatus(t, w, 409)
				}
			}
			if accepted != 1 {
				t.Fatal("concurrent requests acknowledged multiple cuts", accepted)
			}
			var count int
			if err := s.db.QueryRow("SELECT count(*) FROM browser_cut_jobs WHERE session_id=? AND status='running'", session.ID).Scan(&count); err != nil || count != 1 {
				t.Fatal("session has multiple running cuts", count, err)
			}
			other, otherToken := newBrowserSession(t, s)
			otherJob := prepareBrowserJob(t, s, other, otherToken, p, 1)
			bridgeStatus(t, startBrowserJob(t, s, otherToken, otherJob), 202)
			bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cut-jobs/"+active.ID+"/abandon", "", map[string]any{}), 200)
			bridgeStatus(t, startBrowserJob(t, s, token, active), 409)
		})
	}
}

func insertBrowserJobFixture(t *testing.T, s *Server, job BrowserCutJob) {
	t.Helper()
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = insertBrowserCutJob(tx, job); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func TestBrowserSessionCloseExpiryAndUserRecoveryNeverRetry(t *testing.T) {
	s := newBridgeServer(t)
	session, token := newBrowserSession(t, s)
	p := savedBridgeProject(t, s, 1)
	active := prepareBrowserJob(t, s, session, token, p, 1)
	pending := prepareBrowserJob(t, s, session, token, p, 1)
	bridgeStatus(t, startBrowserJob(t, s, token, active), 202)
	bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cutter/sessions/"+session.ID+"/close", token, map[string]any{}), 204)
	for _, expected := range []struct {
		job    BrowserCutJob
		status string
	}{{active, "uncertain"}, {pending, "expired"}} {
		got := browserJobResponse(t, browserRequest(t, s, "GET", "/api/browser-cut-jobs/"+expected.job.ID, "", nil), 200)
		if got.Status != expected.status || got.PayloadJSON != expected.job.PayloadJSON {
			t.Fatal("session closure lost a plan or made it retryable", got.Status)
		}
		bridgeStatus(t, startBrowserJob(t, s, token, expected.job), 401)
	}
	session, token = newBrowserSession(t, s)
	job := prepareBrowserJob(t, s, session, token, p, 1)
	bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cut-jobs/"+job.ID+"/abandon", "", map[string]any{}), 409)
	cancelled := browserJobResponse(t, browserRequest(t, s, "POST", "/api/browser-cut-jobs/"+job.ID+"/cancel", "", map[string]any{}), 200)
	if cancelled.Status != "cancelled" {
		t.Fatal("prepared cut not cancelled")
	}
	bridgeStatus(t, startBrowserJob(t, s, token, job), 409)
	expired := prepareBrowserJob(t, s, session, token, p, 1)
	expired.ID = uuid.NewString()
	expired.CreatedAt = time.Now().Add(-121 * time.Second).UTC().Format(time.RFC3339Nano)
	expired.ExpiresAt = time.Now().Add(-time.Second).UTC().Format(time.RFC3339Nano)
	insertBrowserJobFixture(t, s, expired)
	bridgeStatus(t, startBrowserJob(t, s, token, expired), 409)
	got := browserJobResponse(t, browserRequest(t, s, "GET", "/api/browser-cut-jobs/"+expired.ID, "", nil), 200)
	if got.Status != "expired" {
		t.Fatal("elapsed preparation deadline remained startable")
	}
	active = prepareBrowserJob(t, s, session, token, p, 1)
	bridgeStatus(t, startBrowserJob(t, s, token, active), 202)
	abandoned := browserJobResponse(t, browserRequest(t, s, "POST", "/api/browser-cut-jobs/"+active.ID+"/abandon", "", map[string]any{}), 200)
	if abandoned.Status != "uncertain" || !strings.Contains(abandoned.Message, "not physical cancellation") {
		t.Fatal("capability-free user recovery did not preserve physical uncertainty")
	}
	bridgeStatus(t, browserEvent(t, s, token, active, "completed", browserReadyResult()), 409)
	bridgeStatus(t, startBrowserJob(t, s, token, active), 409)
	// Insert a genuinely elapsed session rather than mutating immutable deadlines.
	elapsed := session
	elapsed.ID = uuid.NewString()
	elapsed.ExpiresAt = time.Now().Add(-time.Second).UTC().Format(time.RFC3339Nano)
	elapsedToken := browserTokenPrefix + strings.Repeat("A", 43)
	device, _ := json.Marshal(elapsed.Device)
	if _, err := s.db.Exec("INSERT INTO browser_cut_sessions(id,token_hash,device_json,firmware,expires_at,expires_unix) VALUES(?,?,?,?,?,?)", elapsed.ID, browserSessionTokenHash(elapsedToken), string(device), elapsed.Firmware, elapsed.ExpiresAt, time.Now().Add(-time.Second).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	elapsedJob := active
	elapsedJob.ID, elapsedJob.SessionID, elapsedJob.Status = uuid.NewString(), elapsed.ID, "running"
	insertBrowserJobFixture(t, s, elapsedJob)
	got = browserJobResponse(t, browserRequest(t, s, "GET", "/api/browser-cut-jobs/"+elapsedJob.ID, "", nil), 200)
	if got.Status != "uncertain" || string(got.Result) != "null" {
		t.Fatal("session expiry falsely completed or redelivered an active cut")
	}
	bridgeStatus(t, startBrowserJob(t, s, elapsedToken, elapsedJob), 401)
	bridgeStatus(t, browserEvent(t, s, elapsedToken, elapsedJob, "completed", browserReadyResult()), 401)
}

func TestBrowserPreparationDeadlineDoesNotFalselyFinishRunningCut(t *testing.T) {
	s := newBridgeServer(t)
	session, token := newBrowserSession(t, s)
	p := savedBridgeProject(t, s, 1)
	job := prepareBrowserJob(t, s, session, token, p, 1)
	job.ID, job.Status = uuid.NewString(), "running"
	job.CreatedAt = time.Now().Add(-121 * time.Second).UTC().Format(time.RFC3339Nano)
	job.ExpiresAt = time.Now().Add(-time.Second).UTC().Format(time.RFC3339Nano)
	insertBrowserJobFixture(t, s, job)
	got := browserJobResponse(t, browserRequest(t, s, "GET", "/api/browser-cut-jobs/"+job.ID, "", nil), 200)
	if got.Status != "running" {
		t.Fatal("preparation deadline falsely finished an active physical cut")
	}
	bridgeStatus(t, startBrowserJob(t, s, token, job), 409)
	bridgeStatus(t, browserEvent(t, s, token, job, "completed", browserReadyResult()), 200)
}

func TestBrowserCutRestartInvalidatesAllCapabilitiesAndActivePlans(t *testing.T) {
	dir := t.TempDir()
	s, err := New(dir, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	session, token := newBrowserSession(t, s)
	p := savedBridgeProject(t, s, 1)
	active := prepareBrowserJob(t, s, session, token, p, 1)
	pending := prepareBrowserJob(t, s, session, token, p, 1)
	bridgeStatus(t, startBrowserJob(t, s, token, active), 202)
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = New(dir, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, expected := range []struct {
		job    BrowserCutJob
		status string
	}{{active, "uncertain"}, {pending, "expired"}} {
		got := browserJobResponse(t, browserRequest(t, s, "GET", "/api/browser-cut-jobs/"+expected.job.ID, "", nil), 200)
		if got.Status != expected.status || got.PayloadJSON != expected.job.PayloadJSON {
			t.Fatal("restart lost immutable history or made a previous cut startable", got.Status)
		}
		bridgeStatus(t, startBrowserJob(t, s, token, expected.job), 401)
	}
	bridgeStatus(t, browserEvent(t, s, token, active, "completed", browserReadyResult()), 401)
	bridgeStatus(t, browserRequest(t, s, "POST", "/api/browser-cutter/sessions/"+session.ID+"/prepare", token, map[string]any{"project_id": p.ID, "revision": p.Revision, "cut_sheet": 1, "settings": bridgeSettings()}), 401)
	got := projectResponse(t, request(t, s, "GET", "/api/projects/"+p.ID, nil), 200)
	if !reflect.DeepEqual(got, p) {
		t.Fatal("browser recovery modified the saved project")
	}
}

func TestBrowserCutHistoryBoundedNewestAndNoBridgeDispatch(t *testing.T) {
	s := newBridgeServer(t)
	session, token := newBrowserSession(t, s)
	p := savedBridgeProject(t, s, 1)
	first := prepareBrowserJob(t, s, session, token, p, 1)
	ids := []string{first.ID}
	for range 54 {
		job := first
		job.ID = uuid.NewString()
		insertBrowserJobFixture(t, s, job)
		ids = append(ids, job.ID)
	}
	w := browserRequest(t, s, "GET", "/api/browser-cut-jobs", "", nil)
	bridgeStatus(t, w, 200)
	var jobs []BrowserCutJob
	if err := json.Unmarshal(w.Body.Bytes(), &jobs); err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 50 {
		t.Fatal("history is not bounded to 50 jobs", len(jobs))
	}
	for i, job := range jobs {
		if job.ID != ids[len(ids)-1-i] || job.Status != "prepared" {
			t.Fatal("history reordered, started, or delivered a cut")
		}
	}
	_, bridgeToken := pairedBridge(t, s)
	if pollBridgeJob(t, s, bridgeToken, true, &session.Device, "") != nil {
		t.Fatal("native bridge poll received browser work")
	}
	bridgeStatus(t, request(t, s, "GET", "/api/browser-cutter/sessions/"+session.ID+"/poll", nil), 404)
	bridgeStatus(t, request(t, s, "POST", "/api/browser-cut-jobs/"+first.ID+"/confirm", map[string]any{}), 404)
}

func TestBrowserRoutesPreserveProxyAuthBearerScopesHostAndOrigin(t *testing.T) {
	s := newBridgeServer(t)
	session, token := newBrowserSession(t, s)
	_, bridgeToken := pairedBridge(t, s)
	p := savedBridgeProject(t, s, 1)
	job := prepareBrowserJob(t, s, session, token, p, 1)
	paths := []string{"/api/browser-cutter/sessions", "/api/browser-cutter/sessions/" + session.ID + "/prepare", "/api/browser-cutter/sessions/" + session.ID + "/close", "/api/browser-cut-jobs/" + job.ID + "/start", "/api/browser-cut-jobs/" + job.ID + "/events", "/api/browser-cut-jobs/" + job.ID + "/cancel", "/api/browser-cut-jobs/" + job.ID + "/abandon"}
	for _, path := range paths {
		for _, bearer := range []string{token, bridgeToken} {
			bridgeStatus(t, bridgeRequest(t, s, "POST", path, bearer, map[string]any{}), 403)
		}
		for _, tc := range []struct{ host, origin, fetch string }{{host: "attacker.example"}, {host: "localhost", origin: "https://attacker.example"}, {host: "localhost", fetch: "cross-site"}} {
			r := httptest.NewRequest("POST", "http://localhost"+path, strings.NewReader(`{}`))
			r.Host = tc.host
			r.Header.Set(browserSessionHeader, token)
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("Sec-Fetch-Site", tc.fetch)
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			bridgeStatus(t, w, 403)
		}
	}
	for _, path := range []string{"/api/browser-cut-jobs", "/api/browser-cut-jobs/" + job.ID} {
		bridgeStatus(t, bridgeRequest(t, s, "GET", path, bridgeToken, nil), 403)
	}
	r := httptest.NewRequest("GET", "http://localhost/api/browser-cut-jobs", nil)
	r.SetBasicAuth("operator", "proxy-validated")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	bridgeStatus(t, w, 200)
	bridgeStatus(t, bridgeRequest(t, s, "POST", "/api/bridge-agent/poll", token, map[string]any{}), 401)
}

func TestBrowserMigrationThreeTransactionalAndPreservesLegacyData(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "studio.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE migrations(version INTEGER PRIMARY KEY);INSERT INTO migrations VALUES(1);CREATE TABLE projects(id TEXT PRIMARY KEY,revision INTEGER NOT NULL,document BLOB NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err = migrateBridges(tx); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	legacy := model.DefaultProject()
	legacy.ID, legacy.Revision = uuid.NewString(), 1
	raw, _ := json.Marshal(legacy)
	if _, err = db.Exec("INSERT INTO projects VALUES(?,?,?);INSERT INTO bridges(id,name,token_hash) VALUES('legacy-bridge','Existing local bridge',?)", legacy.ID, legacy.Revision, raw, bridgeTokenHash("old-token")); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE browser_cut_jobs(incompatible TEXT)"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if opened, err := New(dir, t.TempDir(), ""); err == nil {
		opened.Close()
		t.Fatal("incompatible browser migration unexpectedly succeeded")
	}
	db, err = sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='browser_cut_sessions'").Scan(&count); err != nil || count != 0 {
		t.Fatal("failed migration left a partial browser sessions table", count, err)
	}
	if err = db.QueryRow("SELECT count(*) FROM migrations WHERE version=3").Scan(&count); err != nil || count != 0 {
		t.Fatal("failed migration committed version 3", count, err)
	}
	if _, err = db.Exec("DROP TABLE browser_cut_jobs"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := New(dir, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.db.QueryRow("SELECT count(*) FROM migrations WHERE version=3").Scan(&count); err != nil || count != 1 {
		t.Fatal("browser migration 3 missing", count, err)
	}
	got := projectResponse(t, request(t, s, "GET", "/api/projects/"+legacy.ID, nil), 200)
	if !reflect.DeepEqual(got, legacy) {
		t.Fatal("browser migration changed legacy project")
	}
	bridge, err := s.getBridge("legacy-bridge")
	if err != nil || bridge.Name != "Existing local bridge" {
		t.Fatal("browser migration damaged existing local bridge", err)
	}
}

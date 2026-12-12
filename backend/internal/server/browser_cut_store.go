package server

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/heph2/lorebound-print-studio/backend/internal/engine"
)

const browserSessionLifetime = 15 * time.Minute

func migrateBrowserCuts(tx *sql.Tx) error {
	var applied int
	if err := tx.QueryRow("SELECT count(*) FROM migrations WHERE version=3").Scan(&applied); err != nil {
		return err
	}
	if applied != 0 {
		return nil
	}
	_, err := tx.Exec(`CREATE TABLE browser_cut_sessions (
 id TEXT PRIMARY KEY, token_hash BLOB NOT NULL UNIQUE,
 device_json TEXT NOT NULL, firmware TEXT NOT NULL,
 expires_at TEXT NOT NULL, expires_unix INTEGER NOT NULL,
 closed INTEGER NOT NULL DEFAULT 0 CHECK(closed IN (0,1)));
CREATE TABLE browser_cut_jobs (
 id TEXT PRIMARY KEY, session_id TEXT NOT NULL REFERENCES browser_cut_sessions(id),
 kind TEXT NOT NULL CHECK(kind='cut'),
 status TEXT NOT NULL CHECK(status IN ('prepared','running','completed','failed','uncertain','cancelled','expired')),
 created_at TEXT NOT NULL, expires_at TEXT NOT NULL, expires_unix INTEGER NOT NULL,
 message TEXT NOT NULL DEFAULT '', payload_sha256 TEXT NOT NULL,
 payload_json TEXT NOT NULL, device_json TEXT NOT NULL,
 result_json TEXT NOT NULL DEFAULT 'null');
CREATE INDEX browser_cut_jobs_session_status ON browser_cut_jobs(session_id,status);
CREATE UNIQUE INDEX browser_cut_jobs_one_running ON browser_cut_jobs(session_id) WHERE status='running';
CREATE TRIGGER browser_cut_sessions_immutable BEFORE UPDATE OF id,token_hash,device_json,firmware,expires_at,expires_unix ON browser_cut_sessions
 BEGIN SELECT RAISE(ABORT, 'browser cutter session is immutable'); END;
CREATE TRIGGER browser_cut_sessions_no_reopen BEFORE UPDATE OF closed ON browser_cut_sessions WHEN OLD.closed=1 AND NEW.closed!=1
 BEGIN SELECT RAISE(ABORT, 'browser cutter session cannot be reopened'); END;
CREATE TRIGGER browser_cut_jobs_immutable BEFORE UPDATE OF id,session_id,kind,created_at,expires_at,expires_unix,payload_sha256,payload_json,device_json ON browser_cut_jobs
 BEGIN SELECT RAISE(ABORT, 'browser cut job plan is immutable'); END;
CREATE TRIGGER browser_cut_jobs_monotonic BEFORE UPDATE OF status ON browser_cut_jobs
 WHEN OLD.status!=NEW.status AND NOT (
  (OLD.status='prepared' AND NEW.status IN ('running','cancelled','expired')) OR
  (OLD.status='running' AND NEW.status IN ('completed','failed','uncertain')))
 BEGIN SELECT RAISE(ABORT, 'browser cut job cannot be restarted'); END;
INSERT INTO migrations(version) VALUES(3);`)
	return err
}

type BrowserCutSession struct {
	ID        string           `json:"id"`
	Device    engine.CutDevice `json:"device"`
	Firmware  string           `json:"firmware"`
	ExpiresAt string           `json:"expires_at"`
}

type BrowserCutJob struct {
	ID            string             `json:"id"`
	SessionID     string             `json:"session_id"`
	Kind          string             `json:"kind"`
	Status        string             `json:"status"`
	CreatedAt     string             `json:"created_at"`
	ExpiresAt     string             `json:"expires_at"`
	Message       string             `json:"message"`
	PayloadSHA256 string             `json:"payload_sha256"`
	PayloadJSON   string             `json:"payload_json"`
	Payload       *engine.CutPayload `json:"payload"`
	Device        *engine.CutDevice  `json:"device"`
	Result        json.RawMessage    `json:"result"`
}

const browserSessionColumns = "id,device_json,firmware,expires_at"
const browserCutJobColumns = "id,session_id,kind,status,created_at,expires_at,message,payload_sha256,payload_json,device_json,result_json"

func scanBrowserSession(row bridgeScanner) (BrowserCutSession, error) {
	var session BrowserCutSession
	var device string
	err := row.Scan(&session.ID, &device, &session.Firmware, &session.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return session, errNotFound
	}
	if err == nil {
		err = json.Unmarshal([]byte(device), &session.Device)
	}
	return session, err
}

func scanBrowserCutJob(row bridgeScanner) (BrowserCutJob, error) {
	var job BrowserCutJob
	var device, result string
	err := row.Scan(&job.ID, &job.SessionID, &job.Kind, &job.Status, &job.CreatedAt, &job.ExpiresAt, &job.Message, &job.PayloadSHA256, &job.PayloadJSON, &device, &result)
	if errors.Is(err, sql.ErrNoRows) {
		return job, errNotFound
	}
	if err != nil {
		return job, err
	}
	if err = json.Unmarshal([]byte(device), &job.Device); err != nil {
		return job, err
	}
	if err = json.Unmarshal([]byte(job.PayloadJSON), &job.Payload); err != nil {
		return job, err
	}
	job.Result = json.RawMessage(result)
	return job, nil
}

func insertBrowserCutJob(tx *sql.Tx, job BrowserCutJob) error {
	device, err := json.Marshal(job.Device)
	if err != nil {
		return err
	}
	expires, err := time.Parse(time.RFC3339Nano, job.ExpiresAt)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO browser_cut_jobs(id,session_id,kind,status,created_at,expires_at,expires_unix,message,payload_sha256,payload_json,device_json)
 VALUES(?,?,?,?,?,?,?,?,?,?,?)`, job.ID, job.SessionID, job.Kind, job.Status, job.CreatedAt, job.ExpiresAt, expires.UnixMilli(), job.Message, job.PayloadSHA256, job.PayloadJSON, string(device))
	return err
}

func browserSessionTokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// Expiry never makes an active job available again. Session loss is uncertainty,
// not evidence that the cutter stopped or that its hardware buffer is empty.
func expireBrowserCuts(tx *sql.Tx) error {
	if _, err := tx.Exec("UPDATE browser_cut_sessions SET closed=1 WHERE closed=0 AND expires_unix<=?", time.Now().UnixMilli()); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE browser_cut_jobs SET status='uncertain',message='Browser cutter session ended; check the machine and use its physical Pause/Cancel button if needed. This job will not be retried',result_json='null' WHERE status='running' AND session_id IN (SELECT id FROM browser_cut_sessions WHERE closed=1)"); err != nil {
		return err
	}
	_, err := tx.Exec("UPDATE browser_cut_jobs SET status='expired',message='Plan or browser cutter session expired before start; prepare a new plan' WHERE status='prepared' AND (expires_unix<=? OR session_id IN (SELECT id FROM browser_cut_sessions WHERE closed=1))", time.Now().UnixMilli())
	return err
}

func (s *Server) expireBrowserCuts() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = expireBrowserCuts(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Server) restoreBrowserCuts() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("UPDATE browser_cut_sessions SET closed=1 WHERE closed=0"); err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE browser_cut_jobs SET status='uncertain',message='Server restarted after browser start ACK; check the machine and use its physical Pause/Cancel button if needed. This job will not be retried',result_json='null' WHERE status='running'"); err != nil {
		return err
	}
	if err = expireBrowserCuts(tx); err != nil {
		return err
	}
	return tx.Commit()
}

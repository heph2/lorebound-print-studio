package server

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/heph2/lorebound-print-studio/backend/internal/engine"
)

const bridgeOnlineWindow = 15 * time.Second
const bridgeJobLifetime = 120 * time.Second

func migrateBridges(tx *sql.Tx) error {
	var applied int
	if err := tx.QueryRow("SELECT count(*) FROM migrations WHERE version=2").Scan(&applied); err != nil {
		return err
	}
	if applied != 0 {
		return nil
	}
	_, err := tx.Exec(`CREATE TABLE bridges (
 id TEXT PRIMARY KEY, name TEXT NOT NULL, token_hash BLOB NOT NULL UNIQUE,
 last_seen TEXT NOT NULL DEFAULT '', armed INTEGER NOT NULL DEFAULT 0,
 device_json TEXT NOT NULL DEFAULT 'null', revoked INTEGER NOT NULL DEFAULT 0);
CREATE TABLE cut_jobs (
 id TEXT PRIMARY KEY, bridge_id TEXT NOT NULL REFERENCES bridges(id),
 kind TEXT NOT NULL CHECK(kind IN ('scan','probe','cut')),
 status TEXT NOT NULL CHECK(status IN ('prepared','queued','claimed','running','completed','failed','uncertain','cancelled','expired')),
 created_at TEXT NOT NULL, expires_at TEXT NOT NULL, expires_unix INTEGER NOT NULL,
 message TEXT NOT NULL DEFAULT '', payload_sha256 TEXT NOT NULL DEFAULT '',
 payload_json TEXT NOT NULL DEFAULT '', device_json TEXT NOT NULL DEFAULT 'null',
 transport TEXT NOT NULL DEFAULT '', result_json TEXT NOT NULL DEFAULT 'null');
CREATE INDEX cut_jobs_bridge_status ON cut_jobs(bridge_id,status);
CREATE TRIGGER cut_jobs_immutable BEFORE UPDATE OF bridge_id,kind,created_at,expires_at,expires_unix,payload_sha256,payload_json,device_json,transport ON cut_jobs
 BEGIN SELECT RAISE(ABORT, 'cut job plan is immutable'); END;
INSERT INTO migrations(version) VALUES(2);`)
	return err
}

type Bridge struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	LastSeen string            `json:"last_seen"`
	Online   bool              `json:"online"`
	Armed    bool              `json:"armed"`
	Device   *engine.CutDevice `json:"device"`
	Revoked  bool              `json:"revoked"`
}

type CutJob struct {
	ID            string             `json:"id"`
	BridgeID      string             `json:"bridge_id"`
	Kind          string             `json:"kind"`
	Status        string             `json:"status"`
	CreatedAt     string             `json:"created_at"`
	ExpiresAt     string             `json:"expires_at"`
	Message       string             `json:"message"`
	PayloadSHA256 string             `json:"payload_sha256"`
	PayloadJSON   string             `json:"payload_json"`
	Payload       *engine.CutPayload `json:"payload"`
	Device        *engine.CutDevice  `json:"device"`
	Transport     string             `json:"transport,omitempty"`
	Result        json.RawMessage    `json:"result"`
}

type bridgeScanner interface{ Scan(...any) error }

func scanBridge(row bridgeScanner) (Bridge, error) {
	var b Bridge
	var device string
	err := row.Scan(&b.ID, &b.Name, &b.LastSeen, &b.Armed, &device, &b.Revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return b, errNotFound
	}
	if err != nil {
		return b, err
	}
	if err = json.Unmarshal([]byte(device), &b.Device); err != nil {
		return b, err
	}
	seen, err := time.Parse(time.RFC3339Nano, b.LastSeen)
	elapsed := time.Since(seen)
	b.Online = err == nil && !b.Revoked && elapsed >= 0 && elapsed <= bridgeOnlineWindow
	b.Armed = b.Armed && b.Online
	return b, nil
}

const bridgeColumns = "id,name,last_seen,armed,device_json,revoked"
const cutJobColumns = "id,bridge_id,kind,status,created_at,expires_at,message,payload_sha256,payload_json,device_json,transport,result_json"

func scanCutJob(row bridgeScanner) (CutJob, error) {
	var j CutJob
	var device, result string
	err := row.Scan(&j.ID, &j.BridgeID, &j.Kind, &j.Status, &j.CreatedAt, &j.ExpiresAt, &j.Message, &j.PayloadSHA256, &j.PayloadJSON, &device, &j.Transport, &result)
	if errors.Is(err, sql.ErrNoRows) {
		return j, errNotFound
	}
	if err != nil {
		return j, err
	}
	if err = json.Unmarshal([]byte(device), &j.Device); err != nil {
		return j, err
	}
	j.Result = json.RawMessage(result)
	if j.PayloadJSON != "" {
		var payload engine.CutPayload
		if err = json.Unmarshal([]byte(j.PayloadJSON), &payload); err != nil {
			return j, err
		}
		j.Payload = &payload
	}
	return j, nil
}

func (s *Server) getBridge(id string) (Bridge, error) {
	return scanBridge(s.db.QueryRow("SELECT "+bridgeColumns+" FROM bridges WHERE id=?", id))
}

func (s *Server) getCutJob(id string) (CutJob, error) {
	if err := expireCutJobs(s.db); err != nil {
		return CutJob{}, err
	}
	return scanCutJob(s.db.QueryRow("SELECT "+cutJobColumns+" FROM cut_jobs WHERE id=?", id))
}

type bridgeExecer interface {
	Exec(string, ...any) (sql.Result, error)
}

func expireCutJobs(db bridgeExecer) error {
	_, err := db.Exec("UPDATE cut_jobs SET status='expired',message='Job expired before dispatch; prepare a new plan' WHERE status IN ('prepared','queued') AND expires_unix<=?", time.Now().UnixMilli())
	return err
}

// Recovery is deliberately one-way: no active job ever becomes claimable again.
func (s *Server) restoreBridges() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("UPDATE bridges SET armed=0,last_seen=''"); err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE cut_jobs SET status='uncertain',message='Server restarted after dispatch; check the machine and use its physical Pause/Cancel button if needed. This job will not be retried' WHERE status IN ('claimed','running')"); err != nil {
		return err
	}
	if err = expireCutJobs(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func bridgeTokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func insertCutJob(tx *sql.Tx, j CutJob) error {
	device, err := json.Marshal(j.Device)
	if err != nil {
		return err
	}
	expires, err := time.Parse(time.RFC3339Nano, j.ExpiresAt)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO cut_jobs(id,bridge_id,kind,status,created_at,expires_at,expires_unix,message,payload_sha256,payload_json,device_json,transport)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, j.ID, j.BridgeID, j.Kind, j.Status, j.CreatedAt, j.ExpiresAt, expires.UnixMilli(), j.Message, j.PayloadSHA256, j.PayloadJSON, string(device), j.Transport)
	return err
}

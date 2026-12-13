package server

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/google/uuid"
	"github.com/heph2/lorebound-print-studio/backend/internal/engine"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
	_ "github.com/mattn/go-sqlite3"
)

var errConflict = errors.New("revision conflict: reload the project before saving")
var errNotFound = errors.New("not found")

func openDB(dir string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "exports"), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite3", filepath.Join(dir, "studio.db")+"?_foreign_keys=on&_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	// A schema version and transactional migrations keep on-disk changes explicit.
	tx, err := db.Begin()
	if err != nil {
		db.Close()
		return nil, err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`CREATE TABLE IF NOT EXISTS migrations(version INTEGER PRIMARY KEY);
 CREATE TABLE IF NOT EXISTS projects(id TEXT PRIMARY KEY, revision INTEGER NOT NULL, document BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS assets(id TEXT PRIMARY KEY, document BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS project_assets(project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,asset_id TEXT NOT NULL REFERENCES assets(id),PRIMARY KEY(project_id,asset_id));
 CREATE TABLE IF NOT EXISTS revisions(project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,revision INTEGER NOT NULL,document BLOB NOT NULL,PRIMARY KEY(project_id,revision));
 CREATE TABLE IF NOT EXISTS jobs(id TEXT PRIMARY KEY,project_id TEXT NOT NULL REFERENCES projects(id),document BLOB NOT NULL,snapshot BLOB NOT NULL);
 INSERT OR IGNORE INTO migrations(version) VALUES(1);`)
	if err == nil {
		err = migrateBridges(tx)
	}
	if err == nil {
		err = migrateBrowserCuts(tx)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }
func (s *Server) getProject(id string) (model.Project, error) {
	var b []byte
	err := s.db.QueryRow("SELECT document FROM projects WHERE id=?", id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Project{}, errNotFound
	}
	if err != nil {
		return model.Project{}, err
	}
	var p model.Project
	err = json.Unmarshal(b, &p)
	return p, err
}
func (s *Server) listProjects() ([]model.Project, error) {
	rows, err := s.db.Query("SELECT document FROM projects ORDER BY rowid DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Project{}
	for rows.Next() {
		var b []byte
		var p model.Project
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
func assetRefs(p model.Project) map[string]bool {
	out := map[string]bool{}
	add := func(id string) {
		if id != "" {
			out[id] = true
		}
	}
	add(p.DefaultBack)
	add(p.Profile.ReferenceAsset)
	for _, c := range p.Cards {
		for _, side := range []model.Side{c.Front, c.Back} {
			add(side.Artwork)
			add(side.White)
			add(side.Varnish)
		}
	}
	return out
}
func (s *Server) saveProject(p model.Project, create bool) (model.Project, error) {
	if err := validateProject(p); err != nil {
		return p, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	if create {
		p.ID = uuid.NewString()
		p.Revision = 1
		p.CreatedAt = now()
	} else {
		var b []byte
		var previous model.Project
		err = tx.QueryRow("SELECT document FROM projects WHERE id=?", p.ID).Scan(&b)
		if errors.Is(err, sql.ErrNoRows) {
			return p, errNotFound
		}
		if err != nil {
			return p, err
		}
		if err = json.Unmarshal(b, &previous); err != nil {
			return p, err
		}
		if p.Revision != previous.Revision {
			return p, errConflict
		}
		p.Revision++
		p.CreatedAt = previous.CreatedAt
	}
	p.UpdatedAt = now()
	p.Profile.Verified = false // Only draft workflows are supported until physical calibration is implemented.
	if p.Cards == nil {
		p.Cards = []model.Card{}
	}
	if p.Profile.Exclusions == nil {
		p.Profile.Exclusions = []model.Rect{}
	}
	b, err := json.Marshal(p)
	if err != nil {
		return p, err
	}
	_, err = tx.Exec("INSERT INTO projects(id,revision,document) VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET revision=excluded.revision,document=excluded.document", p.ID, p.Revision, b)
	if err != nil {
		return p, err
	}
	if _, err = tx.Exec("DELETE FROM project_assets WHERE project_id=?", p.ID); err != nil {
		return p, err
	}
	for id := range assetRefs(p) {
		if _, err = tx.Exec("INSERT INTO project_assets(project_id,asset_id) VALUES(?,?)", p.ID, id); err != nil {
			return p, fmt.Errorf("unknown asset %s", id)
		}
	}
	_, err = tx.Exec("INSERT INTO revisions(project_id,revision,document) VALUES(?,?,?)", p.ID, p.Revision, b)
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}
func (s *Server) assetMap() (map[string]model.Asset, error) {
	rows, err := s.db.Query("SELECT document FROM assets")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]model.Asset{}
	for rows.Next() {
		var b []byte
		var a model.Asset
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &a); err != nil {
			return nil, err
		}
		out[a.ID] = a
	}
	return out, rows.Err()
}
func (s *Server) getAsset(id string) (model.Asset, error) {
	var b []byte
	var a model.Asset
	err := s.db.QueryRow("SELECT document FROM assets WHERE id=?", id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return a, errNotFound
	}
	if err != nil {
		return a, err
	}
	err = json.Unmarshal(b, &a)
	return a, err
}
func (s *Server) projectAssetMap(p model.Project) (map[string]model.Asset, error) {
	out := map[string]model.Asset{}
	for id := range assetRefs(p) {
		a, err := s.getAsset(id)
		if errors.Is(err, errNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[id] = a
	}
	return out, nil
}
func rasterMime(data []byte) string {
	switch {
	case len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		return "image/png"
	case len(data) >= 3 && string(data[:3]) == "\xff\xd8\xff":
		return "image/jpeg"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	case len(data) >= 4 && (string(data[:4]) == "II*\x00" || string(data[:4]) == "MM\x00*"):
		return "image/tiff"
	}
	return ""
}
func (s *Server) storeAsset(name string, data []byte) (model.Asset, error) {
	var a model.Asset
	if len(data) == 0 || len(data) > 32<<20 {
		return a, errors.New("each raster must be 1 byte–32 MiB")
	}
	mime := rasterMime(data)
	if mime == "" {
		return a, errors.New("only PNG, JPEG, WebP and TIFF rasters are accepted; SVG/PDF/network resources are disabled")
	}
	digest := sha256.Sum256(data)
	id := hex.EncodeToString(digest[:])
	if existing, err := s.getAsset(id); err == nil {
		return existing, nil
	} else if !errors.Is(err, errNotFound) {
		return a, err
	}
	img, err := vips.LoadImageFromBuffer(data, vips.NewImportParams())
	if err != nil {
		return a, fmt.Errorf("invalid image: %w", err)
	}
	if err = img.AutoRotate(); err != nil {
		img.Close()
		return a, err
	}
	w, h := img.Width(), img.Height()
	img.Close()
	if w <= 0 || h <= 0 || int64(w)*int64(h) > 50_000_000 {
		return a, errors.New("image exceeds 50 megapixel limit")
	}
	a = model.Asset{ID: id, Hash: id, Name: filepath.Base(strings.ReplaceAll(name, "\\", "/")), Mime: mime, Width: w, Height: h, Size: int64(len(data))}
	target := filepath.Join(s.assetDir, id)
	if err = atomicFile(target, func(w io.Writer) error { _, err := w.Write(data); return err }); err != nil {
		return a, err
	}
	b, err := json.Marshal(a)
	if err != nil {
		return a, err
	}
	_, err = s.db.Exec("INSERT OR IGNORE INTO assets(id,document) VALUES(?,?)", id, b)
	return a, err
}
func atomicFile(path string, write func(io.Writer) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".pending-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = write(f); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
func validateProject(p model.Project) error {
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > 200 {
		return errors.New("project name must contain 1–200 bytes")
	}
	g := p.Geometry
	if g.Width < 1000 || g.Width > 400000 || g.Height < 1000 || g.Height > 400000 || g.Bleed < 0 || g.Bleed > 10000 || g.Safe < 0 || g.Safe > 200000 || g.Safe*2 >= min(g.Width, g.Height) || g.Radius < 0 || g.Radius > 200000 || g.Radius*2 > min(g.Width, g.Height) {
		return errors.New("invalid card dimensions, radius, bleed or safe inset")
	}
	pr := p.Profile
	if pr.PageWidth < 10000 || pr.PageWidth > 500000 || pr.PageHeight < 10000 || pr.PageHeight > 500000 || pr.Margin < 0 || pr.Margin > 250000 || pr.Margin*2 >= min(pr.PageWidth, pr.PageHeight) || pr.Gap < 0 || pr.Gap > 50000 {
		return errors.New("invalid page dimensions, margin or gap")
	}
	if err := engine.ValidateRaster(p); err != nil {
		return err
	}
	if p.Flip != "long" && p.Flip != "short" {
		return errors.New("flip must be long or short")
	}
	for _, pt := range []model.Point{p.FrontOffset, p.BackOffset} {
		if pt.X < -20000 || pt.X > 20000 || pt.Y < -20000 || pt.Y > 20000 {
			return errors.New("calibration offsets must be within ±20 mm")
		}
	}
	if len(pr.Exclusions) > 100 {
		return errors.New("at most 100 exclusion rectangles")
	}
	for _, r := range pr.Exclusions {
		if r.X < 0 || r.Y < 0 || r.Width <= 0 || r.Height <= 0 || r.Width > pr.PageWidth || r.Height > pr.PageHeight || r.X > pr.PageWidth-r.Width || r.Y > pr.PageHeight-r.Height {
			return errors.New("exclusion outside page")
		}
	}
	if len(p.Cards) > 1000 {
		return errors.New("at most 1000 unique cards")
	}
	ids := map[string]bool{}
	total := 0
	for _, c := range p.Cards {
		if _, err := uuid.Parse(c.ID); err != nil {
			return errors.New("card ID must be UUID")
		}
		if ids[c.ID] {
			return errors.New("duplicate card ID")
		}
		ids[c.ID] = true
		if strings.TrimSpace(c.Name) == "" || len(c.Name) > 300 {
			return errors.New("card name must contain 1–300 bytes")
		}
		if c.Quantity < 1 || c.Quantity > 1000 {
			return errors.New("card quantity must be 1–1000")
		}
		total += c.Quantity
		for _, side := range []model.Side{c.Front, c.Back} {
			if side.Fit != "fill" && side.Fit != "fit" {
				return errors.New("fit must be fill or fit")
			}
			if side.BleedMode != "extend" && side.BleedMode != "mirror" && side.BleedMode != "none" && side.BleedMode != "scale" && side.BleedMode != "source" {
				return errors.New("unsupported bleed mode")
			}
			if side.BleedMode == "source" && side.SourceCrop == nil {
				return errors.New("source bleed requires source_crop")
			}
			if crop := side.SourceCrop; crop != nil && (crop.X < 0 || crop.Y < 0 || crop.Width <= 0 || crop.Height <= 0) {
				return errors.New("source_crop requires nonnegative origins and positive dimensions")
			}
			for _, m := range []string{side.WhiteMode, side.VarnishMode} {
				if m != "empty" && m != "full" && m != "alpha" && m != "imported" {
					return errors.New("mask mode must be empty, full, alpha or imported")
				}
			}
		}
	}
	if total > 1000 {
		return errors.New("at most 1000 card copies per project")
	}
	return nil
}

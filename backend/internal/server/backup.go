package server

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

type backupDocument struct {
	Schema  int           `json:"schema"`
	Project model.Project `json:"project"`
}

func (s *Server) backup(w http.ResponseWriter, r *http.Request) {
	p, err := s.getProject(r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	assets, err := s.projectAssetMap(p)
	if err != nil {
		failure(w, err)
		return
	}
	refs := assetRefs(p)
	var size int64
	for id := range refs {
		a, ok := assets[id]
		if !ok {
			failure(w, fmt.Errorf("missing asset %s", id))
			return
		}
		size += a.Size
	}
	if size > 120<<20 {
		failure(w, errors.New("portable backup exceeds 120 MiB original assets; back up persistent volume instead"))
		return
	}
	f, err := os.CreateTemp(s.exportDir, ".backup-*.zip")
	if err != nil {
		failure(w, err)
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()
	z := zip.NewWriter(f)
	entry, err := z.Create("project.json")
	if err == nil {
		err = json.NewEncoder(entry).Encode(backupDocument{Schema: 1, Project: p})
	}
	for id := range refs {
		if err != nil {
			break
		}
		var dst io.Writer
		dst, err = z.Create("assets/" + id)
		if err != nil {
			break
		}
		var src *os.File
		src, err = os.Open(filepath.Join(s.assetDir, id))
		if err == nil {
			_, err = io.Copy(dst, src)
			src.Close()
		}
	}
	closeErr := z.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		failure(w, err)
		return
	}
	if _, err = f.Seek(0, 0); err != nil {
		failure(w, err)
		return
	}
	stat, err := f.Stat()
	if err != nil {
		failure(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="lorebound-project.zip"`)
	http.ServeContent(w, r, "lorebound-project.zip", stat.ModTime(), f)
}
func (s *Server) restore(w http.ResponseWriter, r *http.Request) {
	defer cleanupUploads(r)
	files, err := readUploads(r)
	if err != nil {
		failure(w, err)
		return
	}
	if len(files) != 1 {
		failure(w, errors.New("upload exactly one project backup ZIP"))
		return
	}
	zr, err := zip.NewReader(bytes.NewReader(files[0].Data), int64(len(files[0].Data)))
	if err != nil {
		failure(w, err)
		return
	}
	if len(zr.File) > 1002 {
		failure(w, errors.New("too many backup entries"))
		return
	}
	entries := map[string][]byte{}
	total := uint64(0)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !f.Mode().IsRegular() || strings.Contains(f.Name, "\\") || strings.Contains(f.Name, "..") || (f.Name != "project.json" && (!strings.HasPrefix(f.Name, "assets/") || !hashPattern.MatchString(strings.TrimPrefix(f.Name, "assets/")))) {
			failure(w, errors.New("invalid backup entry path or file type"))
			return
		}
		if _, ok := entries[f.Name]; ok {
			failure(w, errors.New("duplicate backup entry"))
			return
		}
		total += f.UncompressedSize64
		if f.UncompressedSize64 > 32<<20 || total > 128<<20 {
			failure(w, errors.New("backup exceeds size limits"))
			return
		}
		src, e := f.Open()
		if e != nil {
			failure(w, e)
			return
		}
		b, e := io.ReadAll(io.LimitReader(src, 32<<20+1))
		src.Close()
		if e != nil || len(b) > 32<<20 {
			failure(w, errors.New("invalid expanded backup entry"))
			return
		}
		entries[f.Name] = b
	}
	var doc backupDocument
	b, ok := entries["project.json"]
	if !ok {
		failure(w, errors.New("project.json missing"))
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&doc); err != nil {
		failure(w, err)
		return
	}
	if doc.Schema != 1 {
		failure(w, errors.New("unsupported backup schema"))
		return
	}
	if err = validateProject(doc.Project); err != nil {
		failure(w, err)
		return
	}
	refs := assetRefs(doc.Project)
	for id := range refs {
		b, ok := entries["assets/"+id]
		if !ok {
			failure(w, fmt.Errorf("backup missing asset %s", id))
			return
		}
		h := sha256.Sum256(b)
		if hex.EncodeToString(h[:]) != id {
			failure(w, errors.New("backup asset hash mismatch"))
			return
		}
	}
	if len(entries) != len(refs)+1 {
		failure(w, errors.New("unexpected unreferenced backup entries"))
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range refs {
		if _, err = s.storeAsset(id, entries["assets/"+id]); err != nil {
			failure(w, err)
			return
		}
	}
	p := doc.Project
	p.Archived = false
	p.Name += " · ripristino"
	p, err = s.saveProject(p, true)
	if err != nil {
		failure(w, err)
		return
	}
	jsonResponse(w, 201, p)
}

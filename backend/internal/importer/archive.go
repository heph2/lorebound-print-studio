package importer

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"unicode/utf8"
)

type importBudget struct {
	expanded int64
	entries  int
}

func collect(ctx context.Context, files []File) ([]source, []string, error) {
	if len(files) > MaxFiles {
		return nil, nil, fmt.Errorf("import has %d uploads; maximum is %d", len(files), MaxFiles)
	}
	var input int64
	for _, f := range files {
		if int64(len(f.Data)) > MaxInputBytes-input {
			return nil, nil, fmt.Errorf("%s: input exceeds %d bytes", f.Name, MaxInputBytes)
		}
		input += int64(len(f.Data))
		if err := validPath(f.Name, false); err != nil {
			return nil, nil, fmt.Errorf("%q: %w", f.Name, err)
		}
	}
	// Sort a copy: the caller's upload slice is never reordered or changed.
	ordered := append([]File(nil), files...)
	sort.SliceStable(ordered, func(i, j int) bool { return naturalLess(ordered[i].Name, ordered[j].Name) })
	seen := map[string]bool{}
	direct := source{name: "uploads", entries: map[string]*entry{}}
	sources := []source{}
	warnings := []string{}
	budget := importBudget{}
	for _, f := range ordered {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if seen[f.Name] {
			return nil, nil, fmt.Errorf("%q: duplicate upload filename; rename files instead of guessing a mapping", f.Name)
		}
		seen[f.Name] = true
		if !strings.EqualFold(path.Ext(f.Name), ".zip") {
			if err := allowedContent(f.Name, nil); err != nil {
				return nil, nil, err
			}
		}
		if strings.EqualFold(path.Ext(f.Name), ".zip") || zipMagic(f.Data) {
			src, err := expandZIP(ctx, f, &budget)
			if err != nil {
				return nil, nil, err
			}
			sources = append(sources, src)
			continue
		}
		budget.entries++
		if budget.entries > MaxFiles {
			return nil, nil, fmt.Errorf("%q: import exceeds %d expanded entries", f.Name, MaxFiles)
		}
		if int64(len(f.Data)) > MaxExpandedBytes-budget.expanded {
			return nil, nil, fmt.Errorf("%q: import exceeds %d expanded bytes", f.Name, MaxExpandedBytes)
		}
		budget.expanded += int64(len(f.Data))
		if err := allowedContent(f.Name, f.Data); err != nil {
			return nil, nil, err
		}
		direct.entries[f.Name] = &entry{name: f.Name, label: f.Name, data: f.Data}
	}
	if len(direct.entries) > 0 {
		sources = append(sources, direct)
	}
	return sources, warnings, nil
}

func expandZIP(ctx context.Context, f File, budget *importBudget) (source, error) {
	src := source{name: f.Name, entries: map[string]*entry{}}
	if err := boundZIPDirectory(ctx, f.Data, MaxFiles-budget.entries); err != nil {
		return src, fmt.Errorf("%q: %w", f.Name, err)
	}
	reader, err := zip.NewReader(bytes.NewReader(f.Data), int64(len(f.Data)))
	if err != nil {
		return src, fmt.Errorf("%q: invalid ZIP: %w", f.Name, err)
	}
	if len(reader.File) > MaxFiles-budget.entries {
		return src, fmt.Errorf("%q: import exceeds %d expanded entries (directories count too)", f.Name, MaxFiles)
	}
	budget.entries += len(reader.File)
	seen := map[string]bool{}
	var declared uint64
	for _, zf := range reader.File {
		if err := ctx.Err(); err != nil {
			return src, err
		}
		label := f.Name + ":" + zf.Name
		mode := zf.Mode()
		directory := mode.IsDir()
		if err := validPath(zf.Name, directory); err != nil {
			return src, fmt.Errorf("%q: %w", label, err)
		}
		if mode.Type() != 0 && mode.Type() != fs.ModeDir {
			return src, fmt.Errorf("%q: symlinks and special archive entries are not allowed", label)
		}
		key := strings.TrimSuffix(zf.Name, "/")
		if seen[key] {
			return src, fmt.Errorf("%q: repeated ZIP path; mapping is ambiguous", label)
		}
		seen[key] = true
		if directory {
			if zf.UncompressedSize64 != 0 {
				return src, fmt.Errorf("%q: directory contains data", label)
			}
			continue
		}
		if zf.UncompressedSize64 > uint64(MaxExpandedBytes-budget.expanded)-declared {
			return src, fmt.Errorf("%q: import exceeds %d expanded bytes", label, MaxExpandedBytes)
		}
		declared += zf.UncompressedSize64
		if err := allowedContent(label, nil); err != nil {
			return src, err
		}
	}
	for _, zf := range reader.File {
		if zf.Mode().IsDir() {
			continue
		}
		if err := ctx.Err(); err != nil {
			return src, err
		}
		label := f.Name + ":" + zf.Name
		stream, err := zf.Open()
		if err != nil {
			return src, fmt.Errorf("%q: cannot open ZIP member: %w", label, err)
		}
		remaining := MaxExpandedBytes - budget.expanded
		data, readErr := io.ReadAll(io.LimitReader(cancelReader{ctx: ctx, reader: stream}, remaining+1))
		closeErr := stream.Close()
		if readErr != nil {
			return src, fmt.Errorf("%q: corrupt ZIP member: %w", label, readErr)
		}
		if closeErr != nil {
			return src, fmt.Errorf("%q: cannot close ZIP member: %w", label, closeErr)
		}
		if int64(len(data)) > remaining {
			return src, fmt.Errorf("%q: import exceeds %d expanded bytes", label, MaxExpandedBytes)
		}
		if uint64(len(data)) != zf.UncompressedSize64 {
			return src, fmt.Errorf("%q: ZIP expanded size does not match its header", label)
		}
		budget.expanded += int64(len(data))
		if err := allowedContent(label, data); err != nil {
			return src, err
		}
		src.entries[zf.Name] = &entry{name: zf.Name, label: label, data: data}
	}
	return src, nil
}

type cancelReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r cancelReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

func validPath(name string, directory bool) error {
	if !utf8.ValidString(name) || strings.ContainsAny(name, "\\:\x00") {
		return fmt.Errorf("unsafe path: use UTF-8 relative paths without backslashes, drive letters or NUL")
	}
	if directory {
		name = strings.TrimSuffix(name, "/")
	}
	if name == "" || strings.HasPrefix(name, "/") {
		return fmt.Errorf("unsafe path: absolute or empty paths are forbidden")
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." {
			return fmt.Errorf("unsafe path: empty, '.' and '..' components are forbidden")
		}
	}
	return nil
}

func supportedImage(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".tif", ".tiff":
		return true
	}
	return false
}

func zipMagic(data []byte) bool {
	return bytes.HasPrefix(data, []byte("PK\x03\x04")) || bytes.HasPrefix(data, []byte("PK\x05\x06")) || bytes.HasPrefix(data, []byte("PK\x07\x08"))
}

func allowedContent(name string, data []byte) error {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".svg", ".svgz":
		return fmt.Errorf("%q: SVG artwork is not supported; rasterize it to PNG first", name)
	case ".pdf":
		return fmt.Errorf("%q: PDF is not card artwork; add calibration reference PDFs through the reference workflow", name)
	case ".zip", ".7z", ".rar", ".tar", ".gz", ".tgz", ".bz2", ".tbz", ".tbz2", ".xz", ".txz", ".zst", ".tzst", ".jar", ".apk", ".cbz", ".iso", ".cab", ".ar", ".deb", ".rpm":
		return fmt.Errorf("%q: nested or unsupported archives are not allowed", name)
	}
	archive := zipMagic(data) || bytes.HasPrefix(data, []byte{0x1f, 0x8b}) || bytes.HasPrefix(data, []byte("7z\xbc\xaf\x27\x1c")) || bytes.HasPrefix(data, []byte("Rar!\x1a\x07")) || bytes.HasPrefix(data, []byte("BZh")) || bytes.HasPrefix(data, []byte{0xfd, '7', 'z', 'X', 'Z', 0}) || bytes.HasPrefix(data, []byte{0x28, 0xb5, 0x2f, 0xfd}) || (len(data) >= 262 && string(data[257:262]) == "ustar")
	if archive {
		return fmt.Errorf("%q: archive content is not allowed inside artwork imports", name)
	}
	return nil
}

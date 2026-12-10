package importer

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"reflect"
	"strings"
	"testing"

	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

func assertRejectedBeforeStore(t *testing.T, files []File, fragment string) {
	t.Helper()
	calls := []string{}
	result, err := Import(context.Background(), files, testStore(&calls))
	if err == nil || !strings.Contains(err.Error(), fragment) || len(calls) != 0 || !reflect.DeepEqual(result, Result{}) {
		t.Fatalf("wanted error containing %q, zero result and no store; got %v / %+v / %v", fragment, err, result, calls)
	}
}

func TestZIPRejectsUnsafePathsAndSpecialEntries(t *testing.T) {
	art := testPNG(t, 1)
	for _, name := range []string{"../escape.png", "dir/../../escape.png", "/absolute.png", "C:/drive.png", `dir\escape.png`, "./local.png", "dir//empty.png", "dir/./local.png", "dir/../escape.png", "NUL\x00.png", string([]byte{'x', 0xff, '.', 'p', 'n', 'g'})} {
		t.Run(fmt.Sprintf("path %q", name), func(t *testing.T) {
			archive := testZIP(t, zipMember{name: "good.png", data: art}, zipMember{name: name, data: art})
			assertRejectedBeforeStore(t, []File{{Name: "hostile.zip", Data: archive}}, "unsafe path")
		})
	}
	for _, mode := range []fs.FileMode{fs.ModeSymlink | 0777, fs.ModeNamedPipe | 0600, fs.ModeSocket | 0600, fs.ModeDevice | 0600} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			archive := testZIP(t, zipMember{name: "good.png", data: art}, zipMember{name: "link.png", mode: mode, data: []byte("/etc/passwd")})
			assertRejectedBeforeStore(t, []File{{Name: "hostile.zip", Data: archive}}, "special archive entries")
		})
	}
	archive := testZIP(t, zipMember{name: "same.png", data: art}, zipMember{name: "same.png", data: art})
	assertRejectedBeforeStore(t, []File{{Name: "duplicate.zip", Data: archive}}, "repeated ZIP path")
	archive = testZIP(t, zipMember{name: "directory/", mode: fs.ModeDir | 0700})
	central := bytes.Index(archive, []byte("PK\x01\x02"))
	if central < 0 {
		t.Fatal("missing central directory")
	}
	binary.LittleEndian.PutUint32(archive[central+24:central+28], 1)
	assertRejectedBeforeStore(t, []File{{Name: "directory.zip", Data: archive}}, "directory contains data")
}

func TestZIPRejectsNestedAndDisguisedArchivesEvenUnreferenced(t *testing.T) {
	art := testPNG(t, 1)
	manifest := []byte(`{"cards":[{"front":{"artwork":"good.png"}}]}`)
	for _, name := range []string{"nested.zip", "nested.ZIP", "nested.tar", "nested.gz", "nested.7z", "nested.rar", "nested.tgz", "nested.jar", "nested.zst"} {
		t.Run(name, func(t *testing.T) {
			archive := testZIP(t, zipMember{name: "manifest.json", data: manifest}, zipMember{name: "good.png", data: art}, zipMember{name: name, data: []byte("even an invalid archive is prohibited")})
			assertRejectedBeforeStore(t, []File{{Name: "outer.zip", Data: archive}}, "archives are not allowed")
		})
	}
	payloads := [][]byte{testZIP(t, zipMember{name: "inner.png", data: art}), []byte("\x1f\x8bhidden gzip"), []byte("7z\xbc\xaf\x27\x1c"), []byte("Rar!\x1a\x07"), []byte("BZh9"), []byte("\xfd7zXZ\x00"), {0x28, 0xb5, 0x2f, 0xfd}}
	tar := make([]byte, 512)
	copy(tar[257:], "ustar")
	payloads = append(payloads, tar)
	for i, payload := range payloads {
		t.Run(fmt.Sprintf("disguised%d", i), func(t *testing.T) {
			archive := testZIP(t, zipMember{name: "manifest.json", data: manifest}, zipMember{name: "good.png", data: art}, zipMember{name: "hidden.png", data: payload})
			assertRejectedBeforeStore(t, []File{{Name: "outer.zip", Data: archive}}, "archive content")
		})
	}
}

func TestZIPRejectsMalformedAndCRCFailureBeforeStorage(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("not a ZIP"), []byte("PK\x03\x04truncated")} {
		assertRejectedBeforeStore(t, []File{{Name: "broken.zip", Data: data}}, "invalid ZIP")
	}
	art := testPNG(t, 1)
	data := testZIP(t, zipMember{name: "good.png", data: art}, zipMember{name: "bad.png", data: art})
	central := bytes.Index(data, []byte("PK\x01\x02"))
	if central < 0 {
		t.Fatal("missing central directory")
	}
	data[central+16] ^= 0xff
	assertRejectedBeforeStore(t, []File{{Name: "crc.zip", Data: data}}, "corrupt ZIP member")
}

func TestZIPExpandedSizePreflightUsesAggregateBudget(t *testing.T) {
	for _, sizes := range [][]uint32{{uint32(MaxExpandedBytes + 1)}, {uint32(MaxExpandedBytes/2 + 1), uint32(MaxExpandedBytes/2 + 1)}} {
		members := make([]zipMember, len(sizes))
		for i := range members {
			members[i] = zipMember{name: fmt.Sprintf("card%d.png", i), data: []byte("tiny compressed data")}
		}
		data := testZIP(t, members...)
		position := 0
		for _, size := range sizes {
			index := bytes.Index(data[position:], []byte("PK\x01\x02"))
			if index < 0 {
				t.Fatal("missing central directory")
			}
			index += position
			binary.LittleEndian.PutUint32(data[index+24:index+28], size)
			position = index + 46
		}
		assertRejectedBeforeStore(t, []File{{Name: "bomb.zip", Data: data}}, fmt.Sprint(MaxExpandedBytes))
	}
	// Exercise the exact remaining boundary without allocating a 256 MiB bomb.
	budget := importBudget{expanded: MaxExpandedBytes - 4}
	src, err := expandZIP(context.Background(), File{Name: "edge.zip", Data: testZIP(t, zipMember{name: "edge.png", data: []byte("1234")})}, &budget)
	if err != nil || budget.expanded != MaxExpandedBytes || len(src.entries["edge.png"].data) != 4 {
		t.Fatalf("exact expanded limit rejected: %+v %v", budget, err)
	}
	_, err = expandZIP(context.Background(), File{Name: "overflow.zip", Data: testZIP(t, zipMember{name: "overflow.png", data: []byte("1")})}, &budget)
	if err == nil || !strings.Contains(err.Error(), fmt.Sprint(MaxExpandedBytes)) {
		t.Fatalf("aggregate overflow accepted: %v", err)
	}
}

func TestZIPExpandedEntryCountIncludesDirectoriesAcrossArchives(t *testing.T) {
	members := make([]zipMember, MaxFiles+1)
	for i := range members {
		members[i] = zipMember{name: fmt.Sprintf("dir%d/", i), mode: fs.ModeDir | 0700}
	}
	assertRejectedBeforeStore(t, []File{{Name: "count.zip", Data: testZIP(t, members...)}}, "1000 expanded entries")
	art := testPNG(t, 1)
	files := []File{{Name: "a.zip", Data: testZIP(t, members[:MaxFiles]...)}, {Name: "b.png", Data: art}}
	assertRejectedBeforeStore(t, files, "1000 expanded entries")
	files = []File{{Name: "a.zip", Data: testZIP(t, members[:MaxFiles-1]...)}, {Name: "b.zip", Data: testZIP(t, zipMember{name: "card.png", data: art})}}
	calls := []string{}
	result, err := Import(context.Background(), files, testStore(&calls))
	if err != nil || len(result.Cards) != 1 {
		t.Fatalf("exact count limit rejected: %+v %v", result, err)
	}
}

func TestImportInputAndUploadCountBounds(t *testing.T) {
	files := make([]File, 129)
	shared := make([]byte, 1<<20)
	for i := range files {
		files[i] = File{Name: fmt.Sprintf("card%d.png", i), Data: shared}
	}
	assertRejectedBeforeStore(t, files, fmt.Sprint(MaxInputBytes))
	files = make([]File, MaxFiles+1)
	assertRejectedBeforeStore(t, files, "maximum is 1000")
	for _, name := range []string{"../file.png", "/file.png", `C:\file.png`, "a//b.png"} {
		assertRejectedBeforeStore(t, []File{{Name: name, Data: []byte("image")}}, "unsafe path")
	}
}

func TestImportExactCardFileLimitDeduplicates(t *testing.T) {
	art := testPNG(t, 1)
	files := make([]File, MaxFiles)
	for i := range files {
		files[i] = File{Name: fmt.Sprintf("card%d.png", i+1), Data: art}
	}
	calls := []string{}
	result, err := Import(context.Background(), files, testStore(&calls))
	if err != nil || len(result.Cards) != MaxFiles || len(result.Assets) != 1 || len(calls) != 1 || len(result.Warnings) != MaxFiles-1 {
		t.Fatalf("exact file limit: cards=%d assets=%d calls=%d warnings=%d err=%v", len(result.Cards), len(result.Assets), len(calls), len(result.Warnings), err)
	}
	if result.Cards[1].Name != "card2" || result.Cards[999].Name != "card1000" {
		t.Fatal("large import is not naturally ordered")
	}
}

func TestImportRejectsSVGAndPDFEvenUnreferenced(t *testing.T) {
	for _, ext := range []string{"svg", "SVG", "svgz", "pdf", "PDF"} {
		t.Run(ext, func(t *testing.T) {
			name := "unsupported." + ext
			assertRejectedBeforeStore(t, []File{{Name: name, Data: []byte("unsupported")}}, name)
			archive := testZIP(t, zipMember{name: "manifest.json", data: []byte(`{"cards":[{"front":{"artwork":"a.png"}}]}`)}, zipMember{name: "a.png", data: testPNG(t, 1)}, zipMember{name: name, data: []byte("unreferenced")})
			assertRejectedBeforeStore(t, []File{{Name: "unsupported.zip", Data: archive}}, name)
		})
	}
}

type pollCancellation struct {
	context.Context
	polls    int
	cancelAt int
}

func (c *pollCancellation) Err() error {
	c.polls++
	if c.polls >= c.cancelAt {
		return context.Canceled
	}
	return nil
}

func TestZIPCancellationDuringExpansion(t *testing.T) {
	ctx := &pollCancellation{Context: context.Background(), cancelAt: 6}
	archive := testZIP(t, zipMember{name: "large.png", data: bytes.Repeat([]byte{1}, 1<<20)})
	calls := []string{}
	result, err := Import(ctx, []File{{Name: "cancel.zip", Data: archive}}, testStore(&calls))
	if !errors.Is(err, context.Canceled) || len(calls) != 0 || !reflect.DeepEqual(result, Result{}) {
		t.Fatalf("expansion not canceled atomically: %+v %v %v", result, err, calls)
	}
}

func TestCancelReaderHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := io.ReadAll(cancelReader{ctx: ctx, reader: strings.NewReader("unread")})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("reader ignored cancellation: %v", err)
	}
}

func TestImportMalformedRasterDelegatesToValidatedStore(t *testing.T) {
	calls := []string{}
	result, err := Import(context.Background(), []File{{Name: "broken.png", Data: []byte("not PNG")}}, testStore(&calls))
	if err == nil || !strings.Contains(err.Error(), "broken.png") || len(calls) != 1 || !reflect.DeepEqual(result, Result{}) {
		t.Fatalf("malformed raster accepted: %+v %v %v", result, err, calls)
	}
	_, err = Import(context.Background(), []File{{Name: "broken.png", Data: []byte("not PNG")}}, func(string, []byte) (model.Asset, error) { return model.Asset{}, fmt.Errorf("invalid dimensions") })
	if err == nil || !strings.Contains(err.Error(), "invalid dimensions") {
		t.Fatalf("store validation error lost: %v", err)
	}
}

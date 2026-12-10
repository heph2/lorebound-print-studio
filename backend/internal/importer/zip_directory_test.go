package importer

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"testing"
)

func TestZIPRejectsLyingDirectoryCountBeforeAllocation(t *testing.T) {
	members := make([]zipMember, MaxFiles+1)
	for i := range members {
		members[i] = zipMember{name: fmt.Sprintf("card%d.png", i), data: []byte("not decoded")}
	}
	data := testZIP(t, members...)
	end := bytes.LastIndex(data, []byte("PK\x05\x06"))
	if end < 0 {
		t.Fatal("missing end of directory")
	}
	binary.LittleEndian.PutUint16(data[end+8:end+10], 1)
	binary.LittleEndian.PutUint16(data[end+10:end+12], 1)
	assertRejectedBeforeStore(t, []File{{Name: "lying-count.zip", Data: data}}, "1000 expanded entries")
}

func testZIP64(t *testing.T, data []byte) []byte {
	t.Helper()
	end := bytes.LastIndex(data, []byte("PK\x05\x06"))
	if end < 0 {
		t.Fatal("missing end of directory")
	}
	old := data[end : end+22]
	count := binary.LittleEndian.Uint16(old[10:12])
	size := binary.LittleEndian.Uint32(old[12:16])
	offset := binary.LittleEndian.Uint32(old[16:20])
	header := make([]byte, 56)
	copy(header, []byte("PK\x06\x06"))
	binary.LittleEndian.PutUint64(header[4:12], 44)
	binary.LittleEndian.PutUint16(header[12:14], 45)
	binary.LittleEndian.PutUint16(header[14:16], 45)
	binary.LittleEndian.PutUint64(header[24:32], uint64(count))
	binary.LittleEndian.PutUint64(header[32:40], uint64(count))
	binary.LittleEndian.PutUint64(header[40:48], uint64(size))
	binary.LittleEndian.PutUint64(header[48:56], uint64(offset))
	locator := make([]byte, 20)
	copy(locator, []byte("PK\x06\x07"))
	binary.LittleEndian.PutUint64(locator[8:16], uint64(end))
	binary.LittleEndian.PutUint32(locator[16:20], 1)
	finish := append([]byte(nil), old...)
	binary.LittleEndian.PutUint16(finish[8:10], 0xffff)
	binary.LittleEndian.PutUint16(finish[10:12], 0xffff)
	binary.LittleEndian.PutUint32(finish[12:16], 0xffffffff)
	binary.LittleEndian.PutUint32(finish[16:20], 0xffffffff)
	out := append([]byte(nil), data[:end]...)
	out = append(out, header...)
	out = append(out, locator...)
	return append(out, finish...)
}

func TestZIP64AcceptsBoundedOrdinaryContent(t *testing.T) {
	data := testZIP64(t, testZIP(t, zipMember{name: "card.png", data: testPNG(t, 1)}))
	calls := []string{}
	result, err := Import(context.Background(), []File{{Name: "zip64.zip", Data: data}}, testStore(&calls))
	if err != nil || len(result.Cards) != 1 || len(calls) != 1 {
		t.Fatalf("bounded ZIP64 not supported: %+v %v %v", result, err, calls)
	}
}

func TestZIP64RejectsOutOfBoundsDirectoryOffsets(t *testing.T) {
	data := testZIP64(t, testZIP(t, zipMember{name: "card.png", data: testPNG(t, 1)}))
	locator := bytes.LastIndex(data, []byte("PK\x06\x07"))
	if locator < 0 {
		t.Fatal("missing ZIP64 locator")
	}
	binary.LittleEndian.PutUint64(data[locator+8:locator+16], ^uint64(0))
	assertRejectedBeforeStore(t, []File{{Name: "zip64-bomb.zip", Data: data}}, "invalid ZIP64 directory offset")
}

func TestZIPRejectsAmbiguousRootManifests(t *testing.T) {
	manifest := []byte(`{"cards":[{"front":{"artwork":"a.png"}}]}`)
	data := testZIP(t, zipMember{name: "manifest.json", data: manifest}, zipMember{name: "MANIFEST.JSON", data: manifest}, zipMember{name: "a.png", data: testPNG(t, 1)})
	assertRejectedBeforeStore(t, []File{{Name: "ambiguous.zip", Data: data}}, "multiple manifests")
}

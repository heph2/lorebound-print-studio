package importer

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
)

// Check the central directory before archive/zip allocates its file objects.
// A false low EOCD count must not allow a huge directory to bypass the limit.
// Imports do not accept split disks or executable/prefixed ZIP containers.
func boundZIPDirectory(ctx context.Context, data []byte, remaining int) error {
	end := -1
	minimum := len(data) - 22 - 65535
	if minimum < 0 {
		minimum = 0
	}
	for pos := len(data) - 22; pos >= minimum; pos-- {
		if bytes.Equal(data[pos:pos+4], []byte("PK\x05\x06")) && int(binary.LittleEndian.Uint16(data[pos+20:pos+22])) == len(data)-pos-22 {
			end = pos
			break
		}
	}
	if end < 0 {
		return fmt.Errorf("invalid ZIP: end-of-directory record is missing or truncated")
	}
	record := data[end : end+22]
	if binary.LittleEndian.Uint16(record[4:6]) != 0 || binary.LittleEndian.Uint16(record[6:8]) != 0 {
		return fmt.Errorf("invalid ZIP: split/multidisk archives are not supported")
	}
	count := uint64(binary.LittleEndian.Uint16(record[10:12]))
	size := uint64(binary.LittleEndian.Uint32(record[12:16]))
	offset := uint64(binary.LittleEndian.Uint32(record[16:20]))
	boundary := uint64(end)
	zip64 := end >= 20 && bytes.Equal(data[end-20:end-16], []byte("PK\x06\x07"))
	if zip64 {
		locator := data[end-20 : end]
		if binary.LittleEndian.Uint32(locator[4:8]) != 0 || binary.LittleEndian.Uint32(locator[16:20]) != 1 {
			return fmt.Errorf("invalid ZIP64: split/multidisk archives are not supported")
		}
		position := binary.LittleEndian.Uint64(locator[8:16])
		if position > uint64(end-20) || uint64(end-20)-position < 56 {
			return fmt.Errorf("invalid ZIP64 directory offset")
		}
		header := data[int(position) : int(position)+56]
		if !bytes.Equal(header[:4], []byte("PK\x06\x06")) {
			return fmt.Errorf("invalid ZIP64 directory header")
		}
		recordSize := binary.LittleEndian.Uint64(header[4:12])
		if recordSize < 44 || recordSize > uint64(end-20)-position-12 || position+12+recordSize != uint64(end-20) {
			return fmt.Errorf("invalid ZIP64 directory length")
		}
		if binary.LittleEndian.Uint32(header[16:20]) != 0 || binary.LittleEndian.Uint32(header[20:24]) != 0 || binary.LittleEndian.Uint64(header[24:32]) != binary.LittleEndian.Uint64(header[32:40]) {
			return fmt.Errorf("invalid ZIP64: split/multidisk directory")
		}
		count = binary.LittleEndian.Uint64(header[32:40])
		size = binary.LittleEndian.Uint64(header[40:48])
		offset = binary.LittleEndian.Uint64(header[48:56])
		boundary = position
	} else if count == 0xffff || size == 0xffffffff || offset == 0xffffffff {
		return fmt.Errorf("invalid ZIP64: required directory locator is missing")
	} else if binary.LittleEndian.Uint16(record[8:10]) != uint16(count) {
		return fmt.Errorf("invalid ZIP: split/multidisk directory")
	}
	if count > uint64(remaining) {
		return fmt.Errorf("import exceeds %d expanded entries (directories count too)", MaxFiles)
	}
	if offset > boundary || size > boundary-offset || offset+size != boundary {
		return fmt.Errorf("invalid ZIP central directory bounds; recreate the archive without an executable prefix")
	}
	position, limit := int(offset), int(offset+size)
	actual := 0
	for position < limit {
		if err := ctx.Err(); err != nil {
			return err
		}
		if limit-position < 46 || !bytes.Equal(data[position:position+4], []byte("PK\x01\x02")) {
			return fmt.Errorf("invalid ZIP central directory record")
		}
		length := 46 + int(binary.LittleEndian.Uint16(data[position+28:position+30])) + int(binary.LittleEndian.Uint16(data[position+30:position+32])) + int(binary.LittleEndian.Uint16(data[position+32:position+34]))
		if length > limit-position {
			return fmt.Errorf("invalid ZIP central directory member length")
		}
		actual++
		if actual > remaining {
			return fmt.Errorf("import exceeds %d expanded entries (directories count too)", MaxFiles)
		}
		position += length
	}
	if uint64(actual) != count {
		return fmt.Errorf("invalid ZIP central directory entry count")
	}
	return nil
}

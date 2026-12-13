// Package quicktime reads the movie creation time (moov/mvhd) of a QuickTime
// or MP4 file. It walks top-level boxes by seeking, so a moov stored after a
// large mdat costs a few header reads, and it reads only the mvhd header.
// Anything it cannot read yields a zero time, never an error.
package quicktime

import (
	"context"
	"encoding/binary"
	"io"
	"os"
	"time"
)

// epochOffset is the seconds from the QuickTime epoch (1904-01-01 UTC) to the
// Unix epoch.
const epochOffset = 2082844800

const (
	maxTopLevelBoxes = 256
	maxMoovChildren  = 256
)

// CreationTimeFile is CreationTime for the file at path. Only opening the file
// or a cancelled context fails.
func CreationTimeFile(ctx context.Context, path string) (time.Time, error) {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, err
	}
	defer func() { _ = f.Close() }()
	return CreationTime(ctx, f)
}

// CreationTime returns the mvhd creation time in UTC, zero when absent, unset
// (zero) or before 1970, which cameras write when their clock was never set.
func CreationTime(ctx context.Context, r io.ReadSeeker) (time.Time, error) {
	moovStart, moovEnd, ok, err := findBox(ctx, r, 0, -1, "moov", maxTopLevelBoxes)
	if err != nil || !ok {
		return time.Time{}, err
	}
	mvhdStart, mvhdEnd, ok, err := findBox(ctx, r, moovStart, moovEnd, "mvhd", maxMoovChildren)
	if err != nil || !ok {
		return time.Time{}, err
	}
	var head [12]byte
	if mvhdEnd-mvhdStart < int64(len(head)) {
		return time.Time{}, nil
	}
	if _, err := r.Seek(mvhdStart, io.SeekStart); err != nil {
		return time.Time{}, nil
	}
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return time.Time{}, nil
	}
	var secs uint64
	if head[0] == 1 {
		secs = binary.BigEndian.Uint64(head[4:12])
	} else {
		secs = uint64(binary.BigEndian.Uint32(head[4:8]))
	}
	if secs <= epochOffset || secs > 1<<40 {
		return time.Time{}, nil
	}
	return time.Unix(int64(secs)-epochOffset, 0).UTC(), nil
}

// findBox scans sibling boxes from start to end (-1: to EOF) and returns the
// body extent of the first box of the given kind. Malformed or truncated
// structure ends the scan without an error; only cancellation fails.
func findBox(ctx context.Context, r io.ReadSeeker, start, end int64, kind string, limit int) (bodyStart, bodyEnd int64, ok bool, err error) {
	pos := start
	var hdr [16]byte
	for range limit {
		if err := ctx.Err(); err != nil {
			return 0, 0, false, err
		}
		if end >= 0 && pos+8 > end {
			return 0, 0, false, nil
		}
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return 0, 0, false, nil
		}
		if _, err := io.ReadFull(r, hdr[:8]); err != nil {
			return 0, 0, false, nil
		}
		size := int64(binary.BigEndian.Uint32(hdr[:4]))
		header := int64(8)
		switch size {
		case 1:
			if _, err := io.ReadFull(r, hdr[8:16]); err != nil {
				return 0, 0, false, nil
			}
			large := binary.BigEndian.Uint64(hdr[8:16])
			if large > 1<<62 {
				return 0, 0, false, nil
			}
			size, header = int64(large), 16
		case 0:
			last, err := r.Seek(0, io.SeekEnd)
			if err != nil {
				return 0, 0, false, nil
			}
			size = last - pos
			if end >= 0 {
				size = end - pos
			}
		}
		if size < header || (end >= 0 && pos+size > end) {
			return 0, 0, false, nil
		}
		if string(hdr[4:8]) == kind {
			return pos + header, pos + size, true, nil
		}
		pos += size
	}
	return 0, 0, false, nil
}

// contentIdentifierKey is the QuickTime metadata key an iPhone writes into a
// Live Photo's clip, holding the same id as the still's MakerNote.
const contentIdentifierKey = "com.apple.quicktime.content.identifier"

const (
	maxMetaChildren   = 64
	maxMetadataKeys   = 256
	maxMetadataKeyLen = 256
	maxIdentifierLen  = 128
)

// ContentIdentifierFile is ContentIdentifier for the file at path. Only
// opening the file or a cancelled context fails.
func ContentIdentifierFile(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	return ContentIdentifier(ctx, f)
}

// ContentIdentifier returns the moov/meta (mdta keys and ilst) value of
// com.apple.quicktime.content.identifier, "" when absent or malformed.
func ContentIdentifier(ctx context.Context, r io.ReadSeeker) (string, error) {
	moovStart, moovEnd, ok, err := findBox(ctx, r, 0, -1, "moov", maxTopLevelBoxes)
	if err != nil || !ok {
		return "", err
	}
	metaStart, metaEnd, ok, err := findBox(ctx, r, moovStart, moovEnd, "meta", maxMoovChildren)
	if err != nil || !ok {
		return "", err
	}
	// QuickTime's meta is a plain atom; the ISO form is a full box whose
	// body opens with four bytes of version and flags.
	if isFullBoxBody(r, metaStart, metaEnd) {
		metaStart += 4
	}
	keysStart, keysEnd, ok, err := findBox(ctx, r, metaStart, metaEnd, "keys", maxMetaChildren)
	if err != nil || !ok {
		return "", err
	}
	index, ok := keyIndex(r, keysStart, keysEnd)
	if !ok {
		return "", nil
	}
	ilstStart, ilstEnd, ok, err := findBox(ctx, r, metaStart, metaEnd, "ilst", maxMetaChildren)
	if err != nil || !ok {
		return "", err
	}
	var kind [4]byte
	binary.BigEndian.PutUint32(kind[:], index)
	itemStart, itemEnd, ok, err := findBox(ctx, r, ilstStart, ilstEnd, string(kind[:]), maxMetadataKeys)
	if err != nil || !ok {
		return "", err
	}
	dataStart, dataEnd, ok, err := findBox(ctx, r, itemStart, itemEnd, "data", 4)
	if err != nil || !ok {
		return "", err
	}
	return utf8DataValue(r, dataStart, dataEnd), nil
}

// isFullBoxBody reports whether a meta body opens with version and flags
// rather than a child box: a child box's type sits at bytes 4-8.
func isFullBoxBody(r io.ReadSeeker, start, end int64) bool {
	var head [8]byte
	if end-start < int64(len(head)) {
		return false
	}
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return false
	}
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return false
	}
	return binary.BigEndian.Uint32(head[:4]) == 0 && string(head[4:8]) != "hdlr"
}

// keyIndex returns the 1-based index of contentIdentifierKey in a keys box.
func keyIndex(r io.ReadSeeker, start, end int64) (uint32, bool) {
	var head [8]byte
	if end-start < int64(len(head)) {
		return 0, false
	}
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return 0, false
	}
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, false
	}
	count := min(binary.BigEndian.Uint32(head[4:8]), maxMetadataKeys)
	pos := start + int64(len(head))
	for i := uint32(1); i <= count; i++ {
		var entry [8]byte
		if pos+int64(len(entry)) > end {
			return 0, false
		}
		if _, err := io.ReadFull(r, entry[:]); err != nil {
			return 0, false
		}
		size := int64(binary.BigEndian.Uint32(entry[:4]))
		if size < int64(len(entry)) || size-int64(len(entry)) > maxMetadataKeyLen || pos+size > end {
			return 0, false
		}
		name := make([]byte, size-int64(len(entry)))
		if _, err := io.ReadFull(r, name); err != nil {
			return 0, false
		}
		if string(entry[4:8]) == "mdta" && string(name) == contentIdentifierKey {
			return i, true
		}
		pos += size
	}
	return 0, false
}

// utf8DataValue reads a data box body (type, locale, value) holding UTF-8
// text (well-known type 1); any other type or size reads as "".
func utf8DataValue(r io.ReadSeeker, start, end int64) string {
	var head [8]byte
	size := end - start - int64(len(head))
	if size <= 0 || size > maxIdentifierLen {
		return ""
	}
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return ""
	}
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return ""
	}
	if binary.BigEndian.Uint32(head[:4]) != 1 {
		return ""
	}
	value := make([]byte, size)
	if _, err := io.ReadFull(r, value); err != nil {
		return ""
	}
	return string(value)
}

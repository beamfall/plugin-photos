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

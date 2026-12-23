package exif

import (
	"context"
	"encoding/binary"
	"io"
	"math"
)

const maxHEIFTopLevelBoxes = 256

// heifBrands are the ftyp major brands of HEIC, HEIF and AVIF stills, which
// all keep Exif as a metadata item located through meta/iinf and meta/iloc.
var heifBrands = map[string]bool{
	"heic": true, "heix": true, "hevc": true, "hevx": true, "heim": true,
	"heis": true, "mif1": true, "msf1": true, "avif": true, "avis": true,
}

func isHEIF(head []byte) bool {
	return len(head) >= 12 && string(head[4:8]) == "ftyp" && heifBrands[string(head[8:12])]
}

// parseHEIF reads the Exif item of a HEIC/HEIF/AVIF still from a bounded
// prefix. An Exif item stored past the prefix, in an idat box or behind an
// unknown structure degrades to zero metadata.
func parseHEIF(prefix []byte) Metadata {
	meta := isoChild(prefix, "meta")
	offset, length, ok := heifExifLocation(meta)
	if !ok || offset > uint64(len(prefix)) || length > uint64(len(prefix))-offset || length < 4 {
		return Metadata{}
	}
	return parseHEIFExifItem(prefix[offset : offset+length])
}

// readHEIFSeeker locates the top-level meta box in a HEIC/HEIF/AVIF stream by
// seeking past box headers (so a meta box placed after a multi-megabyte mdat
// box is still found within a bounded metadata read), then seeks to the Exif
// item extent and parses it.
func readHEIFSeeker(ctx context.Context, rs io.ReadSeeker, base int64) (Metadata, error) {
	cr := ctxReader{ctx: ctx, r: rs}
	var hdr [8]byte
	for range maxHEIFTopLevelBoxes {
		if err := ctx.Err(); err != nil {
			return Metadata{}, err
		}
		if _, err := io.ReadFull(cr, hdr[:]); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return Metadata{}, ctxErr
			}
			return Metadata{}, nil
		}
		kind := string(hdr[4:8])
		size := uint64(binary.BigEndian.Uint32(hdr[:4]))
		headerLen := uint64(8)
		if size == 1 {
			var ext [8]byte
			if _, err := io.ReadFull(cr, ext[:]); err != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return Metadata{}, ctxErr
				}
				return Metadata{}, nil
			}
			size = binary.BigEndian.Uint64(ext[:])
			headerLen = 16
		}
		if size != 0 && size < headerLen {
			return Metadata{}, nil
		}
		if kind == "meta" {
			var limit int64 = maxContainerMetadataBytes
			if size != 0 {
				bodyLen := size - headerLen
				if bodyLen > maxContainerMetadataBytes {
					bodyLen = maxContainerMetadataBytes
				}
				limit = int64(bodyLen)
			}
			meta, err := io.ReadAll(io.LimitReader(cr, limit))
			if err != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return Metadata{}, ctxErr
				}
				return Metadata{}, nil
			}
			offset, length, ok := heifExifLocation(meta)
			if !ok || length < 4 || length > maxContainerMetadataBytes || offset > uint64(math.MaxInt64-base) {
				return Metadata{}, nil
			}
			if _, err := rs.Seek(base+int64(offset), io.SeekStart); err != nil {
				return Metadata{}, nil
			}
			item := make([]byte, length)
			if _, err := io.ReadFull(cr, item); err != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return Metadata{}, ctxErr
				}
				return Metadata{}, nil
			}
			return parseHEIFExifItem(item), nil
		}
		if size == 0 {
			return Metadata{}, nil
		}
		skip := size - headerLen
		if skip > math.MaxInt64 {
			return Metadata{}, nil
		}
		if _, err := rs.Seek(int64(skip), io.SeekCurrent); err != nil {
			return Metadata{}, nil
		}
	}
	return Metadata{}, nil
}

func heifExifLocation(meta []byte) (offset, length uint64, ok bool) {
	if len(meta) < 4 { // version and flags precede a full box's children
		return 0, 0, false
	}
	children := meta[4:]
	id, ok := heifExifItemID(isoChild(children, "iinf"))
	if !ok {
		return 0, 0, false
	}
	return heifItemExtent(isoChild(children, "iloc"), id)
}

func parseHEIFExifItem(item []byte) Metadata {
	if len(item) < 4 {
		return Metadata{}
	}
	// The item opens with the big-endian distance from its fourth byte to the
	// TIFF header, which skips an optional "Exif\0\0" identifier.
	skip := uint64(binary.BigEndian.Uint32(item))
	if skip > uint64(len(item))-4 {
		return Metadata{}
	}
	return parseExif(item[4+skip:])
}

// heifExifItemID finds the item whose infe entry has item type "Exif".
func heifExifItemID(iinf []byte) (uint32, bool) {
	if len(iinf) < 6 {
		return 0, false
	}
	entries := iinf[6:] // version, flags, 16-bit entry count (version 0)
	if iinf[0] != 0 {
		if len(iinf) < 8 {
			return 0, false
		}
		entries = iinf[8:] // 32-bit entry count
	}
	for {
		kind, end, header, ok := isoBoxHeader(entries)
		if !ok {
			return 0, false
		}
		body := entries[header:end]
		entries = entries[end:]
		if kind != "infe" || len(body) < 4 || body[0] < 2 {
			continue
		}
		var id uint32
		var rest []byte
		if body[0] == 2 {
			if len(body) < 12 {
				continue
			}
			id, rest = uint32(binary.BigEndian.Uint16(body[4:6])), body[8:]
		} else {
			if len(body) < 14 {
				continue
			}
			id, rest = binary.BigEndian.Uint32(body[4:8]), body[10:]
		}
		if string(rest[:4]) == "Exif" {
			return id, true
		}
	}
}

// heifItemExtent returns the file offset and length of a single-extent item
// stored by file offset (construction method 0).
func heifItemExtent(iloc []byte, want uint32) (offset, length uint64, ok bool) {
	if len(iloc) < 8 {
		return 0, 0, false
	}
	version := iloc[0]
	if version > 2 {
		return 0, 0, false
	}
	offsetSize, lengthSize := int(iloc[4]>>4), int(iloc[4]&0xf)
	baseSize, indexSize := int(iloc[5]>>4), 0
	if version != 0 {
		indexSize = int(iloc[5] & 0xf)
	}
	r := reader{b: iloc[6:]}
	countSize := 2
	if version == 2 {
		countSize = 4
	}
	count := r.uint(countSize)
	for ; count > 0 && !r.bad; count-- {
		idSize := 2
		if version == 2 {
			idSize = 4
		}
		id := r.uint(idSize)
		method := uint64(0)
		if version != 0 {
			method = r.uint(2) & 0xf
		}
		r.uint(2) // data reference index
		base := r.uint(baseSize)
		extents := r.uint(2)
		// Each extent must occupy at least one byte, or a crafted iloc with
		// zero-width fields could declare 65535 empty extents per item.
		if extents > 0 && indexSize+offsetSize+lengthSize == 0 {
			return 0, 0, false
		}
		var first, firstLen uint64
		for i := uint64(0); i < extents && !r.bad; i++ {
			r.uint(indexSize)
			off, n := r.uint(offsetSize), r.uint(lengthSize)
			if i == 0 {
				first, firstLen = off, n
			}
		}
		if r.bad {
			break
		}
		if id == uint64(want) {
			if method != 0 || extents != 1 || base+first < base {
				return 0, 0, false
			}
			return base + first, firstLen, true
		}
	}
	return 0, 0, false
}

// reader consumes big-endian integers of 0, 2, 4 or 8 bytes and records a
// short read instead of failing each call.
type reader struct {
	b   []byte
	bad bool
}

func (r *reader) uint(size int) uint64 {
	if size == 0 {
		return 0
	}
	if size < 0 || size > 8 || len(r.b) < size {
		r.bad = true
		return 0
	}
	var v uint64
	for _, c := range r.b[:size] {
		v = v<<8 | uint64(c)
	}
	r.b = r.b[size:]
	return v
}

// Package iptc reads caption, keywords and creation date from the IPTC-IIM
// block a JPEG's APP13 "Photoshop 3.0" segment carries (image resource
// 0x0404). Like the EXIF reader it is bounded and lenient: a malformed block
// yields zero values, never an error.
package iptc

import (
	"bytes"
	"encoding/binary"
	"strings"
	"time"
	"unicode/utf8"
)

// Metadata is the curation read from one IIM block.
type Metadata struct {
	// CaptureTime is DateCreated (2:55) plus TimeCreated (2:60) when present,
	// UTC wall-clock when TimeCreated carries no offset.
	CaptureTime time.Time
	Caption     string   // Caption/Abstract (2:120)
	Keywords    []string // Keywords (2:25), trimmed and de-duplicated
}

const (
	photoshopHeader = "Photoshop 3.0\x00"
	resourceIPTC    = 0x0404

	datasetKeywords    = 25
	datasetDateCreated = 55
	datasetTimeCreated = 60
	datasetCaption     = 120
)

// ParsePhotoshop reads the IIM block from an APP13 segment body.
func ParsePhotoshop(app13 []byte) Metadata {
	if !bytes.HasPrefix(app13, []byte(photoshopHeader)) {
		return Metadata{}
	}
	iim, ok := imageResource(app13[len(photoshopHeader):], resourceIPTC)
	if !ok {
		return Metadata{}
	}
	return parseIIM(iim)
}

// imageResource returns the data of the first 8BIM resource with the given ID.
func imageResource(buf []byte, id uint16) ([]byte, bool) {
	for len(buf) >= 12 && string(buf[:4]) == "8BIM" {
		rid := binary.BigEndian.Uint16(buf[4:6])
		nameLen := 1 + int(buf[6]) // Pascal string, padded to an even length
		nameLen += nameLen % 2
		off := 6 + nameLen
		if off+4 > len(buf) {
			return nil, false
		}
		size := int(binary.BigEndian.Uint32(buf[off : off+4]))
		off += 4
		if size < 0 || size > len(buf)-off {
			return nil, false
		}
		if rid == id {
			return buf[off : off+size], true
		}
		off += size + size%2
		if off > len(buf) {
			return nil, false
		}
		buf = buf[off:]
	}
	return nil, false
}

// parseIIM reads record 2 datasets. Extended-length datasets (bit 15 set) are
// not used by the fields read here, so one ends the walk.
func parseIIM(buf []byte) Metadata {
	var (
		md         Metadata
		date, tod  string
		seen       = map[string]bool{}
		hasCaption bool
	)
	for len(buf) >= 5 && buf[0] == 0x1C {
		record, dataset := buf[1], buf[2]
		size := int(binary.BigEndian.Uint16(buf[3:5]))
		if size&0x8000 != 0 || 5+size > len(buf) {
			return Metadata{}
		}
		value := text(buf[5 : 5+size])
		buf = buf[5+size:]
		if record != 2 {
			continue
		}
		switch dataset {
		case datasetKeywords:
			if value != "" && !seen[value] {
				seen[value] = true
				md.Keywords = append(md.Keywords, value)
			}
		case datasetCaption:
			if !hasCaption && value != "" {
				md.Caption, hasCaption = value, true
			}
		case datasetDateCreated:
			date = value
		case datasetTimeCreated:
			tod = value
		}
	}
	md.CaptureTime = captureTime(date, tod)
	return md
}

// text decodes a dataset value: UTF-8 when valid, else Latin-1, the IIM
// default character set.
func text(raw []byte) string {
	if utf8.Valid(raw) {
		return strings.TrimSpace(string(raw))
	}
	runes := make([]rune, len(raw))
	for i, b := range raw {
		runes[i] = rune(b)
	}
	return strings.TrimSpace(string(runes))
}

// captureTime combines CCYYMMDD and HHMMSS±HHMM. A bad time keeps the date.
func captureTime(date, tod string) time.Time {
	day, err := time.ParseInLocation("20060102", date, time.UTC)
	if err != nil {
		return time.Time{}
	}
	if t, err := time.Parse("20060102150405-0700", date+tod); err == nil {
		return t
	}
	if t, err := time.ParseInLocation("20060102150405", date+tod, time.UTC); err == nil {
		return t
	}
	return day
}

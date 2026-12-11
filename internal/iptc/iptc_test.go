package iptc

import (
	"encoding/binary"
	"reflect"
	"testing"
	"time"
)

func dataset(record, id byte, value string) []byte {
	b := []byte{0x1C, record, id, 0, 0}
	binary.BigEndian.PutUint16(b[3:], uint16(len(value)))
	return append(b, value...)
}

// photoshopAPP13 wraps IIM records the way a JPEG APP13 segment carries them.
func photoshopAPP13(iim []byte) []byte {
	b := []byte("Photoshop 3.0\x00")
	b = append(b, "8BIM"...)
	b = append(b, 0x04, 0x0C, 0, 0) // unrelated resource, empty name
	b = append(b, 0, 0, 0, 1, 0xAA, 0)
	b = append(b, "8BIM"...)
	b = append(b, 0x04, 0x04, 0, 0) // IPTC-NAA, empty name padded to even
	size := make([]byte, 4)
	binary.BigEndian.PutUint32(size, uint32(len(iim)))
	b = append(b, size...)
	b = append(b, iim...)
	if len(iim)%2 == 1 {
		b = append(b, 0)
	}
	return b
}

func TestParsePhotoshopIIM(t *testing.T) {
	var iim []byte
	iim = append(iim, dataset(1, 90, "\x1b%G")...)
	iim = append(iim, dataset(2, 25, "beach")...)
	iim = append(iim, dataset(2, 25, "sunset")...)
	iim = append(iim, dataset(2, 120, "Evening at the beach")...)
	iim = append(iim, dataset(2, 55, "20220812")...)
	iim = append(iim, dataset(2, 60, "193005-0400")...)
	got := ParsePhotoshop(photoshopAPP13(iim))
	if got.Caption != "Evening at the beach" {
		t.Errorf("Caption = %q", got.Caption)
	}
	if !reflect.DeepEqual(got.Keywords, []string{"beach", "sunset"}) {
		t.Errorf("Keywords = %q", got.Keywords)
	}
	if want := time.Date(2022, 8, 12, 23, 30, 5, 0, time.UTC); !got.CaptureTime.Equal(want) {
		t.Errorf("CaptureTime = %v, want %v", got.CaptureTime, want)
	}
}

func TestParseLatin1AndDateOnly(t *testing.T) {
	iim := append(dataset(2, 120, "Caf\xe9"), dataset(2, 55, "20200101")...)
	got := ParsePhotoshop(photoshopAPP13(iim))
	if got.Caption != "Café" {
		t.Errorf("Caption = %q, want Latin-1 decoded", got.Caption)
	}
	if want := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC); !got.CaptureTime.Equal(want) {
		t.Errorf("CaptureTime = %v, want %v", got.CaptureTime, want)
	}
}

func TestParseMalformedIsZero(t *testing.T) {
	for name, data := range map[string][]byte{
		"empty":         nil,
		"no header":     []byte("8BIM"),
		"truncated res": append([]byte("Photoshop 3.0\x008BIM\x04\x04\x00\x00"), 0xFF, 0xFF, 0xFF, 0xFF),
		"bad dataset":   photoshopAPP13([]byte{0x1C, 2, 120, 0xFF, 0xFF}),
		"bad date":      photoshopAPP13(dataset(2, 55, "2020-1-1")),
	} {
		if got := ParsePhotoshop(data); !reflect.DeepEqual(got, Metadata{}) {
			t.Errorf("%s: ParsePhotoshop = %+v, want zero", name, got)
		}
	}
}

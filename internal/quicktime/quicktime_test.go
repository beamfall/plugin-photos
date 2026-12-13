package quicktime

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func box(kind string, body []byte) []byte {
	b := make([]byte, 8, 8+len(body))
	binary.BigEndian.PutUint32(b, uint32(8+len(body)))
	copy(b[4:], kind)
	return append(b, body...)
}

func mvhd(version byte, created uint64) []byte {
	body := []byte{version, 0, 0, 0}
	if version == 1 {
		body = binary.BigEndian.AppendUint64(body, created)
	} else {
		body = binary.BigEndian.AppendUint32(body, uint32(created))
	}
	return box("mvhd", append(body, make([]byte, 16)...))
}

func secs1904(t time.Time) uint64 { return uint64(t.Unix() + epochOffset) }

func TestCreationTimeMoovAfterMdat(t *testing.T) {
	want := time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC)
	var file []byte
	file = append(file, box("ftyp", []byte("qt  \x00\x00\x00\x00"))...)
	file = append(file, box("mdat", make([]byte, 4096))...)
	file = append(file, box("moov", append(box("udta", nil), mvhd(0, secs1904(want))...))...)
	got, err := CreationTime(context.Background(), bytes.NewReader(file))
	if err != nil || !got.Equal(want) {
		t.Fatalf("CreationTime = %v, %v; want %v", got, err, want)
	}
}

func TestCreationTimeVersion1AndLargeSize(t *testing.T) {
	want := time.Date(2030, 6, 1, 8, 0, 0, 0, time.UTC)
	mdat := []byte{0, 0, 0, 1, 'm', 'd', 'a', 't'}
	mdat = binary.BigEndian.AppendUint64(mdat, 16+8)
	mdat = append(mdat, make([]byte, 8)...)
	file := append(mdat, box("moov", mvhd(1, secs1904(want)))...)
	got, err := CreationTime(context.Background(), bytes.NewReader(file))
	if err != nil || !got.Equal(want) {
		t.Fatalf("CreationTime = %v, %v; want %v", got, err, want)
	}
}

func TestCreationTimeAbsentOrMalformedIsZero(t *testing.T) {
	for name, file := range map[string][]byte{
		"empty":       nil,
		"no moov":     box("ftyp", []byte("isom")),
		"zero time":   box("moov", mvhd(0, 0)),
		"pre-1970":    box("moov", mvhd(0, 3600)),
		"short mvhd":  box("moov", box("mvhd", []byte{0, 0})),
		"bad size":    {0, 0, 0, 4, 'm', 'o', 'o', 'v'},
		"truncated":   box("moov", mvhd(0, 5e9))[:20],
		"not a movie": []byte("hello, plain text file"),
	} {
		got, err := CreationTime(context.Background(), bytes.NewReader(file))
		if err != nil || !got.IsZero() {
			t.Errorf("%s: CreationTime = %v, %v; want zero, nil", name, got, err)
		}
	}
}

func TestCreationTimeFileAndCancel(t *testing.T) {
	want := time.Date(2022, 2, 2, 2, 2, 2, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "clip.mov")
	if err := os.WriteFile(path, box("moov", mvhd(0, secs1904(want))), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := CreationTimeFile(context.Background(), path); err != nil || !got.Equal(want) {
		t.Errorf("CreationTimeFile = %v, %v", got, err)
	}
	if _, err := CreationTimeFile(context.Background(), path+".missing"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing err = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CreationTimeFile(ctx, path); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled err = %v", err)
	}
}

// liveClipMeta builds a moov/meta (hdlr, keys, ilst) that stores value under
// key as the second metadata key, in QuickTime (plain) or ISO (full box) form.
func liveClipMeta(key, value string, isoFullBox bool) []byte {
	entry := func(name string) []byte {
		e := binary.BigEndian.AppendUint32(nil, uint32(8+len(name)))
		return append(append(e, "mdta"...), name...)
	}
	keys := append([]byte{0, 0, 0, 0, 0, 0, 0, 2}, entry("com.apple.quicktime.make")...)
	keys = append(keys, entry(key)...)
	data := append([]byte{0, 0, 0, 1, 0, 0, 0, 0}, value...)
	item := box("\x00\x00\x00\x02", box("data", data))
	body := append(box("hdlr", make([]byte, 24)), box("keys", keys)...)
	body = append(body, box("ilst", append(box("\x00\x00\x00\x01", box("data", []byte{0, 0, 0, 1, 0, 0, 0, 0, 'A'})), item...))...)
	if isoFullBox {
		body = append([]byte{0, 0, 0, 0}, body...)
	}
	return box("meta", body)
}

func TestContentIdentifierReadsAppleLiveClipKey(t *testing.T) {
	const id = "5F2D1A3C-8B7E-4C1D-9A6F-0E3B2C4D5A6F"
	for _, iso := range []bool{false, true} {
		movie := append(box("mdat", make([]byte, 32)), box("moov", append(mvhd(0, 3_700_000_000), liveClipMeta(contentIdentifierKey, id, iso)...))...)
		got, err := ContentIdentifier(context.Background(), bytes.NewReader(movie))
		if err != nil || got != id {
			t.Errorf("iso=%v: ContentIdentifier = %q, %v; want %q", iso, got, err, id)
		}
	}
}

func TestContentIdentifierAbsentOrMalformedIsEmpty(t *testing.T) {
	cases := map[string][]byte{
		"no meta":     box("moov", mvhd(0, 3_700_000_000)),
		"other key":   box("moov", liveClipMeta("com.apple.quicktime.model", "x", false)),
		"oversized":   box("moov", liveClipMeta(contentIdentifierKey, string(make([]byte, maxIdentifierLen+1)), false)),
		"truncated":   box("moov", liveClipMeta(contentIdentifierKey, "id", false))[:40],
		"not a movie": []byte("plain text, no boxes"),
	}
	for name, movie := range cases {
		if got, err := ContentIdentifier(context.Background(), bytes.NewReader(movie)); err != nil || got != "" {
			t.Errorf("%s: ContentIdentifier = %q, %v; want empty", name, got, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ContentIdentifier(ctx, bytes.NewReader(box("moov", nil))); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: err = %v, want context.Canceled", err)
	}
}

func TestContentIdentifierFileAndPartialMeta(t *testing.T) {
	const id = "ABC"
	path := filepath.Join(t.TempDir(), "IMG_1.MOV")
	if err := os.WriteFile(path, box("moov", liveClipMeta(contentIdentifierKey, id, false)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ContentIdentifierFile(context.Background(), path); err != nil || got != id {
		t.Errorf("ContentIdentifierFile = %q, %v; want %q", got, err, id)
	}
	if _, err := ContentIdentifierFile(context.Background(), path+".missing"); err == nil {
		t.Error("ContentIdentifierFile on a missing file succeeded")
	}
	noIlst := box("moov", box("meta", append(box("hdlr", make([]byte, 24)),
		box("keys", append([]byte{0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, byte(8 + len(contentIdentifierKey))}, append([]byte("mdta"), contentIdentifierKey...)...))...)))
	binaryValue := box("moov", box("meta", append(box("hdlr", make([]byte, 24)),
		append(box("keys", append([]byte{0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, byte(8 + len(contentIdentifierKey))}, append([]byte("mdta"), contentIdentifierKey...)...)),
			box("ilst", box("\x00\x00\x00\x01", box("data", []byte{0, 0, 0, 0x15, 0, 0, 0, 0, 1})))...)...)))
	for name, movie := range map[string][]byte{"no ilst": noIlst, "non-text value": binaryValue} {
		if got, err := ContentIdentifier(context.Background(), bytes.NewReader(movie)); err != nil || got != "" {
			t.Errorf("%s: ContentIdentifier = %q, %v; want empty", name, got, err)
		}
	}
}

package photos

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// livePhotoJPEG is a JPEG whose Exif sub-IFD holds DateTimeOriginal, an
// optional OffsetTimeOriginal and an optional Apple MakerNote ContentIdentifier.
func livePhotoJPEG(dateTime, offset, contentID string) []byte {
	le := binary.LittleEndian
	type entry struct {
		tag, typ uint16
		data     []byte
	}
	exifEntries := []entry{{0x9003, 2, append([]byte(dateTime), 0)}}
	if offset != "" {
		exifEntries = append(exifEntries, entry{0x9011, 2, append([]byte(offset), 0)})
	}
	if contentID != "" {
		be := binary.BigEndian
		value := append([]byte(contentID), 0)
		note := append([]byte("Apple iOS\x00"), 0, 1, 'M', 'M')
		note = be.AppendUint16(note, 1)
		note = be.AppendUint16(note, 0x0011)
		note = be.AppendUint16(note, 2)
		note = be.AppendUint32(note, uint32(len(value)))
		note = be.AppendUint32(note, uint32(len(note)+8))
		note = be.AppendUint32(note, 0)
		exifEntries = append(exifEntries, entry{0x927C, 7, append(note, value...)})
	}
	const ifd0At = 8
	exifAt := ifd0At + 2 + 12 + 4
	dataAt := exifAt + 2 + 12*len(exifEntries) + 4
	tiff := append([]byte("II"), 0x2A, 0)
	tiff = le.AppendUint32(tiff, ifd0At)
	tiff = le.AppendUint16(tiff, 1)
	tiff = le.AppendUint16(tiff, 0x8769)
	tiff = le.AppendUint16(tiff, 4)
	tiff = le.AppendUint32(tiff, 1)
	tiff = le.AppendUint32(tiff, uint32(exifAt))
	tiff = le.AppendUint32(tiff, 0)
	tiff = le.AppendUint16(tiff, uint16(len(exifEntries)))
	var data []byte
	for _, e := range exifEntries {
		tiff = le.AppendUint16(tiff, e.tag)
		tiff = le.AppendUint16(tiff, e.typ)
		tiff = le.AppendUint32(tiff, uint32(len(e.data)))
		tiff = le.AppendUint32(tiff, uint32(dataAt+len(data)))
		data = append(data, e.data...)
	}
	tiff = le.AppendUint32(tiff, 0)
	tiff = append(tiff, data...)
	app1 := append([]byte("Exif\x00\x00"), tiff...)
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE1, byte((len(app1) + 2) >> 8), byte(len(app1) + 2)}
	return append(append(jpeg, app1...), 0xFF, 0xD9)
}

// liveClipMovie is a QuickTime movie with an mvhd creation time and, when
// contentID is set, the Apple content identifier in moov/meta.
func liveClipMovie(created time.Time, contentID string) []byte {
	box := func(kind string, body []byte) []byte {
		b := binary.BigEndian.AppendUint32(nil, uint32(8+len(body)))
		return append(append(b, kind...), body...)
	}
	mvhd := binary.BigEndian.AppendUint32([]byte{0, 0, 0, 0, 0, 0, 0, 0}, uint32(created.Unix()+2082844800))
	moov := box("mvhd", append(mvhd[4:], make([]byte, 16)...))
	if contentID != "" {
		const key = "com.apple.quicktime.content.identifier"
		keys := binary.BigEndian.AppendUint32([]byte{0, 0, 0, 0, 0, 0, 0, 1}, uint32(8+len(key)))
		keys = append(append(keys, "mdta"...), key...)
		item := box("\x00\x00\x00\x01", box("data", append([]byte{0, 0, 0, 1, 0, 0, 0, 0}, contentID...)))
		meta := append(box("hdlr", make([]byte, 24)), box("keys", keys)...)
		moov = append(moov, box("meta", append(meta, box("ilst", item)...))...)
	}
	return append(box("mdat", make([]byte, 8)), box("moov", moov)...)
}

// TestCaptureTimeOnlyFromOffsetKnownEmbeddedMetadata: media.capture-time,
// which Live Photo pairing compares, keeps the capture-site offset and is
// written only from EXIF with OffsetTimeOriginal or a QuickTime creation time.
func TestCaptureTimeOnlyFromOffsetKnownEmbeddedMetadata(t *testing.T) {
	dir := t.TempDir()
	withOffset := extractAt(t, imageMediaClass, writeFile(t, filepath.Join(dir, "a.jpg"), livePhotoJPEG("2024:05:06 14:15:16", "+02:00", "")))
	if got := withOffset.ImpliedMediaFields["media.capture-time"]; got != "2024-05-06T14:15:16+02:00" {
		t.Errorf("EXIF with offset: capture-time = %q, want 2024-05-06T14:15:16+02:00", got)
	}
	noOffset := extractAt(t, imageMediaClass, writeFile(t, filepath.Join(dir, "b.jpg"), livePhotoJPEG("2024:05:06 14:15:16", "", "")))
	if got, ok := noOffset.ImpliedMediaFields["media.capture-time"]; ok {
		t.Errorf("EXIF without offset: capture-time = %q, want absent", got)
	}
	mtimeOnly := writeFile(t, filepath.Join(dir, "c.jpg"), []byte{0xFF, 0xD8, 0xFF, 0xD9})
	when := time.Date(2022, 3, 4, 5, 6, 7, 0, time.UTC)
	if err := os.Chtimes(mtimeOnly, when, when); err != nil {
		t.Fatal(err)
	}
	if got, ok := extractAt(t, imageMediaClass, mtimeOnly).ImpliedMediaFields["media.capture-time"]; ok {
		t.Errorf("mtime only: capture-time = %q, want absent", got)
	}
	clip := extractAt(t, videoMediaClass, writeFile(t, filepath.Join(dir, "d.mov"), liveClipMovie(time.Date(2024, 5, 6, 12, 15, 17, 0, time.UTC), "")))
	if got := clip.ImpliedMediaFields["media.capture-time"]; got != "2024-05-06T12:15:17Z" {
		t.Errorf("QuickTime: capture-time = %q, want 2024-05-06T12:15:17Z", got)
	}
}

// TestPairingKeyFromAppleContentIdentifier: both halves of a Live Photo emit
// the same cid: pairing key, trimmed and case-folded; other files emit none.
func TestPairingKeyFromAppleContentIdentifier(t *testing.T) {
	dir := t.TempDir()
	const id = " 5F2D1A3C-8B7E-4C1D-9A6F-0E3B2C4D5A6F "
	const want = "cid:5f2d1a3c-8b7e-4c1d-9a6f-0e3b2c4d5a6f"
	still := extractAt(t, imageMediaClass, writeFile(t, filepath.Join(dir, "IMG_1.JPG"), livePhotoJPEG("2024:05:06 14:15:16", "+02:00", id)))
	clip := extractAt(t, videoMediaClass, writeFile(t, filepath.Join(dir, "IMG_1.MOV"), liveClipMovie(time.Date(2024, 5, 6, 12, 15, 17, 0, time.UTC), id)))
	if still.Fields["pairing_key"] != want || clip.Fields["pairing_key"] != want {
		t.Errorf("pairing_key still=%v clip=%v, want %s", still.Fields["pairing_key"], clip.Fields["pairing_key"], want)
	}
	plain := extractAt(t, imageMediaClass, writeFile(t, filepath.Join(dir, "IMG_2.JPG"), livePhotoJPEG("2024:05:06 14:15:16", "+02:00", "")))
	if got, ok := plain.Fields["pairing_key"]; ok {
		t.Errorf("pairing_key = %v on a still without a ContentIdentifier", got)
	}
}

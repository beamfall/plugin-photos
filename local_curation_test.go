package photos

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeFile(t *testing.T, path string, data []byte) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func sidecarFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/curation/sidecar.xmp")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// jpegSegment frames body as one JPEG marker segment.
func jpegSegment(marker byte, body []byte) []byte {
	seg := []byte{0xFF, marker, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(body)+2))
	return append(seg, body...)
}

func iimDataset(id byte, value string) []byte {
	b := []byte{0x1C, 2, id, 0, 0}
	binary.BigEndian.PutUint16(b[3:], uint16(len(value)))
	return append(b, value...)
}

func extractAt(t *testing.T, class, path string) LocalMetadata {
	t.Helper()
	got, err := New().ExtractLocal(context.Background(), class, filepath.Dir(path), path)
	if err != nil {
		t.Fatalf("ExtractLocal(%s): %v", path, err)
	}
	return got
}

func assertCapture(t *testing.T, got LocalMetadata, want time.Time, source string) {
	t.Helper()
	raw, _ := got.Fields["capture_date"].(string)
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil || !parsed.Equal(want) {
		t.Errorf("capture_date = %q, want %s", raw, want.Format(time.RFC3339))
	}
	if got.CaptureTimeSource != source {
		t.Errorf("CaptureTimeSource = %q, want %q", got.CaptureTimeSource, source)
	}
	if got.CaptureTimeFromMtime != (source == CaptureSourceMtime) {
		t.Errorf("CaptureTimeFromMtime = %v for source %q", got.CaptureTimeFromMtime, source)
	}
}

func TestStrippedCameraPhotoIsDatedFromFilename(t *testing.T) {
	path := writeFile(t, filepath.Join(t.TempDir(), "IMG_20240115_120000.jpg"), []byte{0xFF, 0xD8, 0xFF, 0xD9})
	assertCapture(t, extractAt(t, imageMediaClass, path), time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC), CaptureSourceFilename)
}

func TestFilenameDatePatterns(t *testing.T) {
	cases := map[string]time.Time{
		"IMG_20240115_120000.jpg":                 time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC),
		"VID_20231231_235959.mp4":                 time.Date(2023, 12, 31, 23, 59, 59, 0, time.UTC),
		"PXL_20220301_081502123.jpg":              time.Date(2022, 3, 1, 8, 15, 2, 0, time.UTC),
		"20210704_101112.jpg":                     time.Date(2021, 7, 4, 10, 11, 12, 0, time.UTC),
		"2020-02-29 13.14.15.jpg":                 time.Date(2020, 2, 29, 13, 14, 15, 0, time.UTC),
		"IMG-20190505-WA0007.jpg":                 time.Date(2019, 5, 5, 0, 0, 0, 0, time.UTC),
		"Screenshot_20180102-030405.png":          time.Date(2018, 1, 2, 3, 4, 5, 0, time.UTC),
		"Screenshot 2017-06-07 at 08.09.10.png":   time.Date(2017, 6, 7, 8, 9, 10, 0, time.UTC),
		"Screenshot from 2016-11-12 13-14-15.png": time.Date(2016, 11, 12, 13, 14, 15, 0, time.UTC),
	}
	for name, want := range cases {
		got, ok := captureTimeFromFilename("/lib/" + name)
		if !ok || !got.Equal(want) {
			t.Errorf("%s: got %v ok=%v, want %v", name, got, ok, want)
		}
	}
	for _, name := range []string{"IMG_0001.jpg", "IMG_20241345_120000.jpg", "IMG_20240115_250000.jpg", "holiday.jpg", "1999-02-30 10.00.00.jpg"} {
		if got, ok := captureTimeFromFilename(name); ok {
			t.Errorf("%s: got %v, want no filename date", name, got)
		}
	}
}

func TestSidecarCurationLandsAndOverridesEXIFDate(t *testing.T) {
	root := t.TempDir()
	jpeg, err := os.ReadFile(writeJPEGFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	path := writeFile(t, filepath.Join(root, "Lake", "photo.jpg"), jpeg)
	writeFile(t, filepath.Join(root, "Lake", "photo.xmp"), sidecarFixture(t))

	got, err := New().ExtractLocal(context.Background(), imageMediaClass, root, path)
	if err != nil {
		t.Fatal(err)
	}
	assertCapture(t, got, time.Date(2023, 7, 4, 16, 30, 0, 0, time.UTC), CaptureSourceSidecar)
	if c := got.ImpliedMediaFields["media.caption"]; c != "Fireworks over the lake" {
		t.Errorf("media.caption = %q", c)
	}
	if k := got.ImpliedMediaFields["media.keywords"]; k != "fireworks, lake, summer" {
		t.Errorf("media.keywords = %q", k)
	}
	if got.Fields["camera_make"] == nil {
		t.Error("EXIF camera fields lost when a sidecar is present")
	}
	assertLocalFieldKeysConform(t, Bundle(), got)
}

func TestSidecarFullNameWinsOverStem(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, filepath.Join(dir, "IMG_20240115_120000.jpg"), []byte{0xFF, 0xD8, 0xFF, 0xD9})
	writeFile(t, filepath.Join(dir, "IMG_20240115_120000.xmp"), []byte(`<d xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:description>stem</dc:description></d>`))
	writeFile(t, path+".xmp", []byte(`<d xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:description>full</dc:description></d>`))
	got := extractAt(t, imageMediaClass, path)
	if c := got.ImpliedMediaFields["media.caption"]; c != "full" {
		t.Errorf("media.caption = %q, want the <file>.xmp sidecar", c)
	}
	// The sidecars carry no date, so the filename still dates the photo.
	assertCapture(t, got, time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC), CaptureSourceFilename)
}

func TestEmbeddedXMPAndIPTCWithoutEXIF(t *testing.T) {
	xmpPacket := append([]byte("http://ns.adobe.com/xap/1.0/\x00"),
		`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:subject><rdf:Bag><rdf:li>dog</rdf:li><rdf:li>park</rdf:li></rdf:Bag></dc:subject></rdf:Description></rdf:RDF></x:xmpmeta>`...)
	iim := append(iimDataset(120, "Rex in the park"), iimDataset(55, "20150910")...)
	iim = append(iim, iimDataset(60, "071500+0000")...)
	iim = append(iim, iimDataset(25, "ignored")...)
	app13 := []byte("Photoshop 3.0\x008BIM\x04\x04\x00\x00")
	size := make([]byte, 4)
	binary.BigEndian.PutUint32(size, uint32(len(iim)))
	app13 = append(append(app13, size...), iim...)

	jpeg := []byte{0xFF, 0xD8}
	jpeg = append(jpeg, jpegSegment(0xE0, []byte("JFIF\x00\x01\x01"))...)
	jpeg = append(jpeg, jpegSegment(0xE1, xmpPacket)...)
	jpeg = append(jpeg, jpegSegment(0xED, app13)...)
	jpeg = append(jpeg, 0xFF, 0xD9)
	path := writeFile(t, filepath.Join(t.TempDir(), "IMG_20240115_120000.jpg"), jpeg)

	got := extractAt(t, imageMediaClass, path)
	assertCapture(t, got, time.Date(2015, 9, 10, 7, 15, 0, 0, time.UTC), CaptureSourceIPTC)
	if c := got.ImpliedMediaFields["media.caption"]; c != "Rex in the park" {
		t.Errorf("media.caption = %q, want the IPTC caption", c)
	}
	if k := got.ImpliedMediaFields["media.keywords"]; k != "dog, park" {
		t.Errorf("media.keywords = %q, want embedded XMP keywords over IPTC", k)
	}
}

func TestVideoReadsSidecar(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, filepath.Join(dir, "clip.mov"), []byte("not decoded"))
	writeFile(t, path+".xmp", sidecarFixture(t))
	got := extractAt(t, videoMediaClass, path)
	assertCapture(t, got, time.Date(2023, 7, 4, 16, 30, 0, 0, time.UTC), CaptureSourceSidecar)
	if got.ImpliedMediaFields["media.keywords"] == "" {
		t.Error("video sidecar keywords missing")
	}
}

func TestNoCurationFallsBackToMtimeSource(t *testing.T) {
	path := writeFile(t, filepath.Join(t.TempDir(), "holiday.jpg"), []byte{0xFF, 0xD8, 0xFF, 0xD9})
	mtime := time.Date(2022, 3, 4, 5, 6, 7, 0, time.UTC)
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	got := extractAt(t, imageMediaClass, path)
	assertCapture(t, got, mtime, CaptureSourceMtime)
	for _, key := range []string{"media.caption", "media.keywords"} {
		if _, ok := got.ImpliedMediaFields[key]; ok {
			t.Errorf("%s emitted with no curation source", key)
		}
	}
}

func TestUnusableSidecarIsIgnored(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, filepath.Join(dir, "IMG_20240115_120000.jpg"), []byte{0xFF, 0xD8, 0xFF, 0xD9})
	oversize := append(sidecarFixture(t), make([]byte, 1<<20)...)
	writeFile(t, path+".xmp", oversize)
	got := extractAt(t, imageMediaClass, path)
	assertCapture(t, got, time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC), CaptureSourceFilename)
	if _, ok := got.ImpliedMediaFields["media.keywords"]; ok {
		t.Error("oversize sidecar was read")
	}
}

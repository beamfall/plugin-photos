package exif

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func segment(marker byte, body []byte) []byte {
	seg := []byte{0xFF, marker, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(body)+2))
	return append(seg, body...)
}

func TestReadEmbeddedFindsXMPAndPhotoshop(t *testing.T) {
	jpeg := []byte{0xFF, 0xD8}
	jpeg = append(jpeg, segment(0xE1, append([]byte("Exif\x00\x00"), "II*\x00"...))...)
	jpeg = append(jpeg, segment(0xE1, append(append([]byte{}, xmpIdentifier...), "<x/>"...))...)
	jpeg = append(jpeg, segment(0xED, append(append([]byte{}, photoshopIdentifier...), "8BIM"...))...)
	jpeg = append(jpeg, 0xFF, 0xDA)
	got, err := ReadEmbeddedContext(context.Background(), bytes.NewReader(jpeg))
	if err != nil {
		t.Fatal(err)
	}
	if string(got.XMP) != "<x/>" {
		t.Errorf("XMP = %q", got.XMP)
	}
	if !bytes.HasSuffix(got.Photoshop, []byte("8BIM")) || !bytes.HasPrefix(got.Photoshop, photoshopIdentifier) {
		t.Errorf("Photoshop = %q", got.Photoshop)
	}
	// The EXIF scan still finds its segment ahead of the XMP one.
	if payload, err := jpegExifSegment(bytes.NewReader(jpeg)); err != nil || string(payload) != "II*\x00" {
		t.Errorf("jpegExifSegment = %q, %v", payload, err)
	}
}

func TestReadEmbeddedNonJPEGAndCancel(t *testing.T) {
	got, err := ReadEmbeddedContext(context.Background(), bytes.NewReader([]byte("not a jpeg")))
	if err != nil || got.XMP != nil || got.Photoshop != nil {
		t.Errorf("non-JPEG = %+v, %v; want zero, nil", got, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReadEmbeddedContext(ctx, bytes.NewReader([]byte{0xFF, 0xD8})); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled err = %v", err)
	}
}

func TestReadEmbeddedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.jpg")
	jpeg := append([]byte{0xFF, 0xD8}, segment(0xE1, append(append([]byte{}, xmpIdentifier...), "<x/>"...))...)
	if err := os.WriteFile(path, append(jpeg, 0xFF, 0xD9), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadEmbeddedFileContext(context.Background(), path); err != nil || string(got.XMP) != "<x/>" {
		t.Errorf("ReadEmbeddedFileContext = %q, %v", got.XMP, err)
	}
	if _, err := ReadEmbeddedFileContext(context.Background(), path+".missing"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file err = %v", err)
	}
}

func TestReadAllContextSinglePass(t *testing.T) {
	tiff := buildTIFFWithSubIFDs([]tiffEntry{
		{tag: tagMake, typ: typeASCII, count: 6, extEnd: ascii("Canon")},
	}, nil, nil)
	jpeg := []byte{0xFF, 0xD8}
	jpeg = append(jpeg, segment(0xE1, append([]byte("Exif\x00\x00"), tiff...))...)
	jpeg = append(jpeg, segment(0xE1, append(append([]byte{}, xmpIdentifier...), "<x/>"...))...)
	jpeg = append(jpeg, segment(0xED, append(append([]byte{}, photoshopIdentifier...), "8BIM"...))...)
	jpeg = append(jpeg, 0xFF, 0xDA)

	md, emb, err := ReadAllContext(context.Background(), bytes.NewReader(jpeg))
	if err != nil {
		t.Fatalf("ReadAllContext: %v", err)
	}
	if md.CameraMake != "Canon" {
		t.Errorf("CameraMake = %q, want Canon", md.CameraMake)
	}
	if string(emb.XMP) != "<x/>" {
		t.Errorf("XMP = %q, want <x/>", emb.XMP)
	}
	if !bytes.HasPrefix(emb.Photoshop, photoshopIdentifier) {
		t.Errorf("Photoshop = %q", emb.Photoshop)
	}

	path := filepath.Join(t.TempDir(), "all.jpg")
	if err := os.WriteFile(path, jpeg, 0o600); err != nil {
		t.Fatal(err)
	}
	md2, emb2, err := ReadAllFileContext(context.Background(), path)
	if err != nil {
		t.Fatalf("ReadAllFileContext: %v", err)
	}
	if md2.CameraMake != "Canon" || string(emb2.XMP) != "<x/>" {
		t.Errorf("ReadAllFileContext = %+v, %+v", md2, emb2)
	}
}

func TestReadAllContextReturnsCollectedOnScanLimit(t *testing.T) {
	tiff := buildTIFFWithSubIFDs([]tiffEntry{
		{tag: tagMake, typ: typeASCII, count: 6, extEnd: ascii("Canon")},
	}, nil, nil)
	var jpeg bytes.Buffer
	jpeg.Write([]byte{0xFF, 0xD8})
	jpeg.Write(segment(0xE1, append([]byte("Exif\x00\x00"), tiff...)))
	jpeg.Write(segment(0xE1, append(append([]byte{}, xmpIdentifier...), "<x/>"...)))
	// Push past maxJPEGMetadataBytes with APP0 padding before any Photoshop segment.
	padBody := make([]byte, 0xFFFF-2)
	for jpeg.Len() <= maxJPEGMetadataBytes {
		jpeg.Write([]byte{0xFF, 0xE0, 0xFF, 0xFF})
		jpeg.Write(padBody)
	}

	md, emb, err := ReadAllContext(context.Background(), bytes.NewReader(jpeg.Bytes()))
	if err != nil {
		t.Fatalf("ReadAllContext: %v", err)
	}
	if md.CameraMake != "Canon" {
		t.Errorf("CameraMake = %q, want Canon", md.CameraMake)
	}
	if string(emb.XMP) != "<x/>" {
		t.Errorf("XMP = %q, want <x/>", emb.XMP)
	}
	if len(emb.Photoshop) != 0 {
		t.Errorf("Photoshop = %q, want empty", emb.Photoshop)
	}
}

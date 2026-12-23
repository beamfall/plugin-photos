package exif

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func fullBox(kind string, version byte, body ...[]byte) []byte {
	return isoBox(kind, append([][]byte{{version, 0, 0, 0}}, body...)...)
}

// buildHEIC lays out a HEIC still: ftyp, a meta box whose iinf lists an hvc1
// image and an Exif item and whose iloc locates the Exif item inside mdat. The
// item opens with the 4-byte TIFF header offset the HEIF Exif item defines.
func buildHEIC(infeVersion, ilocVersion byte, exifTIFF []byte) []byte {
	be := binary.BigEndian
	item := be.AppendUint32(nil, 6)
	item = append(item, "Exif\x00\x00"...)
	item = append(item, exifTIFF...)

	infe := func(id uint32, typ string) []byte {
		body := []byte{}
		if infeVersion == 2 {
			body = be.AppendUint16(body, uint16(id))
		} else {
			body = be.AppendUint32(body, id)
		}
		body = be.AppendUint16(body, 0) // protection index
		body = append(body, typ...)
		body = append(body, 0) // empty item name
		return fullBox("infe", infeVersion, body)
	}
	iinf := fullBox("iinf", 0, be.AppendUint16(nil, 2), infe(1, "hvc1"), infe(2, "Exif"))

	iloc := func(offset uint32) []byte {
		b := []byte{0x44, 0x00} // 4-byte offsets and lengths, no base offset
		if ilocVersion == 2 {
			b = be.AppendUint32(b, 1)
			b = be.AppendUint32(b, 2)
		} else {
			b = be.AppendUint16(b, 1)
			b = be.AppendUint16(b, 2)
		}
		if ilocVersion != 0 {
			b = be.AppendUint16(b, 0) // construction method 0
		}
		b = be.AppendUint16(b, 0) // data reference index
		b = be.AppendUint16(b, 1) // one extent
		b = be.AppendUint32(b, offset)
		b = be.AppendUint32(b, uint32(len(item)))
		return fullBox("iloc", ilocVersion, b)
	}
	ftyp := isoBox("ftyp", []byte("heic"), []byte{0, 0, 0, 0}, []byte("mif1heic"))
	headLen := len(ftyp) + len(isoBox("meta", []byte{0, 0, 0, 0}, iinf, iloc(0))) + 8
	return bytes.Join([][]byte{
		ftyp,
		isoBox("meta", []byte{0, 0, 0, 0}, iinf, iloc(uint32(headLen))),
		isoBox("mdat", item),
	}, nil)
}

func heicTIFF() []byte {
	return buildTIFFWithSubIFDs(
		[]tiffEntry{
			{tag: tagMake, typ: typeASCII, count: 6, extEnd: ascii("Apple")},
			{tag: tagOrientation, typ: typeShort, count: 1, value: u16padded(6)},
		},
		[]tiffEntry{
			{tag: tagDateTimeOriginal, typ: typeASCII, count: 20, extEnd: ascii("2021:07:14 09:30:15")},
		},
		[]tiffEntry{
			{tag: gpsTagLatitudeRef, typ: typeASCII, count: 2, value: pad4(ascii("N"))},
			{tag: gpsTagLatitude, typ: typeRational, count: 3, extEnd: rational3(48, 51, 24)},
			{tag: gpsTagLongitudeRef, typ: typeASCII, count: 2, value: pad4(ascii("E"))},
			{tag: gpsTagLongitude, typ: typeRational, count: 3, extEnd: rational3(2, 21, 3)},
		},
	)
}

// TestReadHEICCaptureTimeAndGPS (CORE-0307): a HEIC's Exif item yields its
// capture time, camera, orientation and GPS, for both infe and iloc layouts.
func TestReadHEICCaptureTimeAndGPS(t *testing.T) {
	for _, tc := range []struct {
		name       string
		infe, iloc byte
	}{
		{"infe2-iloc0", 2, 0}, {"infe3-iloc1", 3, 1}, {"infe3-iloc2", 3, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			md, err := Read(bytes.NewReader(buildHEIC(tc.infe, tc.iloc, heicTIFF())))
			if err != nil {
				t.Fatal(err)
			}
			if !md.CaptureTime.Equal(rawCaptureTime) {
				t.Errorf("capture = %v, want %v", md.CaptureTime, rawCaptureTime)
			}
			if md.CameraMake != "Apple" || md.Orientation != 6 {
				t.Errorf("make %q orientation %d, want Apple 6", md.CameraMake, md.Orientation)
			}
			if !md.HasGPS || md.Latitude < 48.85 || md.Latitude > 48.86 || md.Longitude < 2.35 || md.Longitude > 2.36 {
				t.Errorf("gps = %v %v %v, want ~48.8567 2.3508", md.HasGPS, md.Latitude, md.Longitude)
			}
		})
	}
}

// TestReadHEICDegradesToZero: truncated or malformed structures give zero
// metadata and no error, never a panic.
func TestReadHEICDegradesToZero(t *testing.T) {
	good := buildHEIC(2, 0, heicTIFF())
	for n := 12; n < len(good); n += 7 {
		if _, err := Read(bytes.NewReader(good[:n])); err != nil {
			t.Fatalf("truncated at %d: %v", n, err)
		}
	}
	noExif := bytes.Replace(good, []byte("Exif\x00\x00\x00"), []byte("xxxx\x00\x00\x00"), 1)
	if md, err := Read(bytes.NewReader(noExif)); err != nil || !md.CaptureTime.IsZero() {
		t.Errorf("no Exif item: %v %v", md, err)
	}
}

// TestHEIFItemExtentRejectsZeroWidthExtents keeps a crafted iloc whose offset,
// length and index fields are all zero bytes wide from spinning through
// thousands of empty extents per item.
func TestHEIFItemExtentRejectsZeroWidthExtents(t *testing.T) {
	iloc := []byte{1, 0, 0, 0, 0x00, 0x00, 0, 1}      // v1, all sizes 0, one item
	iloc = append(iloc, 0, 1, 0, 0, 0, 0, 0xff, 0xff) // id 1, method 0, ref 0, 65535 extents
	if _, _, ok := heifItemExtent(iloc, 1); ok {
		t.Fatal("zero-width extents accepted")
	}
}

// TestReadHEICMetaAfterMdat verifies that a HEIC or AVIF file whose meta box
// is placed after a multi-megabyte mdat box is still decoded via bounded
// io.ReadSeeker box-header seeking.
func TestReadHEICMetaAfterMdat(t *testing.T) {
	be := binary.BigEndian
	exifTIFF := heicTIFF()
	item := be.AppendUint32(nil, 6)
	item = append(item, "Exif\x00\x00"...)
	item = append(item, exifTIFF...)

	// Place a > 1 MiB mdat before meta, with the Exif item at the end of mdat
	// (also past the 1 MiB prefix cap).
	padLen := maxContainerMetadataBytes + 4096
	mdatBody := make([]byte, padLen+len(item))
	copy(mdatBody[padLen:], item)

	for _, brand := range []string{"heic", "avif"} {
		t.Run(brand, func(t *testing.T) {
			ftyp := isoBox("ftyp", []byte(brand), []byte{0, 0, 0, 0}, []byte("mif1"+brand))
			mdat := isoBox("mdat", mdatBody)
			exifOffset := uint32(len(ftyp) + 8 + padLen)

			infe := func(id uint32, typ string) []byte {
				body := be.AppendUint16(nil, uint16(id))
				body = be.AppendUint16(body, 0)
				body = append(body, typ...)
				body = append(body, 0)
				return fullBox("infe", 2, body)
			}
			iinf := fullBox("iinf", 0, be.AppendUint16(nil, 2), infe(1, "hvc1"), infe(2, "Exif"))

			ilocBody := []byte{0x44, 0x00}
			ilocBody = be.AppendUint16(ilocBody, 1)
			ilocBody = be.AppendUint16(ilocBody, 2)
			ilocBody = be.AppendUint16(ilocBody, 0)
			ilocBody = be.AppendUint16(ilocBody, 1)
			ilocBody = be.AppendUint32(ilocBody, exifOffset)
			ilocBody = be.AppendUint32(ilocBody, uint32(len(item)))
			iloc := fullBox("iloc", 0, ilocBody)

			meta := isoBox("meta", []byte{0, 0, 0, 0}, iinf, iloc)
			fileBytes := bytes.Join([][]byte{ftyp, mdat, meta}, nil)

			md, err := Read(bytes.NewReader(fileBytes))
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if !md.CaptureTime.Equal(rawCaptureTime) {
				t.Errorf("capture = %v, want %v", md.CaptureTime, rawCaptureTime)
			}
			if md.CameraMake != "Apple" || md.Orientation != 6 {
				t.Errorf("make %q orientation %d, want Apple 6", md.CameraMake, md.Orientation)
			}
			if !md.HasGPS {
				t.Errorf("HasGPS = false, want true")
			}
		})
	}
}

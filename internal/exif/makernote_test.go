package exif

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// appleMakerNote builds an Apple MakerNote (big-endian IFD, offsets relative
// to its start) holding id as tag 0x0011 beside an unrelated tag.
func appleMakerNote(id string) []byte {
	be := binary.BigEndian
	note := append([]byte(appleMakerNotePrefix), 0, 1, 'M', 'M')
	note = be.AppendUint16(note, 2)
	value := append([]byte(id), 0)
	valueAt := len(note) + 2*12 + 4
	note = be.AppendUint16(note, 0x0001)
	note = be.AppendUint16(note, typeLong)
	note = be.AppendUint32(note, 1)
	note = be.AppendUint32(note, 14)
	note = be.AppendUint16(note, appleTagContentIdentifier)
	note = be.AppendUint16(note, typeASCII)
	note = be.AppendUint32(note, uint32(len(value)))
	note = be.AppendUint32(note, uint32(valueAt))
	note = be.AppendUint32(note, 0)
	return append(note, value...)
}

func makerNoteTIFF(note []byte) []byte {
	return buildTIFFWithSubIFDs(nil, []tiffEntry{
		{tag: tagMakerNote, typ: typeUndef, count: uint32(len(note)), extEnd: note},
	}, nil)
}

func TestReadAppleMakerNoteContentIdentifier(t *testing.T) {
	const id = "5F2D1A3C-8B7E-4C1D-9A6F-0E3B2C4D5A6F"
	md, err := Read(bytes.NewReader(buildJPEG(makerNoteTIFF(appleMakerNote(id)))))
	if err != nil {
		t.Fatal(err)
	}
	if md.ContentIdentifier != id {
		t.Fatalf("ContentIdentifier = %q, want %q", md.ContentIdentifier, id)
	}
}

func TestNonAppleOrMalformedMakerNoteHasNoContentIdentifier(t *testing.T) {
	good := appleMakerNote("abc")
	cases := map[string][]byte{
		"other vendor": append([]byte("Nikon\x00\x02\x10\x00\x00"), good[10:]...),
		"truncated":    good[:20],
		"bad order":    append(append([]byte{}, good[:12]...), append([]byte("XX"), good[14:]...)...),
		"oversized":    appleMakerNote(string(bytes.Repeat([]byte("a"), maxContentIdentifierLength+1))),
	}
	for name, note := range cases {
		md, err := Read(bytes.NewReader(buildJPEG(makerNoteTIFF(note))))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if md.ContentIdentifier != "" {
			t.Errorf("%s: ContentIdentifier = %q, want empty", name, md.ContentIdentifier)
		}
	}
}

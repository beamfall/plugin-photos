package exif

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
)

// Embedded holds the raw curation segments of a JPEG: the XMP packet of the
// APP1 "http://ns.adobe.com/xap/1.0/" segment and the APP13 "Photoshop 3.0"
// body carrying IPTC-IIM. Either is nil when absent. Extended XMP (split
// across further APP1 segments) is not reassembled.
type Embedded struct {
	XMP       []byte
	Photoshop []byte
}

var (
	xmpIdentifier       = []byte("http://ns.adobe.com/xap/1.0/\x00")
	photoshopIdentifier = []byte("Photoshop 3.0\x00")
)

// ReadEmbeddedFileContext reads the curation segments of the JPEG at path
// within the same marker and byte budget as the EXIF scan. A file that is not
// a JPEG, or whose scan ends early, yields what was found and a nil error;
// only opening the file or a cancelled context fails.
func ReadEmbeddedFileContext(ctx context.Context, path string) (Embedded, error) {
	f, err := os.Open(path)
	if err != nil {
		return Embedded{}, err
	}
	defer func() { _ = f.Close() }()
	return ReadEmbeddedContext(ctx, f)
}

// ReadEmbeddedContext is ReadEmbeddedFileContext over an open reader.
func ReadEmbeddedContext(ctx context.Context, r io.Reader) (Embedded, error) {
	var out Embedded
	err := scanJPEGSegments(ctx, r, func(marker byte) bool { return marker == 0xE1 || marker == 0xED }, func(marker byte, body []byte) bool {
		switch {
		case marker == 0xE1 && out.XMP == nil && bytes.HasPrefix(body, xmpIdentifier):
			out.XMP = body[len(xmpIdentifier):]
		case marker == 0xED && out.Photoshop == nil && bytes.HasPrefix(body, photoshopIdentifier):
			out.Photoshop = body
		}
		return out.XMP != nil && out.Photoshop != nil
	})
	if err != nil && !errors.Is(err, errNoExif) && !errors.Is(err, errMarkerScanLimit) {
		return Embedded{}, err
	}
	return out, nil
}

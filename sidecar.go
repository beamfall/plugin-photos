package photos

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/beamfall/plugin-photos/internal/xmp"
)

// SidecarSignatureField is the declared text Media field Core records
// SidecarSignature under, so a rescan re-reads an .xmp sidecar only when it
// appeared, changed or went away (CORE-0307).
const SidecarSignatureField = "xmp-signature"

// SidecarField is one text value an .xmp sidecar states, named like the
// declared Media field it lands on.
type SidecarField struct{ Name, Text string }

// SidecarHydration is one parse of a Media's .xmp sidecar. Core applies the
// fields at its locked local tier, which a later identification or scrape does
// not overwrite and which unlock, keeping their values, when the sidecar goes.
type SidecarHydration struct {
	// Unreadable reports a sidecar that exists but cannot be read in full:
	// Core keeps what an earlier read applied and retries.
	Unreadable bool
	// Signature identifies the bytes parsed; "" when there is no sidecar.
	Signature   string
	MediaFields []SidecarField
}

// findSidecar returns the first existing sidecar path of mediaPath ("" when
// there is none). Any stat failure other than not-existing is an error.
func findSidecar(mediaPath string) (string, os.FileInfo, error) {
	for _, candidate := range sidecarPaths(mediaPath) {
		if candidate == mediaPath {
			continue
		}
		info, err := os.Stat(candidate)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", nil, fmt.Errorf("photos: stat sidecar: %w", err)
		}
		return candidate, info, nil
	}
	return "", nil, nil
}

// SidecarSignature identifies the sidecar of mediaPath by its path, size and
// modification time without reading it: "" with no sidecar, an error when the
// lookup fails, never "".
func SidecarSignature(mediaPath string) (string, error) {
	path, info, err := findSidecar(mediaPath)
	if err != nil || path == "" {
		return "", err
	}
	return fmt.Sprintf("%s|%d|%d", path, info.Size(), info.ModTime().UnixNano()), nil
}

// LocalSidecarHydration reads the caption, keywords, rating, place (photoshop:City),
// motion photo flag and projection type from mediaPath's .xmp sidecar.
// It returns a zero value when there is no sidecar. A sidecar that is too
// large or cannot be read is Unreadable.
func LocalSidecarHydration(mediaPath string) SidecarHydration {
	path, _, err := findSidecar(mediaPath)
	if err != nil {
		return SidecarHydration{Unreadable: true}
	}
	if path == "" {
		return SidecarHydration{}
	}
	signature, err := SidecarSignature(mediaPath)
	if err != nil || signature == "" {
		return SidecarHydration{Unreadable: true}
	}
	data, err := readBounded(path, xmp.MaxPacketBytes)
	if err != nil || len(data) == 0 {
		return SidecarHydration{Unreadable: true}
	}
	meta := xmp.Parse(data)
	out := SidecarHydration{Signature: signature}
	if meta.Caption != "" {
		out.MediaFields = append(out.MediaFields, SidecarField{"caption", meta.Caption})
	}
	if len(meta.Keywords) > 0 {
		out.MediaFields = append(out.MediaFields, SidecarField{"keywords", strings.Join(meta.Keywords, ", ")})
	}
	if meta.Rating > 0 {
		out.MediaFields = append(out.MediaFields, SidecarField{"rating", strconv.Itoa(meta.Rating)})
	}
	if meta.Place != "" {
		out.MediaFields = append(out.MediaFields, SidecarField{"place", meta.Place})
	}
	if meta.MotionPhoto {
		out.MediaFields = append(out.MediaFields, SidecarField{"motion-photo", "true"})
	}
	if meta.ProjectionType != "" {
		out.MediaFields = append(out.MediaFields, SidecarField{"projection-type", meta.ProjectionType})
	}
	return out
}

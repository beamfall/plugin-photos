package photos

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/beamfall/plugin-photos/internal/exif"
	"github.com/beamfall/plugin-photos/internal/geocode"
)

const (
	imageMediaClass = "image"
	videoMediaClass = "video"
)

var ErrNotImageClass = errors.New("photos: local metadata hook is gated to image and video Media")

type LocalMetadata struct {
	Fields             map[string]any
	ImpliedMediaFields map[string]string
	Entities           []LocalEntity
	// CaptureTimeFromMtime flags that capture_date was filled from the file's
	// modification time because EXIF DateTimeOriginal was missing or unparseable
	// The photo is still browsable and chronologically sortable,
	// never silently dropped; the flag lets the client mark the time as inferred
	// rather than camera-recorded. Not emitted as a Fields key — core's local
	// EXIF field contract is fixed (conformance), so the signal rides the struct.
	CaptureTimeFromMtime bool
	// CaptureTimeSource names where capture_date came from, one of the
	// CaptureSource constants; empty when no capture date was found. Like
	// CaptureTimeFromMtime it rides the struct, not Fields.
	CaptureTimeSource string
}

// Capture-time sources, in precedence order (see resolveCaptureTime).
const (
	CaptureSourceSidecar   = "xmp-sidecar"
	CaptureSourceEXIF      = "exif"
	CaptureSourceQuickTime = "quicktime"
	CaptureSourceXMP       = "xmp"
	CaptureSourceIPTC      = "iptc"
	CaptureSourceFilename  = "filename"
	CaptureSourceMtime     = "mtime"
)

type LocalEntity struct {
	Kind        string
	Title       string
	Relation    string
	Cardinality string
	SortOrder   *int
}

type Geocoder interface {
	Reverse(lat, lon float64) (string, error)
}

type LocalExtractor struct {
	geocoder Geocoder
}

func New() *LocalExtractor {
	return &LocalExtractor{geocoder: geocode.NewTable()}
}

func newWithGeocoder(g Geocoder) *LocalExtractor {
	return &LocalExtractor{geocoder: g}
}

func (e *LocalExtractor) ExtractLocal(ctx context.Context, class, root, path string) (LocalMetadata, error) {
	if class != imageMediaClass && class != videoMediaClass {
		return LocalMetadata{}, fmt.Errorf("%w: got class %q", ErrNotImageClass, class)
	}
	if err := ctx.Err(); err != nil {
		return LocalMetadata{}, err
	}
	// A camera-roll clip carries no EXIF this reader decodes; readCuration
	// reads its QuickTime creation time instead.
	var md exif.Metadata
	var embedded exif.Embedded
	if class == videoMediaClass {
		if _, err := os.Stat(path); err != nil {
			return LocalMetadata{}, fmt.Errorf("photos: stat clip: %w", err)
		}
	} else {
		var err error
		if md, embedded, err = exif.ReadAllFileContext(ctx, path); err != nil {
			return LocalMetadata{}, fmt.Errorf("photos: read exif: %w", err)
		}
	}
	cur, err := readCuration(ctx, class, path, embedded)
	if err != nil {
		return LocalMetadata{}, err
	}
	if err := ctx.Err(); err != nil {
		return LocalMetadata{}, err
	}
	place := e.resolvePlace(md)
	if place == "" {
		place = cur.place()
	}
	captureTime, source := resolveCaptureTime(md.CaptureTime, cur, path)
	implied := map[string]string{}
	if class == imageMediaClass {
		implied["media.class"] = "photo"
	}
	cur.addImpliedFields(implied)
	if md.HasGPS {
		implied["media.latitude"] = strconv.FormatFloat(md.Latitude, 'f', 6, 64)
		implied["media.longitude"] = strconv.FormatFloat(md.Longitude, 'f', 6, 64)
	}
	if embedded := embeddedCaptureTime(md, cur); !embedded.IsZero() {
		implied["media.capture-time"] = embedded.Format(time.RFC3339)
	}
	if album := albumTitleForPath(root, path); album != "" {
		// Mirror the folder-derived Album entity into Core's Media
		// search document; switch to relation-backed indexing if manual Album
		// renames must propagate without a rescan.
		implied["media.album"] = album
	}
	fields := e.fieldsFromEXIF(md, place, captureTime, implied)
	if key := pairingKey(md.ContentIdentifier, cur.contentID); key != "" {
		fields["pairing_key"] = key
	}
	return LocalMetadata{
		Fields:               fields,
		ImpliedMediaFields:   implied,
		Entities:             e.entitiesFromEXIF(root, path, place, captureTime),
		CaptureTimeFromMtime: source == CaptureSourceMtime,
		CaptureTimeSource:    source,
	}, nil
}

// embeddedCaptureTime is the capture instant Core's Live Photo pairing
// compares (ADR-0045 amendment A.2.1): only embedded metadata whose UTC offset
// is known, EXIF DateTimeOriginal with OffsetTimeOriginal or GPS time, or a
// clip's QuickTime creation time (stored in UTC). A sidecar, filename, mtime
// or offset-less EXIF time is zero here, so pairing never trusts a guess.
func embeddedCaptureTime(md exif.Metadata, cur curation) time.Time {
	if md.HasCaptureOffset && !md.CaptureTime.IsZero() {
		return md.CaptureTime
	}
	return cur.quickTime
}

// pairingKey is the Live Photo pairing key Core matches within a directory
// (ADR-0045 amendment A.2.1, cid tier): the Apple ContentIdentifier, trimmed
// and case-folded, from the still's MakerNote or the clip's QuickTime keys.
func pairingKey(ids ...string) string {
	for _, id := range ids {
		if id = strings.ToLower(strings.TrimSpace(id)); id != "" {
			return "cid:" + id
		}
	}
	return ""
}

// resolveCaptureTime returns the timestamp used for chronological sorting and
// its source, taking the first source that has one: the XMP sidecar (user
// curation from a DAM outranks what the camera embedded), EXIF
// DateTimeOriginal (or a video's QuickTime creation time), embedded XMP, IPTC, a camera filename pattern, and last
// the file's modification time as a flagged fallback so a photo with no
// recorded date is still browsable rather than dropped. A stat failure leaves
// the time zero and the source empty — the caller simply omits capture_date.
func resolveCaptureTime(exifCapture time.Time, cur curation, path string) (time.Time, string) {
	for _, candidate := range []struct {
		t      time.Time
		source string
	}{
		{cur.sidecar.CaptureTime, CaptureSourceSidecar},
		{exifCapture, CaptureSourceEXIF},
		{cur.quickTime, CaptureSourceQuickTime},
		{cur.xmp.CaptureTime, CaptureSourceXMP},
		{cur.iptc.CaptureTime, CaptureSourceIPTC},
	} {
		if !candidate.t.IsZero() {
			return candidate.t, candidate.source
		}
	}
	if t, ok := captureTimeFromFilename(path); ok {
		return t, CaptureSourceFilename
	}
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}, ""
	}
	return info.ModTime(), CaptureSourceMtime
}

// resolvePlace reverse-geocodes the image's GPS coordinates once, so callers
// building fields and entities from the same EXIF metadata don't each pay
// for (and risk divergent results from) their own geocoder.Reverse lookup.
func (e *LocalExtractor) resolvePlace(md exif.Metadata) string {
	if !md.HasGPS || e.geocoder == nil {
		return ""
	}
	place, err := e.geocoder.Reverse(md.Latitude, md.Longitude)
	if err != nil {
		return ""
	}
	return place
}

func (e *LocalExtractor) fieldsFromEXIF(md exif.Metadata, place string, captureTime time.Time, implied map[string]string) map[string]any {
	fields := map[string]any{}
	if !captureTime.IsZero() {
		// RFC3339 keeps the capture-site zone offset in the emitted value
		// (normalized instant, offset retained for display) —
		// the instant is UTC-correct via the offset, unlike a forced .UTC().
		fields["capture_date"] = captureTime.Format(time.RFC3339)
	}
	if md.CameraMake != "" {
		fields["camera_make"] = md.CameraMake
	}
	if md.CameraModel != "" {
		fields["camera_model"] = md.CameraModel
	}
	if md.Width > 0 {
		fields["width"] = md.Width
	}
	if md.Height > 0 {
		fields["height"] = md.Height
	}
	if md.Orientation > 0 {
		fields["orientation"] = md.Orientation
	}
	// Core only maps the generic image fields above and place below.
	// Mirror the additional EXIF facts through its implied text field path.
	if md.LensModel != "" {
		fields["lens_model"] = md.LensModel
		implied["media.lens-model"] = md.LensModel
	}
	if md.FocalLength > 0 {
		fields["focal_length"] = md.FocalLength
		implied["media.focal-length"] = strconv.FormatFloat(md.FocalLength, 'f', -1, 64)
	}
	if md.FNumber > 0 {
		fields["f_number"] = md.FNumber
		implied["media.f-number"] = strconv.FormatFloat(md.FNumber, 'f', -1, 64)
	}
	if md.ExposureTime != "" {
		fields["exposure_time"] = md.ExposureTime
		implied["media.exposure-time"] = md.ExposureTime
	}
	if md.ISO > 0 {
		fields["iso"] = md.ISO
		implied["media.iso"] = strconv.Itoa(md.ISO)
	}
	if md.SubSecTimeOriginal != "" {
		fields["subsec_time_original"] = md.SubSecTimeOriginal
		implied["media.subsec-time-original"] = md.SubSecTimeOriginal
	}
	if place != "" {
		fields["place"] = place
	}
	return fields
}

func (e *LocalExtractor) entitiesFromEXIF(root, path, place string, captureTime time.Time) []LocalEntity {
	var entities []LocalEntity
	if album := albumTitleForPath(root, path); album != "" {
		var sortOrder *int
		if !captureTime.IsZero() {
			order := albumSortOrder(captureTime, filepath.Base(path))
			sortOrder = &order
		}
		entities = append(entities, LocalEntity{Kind: "album", Title: album, Relation: "contains", SortOrder: sortOrder})
	}
	if place != "" {
		entities = append(entities, LocalEntity{Kind: "location", Title: place, Relation: "located-in", Cardinality: "one"})
	}
	return entities
}

func albumSortOrder(captureTime time.Time, filename string) int {
	if strconv.IntSize < 64 {
		return compactAlbumSortOrder(captureTime, filename)
	}
	tie := filenameTieBreaker(filename)
	// UnixMilli() is offset-independent with sub-second precision, and
	// filenameTieBreaker orders burst shots sharing a timestamp.
	ms := captureTime.UnixMilli()
	const maxMS = (math.MaxInt64 - 100_000) / 100_000
	const minMS = math.MinInt64 / 100_000
	if ms > maxMS {
		return math.MaxInt
	}
	if ms < minMS {
		return math.MinInt
	}
	return int(ms*100_000) + tie
}

// Core's 32-bit int cannot encode milliseconds and a full filename rank.
// In 2018–2033, slots 0–3 rank filenames only at exact whole seconds.
// Slots 4–7 group fractional times by quarter-second. Photos in the same
// group tie so filename order can never reverse capture time. Outside
// that window use minute resolution to avoid wrapping the key.
func compactAlbumSortOrder(capture time.Time, filename string) int {
	const start = 1514764800 // 2018-01-01 UTC
	const end = 2019686400   // 2034-01-01 UTC
	const low = -(end - start) * 4
	const high = -low
	sec := capture.Unix()
	if sec < start {
		// Clamp before subtracting to avoid overflow near MinInt64.
		sec = max(sec, start-(low-math.MinInt32)*60)
		return int(low - 1 - (start-1-sec)/60)
	}
	if sec >= end {
		return int(min(int64(math.MaxInt32), high+(sec-end)/60))
	}
	base := int(low + (sec-start)*8)
	if ns := capture.Nanosecond(); ns != 0 {
		return base + 4 + ns/250_000_000
	}
	rank := filenameTieBreaker(filename)
	stem := strings.ToLower(strings.TrimSuffix(filename, filepath.Ext(filename)))
	if n := len(stem); n > 0 && stem[n-1] >= 'a' && stem[n-1] <= 'z' {
		rank = int(stem[n-1] - 'a')
	}
	return base + min(rank, 3)
}

func filenameTieBreaker(name string) int {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	i := len(stem)
	for i > 0 && stem[i-1] >= '0' && stem[i-1] <= '9' {
		i--
	}
	if i < len(stem) {
		if n, err := strconv.Atoi(stem[i:]); err == nil && n >= 0 {
			return n % 100_000
		}
	}
	s := strings.ToLower(stem)
	start := max(0, len(s)-3)
	var v int
	for j := start; j < len(s); j++ {
		v = v*32 + (int(s[j]) & 0x1f)
	}
	return v % 100_000
}

func albumTitleForPath(root, path string) string {
	cleanPath := filepath.Clean(path)
	parentDir := filepath.Dir(cleanPath)
	parent := filepath.Base(parentDir)
	if parent == "." || parent == string(filepath.Separator) || parent == "" {
		return ""
	}
	if root != "" {
		cleanRoot := filepath.Clean(root)
		if parentDir == cleanRoot {
			return ""
		}
		if rel, err := filepath.Rel(cleanRoot, parentDir); err == nil &&
			rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
	}
	return parent
}

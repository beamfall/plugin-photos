package photos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/beamfall/plugin-photos/internal/exif"
	"github.com/beamfall/plugin-photos/internal/iptc"
	"github.com/beamfall/plugin-photos/internal/quicktime"
	"github.com/beamfall/plugin-photos/internal/xmp"
)

// curation is the XMP and IPTC metadata read alongside EXIF: the sidecar
// packet, the JPEG's embedded XMP packet and its IPTC-IIM block.
type curation struct {
	sidecar, xmp xmp.Metadata
	iptc         iptc.Metadata
	// quickTime is a video's moov/mvhd creation time.
	quickTime time.Time
	// contentID is a video's Apple ContentIdentifier (Live Photo clip).
	contentID string
}

// readCuration reads the sidecar for any class and the embedded segments for
// images. Missing or unreadable curation is empty; only cancellation and an
// I/O error on the Media file itself fail.
func readCuration(ctx context.Context, class, path string, embedded exif.Embedded) (curation, error) {
	var cur curation
	cur.sidecar = readSidecar(path)
	if class != imageMediaClass {
		created, err := quicktime.CreationTimeFile(ctx, path)
		if err != nil {
			return curation{}, fmt.Errorf("photos: read quicktime creation time: %w", err)
		}
		cur.quickTime = created
		if cur.contentID, err = quicktime.ContentIdentifierFile(ctx, path); err != nil {
			return curation{}, fmt.Errorf("photos: read quicktime content identifier: %w", err)
		}
		return cur, nil
	}
	cur.xmp = xmp.Parse(embedded.XMP)
	cur.iptc = iptc.ParsePhotoshop(embedded.Photoshop)
	return cur, nil
}

// sidecarPaths lists the sidecar names tried, first match wins: darktable and
// digiKam write <file>.xmp, Lightroom and Capture One write <stem>.xmp.
func sidecarPaths(path string) []string {
	stem := strings.TrimSuffix(path, filepath.Ext(path))
	return []string{path + ".xmp", path + ".XMP", stem + ".xmp", stem + ".XMP"}
}

func readSidecar(path string) xmp.Metadata {
	for _, candidate := range sidecarPaths(path) {
		if candidate == path {
			continue
		}
		data, err := readBounded(candidate, xmp.MaxPacketBytes)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return xmp.Metadata{}
		}
		return xmp.Parse(data)
	}
	return xmp.Metadata{}
}

// readBounded reads a regular file of at most limit bytes; a larger file
// reads as empty so Parse refuses it.
func readBounded(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, nil
	}
	return io.ReadAll(io.LimitReader(f, limit))
}

// addImpliedFields emits caption, keywords and rating, each whole from the
// first source that has it: sidecar, embedded XMP, then IPTC (no rating).
func (c curation) addImpliedFields(implied map[string]string) {
	for _, caption := range []string{c.sidecar.Caption, c.xmp.Caption, c.iptc.Caption} {
		if caption != "" {
			implied["media.caption"] = caption
			break
		}
	}
	for _, keywords := range [][]string{c.sidecar.Keywords, c.xmp.Keywords, c.iptc.Keywords} {
		if len(keywords) > 0 {
			implied["media.keywords"] = strings.Join(keywords, ", ")
			break
		}
	}
	for _, rating := range []int{c.sidecar.Rating, c.xmp.Rating} {
		if rating > 0 {
			implied["media.rating"] = strconv.Itoa(rating)
			break
		}
	}
	if c.sidecar.MotionPhoto || c.xmp.MotionPhoto {
		implied["media.motion-photo"] = "true"
	}
	for _, proj := range []string{c.sidecar.ProjectionType, c.xmp.ProjectionType} {
		if proj != "" {
			implied["media.projection-type"] = proj
			break
		}
	}
}

// place returns the first non-empty photoshop:City from the XMP sidecar or
// embedded XMP packet, used as a fallback when GPS is absent.
func (c curation) place() string {
	if c.sidecar.Place != "" {
		return c.sidecar.Place
	}
	return c.xmp.Place
}

// filenameDatePatterns match the camera and phone names that embed a capture
// time. Each captures year, month, day and optionally hour, minute, second.
var filenameDatePatterns = []*regexp.Regexp{
	// IMG_20240115_120000, VID_…, PXL_20220301_081502123, 20210704_101112,
	// Screenshot_20180102-030405
	regexp.MustCompile(`(?i)^(?:img|vid|pxl|mvimg|screenshot)?[_-]?(\d{4})(\d{2})(\d{2})[_-](\d{2})(\d{2})(\d{2})`),
	// 2020-02-29 13.14.15, Screenshot 2017-06-07 at 08.09.10,
	// Screenshot from 2016-11-12 13-14-15
	// macOS writes a 12-hour clock where the region uses one, with a plain or a
	// narrow no-break space before AM or PM.
	regexp.MustCompile(`(?i)^(?:screenshot(?:(?: from)? |_))?(\d{4})-(\d{2})-(\d{2})(?: at)?[ -](\d{1,2})[.-](\d{2})[.-](\d{2})(?:[ \x{a0}\x{202f}]?([ap]m)\b)?`),
	// WhatsApp IMG-20190505-WA0007 (date only)
	regexp.MustCompile(`(?i)^(?:img|vid)-(\d{4})(\d{2})(\d{2})-wa\d+`),
}

// captureTimeFromFilename reads a capture time from the file name, as UTC
// wall-clock like EXIF without an offset. A match naming an impossible date
// or time is rejected.
func captureTimeFromFilename(path string) (time.Time, bool) {
	name := filepath.Base(path)
	for _, pattern := range filenameDatePatterns {
		m := pattern.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		layout, value := "20060102", m[1]+m[2]+m[3]
		if len(m) > 4 {
			hour := m[4]
			if len(m) > 7 {
				hour = hour24(hour, m[7])
			}
			layout, value = layout+"150405", value+hour+m[5]+m[6]
		}
		t, err := time.ParseInLocation(layout, value, time.UTC)
		if err != nil || t.Year() < 1900 {
			return time.Time{}, false
		}
		return t, true
	}
	return time.Time{}, false
}

// hour24 returns a filename's hour as two digits on the 24-hour clock. marker
// is "am", "pm" or empty in any case; it is ignored beside an hour that cannot
// be on a 12-hour clock.
func hour24(hour, marker string) string {
	n, err := strconv.Atoi(hour)
	if err != nil {
		return hour
	}
	if marker != "" && n >= 1 && n <= 12 {
		n %= 12
		if strings.EqualFold(marker, "pm") {
			n += 12
		}
	}
	return fmt.Sprintf("%02d", n)
}

// Package xmp reads the curation a DAM or camera writes into an XMP packet:
// capture time, caption and keywords. It walks the RDF/XML token stream and
// matches properties by namespace URI, so both the attribute short form
// (exif:DateTimeOriginal="...") and the element form are read whatever prefix
// the writer chose. It is not a general RDF parser: anything it cannot read
// leaves that value empty, never an error.
package xmp

import (
	"bytes"
	"encoding/xml"
	"math"
	"strconv"
	"strings"
	"time"
)

// MaxPacketBytes bounds the packet Parse will read. A sidecar or embedded
// packet is a few KiB; larger input is refused whole.
const MaxPacketBytes = 1 << 20

// Metadata is the curation read from one XMP packet. Each field is zero when
// the packet does not carry it.
type Metadata struct {
	// CaptureTime is the first of exif:DateTimeOriginal, photoshop:DateCreated
	// and xmp:CreateDate that parses. A value without a zone is UTC wall-clock.
	CaptureTime time.Time
	// Caption is dc:description: the x-default entry, else the first entry.
	Caption string
	// Keywords is dc:subject, trimmed and de-duplicated in order.
	Keywords []string
	// Rating is xmp:Rating from 1 to 5; 0 when absent, unrated (0) or
	// rejected (-1).
	Rating int
	// MotionPhoto is true when GCamera:MotionPhoto or GCamera:MicroVideo is
	// "1" or "true".
	MotionPhoto bool
	// ProjectionType is GPano:ProjectionType (e.g. "equirectangular").
	ProjectionType string
	// Place is photoshop:City, trimmed.
	Place string
}

const (
	nsRDF       = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
	nsXMLLang   = "http://www.w3.org/XML/1998/namespace"
	nsDC        = "http://purl.org/dc/elements/1.1/"
	nsEXIF      = "http://ns.adobe.com/exif/1.0/"
	nsPhotoshop = "http://ns.adobe.com/photoshop/1.0/"
	nsXMP       = "http://ns.adobe.com/xap/1.0/"
	nsGCamera   = "http://ns.google.com/photos/1.0/camera/"
	nsGPano     = "http://ns.google.com/photos/1.0/panorama/"
)

// dateProperties lists the date properties in precedence order.
var dateProperties = []xml.Name{
	{Space: nsEXIF, Local: "DateTimeOriginal"},
	{Space: nsPhotoshop, Local: "DateCreated"},
	{Space: nsXMP, Local: "CreateDate"},
}

var (
	propDescription    = xml.Name{Space: nsDC, Local: "description"}
	propCity           = xml.Name{Space: nsPhotoshop, Local: "City"}
	propSubject        = xml.Name{Space: nsDC, Local: "subject"}
	propRating         = xml.Name{Space: nsXMP, Local: "Rating"}
	propMotionPhoto    = xml.Name{Space: nsGCamera, Local: "MotionPhoto"}
	propMicroVideo     = xml.Name{Space: nsGCamera, Local: "MicroVideo"}
	propProjectionType = xml.Name{Space: nsGPano, Local: "ProjectionType"}
)

func tracked(name xml.Name) bool {
	if name == propDescription || name == propSubject || name == propRating || name == propCity ||
		name == propMotionPhoto || name == propMicroVideo || name == propProjectionType {
		return true
	}
	for _, d := range dateProperties {
		if name == d {
			return true
		}
	}
	return false
}

// item is one value of a property: a simple value or one rdf:li.
type item struct {
	lang, text string
}

// Parse reads the curation from an XMP packet. Malformed XML keeps what was
// read before the error.
func Parse(data []byte) Metadata {
	if len(data) == 0 || len(data) > MaxPacketBytes {
		return Metadata{}
	}
	values := collect(data)
	var md Metadata
	for _, name := range dateProperties {
		if items := values[name]; len(items) > 0 {
			if t, ok := ParseDate(items[0].text); ok {
				md.CaptureTime = t
				break
			}
		}
	}
	md.Caption = pickCaption(values[propDescription])
	md.Keywords = keywords(values[propSubject])
	if items := values[propRating]; len(items) > 0 {
		md.Rating = rating(items[0].text)
	}
	if items := values[propMotionPhoto]; len(items) > 0 && isTrueFlag(items[0].text) {
		md.MotionPhoto = true
	}
	if items := values[propMicroVideo]; len(items) > 0 && isTrueFlag(items[0].text) {
		md.MotionPhoto = true
	}
	if items := values[propProjectionType]; len(items) > 0 {
		md.ProjectionType = strings.ToLower(strings.TrimSpace(items[0].text))
	}
	if items := values[propCity]; len(items) > 0 && items[0].text != "" {
		md.Place = items[0].text
	}
	return md
}

// collect gathers the tracked properties' values from the token stream.
func collect(data []byte) map[xml.Name][]item {
	values := map[xml.Name][]item{}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	var (
		prop      xml.Name // the tracked property being read, if depth > 0
		propDepth int
		depth     int
		cur       *item
		text      strings.Builder
		sawLi     bool
	)
	for {
		tok, err := dec.Token()
		if err != nil {
			return values
		}
		switch tok := tok.(type) {
		case xml.StartElement:
			depth++
			if propDepth == 0 {
				for _, attr := range tok.Attr {
					if tracked(attr.Name) && len(values[attr.Name]) == 0 {
						values[attr.Name] = []item{{text: strings.TrimSpace(attr.Value)}}
					}
				}
				if tracked(tok.Name) && len(values[tok.Name]) == 0 {
					prop, propDepth, sawLi = tok.Name, depth, false
					text.Reset()
				}
				continue
			}
			if tok.Name == (xml.Name{Space: nsRDF, Local: "li"}) {
				sawLi = true
				cur = &item{}
				for _, attr := range tok.Attr {
					if attr.Name == (xml.Name{Space: nsXMLLang, Local: "lang"}) {
						cur.lang = attr.Value
					}
				}
				text.Reset()
			}
		case xml.CharData:
			if propDepth > 0 {
				text.Write(tok)
			}
		case xml.EndElement:
			switch {
			case propDepth > 0 && cur != nil && tok.Name.Local == "li":
				cur.text = strings.TrimSpace(text.String())
				values[prop] = append(values[prop], *cur)
				cur = nil
			case propDepth > 0 && depth == propDepth:
				if !sawLi {
					values[prop] = []item{{text: strings.TrimSpace(text.String())}}
				}
				propDepth = 0
			}
			depth--
		}
	}
}

func pickCaption(items []item) string {
	for _, it := range items {
		if strings.EqualFold(it.lang, "x-default") && it.text != "" {
			return it.text
		}
	}
	for _, it := range items {
		if it.text != "" {
			return it.text
		}
	}
	return ""
}

func keywords(items []item) []string {
	var out []string
	seen := map[string]bool{}
	for _, it := range items {
		if it.text != "" && !seen[it.text] {
			seen[it.text] = true
			out = append(out, it.text)
		}
	}
	return out
}

// rating reads an xmp:Rating, which writers emit as an integer or a real.
func rating(raw string) int {
	f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 1 || f > 5 {
		return 0
	}
	return int(math.Round(f))
}

func isTrueFlag(raw string) bool {
	s := strings.TrimSpace(raw)
	return s == "1" || strings.EqualFold(s, "true")
}

// dateLayouts are the ISO 8601 subsets XMP dates use, zoned first.
var dateLayouts = []struct {
	layout string
	zoned  bool
}{
	{time.RFC3339Nano, true},
	{"2006-01-02T15:04Z07:00", true},
	{"2006-01-02T15:04:05.999999999", false},
	{"2006-01-02T15:04", false},
	{"2006-01-02", false},
}

// ParseDate parses an XMP date. A value without a zone is read as UTC
// wall-clock, the same assumption the EXIF reader makes without an offset.
func ParseDate(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	for _, l := range dateLayouts {
		var (
			t   time.Time
			err error
		)
		if l.zoned {
			t, err = time.Parse(l.layout, raw)
		} else {
			t, err = time.ParseInLocation(l.layout, raw, time.UTC)
		}
		if err == nil && !t.IsZero() {
			return t, true
		}
	}
	return time.Time{}, false
}

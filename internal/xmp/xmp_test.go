package xmp

import (
	"os"
	"reflect"
	"testing"
	"time"
)

func TestParseSidecarFixture(t *testing.T) {
	data, err := os.ReadFile("../../testdata/curation/sidecar.xmp")
	if err != nil {
		t.Fatal(err)
	}
	got := Parse(data)
	want := time.Date(2023, 7, 4, 16, 30, 0, 0, time.UTC)
	if !got.CaptureTime.Equal(want) {
		t.Errorf("CaptureTime = %v, want %v (exif:DateTimeOriginal beats xmp:CreateDate)", got.CaptureTime, want)
	}
	if _, offset := got.CaptureTime.Zone(); offset != 2*3600 {
		t.Errorf("offset = %d, want +02:00 kept", offset)
	}
	if got.Caption != "Fireworks over the lake" {
		t.Errorf("Caption = %q, want the x-default entry", got.Caption)
	}
	if !reflect.DeepEqual(got.Keywords, []string{"fireworks", "lake", "summer"}) {
		t.Errorf("Keywords = %q", got.Keywords)
	}
}

func TestParseElementFormAndFallbacks(t *testing.T) {
	data := []byte(`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/" xmlns:dc="http://purl.org/dc/elements/1.1/">
<photoshop:DateCreated>2021-03-09</photoshop:DateCreated>
<dc:description><rdf:Alt><rdf:li xml:lang="de">Nur Deutsch</rdf:li></rdf:Alt></dc:description>
<dc:subject><rdf:Bag><rdf:li> a </rdf:li><rdf:li></rdf:li><rdf:li>a</rdf:li><rdf:li>b</rdf:li></rdf:Bag></dc:subject>
</rdf:Description></rdf:RDF></x:xmpmeta>`)
	got := Parse(data)
	if want := time.Date(2021, 3, 9, 0, 0, 0, 0, time.UTC); !got.CaptureTime.Equal(want) {
		t.Errorf("CaptureTime = %v, want %v", got.CaptureTime, want)
	}
	if got.Caption != "Nur Deutsch" {
		t.Errorf("Caption = %q, want the only language as fallback", got.Caption)
	}
	if !reflect.DeepEqual(got.Keywords, []string{"a", "b"}) {
		t.Errorf("Keywords = %q, want trimmed, deduplicated, non-empty", got.Keywords)
	}
}

func TestParseRejectsGarbageAndOversize(t *testing.T) {
	for name, data := range map[string][]byte{
		"empty":    nil,
		"not xml":  []byte("\x00\x01garbage"),
		"bad date": []byte(`<d xmlns:exif="http://ns.adobe.com/exif/1.0/" exif:DateTimeOriginal="yesterday"/>`),
		"oversize": append([]byte(`<d xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:description>`), make([]byte, MaxPacketBytes)...),
	} {
		if got := Parse(data); !reflect.DeepEqual(got, Metadata{}) {
			t.Errorf("%s: Parse = %+v, want zero", name, got)
		}
	}
}

func TestParseRating(t *testing.T) {
	for raw, want := range map[string]int{
		"5": 5, "1": 1, "3.0": 3, "0": 0, "-1": 0, "9": 0, "x": 0,
		"NaN": 0, "Inf": 0, "+Inf": 0, "-Inf": 0,
	} {
		data := []byte(`<d xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:Rating="` + raw + `"/>`)
		if got := Parse(data).Rating; got != want {
			t.Errorf("Rating %q = %d, want %d", raw, got, want)
		}
	}
	data := []byte(`<d xmlns:xmp="http://ns.adobe.com/xap/1.0/"><xmp:Rating>4</xmp:Rating></d>`)
	if got := Parse(data).Rating; got != 4 {
		t.Errorf("element Rating = %d, want 4", got)
	}
}

func TestParseMotionPhotoAndGPano(t *testing.T) {
	cases := []struct {
		name string
		xml  string
		want bool
		proj string
	}{
		{
			name: "MotionPhoto attribute 1",
			xml:  `<d xmlns:GCamera="http://ns.google.com/photos/1.0/camera/" GCamera:MotionPhoto="1"/>`,
			want: true,
		},
		{
			name: "MicroVideo attribute 1",
			xml:  `<d xmlns:GCamera="http://ns.google.com/photos/1.0/camera/" GCamera:MicroVideo="1"/>`,
			want: true,
		},
		{
			name: "MotionPhoto element true",
			xml:  `<d xmlns:GCamera="http://ns.google.com/photos/1.0/camera/"><GCamera:MotionPhoto>true</GCamera:MotionPhoto></d>`,
			want: true,
		},
		{
			name: "MotionPhoto 0",
			xml:  `<d xmlns:GCamera="http://ns.google.com/photos/1.0/camera/" GCamera:MotionPhoto="0"/>`,
			want: false,
		},
		{
			name: "GPano equirectangular",
			xml:  `<d xmlns:GPano="http://ns.google.com/photos/1.0/panorama/" GPano:ProjectionType="Equirectangular"/>`,
			proj: "equirectangular",
		},
		{
			name: "GPano element cylindrical",
			xml:  `<d xmlns:GPano="http://ns.google.com/photos/1.0/panorama/"><GPano:ProjectionType> cylindrical </GPano:ProjectionType></d>`,
			proj: "cylindrical",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Parse([]byte(tc.xml))
			if got.MotionPhoto != tc.want {
				t.Errorf("MotionPhoto = %v, want %v", got.MotionPhoto, tc.want)
			}
			if got.ProjectionType != tc.proj {
				t.Errorf("ProjectionType = %q, want %q", got.ProjectionType, tc.proj)
			}
		})
	}
}

func TestParsePlace(t *testing.T) {
	attr := []byte(`<d xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/" photoshop:City="  Kyoto, Japan  "/>`)
	if got := Parse(attr).Place; got != "Kyoto, Japan" {
		t.Errorf("attribute Place = %q, want %q", got, "Kyoto, Japan")
	}
	elem := []byte(`<d xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/"><photoshop:City>Reykjavik</photoshop:City></d>`)
	if got := Parse(elem).Place; got != "Reykjavik" {
		t.Errorf("element Place = %q, want %q", got, "Reykjavik")
	}
}

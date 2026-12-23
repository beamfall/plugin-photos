package photos

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// TestLocalSidecarHydrationStatesRatingAndKeywords (CORE-0307): an .xmp with
// xmp:Rating=5 and three keywords yields rating, keywords and caption fields
// with a signature that changes with the sidecar, and none without one.
func TestLocalSidecarHydrationStatesRatingAndKeywords(t *testing.T) {
	root := t.TempDir()
	media := writeFile(t, filepath.Join(root, "photo.jpg"), []byte("jpeg"))
	if sig, err := SidecarSignature(media); err != nil || sig != "" {
		t.Fatalf("no sidecar: signature %q err %v", sig, err)
	}
	if got := LocalSidecarHydration(media); got.Signature != "" || got.Unreadable || len(got.MediaFields) != 0 {
		t.Fatalf("no sidecar: %+v", got)
	}

	sidecar := writeFile(t, filepath.Join(root, "photo.xmp"), sidecarFixture(t))
	got := LocalSidecarHydration(media)
	if got.Unreadable || got.Signature == "" {
		t.Fatalf("sidecar: %+v", got)
	}
	want := map[string]string{"rating": "5", "keywords": "fireworks, lake, summer", "caption": "Fireworks over the lake"}
	if len(got.MediaFields) != len(want) {
		t.Fatalf("fields = %+v, want %v", got.MediaFields, want)
	}
	for _, f := range got.MediaFields {
		if want[f.Name] != f.Text {
			t.Errorf("%s = %q, want %q", f.Name, f.Text, want[f.Name])
		}
	}
	first, err := SidecarSignature(media)
	if err != nil || first != got.Signature {
		t.Fatalf("signature %q vs parse %q (%v)", first, got.Signature, err)
	}
	if err := os.WriteFile(sidecar, append(sidecarFixture(t), '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(sidecar, time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if next, _ := SidecarSignature(media); next == first {
		t.Error("signature unchanged after the sidecar changed")
	}
}

func TestLocalSidecarHydrationRefreshMotionAndProjection(t *testing.T) {
	root := t.TempDir()
	media := writeFile(t, filepath.Join(root, "photo.jpg"), []byte("jpeg"))
	sidecar := writeFile(t, filepath.Join(root, "photo.xmp"), []byte(
		`<d xmlns:GCamera="http://ns.google.com/photos/1.0/camera/" GCamera:MotionPhoto="1"
		    xmlns:GPano="http://ns.google.com/photos/1.0/panorama/" GPano:ProjectionType="Equirectangular"/>`))
	first := LocalSidecarHydration(media)
	want := []SidecarField{{"motion-photo", "true"}, {"projection-type", "equirectangular"}}
	if first.Unreadable || first.Signature == "" || !slices.Equal(first.MediaFields, want) {
		t.Fatalf("initial hydration = %+v, want %v", first, want)
	}

	updated := `<d xmlns:GPano="http://ns.google.com/photos/1.0/panorama/" GPano:ProjectionType="cylindrical"/>`
	if err := os.WriteFile(sidecar, []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	next := LocalSidecarHydration(media)
	want = []SidecarField{{"projection-type", "cylindrical"}}
	if next.Unreadable || next.Signature == first.Signature || !slices.Equal(next.MediaFields, want) {
		t.Fatalf("refreshed hydration = %+v, want %v", next, want)
	}
}

func TestLocalSidecarHydrationOversizeIsUnreadable(t *testing.T) {
	root := t.TempDir()
	media := writeFile(t, filepath.Join(root, "photo.jpg"), []byte("jpeg"))
	writeFile(t, filepath.Join(root, "photo.xmp"), make([]byte, 2<<20))
	if got := LocalSidecarHydration(media); !got.Unreadable {
		t.Fatalf("oversize sidecar = %+v, want Unreadable", got)
	}
}

func TestLocalSidecarHydrationAndExtractLocalPlaceRoundTrip(t *testing.T) {
	root := t.TempDir()
	media := writeFile(t, filepath.Join(root, "Trip", "photo.jpg"), []byte("not-a-gps-jpeg"))
	xmpPacket := []byte(`<x:xmpmeta xmlns:x="adobe:ns:meta/">
<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/" photoshop:City="Kyoto, Japan"/>
</rdf:RDF></x:xmpmeta>`)
	writeFile(t, filepath.Join(root, "Trip", "photo.xmp"), xmpPacket)

	sidecar := LocalSidecarHydration(media)
	if sidecar.Unreadable || sidecar.Signature == "" {
		t.Fatalf("LocalSidecarHydration: %+v", sidecar)
	}
	var gotSidecarPlace string
	for _, f := range sidecar.MediaFields {
		if f.Name == "place" {
			gotSidecarPlace = f.Text
		}
	}
	if gotSidecarPlace != "Kyoto, Japan" {
		t.Fatalf("LocalSidecarHydration place = %q, want %q", gotSidecarPlace, "Kyoto, Japan")
	}

	extracted, err := New().ExtractLocal(context.Background(), imageMediaClass, root, media)
	if err != nil {
		t.Fatalf("ExtractLocal: %v", err)
	}
	if got, _ := extracted.Fields["place"].(string); got != "Kyoto, Japan" {
		t.Fatalf("ExtractLocal Fields[place] = %q, want %q", got, "Kyoto, Japan")
	}
	var foundLoc bool
	for _, ent := range extracted.Entities {
		if ent.Kind == "location" && ent.Title == "Kyoto, Japan" {
			foundLoc = true
		}
	}
	if !foundLoc {
		t.Fatalf("ExtractLocal Entities = %+v, want location entity %q", extracted.Entities, "Kyoto, Japan")
	}
}

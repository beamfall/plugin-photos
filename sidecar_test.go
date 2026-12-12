package photos

import (
	"os"
	"path/filepath"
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

func TestLocalSidecarHydrationOversizeIsUnreadable(t *testing.T) {
	root := t.TempDir()
	media := writeFile(t, filepath.Join(root, "photo.jpg"), []byte("jpeg"))
	writeFile(t, filepath.Join(root, "photo.xmp"), make([]byte, 2<<20))
	if got := LocalSidecarHydration(media); !got.Unreadable {
		t.Fatalf("oversize sidecar = %+v, want Unreadable", got)
	}
}

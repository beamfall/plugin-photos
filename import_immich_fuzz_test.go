package photos

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// FuzzImmichStreamMatchesParse feeds arbitrary album exports to both Immich
// readers. Neither may panic, every item must be a usable collection
// membership, and when the streaming reader and the in-memory reader both
// accept a document they must produce the same items.
func FuzzImmichStreamMatchesParse(f *testing.F) {
	for _, seed := range []string{
		immichFixture,
		`null`, ``, `[]`, `{}`, `[null,{"albumName":"Empty","assets":null}]`,
		`[{"albumName":" A ","assets":[{"id":" 1 "},{"originalPath":" /p "},{"externalPath":"/e"},{}]}]`,
		`[{"AlbumName":"Upper","Assets":[{"ID":"x"}]}]`,
		`[{"albumName":"A","assets":[{"id":"1"}],"assets":[{"id":"2"}]}]`,
		`[{"albumName":"A","albumName":"B","assets":[{"id":"1"}]}]`,
		`[{"albumName":"A","assets":[{"id":"1"}]}] []`,
		`[{"albumName":"A","extra":[{"assets":[{"id":"z"}]},[[{}]]],"assets":[{"id":"1"}]}]`,
		`[1]`, `[{"assets":3}]`, `[{"albumName":3}]`,
	} {
		f.Add([]byte(seed))
	}
	path := filepath.Join(f.TempDir(), "albums.json")
	f.Fuzz(func(t *testing.T, data []byte) {
		items, perr := ParseImmichJSON(bytes.NewReader(data))
		for _, it := range items {
			if !it.CollectionMember.Present || it.CollectionMember.Name == "" ||
				it.CollectionMember.Name != strings.TrimSpace(it.CollectionMember.Name) ||
				it.CollectionMember.Position < 0 || (it.Path == "" && len(it.ExternalIDs) == 0) {
				t.Fatalf("unusable item %+v", it)
			}
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		source := NewImmichSource(path)
		streamed, serr := collectImmichStream(source)
		if perr != nil || serr != nil {
			return
		}
		if len(streamed) == 0 && len(items) == 0 {
			return
		}
		if !reflect.DeepEqual(streamed, items) {
			t.Fatalf("streamed items differ from ParseImmichJSON:\nstream=%#v\nparse =%#v", streamed, items)
		}
	})
}

// TestImmichStreamKeyMatchingFollowsEncodingJSON pins two divergences the
// fuzz seeds found: the streaming reader matched keys case-sensitively where
// encoding/json does not, and it emitted every repeated assets array where
// encoding/json keeps only the last.
func TestImmichStreamKeyMatchingFollowsEncodingJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "albums.json")
	upper := `[{"AlbumName":"Upper","ASSETS":[{"ID":"x"}]}]`
	if err := os.WriteFile(path, []byte(upper), 0o600); err != nil {
		t.Fatal(err)
	}
	want, err := ParseImmichJSON(strings.NewReader(upper))
	if err != nil || len(want) != 1 {
		t.Fatalf("ParseImmichJSON = %v, %v; want one item", want, err)
	}
	got, err := collectImmichStream(NewImmichSource(path))
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("stream = %#v, %v; want %#v", got, err, want)
	}

	repeated := `[{"albumName":"A","assets":[{"id":"1"}],"assets":[{"id":"2"}]}]`
	if err := os.WriteFile(path, []byte(repeated), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := collectImmichStream(NewImmichSource(path)); err == nil {
		t.Fatalf("stream accepted a repeated assets key: %#v", got)
	}
}

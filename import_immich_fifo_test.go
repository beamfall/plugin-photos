//go:build darwin || linux

package photos

import (
	"path/filepath"
	"syscall"
	"testing"
)

func TestImmichRejectsFIFOWithoutWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "albums.json")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if f, err := openImmichImport(path); err == nil {
		_ = f.Close()
		t.Fatal("accepted a FIFO as an Immich export")
	}
	if _, err := NewImmichSource(path).Items(t.Context()); err == nil { //nolint:staticcheck // deliberate SDK 0.x compatibility assertion
		t.Fatal("Items() accepted a FIFO as an Immich export")
	}
	if _, err := collectImmichStream(NewImmichSource(path)); err == nil {
		t.Fatal("Stream() accepted a FIFO as an Immich export")
	}
}

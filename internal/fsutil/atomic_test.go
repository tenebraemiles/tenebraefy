package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileAtomicCreatesAndReplaces(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "data.json")
	if err := WriteFileAtomic(p, []byte("first")); err != nil {
		t.Fatalf("first write: %v", err)
	}
	got, err := os.ReadFile(p)
	if err != nil || string(got) != "first" {
		t.Fatalf("got %q (%v), want first", got, err)
	}

	if err := WriteFileAtomic(p, []byte("second")); err != nil {
		t.Fatalf("second write: %v", err)
	}
	got, err = os.ReadFile(p)
	if err != nil || string(got) != "second" {
		t.Fatalf("got %q (%v), want second", got, err)
	}
}

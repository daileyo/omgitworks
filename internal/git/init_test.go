package git

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestInit_CreatesRepository(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "nested", "my-repo")

	var out bytes.Buffer
	if err := Init(dest, &out); err != nil {
		t.Fatalf("Init returned unexpected error: %v (output: %s)", err, out.String())
	}

	if _, err := os.Stat(filepath.Join(dest, ".git")); err != nil {
		t.Errorf("expected a git repository at %s: %v", dest, err)
	}
	if out.Len() == 0 {
		t.Error("expected git's output to be streamed to out")
	}
}

func TestInit_FailsWhenDestinationIsAFile(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "occupied")
	if err := os.WriteFile(dest, []byte("x"), 0644); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}

	if err := Init(dest, nil); err == nil {
		t.Error("expected an error when the destination is a file")
	}
}

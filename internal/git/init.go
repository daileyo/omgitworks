package git

import (
	"context"
	"fmt"
	"io"
	"os/exec"
)

// Init creates a new, empty git repository at destPath, creating the directory
// if it does not exist. Git's own output is streamed to out; pass nil to
// discard it.
func Init(destPath string, out io.Writer) error {
	// "--" stops a path beginning with "-" from being read as a git option.
	cmd := exec.CommandContext(context.Background(), "git", "init", "--", destPath)
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git init failed: %w", err)
	}
	return nil
}

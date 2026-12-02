package git

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// Clone clones the repository at url into destPath. Git's own output,
// including its progress meter, is streamed to out so a long clone is not
// silent; pass nil to discard it.
func Clone(url, destPath string, out io.Writer) error {
	// "--" stops a URL beginning with "-" from being read as a git option.
	cmd := exec.CommandContext(context.Background(), "git", "clone", "--", url, destPath)
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git clone failed: %w", err)
	}
	return nil
}

// RepoNameFromURL derives the directory name git clone would use for url: the
// last path component, without a trailing ".git". It understands URLs
// (https://host/org/repo.git), scp-style addresses (git@host:org/repo.git),
// and local paths. An empty string means no name could be derived.
func RepoNameFromURL(url string) string {
	name := strings.TrimSpace(url)
	name = strings.TrimRight(name, "/\\")
	name = strings.TrimSuffix(name, ".git")
	name = strings.TrimRight(name, "/\\")
	if i := strings.LastIndexAny(name, "/\\:"); i >= 0 {
		name = name[i+1:]
	}
	if name == "." || name == ".." {
		return ""
	}
	return name
}

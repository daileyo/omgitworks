package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/daileyo/omgitworks/internal/config"
)

// setupCloneSource creates a local repository to clone from, so the tests need
// no network. The returned path serves as the clone URL.
func setupCloneSource(t *testing.T, name string) string {
	t.Helper()
	return setupExternalRepo(t, name)
}

// localGitConfig reads a key from a repository's local git config, returning
// "" when it is unset.
func localGitConfig(t *testing.T, repoPath, key string) string {
	t.Helper()
	cmd := exec.Command("git", "config", "--local", "--get", key)
	cmd.Dir = repoPath
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// addCloneProfile stores a profile in the workspace configuration.
func addCloneProfile(t *testing.T, profile config.Profile) {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	cfg.Profiles = append(cfg.Profiles, profile)
	if err := config.Save(cfg); err != nil {
		t.Fatalf("failed to save config: %v", err)
	}
}

func TestRunClone_ClonesIntoWorkspaceAndTracks(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	source := setupCloneSource(t, "my-repo")

	if err := runClone(source, cloneOptions{}, io.Discard); err != nil {
		t.Fatalf("runClone returned unexpected error: %v", err)
	}

	dest := filepath.Join(workspaceDir, "my-repo")
	if _, err := os.Stat(filepath.Join(dest, ".git")); err != nil {
		t.Fatalf("expected a git repository at %s: %v", dest, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "README.md")); err != nil {
		t.Errorf("expected cloned content at %s: %v", dest, err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	if len(cfg.Repositories) != 1 {
		t.Fatalf("expected 1 repository, got %d", len(cfg.Repositories))
	}
	repo := cfg.Repositories[0]
	if repo.Name != "my-repo" {
		t.Errorf("expected name 'my-repo', got %q", repo.Name)
	}
	if repo.Path != dest {
		t.Errorf("expected path %q, got %q", dest, repo.Path)
	}
	if repo.RemoteURL != source {
		t.Errorf("expected remote URL %q, got %q", source, repo.RemoteURL)
	}
	if len(repo.Tags) != 0 {
		t.Errorf("expected no tags, got %v", repo.Tags)
	}
	// Without -u the clone keeps git's default identity: nothing local is set.
	if got := localGitConfig(t, dest, "user.email"); got != "" {
		t.Errorf("expected no local user.email without -u, got %q", got)
	}
	if repo.UserSource == config.UserSourceLocal {
		t.Errorf("expected a non-local user source without -u, got %q", repo.UserSource)
	}
}

func TestRunClone_StripsDotGitFromName(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	source := setupCloneSource(t, "svc.git")

	if err := runClone(source, cloneOptions{}, io.Discard); err != nil {
		t.Fatalf("runClone returned unexpected error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(workspaceDir, "svc", ".git")); err != nil {
		t.Errorf("expected clone at <workspace>/svc: %v", err)
	}
}

func TestRunClone_AddsTags(t *testing.T) {
	setupWorkspace(t)
	source := setupCloneSource(t, "my-repo")

	opts := cloneOptions{tags: []string{"backend", " go ", "backend"}}
	if err := runClone(source, opts, io.Discard); err != nil {
		t.Fatalf("runClone returned unexpected error: %v", err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	want := []string{"backend", "go"}
	if got := cfg.Repositories[0].Tags; !reflect.DeepEqual(got, want) {
		t.Errorf("expected tags %v, got %v", want, got)
	}
}

func TestRunClone_AssignsUserProfile(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	source := setupCloneSource(t, "my-repo")
	addCloneProfile(t, config.Profile{Name: "work", GitName: "Work Person", Email: "work@example.com"})

	if err := runClone(source, cloneOptions{profile: "work"}, io.Discard); err != nil {
		t.Fatalf("runClone returned unexpected error: %v", err)
	}

	dest := filepath.Join(workspaceDir, "my-repo")
	if got := localGitConfig(t, dest, "user.name"); got != "Work Person" {
		t.Errorf("expected local user.name 'Work Person', got %q", got)
	}
	if got := localGitConfig(t, dest, "user.email"); got != "work@example.com" {
		t.Errorf("expected local user.email 'work@example.com', got %q", got)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	repo := cfg.Repositories[0]
	if repo.User != "Work Person" || repo.Email != "work@example.com" {
		t.Errorf("expected stored identity Work Person <work@example.com>, got %s <%s>", repo.User, repo.Email)
	}
	if repo.UserSource != config.UserSourceLocal {
		t.Errorf("expected user source %q, got %q", config.UserSourceLocal, repo.UserSource)
	}
}

func TestRunClone_UnknownProfileFailsBeforeCloning(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	source := setupCloneSource(t, "my-repo")

	if err := runClone(source, cloneOptions{profile: "nope"}, io.Discard); err == nil {
		t.Fatal("expected an error for an unknown profile")
	}

	if _, err := os.Lstat(filepath.Join(workspaceDir, "my-repo")); !os.IsNotExist(err) {
		t.Errorf("nothing should be cloned when the profile is unknown (stat err: %v)", err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	if len(cfg.Repositories) != 0 {
		t.Errorf("expected no tracked repositories, got %d", len(cfg.Repositories))
	}
}

func TestRunClone_EmptyTagFails(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	source := setupCloneSource(t, "my-repo")

	if err := runClone(source, cloneOptions{tags: []string{"  "}}, io.Discard); err == nil {
		t.Fatal("expected an error for an empty tag")
	}
	if _, err := os.Lstat(filepath.Join(workspaceDir, "my-repo")); !os.IsNotExist(err) {
		t.Errorf("nothing should be cloned when a tag is empty (stat err: %v)", err)
	}
}

func TestRunClone_ExistingDestinationFails(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	source := setupCloneSource(t, "my-repo")

	dest := filepath.Join(workspaceDir, "my-repo")
	if err := os.MkdirAll(dest, 0755); err != nil {
		t.Fatalf("failed to create destination: %v", err)
	}

	err := runClone(source, cloneOptions{}, io.Discard)
	if err == nil {
		t.Fatal("expected an error when the destination exists")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Errorf("expected an 'already exists' error, got: %v", err)
	}

	cfg, loadErr := config.Load()
	if loadErr != nil {
		t.Fatalf("failed to load config: %v", loadErr)
	}
	if len(cfg.Repositories) != 0 {
		t.Errorf("expected no tracked repositories, got %d", len(cfg.Repositories))
	}
}

func TestRunClone_CloneFailureTracksNothing(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	if err := runClone(missing, cloneOptions{}, io.Discard); err == nil {
		t.Fatal("expected an error when the source cannot be cloned")
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	if len(cfg.Repositories) != 0 {
		t.Errorf("expected no tracked repositories, got %d", len(cfg.Repositories))
	}
	if _, err := os.Stat(filepath.Join(workspaceDir, "does-not-exist", ".git")); err == nil {
		t.Error("no repository should exist after a failed clone")
	}
}

func TestRunClone_WorkspaceNotInitialized(t *testing.T) {
	withTempHome(t)

	if err := runClone("https://example.com/org/repo.git", cloneOptions{}, io.Discard); err == nil {
		t.Fatal("expected an error when the workspace is not initialized")
	}
}

func TestCloneCmd_Flags(t *testing.T) {
	for name, short := range map[string]string{"tag": "t", "user": "u"} {
		flag := cloneCmd.Flags().Lookup(name)
		if flag == nil {
			t.Fatalf("clone should have a --%s flag", name)
		}
		if flag.Shorthand != short {
			t.Errorf("--%s shorthand = %q, want %q", name, flag.Shorthand, short)
		}
	}
}

// TestCloneCmd_Help renders help through the root command, as 'omgw clone -h'
// and 'omgw clone --help' do, and checks it has the sections every other
// command's help has.
func TestCloneCmd_Help(t *testing.T) {
	for _, flag := range []string{"-h", "--help"} {
		t.Run(flag, func(t *testing.T) {
			var buf bytes.Buffer
			rootCmd.SetOut(&buf)
			rootCmd.SetArgs([]string{"clone", flag})
			defer func() {
				rootCmd.SetOut(nil)
				rootCmd.SetArgs(nil)
				// Cobra records the parsed help flag on the command.
				_ = cloneCmd.Flags().Set("help", "false")
			}()

			if err := rootCmd.Execute(); err != nil {
				t.Fatalf("clone %s returned unexpected error: %v", flag, err)
			}

			out := buf.String()
			for _, want := range []string{
				"Clone a git repository into the workspace",
				"Examples:\n  omgw clone ",
				"Usage:\n  omgitworks clone <repository> [flags]",
				"Flags:\n",
				"-h, --help",
				"-t, --tag",
				"-u, --user",
			} {
				if !strings.Contains(out, want) {
					t.Errorf("clone %s help is missing %q:\n%s", flag, want, out)
				}
			}
		})
	}
}

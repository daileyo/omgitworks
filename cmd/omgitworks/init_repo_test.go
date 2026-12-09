package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/daileyo/omgitworks/internal/config"
)

// resetInitFlags restores the init flags after a test that ran the command
// through cobra, which leaves parsed values on the package-level variables.
func resetInitFlags(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		for _, name := range []string{"repo", "omgw", "user", "path", "help"} {
			flag := initCmd.Flags().Lookup(name)
			_ = flag.Value.Set(flag.DefValue)
			flag.Changed = false
		}
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetArgs(nil)
	})
}

// executeInit runs 'init' through the root command, as the shell does.
func executeInit(t *testing.T, args ...string) error {
	t.Helper()
	resetInitFlags(t)
	rootCmd.SetOut(io.Discard)
	rootCmd.SetErr(io.Discard)
	rootCmd.SetArgs(append([]string{"init"}, args...))
	return rootCmd.Execute()
}

func loadConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	return cfg
}

func TestRunInitRepo_CreatesInWorkspaceAndTracks(t *testing.T) {
	workspaceDir := setupWorkspace(t)

	var gitOut bytes.Buffer
	if err := runInitRepo("my-new-repo", initRepoOptions{}, &gitOut); err != nil {
		t.Fatalf("runInitRepo returned unexpected error: %v", err)
	}

	dest := filepath.Join(workspaceDir, "my-new-repo")
	if _, err := os.Stat(filepath.Join(dest, ".git")); err != nil {
		t.Fatalf("expected a git repository at %s: %v", dest, err)
	}
	if gitOut.Len() == 0 {
		t.Error("expected git's init output to be passed through")
	}

	cfg := loadConfig(t)
	if len(cfg.Repositories) != 1 {
		t.Fatalf("expected 1 tracked repository, got %d", len(cfg.Repositories))
	}
	repo := cfg.Repositories[0]
	if repo.Name != "my-new-repo" || repo.Path != dest {
		t.Errorf("expected my-new-repo at %s, got %s at %s", dest, repo.Name, repo.Path)
	}
	if repo.RemoteURL != "" {
		t.Errorf("a new repository has no remote, got %q", repo.RemoteURL)
	}
	if got := localGitConfig(t, dest, "user.email"); got != "" {
		t.Errorf("without -u no local identity should be set, got user.email %q", got)
	}
}

func TestRunInitRepo_AssignsUserProfile(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	addCloneProfile(t, config.Profile{Name: "personal", GitName: "Per Sonal", Email: "me@example.com"})

	if err := runInitRepo("my-new-repo", initRepoOptions{profile: "personal"}, io.Discard); err != nil {
		t.Fatalf("runInitRepo returned unexpected error: %v", err)
	}

	dest := filepath.Join(workspaceDir, "my-new-repo")
	if got := localGitConfig(t, dest, "user.name"); got != "Per Sonal" {
		t.Errorf("expected local user.name 'Per Sonal', got %q", got)
	}
	if got := localGitConfig(t, dest, "user.email"); got != "me@example.com" {
		t.Errorf("expected local user.email 'me@example.com', got %q", got)
	}

	repo := loadConfig(t).Repositories[0]
	if repo.User != "Per Sonal" || repo.Email != "me@example.com" {
		t.Errorf("expected stored identity Per Sonal <me@example.com>, got %s <%s>", repo.User, repo.Email)
	}
	if repo.UserSource != config.UserSourceLocal {
		t.Errorf("expected user source %q, got %q", config.UserSourceLocal, repo.UserSource)
	}
}

func TestRunInitRepo_UnknownProfileCreatesNothing(t *testing.T) {
	workspaceDir := setupWorkspace(t)

	if err := runInitRepo("my-new-repo", initRepoOptions{profile: "nope"}, io.Discard); err == nil {
		t.Fatal("expected an error for an unknown profile")
	}

	if _, err := os.Stat(filepath.Join(workspaceDir, "my-new-repo")); !os.IsNotExist(err) {
		t.Errorf("nothing should be created when the profile is unknown (stat err: %v)", err)
	}
	if n := len(loadConfig(t).Repositories); n != 0 {
		t.Errorf("expected 0 tracked repositories, got %d", n)
	}
}

func TestRunInitRepo_PathCreatesOutsideWorkspaceAndSymlinks(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks failed: %v", err)
	}
	// A parent that does not exist yet is created, as git init does.
	parent = filepath.Join(parent, "elsewhere")

	if err := runInitRepo("my-new-repo", initRepoOptions{parent: parent}, io.Discard); err != nil {
		t.Fatalf("runInitRepo returned unexpected error: %v", err)
	}

	dest := filepath.Join(parent, "my-new-repo")
	if _, err := os.Stat(filepath.Join(dest, ".git")); err != nil {
		t.Fatalf("expected a git repository at %s: %v", dest, err)
	}

	cfg := loadConfig(t)
	if len(cfg.Repositories) != 1 || cfg.Repositories[0].Path != dest {
		t.Fatalf("expected the repository tracked at %s, got %+v", dest, cfg.Repositories)
	}

	link := filepath.Join(workspaceDir, "my-new-repo")
	target, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("expected a symlink at %s: %v", link, err)
	}
	if target != dest {
		t.Errorf("symlink target = %s, want %s", target, dest)
	}
}

func TestRunInitRepo_RelativePathResolvesAgainstCwd(t *testing.T) {
	setupWorkspace(t)
	cwd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks failed: %v", err)
	}
	withTempWorkdir(t, cwd)

	if err := runInitRepo("my-new-repo", initRepoOptions{parent: "sub"}, io.Discard); err != nil {
		t.Fatalf("runInitRepo returned unexpected error: %v", err)
	}

	want := filepath.Join(cwd, "sub", "my-new-repo")
	if got := loadConfig(t).Repositories[0].Path; got != want {
		t.Errorf("tracked path = %s, want %s", got, want)
	}
}

func TestRunInitRepo_PathInsideWorkspaceMakesNoSymlink(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	parent := filepath.Join(workspaceDir, "group")

	if err := runInitRepo("my-new-repo", initRepoOptions{parent: parent}, io.Discard); err != nil {
		t.Fatalf("runInitRepo returned unexpected error: %v", err)
	}

	if _, err := os.Lstat(filepath.Join(workspaceDir, "my-new-repo")); !os.IsNotExist(err) {
		t.Errorf("no symlink expected for a repository inside the workspace (lstat err: %v)", err)
	}
	if got := loadConfig(t).Repositories[0].Path; got != filepath.Join(parent, "my-new-repo") {
		t.Errorf("unexpected tracked path %s", got)
	}
}

func TestRunInitRepo_SymlinkSpotTakenCreatesNothing(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	if err := os.Mkdir(filepath.Join(workspaceDir, "my-new-repo"), 0755); err != nil {
		t.Fatalf("failed to create directory: %v", err)
	}
	parent := t.TempDir()

	err := runInitRepo("my-new-repo", initRepoOptions{parent: parent}, io.Discard)
	if err == nil {
		t.Fatal("expected an error when the workspace already has an entry with that name")
	}
	if _, statErr := os.Stat(filepath.Join(parent, "my-new-repo")); !os.IsNotExist(statErr) {
		t.Errorf("nothing should be created (stat err: %v)", statErr)
	}
}

func TestRunInitRepo_ExistingPlainDirectoryIsInitialized(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	dest := filepath.Join(workspaceDir, "my-new-repo")
	if err := os.Mkdir(dest, 0755); err != nil {
		t.Fatalf("failed to create directory: %v", err)
	}
	keep := filepath.Join(dest, "notes.txt")
	if err := os.WriteFile(keep, []byte("keep me"), 0644); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}

	if err := runInitRepo("my-new-repo", initRepoOptions{}, io.Discard); err != nil {
		t.Fatalf("runInitRepo returned unexpected error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dest, ".git")); err != nil {
		t.Errorf("expected a git repository at %s: %v", dest, err)
	}
	if data, err := os.ReadFile(keep); err != nil || string(data) != "keep me" {
		t.Errorf("existing files must be left alone (data %q, err %v)", data, err)
	}
}

func TestRunInitRepo_ExistingRepositoryFails(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	dest := filepath.Join(workspaceDir, "my-new-repo")
	createInitTestRepo(t, dest)

	err := runInitRepo("my-new-repo", initRepoOptions{}, io.Discard)
	if err == nil {
		t.Fatal("expected an error when the destination is already a repository")
	}
	if !strings.Contains(err.Error(), "omgw add") {
		t.Errorf("error should point to 'omgw add', got: %v", err)
	}
	if n := len(loadConfig(t).Repositories); n != 0 {
		t.Errorf("expected 0 tracked repositories, got %d", n)
	}
}

func TestRunInitRepo_ExistingFileFails(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	if err := os.WriteFile(filepath.Join(workspaceDir, "my-new-repo"), []byte("x"), 0644); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}

	if err := runInitRepo("my-new-repo", initRepoOptions{}, io.Discard); err == nil {
		t.Fatal("expected an error when the destination is a file")
	}
}

func TestRunInitRepo_RejectsBadNames(t *testing.T) {
	workspaceDir := setupWorkspace(t)

	for _, name := range []string{"", ".", "..", "a/b", `a\b`, "/abs/path", "~/projects", "~", "-x"} {
		t.Run(name, func(t *testing.T) {
			if err := runInitRepo(name, initRepoOptions{}, io.Discard); err == nil {
				t.Errorf("expected an error for name %q", name)
			}
		})
	}

	entries, err := os.ReadDir(workspaceDir)
	if err != nil {
		t.Fatalf("failed to read workspace: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("nothing should be created for rejected names, found %d entries", len(entries))
	}
}

// A path as the name is what the old 'omgw init <directory>' looked like, so
// the error has to say where that behavior went.
func TestRunInitRepo_PathAsNamePointsToOmgwFlag(t *testing.T) {
	setupWorkspace(t)

	err := runInitRepo("~/projects", initRepoOptions{}, io.Discard)
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"--omgw", "-p"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error should mention %q, got: %v", want, err)
		}
	}
}

func TestRunInitRepo_WorkspaceNotInitialized(t *testing.T) {
	withTempHome(t)
	cwd := t.TempDir()
	withTempWorkdir(t, cwd)

	if err := runInitRepo("my-new-repo", initRepoOptions{}, io.Discard); err == nil {
		t.Fatal("expected an error when the workspace is not initialized")
	}
	if _, err := os.Stat(filepath.Join(cwd, "my-new-repo")); !os.IsNotExist(err) {
		t.Errorf("nothing should be created without a workspace (stat err: %v)", err)
	}
}

func TestInitCmd_Flags(t *testing.T) {
	for name, short := range map[string]string{"repo": "", "omgw": "", "user": "u", "path": "p"} {
		flag := initCmd.Flags().Lookup(name)
		if flag == nil {
			t.Fatalf("init should have a --%s flag", name)
		}
		if flag.Shorthand != short {
			t.Errorf("--%s shorthand = %q, want %q", name, flag.Shorthand, short)
		}
	}
}

func TestInitCmd_DefaultCreatesRepository(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	addCloneProfile(t, config.Profile{Name: "personal", GitName: "Per Sonal", Email: "me@example.com"})

	if err := executeInit(t, "my-new-repo", "-u", "personal"); err != nil {
		t.Fatalf("init returned unexpected error: %v", err)
	}

	dest := filepath.Join(workspaceDir, "my-new-repo")
	if got := localGitConfig(t, dest, "user.email"); got != "me@example.com" {
		t.Errorf("expected local user.email 'me@example.com', got %q", got)
	}
	if cfg := loadConfig(t); cfg.Workspace != workspaceDir || len(cfg.Repositories) != 1 {
		t.Errorf("expected the workspace unchanged with 1 repository, got %s with %d", cfg.Workspace, len(cfg.Repositories))
	}
}

func TestInitCmd_RepoFlagCreatesRepository(t *testing.T) {
	workspaceDir := setupWorkspace(t)
	parent := t.TempDir()

	if err := executeInit(t, "--repo", "my-new-repo", "-p", parent); err != nil {
		t.Fatalf("init --repo returned unexpected error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(parent, "my-new-repo", ".git")); err != nil {
		t.Errorf("expected a git repository under %s: %v", parent, err)
	}
	if _, err := os.Lstat(filepath.Join(workspaceDir, "my-new-repo")); err != nil {
		t.Errorf("expected a symlink in the workspace: %v", err)
	}
}

func TestInitCmd_OmgwFlagInitializesWorkspace(t *testing.T) {
	withTempHome(t)
	workspaceDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks failed: %v", err)
	}
	createInitTestRepo(t, filepath.Join(workspaceDir, "existing"))

	if err := executeInit(t, "--omgw", workspaceDir); err != nil {
		t.Fatalf("init --omgw returned unexpected error: %v", err)
	}

	cfg := loadConfig(t)
	if cfg.Workspace != workspaceDir {
		t.Errorf("workspace = %s, want %s", cfg.Workspace, workspaceDir)
	}
	if len(cfg.Repositories) != 1 || cfg.Repositories[0].Name != "existing" {
		t.Errorf("expected the existing repository to be discovered, got %+v", cfg.Repositories)
	}
	// --omgw must not create a repository out of its directory argument.
	if _, err := os.Stat(filepath.Join(workspaceDir, ".git")); !os.IsNotExist(err) {
		t.Errorf("init --omgw must not run git init (stat err: %v)", err)
	}
}

func TestInitCmd_RejectsConflictingFlags(t *testing.T) {
	tests := map[string][]string{
		"repo with omgw": {"--repo", "--omgw"},
		"omgw with user": {"--omgw", "-u", "personal"},
		"omgw with path": {"--omgw", "-p", "/tmp/x"},
	}
	for name, args := range tests {
		t.Run(name, func(t *testing.T) {
			withTempHome(t)
			withTempWorkdir(t, t.TempDir())

			if err := executeInit(t, args...); err == nil {
				t.Fatalf("expected an error for %v", args)
			}
			if exists, _ := config.Exists(); exists {
				t.Errorf("no workspace should be initialized for %v", args)
			}
		})
	}
}

// Before --omgw existed, a bare 'omgw init' initialized the workspace. It must
// not do that silently any more, and it must not create anything either.
func TestInitCmd_BareInitWithoutWorkspaceFails(t *testing.T) {
	withTempHome(t)
	cwd := t.TempDir()
	withTempWorkdir(t, cwd)

	if err := executeInit(t); err == nil {
		t.Fatal("expected an error for a bare init with no workspace")
	}
	if exists, _ := config.Exists(); exists {
		t.Error("a bare init must not initialize the workspace")
	}
	if _, err := os.Stat(filepath.Join(cwd, ".git")); !os.IsNotExist(err) {
		t.Errorf("a bare init must not create a repository (stat err: %v)", err)
	}
}

func TestInitCmd_Help(t *testing.T) {
	resetInitFlags(t)
	var buf bytes.Buffer
	rootCmd.SetOut(&buf)
	rootCmd.SetArgs([]string{"init", "--help"})

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("init --help returned unexpected error: %v", err)
	}

	out := buf.String()
	for _, want := range []string{"Usage:", "Examples:", "Flags:", "--repo", "--omgw", "--user", "--path"} {
		if !strings.Contains(out, want) {
			t.Errorf("help output missing %q:\n%s", want, out)
		}
	}
}

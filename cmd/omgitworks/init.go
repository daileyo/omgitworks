package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/daileyo/omgitworks/internal/config"
	"github.com/daileyo/omgitworks/internal/discovery"
	"github.com/daileyo/omgitworks/internal/git"
)

// Flags for the init subcommand.
var (
	initRepoMode bool
	initOmgwMode bool
	initUser     string
	initPath     string
)

// initCmd is the Cobra subcommand for creating a repository or, with --omgw,
// initializing the workspace.
var initCmd = &cobra.Command{
	Use:   "init <name>",
	Short: "Create a new git repository and track it",
	Long: `Create a new, empty git repository and add it to the workspace, in one step.

The repository is created at <workspace>/<name> with git init. With -p, it is
created at <path>/<name> instead and still added to the workspace; a symlink
to it is placed in the workspace directory, as 'omgw add' does.

With -u, the named user profile is assigned to the new repository, setting
user.name and user.email in its local git config. Without -u, the repository
keeps git's default identity (your global or includeIf configuration).

--repo names this behavior explicitly; it is the default.

With --omgw, init sets up the omgw workspace itself instead: it scans
[directory] (default: the current directory) for existing git repositories
and creates the workspace configuration. Run this once before anything else.

Examples:
  omgw init my-new-repo                   # Create <workspace>/my-new-repo and track it
  omgw init my-new-repo -u personal       # Create it and assign the personal profile
  omgw init my-new-repo -p ~/elsewhere    # Create ~/elsewhere/my-new-repo and track it
  omgw init --repo my-new-repo            # Same as the first example, spelled out
  omgw init --omgw                        # Initialize the workspace in the current directory
  omgw init --omgw ~/projects             # Initialize the workspace in a specific directory`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		arg := ""
		if len(args) > 0 {
			arg = args[0]
		}
		if initOmgwMode {
			if initUser != "" || initPath != "" {
				return fmt.Errorf("--user/-u and --path/-p apply to creating a repository and cannot be used with --omgw")
			}
			return runInitWorkspace(arg)
		}
		return runInitRepo(arg, initRepoOptions{profile: initUser, parent: initPath}, os.Stderr)
	},
}

func init() {
	rootCmd.AddCommand(initCmd)
	initCmd.Flags().BoolVar(&initRepoMode, "repo", false, "Create a new repository and track it (default)")
	initCmd.Flags().BoolVar(&initOmgwMode, "omgw", false, "Initialize the omgw workspace instead of creating a repository")
	initCmd.Flags().StringVarP(&initUser, "user", "u", "", "User profile to assign (default: git's default identity)")
	initCmd.Flags().StringVarP(&initPath, "path", "p", "", "Directory to create the repository in (default: the workspace)")
	initCmd.MarkFlagsMutuallyExclusive("repo", "omgw")
	_ = initCmd.MarkFlagDirname("path")
	_ = initCmd.RegisterFlagCompletionFunc("user", func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return completeProfileNames(toComplete)
	})
}

// initRepoOptions carries the init flags so runInitRepo can be called without
// cobra.
type initRepoOptions struct {
	profile string // user profile to assign; empty keeps git's default identity
	parent  string // directory to create the repository in; empty means the workspace
}

// runInitRepo implements 'init' in its default --repo mode: it creates a new
// git repository named name and tracks it. Everything that can be checked is
// checked before anything is created. gitOut receives git's init output.
func runInitRepo(name string, opts initRepoOptions, gitOut io.Writer) error {
	exists, err := config.Exists()
	if err != nil {
		return fmt.Errorf("failed to check workspace status: %w", err)
	}
	if !exists {
		fmt.Fprintln(os.Stderr, "Error: workspace not initialized")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "omgw init creates a new repository inside an omgw workspace.")
		fmt.Fprintln(os.Stderr, "To set up the workspace first, navigate to your projects directory and run:")
		fmt.Fprintln(os.Stderr, "  omgw init --omgw")
		return fmt.Errorf("workspace not initialized")
	}

	if err := validateNewRepoName(name); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load workspace configuration: %w", err)
	}

	var profile *config.Profile
	if opts.profile != "" {
		profile, err = lookupProfile(cfg, opts.profile)
		if err != nil {
			return err
		}
	}

	parent := cfg.Workspace
	if opts.parent != "" {
		parent, err = filepath.Abs(opts.parent)
		if err != nil {
			return fmt.Errorf("failed to resolve path %s: %w", opts.parent, err)
		}
	}
	destPath := filepath.Join(parent, name)

	if err := checkNewRepoDestination(destPath); err != nil {
		return err
	}

	// A repository outside the workspace gets a symlink at <workspace>/<name>.
	// Make sure that spot is free before creating anything.
	external := !isInsideWorkspace(cfg, destPath)
	if external {
		symlinkPath := filepath.Join(cfg.Workspace, name)
		if _, err := os.Lstat(symlinkPath); err == nil {
			return fmt.Errorf("%s already exists in the workspace; choose another name", symlinkPath)
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("failed to check %s: %w", symlinkPath, err)
		}
	}

	if err := git.Init(destPath, gitOut); err != nil {
		return err
	}

	if err := trackNewRepository(cfg, destPath, nil, profile); err != nil {
		return fmt.Errorf("created %s but %w", destPath, err)
	}

	symlinkCreated := false
	if external {
		symlinkCreated, err = createSymlinkIfExternal(cfg, destPath, name)
		if err != nil {
			// Non-fatal: the repository exists and is tracked by its real path.
			fmt.Fprintf(os.Stderr, "Warning: %v\n", err)
		}
	}

	if err := config.Save(cfg); err != nil {
		return fmt.Errorf("created %s but failed to save configuration: %w", destPath, err)
	}

	fmt.Printf("Created %s at %s and added it to the workspace.\n", name, destPath)
	if profile != nil {
		fmt.Printf("  user: %s (%s <%s>)\n", profile.Name, profile.GitName, profile.Email)
	}
	if symlinkCreated {
		fmt.Printf("  symlink: %s → %s\n", filepath.Join(cfg.Workspace, name), destPath)
	}

	return nil
}

// validateNewRepoName rejects names that are not a single directory name. A
// path given as the name is the likeliest mistake: before --omgw existed,
// 'omgw init <directory>' initialized the workspace there.
func validateNewRepoName(name string) error {
	if name == "" {
		return fmt.Errorf("a repository name is required: omgw init <name>\n\nTo initialize the omgw workspace instead, run: omgw init --omgw [directory]")
	}
	if name == "." || name == ".." || strings.HasPrefix(name, "~") || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("%q is a path, not a repository name\n\nTo create a repository somewhere other than the workspace: omgw init <name> -p <directory>\nTo initialize the omgw workspace in a directory:           omgw init --omgw <directory>", name)
	}
	if strings.HasPrefix(name, "-") {
		return fmt.Errorf("repository name %q must not start with '-'", name)
	}
	return nil
}

// checkNewRepoDestination makes sure destPath can become a new repository: it
// must be absent, or a directory that is not already a git repository.
func checkNewRepoDestination(destPath string) error {
	info, err := os.Stat(destPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to check destination %s: %w", destPath, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s already exists and is not a directory", destPath)
	}
	if _, err := os.Lstat(filepath.Join(destPath, ".git")); err == nil {
		return fmt.Errorf("%s is already a git repository; use 'omgw add %s' to track it", destPath, destPath)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("failed to check destination %s: %w", destPath, err)
	}
	return nil
}

// isInsideWorkspace reports whether path is the workspace directory or lies
// under it.
func isInsideWorkspace(cfg *config.Config, path string) bool {
	workspacePath := filepath.Clean(cfg.Workspace)
	path = filepath.Clean(path)
	return path == workspacePath || strings.HasPrefix(path, workspacePath+string(filepath.Separator))
}

// runInitWorkspace implements 'init --omgw': it initializes the omgw workspace.
// dir is the directory to initialize (empty string means current directory).
func runInitWorkspace(dir string) error {
	// Guard: if a workspace is already initialized, notify and exit cleanly
	exists, err := config.Exists()
	if err != nil {
		return fmt.Errorf("failed to check workspace status: %w", err)
	}
	if exists {
		cfg, err := config.Load()
		if err != nil {
			return fmt.Errorf("failed to load workspace configuration: %w", err)
		}
		fmt.Fprintf(os.Stderr, "Workspace already initialized at: %s\n", cfg.Workspace)
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "To create a new repository: gws init <name>")
		fmt.Fprintln(os.Stderr, "To add more repositories:   gws add")
		fmt.Fprintln(os.Stderr, "To re-scan the workspace:   gws refresh")
		return nil
	}

	// Resolve workspace path
	var absPath string
	if dir == "" || dir == "." {
		absPath, err = os.Getwd()
		if err != nil {
			return fmt.Errorf("failed to resolve current directory: %w", err)
		}
	} else {
		absPath, err = filepath.Abs(dir)
		if err != nil {
			return fmt.Errorf("failed to resolve directory path: %w", err)
		}
	}

	// Scan for repositories
	result, err := discovery.Scan(absPath)
	if err != nil {
		return fmt.Errorf("failed to scan workspace: %w", err)
	}

	// Display scan errors if any
	if len(result.Errors) > 0 {
		fmt.Fprintf(os.Stderr, "Warning: %d errors occurred during scanning:\n", len(result.Errors))
		for i, scanErr := range result.Errors {
			if i < 5 {
				fmt.Fprintf(os.Stderr, "  - %v\n", scanErr)
			}
		}
		if len(result.Errors) > 5 {
			fmt.Fprintf(os.Stderr, "  ... and %d more errors\n", len(result.Errors)-5)
		}
	}

	// Create and save configuration
	cfg := config.New(absPath)
	cfg.Repositories = result.Repositories

	// Detect git user configuration for discovered repos
	userDetectedCount := detectUserForRepos(cfg.Repositories)

	// Sync profiles from detected repo users
	syncProfilesFromRepos(cfg)

	if err := config.Save(cfg); err != nil {
		return fmt.Errorf("failed to save configuration: %w", err)
	}

	fmt.Printf("Initialized workspace at: %s\n", absPath)
	fmt.Printf("Found %d %s.\n", result.Count, pluralize(result.Count, "repository", "repositories"))
	if userDetectedCount > 0 {
		fmt.Printf("Repositories with user configuration: %d\n", userDetectedCount)
	}
	warnMissingEmail(os.Stderr, cfg.Repositories)

	return nil
}

func pluralize(count int, singular, plural string) string {
	if count == 1 {
		return singular
	}
	return plural
}

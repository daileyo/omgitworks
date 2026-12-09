package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/daileyo/omgitworks/internal/config"
	"github.com/daileyo/omgitworks/internal/git"
	"github.com/daileyo/omgitworks/internal/user"
)

// Flags for the clone subcommand.
var (
	cloneTags []string
	cloneUser string
)

var cloneCmd = &cobra.Command{
	Use:   "clone <repository>",
	Short: "Clone a repository into the workspace and track it",
	Long: `Clone a git repository into the workspace directory and add it to the
workspace, in one step.

The repository is cloned to <workspace>/<name>, where <name> is taken from the
repository URL the same way git clone does.

With -t, the new repository is tagged. Repeat -t to add several tags.

With -u, the named user profile is assigned to the new repository, setting
user.name and user.email in its local git config. Without -u, the repository
keeps git's default identity (your global or includeIf configuration).

Examples:
  omgw clone git@github.com:org/my-repo.git                      # Clone into the workspace and track it
  omgw clone https://github.com/org/my-repo.git -t backend       # Clone and tag
  omgw clone git@github.com:org/my-repo.git -u work              # Clone and assign the work profile
  omgw clone git@github.com:org/my-repo.git -t backend -u work   # Tag and assign together
  omgw clone git@github.com:org/my-repo.git -t backend -t go     # Several tags`,
	Args: cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		return runClone(args[0], cloneOptions{tags: cloneTags, profile: cloneUser}, os.Stderr)
	},
}

func init() {
	rootCmd.AddCommand(cloneCmd)
	cloneCmd.Flags().StringArrayVarP(&cloneTags, "tag", "t", nil, "Tag to add to the cloned repository (repeatable)")
	cloneCmd.Flags().StringVarP(&cloneUser, "user", "u", "", "User profile to assign (default: git's default identity)")
	cloneCmd.ValidArgsFunction = func(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	_ = cloneCmd.RegisterFlagCompletionFunc("user", func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return completeProfileNames(toComplete)
	})
	_ = cloneCmd.RegisterFlagCompletionFunc("tag", func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return completeAllTags(toComplete)
	})
}

// cloneOptions carries the clone flags so runClone can be called without cobra.
type cloneOptions struct {
	tags    []string
	profile string
}

// runClone implements 'clone'. Everything that can be checked without the
// network is checked first, so a bad tag, an unknown profile, or an occupied
// destination fails before anything is downloaded. gitOut receives git's
// clone output.
func runClone(url string, opts cloneOptions, gitOut io.Writer) error {
	exists, err := config.Exists()
	if err != nil {
		return fmt.Errorf("failed to check workspace status: %w", err)
	}
	if !exists {
		fmt.Fprintln(os.Stderr, "Error: workspace not initialized")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Run omgw init --omgw first to create a workspace.")
		return fmt.Errorf("workspace not initialized")
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load workspace configuration: %w", err)
	}

	tags, err := normalizeCloneTags(opts.tags)
	if err != nil {
		return err
	}

	var profile *config.Profile
	if opts.profile != "" {
		profile, err = lookupProfile(cfg, opts.profile)
		if err != nil {
			return err
		}
	}

	repoName := git.RepoNameFromURL(url)
	if repoName == "" {
		return fmt.Errorf("cannot determine a repository name from %q", url)
	}

	destPath := filepath.Join(cfg.Workspace, repoName)
	if _, err := os.Lstat(destPath); err == nil {
		return fmt.Errorf("%s already exists; use 'omgw add %s' to track an existing repository", destPath, destPath)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("failed to check destination %s: %w", destPath, err)
	}

	if err := git.Clone(url, destPath, gitOut); err != nil {
		return err
	}

	if err := trackNewRepository(cfg, destPath, tags, profile); err != nil {
		return fmt.Errorf("cloned to %s but %w", destPath, err)
	}

	if err := config.Save(cfg); err != nil {
		return fmt.Errorf("cloned to %s but failed to save configuration: %w", destPath, err)
	}

	fmt.Printf("Cloned %s to %s and added it to the workspace.\n", repoName, destPath)
	if len(tags) > 0 {
		fmt.Printf("  tags: %s\n", strings.Join(tags, ", "))
	}
	if profile != nil {
		fmt.Printf("  user: %s (%s <%s>)\n", profile.Name, profile.GitName, profile.Email)
	}

	return nil
}

// trackNewRepository appends the freshly created repository at path to cfg,
// records the identity git resolves for it exactly as 'add' does, and, when
// profile is non-nil, assigns that profile to the repository's local git
// config. The caller saves cfg.
func trackNewRepository(cfg *config.Config, path string, tags []string, profile *config.Profile) error {
	newRepo, err := buildRepository(path)
	if err != nil {
		return fmt.Errorf("failed to read repository metadata: %w", err)
	}
	if tags != nil {
		newRepo.Tags = tags
	}

	singleRepo := []config.Repository{*newRepo}
	detectUserForRepos(singleRepo, cfg.Profiles)
	cfg.Repositories = append(cfg.Repositories, singleRepo[0])
	syncProfilesFromRepos(cfg)
	repo := &cfg.Repositories[len(cfg.Repositories)-1]

	if profile != nil {
		if err := user.AssignLocal(path, *profile); err != nil {
			return fmt.Errorf("failed to assign profile '%s': %w", profile.Name, err)
		}
		repo.User = profile.GitName
		repo.Email = profile.Email
		repo.SigningEnabled = profile.SignCommits
		repo.UserSource = config.UserSourceLocal
	}

	return nil
}

// normalizeCloneTags trims the -t values, rejects empty ones, and drops
// duplicates while keeping the order they were given in.
func normalizeCloneTags(raw []string) ([]string, error) {
	tags := []string{}
	seen := make(map[string]bool, len(raw))
	for _, tag := range raw {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			return nil, fmt.Errorf("tag must not be empty")
		}
		if !seen[tag] {
			seen[tag] = true
			tags = append(tags, tag)
		}
	}
	return tags, nil
}

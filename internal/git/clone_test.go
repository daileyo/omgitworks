package git

import "testing"

func TestRepoNameFromURL(t *testing.T) {
	tests := []struct {
		url  string
		want string
	}{
		{"https://github.com/org/my-repo.git", "my-repo"},
		{"https://github.com/org/my-repo", "my-repo"},
		{"https://github.com/org/my-repo/", "my-repo"},
		{"https://github.com/org/my-repo.git/", "my-repo"},
		{"git@github.com:org/my-repo.git", "my-repo"},
		{"git@github.com:my-repo.git", "my-repo"},
		{"ssh://git@host:2222/org/my-repo.git", "my-repo"},
		{"/srv/git/my-repo.git", "my-repo"},
		{"../my-repo", "my-repo"},
		{"my-repo", "my-repo"},
		{"  https://github.com/org/my-repo.git  ", "my-repo"},
		{"", ""},
		{"/", ""},
		{"..", ""},
	}

	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			if got := RepoNameFromURL(tt.url); got != tt.want {
				t.Errorf("RepoNameFromURL(%q) = %q, want %q", tt.url, got, tt.want)
			}
		})
	}
}

package repocontracts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPackageSyncPublishesReleaseChecksums(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("package publishing runs on a Unix runner")
	}
	tmp := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(tmp, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("HOMEBREW_TAP_GITHUB_TOKEN", "")

	run := func(name string, args ...string) string {
		t.Helper()
		output, err := exec.Command(name, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s failed: %v\n%s", name, err, output)
		}
		return string(output)
	}

	tap := filepath.Join(tmp, "tap.git")
	run("git", "init", "--bare", "--initial-branch=main", tap)
	run("git", "config", "--global", "url.file://"+tap+".insteadOf", "https://github.com/example-org/dev-tools.git")

	// Supply the release download locally. The script still clones, commits and pushes with Git.
	sums := strings.Repeat("a", 64) + "  dev-vault_1.2.3_darwin_arm64.tar.gz\n" +
		strings.Repeat("b", 64) + "  dev-vault_1.2.3_darwin_amd64.tar.gz\n" +
		strings.Repeat("c", 64) + "  dev-vault_1.2.3_windows_amd64.zip\n"
	fixture := filepath.Join(tmp, "checksums.txt")
	if err := os.WriteFile(fixture, []byte(sums), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHECKSUMS_FIXTURE", fixture)
	t.Setenv("PATH", tmp+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(tmp, "gh"), []byte("#!/bin/sh\nset -eu\n[ \"$1 $2\" = 'release download' ]\nfor dest do :; done\ncp \"$CHECKSUMS_FIXTURE\" \"$dest/checksums.txt\"\n"), 0700); err != nil {
		t.Fatal(err)
	}

	syncTap := func() {
		run("bash", "../../scripts/update-package-repos.sh", "--repo", "example-org/dev-vault", "--tag", "v1.2.3", "--tap", "example-org/dev-tools")
	}
	syncTap()
	formula := run("git", "--git-dir", tap, "show", "main:Formula/dev-vault.rb")
	scoop := run("git", "--git-dir", tap, "show", "main:bucket/dev-vault.json")
	for _, digest := range []string{strings.Repeat("a", 64), strings.Repeat("b", 64)} {
		if !strings.Contains(formula, digest) {
			t.Error("Homebrew formula missing release checksum")
		}
	}
	if !strings.Contains(scoop, strings.Repeat("c", 64)) {
		t.Error("Scoop manifest missing release checksum")
	}
	syncTap()
	if commits := run("git", "--git-dir", tap, "rev-list", "--count", "main"); strings.TrimSpace(commits) != "1" {
		t.Fatalf("republishing the same release created %s commits", strings.TrimSpace(commits))
	}
}

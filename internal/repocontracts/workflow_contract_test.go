package repocontracts_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestSetupGoUsesGoModVersion(t *testing.T) {
	t.Parallel()

	for _, workflow := range []string{
		".github/workflows/ci.yml",
		".github/workflows/release.yml",
	} {
		t.Run(workflow, func(t *testing.T) {
			t.Parallel()

			var config struct {
				Jobs map[string]struct {
					Steps []struct {
						Uses string
						With map[string]string
					}
				}
			}
			if err := yaml.Unmarshal(readRepoFile(t, workflow), &config); err != nil {
				t.Fatal(err)
			}

			found := false
			for job, spec := range config.Jobs {
				for _, step := range spec.Steps {
					if !strings.HasPrefix(step.Uses, "actions/setup-go@") {
						continue
					}
					found = true
					if step.With["go-version-file"] != "go.mod" || step.With["go-version"] != "" {
						t.Errorf("%s must configure setup-go to read the version from go.mod", job)
					}
				}
			}
			if !found {
				t.Error("workflow does not configure actions/setup-go")
			}
		})
	}
}

func readRepoFile(t *testing.T, relativePath string) []byte {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	content, err := os.ReadFile(filepath.Join(repoRoot, relativePath))
	if err != nil {
		t.Fatalf("read %s: %v", relativePath, err)
	}

	return content
}

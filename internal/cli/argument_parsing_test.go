package cli

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bsmartlabs/dev-vault/internal/config"
)

func TestBatchUsageErrorsBeforeManifestLoad(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.json")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"pull"}, "no secrets specified"},
		{[]string{"push", "--all", "sample-dev"}, "cannot use --all"},
	} {
		var stderr bytes.Buffer
		code := Run(append([]string{"dev-vault", "--config", missing}, tc.args...), io.Discard, &stderr, DefaultDependencies("", "", "", func(config.Config, string) (SecretAPI, error) {
			t.Fatal("unexpected provider access")
			return nil, nil
		}))
		if code != 2 || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%v: exit %d, stderr %q", tc.args, code, stderr.String())
		}
	}
}

func TestHelpTopicWithGlobalFlags(t *testing.T) {
	var byFlag, byCommand, stderr bytes.Buffer
	if code := Run([]string{"dev-vault", "push", "--help"}, &byFlag, &stderr, Dependencies{}); code != 0 {
		t.Fatalf("push --help: exit %d", code)
	}
	for _, args := range [][]string{
		{"dev-vault", "--profile", "example", "help", "push", "--config", "missing.json"},
		{"dev-vault", "help", "push", "-help"},
	} {
		byCommand.Reset()
		if code := Run(args, &byCommand, &stderr, Dependencies{}); code != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, stderr.String())
		}
		description, _, hasUsage := strings.Cut(byCommand.String(), "Usage:")
		if byFlag.String() != byCommand.String() || !hasUsage || !strings.Contains(description, "--create-missing") {
			t.Fatalf("%v did not include the full push help", args)
		}
	}
}

func TestSingleDashHelpAsOptionValue(t *testing.T) {
	cfgPath := writeConfig(t, t.TempDir(), `{"organization_id":"org","project_id":"proj","region":"fr-par"}`)
	for _, argv := range [][]string{
		{"--profile", "-help", "list", "--name-contains", "-help"},
		{"list", "--name-contains", "-help", "--profile", "-help"},
	} {
		api := newFakeSecretAPI()
		api.AddSecret("proj", "sample-help-dev", "/", SecretTypeOpaque)
		var stdout, stderr bytes.Buffer
		var profile string
		code := Run(append([]string{"dev-vault", "--config", cfgPath}, argv...), &stdout, &stderr, baseDeps(func(_ config.Config, selected string) (SecretAPI, error) {
			profile = selected
			return api, nil
		}))
		if code != 0 || profile != "-help" || !strings.Contains(stdout.String(), "sample-help-dev") {
			t.Errorf("%v: exit %d, selected profile %q, stderr %q", argv, code, profile, stderr.String())
		}
	}
}

func TestSingleDashHelpAfterEndOfOptions(t *testing.T) {
	var stderr bytes.Buffer
	code := Run([]string{"dev-vault", "list", "--", "-help"}, io.Discard, &stderr, Dependencies{})
	if code != 2 || !strings.HasSuffix(strings.TrimSpace(stderr.String()), ": -help") {
		t.Fatalf("expected literal positional argument, exit %d, stderr %q", code, stderr.String())
	}
}

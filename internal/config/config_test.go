package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bsmartlabs/dev-vault/internal/mapping"
	"github.com/bsmartlabs/dev-vault/internal/secretcontract"
)

func TestFindConfigPath(t *testing.T) {
	t.Run("EmptyStartDir", func(t *testing.T) {
		_, err := FindConfigPath("")
		if err == nil {
			t.Fatalf("expected error")
		}
	})

	t.Run("NotFound", func(t *testing.T) {
		dir := t.TempDir()
		_, err := FindConfigPath(dir)
		if err == nil {
			t.Fatalf("expected error")
		}
	})

	t.Run("AbsErrorViaMissingCwd", func(t *testing.T) {
		deps := defaultConfigDeps
		deps.abs = func(string) (string, error) { return "", errors.New("boom") }
		_, err := findConfigPath(".", deps)
		if err == nil {
			t.Fatalf("expected error")
		}
		if !strings.Contains(err.Error(), "abs startDir") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("NearestConfigDirectoryStopsDiscovery", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, DefaultConfigName), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		child := filepath.Join(root, "subproject")
		if err := os.MkdirAll(filepath.Join(child, DefaultConfigName), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := FindConfigPath(child); err == nil {
			t.Fatal("unexpected fallback to parent project")
		}
	})

	t.Run("PropagatesStatError", func(t *testing.T) {
		deps := defaultConfigDeps
		deps.statFile = func(string) (os.FileInfo, error) { return nil, os.ErrPermission }
		if _, err := findConfigPath(t.TempDir(), deps); !errors.Is(err, os.ErrPermission) {
			t.Fatal("expected config discovery to report the permission failure")
		}
	})

	t.Run("FindsUpwards", func(t *testing.T) {
		root := t.TempDir()
		cfgPath := filepath.Join(root, DefaultConfigName)
		if err := os.WriteFile(cfgPath, []byte(`{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x","mode":"pull"}}}`), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		nested := filepath.Join(root, "a", "b", "c")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatalf("mkdir nested: %v", err)
		}
		found, err := FindConfigPath(nested)
		if err != nil {
			t.Fatalf("expected config, got error: %v", err)
		}
		if found != cfgPath {
			t.Fatalf("expected %s, got %s", cfgPath, found)
		}
	})
}

func TestLoad(t *testing.T) {
	t.Run("EmptyStartDir", func(t *testing.T) {
		_, err := Load("", "")
		if err == nil {
			t.Fatalf("expected error")
		}
	})

	t.Run("EmptyStartDirWithAbsoluteExplicitPath", func(t *testing.T) {
		dir := t.TempDir()
		cfgPath := filepath.Join(dir, DefaultConfigName)
		if err := os.WriteFile(cfgPath, []byte(`{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x","mode":"pull"}}}`), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		loaded, err := Load("", cfgPath)
		if err != nil {
			t.Fatalf("expected absolute explicit path to load without startDir, got %v", err)
		}
		if loaded.Path != cfgPath {
			t.Fatalf("expected path %s, got %s", cfgPath, loaded.Path)
		}
	})

	t.Run("EmptyStartDirWithRelativeExplicitPath", func(t *testing.T) {
		_, err := Load("", DefaultConfigName)
		if err == nil {
			t.Fatal("expected startDir error for relative explicit path")
		}
		if !strings.Contains(err.Error(), "startDir is empty") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("ExplicitRelative", func(t *testing.T) {
		dir := t.TempDir()
		cfgPath := filepath.Join(dir, DefaultConfigName)
		if err := os.WriteFile(cfgPath, []byte(`{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x","mode":"pull"}}}`), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		loaded, err := Load(dir, DefaultConfigName)
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if loaded.Root != dir {
			t.Fatalf("expected root %s, got %s", dir, loaded.Root)
		}
		if loaded.Path != cfgPath {
			t.Fatalf("expected path %s, got %s", cfgPath, loaded.Path)
		}
	})

	t.Run("InvalidJSON", func(t *testing.T) {
		dir := t.TempDir()
		cfgPath := filepath.Join(dir, DefaultConfigName)
		if err := os.WriteFile(cfgPath, []byte(`{`), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		_, err := Load(dir, cfgPath)
		if err == nil {
			t.Fatalf("expected error")
		}
	})

	t.Run("UnknownField", func(t *testing.T) {
		dir := t.TempDir()
		cfgPath := filepath.Join(dir, DefaultConfigName)
		if err := os.WriteFile(cfgPath, []byte(`{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x"}},"nope":1}`), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		_, err := Load(dir, cfgPath)
		if err == nil {
			t.Fatalf("expected error")
		}
	})

	t.Run("TrailingJSONRejected", func(t *testing.T) {
		dir := t.TempDir()
		cfgPath := filepath.Join(dir, DefaultConfigName)
		payload := `{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x"}}}{"extra":true}`
		if err := os.WriteFile(cfgPath, []byte(payload), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		_, err := Load(dir, cfgPath)
		if err == nil {
			t.Fatalf("expected error")
		}
		if !strings.Contains(err.Error(), "trailing data") {
			t.Fatalf("expected trailing data error, got %v", err)
		}
	})

	t.Run("TrailingJSONSyntaxErrorRejected", func(t *testing.T) {
		dir := t.TempDir()
		cfgPath := filepath.Join(dir, DefaultConfigName)
		payload := `{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x"}}}{`
		if err := os.WriteFile(cfgPath, []byte(payload), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		_, err := Load(dir, cfgPath)
		if err == nil {
			t.Fatalf("expected error")
		}
		if !strings.Contains(err.Error(), "trailing data") {
			t.Fatalf("expected trailing data error, got %v", err)
		}
	})

	t.Run("ValidationErrors", func(t *testing.T) {
		cases := []struct {
			name    string
			json    string
			wantSub string
		}{
			{"MissingOrg", `{"project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x"}}}`, "organization_id"},
			{"MissingProject", `{"organization_id":"o","region":"fr-par","mapping":{"a-dev":{"file":"x"}}}`, "project_id"},
			{"MissingRegion", `{"organization_id":"o","project_id":"p","mapping":{"a-dev":{"file":"x"}}}`, "region"},
			{"MissingMapping", `{"organization_id":"o","project_id":"p","region":"fr-par"}`, "mapping"},
			{"EmptyMapping", `{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{}}`, "mapping is empty"},
			{"NonDevKey", `{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a":{"file":"x"}}}`, "must end with -dev"},
			{"EmptyFile", `{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":""}}}`, "missing required field: file"},
			{"AbsFile", `{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"/tmp/x"}}}`, "file must be relative"},
			{"BadFormat", `{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x","format":"nope"}}}`, "invalid format"},
			{"BadPath", `{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x","path":"nope"}}}`, "path must start"},
			{"MissingMode", `{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x"}}}`, "missing required field: mode"},
			{"BadMode", `{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x","mode":"nope"}}}`, "invalid mode"},
			{"BadType", `{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x","mode":"pull","type":"nope"}}}`, "invalid type"},
			{"BadTypeWhitespace", `{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x","mode":"pull","type":"opaque "}}}`, "invalid type"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				cfgPath := filepath.Join(dir, DefaultConfigName)
				if err := os.WriteFile(cfgPath, []byte(tc.json), 0o644); err != nil {
					t.Fatalf("write config: %v", err)
				}
				_, err := Load(dir, cfgPath)
				if err == nil {
					t.Fatalf("expected error")
				}
				if !strings.Contains(err.Error(), tc.wantSub) {
					t.Fatalf("expected error containing %q, got %v", tc.wantSub, err)
				}
			})
		}
	})

	t.Run("SkipModeIsAccepted", func(t *testing.T) {
		dir := t.TempDir()
		cfgPath := filepath.Join(dir, DefaultConfigName)
		if err := os.WriteFile(cfgPath, []byte(`{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x","mode":"skip"}}}`), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		loaded, err := Load(dir, cfgPath)
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if loaded.Cfg.Mapping["a-dev"].Mode != mapping.ModeSkip {
			t.Fatalf("expected mode skip, got %q", loaded.Cfg.Mapping["a-dev"].Mode)
		}
	})

	t.Run("DefaultsApplied", func(t *testing.T) {
		dir := t.TempDir()
		cfgPath := filepath.Join(dir, DefaultConfigName)
		if err := os.WriteFile(cfgPath, []byte(`{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x","mode":"pull"}}}`), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		loaded, err := Load(dir, cfgPath)
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		ent := loaded.Cfg.Mapping["a-dev"]
		if ent.Format != mapping.FormatRaw || ent.Path != "/" || ent.Mode != mapping.ModePull {
			t.Fatalf("normalization not applied: %+v", ent)
		}
	})

	t.Run("DiscoverySuccess", func(t *testing.T) {
		root := t.TempDir()
		cfgPath := filepath.Join(root, DefaultConfigName)
		if err := os.WriteFile(cfgPath, []byte(`{"organization_id":"o","project_id":"p","region":"fr-par","mapping":{"a-dev":{"file":"x","mode":"pull"}}}`), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		nested := filepath.Join(root, "a", "b")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatalf("mkdir nested: %v", err)
		}
		loaded, err := Load(nested, "")
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if loaded.Path != cfgPath {
			t.Fatalf("expected %s, got %s", cfgPath, loaded.Path)
		}
	})

	t.Run("DiscoveryNotFound", func(t *testing.T) {
		dir := t.TempDir()
		_, err := Load(dir, "")
		if err == nil {
			t.Fatalf("expected error")
		}
		if !strings.Contains(err.Error(), "not found") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("ReadFileError", func(t *testing.T) {
		dir := t.TempDir()
		_, err := Load(dir, filepath.Join(dir, "missing.json"))
		if err == nil {
			t.Fatalf("expected error")
		}
		if !strings.Contains(err.Error(), "read config") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("AbsConfigPathErrorViaMissingCwd", func(t *testing.T) {
		deps := defaultConfigDeps
		deps.abs = func(string) (string, error) { return "", errors.New("boom") }
		_, err := loadWithDeps(".", DefaultConfigName, deps)
		if err == nil {
			t.Fatalf("expected error")
		}
		if !strings.Contains(err.Error(), "abs config path") {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestLoadProject(t *testing.T) {
	t.Run("AllowsMissingMapping", func(t *testing.T) {
		dir := t.TempDir()
		cfgPath := filepath.Join(dir, "project.json")
		if err := os.WriteFile(cfgPath, []byte(`{"organization_id":"o","project_id":"p","region":"fr-par"}`), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}

		loaded, err := LoadProject(dir, cfgPath)
		if err != nil {
			t.Fatalf("LoadProject: %v", err)
		}
		if loaded.Cfg.Mapping == nil || len(loaded.Cfg.Mapping) != 0 {
			t.Fatalf("expected empty normalized mapping, got %#v", loaded.Cfg.Mapping)
		}
	})

	t.Run("StillValidatesCoreFields", func(t *testing.T) {
		cases := []struct {
			name    string
			payload string
			want    string
		}{
			{name: "MissingOrganization", payload: `{"project_id":"p","region":"fr-par"}`, want: "organization_id"},
			{name: "MissingProject", payload: `{"organization_id":"o","region":"fr-par"}`, want: "project_id"},
			{name: "MissingRegion", payload: `{"organization_id":"o","project_id":"p"}`, want: "region"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				cfgPath := filepath.Join(dir, "project.json")
				if err := os.WriteFile(cfgPath, []byte(tc.payload), 0o644); err != nil {
					t.Fatalf("write config: %v", err)
				}
				if _, err := LoadProject(dir, cfgPath); err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("expected %s validation error, got %v", tc.want, err)
				}
			})
		}
	})
}

func TestMappingMode_Allows(t *testing.T) {
	cases := []struct {
		mode             mapping.Mode
		pull, push       bool
		supportedCommand bool
		supportedMapping bool
	}{
		{mode: mapping.ModePull, pull: true, push: false, supportedCommand: true, supportedMapping: true},
		{mode: mapping.ModePush, pull: false, push: true, supportedCommand: true, supportedMapping: true},
		{mode: mapping.ModeSkip, pull: false, push: false, supportedCommand: false, supportedMapping: true},
		{mode: mapping.Mode(""), pull: false, push: false, supportedCommand: false, supportedMapping: false},
		{mode: mapping.Mode("nope"), pull: false, push: false, supportedCommand: false, supportedMapping: false},
	}

	for _, tc := range cases {
		if tc.mode.AllowsPull() != tc.pull {
			t.Fatalf("AllowsPull mismatch for %q", tc.mode)
		}
		if tc.mode.AllowsPush() != tc.push {
			t.Fatalf("AllowsPush mismatch for %q", tc.mode)
		}
		if tc.mode.IsSupportedCommandMode() != tc.supportedCommand {
			t.Fatalf("IsSupportedCommandMode mismatch for %q", tc.mode)
		}
		if tc.mode.IsSupportedMappingMode() != tc.supportedMapping {
			t.Fatalf("IsSupportedMappingMode mismatch for %q", tc.mode)
		}
	}
	if !mapping.ModePull.AllowsCommand(mapping.ModePull) || mapping.ModePull.AllowsCommand(mapping.ModePush) {
		t.Fatal("unexpected pull mode command-allowance")
	}
	if !mapping.ModePush.AllowsCommand(mapping.ModePush) || mapping.ModePush.AllowsCommand(mapping.ModePull) {
		t.Fatal("unexpected push mode command-allowance")
	}
}

func TestDevSecretNameWrappers(t *testing.T) {
	if !secretcontract.IsDevSecretName("x-dev") {
		t.Fatal("expected x-dev to be accepted")
	}
	if secretcontract.IsDevSecretName("x-prod") {
		t.Fatal("expected x-prod to be rejected")
	}
	if err := secretcontract.ValidateDevSecretName("x-dev"); err != nil {
		t.Fatalf("expected validation success, got %v", err)
	}
	if err := secretcontract.ValidateDevSecretName("x-prod"); err == nil {
		t.Fatal("expected validation error for non-dev name")
	}
}

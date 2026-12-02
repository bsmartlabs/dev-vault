package scaleway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bsmartlabs/dev-vault/internal/config"
	"github.com/bsmartlabs/dev-vault/internal/secretprovider"
)

func TestOpen_ProfileResolution(t *testing.T) {
	const (
		projectID  = "00000000-0000-0000-0000-000000000000"
		rootKey    = "11111111-1111-1111-1111-111111111111"
		profileKey = "22222222-2222-2222-2222-222222222222"
		envKey     = "33333333-3333-3333-3333-333333333333"
	)
	for _, key := range []string{"SCW_SECRET_KEY", "SCW_TOKEN", "SCALEWAY_TOKEN", "SCALEWAY_ACCESS_KEY"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SCW_ACCESS_KEY", "SCW1234567890ABCDEFG") // gitleaks:allow
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("SCW_CONFIG_PATH", "")
	t.Setenv("SCW_PROFILE", "")

	const profiles = "secret_key: " + rootKey + "\nprofiles:\n  secondary:\n    secret_key: " + profileKey + "\n"
	for _, tc := range []struct {
		name, config, envProfile, manifestProfile, flagProfile, envSecret, want string
	}{
		{name: "EnvironmentOnly", envSecret: envKey, want: envKey},
		{name: "DefaultProfile", config: profiles, want: rootKey},
		{name: "ActiveProfile", config: profiles + "active_profile: secondary\n", want: profileKey},
		{name: "EnvironmentSelectsProfile", config: profiles + "active_profile: default\n", envProfile: "secondary", want: profileKey},
		{name: "CredentialsOverrideImplicitProfile", config: profiles, envSecret: envKey, want: envKey},
		{name: "ManifestSelectsProfile", config: profiles, envProfile: "missing", manifestProfile: "secondary", envSecret: envKey, want: profileKey},
		{name: "FlagSelectsProfile", config: profiles, manifestProfile: "missing", flagProfile: "secondary", envSecret: envKey, want: profileKey},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Auth-Token") != tc.want {
					t.Error("request did not authenticate with the selected credentials")
				}
				w.Header().Set("Content-Type", "application/json")
				if _, err := fmt.Fprint(w, `{"secrets":[],"total_count":0}`); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(server.Close)
			t.Setenv("SCW_API_URL", server.URL)
			t.Setenv("SCW_PROFILE", tc.envProfile)
			if tc.envSecret != "" {
				t.Setenv("SCW_SECRET_KEY", tc.envSecret)
			}
			if tc.config != "" {
				cfgPath := filepath.Join(t.TempDir(), "config.yaml")
				if err := os.WriteFile(cfgPath, []byte(tc.config), 0o600); err != nil {
					t.Fatal(err)
				}
				t.Setenv("SCW_CONFIG_PATH", cfgPath)
			}
			api, err := Open(config.Config{OrganizationID: projectID, ProjectID: projectID, Region: "fr-par", Profile: tc.manifestProfile}, tc.flagProfile)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			if _, err := api.ListSecrets(secretprovider.ListSecretsInput{}); err != nil {
				t.Fatalf("list: %v", err)
			}
		})
	}

	for _, tc := range []struct {
		name, profile, envProfile, project, config, envSecret, wantError string
	}{
		{name: "InvalidProject", project: "not-a-uuid", wantError: "create scaleway client"},
		{name: "ExplicitProfileMissingConfig", profile: "secondary", wantError: "load scaleway config"},
		{name: "EnvProfileMissingConfig", envProfile: "secondary", wantError: "load scaleway config"},
		{name: "MissingExplicitProfile", profile: "missing", config: profiles, wantError: "get scaleway profile"},
		{name: "NullActiveProfile", config: "profiles: {secondary: null}\nactive_profile: secondary\n", wantError: "get active scaleway profile"},
		{name: "MissingActiveProfile", config: profiles + "active_profile: missing\n", wantError: "get active scaleway profile"},
		{name: "MalformedConfig", config: "insecure: sample-invalid-value\n", wantError: "load scaleway config"},
		{name: "InvalidCredential", project: projectID, envSecret: "sample-invalid-value", wantError: "create scaleway client"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.config != "" {
				cfgPath := filepath.Join(t.TempDir(), "config.yaml")
				if err := os.WriteFile(cfgPath, []byte(tc.config), 0o600); err != nil {
					t.Fatal(err)
				}
				t.Setenv("SCW_CONFIG_PATH", cfgPath)
			}
			t.Setenv("SCW_PROFILE", tc.envProfile)
			if tc.envSecret != "" {
				t.Setenv("SCW_SECRET_KEY", tc.envSecret)
			}
			_, err := Open(config.Config{OrganizationID: projectID, ProjectID: tc.project, Region: "fr-par", Profile: tc.profile}, "")
			if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("expected %q failure", tc.wantError)
			}
			if strings.Contains(err.Error(), "sample-") {
				t.Error("configuration value included in error")
			}
		})
	}
}

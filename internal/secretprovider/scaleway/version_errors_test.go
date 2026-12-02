package scaleway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bsmartlabs/dev-vault/internal/secretprovider"
	secret "github.com/scaleway/scaleway-sdk-go/api/secret/v1beta1"
	"github.com/scaleway/scaleway-sdk-go/scw"
)

func TestVersionErrorsExcludeProviderResponseText(t *testing.T) {
	const sample = "sample-value"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		body := `{"message":"` + sample + `"}`
		if r.Method == http.MethodPost {
			body = `{"type":"invalid_arguments","details":[{"argument_name":"data","reason":"format","help_message":"` + sample + `"}]}`
		}
		if _, err := fmt.Fprint(w, body); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	client, err := scw.NewClient(scw.WithAPIURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	api := API{api: secret.NewAPI(client), region: scw.RegionFrPar}
	_, readErr := api.AccessSecretVersion(secretprovider.AccessSecretVersionInput{SecretID: "example-id", Revision: secretprovider.RevisionLatestEnabled})
	_, writeErr := api.CreateSecretVersion(secretprovider.CreateSecretVersionInput{SecretID: "example-id", Data: []byte(sample)})
	for _, result := range []struct {
		err  error
		want string
	}{
		{readErr, "400"},
		{writeErr, "invalid arguments"},
	} {
		if result.err == nil || strings.Contains(result.err.Error(), sample) || !strings.Contains(result.err.Error(), result.want) {
			t.Errorf("expected a safe version API diagnostic containing %q", result.want)
		}
	}
}

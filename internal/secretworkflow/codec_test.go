package secretworkflow

import (
	"strings"
	"testing"
)

func TestJSONToDotenv(t *testing.T) {
	dotenvPayload, err := JSONToDotenv([]byte(`{"A":"1","B":"2"}`))
	if err != nil {
		t.Fatalf("JSONToDotenv: %v", err)
	}
	rendered := string(dotenvPayload)
	if !strings.Contains(rendered, `A="1"`) || !strings.Contains(rendered, `B="2"`) {
		t.Fatalf("unexpected dotenv payload: %q", rendered)
	}
}

func TestJSONToDotenv_RejectsNonStringValue(t *testing.T) {
	if _, err := JSONToDotenv([]byte(`{"A":1}`)); err == nil {
		t.Fatal("expected error for non-string JSON value")
	}
}

func TestJSONToDotenv_RejectsUnrepresentableEntries(t *testing.T) {
	for _, input := range []string{
		`null`,
		`{"A":null}`,
		`{"invalid-key":"value"}`,
		"{\"A\":\"\xff\"}",
	} {
		if output, err := JSONToDotenv([]byte(input)); err == nil || output != nil {
			t.Error("invalid JSON mapping produced dotenv output")
		}
	}
}

func TestJSONToDotenv_InvalidPayload(t *testing.T) {
	if _, err := JSONToDotenv([]byte("not-json")); err == nil {
		t.Fatal("expected error for invalid payload")
	}
}

func TestDotenvToJSON(t *testing.T) {
	jsonPayload, err := DotenvToJSON([]byte("C=3\n"))
	if err != nil {
		t.Fatalf("DotenvToJSON: %v", err)
	}
	if !strings.Contains(string(jsonPayload), `"C":"3"`) {
		t.Fatalf("unexpected json payload: %s", string(jsonPayload))
	}
}

func TestDotenvToJSON_InvalidPayload(t *testing.T) {
	if _, err := DotenvToJSON([]byte("NOPE")); err == nil {
		t.Fatal("expected error for invalid dotenv payload")
	}
	if _, err := DotenvToJSON([]byte("KEY=\xff")); err == nil {
		t.Fatal("expected an error for a value that JSON cannot encode losslessly")
	}
}

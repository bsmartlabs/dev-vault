package secretworkflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/bsmartlabs/dev-vault/internal/dotenv"
)

func JSONToDotenv(payload []byte) ([]byte, error) {
	var entries map[string]*string
	if !utf8.Valid(payload) || json.Unmarshal(payload, &entries) != nil || entries == nil {
		return nil, errors.New("expected a UTF-8 JSON object with string values")
	}
	env := make(map[string]string, len(entries))
	for key, value := range entries {
		if !dotenv.ValidKey(key) {
			return nil, errors.New("invalid dotenv key")
		}
		if value == nil {
			return nil, errors.New("expected a string value for every dotenv key")
		}
		env[key] = *value
	}
	return dotenv.Render(env), nil
}

func DotenvToJSON(payload []byte) ([]byte, error) {
	if !utf8.Valid(payload) {
		return nil, errors.New("dotenv must be UTF-8")
	}
	env, err := dotenv.Parse(payload)
	if err != nil {
		return nil, fmt.Errorf("parse dotenv: %w", err)
	}
	return json.Marshal(env)
}

package scaleway

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"

	"github.com/bsmartlabs/dev-vault/internal/config"
	"github.com/bsmartlabs/dev-vault/internal/secretcontract"
	"github.com/bsmartlabs/dev-vault/internal/secretprovider"
	secret "github.com/scaleway/scaleway-sdk-go/api/secret/v1beta1"
	"github.com/scaleway/scaleway-sdk-go/scw"
)

func Open(cfg config.Config, profileOverride string) (secretprovider.SecretAPI, error) {
	profileName := strings.TrimSpace(profileOverride)
	if profileName == "" {
		profileName = strings.TrimSpace(cfg.Profile)
	}

	region, err := scw.ParseRegion(cfg.Region)
	if err != nil {
		return nil, fmt.Errorf("invalid region %q: %w", cfg.Region, err)
	}

	profile, err := resolveProfile(profileName)
	if err != nil {
		return nil, err
	}

	client, err := scw.NewClient(
		scw.WithProfile(profile),
		scw.WithDefaultOrganizationID(cfg.OrganizationID),
		scw.WithDefaultProjectID(cfg.ProjectID),
		scw.WithDefaultRegion(region),
	)
	if err != nil {
		// SDK validation errors can include the supplied credentials verbatim.
		return nil, errors.New("create scaleway client: check credentials and client settings")
	}

	return &API{
		api:       secret.NewAPI(client),
		region:    region,
		projectID: cfg.ProjectID,
	}, nil
}

func resolveProfile(explicitName string) (*scw.Profile, error) {
	env := scw.LoadEnvProfile()
	cfg, err := scw.LoadConfig()
	if err != nil {
		var missing *scw.ConfigFileNotFoundError
		if errors.As(err, &missing) {
			if explicitName == "" && os.Getenv(scw.ScwActiveProfileEnv) == "" && os.Getenv(scw.ScwConfigPathEnv) == "" {
				return env, nil
			}
			return nil, fmt.Errorf("load scaleway config: %w", err)
		}
		return nil, fmt.Errorf("load scaleway config %q: check file permissions and YAML syntax", scw.GetConfigPath())
	}

	// The SDK dereferences named profiles, including null YAML entries.
	maps.DeleteFunc(cfg.Profiles, func(_ string, p *scw.Profile) bool { return p == nil })
	if explicitName != "" {
		profile, err := cfg.GetProfile(explicitName)
		if err != nil {
			return nil, fmt.Errorf("get scaleway profile %q: %w", explicitName, err)
		}
		return scw.MergeProfiles(env, profile), nil
	}
	profile, err := cfg.GetActiveProfile()
	if err != nil {
		return nil, fmt.Errorf("get active scaleway profile: %w", err)
	}
	return scw.MergeProfiles(profile, env), nil
}

type API struct {
	api       scalewaySecretSDK
	region    scw.Region
	projectID string
}

type scalewaySecretSDK interface {
	ListSecrets(req *secret.ListSecretsRequest, opts ...scw.RequestOption) (*secret.ListSecretsResponse, error)
	AccessSecretVersion(req *secret.AccessSecretVersionRequest, opts ...scw.RequestOption) (*secret.AccessSecretVersionResponse, error)
	CreateSecret(req *secret.CreateSecretRequest, opts ...scw.RequestOption) (*secret.Secret, error)
	CreateSecretVersion(req *secret.CreateSecretVersionRequest, opts ...scw.RequestOption) (*secret.SecretVersion, error)
}

func (s *API) ListSecrets(req secretprovider.ListSecretsInput) ([]secretprovider.SecretRecord, error) {
	listReq := &secret.ListSecretsRequest{
		Region:               s.region,
		ProjectID:            scw.StringPtr(s.projectID),
		ScheduledForDeletion: false,
	}
	if req.Type != "" {
		secretType, err := toScalewaySecretType(req.Type)
		if err != nil {
			return nil, err
		}
		listReq.Type = secretType
	}
	if req.Name != "" {
		listReq.Name = scw.StringPtr(req.Name)
	}
	if req.Path != "" {
		listReq.Path = scw.StringPtr(req.Path)
	}

	resp, err := s.api.ListSecrets(listReq, scw.WithAllPages())
	if err != nil {
		return nil, fmt.Errorf("scaleway list secrets: %w", err)
	}
	out := make([]secretprovider.SecretRecord, 0, len(resp.Secrets))
	for _, item := range resp.Secrets {
		if item == nil {
			continue
		}
		out = append(out, secretprovider.SecretRecord{
			ID:        item.ID,
			ProjectID: item.ProjectID,
			Name:      item.Name,
			Path:      item.Path,
			Type:      secretprovider.SecretType(item.Type),
		})
	}
	return out, nil
}

func (s *API) AccessSecretVersion(req secretprovider.AccessSecretVersionInput) (*secretprovider.SecretVersionRecord, error) {
	resp, err := s.api.AccessSecretVersion(&secret.AccessSecretVersionRequest{
		Region:   s.region,
		SecretID: req.SecretID,
		Revision: string(req.Revision),
	})
	if err != nil {
		return nil, versionRequestError("access secret version", err)
	}
	return &secretprovider.SecretVersionRecord{
		SecretID: resp.SecretID,
		Revision: resp.Revision,
		Data:     resp.Data,
		Type:     secretprovider.SecretType(resp.Type),
	}, nil
}

func (s *API) CreateSecret(req secretprovider.CreateSecretInput) (*secretprovider.SecretRecord, error) {
	secretType, err := toScalewaySecretType(req.Type)
	if err != nil {
		return nil, err
	}
	path := req.Path
	if path == "" {
		path = "/"
	}

	resp, err := s.api.CreateSecret(&secret.CreateSecretRequest{
		Region:      s.region,
		ProjectID:   s.projectID,
		Name:        req.Name,
		Tags:        []string{},
		Description: nil,
		Type:        secretType,
		Path:        scw.StringPtr(path),
		Protected:   false,
		KeyID:       nil,
	})
	if err != nil {
		return nil, fmt.Errorf("scaleway create secret: %w", err)
	}
	return &secretprovider.SecretRecord{
		ID:        resp.ID,
		ProjectID: resp.ProjectID,
		Name:      resp.Name,
		Path:      resp.Path,
		Type:      secretprovider.SecretType(resp.Type),
	}, nil
}

func (s *API) CreateSecretVersion(req secretprovider.CreateSecretVersionInput) (*secretprovider.SecretVersionRecord, error) {
	resp, err := s.api.CreateSecretVersion(&secret.CreateSecretVersionRequest{
		Region:          s.region,
		SecretID:        req.SecretID,
		Data:            req.Data,
		Description:     req.Description,
		DisablePrevious: req.DisablePrevious,
	})
	if err != nil {
		return nil, versionRequestError("create secret version", err)
	}
	return &secretprovider.SecretVersionRecord{
		SecretID: resp.SecretID,
		Revision: resp.Revision,
		Status:   string(resp.Status),
	}, nil
}

// Validation messages and response bodies for version requests can contain payload bytes.
func versionRequestError(operation string, err error) error {
	switch e := err.(type) {
	case *scw.ResponseError:
		return fmt.Errorf("scaleway %s: HTTP %d", operation, e.StatusCode)
	case *scw.InvalidArgumentsError:
		return fmt.Errorf("scaleway %s: invalid arguments", operation)
	case scw.SdkError:
		return fmt.Errorf("scaleway %s failed (%T)", operation, e)
	default:
		return fmt.Errorf("scaleway %s: request failed", operation)
	}
}

func toScalewaySecretType(name secretprovider.SecretType) (secret.SecretType, error) {
	switch name {
	case secretcontract.TypeOpaque:
		return secret.SecretTypeOpaque, nil
	case secretcontract.TypeCertificate:
		return secret.SecretTypeCertificate, nil
	case secretcontract.TypeKeyValue:
		return secret.SecretTypeKeyValue, nil
	case secretcontract.TypeBasicCreds:
		return secret.SecretTypeBasicCredentials, nil
	case secretcontract.TypeDatabaseCreds:
		return secret.SecretTypeDatabaseCredentials, nil
	case secretcontract.TypeSSHKey:
		return secret.SecretTypeSSHKey, nil
	default:
		return "", fmt.Errorf("invalid secret type %q", name)
	}
}

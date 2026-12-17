package config

import (
	"context"
	PermitErrors "github.com/permitio/permit-golang/pkg/errors"
	"github.com/permitio/permit-golang/pkg/openapi"
)

// Deprecated: use permit.WithScope of v2 instead, or permit.Client.WithScope for another scope of a
// built client. See https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-1.
type PermitContext struct {
	APIKeyLevel   APIKeyLevel
	ProjectId     string
	EnvironmentId string
}

// Deprecated: use permit.WithScope of v2 instead, or permit.Client.WithScope for another scope of a
// built client. See https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-1.
type PermitContextInterface interface {
	// Deprecated: use permit.WithScope of v2 instead, or permit.Client.WithScope for another scope
	// of a built client. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-1.
	SetPermitContext(project string, environment string, apiKeyLevel APIKeyLevel)
	// Deprecated: use permit.Client.Scope of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-2.
	GetProject() string
	// Deprecated: use permit.Client.Scope of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-2.
	GetEnvironment() string
	// Deprecated: use permit.Client.Scope of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-2.
	GetContext() *PermitContext
}

// Deprecated: use permit.WithScope of v2 instead, or permit.Client.WithScope for another scope of a
// built client. See https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-1.
func (p *PermitContext) SetPermitContext(project string, environment string, apiKeyLevel APIKeyLevel) {
	p.ProjectId = project
	p.EnvironmentId = environment
	p.APIKeyLevel = apiKeyLevel
}

// Deprecated: use permit.Client.Scope of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-2.
func (p *PermitContext) GetContext() *PermitContext {
	return p
}

// Deprecated: use permit.Client.Scope of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-2.
func (p *PermitContext) GetEnvironment() string {
	return p.EnvironmentId
}

// Deprecated: use permit.Client.Scope of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-2.
func (p *PermitContext) GetProject() string {
	return p.ProjectId
}

// Deprecated: use permit.Client.Scope of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-2.
func PermitContextFactory(ctx context.Context, client *openapi.APIClient, project string, environment string, isUserInput bool) (*PermitContext, error) {
	apiKeysScopeRead, httpRes, err := client.APIKeysApi.GetApiKeyScope(ctx).Execute()
	err = PermitErrors.HttpErrorHandle(err, httpRes)
	if err != nil {
		return nil, PermitErrors.NewPermitContextErrorWithCause("the API key scope request failed", err)
	}
	apiKeyLevel := GetApiKeyLevel(apiKeysScopeRead)
	if isUserInput {
		if apiKeyLevel == EnvironmentAPIKeyLevel {
			if environment == "" || project == "" {
				return nil, PermitErrors.NewPermitContextError("You initiated the Permit.io " +
					"client with an Environment level API key, " +
					"please set a context with the API key related environment and project")
			}
		}
		if apiKeyLevel == ProjectAPIKeyLevel {
			if project == "" {
				return nil, PermitErrors.NewPermitContextError("You initiated the Permit.io " +
					"client with a project API key and gave SetContext no project. Pass the " +
					"API key's project, and an environment for the methods that work in an " +
					"environment, such as Users")
			}
		}
		return NewPermitContext(apiKeyLevel, project, environment), nil
	}
	return NewPermitContext(apiKeyLevel, apiKeysScopeRead.GetProjectId(), apiKeysScopeRead.GetEnvironmentId()), nil
}

// Deprecated: use permit.WithScope of v2 instead, or permit.Client.WithScope for another scope of a
// built client. See https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-1.
func NewPermitContext(apiKeyLevel APIKeyLevel, project string, environment string) *PermitContext {
	return &PermitContext{
		APIKeyLevel:   apiKeyLevel,
		ProjectId:     project,
		EnvironmentId: environment,
	}
}

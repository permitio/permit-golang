package config

import (
	"github.com/permitio/permit-golang/pkg/models"
)

// Deprecated: not exposed in v2: tell the level of the API key from the scope that
// permit.Client.Scope of v2 returns. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-3.
type APIKeyLevel int

const (
	// Deprecated: not exposed in v2: tell the level of the API key from the scope that
	// permit.Client.Scope of v2 returns. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-3.
	NoneAPIKeyLevel APIKeyLevel = iota
	// Deprecated: not exposed in v2: tell the level of the API key from the scope that
	// permit.Client.Scope of v2 returns. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-3.
	OrganizationAPIKeyLevel
	// Deprecated: not exposed in v2: tell the level of the API key from the scope that
	// permit.Client.Scope of v2 returns. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-3.
	ProjectAPIKeyLevel
	// Deprecated: not exposed in v2: tell the level of the API key from the scope that
	// permit.Client.Scope of v2 returns. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-3.
	EnvironmentAPIKeyLevel
)

// Deprecated: not exposed in v2: tell the level of the API key from the scope that
// permit.Client.Scope of v2 returns. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-3.
func GetApiKeyLevel(scope *models.APIKeyScopeRead) APIKeyLevel {
	if scope.HasEnvironmentId() {
		return EnvironmentAPIKeyLevel
	}
	if scope.HasProjectId() {
		return ProjectAPIKeyLevel
	}
	return OrganizationAPIKeyLevel
}

package config

import (
	"net/http"
	"time"

	"go.uber.org/zap"
)

// FactsSyncTimeoutPolicy defines the possible policies for facts synchronization timeout
//
// Deprecated: use permit.SyncPolicy of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-facts-4.
type FactsSyncTimeoutPolicy string

const (
	// FactsSyncTimeoutPolicyIgnore indicates to ignore timeout and continue
	//
	// Deprecated: use permit.SyncPolicyIgnore of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-facts-4.
	FactsSyncTimeoutPolicyIgnore FactsSyncTimeoutPolicy = "ignore"
	// FactsSyncTimeoutPolicyFail indicates to fail the request when timeout is reached
	//
	// Deprecated: use permit.SyncPolicyFail of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-facts-4.
	FactsSyncTimeoutPolicyFail FactsSyncTimeoutPolicy = "fail"
)

// Deprecated: use permit.New of v2, with options, instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-3.
type PermitConfig struct {
	apiUrl                 string
	token                  *string // a pointer, so that fmt prints an address, never the API key
	pdpUrl                 string
	opaUrl                 string
	debug                  bool
	Context                *PermitContext
	Logger                 *zap.Logger
	httpClient             *http.Client
	proxyFactsViaPDP       bool
	factsSyncTimeout       *time.Duration
	factsSyncTimeoutPolicy FactsSyncTimeoutPolicy
}

// Deprecated: use permit.New of v2, with options, instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-3.
type IPermitConfig interface {
	// Deprecated: v2 has no getter for it: give the API URL to permit.WithAPIURL of v2. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-4.
	GetApiUrl() string
	// Deprecated: v2 has no getter for it: give the API key to permit.WithAPIKey of v2. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-6.
	GetToken() string
	// Deprecated: v2 has no getter for it: give the PDP URL to permit.WithPDPURL of v2. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-5.
	GetPdpUrl() string
	// Deprecated: not exposed in v2, which sends every decision to the PDP: run a PDP container,
	// and give its URL to permit.WithPDPURL of v2. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-13.
	GetOpaUrl() string
	// Deprecated: v2 has no getter for it: give a logger whose handler is at slog.LevelDebug to
	// permit.WithLogger of v2. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-logging-2.
	GetDebug() bool
	// Deprecated: use permit.Client.Scope of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-2.
	GetContext() *PermitContext
	// Deprecated: v2 has no getter for it: give the logger to permit.WithLogger of v2. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-logging-1.
	GetLogger() *zap.Logger
	// Deprecated: v2 has no getter for it: send the facts to the PDP container with
	// permit.WithFactsViaPDP of v2. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-facts-1.
	GetProxyFactsViaPDP() bool
	// Deprecated: v2 has no getter for it: give the timeout of the wait for sync to
	// permit.WithWaitForSync of v2. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-facts-5.
	GetFactsSyncTimeout() *time.Duration
	// Deprecated: v2 has no getter for it: give the policy of the wait for sync to
	// permit.WithWaitForSync of v2. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-facts-5.
	GetFactsSyncTimeoutPolicy() FactsSyncTimeoutPolicy
	// Deprecated: v2 has no getter for it: give the *http.Client to permit.WithHTTPClient of v2.
	// See https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-7.
	GetHTTPClient() *http.Client
}

// Deprecated: use permit.New of v2, with options, instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-3.
func NewPermitConfig(apiUrl string, token string, pdpUrl string, debug bool, context *PermitContext, logger *zap.Logger) *PermitConfig {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &PermitConfig{
		apiUrl:  apiUrl,
		token:   &token,
		pdpUrl:  pdpUrl,
		debug:   debug,
		Context: context,
		Logger:  logger,
	}
}

// Deprecated: v2 has no getter for it: give the API URL to permit.WithAPIURL of v2. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-4.
func (c *PermitConfig) GetApiUrl() string {
	return c.apiUrl
}

// Deprecated: v2 has no getter for it: give the API key to permit.WithAPIKey of v2. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-6.
func (c *PermitConfig) GetToken() string {
	if c.token == nil {
		return ""
	}
	return *c.token
}

// Deprecated: v2 has no getter for it: give the PDP URL to permit.WithPDPURL of v2. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-5.
func (c *PermitConfig) GetPdpUrl() string {
	return c.pdpUrl
}

// Deprecated: not exposed in v2, which sends every decision to the PDP: run a PDP container, and
// give its URL to permit.WithPDPURL of v2. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-13.
func (c *PermitConfig) GetOpaUrl() string {
	return c.opaUrl
}

// Deprecated: v2 has no getter for it: give a logger whose handler is at slog.LevelDebug to
// permit.WithLogger of v2. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-logging-2.
func (c *PermitConfig) GetDebug() bool {
	return c.debug
}

// Deprecated: use permit.Client.Scope of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-2.
func (c *PermitConfig) GetContext() *PermitContext {
	return c.Context
}

// Deprecated: v2 has no getter for it: give the logger to permit.WithLogger of v2. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-logging-1.
func (c *PermitConfig) GetLogger() *zap.Logger {
	return c.Logger
}

// Deprecated: v2 has no getter for it: send the facts to the PDP container with
// permit.WithFactsViaPDP of v2. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-facts-1.
func (c *PermitConfig) GetProxyFactsViaPDP() bool {
	return c.proxyFactsViaPDP
}

// Deprecated: v2 has no getter for it: give the timeout of the wait for sync to
// permit.WithWaitForSync of v2. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-facts-5.
func (c *PermitConfig) GetFactsSyncTimeout() *time.Duration {
	return c.factsSyncTimeout
}

// Deprecated: v2 has no getter for it: give the policy of the wait for sync to
// permit.WithWaitForSync of v2. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-facts-5.
func (c *PermitConfig) GetFactsSyncTimeoutPolicy() FactsSyncTimeoutPolicy {
	return c.factsSyncTimeoutPolicy
}

// Deprecated: v2 has no getter for it: give the *http.Client to permit.WithHTTPClient of v2. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-7.
func (c *PermitConfig) GetHTTPClient() *http.Client {
	return c.httpClient
}

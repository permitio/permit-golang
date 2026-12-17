package config

import (
	"go.uber.org/zap"
	"net/http"
	"time"
)

// Deprecated: use permit.New of v2, with options, instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-3.
type PermitBuilder struct {
	PermitConfig
}

// Deprecated: use permit.New of v2, with options, instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-3.
func NewConfigBuilder(token string) *PermitBuilder {
	factsSyncTimeout := DefaultFactsSyncTimeout
	return &PermitBuilder{
		PermitConfig: PermitConfig{
			apiUrl:           DefaultApiUrl,
			token:            &token,
			pdpUrl:           DefaultPdpUrl,
			debug:            DefaultDebugMode,
			Context:          nil,
			Logger:           nil,
			proxyFactsViaPDP: false,
			factsSyncTimeout: &factsSyncTimeout,
			httpClient:       &http.Client{Timeout: DefaultTimeout},
		},
	}
}

// Deprecated: use permit.WithFactsViaPDP of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-facts-1.
func (c *PermitConfig) WithProxyFactsViaPDP(proxyFactsViaPDP bool) *PermitConfig {
	c.proxyFactsViaPDP = proxyFactsViaPDP
	return c
}

// Deprecated: use permit.WithWaitForSync of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-facts-5.
func (c *PermitConfig) WithFactsSyncTimeout(timeout time.Duration) *PermitConfig {
	c.factsSyncTimeout = &timeout
	return c
}

// Deprecated: use permit.WithHTTPClient of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-7.
func (c *PermitConfig) WithHTTPClient(client *http.Client) *PermitConfig {
	c.httpClient = client
	return c
}

// Deprecated: use permit.WithAPIURL of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-4.
func (c *PermitConfig) WithApiUrl(apiUrl string) *PermitConfig {
	if apiUrl != "" {
		c.apiUrl = apiUrl
	}

	return c
}

// Deprecated: use permit.WithPDPURL of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-5.
func (c *PermitConfig) WithPdpUrl(pdpUrl string) *PermitConfig {
	if pdpUrl != "" {
		c.pdpUrl = pdpUrl
	}

	return c
}

// Deprecated: not exposed in v2, which sends every decision to the PDP: run a PDP container, and
// give its URL to permit.WithPDPURL of v2. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-13.
func (c *PermitConfig) WithOpaUrl(opaUrl string) *PermitConfig {
	c.opaUrl = opaUrl
	return c
}

// Deprecated: v2 has no debug switch: use permit.WithLogger of v2, with a handler at
// slog.LevelDebug. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-logging-2.
func (c *PermitConfig) WithDebug(debug bool) *PermitConfig {
	c.debug = debug
	return c
}

// Deprecated: use permit.WithScope of v2 instead, or permit.Client.WithScope for another scope of a
// built client. See https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-scope-1.
func (c *PermitConfig) WithContext(context *PermitContext) *PermitConfig {
	c.Context = context
	return c
}

// Deprecated: use permit.WithTimeout of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-8.
func (c *PermitConfig) WithTimeout(timeout time.Duration) *PermitConfig {
	c.httpClient.Timeout = timeout
	return c
}

// Deprecated: use permit.WithLogger of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-logging-1.
func (c *PermitConfig) WithLogger(logger *zap.Logger) *PermitConfig {
	c.Logger = logger
	return c
}

// Deprecated: use permit.New of v2, with options, instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-3.
func (c *PermitConfig) Build() PermitConfig {
	if c.Logger == nil {
		logger, err := zap.NewProduction()
		if err != nil {
			panic(err)
		}
		c.Logger = logger
	}
	return *c
}

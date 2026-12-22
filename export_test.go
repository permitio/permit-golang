package permit

import (
	"strconv"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
)

// HintPDPKey is the Hint of the error of a 401 or a 403 of the PDP container, which the wire
// cases of package permit_test expect.
const HintPDPKey = hintPDPKey

// Defaults returns the URLs, the timeouts, the retries, the tenant and whether the facts go to the
// PDP of a client that New builds with an API key alone, by the names that testdata/behaviour.txt
// gives them.
func Defaults(t *testing.T) map[string]string {
	t.Helper()
	clearEnv(t)
	c := mustNew(t, WithAPIKey(canary.Key("defaults")))
	return map[string]string{
		"api-timeout":   c.apiTimeout.String(),
		"api-url":       c.apiURL,
		"facts-via-pdp": strconv.FormatBool(c.factsViaPDP),
		"max-backoff":   c.retry.MaxBackoff.String(),
		"max-retries":   strconv.Itoa(c.retry.MaxRetries),
		"pdp-timeout":   c.pdpTimeout.String(),
		"pdp-url":       c.pdpURL,
		"tenant":        c.defaultTenant,
	}
}

// Sentinels returns the sentinel errors by their names.
func Sentinels() map[string]error {
	errs := map[string]error{}
	for _, s := range sentinels {
		errs[s.name] = s.err
	}
	return errs
}

// newTestClient returns a client that New builds with opts, whose registry holds the operations
// of rest.Default and ops, the test-only operations of the test, whose routes start with
// rest.TestPrefix. It fails the test when New fails or the registry rejects an op. Only test
// files build test-only operations into a client: rest.Default rejects them, and the clients
// that New builds hold rest.Default.
func newTestClient(tb testing.TB, opts []Option, ops ...rest.Op) *Client {
	tb.Helper()
	c := mustNew(tb, opts...)
	registry, err := c.registry.WithTestOps(ops...)
	if err != nil {
		tb.Fatalf("registering the test-only operations: %v", err)
	}
	c.registry = registry
	return c
}

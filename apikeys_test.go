package permit

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the API keys that the tests use, as mockpermit.Server.Handle takes them.
const (
	environmentKeyRoute = "GET /v2/api-key/{proj_id}/{env_id}"
	listAPIKeysRoute    = "GET /v2/api-key"
	createAPIKeyRoute   = "POST /v2/api-key"
	getAPIKeyRoute      = "GET /v2/api-key/{api_key_id}"
	rotateAPIKeyRoute   = "POST /v2/api-key/{api_key_id}/rotate-secret"
)

// apiKeyBody returns the body of a reply of the API that holds the API key id, with value as its
// secret, or without a secret when value is empty.
func apiKeyBody(id, value string) string {
	body := `{"organization_id":"00000000-0000-4000-8000-000000000001","owner_type":"member",` +
		`"id":"` + id + `","created_at":"2026-10-15T11:00:00Z"`
	if value != "" {
		body += `,"secret":"` + value + `"`
	}
	return body + "}"
}

// TestAPIKeyIDScope checks that Get, Delete and RotateSecret reject the API key ID scope, which
// would reach the route of the scope of the API key: the error matches ErrInvalidConfig, names the
// placeholder and says so, and the call sends nothing. After Close, the error is ErrClosed. An ID
// that only looks like scope is sent as it is, and so is the key scope of a project and of an
// environment, as the route of GetEnvironmentKey has two segments after /v2/api-key.
func TestAPIKeyIDScope(t *testing.T) {
	key := mockpermit.Reply{Body: apiKeyBody("k", "")}
	api := mockpermit.NewAPI(t)
	api.Handle(getAPIKeyRoute, key, key)
	api.Handle(environmentKeyRoute, key)
	c := projectClient(t, api)
	ctx := t.Context()
	_, upperErr := c.APIKeys.Get(ctx, "Scope")
	_, longerErr := c.APIKeys.Get(ctx, "scopes")
	_, environmentErr := c.APIKeys.GetEnvironmentKey(ctx, "scope", "scope")
	if err := errors.Join(upperErr, longerErr, environmentErr); err != nil {
		t.Errorf("the calls that name no API key scope returned %v", err)
	}
	var paths []string
	for _, r := range api.Requests() {
		paths = append(paths, r.RawPath)
	}
	want := []string{"/v2/api-key/Scope", "/v2/api-key/scopes", "/v2/api-key/scope/scope"}
	if diff := cmp.Diff(want, paths); diff != "" {
		t.Errorf("the paths differ (-want +got):\n%s", diff)
	}

	calls := map[string]func() error{
		"Get":          func() error { _, err := c.APIKeys.Get(ctx, "scope"); return err },
		"Delete":       func() error { return c.APIKeys.Delete(ctx, "scope") },
		"RotateSecret": func() error { _, err := c.APIKeys.RotateSecret(ctx, "scope"); return err },
	}
	for name, call := range calls {
		err := call()
		if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), "{api_key_id}") ||
			!strings.Contains(err.Error(), "names the route of the scope of the API key") {
			t.Errorf("%s of the ID scope returned %v, want an error that matches "+
				"ErrInvalidConfig, names {api_key_id} and says what scope names", name, err)
		}
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, ErrClosed) {
			t.Errorf("%s of the ID scope after Close returned %v, want ErrClosed", name, err)
		}
	}
	if n := len(api.Requests()); n != len(want) {
		t.Errorf("the API got %d requests, want none for the ID scope", n-len(want))
	}
}

// TestAPIKeyCreateBody checks the body of Create of a key with the required field only byte for
// byte against its golden file in testdata/golden. The wire case of Create sends every field.
func TestAPIKeyCreateBody(t *testing.T) {
	checkGolden(t, "create_api_key.required.golden", createAPIKeyRoute,
		mockpermit.Reply{Body: apiKeyBody("k", "")}, func(c *Client) error {
			_, err := c.APIKeys.Create(t.Context(),
				models.APIKeyCreate{OrganizationID: fixtures.UUIDKey})
			return err
		})
}

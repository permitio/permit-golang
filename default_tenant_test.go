package permit

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
)

// tenantSettings are the settings of the default tenant of the tests of this file, each with the
// variant that ends the names of its golden files: no option, which sends the tenant default;
// WithDefaultTenant, which sends its tenant; and WithoutDefaultTenant, which sends none.
var tenantSettings = []struct {
	variant string
	opts    []Option
}{
	{"default", nil},
	{"configured", []Option{WithDefaultTenant("tenant-c")}},
	{"none", []Option{WithoutDefaultTenant()}},
}

// tenantCall is a decision whose resources may have no tenant.
type tenantCall struct {
	// golden starts the names of the golden files of the call's body, which go on with
	// .<variant>.golden.
	golden string

	// route is the route of the call, as mockpermit.Server.Handle takes it.
	route string

	// fixture is the reply fixture, in testdata/replies, that the PDP answers the call with.
	fixture string

	// call makes the call with c.
	call func(ctx context.Context, c *Client) error
}

// The resources of the tests of this file: an instance without a tenant, with a context that
// holds no tenant, an instance of the tenant tenant-b, and a resource type without a tenant.
var (
	noTenantReport = Resource{
		Type: "document", Key: "2026-report", Context: map[string]any{"source": "web"},
	}
	tenantBMemo  = Resource{Type: "document", Key: "memo", Tenant: "tenant-b"}
	documentType = Resource{Type: "document"}
)

// tenantCalls are the decisions that send the tenant of a resource, but CheckURL, which
// TestCheckURLDefaultTenant checks.
var tenantCalls = []tenantCall{
	{
		golden: "is_allowed", route: checkRoute, fixture: "is_allowed_allowed_post.200.json",
		call: func(ctx context.Context, c *Client) error {
			_, err := c.Check(ctx, alice, "read", noTenantReport)
			return err
		},
	},
	{
		golden: "is_allowed_bulk", route: bulkCheckRoute,
		fixture: "is_allowed_bulk_allowed_bulk_post.200.json",
		call: func(ctx context.Context, c *Client) error {
			_, err := c.BulkCheck(ctx, []CheckRequest{
				{User: alice, Action: "read", Resource: noTenantReport},
				{User: User{Key: "bob"}, Action: "edit", Resource: tenantBMemo},
			})
			return err
		},
	},
	{
		golden: "filter_objects", route: bulkCheckRoute,
		fixture: "is_allowed_bulk_allowed_bulk_post.200.json",
		call: func(ctx context.Context, c *Client) error {
			_, err := FilterObjects(ctx, c, []Resource{noTenantReport, tenantBMemo}, readCheck)
			return err
		},
	},
	{
		golden: "is_allowed_all_tenants", route: allTenantsRoute, fixture: allTenantsFixture,
		call: func(ctx context.Context, c *Client) error {
			_, err := c.AllTenantsCheck(ctx, alice, "read", documentType)
			return err
		},
	},
	{
		golden: "authorized_users", route: authorizedUsersRoute, fixture: authorizedUsersFixture,
		call: func(ctx context.Context, c *Client) error {
			_, err := c.AuthorizedUsers(ctx, "read", documentType)
			return err
		},
	},
}

// TestDefaultTenantBodies checks the body of each decision that sends the tenant of a resource,
// byte for byte against the golden files in testdata/golden, for each setting of the default
// tenant: a resource without a tenant gets default without an option, the tenant of
// WithDefaultTenant with it, and no tenant with WithoutDefaultTenant; a resource with a tenant
// keeps its own; and no setting adds the tenant to the context of a resource. Nothing reaches the
// API.
func TestDefaultTenantBodies(t *testing.T) {
	for _, setting := range tenantSettings {
		for _, tc := range tenantCalls {
			golden := tc.golden + "." + setting.variant + ".golden"
			t.Run(golden, func(t *testing.T) {
				api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
				pdp.Handle(tc.route, mockpermit.Reply{Body: replyFixtureOf(t, tc.fixture)})
				c := decisionClient(t, api, pdp, setting.opts...)
				if err := tc.call(t.Context(), c); err != nil {
					t.Fatalf("the call returned %v", err)
				}
				onlyRequest(t, pdp).ExpectBytes(t, filepath.Join("testdata", "golden", golden))
				api.AssertUntouched()
			})
		}
	}
}

// TestFilterObjectsKeepsTheResources checks that FilterObjects returns the resources that the
// PDP allows as they were given, a resource without a tenant without one, whatever the default
// tenant that the check sent.
func TestFilterObjectsKeepsTheResources(t *testing.T) {
	for _, setting := range tenantSettings {
		t.Run(setting.variant, func(t *testing.T) {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			pdp.Handle(bulkCheckRoute, mockpermit.Reply{
				Body: replyFixtureOf(t, "is_allowed_bulk_allowed_bulk_post.200.json"),
			})
			c := decisionClient(t, api, pdp, setting.opts...)
			kept, err := FilterObjects(t.Context(), c, []Resource{noTenantReport, tenantBMemo},
				readCheck)
			if err != nil {
				t.Fatalf("FilterObjects returned %v", err)
			}
			if diff := cmp.Diff([]Resource{noTenantReport}, kept); diff != "" {
				t.Errorf("FilterObjects returned other resources (-want +got):\n%s", diff)
			}
		})
	}
}

// TestDefaultTenantLastOptionWins checks the tenant that a check of a resource without one sends
// when the options of the default tenant are given more than once: the last one wins.
func TestDefaultTenantLastOptionWins(t *testing.T) {
	const noTenant = `{"user":{"key":"alice"},"action":"read","resource":{"type":"document"}}`
	withTenant := func(tenant string) string {
		return `{"user":{"key":"alice"},"action":"read",` +
			`"resource":{"type":"document","tenant":"` + tenant + `"}}`
	}
	for _, tc := range []struct {
		name string
		opts []Option
		want string
	}{
		{"none", nil, withTenant("default")},
		{
			"a tenant after none",
			[]Option{WithoutDefaultTenant(), WithDefaultTenant("tenant-c")},
			withTenant("tenant-c"),
		},
		{
			"none after a tenant",
			[]Option{WithDefaultTenant("tenant-c"), WithoutDefaultTenant()},
			noTenant,
		},
		{
			"two tenants",
			[]Option{WithDefaultTenant("tenant-a"), WithDefaultTenant("tenant-c")},
			withTenant("tenant-c"),
		},
		{"default itself", []Option{WithDefaultTenant("default")}, withTenant("default")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			pdp.Handle(checkRoute, mockpermit.Reply{Body: `{"allow":true}`})
			c := decisionClient(t, api, pdp, tc.opts...)
			if _, err := c.Check(t.Context(), alice, "read", documentType); err != nil {
				t.Fatalf("Check returned %v", err)
			}
			onlyRequest(t, pdp).ExpectJSON(t, tc.want)
		})
	}
}

// TestCheckURLDefaultTenant checks the tenant that CheckURL sends: the tenant of the call when it
// gives one, whatever the setting; for an empty one, default without an option and the tenant of
// WithDefaultTenant with it. With WithoutDefaultTenant, an empty tenant is an error that matches
// ErrInvalidConfig and names the argument, and sends no request, as the PDP checks a URL in one
// tenant.
func TestCheckURLDefaultTenant(t *testing.T) {
	for _, tc := range []struct {
		name   string
		opts   []Option
		tenant string
		// golden is the golden file of the body, or empty for a call that sends none.
		golden string
	}{
		{name: "default", golden: "is_allowed_url.default.golden"},
		{
			name: "configured", opts: []Option{WithDefaultTenant("tenant-c")},
			golden: "is_allowed_url.configured.golden",
		},
		{
			name: "configured and given", opts: []Option{WithDefaultTenant("tenant-c")},
			tenant: "tenant-b", golden: "is_allowed_url.given.golden",
		},
		{
			name: "none and given", opts: []Option{WithoutDefaultTenant()}, tenant: "tenant-b",
			golden: "is_allowed_url.given.golden",
		},
		{name: "none", opts: []Option{WithoutDefaultTenant()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			if tc.golden != "" {
				pdp.Handle(checkURLRoute,
					mockpermit.Reply{Body: replyFixtureOf(t, checkURLFixture)})
			}
			c := decisionClient(t, api, pdp, tc.opts...)
			allowed, err := c.CheckURL(t.Context(), alice, http.MethodGet, reportURL, tc.tenant)
			api.AssertUntouched()
			if tc.golden != "" {
				if err != nil {
					t.Fatalf("CheckURL returned %v", err)
				}
				onlyRequest(t, pdp).ExpectBytes(t, filepath.Join("testdata", "golden", tc.golden))
				return
			}
			want := "permit: invalid configuration: CheckURL: tenant: " +
				validate.DecisionTenantEmpty.Message
			if !errors.Is(err, ErrInvalidConfig) || err.Error() != want {
				t.Errorf("CheckURL returned\n%v\nwant\n%s", err, want)
			}
			if allowed {
				t.Error("CheckURL returned true with the error")
			}
			pdp.AssertUntouched()
		})
	}
}

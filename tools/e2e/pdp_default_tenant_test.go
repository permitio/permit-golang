//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework/seed"
)

// defaultTenant checks the default tenant of a client's decisions, for a user who has a role in
// one tenant only, and a resource without a tenant. A client whose WithDefaultTenant names that
// tenant allows the check, keeps the tenant of a resource that has one, and finds the user among
// the AuthorizedUsers of the resource, in that tenant. A client without the option checks the
// resource in the tenant default, where the user has no role. A client with WithoutDefaultTenant
// sends the resource without a tenant, and without one in its context, and the PDP denies the
// check, as the user's only role is in a tenant.
func defaultTenant(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		const tenant, user, role = "dt-tenant", "dt-reader", "dt-sheet-reader"
		s.seed(t, world{
			resources:   []seed.Resource{{Key: "dt-sheet", Actions: []string{"read"}}},
			roles:       []seed.Role{{Key: role, Permissions: []string{"dt-sheet:read"}}},
			tenants:     []string{tenant},
			users:       []string{user},
			assignments: []seed.RoleAssignment{{User: user, Role: role, Tenant: tenant}},
		})
		who := permit.User{Key: user}
		sheet := permit.Resource{Type: "dt-sheet"}
		inTenant := s.client(t, s.env.APIKey(), permit.WithDefaultTenant(tenant))

		await(t, s, "Check of a resource without a tenant, with the default tenant "+tenant,
			true, func(ctx context.Context) (bool, error) {
				return inTenant.Check(ctx, who, "read", sheet)
			})

		ctx := s.ctx(t)
		inDefault := permit.Resource{Type: "dt-sheet", Tenant: "default"}
		decisions, err := inTenant.BulkCheck(ctx, []permit.CheckRequest{
			{User: who, Action: "read", Resource: sheet},
			{User: who, Action: "read", Resource: inDefault},
		})
		if err != nil || !reflect.DeepEqual(decisions, []bool{true, false}) {
			t.Errorf("BulkCheck of the resource without a tenant and in default = %v, %v; want "+
				"[true false]", decisions, err)
		}
		result, err := inTenant.AuthorizedUsers(ctx, "read", sheet)
		if err != nil || result.Tenant != tenant || len(result.Users[user]) == 0 {
			t.Errorf("AuthorizedUsers of the resource without a tenant = %+v, %v; want %s "+
				"among its users, in %s", result, err, user, tenant)
		}

		plain := s.client(t, s.env.APIKey())
		if allowed, err := plain.Check(ctx, who, "read", sheet); err != nil || allowed {
			t.Errorf("Check without WithDefaultTenant, in the tenant default = %t, %v; want "+
				"false", allowed, err)
		}

		log := &requestLog{}
		none := s.client(t, s.env.APIKey(), permit.WithoutDefaultTenant(),
			permit.WithHTTPClient(&http.Client{Transport: log}))
		if allowed, err := none.Check(ctx, who, "read", sheet); err != nil || allowed {
			t.Errorf("Check with WithoutDefaultTenant = %t, %v; want false", allowed, err)
		}
		checks := log.to("/allowed")
		if len(checks) != 1 || checks[0].status != http.StatusOK {
			t.Fatalf("the check sent %d requests to /allowed, want one answered with 200: %v",
				len(checks), checks)
		}
		var body struct {
			Resource map[string]json.RawMessage `json:"resource"`
		}
		if err := json.Unmarshal(checks[0].body, &body); err != nil {
			t.Fatalf("the body of the check %s does not decode: %v", checks[0].body, err)
		}
		if _, ok := body.Resource["tenant"]; ok {
			t.Errorf("the check with WithoutDefaultTenant sent a tenant: %s", checks[0].body)
		}
		if _, ok := body.Resource["context"]; ok {
			t.Errorf("the check with WithoutDefaultTenant sent a context: %s", checks[0].body)
		}
	}
}

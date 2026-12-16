//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
)

// defaultTenant checks the default tenant of a client's decisions, for a user who has no role in
// the tenant default, and a resource without a tenant. A client whose WithDefaultTenant names a
// tenant in which the user has a role allows the check, keeps the tenant of a resource that has
// one, and finds the user among the AuthorizedUsers of the resource, in that tenant. A client
// without the option checks the resource in the tenant default. A client with
// WithoutDefaultTenant sends the resource without a tenant, and without one in its context, and
// the PDP denies the check, as the user's roles are in tenants. For a second user, whose only role
// is in the tenant default, the PDPs differ on such a check: the PDP container gives the user no
// role of a tenant and denies it, and the cloud PDP decides it in the tenant default and allows
// it. The PDP container reads the roles of a user for a check and for AuthorizedUsers from two
// copies of the role assignments, which reach it in separate updates, so the scenario awaits
// AuthorizedUsers too, after the check that its seed allows.
func defaultTenant(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		s.seedReports(t)
		who := permit.User{Key: reportMember}
		report := permit.Resource{Type: "report"}
		inTenant := s.client(t, s.env.APIKey(), permit.WithDefaultTenant(tenantB))

		await(t, s, "Check of a resource without a tenant, with the default tenant "+tenantB,
			true, func(ctx context.Context) (bool, error) {
				return inTenant.Check(ctx, who, "read", report)
			})

		ctx := s.ctx(t)
		inDefault := permit.Resource{Type: "report", Tenant: "default"}
		decisions, err := inTenant.BulkCheck(ctx, []permit.CheckRequest{
			{User: who, Action: "read", Resource: report},
			{User: who, Action: "read", Resource: inDefault},
		})
		if err != nil || !reflect.DeepEqual(decisions, []bool{true, false}) {
			t.Errorf("BulkCheck of the resource without a tenant and in default = %v, %v; want "+
				"[true false]", decisions, err)
		}
		var result permit.AuthorizedUsersResult
		await(t, s, "the users of AuthorizedUsers of the resource without a tenant",
			[]string{reportEditor, reportMember}, func(ctx context.Context) ([]string, error) {
				var err error
				result, err = inTenant.AuthorizedUsers(ctx, "read", report)
				return slices.Sorted(maps.Keys(result.Users)), err
			})
		if result.Tenant != tenantB {
			t.Errorf("AuthorizedUsers of the resource without a tenant is in %q, want %q",
				result.Tenant, tenantB)
		}

		plain := s.client(t, s.env.APIKey())
		if allowed, err := plain.Check(ctx, who, "read", report); err != nil || allowed {
			t.Errorf("Check without WithDefaultTenant, in the tenant default = %t, %v; want "+
				"false", allowed, err)
		}

		log := &requestLog{}
		none := s.client(t, s.env.APIKey(), permit.WithoutDefaultTenant(),
			permit.WithHTTPClient(&http.Client{Transport: log}))
		if allowed, err := none.Check(ctx, who, "read", report); err != nil || allowed {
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

		visitor := permit.User{Key: reportVisitor}
		await(t, s, "Check of "+reportVisitor+" in the tenant default", true,
			func(ctx context.Context) (bool, error) {
				return plain.Check(ctx, visitor, "read", report)
			})
		want := s.pdp == cloudPDP
		if allowed, err := none.Check(ctx, visitor, "read", report); err != nil ||
			allowed != want {
			t.Errorf("Check of %s, whose role is in the tenant default, with "+
				"WithoutDefaultTenant against the %s PDP = %t, %v; want %t", reportVisitor, s.pdp,
				allowed, err, want)
		}
	}
}

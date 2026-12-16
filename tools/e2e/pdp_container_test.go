//go:build e2e

package e2e

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework/seed"
)

// containerOnlyMethods are the public methods of the routes that only the PDP container serves,
// which the scenario of the PDP container and the one of the cloud PDP cover. Client.CheckURL
// sends one of those routes too: the scenario of the cloud PDP sends it, and urlCheck checks its
// decisions against the PDP container.
var containerOnlyMethods = []string{
	"Client.AllTenantsCheck", "Client.LocalRoleAssignments", "Client.LocalRoleAssignmentsAll",
}

// localAssignment is the user, the role and the tenant of a role assignment that the PDP
// container holds, as a scenario compares them.
type localAssignment struct {
	user, role, tenant string
}

// localAssignments returns the user, the role and the tenant of each of list, sorted by tenant.
func localAssignments(list []permit.LocalRoleAssignment) []localAssignment {
	got := make([]localAssignment, len(list))
	for i, a := range list {
		got[i] = localAssignment{user: a.User, role: a.Role, tenant: a.Tenant}
	}
	slices.SortFunc(got, func(a, b localAssignment) int {
		return strings.Compare(a.tenant, b.tenant)
	})
	return got
}

// tenantKey returns the key of a tenant of a reply.
func tenantKey(tenant permit.TenantDetails) string {
	return tenant.Key
}

// tenantsAndLocalRoleAssignments checks the routes that only the PDP container serves, for a
// user with a role in two of three tenants: AllTenantsCheck returns those two, also for a
// resource in the third tenant, as the tenant of the resource changes no result, and
// LocalRoleAssignments, which asks for 100 role assignments on a page without a PerPage, and
// LocalRoleAssignmentsAll, a page of one at a time, the two role assignments, which takes
// LocalRoleAssignmentsAll three pages, the last one empty. AllTenantsCheck reads the roles of
// the user from one copy of the role assignments of the PDP container, and the local routes from
// another, which reaches it in an update of its own, so the scenario awaits LocalRoleAssignments
// too.
func tenantsAndLocalRoleAssignments(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		const user, role = "auditor", "sheet-auditor"
		s.seed(t, world{
			resources: []seed.Resource{{Key: "sheet", Actions: []string{"read"}}},
			roles:     []seed.Role{{Key: role, Permissions: []string{"sheet:read"}}},
			tenants:   []string{"audit-1", "audit-2", "audit-3"},
			users:     []string{user},
			assignments: []seed.RoleAssignment{
				{User: user, Role: role, Tenant: "audit-1"},
				{User: user, Role: role, Tenant: "audit-2"},
			},
		})
		log := &requestLog{}
		c := s.client(t, s.env.APIKey(), permit.WithHTTPClient(&http.Client{Transport: log}))
		who := permit.User{Key: user}
		tenants := []string{"audit-1", "audit-2"}

		await(t, s, "the tenants of AllTenantsCheck", tenants,
			func(ctx context.Context) ([]string, error) {
				allowed, err := c.AllTenantsCheck(ctx, who, "read", permit.Resource{Type: "sheet"})
				return sortedKeys(allowed, tenantKey), err
			})

		ctx := s.ctx(t)
		inAudit3 := permit.Resource{Type: "sheet", Tenant: "audit-3"}
		allowed, err := c.AllTenantsCheck(ctx, who, "read", inAudit3)
		if got := sortedKeys(allowed, tenantKey); err != nil || !slices.Equal(got, tenants) {
			t.Errorf("AllTenantsCheck of a sheet in audit-3, where the user has no role = %v, %v; "+
				"want %v, as the tenant of the resource changes no result", got, err, tenants)
		}
		want := []localAssignment{{user, role, "audit-1"}, {user, role, "audit-2"}}
		var page *permit.Page[permit.LocalRoleAssignment]
		await(t, s, "the role assignments of LocalRoleAssignments", want,
			func(ctx context.Context) ([]localAssignment, error) {
				var err error
				page, err = c.LocalRoleAssignments(ctx,
					&permit.LocalRoleAssignmentsOptions{User: user})
				if err != nil {
					return nil, err
				}
				return localAssignments(page.Data), nil
			})
		listed := log.to("/local/role_assignments")
		if page.PerPage != 100 || len(listed) == 0 ||
			listed[len(listed)-1].query.Get("per_page") != "100" {
			t.Errorf("LocalRoleAssignments without a PerPage returned the PerPage %d and sent %v, "+
				"want per_page=100", page.PerPage, listed)
		}
		var all []permit.LocalRoleAssignment
		opts := &permit.LocalRoleAssignmentsOptions{
			ListOptions: permit.ListOptions{PerPage: 1}, User: user,
		}
		before := len(log.to("/local/role_assignments"))
		for a, err := range c.LocalRoleAssignmentsAll(ctx, opts) {
			if err != nil {
				t.Fatalf("LocalRoleAssignmentsAll of the user, one on a page: %v", err)
			}
			all = append(all, a)
		}
		if got := localAssignments(all); !slices.Equal(got, want) {
			t.Errorf("LocalRoleAssignmentsAll of the user, one on a page, = %+v; want %+v", got,
				want)
		}
		var pages []string
		for _, r := range log.to("/local/role_assignments")[before:] {
			pages = append(pages, r.query.Get("page")+"/"+r.query.Get("per_page"))
		}
		if want := []string{"1/1", "2/1", "3/1"}; !slices.Equal(pages, want) {
			t.Errorf("LocalRoleAssignmentsAll of the user, one on a page, asked for the pages %q, "+
				"as page/per_page; want %q", pages, want)
		}
	}
}

// urlCheck checks Client.CheckURL against the PDP container, with the mapping rule of a proxy
// config of its own, whose key starts with the run's prefix, and which it registers with the
// ledger before it creates it: the rule maps GET of a URL of the config to the action read of
// the resource url-sheet. A user whose role in a tenant grants url-sheet:read may send the
// request in that tenant, once the PDP has the rule, and a user without a role may not; nor may
// the first user send another method to the URL, which no rule maps.
func urlCheck(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		const reader, outsider, role, tenant = "url-reader", "url-outsider", "url-sheet-reader",
			"url-1"
		s.seed(t, world{
			resources: []seed.Resource{{Key: "url-sheet", Actions: []string{"read"}}},
			roles:     []seed.Role{{Key: role, Permissions: []string{"url-sheet:read"}}},
			tenants:   []string{tenant},
			users:     []string{reader, outsider},
			assignments: []seed.RoleAssignment{
				{User: reader, Role: role, Tenant: tenant},
			},
		})
		key := s.cfg.prefix.Key("sdk-url-proxy")
		self := "/v2/facts/" + url.PathEscape(s.env.ProjectID) + "/" + url.PathEscape(s.env.ID) +
			"/proxy_configs/" + url.PathEscape(key)
		s.ledger.Register("proxy config "+key, s.api.Remover(self),
			s.api.Absence(self, framework.AbsenceTimeout))
		token := s.cfg.prefix.Key("proxy-url-token")
		s.secrets = append(s.secrets, token)
		c := s.client(t, s.env.APIKey())
		target := "https://app.example.com/" + key + "/sheets"
		if _, err := c.ProxyConfigs.Create(s.ctx(t), models.ProxyConfigCreate{
			Key: key, Name: key, AuthMechanism: models.AuthMechanismBearer,
			Secret: models.ProxySecret{Bearer: new(models.NewSecret(token))},
			MappingRules: []models.MappingRule{{
				URL: target, HTTPMethod: models.MethodsGet, Resource: "url-sheet",
				Action: "read",
			}},
		}); err != nil {
			t.Fatalf("setup: Create of the proxy config %s: %v", key, err)
		}
		await(t, s, "CheckURL of "+reader, true, func(ctx context.Context) (bool, error) {
			return c.CheckURL(ctx, permit.User{Key: reader}, http.MethodGet, target, tenant)
		})
		ctx := s.ctx(t)
		for _, check := range []struct{ user, method string }{
			{outsider, http.MethodGet}, {reader, http.MethodDelete},
		} {
			allowed, err := c.CheckURL(ctx, permit.User{Key: check.user}, check.method, target,
				tenant)
			if err != nil || allowed {
				t.Errorf("CheckURL of %s for %s %s = %t, %v; want a denial", check.user,
					check.method, target, allowed, err)
			}
		}
	}
}

// containerOnlyRoutesOnCloudPDP checks each route that only the PDP container serves against the
// cloud PDP: each call returns, after one request, an error that matches ErrContainerPDPOnly,
// and not ErrNotFound, and names the route.
func containerOnlyRoutesOnCloudPDP(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		log := &requestLog{}
		c := s.client(t, s.env.APIKey(), permit.WithHTTPClient(&http.Client{Transport: log}))
		ctx := s.ctx(t)
		who := permit.User{Key: "cloud-user"}
		for _, call := range []struct {
			route string
			call  func() error
		}{
			{"/allowed/all-tenants", func() error {
				_, err := c.AllTenantsCheck(ctx, who, "read", permit.Resource{Type: "sheet"})
				return err
			}},
			{"/allowed_url", func() error {
				_, err := c.CheckURL(ctx, who, http.MethodGet, "https://app.example.com/sheets",
					"")
				return err
			}},
			{"/local/role_assignments", func() error {
				_, err := c.LocalRoleAssignments(ctx, nil)
				return err
			}},
			{"/local/role_assignments", func() error {
				for _, err := range c.LocalRoleAssignmentsAll(ctx, nil) {
					return err
				}
				return errors.New("LocalRoleAssignmentsAll yielded nothing")
			}},
		} {
			before := len(log.to(call.route))
			err := call.call()
			perr, ok := errors.AsType[*permit.Error](err)
			if !errors.Is(err, permit.ErrContainerPDPOnly) || errors.Is(err, permit.ErrNotFound) ||
				!ok || perr.Route != call.route || perr.StatusCode != http.StatusNotFound ||
				!strings.Contains(err.Error(), call.route) {
				t.Errorf("the call of %s returned %v, want a *permit.Error of status 404 that "+
					"matches ErrContainerPDPOnly, not ErrNotFound, and names the route",
					call.route, err)
			}
			if n := len(log.to(call.route)) - before; n != 1 {
				t.Errorf("the call of %s sent %d requests, want one", call.route, n)
			}
		}
	}
}

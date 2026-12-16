//go:build e2e

package e2e

import (
	"context"
	"iter"
	"slices"
	"strings"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework/seed"
)

// authzenMethods are the public methods of the AuthZEN API.
var authzenMethods = []string{
	"AuthZENService.Metadata", "AuthZENService.Evaluation", "AuthZENService.Evaluations",
	"AuthZENService.SearchSubjects", "AuthZENService.SearchSubjectsAll",
	"AuthZENService.SearchResources", "AuthZENService.SearchResourcesAll",
	"AuthZENService.SearchActions", "AuthZENService.SearchActionsAll",
}

// allOf returns the items that seq yields, or its first error.
func allOf[T any](seq iter.Seq2[T, error]) ([]T, error) {
	var items []T
	for item, err := range seq {
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

// authzen checks the AuthZEN API of the PDP container, in the tenant zen-library, where the role
// zen-scroll-reader of a user grants zen-scroll:read, and the resource role zen-scroll-owner of
// another on the instance zen-scroll:atlas grants read and lend; a third user is a reader in
// another tenant. The metadata gives the URL of each route; an evaluation and a batch decide as
// checks do; the search of subjects finds the reader and the owner of atlas, that of resources
// finds atlas for its owner, and that of actions finds read and lend for the owner, each on its
// first page and through its iterator. The searches of resources and actions name no tenant.
func authzen(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		const resource, tenant = "zen-scroll", "zen-library"
		const reader, owner, outsider = "zen-reader", "zen-owner", "zen-outsider"
		s.seed(t, world{
			resources: []seed.Resource{{Key: resource, Actions: []string{"read", "lend"}}},
			roles: []seed.Role{
				{Key: "zen-scroll-reader", Permissions: []string{resource + ":read"}},
			},
			resourceRoles: []seed.ResourceRole{
				{
					Resource: resource, Key: "zen-scroll-owner",
					Permissions: []string{"read", "lend"},
				},
			},
			tenants:   []string{tenant, "zen-archive"},
			users:     []string{reader, owner, outsider},
			instances: []seed.Instance{{Resource: resource, Key: "atlas", Tenant: tenant}},
			assignments: []seed.RoleAssignment{
				{User: reader, Role: "zen-scroll-reader", Tenant: tenant},
				{
					User: owner, Role: "zen-scroll-owner", Tenant: tenant,
					ResourceInstance: resource + ":atlas",
				},
				{User: outsider, Role: "zen-scroll-reader", Tenant: "zen-archive"},
			},
		})
		c := s.client(t, s.env.APIKey())
		user := func(key string) permit.AuthZENSubject {
			return permit.AuthZENSubject{Type: "user", ID: key}
		}
		inTenant := map[string]any{"tenant": tenant}
		scrolls := permit.AuthZENResource{Type: resource, Properties: inTenant}
		atlas := permit.AuthZENResource{Type: resource, ID: "atlas", Properties: inTenant}
		read := permit.AuthZENAction{Name: "read"}

		authzenMetadata(t, s, c)
		await(t, s, "the Evaluations of the reader, the outsider and the owner",
			[]bool{true, false, true}, func(ctx context.Context) ([]bool, error) {
				decisions, err := c.AuthZEN.Evaluations(ctx, permit.AuthZENEvaluationsRequest{
					Resource: scrolls, Action: read,
					Evaluations: []permit.AuthZENEvaluationItem{
						{Subject: user(reader)},
						{Subject: user(outsider)},
						{Subject: user(owner), Resource: atlas},
					},
				})
				var allowed []bool
				for _, d := range decisions {
					allowed = append(allowed, d.Decision)
				}
				return allowed, err
			})
		for key, want := range map[string]bool{reader: true, outsider: false} {
			d, err := c.AuthZEN.Evaluation(s.ctx(t), permit.AuthZENEvaluationRequest{
				Subject: user(key), Resource: scrolls, Action: read,
			})
			if err != nil || d.Decision != want {
				t.Errorf("the Evaluation of %s returned %+v, %v; want the decision %t", key, d,
					err, want)
			}
		}

		subjects := permit.AuthZENSubjectSearchRequest{
			Subject: permit.AuthZENSearchSubject{Type: "user"}, Resource: atlas, Action: read,
		}
		await(t, s, "the subjects of SearchSubjects", []string{owner, reader},
			func(ctx context.Context) ([]string, error) {
				page, err := c.AuthZEN.SearchSubjects(ctx, subjects)
				if err != nil {
					return nil, err
				}
				return subjectIDs(page.Results), nil
			})
		found, err := allOf(c.AuthZEN.SearchSubjectsAll(s.ctx(t), subjects))
		if got := subjectIDs(found); err != nil || !slices.Equal(got, []string{owner, reader}) {
			t.Errorf("SearchSubjectsAll yielded %v, %v; want %s and %s", got, err, owner, reader)
		}

		authzenSearches(t, s, c, user(owner))
	}
}

// authzenMetadata checks the metadata of the AuthZEN API: the URL of the PDP, and the URL of each
// route, which ends with the route.
func authzenMetadata(t *testing.T, s *suite, c *permit.Client) {
	t.Helper()
	m, err := c.AuthZEN.Metadata(s.ctx(t))
	if err != nil {
		t.Fatalf("Metadata: %v", err)
	}
	for endpoint, route := range map[string]string{
		m.AccessEvaluationEndpoint:  "/access/v1/evaluation",
		m.AccessEvaluationsEndpoint: "/access/v1/evaluations",
		m.SearchSubjectEndpoint:     "/access/v1/search/subject",
		m.SearchResourceEndpoint:    "/access/v1/search/resource",
		m.SearchActionEndpoint:      "/access/v1/search/action",
	} {
		if m.PolicyDecisionPoint == "" || !strings.HasSuffix(endpoint, route) {
			t.Errorf("the metadata of the PDP %q gives the URL %q, want one that ends with %s",
				m.PolicyDecisionPoint, endpoint, route)
		}
	}
}

// authzenSearches checks the searches of resources and of actions for owner, the owner of the
// instance zen-scroll:atlas: the search of resources finds atlas, and that of actions finds read
// and lend, named with or without the type, each on its first page and through its iterator.
func authzenSearches(t *testing.T, s *suite, c *permit.Client, owner permit.AuthZENSubject) {
	t.Helper()
	scrolls := permit.AuthZENResource{Type: "zen-scroll"}
	resources := permit.AuthZENResourceSearchRequest{
		Subject: owner, Resource: scrolls, Action: permit.AuthZENAction{Name: "read"},
	}
	await(t, s, "the resources of SearchResources", []string{"atlas"},
		func(ctx context.Context) ([]string, error) {
			page, err := c.AuthZEN.SearchResources(ctx, resources)
			if err != nil {
				return nil, err
			}
			return resourceIDs(page.Results), nil
		})
	actions := permit.AuthZENActionSearchRequest{Subject: owner, Resource: scrolls}
	await(t, s, "the actions of SearchActions", []string{"lend", "read"},
		func(ctx context.Context) ([]string, error) {
			page, err := c.AuthZEN.SearchActions(ctx, actions)
			if err != nil {
				return nil, err
			}
			return actionNames(page.Results, scrolls.Type), nil
		})

	found, err := allOf(c.AuthZEN.SearchResourcesAll(s.ctx(t), resources))
	if got := resourceIDs(found); err != nil || !slices.Equal(got, []string{"atlas"}) {
		t.Errorf("SearchResourcesAll yielded %v, %v; want atlas", got, err)
	}
	names, err := allOf(c.AuthZEN.SearchActionsAll(s.ctx(t), actions))
	if got := actionNames(names, scrolls.Type); err != nil ||
		!slices.Equal(got, []string{"lend", "read"}) {
		t.Errorf("SearchActionsAll yielded %v, %v; want lend and read", got, err)
	}
}

// subjectIDs returns the IDs of subjects, sorted.
func subjectIDs(subjects []permit.AuthZENSubject) []string {
	ids := []string{}
	for _, subject := range subjects {
		ids = append(ids, subject.ID)
	}
	slices.Sort(ids)
	return ids
}

// resourceIDs returns the IDs of resources, sorted.
func resourceIDs(resources []permit.AuthZENResource) []string {
	ids := []string{}
	for _, r := range resources {
		ids = append(ids, r.ID)
	}
	slices.Sort(ids)
	return ids
}

// actionNames returns the names of actions, each without the prefix <resourceType>:, with which
// the PDP container and the cloud PDP name them, sorted and each once.
func actionNames(actions []permit.AuthZENAction, resourceType string) []string {
	names := []string{}
	for _, a := range actions {
		names = append(names, strings.TrimPrefix(a.Name, resourceType+":"))
	}
	slices.Sort(names)
	return slices.Compact(names)
}

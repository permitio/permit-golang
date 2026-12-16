//go:build e2e

package e2e

import (
	"context"
	"iter"
	"slices"
	"strings"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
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

// authzen checks the AuthZEN API of the PDP container on the reports of tenantA, for a reader of
// the tenant, the owner of report:doc-1, and a reader of another tenant. The metadata gives the
// URL of each route; an evaluation and a batch decide as checks do; the search of subjects finds
// each user who may read report:doc-1, that of resources finds report:doc-1 for its owner, and
// that of actions finds read and write for the owner, each on its first page and through its
// iterator. The searches of resources and actions name no tenant.
func authzen(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		s.seedReports(t)
		c := s.client(t, s.env.APIKey())
		user := func(key string) permit.AuthZENSubject {
			return permit.AuthZENSubject{Type: "user", ID: key}
		}
		inTenant := map[string]any{"tenant": tenantA}
		all := permit.AuthZENResource{Type: "report", Properties: inTenant}
		doc1 := permit.AuthZENResource{Type: "report", ID: "doc-1", Properties: inTenant}
		read := permit.AuthZENAction{Name: "read"}

		authzenMetadata(t, s, c)
		await(t, s, "the Evaluations of the reader, the outsider and the owner",
			[]bool{true, false, true}, func(ctx context.Context) ([]bool, error) {
				decisions, err := c.AuthZEN.Evaluations(ctx, permit.AuthZENEvaluationsRequest{
					Resource: all, Action: read,
					Evaluations: []permit.AuthZENEvaluationItem{
						{Subject: user(reportMember)},
						{Subject: user(reportVisitor)},
						{Subject: user(reportOwner), Resource: doc1},
					},
				})
				var allowed []bool
				for _, d := range decisions {
					allowed = append(allowed, d.Decision)
				}
				return allowed, err
			})
		for key, want := range map[string]bool{reportMember: true, reportVisitor: false} {
			d, err := c.AuthZEN.Evaluation(s.ctx(t), permit.AuthZENEvaluationRequest{
				Subject: user(key), Resource: all, Action: read,
			})
			if err != nil || d.Decision != want {
				t.Errorf("the Evaluation of %s returned %+v, %v; want the decision %t", key, d,
					err, want)
			}
		}

		subjects := permit.AuthZENSubjectSearchRequest{
			Subject: permit.AuthZENSearchSubject{Type: "user"}, Resource: doc1, Action: read,
		}
		readers := []string{reportEditor, reportMember, reportOwner}
		await(t, s, "the subjects of SearchSubjects", readers,
			func(ctx context.Context) ([]string, error) {
				page, err := c.AuthZEN.SearchSubjects(ctx, subjects)
				if err != nil {
					return nil, err
				}
				return subjectIDs(page.Results), nil
			})
		found, err := allOf(c.AuthZEN.SearchSubjectsAll(s.ctx(t), subjects))
		if got := subjectIDs(found); err != nil || !slices.Equal(got, readers) {
			t.Errorf("SearchSubjectsAll yielded %v, %v; want %v", got, err, readers)
		}

		authzenSearches(t, s, c, user(reportOwner))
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

// authzenSearches checks the searches of resources and of actions for owner, the owner of
// report:doc-1: the search of resources finds doc-1, and that of actions finds read and write,
// named with or without the type, each on its first page and through its iterator.
func authzenSearches(t *testing.T, s *suite, c *permit.Client, owner permit.AuthZENSubject) {
	t.Helper()
	all := permit.AuthZENResource{Type: "report"}
	resources := permit.AuthZENResourceSearchRequest{
		Subject: owner, Resource: all, Action: permit.AuthZENAction{Name: "read"},
	}
	await(t, s, "the resources of SearchResources", []string{"doc-1"},
		func(ctx context.Context) ([]string, error) {
			page, err := c.AuthZEN.SearchResources(ctx, resources)
			if err != nil {
				return nil, err
			}
			return resourceIDs(page.Results), nil
		})
	actions := permit.AuthZENActionSearchRequest{Subject: owner, Resource: all}
	await(t, s, "the actions of SearchActions", []string{"read", "write"},
		func(ctx context.Context) ([]string, error) {
			page, err := c.AuthZEN.SearchActions(ctx, actions)
			if err != nil {
				return nil, err
			}
			return actionNames(page.Results, all.Type), nil
		})

	found, err := allOf(c.AuthZEN.SearchResourcesAll(s.ctx(t), resources))
	if got := resourceIDs(found); err != nil || !slices.Equal(got, []string{"doc-1"}) {
		t.Errorf("SearchResourcesAll yielded %v, %v; want doc-1", got, err)
	}
	names, err := allOf(c.AuthZEN.SearchActionsAll(s.ctx(t), actions))
	if got := actionNames(names, all.Type); err != nil ||
		!slices.Equal(got, []string{"read", "write"}) {
		t.Errorf("SearchActionsAll yielded %v, %v; want read and write", got, err)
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

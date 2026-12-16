package permit

import (
	"context"
	"errors"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the PDP's decisions, as mockpermit.Server.Handle takes them.
const (
	checkRoute     = "POST /allowed"
	bulkCheckRoute = "POST /allowed/bulk"
)

// decisionClient returns a client whose URLs point at api and pdp, with mockpermit's API key and
// opts, and closes it when the test ends.
func decisionClient(t *testing.T, api, pdp *mockpermit.Server, opts ...Option) *Client {
	t.Helper()
	clearEnv(t)
	base := []Option{WithAPIKey(mockpermit.APIKey), WithAPIURL(api.URL), WithPDPURL(pdp.URL)}
	c := mustNew(t, append(base, opts...)...)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// onlyRequest returns the one request that server got, and fails the test when it got another
// number of requests.
func onlyRequest(t *testing.T, server *mockpermit.Server) mockpermit.Request {
	t.Helper()
	requests := server.Requests()
	if len(requests) != 1 {
		t.Fatalf("the PDP got %d requests, want 1", len(requests))
	}
	return requests[0]
}

// The user, the action and the resource of the tests that do not test them.
var (
	alice    = User{Key: "alice"}
	document = Resource{Type: "document", Key: "2026-report"}
)

// readCheck returns the check whether alice may read resource, which the tests of FilterObjects
// give it for a []Resource.
func readCheck(resource Resource) CheckRequest {
	return CheckRequest{User: alice, Action: "read", Resource: resource}
}

// TestCheckBodies checks the body that Check sends for each kind of input: every field of the
// user and of the resource, values of every JSON type in the maps of attributes and of context,
// a check of a resource type, a resource without a tenant, which it sends in the tenant default,
// and empty maps, which it leaves out rather than send {} or null. Nothing reaches the API.
func TestCheckBodies(t *testing.T) {
	// typeCheck is the body of a check whether alice may read the resource type document.
	const typeCheck = `{"user":{"key":"alice"},"action":"read",` +
		`"resource":{"type":"document","tenant":"default"}}`
	for _, tc := range []struct {
		name     string
		user     User
		resource Resource
		opts     []CheckOption
		want     string
	}{
		{
			name:     "a resource type",
			user:     alice,
			resource: Resource{Type: "document"},
			want:     typeCheck,
		},
		{
			name:     "an instance without a tenant",
			user:     alice,
			resource: Resource{Type: "document", Key: "2026-report"},
			want: `{"user":{"key":"alice"},"action":"read","resource":{"type":"document",` +
				`"key":"2026-report","tenant":"default"}}`,
		},
		{
			name:     "an instance of a tenant",
			user:     alice,
			resource: Resource{Type: "document", Key: fixtures.UUIDKey, Tenant: "tenant-a"},
			want: `{"user":{"key":"alice"},"action":"read","resource":{"type":"document",` +
				`"key":"` + fixtures.UUIDKey + `","tenant":"tenant-a"}}`,
		},
		{
			name: "every field, with typed values",
			user: User{
				Key: fixtures.TypedKey, FirstName: "Alice", LastName: "Liddell",
				Email: "alice@example.com",
				Attributes: map[string]any{
					"age": 30, "vip": true, "score": 1.5, "id": fixtures.TwoPow53Plus1,
					"none": nil, "tags": []any{"a", 1, false},
					"address": map[string]any{"city": "Paris", "zip": nil},
				},
			},
			resource: Resource{
				Type: "document", Key: "2026-report", Tenant: "tenant-a",
				Attributes: map[string]any{"pages": int64(12), "draft": false},
				Context:    map[string]any{"source": fixtures.HTMLSpecial},
			},
			opts: []CheckOption{WithDecisionContext(map[string]any{
				"now": int64(1730000000), "ratio": 0.25, "ok": true, "nothing": nil,
				"nested": map[string]any{"list": []any{1, "x", map[string]any{"deep": 2}}},
			})},
			want: `{
				"user": {
					"key": "` + fixtures.TypedKey + `", "first_name": "Alice",
					"last_name": "Liddell", "email": "alice@example.com",
					"attributes": {
						"age": 30, "vip": true, "score": 1.5, "id": 9007199254740993,
						"none": null, "tags": ["a", 1, false],
						"address": {"city": "Paris", "zip": null}
					}
				},
				"action": "read",
				"resource": {
					"type": "document", "key": "2026-report", "tenant": "tenant-a",
					"attributes": {"pages": 12, "draft": false},
					"context": {"source": "<>&"}
				},
				"context": {
					"now": 1730000000, "ratio": 0.25, "ok": true, "nothing": null,
					"nested": {"list": [1, "x", {"deep": 2}]}
				}
			}`,
		},
		{
			name: "empty maps",
			user: User{Key: "alice", Attributes: map[string]any{}},
			resource: Resource{
				Type: "document", Attributes: map[string]any{}, Context: map[string]any{},
			},
			opts: []CheckOption{WithDecisionContext(map[string]any{})},
			want: typeCheck,
		},
		{
			name:     "the last context",
			user:     alice,
			resource: Resource{Type: "document"},
			opts: []CheckOption{
				WithDecisionContext(map[string]any{"a": 1}),
				WithDecisionContext(map[string]any{"b": 2}),
			},
			want: `{"user":{"key":"alice"},"action":"read",` +
				`"resource":{"type":"document","tenant":"default"},"context":{"b":2}}`,
		},
		{
			name:     "a nil context last",
			user:     alice,
			resource: Resource{Type: "document"},
			opts: []CheckOption{
				WithDecisionContext(map[string]any{"a": 1}), WithDecisionContext(nil),
			},
			want: typeCheck,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			pdp.Handle(checkRoute, mockpermit.Reply{Body: `{"allow":true}`})
			c := decisionClient(t, api, pdp)
			allowed, err := c.Check(t.Context(), tc.user, "read", tc.resource, tc.opts...)
			if err != nil || !allowed {
				t.Fatalf("Check returned %t, %v; want true, nil", allowed, err)
			}
			onlyRequest(t, pdp).ExpectJSON(t, tc.want)
			api.AssertUntouched()
		})
	}
}

// TestCheckReturnsTheDecision checks that Check returns the decision of the reply, false too.
func TestCheckReturnsTheDecision(t *testing.T) {
	for body, want := range map[string]bool{`{"allow":true}`: true, `{"allow":false}`: false} {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		pdp.Handle(checkRoute, mockpermit.Reply{Body: body})
		allowed, err := decisionClient(t, api, pdp).Check(t.Context(), alice, "read", document)
		if err != nil || allowed != want {
			t.Errorf("Check of the reply %s returned %t, %v; want %t, nil", body, allowed, err,
				want)
		}
	}
}

// TestBulkCheckSendsOneRequestInOrder checks that BulkCheck sends its checks of three tenants in
// one request, in their order, each with its own context, and returns the decisions in that
// order.
func TestBulkCheckSendsOneRequestInOrder(t *testing.T) {
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	pdp.Handle(bulkCheckRoute, mockpermit.Reply{
		Body: `{"allow":[{"allow":true},{"allow":false},{"allow":false},{"allow":true}]}`,
	})
	checks := []CheckRequest{
		{User: alice, Action: "read", Resource: Resource{Type: "document", Tenant: "t3"}},
		{
			User: User{Key: "bob"}, Action: "edit",
			Resource: Resource{Type: "document", Key: "a", Tenant: "t1"},
			Context:  map[string]any{"n": 1},
		},
		{
			User: alice, Action: "read", Resource: Resource{Type: "folder", Tenant: "t2"},
			Context: map[string]any{"n": 2.5},
		},
		{User: alice, Action: "delete", Resource: Resource{Type: "document", Tenant: "t1"}},
	}
	got, err := decisionClient(t, api, pdp).BulkCheck(t.Context(), checks)
	if err != nil {
		t.Fatalf("BulkCheck returned %v", err)
	}
	if diff := cmp.Diff([]bool{true, false, false, true}, got); diff != "" {
		t.Errorf("BulkCheck returned decisions that differ (-want +got):\n%s", diff)
	}
	onlyRequest(t, pdp).ExpectJSON(t, `[
		{"user":{"key":"alice"},"action":"read","resource":{"type":"document","tenant":"t3"}},
		{"user":{"key":"bob"},"action":"edit",
			"resource":{"type":"document","key":"a","tenant":"t1"},"context":{"n":1}},
		{"user":{"key":"alice"},"action":"read","resource":{"type":"folder","tenant":"t2"},
			"context":{"n":2.5}},
		{"user":{"key":"alice"},"action":"delete","resource":{"type":"document","tenant":"t1"}}
	]`)
	api.AssertUntouched()
}

// TestFilterObjectsKeepsEachResource checks that FilterObjects of a []Resource sends one check for
// each resource, with the resource's own key, tenant, attributes and context and the context of
// the call, and returns the resources that the PDP allows as they were given.
func TestFilterObjectsKeepsEachResource(t *testing.T) {
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	pdp.Handle(bulkCheckRoute, mockpermit.Reply{Body: `{"allow":[{"allow":false},{"allow":true}]}`})
	resources := []Resource{
		{
			Type: "document", Key: "a", Tenant: "t1", Attributes: map[string]any{"n": 1},
			Context: map[string]any{"from": "a"},
		},
		{Type: "document", Key: "b", Tenant: "t2", Attributes: map[string]any{}},
	}
	got, err := FilterObjects(t.Context(), decisionClient(t, api, pdp), resources, readCheck,
		WithDecisionContext(map[string]any{"now": 1}))
	if err != nil {
		t.Fatalf("FilterObjects returned %v", err)
	}
	if diff := cmp.Diff(resources[1:], got); diff != "" {
		t.Errorf("FilterObjects returned resources that differ (-want +got):\n%s", diff)
	}
	onlyRequest(t, pdp).ExpectJSON(t, `[
		{"user":{"key":"alice"},"action":"read","resource":{"type":"document","key":"a",
			"tenant":"t1","attributes":{"n":1},"context":{"from":"a"}},"context":{"now":1}},
		{"user":{"key":"alice"},"action":"read",
			"resource":{"type":"document","key":"b","tenant":"t2"},"context":{"now":1}}
	]`)
	api.AssertUntouched()
}

// TestFilterObjectsWhenNoneIsAllowed checks that FilterObjects returns no resource, without an
// error, when the PDP denies each.
func TestFilterObjectsWhenNoneIsAllowed(t *testing.T) {
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	pdp.Handle(bulkCheckRoute, mockpermit.Reply{Body: `{"allow":[{"allow":false}]}`})
	got, err := FilterObjects(t.Context(), decisionClient(t, api, pdp), []Resource{document},
		readCheck)
	if err != nil || len(got) != 0 {
		t.Errorf("FilterObjects returned %v, %v; want no resource and no error", got, err)
	}
}

// report is a type of an application's own, whose values the tests of FilterObjects filter: a
// document with an ID, in a tenant, with a number of pages.
type report struct {
	ID     string
	Tenant string
	Pages  int
}

// reportCheck returns the check whether alice may read r: the instance r.ID of document in the
// tenant of r, with its pages as an attribute.
func reportCheck(r report) CheckRequest {
	return CheckRequest{User: alice, Action: "read", Resource: Resource{
		Type: "document", Key: r.ID, Tenant: r.Tenant, Attributes: map[string]any{"pages": r.Pages},
	}}
}

// TestFilterObjectsReturnsTheCallersValues checks that FilterObjects of values of a type of the
// caller's calls check once for each value, in order, sends the checks in one request, and returns
// the values whose checks the PDP allows, in their order, as they were given.
func TestFilterObjectsReturnsTheCallersValues(t *testing.T) {
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	pdp.Handle(bulkCheckRoute, mockpermit.Reply{
		Body: `{"allow":[{"allow":false},{"allow":true},{"allow":true}]}`,
	})
	reports := []report{
		{ID: "q1", Tenant: "t1", Pages: 3},
		{ID: "q2", Tenant: "t2", Pages: 12},
		{ID: "q3", Tenant: "t1", Pages: 1},
	}
	var called []string
	got, err := FilterObjects(t.Context(), decisionClient(t, api, pdp), reports,
		func(r report) CheckRequest {
			called = append(called, r.ID)
			return reportCheck(r)
		})
	if err != nil {
		t.Fatalf("FilterObjects returned %v", err)
	}
	if diff := cmp.Diff(reports[1:], got); diff != "" {
		t.Errorf("FilterObjects returned reports that differ (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"q1", "q2", "q3"}, called); diff != "" {
		t.Errorf("FilterObjects called check for the reports (-want +got):\n%s", diff)
	}
	onlyRequest(t, pdp).ExpectJSON(t, `[
		{"user":{"key":"alice"},"action":"read","resource":{"type":"document","key":"q1",
			"tenant":"t1","attributes":{"pages":3}}},
		{"user":{"key":"alice"},"action":"read","resource":{"type":"document","key":"q2",
			"tenant":"t2","attributes":{"pages":12}}},
		{"user":{"key":"alice"},"action":"read","resource":{"type":"document","key":"q3",
			"tenant":"t1","attributes":{"pages":1}}}
	]`)
	api.AssertUntouched()
}

// TestFilterObjectsOfPointers checks that FilterObjects of pointers returns the pointers that it
// was given, not copies of what they point to.
func TestFilterObjectsOfPointers(t *testing.T) {
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	pdp.Handle(bulkCheckRoute, mockpermit.Reply{Body: `{"allow":[{"allow":true},{"allow":false}]}`})
	first, second := &report{ID: "q1"}, &report{ID: "q2"}
	got, err := FilterObjects(t.Context(), decisionClient(t, api, pdp), []*report{first, second},
		func(r *report) CheckRequest { return reportCheck(*r) })
	if err != nil || len(got) != 1 || got[0] != first {
		t.Errorf("FilterObjects returned %v, %v; want the pointer to q1 only", got, err)
	}
}

// TestDecisionsMergeTheSharedContext checks that BulkCheck and FilterObjects send the context of
// WithDecisionContext with the context of each check merged over it: as it is for a check without
// a context, and else with the keys of both, the check's value where both have a key, and the
// maps inside merged key by key. Neither the shared context nor a check's context changes.
func TestDecisionsMergeTheSharedContext(t *testing.T) {
	shared := func() map[string]any {
		return map[string]any{
			"now": 1, "flags": []any{"a"},
			"request": map[string]any{"ip": "192.0.2.1", "headers": map[string]any{"agent": "x"}},
		}
	}
	own := func() []map[string]any {
		return []map[string]any{
			nil,
			{"now": 2},
			{"request": map[string]any{"headers": map[string]any{"lang": "en"}, "path": "/r"}},
			{"request": "none", "flags": []any{"b"}, "extra": nil},
		}
	}
	const body = `[
		{"user":{"key":"alice"},"action":"read","resource":{"type":"document","key":"q1",
			"tenant":"t1","attributes":{"pages":1}},
			"context":{"now":1,"flags":["a"],
				"request":{"ip":"192.0.2.1","headers":{"agent":"x"}}}},
		{"user":{"key":"alice"},"action":"read","resource":{"type":"document","key":"q2",
			"tenant":"t1","attributes":{"pages":2}},
			"context":{"now":2,"flags":["a"],
				"request":{"ip":"192.0.2.1","headers":{"agent":"x"}}}},
		{"user":{"key":"alice"},"action":"read","resource":{"type":"document","key":"q3",
			"tenant":"t1","attributes":{"pages":3}},
			"context":{"now":1,"flags":["a"],
				"request":{"ip":"192.0.2.1","headers":{"agent":"x","lang":"en"},"path":"/r"}}},
		{"user":{"key":"alice"},"action":"read","resource":{"type":"document","key":"q4",
			"tenant":"t1","attributes":{"pages":4}},
			"context":{"now":1,"flags":["b"],"request":"none","extra":null}}
	]`
	reports := []report{
		{ID: "q1", Tenant: "t1", Pages: 1},
		{ID: "q2", Tenant: "t1", Pages: 2},
		{ID: "q3", Tenant: "t1", Pages: 3},
		{ID: "q4", Tenant: "t1", Pages: 4},
	}
	const reply = `{"allow":[{"allow":true},{"allow":true},{"allow":false},{"allow":true}]}`
	for name, call := range map[string]func(c *Client, s map[string]any,
		contexts []map[string]any) error{
		"BulkCheck": func(c *Client, s map[string]any, contexts []map[string]any) error {
			checks := make([]CheckRequest, len(reports))
			for i, r := range reports {
				checks[i] = reportCheck(r)
				checks[i].Context = contexts[i]
			}
			got, err := c.BulkCheck(t.Context(), checks, WithDecisionContext(s))
			if diff := cmp.Diff([]bool{true, true, false, true}, got); err == nil && diff != "" {
				t.Errorf("BulkCheck returned decisions that differ (-want +got):\n%s", diff)
			}
			return err
		},
		"FilterObjects": func(c *Client, s map[string]any, contexts []map[string]any) error {
			i := 0
			got, err := FilterObjects(t.Context(), c, reports, func(r report) CheckRequest {
				check := reportCheck(r)
				check.Context = contexts[i]
				i++
				return check
			}, WithDecisionContext(s))
			want := []report{reports[0], reports[1], reports[3]}
			if diff := cmp.Diff(want, got); err == nil && diff != "" {
				t.Errorf("FilterObjects returned reports that differ (-want +got):\n%s", diff)
			}
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			pdp.Handle(bulkCheckRoute, mockpermit.Reply{Body: reply})
			s, contexts := shared(), own()
			if err := call(decisionClient(t, api, pdp), s, contexts); err != nil {
				t.Fatalf("%s returned %v", name, err)
			}
			onlyRequest(t, pdp).ExpectJSON(t, body)
			if diff := cmp.Diff(shared(), s); diff != "" {
				t.Errorf("%s changed the shared context (-before +after):\n%s", name, diff)
			}
			if diff := cmp.Diff(own(), contexts); diff != "" {
				t.Errorf("%s changed the contexts of the checks (-before +after):\n%s", name,
					diff)
			}
			api.AssertUntouched()
		})
	}
}

// TestMergeContext checks the context that a check sends, its own context merged over the shared
// context of its call: the keys of both; for a key of both, two maps merged key by key at every
// depth, and else the check's value, a null, a list, a nil map and a map of another type too; the
// shared context for a check without a context, and the check's own for a call without one.
func TestMergeContext(t *testing.T) {
	for _, tc := range []struct {
		name        string
		shared, own map[string]any
		want        map[string]any
	}{
		{name: "neither", want: nil},
		{name: "two empty maps", shared: map[string]any{}, own: map[string]any{}, want: nil},
		{
			name: "the shared context alone", shared: map[string]any{"a": 1},
			want: map[string]any{"a": 1},
		},
		{
			name: "the shared context and an empty map", shared: map[string]any{"a": 1},
			own: map[string]any{}, want: map[string]any{"a": 1},
		},
		{name: "the own context alone", own: map[string]any{"a": 1}, want: map[string]any{"a": 1}},
		{
			name: "keys of one each", shared: map[string]any{"a": 1}, own: map[string]any{"b": 2},
			want: map[string]any{"a": 1, "b": 2},
		},
		{
			name: "a key of both", shared: map[string]any{"a": 1, "b": "x"},
			own: map[string]any{"a": 2}, want: map[string]any{"a": 2, "b": "x"},
		},
		{
			name: "maps at every depth",
			shared: map[string]any{
				"a": map[string]any{"b": map[string]any{"c": 1, "d": 1}, "e": 1},
			},
			own: map[string]any{"a": map[string]any{"b": map[string]any{"d": 2, "f": 2}}},
			want: map[string]any{
				"a": map[string]any{"b": map[string]any{"c": 1, "d": 2, "f": 2}, "e": 1},
			},
		},
		{
			name:   "an empty map over a map",
			shared: map[string]any{"a": map[string]any{"b": 1}},
			own:    map[string]any{"a": map[string]any{}},
			want:   map[string]any{"a": map[string]any{"b": 1}},
		},
		{
			name: "a map over an empty map", shared: map[string]any{"a": map[string]any{}},
			own:  map[string]any{"a": map[string]any{"b": 1}},
			want: map[string]any{"a": map[string]any{"b": 1}},
		},
		{
			name: "a value over a map", shared: map[string]any{"a": map[string]any{"b": 1}},
			own: map[string]any{"a": "x"}, want: map[string]any{"a": "x"},
		},
		{
			name: "a map over a value", shared: map[string]any{"a": "x"},
			own:  map[string]any{"a": map[string]any{"b": 1}},
			want: map[string]any{"a": map[string]any{"b": 1}},
		},
		{
			name: "null over a map", shared: map[string]any{"a": map[string]any{"b": 1}},
			own: map[string]any{"a": nil}, want: map[string]any{"a": nil},
		},
		{
			name: "a nil map over a map", shared: map[string]any{"a": map[string]any{"b": 1}},
			own:  map[string]any{"a": map[string]any(nil)},
			want: map[string]any{"a": map[string]any(nil)},
		},
		{
			name: "a map over a nil map", shared: map[string]any{"a": map[string]any(nil)},
			own:  map[string]any{"a": map[string]any{"b": 1}},
			want: map[string]any{"a": map[string]any{"b": 1}},
		},
		{
			name: "a list over a list", shared: map[string]any{"a": []any{1, 2}},
			own: map[string]any{"a": []any{3}}, want: map[string]any{"a": []any{3}},
		},
		{
			name:   "a map of another type over a map",
			shared: map[string]any{"a": map[string]any{"b": 1}},
			own:    map[string]any{"a": map[string]string{"c": "x"}},
			want:   map[string]any{"a": map[string]string{"c": "x"}},
		},
		{
			name:   "a map over a map of another type",
			shared: map[string]any{"a": map[string]string{"c": "x"}},
			own:    map[string]any{"a": map[string]any{"b": 1}},
			want:   map[string]any{"a": map[string]any{"b": 1}},
		},
		{
			name:   "a models.Attributes over a map",
			shared: map[string]any{"a": map[string]any{"b": 1}},
			own:    map[string]any{"a": models.Attributes{"c": "x"}},
			want:   map[string]any{"a": models.Attributes{"c": "x"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := mergeContext(tc.shared, tc.own)
			if diff := cmp.Diff(tc.want, nonEmpty(got)); diff != "" {
				t.Errorf("mergeContext(%v, %v) differs (-want +got):\n%s", tc.shared, tc.own,
					diff)
			}
		})
	}
}

// deepMergeOracle merges own over shared as the deep merge of a dict does, the reference that
// FuzzMergeContext compares mergeContext with: each key of own replaces the value of shared,
// unless both values are maps, which it merges in the same way. It returns a new map, also for
// two empty maps, and a new map for each pair of maps that it merges. A nil map is not a map here,
// as JSON writes it as null.
func deepMergeOracle(shared, own map[string]any) map[string]any {
	merged := map[string]any{}
	maps.Copy(merged, shared)
	for key, value := range own {
		sharedMap, sharedOK := merged[key].(map[string]any)
		ownMap, ownOK := value.(map[string]any)
		if sharedOK && ownOK && sharedMap != nil && ownMap != nil {
			merged[key] = deepMergeOracle(sharedMap, ownMap)
		} else {
			merged[key] = value
		}
	}
	return merged
}

// FuzzMergeContext checks mergeContext against deepMergeOracle for two JSON objects, and that it
// changes neither of them.
func FuzzMergeContext(f *testing.F) {
	f.Add(`{"a":{"b":{"c":1,"d":1},"e":1},"f":[1]}`, `{"a":{"b":{"d":2,"f":2}},"f":{"g":null}}`)
	f.Add(`{"a":{"b":1}}`, `{"a":null}`)
	f.Add(`{"a":{}}`, `{"a":{"b":{}}}`)
	f.Add(`{}`, `{"a":1}`)
	f.Add(`{"a":1}`, `{}`)
	f.Fuzz(func(t *testing.T, sharedJSON, ownJSON string) {
		shared, own := fuzzObject(sharedJSON), fuzzObject(ownJSON)
		got := nonEmpty(mergeContext(shared, own))
		want := nonEmpty(deepMergeOracle(shared, own))
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("mergeContext(%s, %s) differs (-want +got):\n%s", sharedJSON, ownJSON, diff)
		}
		if diff := cmp.Diff(fuzzObject(sharedJSON), shared); diff != "" {
			t.Errorf("mergeContext changed the shared context %s:\n%s", sharedJSON, diff)
		}
		if diff := cmp.Diff(fuzzObject(ownJSON), own); diff != "" {
			t.Errorf("mergeContext changed the own context %s:\n%s", ownJSON, diff)
		}
	})
}

// TestDecisionsSendTheDefaultTenant checks that each method sends a resource without a tenant in
// the tenant default and a resource with a tenant in its own, and that FilterObjects returns the
// resources as they were given, the one without a tenant too.
func TestDecisionsSendTheDefaultTenant(t *testing.T) {
	resources := []Resource{
		{Type: "document", Key: "a"},
		{Type: "document", Key: "b", Tenant: "tenant-b"},
	}
	sent := []string{
		`{"user":{"key":"alice"},"action":"read",` +
			`"resource":{"type":"document","key":"a","tenant":"default"}}`,
		`{"user":{"key":"alice"},"action":"read",` +
			`"resource":{"type":"document","key":"b","tenant":"tenant-b"}}`,
	}
	t.Run("Check", func(t *testing.T) {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		reply := mockpermit.Reply{Body: `{"allow":true}`}
		pdp.Handle(checkRoute, reply, reply)
		c := decisionClient(t, api, pdp)
		for _, resource := range resources {
			if _, err := c.Check(t.Context(), alice, "read", resource); err != nil {
				t.Fatalf("Check of %+v returned %v", resource, err)
			}
		}
		requests := pdp.Requests()
		if len(requests) != len(sent) {
			t.Fatalf("the PDP got %d requests, want %d", len(requests), len(sent))
		}
		for i, request := range requests {
			request.ExpectJSON(t, sent[i])
		}
	})
	t.Run("BulkCheck", func(t *testing.T) {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		pdp.Handle(bulkCheckRoute, mockpermit.Reply{Body: `{"allow":[{"allow":true},` +
			`{"allow":true}]}`})
		_, err := decisionClient(t, api, pdp).BulkCheck(t.Context(), []CheckRequest{
			{User: alice, Action: "read", Resource: resources[0]},
			{User: alice, Action: "read", Resource: resources[1]},
		})
		if err != nil {
			t.Fatalf("BulkCheck returned %v", err)
		}
		onlyRequest(t, pdp).ExpectJSON(t, "["+strings.Join(sent, ",")+"]")
	})
	t.Run("FilterObjects", func(t *testing.T) {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		pdp.Handle(bulkCheckRoute, mockpermit.Reply{Body: `{"allow":[{"allow":true},` +
			`{"allow":true}]}`})
		got, err := FilterObjects(t.Context(), decisionClient(t, api, pdp), resources, readCheck)
		if err != nil {
			t.Fatalf("FilterObjects returned %v", err)
		}
		if diff := cmp.Diff(resources, got); diff != "" {
			t.Errorf("FilterObjects returned resources that differ (-want +got):\n%s", diff)
		}
		onlyRequest(t, pdp).ExpectJSON(t, "["+strings.Join(sent, ",")+"]")
	})
}

// decisionCall is a call of a method of decisions with a client, as the tests make it for each
// method.
type decisionCall struct {
	// method names the method.
	method string

	// op is the ID of the operation that the call sends.
	op string

	// route is the route of the operation, as mockpermit.Server.Handle takes it.
	route string

	// call makes the call with c, and returns its error.
	call func(ctx context.Context, c *Client) error
}

// decisionCalls are a call of each method of decisions, of one check, whose reply is the
// reply to one check or to a list of one check.
var decisionCalls = []decisionCall{
	{"Check", opCheck, checkRoute, func(ctx context.Context, c *Client) error {
		_, err := c.Check(ctx, alice, "read", document)
		return err
	}},
	{"BulkCheck", opBulkCheck, bulkCheckRoute, func(ctx context.Context, c *Client) error {
		_, err := c.BulkCheck(ctx, []CheckRequest{
			{User: alice, Action: "read", Resource: document},
		})
		return err
	}},
	{"FilterObjects", opBulkCheck, bulkCheckRoute, func(ctx context.Context, c *Client) error {
		_, err := FilterObjects(ctx, c, []Resource{document}, readCheck)
		return err
	}},
}

// TestDecisionErrorReplies checks that a reply with an error status is an *Error of the decision,
// with the status and the body of the reply, for each method: one that ends the call, such as 400
// or 421, and a 429 or a 503 after the retries. A 422 lists its fields in Validation, and a 401 or
// a 403 of the PDP container, whose body is text, has a hint. Nothing reaches the API.
func TestDecisionErrorReplies(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		// detail is the Detail that the Error reads from the body.
		detail string
		// validation is the Validation that the Error reads from the body.
		validation []ValidationError
		// hint is the Hint of the Error.
		hint string
	}{
		{
			status: http.StatusBadRequest,
			body:   `{"code":400,"message":"the query is not valid"}`,
			detail: "the query is not valid",
		},
		{
			status: http.StatusMisdirectedRequest, body: `{"detail":"update the SDK"}`,
			detail: "update the SDK",
		},
		{
			status: http.StatusUnprocessableEntity,
			body: `{"detail":[{"loc":["body","user","key"],"msg":"field required",` +
				`"type":"value_error.missing"}]}`,
			detail: "body.user.key: field required",
			validation: []ValidationError{{
				Loc: []string{"body", "user", "key"}, Msg: "field required",
				Type: "value_error.missing",
			}},
		},
		{status: http.StatusUnauthorized, body: "Unauthorized", hint: hintPDPKey},
		{
			status: http.StatusForbidden, body: `{"detail":"Forbidden"}`, detail: "Forbidden",
			hint: hintPDPKey,
		},
		{
			status: http.StatusTooManyRequests, body: `{"detail":"Too Many Requests"}`,
			detail: "Too Many Requests",
		},
		{status: http.StatusServiceUnavailable, body: `<html>busy</html>`},
	} {
		retried := tc.status == http.StatusTooManyRequests ||
			tc.status == http.StatusServiceUnavailable
		for _, dc := range decisionCalls {
			t.Run(dc.method+"/"+http.StatusText(tc.status), func(t *testing.T) {
				api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
				reply := mockpermit.Reply{
					Status: tc.status, Body: tc.body,
					Header: http.Header{"Retry-After": {"0"}},
				}
				replies := []mockpermit.Reply{reply}
				if retried {
					replies = append(replies, reply)
				}
				pdp.Handle(dc.route, replies...)
				c := decisionClient(t, api, pdp, WithRetry(RetryPolicy{MaxRetries: 1}))
				err := dc.call(t.Context(), c)
				want := &Error{
					Op:         dc.op,
					Method:     http.MethodPost,
					Route:      strings.TrimPrefix(dc.route, "POST "),
					StatusCode: tc.status,
					Detail:     tc.detail,
					Validation: tc.validation,
					Hint:       tc.hint,
					Body:       []byte(tc.body),
				}
				if diff := cmp.Diff(want, err); diff != "" {
					t.Errorf("%s returned an error that differs (-want +got):\n%s", dc.method,
						diff)
				}
				if n := len(pdp.Requests()); n != len(replies) {
					t.Errorf("%s sent %d requests for status %d, want %d", dc.method, n,
						tc.status, len(replies))
				}
				api.AssertUntouched()
			})
		}
	}
}

// TestDecisionsAreRetried checks that a decision whose first reply is a 503 is sent again, as
// the PDP's decisions change nothing, and returns the decision of the second reply.
func TestDecisionsAreRetried(t *testing.T) {
	for _, dc := range decisionCalls {
		t.Run(dc.method, func(t *testing.T) {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			body := `{"allow":true}`
			if dc.route == bulkCheckRoute {
				body = `{"allow":[{"allow":true}]}`
			}
			pdp.Handle(dc.route, mockpermit.Reply{
				Status: http.StatusServiceUnavailable, Body: `{"detail":"busy"}`,
				Header: http.Header{"Retry-After": {"0"}},
			}, mockpermit.Reply{Body: body})
			if err := dc.call(t.Context(), decisionClient(t, api, pdp)); err != nil {
				t.Errorf("%s returned %v", dc.method, err)
			}
			if n := len(pdp.Requests()); n != 2 {
				t.Errorf("%s sent %d requests, want 2", dc.method, n)
			}
			api.AssertUntouched()
		})
	}
}

// TestDecisionWithoutAReply checks that a decision whose connection is refused returns an *Error
// of the decision with status 0 whose cause is the *url.Error.
func TestDecisionWithoutAReply(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	for _, dc := range decisionCalls {
		clearEnv(t)
		c := mustNew(t, WithAPIKey(canary.Key("refused")), WithAPIURL(srv.URL),
			WithPDPURL(srv.URL), WithRetry(RetryPolicy{}))
		t.Cleanup(func() { _ = c.Close() })
		err := dc.call(t.Context(), c)
		e := mustError(t, err)
		if _, isURLError := errors.AsType[*url.Error](err); !isURLError || e.StatusCode != 0 ||
			e.Op != dc.op {
			t.Errorf("%s returned %v, want the *Error of %s with status 0 that wraps a "+
				"*url.Error", dc.method, err, dc.op)
		}
	}
}

// TestDecisionRepliesAddNoCredential checks that the reply of a decision, whose query can echo
// the check, adds nothing to the client's Set of credentials, not even a value under a
// credential name such as token, while the reply credentials that an operation of the API names
// still join it.
func TestDecisionRepliesAddNoCredential(t *testing.T) {
	const returned = "opaque-returned-value"
	echoed := []string{"opaque-echo-check", "opaque-echo-bulk", "opaque-echo-filter"}
	query := func(value string) string {
		return `{"allow":true,"query":{"context":{"token":"` + value + `"},` +
			`"user":{"key":"alice","attributes":{"password":"` + value + `"}}}}`
	}
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	pdp.Handle(checkRoute, mockpermit.Reply{Body: query(echoed[0])})
	pdp.Handle(bulkCheckRoute,
		mockpermit.Reply{Body: `{"allow":[` + query(echoed[1]) + `]}`},
		mockpermit.Reply{Body: `{"allow":[` + query(echoed[2]) + `]}`})
	api.Handle(route(opSigning),
		mockpermit.Reply{Body: `{"key":"a","issued_value":"` + returned + `"}`})
	c := wireClient(t, api, pdp)
	_, err := c.Check(t.Context(), alice, "read", document,
		WithDecisionContext(map[string]any{"token": echoed[0]}))
	if err != nil {
		t.Fatalf("Check returned %v", err)
	}
	_, err = c.BulkCheck(t.Context(), []CheckRequest{{
		User: alice, Action: "read", Resource: document,
		Context: map[string]any{"token": echoed[1]},
	}})
	if err != nil {
		t.Fatalf("BulkCheck returned %v", err)
	}
	_, err = FilterObjects(t.Context(), c, []Resource{document}, readCheck,
		WithDecisionContext(map[string]any{"token": echoed[2]}))
	if err != nil {
		t.Fatalf("FilterObjects returned %v", err)
	}
	for _, value := range echoed {
		if c.secrets.Contains(value) {
			t.Errorf("the reply of a decision added %s, which it echoed, to the client's Set",
				value)
		}
	}
	if _, err = do[testObject](t.Context(), c, issueRequest); err != nil {
		t.Fatalf("the call of the API returned %v", err)
	}
	if !c.secrets.Contains(returned) {
		t.Error("the reply credentials of an operation of the API did not join the client's Set")
	}
}

// TestMalformedDecisions checks that Check returns an *Error that matches ErrMalformedDecision,
// with the status of the reply and nothing of its body, for each reply in 200-299 that is not a
// JSON object with one key allow whose value is true or false: also one whose allow differs in
// case, such as Allow, or whose allow is there twice. It checks that Check ignores the other
// fields of a reply.
func TestMalformedDecisions(t *testing.T) {
	key := canary.Key("decision")
	for _, body := range []string{
		`{}`, `{"allow":null}`, `{"allow":"true"}`, `{"allow":"false"}`, `{"allow":1}`,
		`{"allow":[true]}`, `{"allow":{}}`, `{"result":true}`, `[true]`, `true`, `null`, ``,
		`{"allow":true`, `{"allow":true} {}`, `<html>` + key + `</html>`,
		`{"Allow":true}`, `{"ALLOW":false}`, `{"allow":false,"Allow":true}`,
		`{"aLLow":true,"allow":false}`, `{"allow":true,"allow":true}`,
		`{"allow":false,"allow":true}`, `{"allow":True}`, `{"allow":true,}`, `{"allow":true]`,
		`{1:true}`, `{"allow"}`, `{"a":1 "allow":true}`,
	} {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		pdp.Handle(checkRoute, mockpermit.Reply{Status: http.StatusOK, Body: body})
		allowed, err := decisionClient(t, api, pdp).Check(t.Context(), alice, "read", document)
		e := mustError(t, err)
		if allowed || !errors.Is(err, ErrMalformedDecision) || e.StatusCode != http.StatusOK ||
			e.Op != opCheck || e.Route != "/allowed" || e.Body != nil ||
			strings.Contains(err.Error(), key) {
			t.Errorf("Check of the reply %q returned %t, %v; want false and a *Error with "+
				"status 200 that matches ErrMalformedDecision and holds nothing of the body",
				body, allowed, err)
		}
	}
	for body, want := range map[string]bool{
		`{"allow":true,"query":{"a":1},"debug":null,"result":false,"new":[1]}`: true,
		`{"result":true,"allow":false}`:                                        false,
		` { "allow" : true , "allowed" : false } `:                             true,
		`{"\u0061llow":false,"query":{"allow":true,"Allow":true}}`:             false,
	} {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		pdp.Handle(checkRoute, mockpermit.Reply{Body: body})
		allowed, err := decisionClient(t, api, pdp).Check(t.Context(), alice, "read", document)
		if err != nil || allowed != want {
			t.Errorf("Check of the reply %s returned %t, %v; want %t, nil", body, allowed, err,
				want)
		}
	}
}

// TestMalformedBulkDecisions checks that BulkCheck and FilterObjects return an *Error that matches
// ErrMalformedDecision for each reply in 200-299 to two checks that does not hold a decision, true
// or false, for each check, under one key allow: also one whose allow, in the reply or in a
// decision, differs in case or is there twice. It checks that they ignore the other fields of a
// reply.
func TestMalformedBulkDecisions(t *testing.T) {
	two := []CheckRequest{
		{User: alice, Action: "read", Resource: document},
		{User: alice, Action: "read", Resource: Resource{Type: "document", Key: "b"}},
	}
	calls := map[string]func(c *Client) error{
		"BulkCheck": func(c *Client) error {
			_, err := c.BulkCheck(t.Context(), two)
			return err
		},
		"FilterObjects": func(c *Client) error {
			_, err := FilterObjects(t.Context(), c, []Resource{two[0].Resource, two[1].Resource},
				readCheck)
			return err
		},
	}
	for _, body := range []string{
		`{}`, `{"allow":null}`, `{"allow":[]}`, `{"allow":[{"allow":true}]}`,
		`{"allow":[{"allow":true},{"allow":true},{"allow":true}]}`,
		`{"allow":[{"allow":true},{}]}`, `{"allow":[{"allow":null},{"allow":true}]}`,
		`{"allow":[{"allow":true},{"allow":"false"}]}`, `{"allow":[true,false]}`,
		`{"allow":[{"allow":true},null]}`, `{"allow":{"0":{"allow":true}}}`,
		`[{"allow":true},{"allow":false}]`, `{"allow":true}`, ``, `<html></html>`,
		`{"Allow":[{"allow":true},{"allow":true}]}`,
		`{"allow":[{"allow":true},{"allow":true}],"ALLOW":[]}`,
		`{"allow":[{"allow":true},{"allow":true}],"allow":[{"allow":true},{"allow":true}]}`,
		`{"allow":[{"Allow":true},{"allow":true}]}`,
		`{"allow":[{"allow":true},{"allow":false,"allow":true}]}`,
		`{"allow":[{"allow":true},{"allow":true,"aLLow":false}]}`,
		`{"allow":[{"allow":true},{"allow":true}]} []`,
	} {
		for name, call := range calls {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			pdp.Handle(bulkCheckRoute, mockpermit.Reply{Body: body})
			err := call(decisionClient(t, api, pdp))
			e := mustError(t, err)
			if !errors.Is(err, ErrMalformedDecision) || e.StatusCode != http.StatusOK ||
				e.Op != opBulkCheck || e.Body != nil {
				t.Errorf("%s of the reply %q returned %v; want a *Error with status 200 that "+
					"matches ErrMalformedDecision", name, body, err)
			}
		}
	}
	for _, body := range []string{
		`{"allow":[{"allow":false,"query":{}},{"allow":true,"debug":{"x":1}}],"new":1}`,
		` { "allow" : [ { "allow" : false } , {"query":{"Allow":true},"allow":true} ] } `,
	} {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		pdp.Handle(bulkCheckRoute, mockpermit.Reply{Body: body})
		got, err := decisionClient(t, api, pdp).BulkCheck(t.Context(), two)
		if err != nil || !cmp.Equal(got, []bool{false, true}) {
			t.Errorf("BulkCheck of the reply %s returned %v, %v; want [false true]", body, got,
				err)
		}
	}
}

// TestBulkReplyWithoutDecisionsHasAHint checks that a bulk reply that holds no decisions, an empty
// or a null list, has the hint about a PDP container older than 0.9.0, for BulkCheck and
// FilterObjects, and that no other malformed decision has a hint, not even an empty list for
// Check.
func TestBulkReplyWithoutDecisionsHasAHint(t *testing.T) {
	two := []CheckRequest{
		{User: alice, Action: "read", Resource: document},
		{User: alice, Action: "edit", Resource: document},
	}
	calls := map[string]struct {
		route string
		call  func(c *Client) error
	}{
		"Check": {checkRoute, func(c *Client) error {
			_, err := c.Check(t.Context(), alice, "read", document)
			return err
		}},
		"BulkCheck": {bulkCheckRoute, func(c *Client) error {
			_, err := c.BulkCheck(t.Context(), two)
			return err
		}},
		"FilterObjects": {bulkCheckRoute, func(c *Client) error {
			_, err := FilterObjects(t.Context(), c, []Resource{document, document}, readCheck)
			return err
		}},
	}
	for name, c := range calls {
		for body, hinted := range map[string]bool{
			`{"allow":[]}`:                  c.route == bulkCheckRoute,
			`{"allow":null}`:                c.route == bulkCheckRoute,
			`{"allow":[{"allow":true}]}`:    false,
			`{}`:                            false,
			`{"allow":[{"allow":true},{}]}`: false,
		} {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			pdp.Handle(c.route, mockpermit.Reply{Body: body})
			err := c.call(decisionClient(t, api, pdp))
			e := mustError(t, err)
			want := ""
			if hinted {
				want = hintNoDecisions
			}
			if e.Hint != want || !errors.Is(err, ErrMalformedDecision) {
				t.Errorf("%s of the reply %s returned the hint %q, want %q and an error that "+
					"matches ErrMalformedDecision: %v", name, body, e.Hint, want, err)
			}
		}
	}
}

// TestMalformedDecisionTexts checks the texts of the errors of malformed decisions, which say
// what is wrong without quoting the reply.
func TestMalformedDecisionTexts(t *testing.T) {
	for _, tc := range []struct {
		route, body, want string
	}{
		{checkRoute, `{}`, "permit: is_allowed_allowed_post: POST /allowed: status 200: " +
			"permit: malformed decision: the reply is not a JSON object with one key allow whose " +
			"value is true or false"},
		{bulkCheckRoute, `[]`, "permit: is_allowed_bulk_allowed_bulk_post: POST /allowed/bulk: " +
			"status 200: permit: malformed decision: the reply is not a JSON object with one key " +
			"allow whose value is a list of decisions, each a JSON object with one key allow " +
			"whose value is true or false"},
		{bulkCheckRoute, `{"allow":[{"allow":true}]}`, "permit: " +
			"is_allowed_bulk_allowed_bulk_post: POST /allowed/bulk: status 200: permit: " +
			"malformed decision: the number of decisions in the reply, 1, is not the number of " +
			"checks, 2"},
		{bulkCheckRoute, `{"allow":[]}`, "permit: is_allowed_bulk_allowed_bulk_post: POST " +
			"/allowed/bulk: status 200: permit: malformed decision: the number of decisions in " +
			"the reply, 0, is not the number of checks, 2: a PDP container older than 0.9.0 " +
			"answers no decisions when its policy engine gives no bulk result, such as before " +
			"its policy has loaded: check the PDP's logs"},
		{bulkCheckRoute, `{"allow":[{"allow":true},{}]}`, "permit: " +
			"is_allowed_bulk_allowed_bulk_post: POST /allowed/bulk: status 200: permit: " +
			"malformed decision: decision 2 of the reply is not a JSON object with one key " +
			"allow whose value is true or false"},
	} {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		pdp.Handle(tc.route, mockpermit.Reply{Body: tc.body})
		c := decisionClient(t, api, pdp)
		var err error
		if tc.route == checkRoute {
			_, err = c.Check(t.Context(), alice, "read", document)
		} else {
			_, err = c.BulkCheck(t.Context(), []CheckRequest{
				{User: alice, Action: "read", Resource: document},
				{User: alice, Action: "edit", Resource: document},
			})
		}
		if err == nil || err.Error() != tc.want {
			t.Errorf("the reply %s gave the error\n%v\nwant\n%s", tc.body, err, tc.want)
		}
	}
}

// TestInvalidDecisions checks that a decision of a user without a key or a resource without a
// type, which every PDP rejects, and one with the zero CheckOption, returns an error that matches
// ErrInvalidConfig and names what is wrong, and sends no request.
func TestInvalidDecisions(t *testing.T) {
	const config = "permit: invalid configuration: "
	const (
		noKey = "the user key is empty; give the key of the user, as the PDP rejects a request " +
			"without one"
		noType = "the resource type is empty; give the key of the resource type, such as " +
			"document, as the PDP rejects a request without one"
		noOption = "the CheckOption is the zero value; build options with the With functions, " +
			"such as WithDecisionContext"
		noCheck = "the function that returns the check of an item is nil; pass one that " +
			"returns the CheckRequest of each item"
	)
	ok := CheckRequest{User: alice, Action: "read", Resource: document}
	for _, tc := range []struct {
		want string
		call func(ctx context.Context, c *Client) error
	}{
		{"Check: user: " + noKey, func(ctx context.Context, c *Client) error {
			_, err := c.Check(ctx, User{FirstName: "Alice"}, "read", document)
			return err
		}},
		{"Check: resource: " + noType, func(ctx context.Context, c *Client) error {
			_, err := c.Check(ctx, alice, "read", Resource{Key: "2026-report"})
			return err
		}},
		{"Check: option 2: " + noOption, func(ctx context.Context, c *Client) error {
			_, err := c.Check(ctx, alice, "read", document, WithDecisionContext(nil),
				CheckOption{})
			return err
		}},
		{"BulkCheck: checks[1].user: " + noKey, func(ctx context.Context, c *Client) error {
			_, err := c.BulkCheck(ctx, []CheckRequest{ok, {Action: "read", Resource: document}})
			return err
		}},
		{"BulkCheck: checks[2].resource: " + noType, func(ctx context.Context, c *Client) error {
			_, err := c.BulkCheck(ctx, []CheckRequest{ok, ok, {User: alice, Action: "read"}})
			return err
		}},
		{"BulkCheck: option 1: " + noOption, func(ctx context.Context, c *Client) error {
			_, err := c.BulkCheck(ctx, []CheckRequest{ok}, CheckOption{})
			return err
		}},
		{"BulkCheck: option 2: " + noOption, func(ctx context.Context, c *Client) error {
			_, err := c.BulkCheck(ctx, nil, WithDecisionContext(nil), CheckOption{})
			return err
		}},
		{
			"FilterObjects: check(items[0]).user: " + noKey,
			func(ctx context.Context, c *Client) error {
				noUser := func(r Resource) CheckRequest {
					return CheckRequest{Action: "read", Resource: r}
				}
				_, err := FilterObjects(ctx, c, []Resource{document}, noUser)
				return err
			},
		},
		{
			"FilterObjects: check(items[1]).resource: " + noType,
			func(ctx context.Context, c *Client) error {
				_, err := FilterObjects(ctx, c, []Resource{document, {Tenant: "t"}}, readCheck)
				return err
			},
		},
		{"FilterObjects: option 1: " + noOption, func(ctx context.Context, c *Client) error {
			_, err := FilterObjects(ctx, c, []Resource{document}, readCheck, CheckOption{})
			return err
		}},
		{"FilterObjects: check: " + noCheck, func(ctx context.Context, c *Client) error {
			_, err := FilterObjects[Resource](ctx, c, []Resource{document}, nil)
			return err
		}},
		{"FilterObjects: check: " + noCheck, func(ctx context.Context, c *Client) error {
			_, err := FilterObjects[Resource](ctx, c, nil, nil)
			return err
		}},
	} {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		err := tc.call(t.Context(), decisionClient(t, api, pdp))
		if !errors.Is(err, ErrInvalidConfig) || err.Error() != config+tc.want {
			t.Errorf("the call returned\n%v\nwant\n%s", err, config+tc.want)
		}
		pdp.AssertUntouched()
		api.AssertUntouched()
	}
}

// TestDecisionBodyThatIsNotJSON checks that a check whose context holds a value that JSON cannot
// hold returns an error that matches ErrInvalidConfig, and sends no request.
func TestDecisionBodyThatIsNotJSON(t *testing.T) {
	nan := WithDecisionContext(map[string]any{"ratio": math.NaN()})
	for _, dc := range []decisionCall{
		{"Check", opCheck, checkRoute, func(ctx context.Context, c *Client) error {
			_, err := c.Check(ctx, alice, "read", document, nan)
			return err
		}},
		{"BulkCheck", opBulkCheck, bulkCheckRoute, func(ctx context.Context, c *Client) error {
			_, err := c.BulkCheck(ctx, []CheckRequest{{
				User: alice, Action: "read", Resource: document,
				Context: map[string]any{"ratio": math.Inf(1)},
			}})
			return err
		}},
		{"FilterObjects", opBulkCheck, bulkCheckRoute, func(ctx context.Context, c *Client) error {
			_, err := FilterObjects(ctx, c, []Resource{document}, readCheck, nan)
			return err
		}},
	} {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		err := dc.call(t.Context(), decisionClient(t, api, pdp))
		want := "permit: invalid configuration: " + dc.op + ": the request body cannot be " +
			"written as JSON"
		if !errors.Is(err, ErrInvalidConfig) || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s returned %v, want an error that starts with %q", dc.method, err, want)
		}
		pdp.AssertUntouched()
	}
}

// TestNoChecksSendNothing checks that BulkCheck and FilterObjects of no checks send no request
// and return an empty list, with a context of the call too, and after Close an error that matches
// ErrClosed, as Check does. FilterObjects calls check for no item.
func TestNoChecksSendNothing(t *testing.T) {
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	c := decisionClient(t, api, pdp)
	shared := WithDecisionContext(map[string]any{"now": 1})
	for _, checks := range [][]CheckRequest{nil, {}} {
		if got, err := c.BulkCheck(t.Context(), checks, shared); err != nil || got == nil ||
			len(got) != 0 {
			t.Errorf("BulkCheck(%#v) returned %#v, %v; want an empty list", checks, got, err)
		}
	}
	calls := 0
	for _, items := range [][]report{nil, {}} {
		got, err := FilterObjects(t.Context(), c, items, func(r report) CheckRequest {
			calls++
			return reportCheck(r)
		}, shared)
		if err != nil || got == nil || len(got) != 0 {
			t.Errorf("FilterObjects(%#v) returned %#v, %v; want an empty list", items, got, err)
		}
	}
	if calls != 0 {
		t.Errorf("FilterObjects of no items called check %d times, want none", calls)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	_, checkErr := c.Check(t.Context(), alice, "read", document)
	_, bulkErr := c.BulkCheck(t.Context(), nil)
	_, filterErr := FilterObjects(t.Context(), c, nil, readCheck)
	for name, err := range map[string]error{
		"Check": checkErr, "BulkCheck": bulkErr, "FilterObjects": filterErr,
	} {
		if !errors.Is(err, ErrClosed) {
			t.Errorf("%s after Close returned %v, want ErrClosed", name, err)
		}
	}
	pdp.AssertUntouched()
	api.AssertUntouched()
}

// fuzzFields returns the n fields of s, a fuzz input, separated by NUL bytes: those that s holds,
// each made valid UTF-8, which encoding/json writes as it is, then empty ones.
func fuzzFields(s string, n int) []string {
	fields := strings.SplitN(s, "\x00", n)
	for i, field := range fields {
		fields[i] = strings.ToValidUTF8(field, "�")
	}
	for len(fields) < n {
		fields = append(fields, "")
	}
	return fields
}

// fuzzObject returns the JSON object that s holds, with each number as a json.Number, or nil when
// s holds none.
func fuzzObject(s string) map[string]any {
	var m map[string]any
	if wire.Decode([]byte(s), &m) != nil {
		return nil
	}
	return m
}

// putText sets m[name] to text, when text is not empty.
func putText(m map[string]any, name, text string) {
	if text != "" {
		m[name] = text
	}
}

// putObject sets m[name] to object, when object is not empty.
func putObject(m map[string]any, name string, object map[string]any) {
	if len(object) > 0 {
		m[name] = object
	}
}

// FuzzCheckBody checks that the body of a check holds each input as it was given, and nothing
// else: the key, the names and the email of the user, the action, and the type and the key of the
// resource, each as given, also when empty for the key of the user, the action and the type,
// which are required, and left out when empty for the others; the tenant of the resource as
// given, or default when empty; and the maps of attributes and of context, with JSON values of
// any type, as given, or left out when empty. The strings of texts and the JSON objects of
// objects are separated by NUL bytes.
func FuzzCheckBody(f *testing.F) {
	f.Add("alice\x00Alice\x00Liddell\x00alice@example.com\x00read\x00document\x002026-report\x00"+
		"tenant-a", []byte(`{"age":30,"big":9007199254740993}`+"\x00"+`{"pages":1.5e3}`+"\x00"+
		`{"from":"<>&"}`+"\x00"+`{"now":1730000000,"nested":{"a":[1,true,null,"x"]}}`))
	f.Add("\x00\x00\x00\x00\x00\x00\x00", []byte("{}\x00null\x00[]\x00\"x\""))
	f.Fuzz(func(t *testing.T, texts string, objects []byte) {
		s := fuzzFields(texts, 8)
		o := fuzzFields(string(objects), 4)
		check := CheckRequest{
			User: User{
				Key: s[0], FirstName: s[1], LastName: s[2], Email: s[3],
				Attributes: fuzzObject(o[0]),
			},
			Action: s[4],
			Resource: Resource{
				Type: s[5], Key: s[6], Tenant: s[7], Attributes: fuzzObject(o[1]),
				Context: fuzzObject(o[2]),
			},
			Context: fuzzObject(o[3]),
		}
		body, err := wire.Encode(check.sent(defaultTenant))
		if err != nil {
			t.Fatalf("encoding %#v: %v", check, err)
		}
		var got map[string]any
		if err := wire.Decode(body, &got); err != nil {
			t.Fatalf("the body %s does not decode: %v", body, err)
		}
		user := map[string]any{"key": check.User.Key}
		putText(user, "first_name", check.User.FirstName)
		putText(user, "last_name", check.User.LastName)
		putText(user, "email", check.User.Email)
		putObject(user, "attributes", check.User.Attributes)
		tenant := check.Resource.Tenant
		if tenant == "" {
			tenant = "default"
		}
		resource := map[string]any{"type": check.Resource.Type, "tenant": tenant}
		putText(resource, "key", check.Resource.Key)
		putObject(resource, "attributes", check.Resource.Attributes)
		putObject(resource, "context", check.Resource.Context)
		want := map[string]any{"user": user, "action": check.Action, "resource": resource}
		putObject(want, "context", check.Context)
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("the body %s differs from the check (-want +got):\n%s", body, diff)
		}
	})
}

package seed

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/permitio/permit-golang/v2/tools/e2e/fake"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework"
)

// projectKey is the project's API key of the fakes of these tests.
const projectKey = "permit_key_FAKEseed"

// startFake starts a fake of the routes of the control plane's spec that the builder and these
// tests send, whose check accepts every body. These tests do not import tools/drift, which
// builds against the SDK, so that the mutation tests can run them in a copy of the tools module;
// TestSeedBuilder in tools/e2e runs the builder against the routes and the structural walker of
// the spec. The routes of the role assignments and of the relationship tuples, which have no item,
// have the operation IDs of the spec, by which the fake knows the filters of their lists and the
// fields that name the object of a removal.
func startFake(t *testing.T) *fake.Fake {
	t.Helper()
	routes := []fake.Route{
		{Method: "POST", Template: "/v2/projects/{proj_id}/envs", Op: "create_environment"},
		{Method: "GET", Template: "/v2/api-key/{proj_id}/{env_id}", Op: "get_environment_api_key"},
	}
	for _, c := range []struct{ collection, item, list, remove string }{
		{"/v2/schema/{proj_id}/{env_id}/resources", "{resource_id}", "", ""},
		{"/v2/schema/{proj_id}/{env_id}/roles", "{role_id}", "", ""},
		{"/v2/schema/{proj_id}/{env_id}/resources/{resource_id}/roles", "{role_id}", "", ""},
		{
			"/v2/schema/{proj_id}/{env_id}/resources/{resource_id}/relations", "{relation_id}",
			"", "",
		},
		{"/v2/facts/{proj_id}/{env_id}/tenants", "{tenant_id}", "", ""},
		{"/v2/facts/{proj_id}/{env_id}/users", "{user_id}", "", ""},
		{"/v2/facts/{proj_id}/{env_id}/resource_instances", "{instance_id}", "", ""},
		{
			"/v2/facts/{proj_id}/{env_id}/role_assignments", "", "list_role_assignments",
			"unassign_role",
		},
		{
			"/v2/facts/{proj_id}/{env_id}/relationship_tuples", "", "list_relationship_tuples",
			"delete_relationship_tuple",
		},
	} {
		routes = append(routes, fake.Route{Method: "POST", Template: c.collection, Op: "create"},
			fake.Route{Method: "GET", Template: c.collection, Op: cmp.Or(c.list, "list")})
		if c.item == "" {
			remove := fake.Route{Method: "DELETE", Template: c.collection, Op: c.remove}
			routes = append(routes, remove)
			continue
		}
		item := c.collection + "/" + c.item
		routes = append(routes, fake.Route{Method: "GET", Template: item, Op: "get"},
			fake.Route{Method: "DELETE", Template: item, Op: "delete"})
	}
	return fake.New(t, fake.Config{
		Routes: routes, Check: func(string, []byte) ([]string, error) { return nil, nil },
		Project: "project", ProjectAPIKey: projectKey,
	})
}

// newAPI returns an API of f with the project's key that sends its requests with client.
func newAPI(t *testing.T, f *fake.Fake, client *http.Client) *framework.API {
	t.Helper()
	api, err := framework.NewAPI(f.URL(), projectKey, client)
	if err != nil {
		t.Fatal(err)
	}
	return api
}

// sent is a request that a harness's builder sent, with the number of objects that the ledger
// held when it was sent.
type sent struct {
	method, uri, body string
	registered        int
}

// harness is a builder of an environment of a fake, whose ledger does not hold the environment,
// with the requests that the builder sent.
type harness struct {
	t       *testing.T
	ledger  *framework.Ledger
	builder *Builder

	// plain is an API of the fake that the harness does not record.
	plain *framework.API

	// schema and facts are the paths of the environment's schema and facts.
	schema, facts string

	mu   sync.Mutex
	sent []sent

	// unapplied reports whether to answer a request with 204 and not send it, as an API that
	// acknowledges a removal and does not apply it; nil sends every request.
	unapplied func(*http.Request) bool
}

// newHarness starts a fake and creates an environment there apart from the harness's ledger, so
// that the environment stays after the ledger's teardown.
func newHarness(t *testing.T) *harness {
	t.Helper()
	f := startFake(t)
	h := &harness{t: t, ledger: &framework.Ledger{}, plain: newAPI(t, f, &http.Client{})}
	env, err := framework.CreateEnvironment(t.Context(), h.plain, &framework.Ledger{}, "project",
		"gosdk-ci-0-1-seed")
	if err != nil {
		t.Fatal(err)
	}
	h.builder = New(newAPI(t, f, &http.Client{Transport: h}), h.ledger, env)
	h.schema = "/v2/schema/" + env.ProjectID + "/" + env.ID
	h.facts = "/v2/facts/" + env.ProjectID + "/" + env.ID
	return h
}

// RoundTrip records req, with the number of objects that the ledger holds, and sends it, or
// answers it with 204 when unapplied reports so.
func (h *harness) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.GetBody != nil {
		reader, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		if body, err = io.ReadAll(reader); err != nil {
			return nil, err
		}
	}
	h.mu.Lock()
	h.sent = append(h.sent, sent{
		req.Method, req.URL.RequestURI(), string(body), h.ledger.Counts().Registered,
	})
	unapplied := h.unapplied
	h.mu.Unlock()
	if unapplied != nil && unapplied(req) {
		return &http.Response{
			StatusCode: http.StatusNoContent,
			Header:     http.Header{},
			Body:       http.NoBody,
			Request:    req,
		}, nil
	}
	return http.DefaultTransport.RoundTrip(req)
}

// take returns the requests that the builder sent, and forgets them.
func (h *harness) take() []sent {
	h.mu.Lock()
	defer h.mu.Unlock()
	taken := h.sent
	h.sent = nil
	return taken
}

// count returns the number of objects of the list at path, which it reads apart from the
// builder.
func (h *harness) count(path string) int {
	h.t.Helper()
	var list []json.RawMessage
	err := h.plain.Call(h.t.Context(), framework.Request{Method: "GET", Path: path}, &list)
	if err != nil {
		h.t.Fatal(err)
	}
	return len(list)
}

// counts returns the number of objects of each list at paths.
func (h *harness) counts(paths []string) []int {
	h.t.Helper()
	var n []int
	for _, path := range paths {
		n = append(n, h.count(path))
	}
	return n
}

// step is a call of a builder, with the name of the object that it registers in the ledger, and
// the path and the body of the request that creates it.
type step struct {
	name       string
	call       func(context.Context, *Builder) error
	path, body string

	// item is the path of the object itself, which the request that removes it and the one that
	// checks that it is gone send. An object without one is removed by a body that names it, and
	// looked for in the list that query filters.
	item           string
	removal, query string
}

// TestBuilder checks the requests of every call of the builder: the ledger holds the object before
// its create is sent, and the teardown removes each object, the last one first, and checks that it
// is gone before it goes on.
func TestBuilder(t *testing.T) {
	h := newHarness(t)
	resources, roles := h.schema+"/resources", h.schema+"/roles"
	ofDocument := resources + "/document"
	tenants, users := h.facts+"/tenants", h.facts+"/users"
	instances, assignments := h.facts+"/resource_instances", h.facts+"/role_assignments"
	tuples := h.facts + "/relationship_tuples"
	resource := func(r Resource) func(context.Context, *Builder) error {
		return func(ctx context.Context, b *Builder) error { return b.Resource(ctx, r) }
	}
	role := func(r Role) func(context.Context, *Builder) error {
		return func(ctx context.Context, b *Builder) error { return b.Role(ctx, r) }
	}
	instance := func(i Instance) func(context.Context, *Builder) error {
		return func(ctx context.Context, b *Builder) error { return b.Instance(ctx, i) }
	}
	assignment := func(a RoleAssignment) func(context.Context, *Builder) error {
		return func(ctx context.Context, b *Builder) error { return b.RoleAssignment(ctx, a) }
	}
	tuple := func(tuple Tuple) func(context.Context, *Builder) error {
		return func(ctx context.Context, b *Builder) error { return b.Tuple(ctx, tuple) }
	}
	const (
		member = `{"user":"u@x.io","role":"member","tenant":"t1"}`
		viewer = `{"user":"u@x.io","role":"viewer","tenant":"t1",` +
			`"resource_instance":"document:d1"}`
		inTenant = `{"subject":"folder:f1","relation":"parent","object":"document:d1",` +
			`"tenant":"t1"}`
		toD1 = `{"subject":"folder:f1","relation":"parent","object":"document:d1"}`
		toD2 = `{"subject":"folder:f1","relation":"parent","object":"document:d2"}`
	)
	steps := []step{
		{
			name: "resource document",
			call: resource(Resource{Key: "document", Actions: []string{"write", "read"}}),
			path: resources,
			body: `{"key":"document","name":"document","actions":{"read":{},"write":{}}}`,
			item: ofDocument,
		},
		{
			name: "resource folder", call: resource(Resource{Key: "folder"}),
			path: resources, body: `{"key":"folder","name":"folder","actions":{}}`,
			item: resources + "/folder",
		},
		{
			name: "role admin",
			call: role(Role{Key: "admin", Permissions: []string{"document:write"}}),
			path: roles, body: `{"key":"admin","name":"admin","permissions":["document:write"]}`,
			item: roles + "/admin",
		},
		{
			name: "role member", call: role(Role{Key: "member"}),
			path: roles, body: `{"key":"member","name":"member"}`, item: roles + "/member",
		},
		{
			name: "resource role viewer of document",
			call: func(ctx context.Context, b *Builder) error {
				return b.ResourceRole(ctx, ResourceRole{
					Resource: "document", Key: "viewer", Permissions: []string{"read"},
				})
			},
			path: ofDocument + "/roles",
			body: `{"key":"viewer","name":"viewer","permissions":["read"]}`,
			item: ofDocument + "/roles/viewer",
		},
		{
			name: "relation parent of document",
			call: func(ctx context.Context, b *Builder) error {
				return b.Relation(ctx, Relation{
					Resource: "document", Key: "parent", SubjectResource: "folder",
				})
			},
			path: ofDocument + "/relations",
			body: `{"key":"parent","name":"parent","subject_resource":"folder"}`,
			item: ofDocument + "/relations/parent",
		},
		{
			name: "tenant t1",
			call: func(ctx context.Context, b *Builder) error { return b.Tenant(ctx, "t1") },
			path: tenants, body: `{"key":"t1","name":"t1"}`, item: tenants + "/t1",
		},
		{
			name: "user u@x.io",
			call: func(ctx context.Context, b *Builder) error {
				return b.User(ctx, "u@x.io")
			},
			path: users, body: `{"key":"u@x.io"}`, item: users + "/u@x.io",
		},
		{
			name: "resource instance document:d1",
			call: instance(Instance{Resource: "document", Key: "d1", Tenant: "t1"}),
			path: instances, body: `{"resource":"document","key":"d1","tenant":"t1"}`,
			item: instances + "/document:d1",
		},
		{
			name: "resource instance folder:f1",
			call: instance(Instance{Resource: "folder", Key: "f1", Tenant: "t1"}),
			path: instances, body: `{"resource":"folder","key":"f1","tenant":"t1"}`,
			item: instances + "/folder:f1",
		},
		{
			name: "role assignment of member to u@x.io in t1",
			call: assignment(RoleAssignment{User: "u@x.io", Role: "member", Tenant: "t1"}),
			path: assignments, body: member, removal: member,
			query: "?role=member&tenant=t1&user=u%40x.io",
		},
		{
			name: "role assignment of viewer to u@x.io in t1 on document:d1",
			call: assignment(RoleAssignment{
				User: "u@x.io", Role: "viewer", Tenant: "t1",
				ResourceInstance: "document:d1",
			}),
			path:    assignments,
			body:    viewer,
			removal: viewer,
			query:   "?resource_instance=document%3Ad1&role=viewer&tenant=t1&user=u%40x.io",
		},
		{
			name: "relationship tuple folder:f1 parent document:d1",
			call: tuple(Tuple{
				Subject: "folder:f1", Relation: "parent", Object: "document:d1", Tenant: "t1",
			}),
			path: tuples, body: inTenant, removal: toD1,
			query: "?object=document%3Ad1&relation=parent&subject=folder%3Af1",
		},
		{
			name: "relationship tuple folder:f1 parent document:d2",
			call: tuple(Tuple{
				Subject: "folder:f1", Relation: "parent", Object: "document:d2",
			}),
			path: tuples, body: toD2, removal: toD2,
			query: "?object=document%3Ad2&relation=parent&subject=folder%3Af1",
		},
	}
	var teardown []sent
	for i, s := range steps {
		if err := s.call(t.Context(), h.builder); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		if got := h.take(); !slices.Equal(got, []sent{{"POST", s.path, s.body, i + 1}}) {
			t.Errorf("%s sent %+v, want a POST to %s with %s after the ledger held it", s.name,
				got, s.path, s.body)
		}
		remove := sent{"DELETE", s.path, s.removal, len(steps)}
		check := sent{"GET", s.path + s.query, "", len(steps)}
		if s.item != "" {
			remove.uri, check.uri = s.item, s.item
		}
		teardown = append([]sent{remove, check}, teardown...)
	}
	var names []string
	for _, s := range steps {
		names = append(names, s.name+" (not removed)")
	}
	want := "the ledger does not reconcile, registered=14 completed=0 verified=0: " +
		strings.Join(names, ", ")
	if err := h.ledger.Reconcile(); err == nil || err.Error() != want {
		t.Errorf("the ledger before the teardown: %v, want %q", err, want)
	}
	collections := []string{resources, roles, tenants, users, instances, assignments, tuples}
	if got := h.counts(collections); !slices.Equal(got, []int{2, 2, 1, 1, 2, 2, 2}) {
		t.Errorf("the fake holds %v objects of %v before the teardown", got, collections)
	}
	if err := h.ledger.Teardown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := h.ledger.Reconcile(); err != nil {
		t.Error(err)
	}
	if got := h.take(); !slices.Equal(got, teardown) {
		t.Errorf("the teardown sent\n%+v\nwant\n%+v", got, teardown)
	}
	if got := h.counts(collections); !slices.Equal(got, make([]int, len(collections))) {
		t.Errorf("the fake holds %v objects of %v after the teardown, want none", got, collections)
	}
}

// TestBuilderChecksUnappliedRemovals tears down objects whose removal the API acknowledges with
// 204 and does not apply. The checks that the role assignment and the tuple are gone, which look
// for them in a list, must fail, and the tenant, which has a route of its own, must be removed and
// checked.
func TestBuilderChecksUnappliedRemovals(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()
	if err := h.builder.Tenant(ctx, "t1"); err != nil {
		t.Fatal(err)
	}
	h.builder.timeout = 50 * time.Millisecond // Of the checks registered from here on, which fail.
	if err := h.builder.RoleAssignment(ctx, RoleAssignment{
		User: "u1", Role: "member", Tenant: "t1",
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.builder.Tuple(ctx, Tuple{
		Subject: "folder:f1", Relation: "parent", Object: "document:doc-1",
	}); err != nil {
		t.Fatal(err)
	}
	assignments, tuples := h.facts+"/role_assignments", h.facts+"/relationship_tuples"
	h.unapplied = func(req *http.Request) bool {
		return req.Method == http.MethodDelete &&
			(req.URL.Path == assignments || req.URL.Path == tuples)
	}
	const (
		assignment = "role assignment of member to u1 in t1"
		tuple      = "relationship tuple folder:f1 parent document:doc-1"
	)
	err := h.ledger.Teardown(ctx)
	for _, name := range []string{assignment, tuple} {
		want := "checking that " + name + " is gone: framework: not done after 50ms"
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Teardown returned %v, want an error with %q", err, want)
		}
	}
	want := "the ledger does not reconcile, registered=3 completed=3 verified=1: " + assignment +
		" (removed, not checked to be gone), " + tuple + " (removed, not checked to be gone)"
	if err := h.ledger.Reconcile(); err == nil || err.Error() != want {
		t.Errorf("Reconcile = %v, want %q", err, want)
	}
	collections := []string{h.facts + "/tenants", assignments, tuples}
	if got := h.counts(collections); !slices.Equal(got, []int{0, 1, 1}) {
		t.Errorf("the fake holds %v objects of %v after the teardown, want 0, 1 and 1", got,
			collections)
	}
}

// TestBuilderRegistersFailedWrites checks that the ledger holds an object whose create fails, as
// the API may have made it, and none that the builder refuses without a request.
func TestBuilderRegistersFailedWrites(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()
	if err := h.builder.Tenant(ctx, "t1"); err != nil {
		t.Fatal(err)
	}
	h.take()
	for i, tc := range []struct {
		name string
		call func() error
		want string
	}{
		{"a second tenant t1", func() error { return h.builder.Tenant(ctx, "t1") }, "answered 409"},
		{"a role of a resource that does not exist", func() error {
			return h.builder.ResourceRole(ctx, ResourceRole{Resource: "nothing", Key: "viewer"})
		}, "answered 404"},
		{"a relation of a resource that does not exist", func() error {
			return h.builder.Relation(ctx, Relation{
				Resource: "nothing", Key: "parent", SubjectResource: "folder",
			})
		}, "answered 404"},
	} {
		if err := tc.call(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s returned %v, want an error with %q", tc.name, err, tc.want)
		}
		if got := h.take(); len(got) != 1 || got[0].registered != i+2 {
			t.Errorf("%s sent %+v, want one request after the ledger held it", tc.name, got)
		}
	}
	for _, tc := range []struct {
		name string
		call func() error
		want string
	}{
		{"a role assignment without a tenant", func() error {
			return h.builder.RoleAssignment(ctx, RoleAssignment{User: "u1", Role: "viewer"})
		}, "seed: the role assignment of viewer to u1 has no tenant, which its removal needs"},
		{"a resource instance without a tenant", func() error {
			return h.builder.Instance(ctx, Instance{Resource: "document", Key: "doc-1"})
		}, "seed: the resource instance document:doc-1 has no tenant, which the API requires"},
	} {
		if err := tc.call(); err == nil || err.Error() != tc.want {
			t.Errorf("%s returned %v, want %q", tc.name, err, tc.want)
		}
		if got := h.take(); len(got) != 0 || h.ledger.Counts().Registered != 4 {
			t.Errorf("%s sent %+v, and the ledger holds %v", tc.name, got, h.ledger.Counts())
		}
	}
	if err := h.ledger.Teardown(ctx); err != nil {
		t.Fatal(err)
	}
	if err := h.ledger.Reconcile(); err != nil {
		t.Error(err)
	}
}

// TestRegister registers a role assignment and a relationship tuple that the test creates apart
// from the builder, as a scenario creates them through the SDK: the registration sends no request,
// and the teardown removes each and checks that it is gone.
func TestRegister(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()
	assignment := RoleAssignment{User: "u1", Role: "member", Tenant: "t1"}
	tuple := Tuple{Subject: "folder:f1", Relation: "parent", Object: "document:doc-1", Tenant: "t1"}
	if err := h.builder.RegisterRoleAssignment(assignment); err != nil {
		t.Fatal(err)
	}
	h.builder.RegisterTuple(tuple)
	if got := h.take(); len(got) != 0 {
		t.Errorf("the registrations sent %+v, want no request", got)
	}
	if err := h.builder.RegisterRoleAssignment(RoleAssignment{User: "u1"}); err == nil {
		t.Error("RegisterRoleAssignment without a tenant returned no error")
	}
	collections := []string{h.facts + "/role_assignments", h.facts + "/relationship_tuples"}
	for i, body := range []any{assignment, tuple} {
		r := framework.Request{Method: http.MethodPost, Path: collections[i], Body: body}
		if err := h.plain.Call(ctx, r, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.ledger.Teardown(ctx); err != nil {
		t.Fatal(err)
	}
	want := framework.Counts{Registered: 2, Completed: 2, Verified: 2}
	if got := h.ledger.Counts(); got != want {
		t.Errorf("the ledger has %v after the teardown, want %v", got, want)
	}
	if got := h.counts(collections); !slices.Equal(got, []int{0, 0}) {
		t.Errorf("the fake holds %v objects of %v after the teardown, want none", got, collections)
	}
}

// TestLists checks that the check of a list looks for the whole identity of an object: a role in
// the tenant is not the one on an instance.
func TestLists(t *testing.T) {
	onDoc := RoleAssignment{
		User: "u1", Role: "viewer", Tenant: "t1", ResourceInstance: "document:doc-1",
	}
	inTenant := RoleAssignment{User: "u1", Role: "viewer", Tenant: "t1"}
	docRow := `{"id": "a1", "user": "u1", "role": "viewer", "tenant": "t1", ` +
		`"resource_instance": "document:doc-1", "user_id": "u"}`
	tenantRow := `{"id": "a2", "user": "u1", "role": "viewer", "tenant": "t1", ` +
		`"resource_instance": null}`
	tuple := tupleKey{Subject: "folder:f1", Relation: "parent", Object: "document:doc-1"}
	tupleRow := `{"subject": "folder:f1", "relation": "parent", "object": "document:doc-1", ` +
		`"tenant": "t1"}`
	for _, tc := range []struct {
		name  string
		check func([]byte) (bool, error)
		body  string
		want  bool
	}{
		{"the role on the instance", lists(onDoc), "[" + tenantRow + "," + docRow + "]", true},
		{"the role in the tenant only", lists(onDoc), "[" + tenantRow + "]", false},
		{"the role on the instance only", lists(inTenant), "[" + docRow + "]", false},
		{"the role in the tenant", lists(inTenant), "[" + docRow + "," + tenantRow + "]", true},
		{"no role", lists(inTenant), "[]", false},
		{"the tuple, in a tenant", lists(tuple), "[" + tupleRow + "]", true},
		{"another subject", lists(tuple), strings.Replace("["+tupleRow+"]", "f1", "f2", 1), false},
	} {
		if got, err := tc.check([]byte(tc.body)); err != nil || got != tc.want {
			t.Errorf("%s: lists = %t, %v; want %t", tc.name, got, err, tc.want)
		}
	}
	if _, err := lists(inTenant)([]byte(tenantRow)); err == nil ||
		!strings.Contains(err.Error(), "decoding the list") {
		t.Errorf("a body that is not a list returned %v", err)
	}
}

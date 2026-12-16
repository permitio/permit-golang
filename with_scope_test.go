package permit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/testkit/concurrent"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/models"
)

// mustWithScope returns c.WithScope(project, environment), and fails the test when it returns an
// error.
func mustWithScope(t *testing.T, c *Client, project, environment string) *Client {
	t.Helper()
	d, err := c.WithScope(project, environment)
	if err != nil {
		t.Fatalf("WithScope(%q, %q): %v", project, environment, err)
	}
	return d
}

// TestWithScopeActsOnItsScope checks that a client that WithScope returns fills the project and
// the environment given into the routes of its calls, those of a service such as Roles too, and
// sends no request for the scope of the API key; that a project alone serves the calls that act
// on a project; and that the client it came from keeps the scope of its key, which it still looks
// up after the client that WithScope returned is closed.
func TestWithScopeActsOnItsScope(t *testing.T) {
	api := mockpermit.NewAPI(t)
	api.Handle(scopeRoute, scopeReply(t, ""))
	api.Handle(route(opInEnvironment), mockpermit.Reply{Body: `{"key":"a"}`},
		mockpermit.Reply{Body: `{"key":"b"}`})
	api.Handle(route(opInProject), mockpermit.Reply{Body: `{"key":"c"}`})
	api.Handle("GET /v2/schema/{proj_id}/{env_id}/roles", mockpermit.Reply{Body: `[]`})
	parent := scopeClient(t, api.URL)
	staging := mustWithScope(t, parent, "other-project", "staging")
	onlyProject := mustWithScope(t, staging, "third-project", "")

	if s, err := staging.Scope(t.Context()); err != nil ||
		s != (Scope{Project: "other-project", Environment: "staging"}) {
		t.Errorf("Scope of the client that WithScope returned is %+v, %v; want the scope given",
			s, err)
	}
	if got, err := getInEnvironment(t.Context(), staging, "a"); err != nil || got.Key != "a" {
		t.Fatalf("the call in the environment returned %+v, %v", got, err)
	}
	if _, err := staging.Roles.List(t.Context(), nil); err != nil {
		t.Fatalf("Roles.List of the client that WithScope returned: %v", err)
	}
	if got, err := getInProject(t.Context(), onlyProject, "c"); err != nil || got.Key != "c" {
		t.Fatalf("the call in the project returned %+v, %v", got, err)
	}
	_, err := getInEnvironment(t.Context(), onlyProject, "x")
	checkScopeError(t, err, opInEnvironment, validate.ScopeEnvironmentMissing, "environment")

	if err := staging.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := getInEnvironment(t.Context(), parent, "b"); err != nil || got.Key != "b" {
		t.Fatalf("the call of the first client returned %+v, %v", got, err)
	}
	var paths []string
	for _, r := range api.Requests() {
		paths = append(paths, r.RawPath)
	}
	want := []string{
		rest.TestPrefix + "facts/other-project/staging/objects/a",
		"/v2/schema/other-project/staging/roles",
		rest.TestPrefix + "projects/third-project/objects/c",
		"/v2/api-key/scope",
		rest.TestPrefix + "facts/" + scopeProjectID + "/" + scopeEnvironmentID + "/objects/b",
	}
	if !slices.Equal(paths, want) {
		t.Errorf("the requests went to\n%q\nwant\n%q: the clients that WithScope returned "+
			"send no scope request", paths, want)
	}
}

// TestWithScopeKeepsThePDPCalls checks that the calls to the PDP of a client that WithScope
// returns, a decision and, with WithFactsViaPDP, a sync of a user, go to the PDP of the client it
// came from without the scope given, which the PDP does not read, while its calls to the API act
// on the scope given.
func TestWithScopeKeepsThePDPCalls(t *testing.T) {
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	pdp.Handle(checkRoute, mockpermit.Reply{Body: `{"allow":true}`})
	pdp.Handle("PUT /facts/users/{user_id}", mockpermit.Reply{Body: userBody})
	api.Handle("GET /v2/schema/{proj_id}/{env_id}/roles", mockpermit.Reply{Body: `[]`})
	parent := decisionClient(t, api, pdp, WithFactsViaPDP(), WithScope("p", "production"))
	staging := mustWithScope(t, parent, "p", "staging")

	if allowed, err := staging.Check(t.Context(), alice, "read", document); err != nil ||
		!allowed {
		t.Fatalf("Check of the client that WithScope returned: %t, %v; want true", allowed, err)
	}
	if _, err := staging.Users.Sync(t.Context(), models.UserCreate{Key: "alice"}); err != nil {
		t.Fatalf("Users.Sync of the client that WithScope returned: %v", err)
	}
	if _, err := staging.Roles.List(t.Context(), nil); err != nil {
		t.Fatalf("Roles.List of the client that WithScope returned: %v", err)
	}
	for _, tc := range []struct {
		server *mockpermit.Server
		want   []string
	}{
		{pdp, []string{"POST /allowed", "PUT /facts/users/alice"}},
		{api, []string{"GET /v2/schema/p/staging/roles"}},
	} {
		var got []string
		for _, r := range tc.server.Requests() {
			got = append(got, r.Method+" "+r.RawPath)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("the requests %q went to %s, want %q", got, tc.server.URL, tc.want)
		}
	}
}

// TestWithScopeRejectsWhatTheOptionRejects checks that WithScope returns no client and the error
// of each scope that the option WithScope rejects, named for the method, and that the client it
// was called on keeps its scope.
func TestWithScopeRejectsWhatTheOptionRejects(t *testing.T) {
	api := mockpermit.NewAPI(t)
	parent := scopeClient(t, api.URL, WithScope("my-project", "production"))
	for _, tc := range []struct {
		project, environment string
		setting              string
		rule                 validate.Rule
	}{
		{"", "production", "Client.WithScope", validate.ScopeEnvironmentWithoutProject},
		{"", "", "Client.WithScope", validate.ScopeProjectEmpty},
		{".", "production", "Client.WithScope: project", validate.PathSegmentDot},
		{"..", "", "Client.WithScope: project", validate.PathSegmentDot},
		{"my-project", "..", "Client.WithScope: environment", validate.PathSegmentDot},
		{"my-project", ".", "Client.WithScope: environment", validate.PathSegmentDot},
		{"a/b", "production", "Client.WithScope: project", validate.PathSegmentUnsendable},
		{"my-project", "50%", "Client.WithScope: environment", validate.PathSegmentUnsendable},
		{"my-project", "a\nb", "Client.WithScope: environment", validate.PathSegmentUnsendable},
		{"a?b", "..", "Client.WithScope: project", validate.PathSegmentUnsendable},
	} {
		t.Run(tc.project+"/"+tc.environment, func(t *testing.T) {
			d, err := parent.WithScope(tc.project, tc.environment)
			checkConfigError(t, d, err, tc.setting, tc.rule)
		})
	}
	if s := knownScope(parent); s != (Scope{Project: "my-project", Environment: "production"}) {
		t.Errorf("after the rejected scopes, the client's scope is %v, want the one it had", s)
	}
	api.AssertUntouched()
}

// TestWithScopeKeepsTheSettings checks that a client that WithScope returns has each setting of
// the client that it came from, for each option of New but WithScope, whose scope it replaces,
// and shares its connections, its operations and the credentials that it replaces.
func TestWithScopeKeepsTheSettings(t *testing.T) {
	for name, effect := range optionEffects {
		if name == "WithScope" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			clearEnv(t)
			opts := append(localOptions(), effect.needs...)
			parent := mustNew(t, append(opts, effect.option)...)
			t.Cleanup(func() { _ = parent.Close() })
			d := mustWithScope(t, parent, "derived-project", "derived-environment")
			if got, want := effect.setting(d), effect.setting(parent); got != want {
				t.Errorf("with %v, the client that WithScope returned has %v, want %v as the "+
					"client it came from", effect.option, got, want)
			}
		})
	}
	clearEnv(t)
	parent := mustNew(t, localOptions()...)
	d := mustWithScope(t, parent, "derived-project", "derived-environment")
	want := Scope{Project: "derived-project", Environment: "derived-environment"}
	if s := knownScope(d); s != want {
		t.Errorf("the client that WithScope returned has the scope %v, want the one given", s)
	}
	if d.httpClient != parent.httpClient || d.sender != parent.sender ||
		d.secrets != parent.secrets || d.logger != parent.logger ||
		d.registry != parent.registry {
		t.Error("the client that WithScope returned does not share the http.Client, the " +
			"sender, the Set, the logger and the registry of the client it came from")
	}
	if d.transport != nil {
		t.Error("the client that WithScope returned owns a transport, which its Close closes")
	}
	if got, want := d.String(), parent.String(); got != want {
		t.Errorf("the client that WithScope returned prints as %s, want %s", got, want)
	}
}

// TestWithScopeServicesCallTheirClient checks that each service of a client that WithScope
// returns sends its calls through that client, so that they act on its scope, and not through
// the client that it came from.
func TestWithScopeServicesCallTheirClient(t *testing.T) {
	clearEnv(t)
	parent := mustNew(t, localOptions()...)
	d := mustWithScope(t, parent, "derived-project", "derived-environment")
	services := serviceClients(t, d)
	if len(services) == 0 {
		t.Fatal("the Client has no service fields; the test checks nothing")
	}
	for name, client := range services {
		if client != d {
			t.Errorf("the service %s of the client that WithScope returned calls %p, want %p",
				name, client, d)
		}
	}
}

// serviceClients returns the client that each service of c calls, by the name of its field.
func serviceClients(t *testing.T, c *Client) map[string]*Client {
	t.Helper()
	out := map[string]*Client{
		"APIKeys": c.APIKeys.client, "Projects": c.Projects.client,
		"PolicyGuards": c.PolicyGuards.client,
		"Environments": c.Environments.client, "Resources": c.Resources.client,
		"Tenants": c.Tenants.facts.client, "ResourceActions": c.ResourceActions.client,
		"ResourceActionGroups": c.ResourceActionGroups.client,
		"ResourceAttributes":   c.ResourceAttributes.client,
		"ResourceRelations":    c.ResourceRelations.client, "Roles": c.Roles.client,
		"ResourceRoles": c.ResourceRoles.client, "ImplicitGrants": c.ImplicitGrants.client,
		"UserAttributes": c.UserAttributes.client, "ConditionSets": c.ConditionSets.client,
		"ConditionSetRules": c.ConditionSetRules.client, "Users": c.Users.facts.client,
		"RoleAssignments":    c.RoleAssignments.facts.client,
		"ResourceInstances":  c.ResourceInstances.facts.client,
		"RelationshipTuples": c.RelationshipTuples.facts.client,
		"ProxyConfigs":       c.ProxyConfigs.client, "Groups": c.Groups.client,
		"PDPs": c.PDPs.client, "AuditLogs": c.AuditLogs.client,
		"UserInvites": c.UserInvites.client, "Elements": c.Elements.client,
		"ElementsConfigs": c.ElementsConfigs.client, "AccessRequests": c.AccessRequests.client,
		"AuthZEN": c.AuthZEN.client,
	}
	if got, want := len(out), serviceFields(); got != want {
		t.Errorf("count sentinel: serviceClients names %d services, and the Client has %d "+
			"exported fields; add the new service", got, want)
	}
	return out
}

// serviceFields returns the number of exported fields of Client, each a service.
func serviceFields() int {
	n := 0
	for field := range reflect.TypeFor[Client]().Fields() {
		if field.IsExported() {
			n++
		}
	}
	return n
}

// TestWithScopeSharesTheConnections checks that the calls of a client, of a client that
// WithScope returns from it and of one that WithScope returns from that one all go over one
// connection.
func TestWithScopeSharesTheConnections(t *testing.T) {
	api := mockpermit.NewAPI(t)
	replies := make([]mockpermit.Reply, 4)
	for i := range replies {
		replies[i] = mockpermit.Reply{Body: `{"key":"` + strconv.Itoa(i) + `"}`}
	}
	api.Handle(route(opInEnvironment), replies...)
	parent := scopeClient(t, api.URL, WithScope("p", "e"))
	d := mustWithScope(t, parent, "p", "e2")
	dd := mustWithScope(t, d, "p", "e3")
	for i, c := range []*Client{parent, d, dd, parent} {
		if _, err := getInEnvironment(t.Context(), c, strconv.Itoa(i)); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if got := api.Connections(); got != 1 {
		t.Errorf("4 calls of 3 clients opened %d connections, want 1", got)
	}
}

// TestWithScopeSharesTheSet checks that a credential that a call of one client returns is
// replaced in the errors and the Debug lines of the other: from the client that WithScope
// returned to the one it came from, and back.
func TestWithScopeSharesTheSet(t *testing.T) {
	const (
		issuedByDerived = "opaque-issued-by-derived"
		issuedByParent  = "opaque-issued-by-parent"
	)
	logger, logged := debugLog()
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	api.Handle(route(opSigning),
		mockpermit.Reply{Body: `{"key":"a","issued_value":"` + issuedByDerived + `"}`},
		mockpermit.Reply{Body: `{"key":"b","issued_value":"` + issuedByParent + `"}`})
	echo := mockpermit.Reply{
		Status: http.StatusBadRequest,
		Body: `{"message":"the values ` + issuedByDerived + ` and ` + issuedByParent +
			` expired"}`,
	}
	api.Handle(route(opGet), echo, echo)
	parent := wireClient(t, api, pdp, WithLogger(logger))
	t.Cleanup(func() { _ = parent.Close() })
	d := mustWithScope(t, parent, "p", "e")
	if _, err := do[testObject](t.Context(), d, issueRequest); err != nil {
		t.Fatal(err)
	}
	if _, err := do[testObject](t.Context(), parent, issueRequest); err != nil {
		t.Fatal(err)
	}
	_, parentErr := do[testObject](t.Context(), parent, get("a"))
	_, derivedErr := do[testObject](t.Context(), d, get("a"))
	scanner := canary.NewScanner(issuedByDerived, issuedByParent)
	for _, err := range []error{parentErr, derivedErr} {
		e := mustError(t, err)
		_, _ = fmt.Fprintf(scanner, "%v %s %s\n", err, e.Detail, e.Body)
	}
	_, _ = scanner.Write(logged())
	scanner.Check(t)
}

// fire sends the request of opFire with c, which connectionServer answers with 204.
func fire(ctx context.Context, c *Client) error {
	return c.doNoValue(ctx, request{op: opFire.ID, target: apiTarget})
}

// TestWithScopeClose checks the Close of a client that WithScope returns, which ends its own
// calls and leaves the connections open, and the Close of the client that New built, which
// closes them and ends the calls of every client that WithScope returned from it, at any depth.
func TestWithScopeClose(t *testing.T) {
	srv, closed := connectionServer(t)
	parent := urlClient(t, canary.Key("withscopeclose"), srv.URL, WithScope("p", "e"))
	d := mustWithScope(t, parent, "p", "e2")
	if err := fire(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if err := d.Close(); err != nil {
			t.Errorf("Close %d of the client that WithScope returned: %v, want nil", i+1, err)
		}
	}
	if err := fire(t.Context(), d); !errors.Is(err, ErrClosed) {
		t.Errorf("a call after its Close returned %v, want ErrClosed", err)
	}
	if _, err := d.WithScope("p", "e3"); !errors.Is(err, ErrClosed) {
		t.Errorf("WithScope after Close returned %v, want ErrClosed", err)
	}
	select {
	case <-closed:
		t.Fatal("Close of the client that WithScope returned closed the shared connection")
	case <-time.After(50 * time.Millisecond):
	}
	if err := fire(t.Context(), parent); err != nil {
		t.Fatalf("a call of the first client after the Close of the other: %v", err)
	}

	other := mustWithScope(t, parent, "p", "e3")
	deeper := mustWithScope(t, other, "p", "e4")
	if err := parent.Close(); err != nil {
		t.Fatal(err)
	}
	waitClosed(t, closed, func() {}, "Close of the first client left its idle connection open")
	for name, c := range map[string]*Client{"other": other, "deeper": deeper} {
		if err := fire(t.Context(), c); !errors.Is(err, ErrClosed) {
			t.Errorf("a call of %s after the Close of the first client returned %v, want "+
				"ErrClosed", name, err)
		}
		if _, err := c.Scope(t.Context()); !errors.Is(err, ErrClosed) {
			t.Errorf("Scope of %s after the Close of the first client returned %v, want "+
				"ErrClosed", name, err)
		}
		if _, err := c.WithScope("p", "e5"); !errors.Is(err, ErrClosed) {
			t.Errorf("WithScope of %s after the Close of the first client returned %v, want "+
				"ErrClosed", name, err)
		}
	}
	if _, err := parent.WithScope("p", "e5"); !errors.Is(err, ErrClosed) {
		t.Errorf("WithScope after Close returned %v, want ErrClosed", err)
	}
	runtime.KeepAlive(parent)
}

// TestWithScopeIsSafeForConcurrentUse calls WithScope of one client from 48 goroutines under
// -race, while some of them call the client itself and close the clients that WithScope
// returned, and checks that each call reaches the route of its own scope.
func TestWithScopeIsSafeForConcurrentUse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		segments := strings.Split(r.URL.Path, "/")
		// The route is /__test/facts/{proj_id}/{env_id}/objects/{object_id}.
		key := strings.Join([]string{segments[3], segments[4], segments[6]}, ".")
		_, _ = io.WriteString(w, `{"key":"`+key+`"}`)
	}))
	t.Cleanup(srv.Close)
	parent := scopeClient(t, srv.URL, WithScope("parent", "env"))
	err := concurrent.Run(t, 48, 30*time.Second, func(ctx context.Context, i int) error {
		n := strconv.Itoa(i)
		c, want := parent, "parent.env."+n
		if i%4 != 0 {
			d, err := parent.WithScope("project-"+n, "env-"+n)
			if err != nil {
				return err
			}
			c, want = d, "project-"+n+".env-"+n+"."+n
		}
		got, err := getInEnvironment(ctx, c, n)
		if err != nil {
			return err
		}
		if got.Key != want {
			return fmt.Errorf("call %d reached %q, want %q", i, got.Key, want)
		}
		if c == parent || i%3 != 0 {
			return nil
		}
		if err := c.Close(); err != nil {
			return err
		}
		if _, err := getInEnvironment(ctx, c, n); !errors.Is(err, ErrClosed) {
			return fmt.Errorf("call %d after Close returned %w, want ErrClosed", i, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := getInEnvironment(t.Context(), parent, "last"); err != nil ||
		got.Key != "parent.env.last" {
		t.Errorf("the first client after the others closed returned %+v, %v", got, err)
	}
}

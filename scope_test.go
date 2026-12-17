package permit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/testkit/concurrent"
	"github.com/permitio/permit-golang/v2/internal/testkit/leak"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
)

// The IDs that the scope fixtures in testdata/replies hold, mostly zeros so that the secret scan
// does not take them for credentials.
const (
	scopeProjectID     = "00000000-0000-4000-8000-000000000002"
	scopeEnvironmentID = "00000000-0000-4000-8000-000000000003"
)

// scopeRoute is the route of the scope lookup, as mockpermit.Server.Handle takes it.
const scopeRoute = "GET /v2/api-key/scope"

// The test-only operations of the scope tests: one of each key level, as a method that gets an
// object of an environment, one that gets an object of a project, and one that lists the projects
// of the organization, such as ProjectsService.List, would call; and one that an
// environment-level key may call and whose route fills only {proj_id}, as a method that lists the
// environments of the project would call.
var (
	opInEnvironment = rest.Op{
		ID: "test_in_environment", Method: http.MethodGet,
		Route:      rest.TestPrefix + "facts/{proj_id}/{env_id}/objects/{object_id}",
		Idempotent: true, KeyLevel: rest.EnvironmentLevel, ResponseModel: "TestObject",
	}
	opInProject = rest.Op{
		ID: "test_in_project", Method: http.MethodGet,
		Route:      rest.TestPrefix + "projects/{proj_id}/objects/{object_id}",
		Idempotent: true, KeyLevel: rest.ProjectLevel, ResponseModel: "TestObject",
	}
	opProjects = rest.Op{
		ID: "test_projects", Method: http.MethodGet, Route: rest.TestPrefix + "projects",
		Idempotent: true, KeyLevel: rest.OrganizationLevel, MaxPerPage: 100,
		ResponseModel: "TestObject",
	}
	opEnvironments = rest.Op{
		ID: "test_environments", Method: http.MethodGet,
		Route:      rest.TestPrefix + "projects/{proj_id}/environments",
		Idempotent: true, KeyLevel: rest.EnvironmentLevel, MaxPerPage: 100,
		ResponseModel: "TestObject",
	}
)

// scopeClient returns a test client with the scope tests' operations, mockpermit's API key and
// opts, whose API URL is apiURL, and closes it when the test ends.
func scopeClient(t *testing.T, apiURL string, opts ...Option) *Client {
	t.Helper()
	clearEnv(t)
	base := []Option{WithAPIKey(mockpermit.APIKey), WithAPIURL(apiURL), WithPDPURL(codeURL)}
	c := newTestClient(t, append(base, opts...), opInEnvironment, opInProject, opProjects,
		opEnvironments)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// scopeReply returns the reply fixture testdata/replies/get_api_key_scope.200<suffix>.json, such
// as the scope of a project-level key for the suffix .project.
func scopeReply(t *testing.T, suffix string) mockpermit.Reply {
	t.Helper()
	body, err := os.ReadFile("testdata/replies/get_api_key_scope.200" + suffix + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return mockpermit.Reply{Body: string(body)}
}

// getInEnvironment gets the object key of the client's environment, as a method of the SDK does:
// it fills {proj_id} and {env_id} from the client's scope.
func getInEnvironment(ctx context.Context, c *Client, key string) (*testObject, error) {
	project, environment, err := c.scopeFor(ctx, opInEnvironment.ID)
	if err != nil {
		return nil, err
	}
	return do[testObject](ctx, c, request{
		op: opInEnvironment.ID, target: apiTarget, params: []string{project, environment, key},
	})
}

// getInProject gets the object key of the client's project, as a method of the SDK does.
func getInProject(ctx context.Context, c *Client, key string) (*testObject, error) {
	project, _, err := c.scopeFor(ctx, opInProject.ID)
	if err != nil {
		return nil, err
	}
	return do[testObject](ctx, c, request{
		op: opInProject.ID, target: apiTarget, params: []string{project, key},
	})
}

// listProjects lists the projects of the organization, as a method of the SDK does.
func listProjects(ctx context.Context, c *Client) error {
	if _, _, err := c.scopeFor(ctx, opProjects.ID); err != nil {
		return err
	}
	_, err := doList[testObject](ctx, c, request{op: opProjects.ID, target: apiTarget},
		arrayOrPageShape)
	return err
}

// listEnvironments lists the environments of the client's project, as a method of the SDK does:
// it fills {proj_id} from the client's scope.
func listEnvironments(ctx context.Context, c *Client) error {
	project, _, err := c.scopeFor(ctx, opEnvironments.ID)
	if err != nil {
		return err
	}
	_, err = doList[testObject](ctx, c, request{
		op: opEnvironments.ID, target: apiTarget, params: []string{project},
	}, arrayOrPageShape)
	return err
}

// TestScopeConcurrentFirstCalls makes the first calls of a client from 50 goroutines that a start
// barrier releases together, under -race, and checks that they share one scope request, which
// the server answers once every call has started, and that each call gets its object.
func TestScopeConcurrentFirstCalls(t *testing.T) {
	leak.Check(t)
	const callers = 50
	var started, scopeRequests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/api-key/scope" {
			key := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			_, _ = io.WriteString(w, `{"key":"`+key+`"}`)
			return
		}
		scopeRequests.Add(1)
		// Hold the reply until every call has started, so that they all wait for this request.
		for deadline := time.Now().Add(10 * time.Second); started.Load() < callers &&
			time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(20 * time.Millisecond)
		_, _ = io.WriteString(w, `{"organization_id":"o","project_id":"p","environment_id":"e"}`)
	}))
	t.Cleanup(srv.Close)
	c := scopeClient(t, srv.URL)

	err := concurrent.Run(t, callers, 30*time.Second, func(ctx context.Context, i int) error {
		started.Add(1)
		key := strconv.Itoa(i)
		got, err := getInEnvironment(ctx, c, key)
		if err != nil {
			return err
		}
		if got.Key != key {
			return fmt.Errorf("got the object %q, want %q", got.Key, key)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := scopeRequests.Load(); n != 1 {
		t.Errorf("%d first calls sent %d scope requests, want 1", callers, n)
	}
}

// TestScopeWithACanceledContext checks that a call whose context has ended returns a *Error of
// the lookup that matches context.Canceled, and sends no request: it runs in a synctest bubble,
// so that a lookup that the calls started would have sent its request by the time every
// goroutine of the bubble waits.
func TestScopeWithACanceledContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		counter := &countingTransport{}
		c := scopeClient(t, codeURL, WithHTTPClient(&http.Client{Transport: counter}))
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, scopeErr := c.Scope(ctx)
		_, callErr := getInEnvironment(ctx, c, "a")
		for name, err := range map[string]error{"Scope": scopeErr, "the call": callErr} {
			e := mustError(t, err)
			if !errors.Is(err, context.Canceled) || e.Op != opGetAPIKeyScope ||
				e.Route != "/v2/api-key/scope" {
				t.Errorf("%s returned %v, want the lookup's *Error that matches "+
					"context.Canceled", name, err)
			}
		}
		synctest.Wait()
		if n := counter.requests.Load(); n != 0 {
			t.Errorf("the calls with an ended context sent %d requests, want none", n)
		}
	})
}

// TestCloseEndsTheScopeLookup closes the client while a call waits for the lookup: the call
// returns ErrClosed, the lookup's request ends, and no goroutine of it keeps running.
func TestCloseEndsTheScopeLookup(t *testing.T) {
	leak.Check(t)
	arrived := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(arrived)
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	c := scopeClient(t, srv.URL)
	waiting := make(chan error, 1)
	go func() {
		_, err := c.Scope(t.Context())
		waiting <- err
	}()
	<-arrived
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-waiting:
		// The error is ErrClosed, as for a call that starts after Close, and not the *Error of
		// the request that Close ended.
		if _, isError := errors.AsType[*Error](err); isError || !errors.Is(err, ErrClosed) {
			t.Errorf("the call that waited at Close returned %v, want ErrClosed", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Close did not end the lookup")
	}
}

// checkScopeError checks that err is the error of a call of op whose scope breaks rule, which names
// the operation, or nil for the zero Rule.
func checkScopeError(t *testing.T, err error, op rest.Op, rule validate.Rule) {
	t.Helper()
	if rule == (validate.Rule{}) {
		if err != nil {
			t.Errorf("the call of %s returned %v", op.ID, err)
		}
		return
	}
	ce, ok := errors.AsType[*configError](err)
	if !ok || !errors.Is(err, ErrInvalidConfig) || ce.rule != rule || ce.setting != op.ID {
		t.Errorf("the call of %s returned %v, want the error of the rule %s", op.ID, err, rule.ID)
	}
}

// TestScopeOfEachKey checks what the calls of a client act on, for each level of its API key and
// for WithScope. A call acts on the parts of the scope that its route fills, whatever the KeyLevel
// of its operation; one whose route fills a part that the scope lacks sends no request. A call of
// the organization looks nothing up, and the calls after it share one lookup, which WithScope
// saves.
func TestScopeOfEachKey(t *testing.T) {
	for _, tc := range []struct {
		name string
		// suffix is that of the fixture that answers the lookup, when opts has no WithScope.
		suffix string
		opts   []Option
		want   Scope
		// inEnvironment and inProject are the rules that a call of an environment and of a
		// project break.
		inEnvironment, inProject validate.Rule
	}{
		{
			name: "an environment-level key",
			want: Scope{Project: scopeProjectID, Environment: scopeEnvironmentID},
		},
		{
			name: "a project-level key", suffix: ".project", want: Scope{Project: scopeProjectID},
			inEnvironment: validate.ScopeEnvironmentMissing,
		},
		{
			name: "an organization-level key", suffix: ".organization",
			inEnvironment: validate.ScopeProjectMissing, inProject: validate.ScopeProjectMissing,
		},
		{
			name: "an organization-level key with nulls", suffix: ".organization-null",
			inEnvironment: validate.ScopeProjectMissing, inProject: validate.ScopeProjectMissing,
		},
		{
			name: "WithScope", opts: []Option{WithScope("my-project", "production")},
			want: Scope{Project: "my-project", Environment: "production"},
		},
		{
			name: "WithScope of a project", opts: []Option{WithScope("my-project", "")},
			want: Scope{Project: "my-project"}, inEnvironment: validate.ScopeEnvironmentMissing,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			object := mockpermit.Reply{Body: `{"key":"a"}`}
			list := mockpermit.Reply{Body: `[{"key":"a"}]`}
			project := rest.TestPrefix + "projects/" + tc.want.Project
			api.Handle(route(opProjects), list)
			want := []string{rest.TestPrefix + "projects"}
			if tc.opts == nil {
				api.Handle(scopeRoute, scopeReply(t, tc.suffix))
				want = append(want, "/v2/api-key/scope")
			}
			if tc.inEnvironment == (validate.Rule{}) {
				api.Handle(route(opInEnvironment), object)
				want = append(want, rest.TestPrefix+"facts/"+tc.want.Project+"/"+
					tc.want.Environment+"/objects/a")
			}
			if tc.inProject == (validate.Rule{}) {
				api.Handle(route(opInProject), object)
				api.Handle(route(opEnvironments), list)
				want = append(want, project+"/objects/a", project+"/environments")
			}
			c := scopeClient(t, api.URL, tc.opts...)

			checkScopeError(t, listProjects(t.Context(), c), opProjects, validate.Rule{})
			if s, err := c.Scope(t.Context()); err != nil || s != tc.want {
				t.Errorf("Scope returned %+v, %v; want %+v", s, err, tc.want)
			}
			_, err := getInEnvironment(t.Context(), c, "a")
			checkScopeError(t, err, opInEnvironment, tc.inEnvironment)
			_, err = getInProject(t.Context(), c, "a")
			checkScopeError(t, err, opInProject, tc.inProject)
			checkScopeError(t, listEnvironments(t.Context(), c), opEnvironments, tc.inProject)

			var paths []string
			for _, r := range api.Requests() {
				paths = append(paths, r.RawPath)
			}
			if diff := cmp.Diff(want, paths); diff != "" {
				t.Errorf("the requests differ (-want +got):\n%s", diff)
			}
		})
	}
}

// TestScopeForAnUnknownOperation checks that scopeFor names an operation that the registry does
// not hold, and looks nothing up.
func TestScopeForAnUnknownOperation(t *testing.T) {
	api := mockpermit.NewAPI(t)
	c := scopeClient(t, api.URL)
	_, _, err := c.scopeFor(t.Context(), "no_such_op")
	want := "permit: the operation no_such_op is not in the client's operation registry"
	if err == nil || err.Error() != want {
		t.Errorf("scopeFor of an unknown operation returned %v, want %q", err, want)
	}
	api.AssertUntouched()
}

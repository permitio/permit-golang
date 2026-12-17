package permit_test

import (
	"context"
	"errors"
	"fmt"
	"go/token"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/surface"
	"github.com/permitio/permit-golang/v2/internal/testkit/faketb"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/transport"
)

// wireCase is the wire test of a public method: the request the method must send, the reply it
// gets and the result it must return, and an error reply of the API with the error the method
// must return for it. A method can have more than one case, such as one for each of its options.
// TestWireCases runs each case in each of its modes, as runWireCase describes.
type wireCase struct {
	// Method is the method, as its type and name, such as UsersService.Get.
	Method string

	// Op is the operationId of the route's operation in the API spec, such as get_user.
	Op string

	// Route is the route that the request goes to, as mockpermit.Server.Handle takes it, such as
	// "GET /v2/facts/{proj_id}/{env_id}/users/{user_id}".
	Route string

	// Modes lists the ways the client sends the request; the case runs once in each. A case of
	// an operation of the facts API lists apiMode and factsViaPDPMode, and no other case lists
	// factsViaPDPMode.
	Modes []wireMode

	// Call calls the method with the client c, as the case's request needs, such as
	// func(ctx context.Context, c *permit.Client) (any, error) { return c.Scope(ctx) }, and
	// returns its result and its error. A method that returns only an error returns
	// wireNoResult{} with it.
	Call func(ctx context.Context, c *permit.Client) (any, error)

	// Request is the request the method must send.
	Request wireRequest

	// Reply is the reply to Request.
	Reply mockpermit.Reply

	// WantResult is the result the method must return for Reply, or wireNoResult{} when the
	// method returns only an error.
	WantResult any

	// ErrorReply is an error reply of the API to Request, with the API's error body.
	ErrorReply mockpermit.Reply

	// WantErr is the error the method must return for ErrorReply. In factsViaPDPMode, the
	// runner expects the route of a *permit.Error under /facts.
	WantErr error

	// Credential is what the request carries in Authorization after "Bearer " in place of
	// mockpermit.APIKey, such as the token of a login of Permit Elements, or empty for the API
	// key. The server of the case serves its route with mockpermit.Server.HandleAs then.
	Credential string
}

// wireMode is a way the client sends a case's request.
type wireMode string

const (
	// apiMode sends the request to the Permit API.
	apiMode wireMode = "api"

	// pdpMode sends the request to the PDP.
	pdpMode wireMode = "pdp"

	// factsViaPDPMode sends a facts request to the PDP container instead of the Permit API, as
	// permit.WithFactsViaPDP does: under /facts, without the project and the environment.
	factsViaPDPMode wireMode = "facts-via-pdp"
)

// wireModes are the modes a case can list.
var wireModes = []wireMode{apiMode, pdpMode, factsViaPDPMode}

// wireRequest is the request a case expects its method to send.
type wireRequest struct {
	// RawPath is the path as the client sends it to the API, with its escapes, such as
	// /v2/facts/p/e/users/a%20b, where wireProject and wireEnvironment fill {proj_id} and
	// {env_id} for a method that takes neither. In factsViaPDPMode, the runner expects the path
	// under /facts, such as /facts/users/a%20b.
	RawPath string

	// RawQuery is the query without the "?", or empty when the method sends none.
	RawQuery string

	// Body is the JSON body, which mockpermit.Request.ExpectJSON compares, or empty when the
	// method sends none.
	Body string
}

// wireNoResult is the WantResult of a case whose method returns only an error.
type wireNoResult struct{}

// wireCaseLists holds the <area>Cases function of each *_wire_test.go file, which returns the
// wire cases of the methods of its area. Add the function of a new file here.
var wireCaseLists = []func() []wireCase{
	scopeCases, decisionCases, permissionCases, containerCases, localCases, projectCases,
	environmentCases,
	apiKeyCases,
	policyGuardCases,
	resourceCases,
	tenantCases,
	resourceActionCases,
	actionGroupCases,
	resourceAttributeCases,
	relationCases,
	roleCases,
	resourceRoleCases,
	implicitGrantCases,
	userAttributeCases,
	conditionSetCases,
	conditionSetRuleCases,
	userCases,
	roleAssignmentCases,
	resourceInstanceCases,
	relationshipTupleCases,
	proxyConfigCases,
	bulkCases,
	groupCases,
	pdpCases,
	auditLogCases,
	groupRoleCases,
	userInviteCases,
	elementsConfigCases,
	elementsCases,
	accessRequestCases,
	elementsSessionCases,
	authzenCases,
}

// routeMethods are the request methods a route can have.
var routeMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}

// collectWireCases returns the cases of every list in lists, and an error that names each case
// the registry rejects and what is wrong with it.
func collectWireCases(lists []func() []wireCase) ([]wireCase, error) {
	var cases []wireCase
	var errs []error
	for _, list := range lists {
		for _, c := range list() {
			if problems := checkWireCase(c); problems != nil {
				errs = append(errs, fmt.Errorf("the wire case of %s (%s): %s", c.Method, c.Op,
					strings.Join(problems, "; ")))
			}
			cases = append(cases, c)
		}
	}
	return cases, errors.Join(errs...)
}

// wireCases returns the registered wire cases, and fails the test when the registry rejects one.
func wireCases(t *testing.T) []wireCase {
	t.Helper()
	cases, err := collectWireCases(wireCaseLists)
	if err != nil {
		t.Fatal(err)
	}
	return cases
}

// replyFixture returns the content of the reply fixture testdata/replies/<name>, which the drift
// tests check against the API's spec. It panics when the file cannot be read, which only a broken
// checkout causes, as the <area>Cases functions have no testing.T.
func replyFixture(name string) string {
	body, err := os.ReadFile(filepath.Join("testdata", "replies", name))
	if err != nil {
		panic("the reply fixture " + name + ": " + err.Error())
	}
	return string(body)
}

// wireClientFunc returns the client that the runner calls the method of a case with: one whose
// URLs point at api and pdp, with mockpermit's API key and opts.
type wireClientFunc func(tb testing.TB, api, pdp *mockpermit.Server,
	opts ...permit.Option) *permit.Client

// wireTestClient is the wireClientFunc of the wire cases, which builds the client with
// permit.New and closes it when the test ends.
func wireTestClient(tb testing.TB, api, pdp *mockpermit.Server,
	opts ...permit.Option,
) *permit.Client {
	tb.Helper()
	base := []permit.Option{
		permit.WithAPIKey(mockpermit.APIKey), permit.WithAPIURL(api.URL),
		permit.WithPDPURL(pdp.URL),
	}
	c, err := permit.New(append(base, opts...)...)
	if err != nil {
		tb.Fatalf("permit.New: %v", err)
	}
	tb.Cleanup(func() { _ = c.Close() })
	return c
}

// The scope of the clients of the runner when the route of a case fills {proj_id} or {env_id}
// and the method takes neither, so that the client sends no lookup of the scope before its call.
const (
	wireProject     = "p"
	wireEnvironment = "e"
)

// wireWaitHeaderNames are the headers of a call that waits for sync, which the request of no case
// carries.
var wireWaitHeaderNames = []string{"X-Wait-Timeout", "X-Timeout-Policy"}

// wireScope returns the options that give the client of a case the runner's scope when route,
// the route of the case, fills {proj_id} or {env_id}, and none for another route, such as that
// of the lookup of the scope, whose case looks it up.
func wireScope(route string) []permit.Option {
	placeholders, err := routePlaceholders(route)
	if err != nil || !slices.ContainsFunc(scopePlaceholders, func(name string) bool {
		return slices.Contains(placeholders, name)
	}) {
		return nil
	}
	return []permit.Option{permit.WithScope(wireProject, wireEnvironment)}
}

// factsViaPDP returns path, a route or a path of the facts API such as
// "POST /v2/facts/{proj_id}/{env_id}/users" or /v2/facts/p/e/users/a, as the PDP container serves
// it under /facts, without the project and the environment: "POST /facts/users" or
// /facts/users/a. What comes before /v2/facts, such as the method or the prefix of a test-only
// route, stays. It returns false when path has no /v2/facts/ with three segments after it.
func factsViaPDP(path string) (string, bool) {
	head, rest, ok := strings.Cut(path, "/v2/facts/")
	parts := strings.SplitN(rest, "/", 3)
	if !ok || len(parts) < 3 || parts[2] == "" {
		return "", false
	}
	return head + "/facts/" + parts[2], true
}

// onRoute returns err as the error of a request along route, a method and a path of the PDP
// container: a copy of the *permit.Error that err is, with the path in Route, and for a 401 or a
// 403 with the hint of the PDP's API key, or else err as it is.
func onRoute(err error, route string) error {
	e, ok := errors.AsType[*permit.Error](err)
	if !ok {
		return err
	}
	moved := *e
	_, moved.Route, _ = strings.Cut(route, " ")
	if moved.StatusCode == http.StatusUnauthorized || moved.StatusCode == http.StatusForbidden {
		moved.Hint = permit.HintPDPKey
	}
	return &moved
}

// runWireCase runs c in mode against mockpermit servers that fail tb on each request they do not
// expect, with a client of newClient and the options of the mode: WithFactsViaPDP in
// factsViaPDPMode, and the runner's scope when c.Route fills it. The method must send c.Request
// to the server of the mode, the API in apiMode and the PDP in the others, along c.Route, or in
// factsViaPDPMode along the route and the path under /facts. It must return c.WantResult for
// c.Reply, and c.WantErr for c.ErrorReply, with the route under /facts in factsViaPDPMode. Its
// request must carry no wait header, and the other server must get no request and no connection.
// Each request of both calls must carry the headers that the transport sets, as checkWireHeaders
// and mockpermit check them.
func runWireCase(tb testing.TB, c wireCase, mode wireMode, newClient wireClientFunc) {
	tb.Helper()
	target, wantErr := wireTarget{route: c.Route, rawPath: c.Request.RawPath}, c.WantErr
	opts := wireScope(c.Route)
	if mode == factsViaPDPMode {
		target.route, _ = factsViaPDP(c.Route)
		target.rawPath, _ = factsViaPDP(c.Request.RawPath)
		wantErr = onRoute(c.WantErr, target.route)
		opts = append(opts, permit.WithFactsViaPDP())
	}
	call := func(reply mockpermit.Reply) (any, []mockpermit.Request, error) {
		api, pdp := mockpermit.NewAPI(tb), mockpermit.NewPDP(tb)
		to, other := api, pdp
		if mode != apiMode {
			to, other = pdp, api
		}
		if c.Credential != "" {
			to.HandleAs(c.Credential, target.route, reply)
		} else {
			to.Handle(target.route, reply)
		}
		got, err := c.Call(tb.Context(), newClient(tb, api, pdp, opts...))
		other.AssertUntouched()
		requests := to.Requests()
		for _, sent := range requests {
			checkWireHeaders(tb, c, mode, sent)
		}
		return got, requests, err
	}

	got, requests, err := call(c.Reply)
	if err != nil {
		tb.Errorf("%s in the mode %s returned %v", c.Method, mode, err)
	} else if diff := cmp.Diff(c.WantResult, got); diff != "" {
		tb.Errorf("%s in the mode %s returned a result that differs (-want +got):\n%s", c.Method,
			mode, diff)
	}
	checkWireRequest(tb, c, mode, target, requests)
	_, _, err = call(c.ErrorReply)
	if diff := cmp.Diff(wantErr, err); diff != "" {
		tb.Errorf("%s in the mode %s returned an error that differs (-want +got):\n%s", c.Method,
			mode, diff)
	}
}

// wireTarget is where the request of a wire case goes in a mode: its route, such as
// "GET /v2/api-key/scope", and its path as sent.
type wireTarget struct {
	route, rawPath string
}

// checkWireRequest checks requests, those that the server of mode got from the call of c: one
// request, to target, with the query and the body of c.Request, and without a wait header.
func checkWireRequest(tb testing.TB, c wireCase, mode wireMode, target wireTarget,
	requests []mockpermit.Request,
) {
	tb.Helper()
	if len(requests) != 1 {
		tb.Errorf("%s in the mode %s sent %d requests to its server, want 1", c.Method, mode,
			len(requests))
		return
	}
	sent := requests[0]
	method, _, _ := strings.Cut(target.route, " ")
	if sent.Method != method || sent.RawPath != target.rawPath ||
		sent.RawQuery != c.Request.RawQuery {
		tb.Errorf("%s in the mode %s sent %s %s?%s, want %s %s?%s", c.Method, mode, sent.Method,
			sent.RawPath, sent.RawQuery, method, target.rawPath, c.Request.RawQuery)
	}
	if c.Request.Body != "" {
		sent.ExpectJSON(tb, c.Request.Body)
	} else if len(sent.Body) != 0 {
		tb.Errorf("%s in the mode %s sent the body %q, want none", c.Method, mode, sent.Body)
	}
	for _, name := range wireWaitHeaderNames {
		if values := sent.Header.Values(name); values != nil {
			tb.Errorf("%s in the mode %s sent %s: %q, which only a call that waits for sync "+
				"sends", c.Method, mode, name, values)
		}
	}
}

// checkWireHeaders checks the headers of sent, a request of the call of c in mode, that the
// transport sets on every request: User-Agent, X-Permit-Sdk-Language, X-Permit-Sdk-Version and
// Accept, each with the one value that the transport gives it, and Content-Type, which a request
// with a body carries as application/json and one without a body does not carry. The values
// come from the transport and permit.Version. mockpermit checks Authorization: the API key, or
// the Credential of c.
func checkWireHeaders(tb testing.TB, c wireCase, mode wireMode, sent mockpermit.Request) {
	tb.Helper()
	want := http.Header{
		transport.HeaderUserAgent:   {transport.UserAgent(permit.Version)},
		transport.HeaderSDKLanguage: {transport.Language},
		transport.HeaderSDKVersion:  {permit.Version},
		transport.HeaderAccept:      {transport.JSONType},
	}
	if len(sent.Body) != 0 {
		want[transport.HeaderContentType] = []string{transport.JSONType}
	} else if values := sent.Header.Values(transport.HeaderContentType); values != nil {
		tb.Errorf("%s in the mode %s sent %s: %q without a body, want none", c.Method, mode,
			transport.HeaderContentType, values)
	}
	for _, name := range slices.Sorted(maps.Keys(want)) {
		if got := sent.Header.Values(name); !slices.Equal(got, want[name]) {
			tb.Errorf("%s in the mode %s sent %s: %q, want %q", c.Method, mode, name, got,
				want[name])
		}
	}
}

// factsModeProblems returns a problem for each case whose modes do not fit its operation in
// registry: the case of a Facts operation runs against the API and against the PDP container,
// so it lists apiMode and factsViaPDPMode, and the case of another operation does not list
// factsViaPDPMode. It leaves a case whose operation registry does not hold to unregisteredOps.
func factsModeProblems(cases []wireCase, registry *rest.Registry) []string {
	var problems []string
	for _, c := range cases {
		op, ok := registry.Op(c.Op)
		bothModes := slices.Contains(c.Modes, apiMode) && slices.Contains(c.Modes, factsViaPDPMode)
		switch {
		case !ok:
		case op.Facts && !bothModes:
			problems = append(problems, fmt.Sprintf("the wire case of %s (%s) has the modes %q; "+
				"the case of an operation of the facts API lists %s and %s", c.Method, c.Op,
				c.Modes, apiMode, factsViaPDPMode))
		case !op.Facts && slices.Contains(c.Modes, factsViaPDPMode):
			problems = append(problems, fmt.Sprintf("the wire case of %s (%s) lists %s, which "+
				"only the case of an operation of the facts API lists", c.Method, c.Op,
				factsViaPDPMode))
		}
	}
	return problems
}

// TestWireCases runs each wire case in each of its modes, as runWireCase describes, and checks
// that the case of each operation of the facts API runs against the API and the PDP container.
func TestWireCases(t *testing.T) {
	cases := wireCases(t)
	for _, problem := range factsModeProblems(cases, rest.Default()) {
		t.Error(problem)
	}
	for _, c := range cases {
		for _, mode := range c.Modes {
			t.Run(c.Method+"/"+string(mode), func(t *testing.T) {
				runWireCase(t, c, mode, wireTestClient)
			})
		}
	}
}

// The tests below check that the runner fails a call that differs from its case.

// wireFactsCase returns the wire case of TenantsService.Delete, a call of the facts API, which
// lists both modes.
func wireFactsCase(tb testing.TB) wireCase {
	tb.Helper()
	for _, c := range tenantCases() {
		if c.Method == "TenantsService.Delete" {
			return c
		}
	}
	tb.Fatal("tenantCases has no case of TenantsService.Delete")
	return wireCase{}
}

// runFake runs c in mode with the clients of newClient on a fake testing.TB, and returns what
// the runner and the servers reported, once the servers have stopped.
func runFake(t *testing.T, c wireCase, mode wireMode, newClient wireClientFunc) string {
	t.Helper()
	fake := faketb.New(t)
	fake.Run(func() { runWireCase(fake, c, mode, newClient) })
	fake.End()
	return strings.Join(fake.Take(), "\n")
}

// TestWireRunnerFailsAWrongServer checks that the runner fails a call that goes to the other
// server: a facts call that the client sends to the API in factsViaPDPMode, and one that it sends
// to the PDP container in apiMode.
func TestWireRunnerFailsAWrongServer(t *testing.T) {
	for _, tc := range []struct {
		mode wireMode
		// opts are the options of the client, which leaves out those of the mode.
		opts []permit.Option
		want string
	}{
		{factsViaPDPMode, nil, "mockpermit API: want no connection and no request"},
		{
			apiMode,
			[]permit.Option{permit.WithFactsViaPDP()},
			"mockpermit PDP: want no connection and no request",
		},
	} {
		t.Run(string(tc.mode), func(t *testing.T) {
			misrouted := func(tb testing.TB, api, pdp *mockpermit.Server,
				_ ...permit.Option,
			) *permit.Client {
				tb.Helper()
				opts := append([]permit.Option{permit.WithScope(wireProject, wireEnvironment)},
					tc.opts...)
				return wireTestClient(tb, api, pdp, opts...)
			}
			got := runFake(t, wireFactsCase(t), tc.mode, misrouted)
			for _, want := range []string{tc.want, "sent 0 requests to its server, want 1"} {
				if !strings.Contains(got, want) {
					t.Errorf("the runner reported\n%s\nwant a line that contains %q", got, want)
				}
			}
		})
	}
}

// TestWireRunnerFailsAWrongCall checks that the runner fails a call whose request, result or error
// is not that of its case.
func TestWireRunnerFailsAWrongCall(t *testing.T) {
	remove, check := wireFactsCase(t), decisionCases()[0]
	for _, tc := range []struct {
		name   string
		c      wireCase
		change func(*wireCase)
		want   string
	}{
		{
			"the path", remove, func(c *wireCase) { c.Request.RawPath += "x" },
			"want DELETE " + remove.Request.RawPath + "x?",
		},
		{
			"the query", remove, func(c *wireCase) { c.Request.RawQuery = "a=b" },
			"want DELETE " + remove.Request.RawPath + "?a=b",
		},
		{
			"no body", remove, func(c *wireCase) { c.Request.Body = `{"a":1}` },
			"mockpermit: DELETE " + remove.Request.RawPath,
		},
		{
			"another body", check, func(c *wireCase) { c.Request.Body = `{"a":1}` },
			"mockpermit: POST " + check.Request.RawPath,
		},
		{
			"a body that the case does not have", check,
			func(c *wireCase) { c.Request.Body = "" }, "sent the body",
		},
		{
			"the result", check, func(c *wireCase) { c.WantResult = "other" },
			"returned a result that differs",
		},
		{
			"an error for the reply", check, func(c *wireCase) { c.Reply = c.ErrorReply },
			"Client.Check in the mode pdp returned permit: ",
		},
		{
			"the error", check, func(c *wireCase) { c.WantErr = errors.New("other") },
			"returned an error that differs",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := tc.c
			tc.change(&c)
			if got := runFake(t, c, c.Modes[0], wireTestClient); !strings.Contains(got, tc.want) {
				t.Errorf("the runner reported\n%s\nwant a line that contains %q", got, tc.want)
			}
		})
	}
}

// headerTransport sends each request through http.DefaultTransport after it changes the headers
// of the request, as a transport that set them wrong would. Its first argument counts the
// requests from 1.
type headerTransport struct {
	change func(n int32, h http.Header)
	sent   atomic.Int32
}

func (tr *headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	tr.change(tr.sent.Add(1), r.Header)
	return http.DefaultTransport.RoundTrip(r)
}

// TestWireRunnerChecksTheHeaders checks that the runner fails a request whose transport dropped a
// header that the SDK sets on every request, gave it a second value, set Content-Type on a
// request without a body, or sent a wait for sync that the call did not ask for. It checks the
// request of the error reply too.
func TestWireRunnerChecksTheHeaders(t *testing.T) {
	scope, check := scopeCases()[0], decisionCases()[0]
	drop := func(name string) func(int32, http.Header) {
		return func(_ int32, h http.Header) { h.Del(name) }
	}
	for _, tc := range []struct {
		name   string
		c      wireCase
		change func(n int32, h http.Header)
		want   string
	}{
		// net/http sends its own default User-Agent then; only the expected value is pinned.
		{
			"User-Agent dropped", scope, drop("User-Agent"),
			fmt.Sprintf(`], want [%q]`, transport.UserAgent(permit.Version)),
		},
		{
			"X-Permit-Sdk-Language dropped", scope, drop("X-Permit-Sdk-Language"),
			`sent X-Permit-Sdk-Language: [], want ["go"]`,
		},
		{
			"X-Permit-Sdk-Version dropped", scope, drop("X-Permit-Sdk-Version"),
			fmt.Sprintf(`sent X-Permit-Sdk-Version: [], want [%q]`, permit.Version),
		},
		{
			"Accept dropped", scope, drop("Accept"), `sent Accept: [], want ["application/json"]`,
		},
		{
			"a second Accept", scope, func(_ int32, h http.Header) { h.Add("Accept", "text/html") },
			`sent Accept: ["application/json" "text/html"], want ["application/json"]`,
		},
		{
			"Accept dropped from the request of the error reply", scope,
			func(n int32, h http.Header) {
				if n == 2 {
					h.Del("Accept")
				}
			},
			`sent Accept: [], want ["application/json"]`,
		},
		{
			"Content-Type without a body", scope,
			func(_ int32, h http.Header) { h.Set("Content-Type", "application/json") },
			`sent Content-Type: ["application/json"] without a body, want none`,
		},
		{
			"Content-Type dropped", check, drop("Content-Type"),
			`sent Content-Type: [], want ["application/json"]`,
		},
		{
			"a wait for sync", check,
			func(_ int32, h http.Header) { h.Set("X-Wait-Timeout", "1") },
			`sent X-Wait-Timeout: ["1"], which only a call that waits for sync sends`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hc := &http.Client{Transport: &headerTransport{change: tc.change}}
			changing := func(tb testing.TB, api, pdp *mockpermit.Server,
				opts ...permit.Option,
			) *permit.Client {
				tb.Helper()
				return wireTestClient(tb, api, pdp, append(opts, permit.WithHTTPClient(hc))...)
			}
			if got := runFake(t, tc.c, tc.c.Modes[0], changing); !strings.Contains(got, tc.want) {
				t.Errorf("the runner reported\n%s\nwant a line that contains %q", got, tc.want)
			}
		})
	}
}

func TestFactsModeProblems(t *testing.T) {
	withModes := func(c wireCase, modes ...wireMode) wireCase {
		c.Modes = modes
		return c
	}
	facts, scope := wireFactsCase(t), scopeCases()[0]
	got := factsModeProblems([]wireCase{
		withModes(facts, apiMode), withModes(facts, factsViaPDPMode),
		withModes(scope, apiMode, factsViaPDPMode),
	}, rest.Default())
	const both = "; the case of an operation of the facts API lists api and facts-via-pdp"
	want := []string{
		`the wire case of TenantsService.Delete (delete_tenant) has the modes ["api"]` + both,
		`the wire case of TenantsService.Delete (delete_tenant) has the modes ` +
			`["facts-via-pdp"]` + both,
		"the wire case of Client.Scope (get_api_key_scope) lists facts-via-pdp, which only the " +
			"case of an operation of the facts API lists",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("factsModeProblems differs (-want +got):\n%s", diff)
	}
}

// checkWireCase returns what the case lacks or gets wrong, or nil when it is complete.
func checkWireCase(c wireCase) []string {
	var problems []string
	if !isMethodName(c.Method) && !isFuncName(c.Method) {
		problems = append(problems, "Method must name a method as <Type>.<Method>, such as "+
			"UsersService.Get, or a function that takes a *Client, such as FilterObjects")
	}
	if c.Op == "" {
		problems = append(problems,
			"Op must be the operationId of the route's operation in the API spec")
	}
	if _, err := routePlaceholders(c.Route); err != nil {
		problems = append(problems, "Route: "+err.Error())
	}
	if len(c.Modes) == 0 {
		problems = append(problems, "Modes must list at least one mode")
	}
	for i, mode := range c.Modes {
		switch {
		case !slices.Contains(wireModes, mode):
			problems = append(problems, fmt.Sprintf("Modes has the unknown mode %q", mode))
		case slices.Contains(c.Modes[:i], mode):
			problems = append(problems, fmt.Sprintf("Modes lists %q twice", mode))
		}
	}
	if !strings.HasPrefix(c.Request.RawPath, "/") {
		problems = append(problems,
			"Request.RawPath must be the path the method sends, such as /v2/facts/p/e/users/a%20b")
	}
	if c.WantResult == nil {
		problems = append(problems, "WantResult must be the result the method returns for "+
			"Reply, or wireNoResult{} when it returns only an error")
	}
	if c.ErrorReply.Status < 400 || c.ErrorReply.Status > 599 || c.ErrorReply.Body == "" {
		problems = append(problems, "ErrorReply must be an error reply of the API: a status "+
			"from 400 to 599 and the API's error body")
	}
	if c.WantErr == nil {
		problems = append(problems, "WantErr must be the error the method returns for ErrorReply")
	}
	if c.Call == nil {
		problems = append(problems, "Call must call the method with the client it is given")
	}
	return problems
}

// isMethodName reports whether s names an exported method of an exported type, as
// <Type>.<Method>.
func isMethodName(s string) bool {
	typ, name, ok := strings.Cut(s, ".")
	return ok && token.IsIdentifier(typ) && token.IsExported(typ) &&
		token.IsIdentifier(name) && token.IsExported(name)
}

// isFuncName reports whether s names an exported function, such as FilterObjects.
func isFuncName(s string) bool {
	return token.IsIdentifier(s) && token.IsExported(s)
}

// routePlaceholders returns the names of the placeholders of route in order, or an error when
// route is not a method, a space and a path of segments that are not empty, whose placeholders
// are whole segments.
func routePlaceholders(route string) ([]string, error) {
	method, path, ok := strings.Cut(route, " ")
	if !ok || !slices.Contains(routeMethods, method) || !strings.HasPrefix(path, "/") {
		return nil, fmt.Errorf("%q is not a method (%s), a space and a path, such as "+
			"\"GET /v2/facts/{proj_id}/{env_id}/users/{user_id}\"", route,
			strings.Join(routeMethods, ", "))
	}
	var names []string
	for segment := range strings.SplitSeq(path[1:], "/") {
		if segment == "" {
			return nil, fmt.Errorf("%q has an empty segment, which mockpermit.Server.Handle "+
				"rejects; write the path without // or a / at the end", route)
		}
		name, opened := strings.CutPrefix(segment, "{")
		name, closed := strings.CutSuffix(name, "}")
		if !opened && !closed {
			continue
		}
		if !opened || !closed || name == "" ||
			strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789_") != "" {
			return nil, fmt.Errorf("%q has the segment %q; a placeholder is a whole segment, a "+
				"lower-case name in braces, such as {user_id}", route, segment)
		}
		names = append(names, name)
	}
	return names, nil
}

// publicMethods returns the methods that need a wire case, by their names such as
// UsersService.Get: the methods of Client and of the types whose names end in Service, also those
// they promote from the types of the package that they embed; and the functions that take a
// *Client, by their names such as FilterObjects, which stand in for methods of Client with type
// parameters, which Go does not have. New and the With options take no *Client, so they are not
// among them.
func publicMethods(items []surface.Item) map[string]surface.Item {
	methods := make(map[string]surface.Item)
	for _, item := range items {
		switch {
		case item.Kind == surface.Method && isServiceType(item.Recv):
			methods[item.Recv+"."+item.Name] = item
		case item.Kind == surface.Func && takesClient(item.Params):
			methods[item.Name] = item
		}
	}
	return methods
}

// takesClient reports whether params has a parameter of the type *Client.
func takesClient(params []surface.Param) bool {
	return slices.ContainsFunc(params, func(p surface.Param) bool { return p.Type == "*Client" })
}

// isServiceType reports whether the type name is Client or ends in Service, whose methods need
// wire cases.
func isServiceType(name string) bool {
	return name == "Client" || strings.HasSuffix(name, "Service")
}

// noWireFile lists the public methods that need no wire case.
const noWireFile = "testdata/no-wire.txt"

// exemption is a line of testdata/no-wire.txt: a public method that needs no wire case, and why.
type exemption struct {
	method string
	reason string
	line   int
}

// parseExemptions returns the exemptions in text, the content of testdata/no-wire.txt, and an
// error that names each line that is not one.
func parseExemptions(text string) ([]exemption, error) {
	var exemptions []exemption
	var errs []error
	lineOf := make(map[string]int)
	for i, line := range strings.Split(text, "\n") {
		n := i + 1
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		method, reason, _ := strings.Cut(line, " ")
		reason = strings.TrimSpace(reason)
		switch {
		case !isMethodName(method):
			errs = append(errs, fmt.Errorf("%s:%d: %q does not start with a method as "+
				"<Type>.<Method>, such as UsersService.WaitForSync", noWireFile, n, line))
		case reason == "":
			errs = append(errs, fmt.Errorf("%s:%d: %s has no reason; write after it why it "+
				"needs no wire case", noWireFile, n, method))
		case lineOf[method] != 0:
			errs = append(errs, fmt.Errorf("%s:%d: %s is on line %d already", noWireFile, n,
				method, lineOf[method]))
		default:
			lineOf[method] = n
			exemptions = append(exemptions, exemption{method: method, reason: reason, line: n})
		}
	}
	return exemptions, errors.Join(errs...)
}

// readExemptions returns the exemptions in testdata/no-wire.txt, and fails the test when it
// cannot read them.
func readExemptions(t *testing.T) []exemption {
	t.Helper()
	text, err := os.ReadFile(noWireFile)
	if err != nil {
		t.Fatal(err)
	}
	exemptions, err := parseExemptions(string(text))
	if err != nil {
		t.Fatal(err)
	}
	return exemptions
}

// checkCoverage returns a problem for each public method among items that has neither a wire case
// in cases nor an exemption, or has both, and for each case and exemption that names no public
// method. A service type that promotes methods internal/surface cannot list, such as those of a
// type of another package that it embeds, is a problem too: those methods would go without a case
// unseen. So is a service type that is an interface, whose methods internal/surface lists as
// members, not as methods.
func checkCoverage(items []surface.Item, cases []wireCase, exemptions []exemption) []string {
	var problems []string
	for _, item := range items {
		if item.Kind != surface.Type || !isServiceType(item.Name) {
			continue
		}
		if strings.HasSuffix(item.Line, " interface") {
			problems = append(problems, fmt.Sprintf("%s is an interface, whose methods would need "+
				"no wire case; declare it as a struct with the methods", item.Name))
		}
		for _, unlisted := range item.Unlisted {
			problems = append(problems, fmt.Sprintf("%s embeds %s, whose methods "+
				"internal/surface cannot list; declare the methods on %s", item.Name, unlisted,
				item.Name))
		}
	}
	methods := publicMethods(items)
	// found holds the methods that have a wire case or an exemption.
	found := make(map[string]bool)
	for _, c := range cases {
		if _, ok := methods[c.Method]; !ok {
			problems = append(problems, fmt.Sprintf("the wire case of %s (%s) names no public "+
				"method; fix its Method or remove it", c.Method, c.Op))
		}
		found[c.Method] = true
	}
	for _, e := range exemptions {
		_, isMethod := methods[e.method]
		switch {
		case !isMethod:
			problems = append(problems, fmt.Sprintf("%s:%d: %s is not a public method; remove the "+
				"line", noWireFile, e.line, e.method))
		case found[e.method]:
			problems = append(problems, fmt.Sprintf("%s:%d: %s has a wire case; remove the line",
				noWireFile, e.line, e.method))
		}
		found[e.method] = true
	}
	for _, name := range slices.Sorted(maps.Keys(methods)) {
		if !found[name] {
			problems = append(problems, fmt.Sprintf("%s has no wire case; add one to the "+
				"<area>Cases function of its *_wire_test.go file, or list it in %s with the "+
				"reason it needs none", name, noWireFile))
		}
	}
	return problems
}

func TestEveryPublicMethodHasAWireCase(t *testing.T) {
	root := readSurface(t)[0]
	for _, problem := range checkCoverage(root.Items, wireCases(t), readExemptions(t)) {
		t.Error(problem)
	}
}

// scopePlaceholders are the placeholders of the project and the environment, which the client
// fills in from its scope when the method takes no parameter for them.
var scopePlaceholders = []string{"proj_id", "env_id"}

// groupPlaceholders maps the type of a parameter that fills placeholders of a route with its
// fields to those placeholders in the order of the route: a permit.ElementsUser fills the config,
// the user and the tenant of the access requests, and a permit.ElementsSession the config of the
// calls of a login of Permit Elements, with its key; its token goes in a header.
var groupPlaceholders = map[string][]string{
	"ElementsUser":    {"elements_config_id", "user_id", "tenant_id"},
	"ElementsSession": {"elements_config_id"},
}

// expandGroups returns params with each parameter of a type of groupPlaceholders replaced by one
// parameter for each placeholder that it fills, in the same place, named after the placeholder,
// such as elementsconfigID for {elements_config_id}.
func expandGroups(params []surface.Param) []surface.Param {
	var out []surface.Param
	for _, p := range params {
		group, ok := groupPlaceholders[p.Type]
		if !ok {
			out = append(out, p)
			continue
		}
		for _, placeholder := range group {
			name := placeholderStem(placeholder) + "ID"
			out = append(out, surface.Param{Name: name, Type: p.Type})
		}
	}
	return out
}

// stemAliases maps the short stems of placeholders to the words that parameter names use.
var stemAliases = map[string]string{"proj": "project", "env": "environment"}

// placeholderStem returns the stem of a placeholder: its name without an _id or else a _key
// suffix and without underscores, so user_id has the stem user and api_key_id apikey.
func placeholderStem(name string) string {
	base, ok := strings.CutSuffix(name, "_id")
	if !ok {
		base = strings.TrimSuffix(name, "_key")
	}
	return aliasStem(strings.ReplaceAll(base, "_", ""))
}

// paramStem returns the stem of a parameter name: its lower-case name without an ID or Key
// suffix, so userKey and userID have the stem user.
func paramStem(name string) string {
	for _, suffix := range []string{"ID", "Key"} {
		if base, ok := strings.CutSuffix(name, suffix); ok && base != "" {
			name = base
			break
		}
	}
	return aliasStem(strings.ToLower(name))
}

// aliasStem returns the word for the stem s, such as project for proj.
func aliasStem(s string) string {
	if word, ok := stemAliases[s]; ok {
		return word
	}
	return s
}

// routeParamOrder returns an error unless the placeholders of route name parameters of params in
// the route's order. A placeholder names the parameter with its stem, so {resource_id} names
// resourceKey or resourceID and {proj_id} names projectKey; the placeholders in scopePlaceholders
// need a parameter only when the method takes one, and a parameter of a type of
// groupPlaceholders names each of its placeholders.
func routeParamOrder(route string, params []surface.Param) error {
	placeholders, err := routePlaceholders(route)
	if err != nil {
		return err
	}
	params = expandGroups(params)
	taken := make([]bool, len(params))
	last, previous := -1, ""
	for _, placeholder := range placeholders {
		i := freeParam(params, taken, placeholderStem(placeholder))
		switch {
		case i < 0 && slices.Contains(scopePlaceholders, placeholder):
			continue
		case i < 0:
			return fmt.Errorf("no parameter is named after the placeholder {%s} of %q; name it "+
				"after the placeholder, as userKey or userID for {user_id}", placeholder, route)
		case i < last:
			return fmt.Errorf("the parameter %s comes before %s, but %q has {%s} after {%s}; "+
				"take the parameters in the route's order", params[i].Name, params[last].Name,
				route, placeholder, previous)
		}
		taken[i] = true
		last, previous = i, placeholder
	}
	return nil
}

// freeParam returns the index of the first parameter of params with the stem that an earlier
// placeholder has not taken, or -1, so that two placeholders of one stem, such as {user_id} and
// {user_key}, name two parameters.
func freeParam(params []surface.Param, taken []bool, stem string) int {
	for i, p := range params {
		if !taken[i] && paramStem(p.Name) == stem {
			return i
		}
	}
	return -1
}

func TestRouteParamOrder(t *testing.T) {
	methods := publicMethods(readSurface(t)[0].Items)
	for _, c := range wireCases(t) {
		if err := routeParamOrder(c.Route, methods[c.Method].Params); err != nil {
			t.Errorf("%s: %v", c.Method, err)
		}
	}
}

// The tests below check that the checks above find each problem; the tests over the SDK show that
// they accept what is right.

// syntheticSDK is the source of an SDK with a client and a service, each with a method that needs a
// wire case, and with declarations that need none.
const syntheticSDK = `package permit

import (
	"context"

	"example.com/sdk/models"
)

type Client struct{}

func New(apiKey string) (*Client, error) { return nil, nil }

func (c *Client) Scope(ctx context.Context) (string, error) { return "", nil }

type UsersService struct{}

func (s *UsersService) Get(ctx context.Context, userKey string) (string, error) {
	return "", nil
}

type Page struct{ models.Base }

func (p *Page) Next(ctx context.Context) bool { return false }

type lister interface {
	List(ctx context.Context) ([]string, error)
}
`

// readSynthetic lists the exported API of syntheticSDK with the declarations of more.
func readSynthetic(t *testing.T, more string) []surface.Item {
	t.Helper()
	dir := t.TempDir()
	src := []byte(syntheticSDK + more)
	if err := os.WriteFile(filepath.Join(dir, "permit.go"), src, 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := surface.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p.Items
}

func TestCheckCoverage(t *testing.T) {
	scope, get := wireCase{Method: "Client.Scope"}, wireCase{Method: "UsersService.Get"}
	both := []wireCase{scope, get}
	for _, tc := range []struct {
		name string
		// more are declarations of the SDK besides those of syntheticSDK.
		more       string
		cases      []wireCase
		exemptions []exemption
		// want holds a part of each problem, in order.
		want []string
	}{
		{name: "a case for each method", cases: both},
		{
			name: "an exemption for a method", cases: []wireCase{scope},
			exemptions: []exemption{{method: "UsersService.Get"}},
		},
		{
			name: "a method with neither", cases: []wireCase{scope},
			want: []string{"UsersService.Get has no wire case"},
		},
		{
			name: "a function that takes a *Client", cases: both,
			more: "func Filter[T any](ctx context.Context, c *Client, items []T) error",
			want: []string{"Filter has no wire case"},
		},
		{
			name: "a case of no method", cases: append(both, wireCase{Method: "Page.Next"}),
			want: []string{"the wire case of Page.Next () names no public method"},
		},
		{
			name: "an exemption of no method", cases: both,
			exemptions: []exemption{{method: "UsersService.List", line: 7}},
			want:       []string{"no-wire.txt:7: UsersService.List is not a public method"},
		},
		{
			name: "an exemption of a method with a case", cases: both,
			exemptions: []exemption{{method: "UsersService.Get", line: 9}},
			want:       []string{"no-wire.txt:9: UsersService.Get has a wire case"},
		},
		{
			name: "a service that embeds types", cases: both,
			more: "type TagsService struct {\n\tlister\n\tmodels.Base\n\terror\n}",
			want: []string{
				"TagsService embeds error, whose methods",
				"TagsService embeds models.Base, whose methods",
				"TagsService.List has no wire case",
			},
		},
		{
			name: "a service that is an interface", cases: both,
			more: "type TagsService[T any] interface {\n\tGet(ctx context.Context) (T, error)\n}",
			want: []string{"TagsService is an interface, whose methods"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := checkCoverage(readSynthetic(t, tc.more), tc.cases, tc.exemptions)
			if !slices.EqualFunc(got, tc.want, strings.Contains) {
				t.Errorf("checkCoverage found %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRouteParamOrderFindsProblems(t *testing.T) {
	str := func(name string) surface.Param { return surface.Param{Name: name, Type: "string"} }
	for _, tc := range []struct {
		name   string
		route  string
		params []surface.Param
		want   string
	}{
		{
			name:   "swapped parameters",
			route:  "PUT /v2/facts/{proj_id}/{env_id}/tenants/{tenant_id}/users/{user_id}",
			params: []surface.Param{str("userKey"), str("tenantKey")},
			want:   "the parameter userKey comes before tenantKey",
		},
		{
			name:   "a swapped project and environment",
			route:  "GET /v2/projects/{proj_id}/envs/{env_id}",
			params: []surface.Param{str("environmentKey"), str("projectKey")},
			want:   "the parameter environmentKey comes before projectKey",
		},
		{
			name:   "a placeholder without a parameter",
			route:  "GET /v2/facts/{proj_id}/{env_id}/users/{user_id}",
			params: []surface.Param{str("key")},
			want:   "no parameter is named after the placeholder {user_id}",
		},
		{
			name:   "one parameter for two placeholders of one stem",
			route:  "PUT /v2/users/{user_id}/delegates/{user_key}",
			params: []surface.Param{str("userID")},
			want:   "no parameter is named after the placeholder {user_key}",
		},
		{
			name:   "a parameter for a group of placeholders after the ID",
			route:  "PUT /v2/{elements_config_id}/{user_id}/{tenant_id}/{access_request_id}",
			params: []surface.Param{str("accessRequestID"), {Name: "u", Type: "ElementsUser"}},
			want:   "the parameter accessRequestID comes before tenantID",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := routeParamOrder(tc.route, tc.params)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("routeParamOrder returned %v, want an error that contains %q", err,
					tc.want)
			}
		})
	}
}

// TestCollectWireCases checks that the error for a case that lacks something, or gets it wrong,
// names the case and the problem.
func TestCollectWireCases(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*wireCase)
		want   string
	}{
		{"an unexported function", func(c *wireCase) { c.Method = "get" }, "Method must name"},
		{"an unexported method", func(c *wireCase) { c.Method = "Client.get" }, "Method must name"},
		{"no operation", func(c *wireCase) { c.Op = "" }, "Op must be the operationId"},
		{
			"another request method", func(c *wireCase) { c.Route = "FETCH /v2/users" },
			`Route: "FETCH /v2/users" is not a method`,
		},
		{
			"an empty segment", func(c *wireCase) { c.Route = "GET /v2/users/" },
			`Route: "GET /v2/users/" has an empty segment`,
		},
		{
			"an open placeholder", func(c *wireCase) { c.Route = "GET /v2/users/{id" },
			`has the segment "{id"`,
		},
		{
			"a placeholder of capitals", func(c *wireCase) { c.Route = "GET /v2/users/{ID}" },
			`has the segment "{ID}"`,
		},
		{"no modes", func(c *wireCase) { c.Modes = nil }, "Modes must list at least one mode"},
		{
			"an unknown mode", func(c *wireCase) { c.Modes = []wireMode{"cloud"} },
			`Modes has the unknown mode "cloud"`,
		},
		{
			"a mode twice", func(c *wireCase) { c.Modes = []wireMode{apiMode, pdpMode, apiMode} },
			`Modes lists "api" twice`,
		},
		{
			"a relative path", func(c *wireCase) { c.Request.RawPath = "v2/users" },
			"Request.RawPath must be",
		},
		{"no result", func(c *wireCase) { c.WantResult = nil }, "WantResult must be the result"},
		{"status 399", func(c *wireCase) { c.ErrorReply.Status = 399 }, "ErrorReply must be"},
		{"status 600", func(c *wireCase) { c.ErrorReply.Status = 600 }, "ErrorReply must be"},
		{
			"an error reply without a body", func(c *wireCase) { c.ErrorReply.Body = "" },
			"ErrorReply must be",
		},
		{"no error", func(c *wireCase) { c.WantErr = nil }, "WantErr must be the error"},
		{"no call", func(c *wireCase) { c.Call = nil }, "Call must call the method"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := scopeCases()[0]
			tc.change(&c)
			_, err := collectWireCases([]func() []wireCase{
				scopeCases, func() []wireCase { return []wireCase{c} },
			})
			name := "the wire case of " + c.Method + " (" + c.Op + "): "
			if err == nil || !strings.HasPrefix(err.Error(), name) ||
				!strings.Contains(err.Error(), tc.want) {
				t.Errorf("collectWireCases returned %v, want %s%s", err, name, tc.want)
			}
		})
	}
}

func TestParseExemptionsRejectsALine(t *testing.T) {
	for text, want := range map[string]string{
		"# a comment\n\nUsers.Get  \n": "testdata/no-wire.txt:3: Users.Get has no reason",
		"WaitForSync returns a copy\n": `testdata/no-wire.txt:1: "WaitForSync returns a copy" ` +
			"does not start with a method",
		"A.B one\n\nA.B two\n": "testdata/no-wire.txt:3: A.B is on line 1 already",
	} {
		if _, err := parseExemptions(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("parseExemptions(%q) returned %v, want an error that contains %q", text, err,
				want)
		}
	}
}

package permit

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
)

// decisionCall is a call of a method that asks the PDP who may do what. The tests of this file
// run every one of them, so that each method allows nothing unless the PDP says so in full.
type decisionCall struct {
	// method names the method.
	method string

	// op is the ID of the operation that the call sends.
	op string

	// route is the route of the operation, as mockpermit.Server.Handle takes it.
	route string

	// valid is the body of a reply in 200-299 that the method reads. It holds echoedValue under
	// the name of a credential, as a PDP echoes the values of a request.
	valid string

	// zero is the result that the method returns with an error: it allows nothing.
	zero any

	// call makes the call with c, and returns its result and its error.
	call func(ctx context.Context, c *Client) (any, error)
}

// localRoute is the route of the role assignments that the PDP container holds, as
// mockpermit.Server.Handle takes it.
const localRoute = "GET /local/role_assignments"

// echoedValue is the value of the credential in the valid replies of the decisionCalls.
const echoedValue = "opaque-echoed-value"

// plan is a resource that is not document.
var plan = Resource{Type: "document", Key: "2027-plan"}

// decisionCalls are a call of each method that asks the PDP who may do what. BulkCheck,
// FilterObjects and AuthZEN.Evaluations ask for two decisions.
var decisionCalls = []decisionCall{
	{
		"Check", opCheck, checkRoute, `{"allow":true,"query":{"token":"` + echoedValue + `"}}`,
		false,
		func(ctx context.Context, c *Client) (any, error) {
			return c.Check(ctx, alice, "read", document)
		},
	},
	{
		"BulkCheck", opBulkCheck, bulkCheckRoute,
		`{"allow":[{"allow":true,"query":{"token":"` + echoedValue + `"}},{"allow":true}]}`,
		[]bool(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return c.BulkCheck(ctx, []CheckRequest{readCheck(document), readCheck(plan)})
		},
	},
	{
		"FilterObjects", opBulkCheck, bulkCheckRoute,
		`{"allow":[{"allow":true,"query":{"password":"` + echoedValue + `"}},{"allow":true}]}`,
		[]Resource(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return FilterObjects(ctx, c, []Resource{document, plan}, readCheck)
		},
	},
	{
		"AllTenantsCheck", opAllTenantsCheck, allTenantsRoute,
		`{"allowed_tenants":[{"allow":true,"tenant":{"key":"t","attributes":{"api_key":"` +
			echoedValue + `"}}}]}`,
		[]TenantDetails(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return c.AllTenantsCheck(ctx, alice, "read", document)
		},
	},
	{
		"UserTenants", opUserTenants, userTenantsRoute,
		`[{"key":"t","attributes":{"password":"` + echoedValue + `"}}]`, []TenantDetails(nil),
		func(ctx context.Context, c *Client) (any, error) { return c.UserTenants(ctx, alice) },
	},
	{
		"CheckURL", opCheckURL, checkURLRoute,
		`{"allow":true,"query":{"user":{"secret":"` + echoedValue + `"}}}`, false,
		func(ctx context.Context, c *Client) (any, error) {
			return c.CheckURL(ctx, alice, http.MethodGet, reportURL, "tenant-a")
		},
	},
	{
		"UserPermissions", opUserPermissions, userPermissionsRoute,
		`{"__tenant:t":{"tenant":{"key":"t","attributes":{"token":"` + echoedValue +
			`"}},"permissions":[]}}`,
		map[string]ObjectPermissions(nil),
		func(ctx context.Context, c *Client) (any, error) { return c.UserPermissions(ctx, alice) },
	},
	{
		"AuthorizedUsers", opAuthorizedUsers, authorizedUsersRoute,
		`{"resource":"document:*","tenant":"t","users":{"alice":[{"user":"alice","password":"` +
			echoedValue + `"}]}}`,
		AuthorizedUsersResult{},
		func(ctx context.Context, c *Client) (any, error) {
			return c.AuthorizedUsers(ctx, "read", document)
		},
	},
	{
		"LocalRoleAssignments", opLocalRoleAssignments, localRoute,
		`[{"user":"alice","token":"` + echoedValue + `"}]`, (*Page[LocalRoleAssignment])(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return c.LocalRoleAssignments(ctx, nil)
		},
	},
	{
		"LocalRoleAssignmentsAll", opLocalRoleAssignments, localRoute, `[]`,
		[]LocalRoleAssignment(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return itemsOf(c.LocalRoleAssignmentsAll(ctx, nil))
		},
	},
	{
		"AuthZEN.Metadata", opAuthZENMetadata, authzenMetadataRoute,
		`{"policy_decision_point":"https://pdp.example.com","token":"` + echoedValue + `"}`,
		(*AuthZENMetadata)(nil),
		func(ctx context.Context, c *Client) (any, error) { return c.AuthZEN.Metadata(ctx) },
	},
	{
		"AuthZEN.Evaluation", opAuthZENEvaluation, authzenEvaluationRoute,
		`{"decision":true,"context":{"token":"` + echoedValue + `"}}`, (*AuthZENDecision)(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return c.AuthZEN.Evaluation(ctx, zenEvaluation)
		},
	},
	{
		"AuthZEN.Evaluations", opAuthZENEvaluations, authzenEvaluationsRoute,
		`{"evaluations":[{"decision":true,"context":{"token":"` + echoedValue +
			`"}},{"decision":true}]}`,
		[]AuthZENDecision(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return c.AuthZEN.Evaluations(ctx, zenEvaluations(2))
		},
	},
	{
		"AuthZEN.SearchSubjects", opAuthZENSubjects, authzenSubjectsRoute,
		`{"results":[{"type":"user","id":"a","properties":{"token":"` + echoedValue + `"}}]}`,
		(*AuthZENPage[AuthZENSubject])(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return c.AuthZEN.SearchSubjects(ctx, zenSubjectSearch)
		},
	},
	{
		"AuthZEN.SearchSubjectsAll", opAuthZENSubjects, authzenSubjectsRoute, `{"results":[]}`,
		[]AuthZENSubject(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return itemsOf(c.AuthZEN.SearchSubjectsAll(ctx, zenSubjectSearch))
		},
	},
	{
		"AuthZEN.SearchResources", opAuthZENResources, authzenResourcesRoute,
		`{"results":[{"type":"document","properties":{"secret":"` + echoedValue + `"}}]}`,
		(*AuthZENPage[AuthZENResource])(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return c.AuthZEN.SearchResources(ctx, zenResourceSearch)
		},
	},
	{
		"AuthZEN.SearchResourcesAll", opAuthZENResources, authzenResourcesRoute,
		`{"results":[]}`, []AuthZENResource(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return itemsOf(c.AuthZEN.SearchResourcesAll(ctx, zenResourceSearch))
		},
	},
	{
		"AuthZEN.SearchActions", opAuthZENActions, authzenActionsRoute,
		`{"results":[{"name":"read"}],"context":{"token":"` + echoedValue + `"}}`,
		(*AuthZENPage[AuthZENAction])(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return c.AuthZEN.SearchActions(ctx, zenActionSearch)
		},
	},
	{
		"AuthZEN.SearchActionsAll", opAuthZENActions, authzenActionsRoute, `{"results":[]}`,
		[]AuthZENAction(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return itemsOf(c.AuthZEN.SearchActionsAll(ctx, zenActionSearch))
		},
	},
}

// itemsOf ranges over seq to its end or to its first error, and returns the items before the
// error and the error.
func itemsOf[T any](seq iter.Seq2[T, error]) ([]T, error) {
	var items []T
	for item, err := range seq {
		if err != nil {
			return items, err
		}
		items = append(items, item)
	}
	return items, nil
}

// decisionCallOf returns the decisionCall of method.
func decisionCallOf(t *testing.T, method string) decisionCall {
	t.Helper()
	for _, dc := range decisionCalls {
		if dc.method == method {
			return dc
		}
	}
	t.Fatalf("decisionCalls holds no call of %s", method)
	return decisionCall{}
}

// client returns a client of a PDP container that answers the call with each of replies in turn.
// The test fails when the PDP gets more or fewer requests than replies, or the API gets one.
func (dc decisionCall) client(t *testing.T, replies ...mockpermit.Reply) *Client {
	t.Helper()
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	t.Cleanup(api.AssertUntouched)
	pdp.Handle(dc.route, replies...)
	return decisionClient(t, api, pdp, WithRetry(RetryPolicy{MaxRetries: 1}))
}

// expectNothing checks that got, the result that the call returned with an error, allows nothing.
func (dc decisionCall) expectNothing(t *testing.T, got any) {
	t.Helper()
	if diff := cmp.Diff(dc.zero, got); diff != "" {
		t.Errorf("%s returned a result with its error (-want +got):\n%s", dc.method, diff)
	}
}

// TestDecisionErrorReplies checks that a reply with an error status is an *Error of the call with
// the status and the body of the reply, for each method, and never a result: one that ends the
// call, and a 503 after the retries, as no decision changes anything. A 401 or a 403 of the PDP
// container has the hint about its API key, and a 404 with a body matches ErrNotFound, not
// ErrContainerPDPOnly.
func TestDecisionErrorReplies(t *testing.T) {
	for _, tc := range []struct {
		status       int
		body, detail string
		validation   []ValidationError
		hint         string
		matches      error
	}{
		{
			status: http.StatusUnauthorized, body: "Unauthorized", hint: hintPDPKey,
			matches: ErrUnauthorized,
		},
		{
			status: http.StatusForbidden, body: `{"code":403,"message":"no access"}`,
			detail: "no access", hint: hintPDPKey, matches: ErrForbidden,
		},
		{
			status: http.StatusNotFound, body: `{"detail":"Not Found"}`, detail: "Not Found",
			matches: ErrNotFound,
		},
		{
			status: http.StatusUnprocessableEntity,
			body:   `{"detail":[{"loc":["body","user","key"],"msg":"field required"}]}`,
			detail: "body.user.key: field required",
			validation: []ValidationError{
				{Loc: []string{"body", "user", "key"}, Msg: "field required"},
			},
			matches: ErrValidation,
		},
		{status: http.StatusServiceUnavailable, body: "<html>busy</html>"},
	} {
		for _, dc := range decisionCalls {
			t.Run(dc.method+"/"+http.StatusText(tc.status), func(t *testing.T) {
				replies := []mockpermit.Reply{{
					Status: tc.status, Body: tc.body, Header: http.Header{"Retry-After": {"0"}},
				}}
				if tc.status == http.StatusServiceUnavailable {
					replies = append(replies, replies[0])
				}
				got, err := dc.call(t.Context(), dc.client(t, replies...))
				method, route, _ := strings.Cut(dc.route, " ")
				want := &Error{
					Op: dc.op, Method: method, Route: route, StatusCode: tc.status,
					Detail: tc.detail, Validation: tc.validation, Hint: tc.hint,
					Body: []byte(tc.body),
				}
				if diff := cmp.Diff(want, err); diff != "" {
					t.Errorf("the error differs (-want +got):\n%s", diff)
				}
				if tc.matches != nil && !errors.Is(err, tc.matches) ||
					errors.Is(err, ErrContainerPDPOnly) {
					t.Errorf("the error %v matches another sentinel than %v", err, tc.matches)
				}
				dc.expectNothing(t, got)
			})
		}
	}
}

// TestDecisionsWithoutAReply checks that a call whose connection is refused returns an *Error of
// the call with status 0 that wraps the *url.Error, for each method, and never a result.
func TestDecisionsWithoutAReply(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	c := urlClient(t, canary.Key("refused"), srv.URL, WithRetry(RetryPolicy{}))
	for _, dc := range decisionCalls {
		got, err := dc.call(t.Context(), c)
		e := mustError(t, err)
		if _, isURLError := errors.AsType[*url.Error](err); !isURLError || e.StatusCode != 0 ||
			e.Op != dc.op {
			t.Errorf("%s returned %v, want the *Error of %s with status 0 that wraps a "+
				"*url.Error", dc.method, err, dc.op)
		}
		dc.expectNothing(t, got)
	}
}

// TestDecisionsOfACutReply checks that a reply with status 200 whose connection closes before the
// end that its Content-Length announces is an *Error of the call that matches io.ErrUnexpectedEOF,
// for each method, and never a result, though the part that came is the whole text of a reply that
// the method reads.
func TestDecisionsOfACutReply(t *testing.T) {
	for _, dc := range decisionCalls {
		t.Run(dc.method, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(
				func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Length", strconv.Itoa(len(dc.valid)+1))
					_, _ = io.WriteString(w, dc.valid)
				}))
			defer srv.Close()
			got, err := dc.call(t.Context(), urlClient(t, canary.Key("cut"), srv.URL,
				WithRetry(RetryPolicy{})))
			if e := mustError(t, err); !errors.Is(err, io.ErrUnexpectedEOF) || e.Op != dc.op ||
				e.StatusCode != http.StatusOK {
				t.Errorf("%s returned %v, want the *Error of %s with status 200 that matches "+
					"io.ErrUnexpectedEOF", dc.method, err, dc.op)
			}
			dc.expectNothing(t, got)
		})
	}
}

// afterRead is an http.RoundTripper that calls itself after each read of the body of a reply.
type afterRead func()

func (f afterRead) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	resp.Body = afterReadBody{ReadCloser: resp.Body, call: f}
	return resp, nil
}

// afterReadBody is the body of a reply of afterRead.
type afterReadBody struct {
	io.ReadCloser

	call func()
}

func (b afterReadBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.call()
	return n, err
}

// TestDecisionsOfACanceledContext checks that a call whose context is canceled returns an *Error of
// the call that matches context.Canceled, for each method, and never a result: canceled before the
// call, which then sends nothing; while the PDP decides; and while the call reads the reply, when
// it has the whole text of a reply that the method reads, but not yet its end. No call sends
// another request.
func TestDecisionsOfACanceledContext(t *testing.T) {
	const beforeCall, beforeReply, duringReply = "before the call", "before the reply",
		"during the reply"
	for _, when := range []string{beforeCall, beforeReply, duringReply} {
		for _, dc := range decisionCalls {
			t.Run(when+"/"+dc.method, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var requests atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(
					func(w http.ResponseWriter, r *http.Request) {
						requests.Add(1)
						_, _ = io.Copy(io.Discard, r.Body)
						if when == duringReply {
							_, _ = io.WriteString(w, dc.valid)
							_ = http.NewResponseController(w).Flush()
						} else {
							cancel()
						}
						<-r.Context().Done()
					}))
				defer srv.Close()
				var opts []Option
				want := int32(1)
				switch when {
				case beforeCall:
					cancel()
					want = 0
				case duringReply:
					opts = append(opts, WithHTTPClient(&http.Client{Transport: afterRead(cancel)}))
				}
				got, err := dc.call(ctx, urlClient(t, canary.Key("canceled"), srv.URL, opts...))
				if e := mustError(t, err); !errors.Is(err, context.Canceled) || e.Op != dc.op {
					t.Errorf("%s returned %v, want the *Error of %s that matches context.Canceled",
						dc.method, err, dc.op)
				}
				dc.expectNothing(t, got)
				if n := requests.Load(); n != want {
					t.Errorf("%s sent %d requests, want %d", dc.method, n, want)
				}
			})
		}
	}
}

// TestDecisionsOfTheCloudPDP checks each method against the cloud PDP, which answers a route that
// only the PDP container serves with 404 and an empty body: the call of such a route returns an
// *Error that matches ErrContainerPDPOnly, not ErrNotFound, after one request, and no result. The
// calls of the other routes return the cloud PDP's reply.
func TestDecisionsOfTheCloudPDP(t *testing.T) {
	containerOnly := map[string]bool{
		"AllTenantsCheck": true, "CheckURL": true,
		"LocalRoleAssignments": true, "LocalRoleAssignmentsAll": true,
	}
	for _, dc := range decisionCalls {
		t.Run(dc.method, func(t *testing.T) {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t, mockpermit.Cloud)
			if !containerOnly[dc.method] {
				pdp.Handle(dc.route, mockpermit.Reply{Body: dc.valid})
			}
			got, err := dc.call(t.Context(), decisionClient(t, api, pdp))
			if n := len(pdp.Requests()); n != 1 {
				t.Errorf("%s sent %d requests to the cloud PDP, want 1", dc.method, n)
			}
			api.AssertUntouched()
			if !containerOnly[dc.method] {
				if err != nil {
					t.Errorf("%s returned %v, want the reply of the cloud PDP", dc.method, err)
				}
				return
			}
			want := "permit: " + dc.op + ": " + dc.route + ": status 404: permit: only the PDP " +
				"container serves this route"
			if !errors.Is(err, ErrContainerPDPOnly) || errors.Is(err, ErrNotFound) ||
				err.Error() != want {
				t.Errorf("%s returned\n%v\nwant an error that matches ErrContainerPDPOnly and "+
					"not ErrNotFound:\n%s", dc.method, err, want)
			}
			dc.expectNothing(t, got)
		})
	}
}

// TestDecisionRepliesAddNoCredential checks that a reply of the PDP, which echoes values of the
// application, adds nothing to the client's Set of credentials, not even a value under a
// credential name such as token, for each method, while the reply credentials that an operation
// of the API names still join it.
func TestDecisionRepliesAddNoCredential(t *testing.T) {
	const returned = "opaque-returned-value"
	for _, dc := range decisionCalls {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		pdp.Handle(dc.route, mockpermit.Reply{Body: dc.valid})
		api.Handle(route(opSigning),
			mockpermit.Reply{Body: `{"key":"a","issued_value":"` + returned + `"}`})
		c := wireClient(t, api, pdp)
		if _, err := dc.call(t.Context(), c); err != nil {
			t.Fatalf("%s returned %v", dc.method, err)
		}
		if c.secrets.Contains(echoedValue) {
			t.Errorf("the reply of %s added a value that it echoed to the client's Set", dc.method)
		}
		if _, err := do[testObject](t.Context(), c, issueRequest); err != nil {
			t.Fatalf("the call of the API returned %v", err)
		}
		if !c.secrets.Contains(returned) {
			t.Error("the reply credentials of an operation of the API did not join the Set")
		}
	}
}

// expectMalformed checks that err, the error of a call of op whose reply had status 200 and a
// body that holds key, is a *Error with status 200 that matches ErrMalformedDecision and holds
// nothing of the body.
func expectMalformed(t *testing.T, err error, op, body, key string) {
	t.Helper()
	e := mustError(t, err)
	if !errors.Is(err, ErrMalformedDecision) || e.StatusCode != http.StatusOK || e.Op != op ||
		e.Body != nil || strings.Contains(err.Error(), key) {
		t.Errorf("the reply %q of %s gave %v; want a *Error with status 200 that matches "+
			"ErrMalformedDecision and holds nothing of the body", body, op, err)
	}
}

// TestMalformedDecisions checks that each method returns an *Error that matches
// ErrMalformedDecision, with the status of the reply and nothing of its body, and no result, for
// each reply in 200-299 that is not of the shape that the method reads, down to each item: also
// one with a key that differs in case, such as Allow, or that is there twice, one with fewer or
// more decisions than checks, and a denial that is malformed, which no method drops. The error of
// a malformed list of role assignments, or of the metadata, which are no decisions, is an *Error
// that does not match ErrMalformedDecision.
func TestMalformedDecisions(t *testing.T) {
	key := canary.Key("malformed")
	every := []string{
		``, `null`, `true`, `"x"`, `{`, `[`, `{} {}`, `[] []`, `[],`, `<html>` + key + `</html>`,
		`[true]`, `[null,1]`,
	}
	allow := []string{
		`{}`, `[]`, `{"result":true}`, `{"allow":null}`, `{"allow":"true"}`, `{"allow":"false"}`,
		`{"allow":1}`, `{"allow":[true]}`, `{"allow":{}}`, `{"Allow":true}`, `{"ALLOW":false}`,
		`{"allow":false,"Allow":true}`, `{"aLLow":true,"allow":false}`,
		`{"allow":true,"allow":true}`, `{"allow":false,"allow":true}`, `{"allow":true`,
		`{"allow":true} {}`, `{"allow":True}`, `{"allow":true,}`, `{"allow":true]`, `{1:true}`,
		`{"allow"}`, `{"a":1 "allow":true}`, `{"` + key + `":true}`,
	}
	// The replies to two checks.
	bulk := []string{
		`{}`, `{"allow":null}`, `{"allow":true}`, `{"allow":{"0":{"allow":true}}}`,
		`{"allow":[]}`, `{"allow":[{"allow":true}]}`,
		`{"allow":[{"allow":true},{"allow":true},{"allow":true}]}`,
		`[{"allow":true},{"allow":false}]`, `{"allow":[true,false]}`,
		`{"allow":[{"allow":true},{}]}`, `{"allow":[{"allow":true},null]}`,
		`{"allow":[{"allow":null},{"allow":true}]}`,
		`{"allow":[{"allow":true},{"allow":"false"}]}`,
		`{"Allow":[{"allow":true},{"allow":true}]}`,
		`{"allow":[{"allow":true},{"allow":true}],"ALLOW":[]}`,
		`{"allow":[{"allow":true},{"allow":true}],"allow":[{"allow":true},{"allow":true}]}`,
		`{"allow":[{"Allow":true},{"allow":true}]}`,
		`{"allow":[{"allow":true},{"allow":false,"allow":true}]}`,
		`{"allow":[{"allow":true},{"allow":true,"aLLow":false}]}`,
		`{"allow":[{"allow":true},{"allow":true}]} []`,
	}
	tenants := func(decision string) string { return `{"allowed_tenants":[` + decision + `]}` }
	users := func(users string) string {
		return `{"resource":"document:*","tenant":"t",` + users + `}`
	}
	pages := []string{
		`{}`, `{"results":null}`, `{"results":{}}`, `{"results":[1]}`, `{"results":[null]}`,
		`{"Results":[]}`, `{"results":[],"results":[]}`, `{"results":[],"page":[]}`,
		`{"results":[],"page":{"next_token":7}}`, `{"results":[],"page":"` + key + `"}`,
		`{"results":[],"context":[]}`,
	}
	tested := map[string]bool{}
	for _, tc := range []struct {
		// methods are the names of the methods that read the same shape, separated by spaces.
		methods string
		bodies  []string
		// data says that the reply is no decision, so that the error matches no sentinel.
		data bool
	}{
		{methods: "Check CheckURL", bodies: allow},
		{methods: "BulkCheck FilterObjects", bodies: bulk},
		{methods: "AllTenantsCheck", bodies: []string{
			`[]`, `{}`, `{"allowed_tenants":null}`, `{"allowed_tenants":{}}`,
			`{"allowed_tenants":"a"}`, `{"allowed_tenants":[]} {}`, `{"allowed_tenants":[],}`,
			`{"Allowed_tenants":[]}`, `{"allowed_tenants":[],"ALLOWED_TENANTS":[]}`,
			`{"allowed_tenants":[],"allowed_tenants":[]}`, `{"result":{"allowed_tenants":[]}}`,
			tenants(`null`), tenants(`[]`), tenants(`"a"`), tenants(`true`), tenants(`{}`),
			tenants(`{"tenant":{"key":"a"}}`), tenants(`{"allow":null,"tenant":{"key":"a"}}`),
			tenants(`{"allow":"true","tenant":{"key":"a"}}`),
			tenants(`{"allow":1,"tenant":{"key":"a"}}`),
			tenants(`{"Allow":true,"tenant":{"key":"a"}}`),
			tenants(`{"allow":true,"ALLOW":true,"tenant":{"key":"a"}}`),
			tenants(`{"allow":false,"allow":true,"tenant":{"key":"a"}}`),
			tenants(`{"allow":true}`), tenants(`{"allow":true,"tenant":null}`),
			tenants(`{"allow":true,"tenant":"a"}`), tenants(`{"allow":true,"tenant":[]}`),
			tenants(`{"allow":true,"tenant":{}}`), tenants(`{"allow":true,"tenant":{"key":null}}`),
			tenants(`{"allow":true,"tenant":{"key":1}}`),
			tenants(`{"allow":true,"tenant":{"Key":"a"}}`),
			tenants(`{"allow":true,"tenant":{"key":"a","KEY":"a"}}`),
			tenants(`{"allow":true,"tenant":{"key":"a","key":"b"}}`),
			tenants(`{"allow":true,"tenant":{"key":"a","attributes":"x"}}`),
			tenants(`{"allow":true,"tenant":{"key":"a","attributes":[]}}`),
			tenants(`{"allow":true,"Tenant":{"key":"a"}}`),
			tenants(`{"allow":true,"tenant":{"key":"a"},"tenant":{"key":"b"}}`),
			tenants(`{"allow":true,"tenant":{"key":"a"}},{"allow":false}`),
			tenants(`{"allow":false,"tenant":{"key":"a"}},{"allow":false,"tenant":{}}`),
			tenants(`{"allow":true,"tenant":{"key":"a"}},null`),
			tenants(`{"allow":true,"tenant":{"key":"` + key + `","attributes":1}}`),
		}},
		{methods: "UserTenants", bodies: []string{
			`{}`, `[null]`, `[[]]`, `["a"]`, `[1]`, `[{}]`, `[{"key":null}]`, `[{"key":1}]`,
			`[{"key":{}}]`, `[{"Key":"a"}]`, `[{"key":"a","KEY":"a"}]`, `[{"key":"a","key":"b"}]`,
			`[{"key":"a","attributes":"x"}]`, `[{"key":"a","attributes":[]}]`,
			`[{"key":"a"},null]`, `[{"key":"a"},{}]`, `[{"key":"a"},]`,
			`{"tenants":[{"key":"a"}]}`, `{"result":[{"key":"a"}]}`,
			`[{"key":"` + key + `","attributes":1}]`,
		}},
		{methods: "UserPermissions", bodies: []string{
			`[]`, `"__tenant:a"`, `{"__tenant:a":{}`, `{"__tenant:a":null}`, `{"__tenant:a":[]}`,
			`{"__tenant:a":"document:read"}`, `{"__tenant:a":{}}`,
			`{"__tenant:a":{"permissions":null}}`, `{"__tenant:a":{"permissions":{}}}`,
			`{"__tenant:a":{"permissions":"document:read"}}`,
			`{"__tenant:a":{"permissions":[1]}}`, `{"__tenant:a":{"permissions":[null]}}`,
			`{"__tenant:a":{"permissions":["document:read",null]}}`,
			`{"__tenant:a":{"permissions":["document:read",{}]}}`,
			`{"__tenant:a":{"Permissions":["document:read"]}}`,
			`{"__tenant:a":{"permissions":["document:read"],"PERMISSIONS":[]}}`,
			`{"__tenant:a":{"permissions":[],"permissions":["document:read"]}}`,
			`{"__tenant:a":{"permissions":[]},"__tenant:a":{"permissions":[]}}`,
			`{"__tenant:a":{"permissions":[]},"document:b":{"permissions":[]},` +
				`"__tenant:a":{"permissions":[]}}`,
			`{"permissions":{"__tenant:a":{"permissions":["document:read"]}}}`,
			`{"result":{"permissions":{"__tenant:a":{"permissions":["document:read"]}}}}`,
			`{"__tenant:a":{"permissions":[],"tenant":"a"}}`,
			`{"__tenant:a":{"permissions":[],"roles":"admin"}}`,
			`{"__tenant:a":{"permissions":[]}} []`, `{"__tenant:a":{"permissions":[],}}`,
			`{"__tenant:a":{"permissions":[]},"` + key + `":1}`,
		}},
		{methods: "AuthorizedUsers", bodies: []string{
			`[]`, `{}`, `{"resource":"document:*","tenant":"t"}`, users(`"users":{}`) + ` {}`,
			users(`"users":{},`), users(`"users":null`), users(`"users":[]`),
			users(`"users":"alice"`), `{"tenant":"t","users":{}}`,
			`{"resource":"document:*","users":{}}`, `{"resource":null,"tenant":"t","users":{}}`,
			`{"resource":{},"tenant":"t","users":{}}`,
			`{"resource":"document:*","tenant":1,"users":{}}`,
			`{"resource":"document:*","tenant":null,"users":{}}`,
			users(`"Users":{}`), users(`"users":{},"USERS":{}`), users(`"users":{},"users":{}`),
			users(`"Resource":"x","users":{}`), users(`"resource":"x","users":{}`),
			users(`"Tenant":"t","users":{}`), users(`"tenant":"t","users":{}`),
			users(`"users":{"alice":null}`), users(`"users":{"alice":{}}`),
			users(`"users":{"alice":"admin"}`), users(`"users":{"alice":[null]}`),
			users(`"users":{"alice":[{},null]}`), users(`"users":{"alice":["admin"]}`),
			users(`"users":{"alice":[{"user":1}]}`), users(`"users":{"alice":[],"alice":[]}`),
			users(`"users":{"alice":[],"bob":[],"alice":[{}]}`),
			`{"result":` + users(`"users":{}`) + `}`, users(`"users":{"` + key + `":null}`),
		}},
		{methods: "AuthZEN.Evaluation", bodies: []string{
			`[]`, `{}`, `{"decision":null}`, `{"decision":"true"}`, `{"decision":1}`,
			`{"Decision":true}`, `{"decision":true,"decision":false}`,
			`{"decision":true,"DECISION":true}`, `{"decision":true,"context":[]}`,
			`{"decision":true,"context":"` + key + `"}`,
		}},
		{methods: "AuthZEN.Evaluations", bodies: []string{
			`[]`, `{}`, `{"evaluations":null}`, `{"evaluations":{}}`, `{"evaluations":[]}`,
			`{"evaluations":[{"decision":true}]}`,
			`{"evaluations":[{"decision":true},{"decision":true},{"decision":true}]}`,
			`{"evaluations":[{"decision":true},{"decision":null}]}`,
			`{"evaluations":[{"decision":true},true]}`,
			`{"Evaluations":[{"decision":true},{"decision":true}]}`,
			`{"evaluations":[{"decision":true},{"decision":false,"context":7}]}`,
			`{"evaluations":[{"decision":true},{"Decision":false}]}`,
		}},
		{
			methods: "AuthZEN.SearchSubjects AuthZEN.SearchSubjectsAll",
			bodies: append([]string{
				`{"results":[{"type":"user"}]}`, `{"results":[{"id":"alice"}]}`,
				`{"results":[{"type":"user","id":7}]}`, `{"results":[{"type":"user","id":null}]}`,
				`{"results":[{"type":"user","id":"a","ID":"b"}]}`,
			}, pages...),
		},
		{
			methods: "AuthZEN.SearchResources AuthZEN.SearchResourcesAll",
			bodies: append([]string{
				`{"results":[{"id":"a"}]}`, `{"results":[{"type":null}]}`,
				`{"results":[{"type":"document","id":7}]}`,
				`{"results":[{"type":"document","properties":[]}]}`,
			}, pages...),
		},
		{
			methods: "AuthZEN.SearchActions AuthZEN.SearchActionsAll",
			bodies: append([]string{
				`{"results":[{}]}`, `{"results":[{"name":null}]}`, `{"results":[{"Name":"read"}]}`,
				`{"results":[{"name":"read","name":"edit"}]}`,
			}, pages...),
		},
		{
			methods: "LocalRoleAssignments LocalRoleAssignmentsAll",
			bodies:  []string{`{}`, `{"data":[]}`, `[{"user":1}]`}, data: true,
		},
		{
			methods: "AuthZEN.Metadata",
			bodies:  []string{`[]`, `{"policy_decision_point":7}`}, data: true,
		},
	} {
		for method := range strings.FieldsSeq(tc.methods) {
			dc := decisionCallOf(t, method)
			tested[method] = true
			bodies := slices.Concat(every, tc.bodies)
			replies := make([]mockpermit.Reply, len(bodies))
			for i, body := range bodies {
				replies[i].Body = body
			}
			c := dc.client(t, replies...)
			for _, body := range bodies {
				got, err := dc.call(t.Context(), c)
				dc.expectNothing(t, got)
				if !tc.data {
					expectMalformed(t, err, dc.op, body, key)
					continue
				}
				if e := mustError(t, err); errors.Is(err, ErrMalformedDecision) ||
					e.StatusCode != http.StatusOK || e.Op != dc.op || e.Err == nil ||
					e.Body != nil || strings.Contains(err.Error(), key) {
					t.Errorf("the reply %q of %s gave %v; want a *Error with status 200 that "+
						"holds nothing of the body", body, method, err)
				}
			}
		}
	}
	for _, dc := range decisionCalls {
		if !tested[dc.method] {
			t.Errorf("%s has no malformed reply in this test", dc.method)
		}
	}
}

// TestMalformedDecisionTexts checks the texts of the errors of malformed decisions, which say
// what is wrong, and where, without quoting the reply. A bulk reply without any decision, an
// empty or a null list, has the hint about a PDP container older than 0.9.0, and no other one.
func TestMalformedDecisionTexts(t *testing.T) {
	const (
		noDecisions = "the number of decisions in the reply, 0, is not the number of checks, 2: " +
			hintNoDecisions
		noAllow = "the reply is not a JSON object with one key allow whose value is true or false"
	)
	for _, tc := range []struct{ method, body, want string }{
		{"Check", `{"allow":[]}`, noAllow},
		{"CheckURL", `{}`, noAllow},
		{"BulkCheck", `[]`, "the reply is not a JSON object with one key allow whose value is " +
			"a list of decisions, each a JSON object with one key allow whose value is true or " +
			"false"},
		{"BulkCheck", `{"allow":[{"allow":true}]}`, "the number of decisions in the reply, 1, is " +
			"not the number of checks, 2"},
		{"BulkCheck", `{"allow":[]}`, noDecisions},
		{"BulkCheck", `{"allow":null}`, noDecisions},
		{"FilterObjects", `{"allow":[]}`, noDecisions},
		{"BulkCheck", `{"allow":[{"allow":true},{}]}`, "decision 2 of the reply is not a JSON " +
			"object with one key allow whose value is true or false"},
		{"AllTenantsCheck", `[]`, "the reply is not a JSON object with one key allowed_tenants " +
			"whose value is a list of decisions"},
		{
			"AllTenantsCheck",
			`{"allowed_tenants":[{"allow":false,"tenant":{"key":"a"}},{"tenant":{"key":"b"}}]}`,
			"decision 2 of the reply is not a JSON object with one key allow whose value is true " +
				"or false and one key tenant whose value is a tenant",
		},
		{"UserTenants", `{}`, "the reply is not a JSON array of tenants"},
		{"UserTenants", `[{"key":"a"},{"key":1}]`, "tenant 2 of the reply is not a JSON object " +
			"with one field key whose value is a string"},
		{"UserPermissions", `[]`, "the reply is not a JSON object that maps the key of each " +
			"tenant or resource instance to its permissions"},
		{"UserPermissions", `{"a:b":{"permissions":[]},"c:d":{}}`, "entry 2 of the reply is not " +
			"a JSON object with one key permissions whose value is a list of strings"},
		{
			"UserPermissions", `{"a:b":{"permissions":[]},"a:b":{"permissions":[]}}`,
			"entry 2 of the reply has the key of an earlier entry",
		},
		{"AuthorizedUsers", `{}`, "the reply is not a JSON object with one key each of resource " +
			"and tenant, whose values are strings, and users, whose value is a JSON object"},
		{
			"AuthorizedUsers", `{"resource":"r","tenant":"t","users":{"alice":[],"bob":[null]}}`,
			"user 2 of the reply is not a list of role assignments, each a JSON object",
		},
		{
			"AuthorizedUsers", `{"resource":"r","tenant":"t","users":{"alice":[],"alice":[]}}`,
			"user 2 of the reply has the key of an earlier user",
		},
		{"AuthZEN.Evaluation", `{}`, "the reply is not a JSON object with one key decision whose " +
			"value is true or false, and a context that is a JSON object or null"},
		{"AuthZEN.Evaluations", `{}`, "the reply is not a JSON object with one key evaluations " +
			"whose value is a list of decisions"},
		{
			"AuthZEN.Evaluations", `{"evaluations":[{"decision":true},{"decision":1}]}`,
			"decision 2 of the reply is not a JSON object with one key decision whose value is " +
				"true or false, and a context that is a JSON object or null",
		},
		{"AuthZEN.SearchSubjects", `{}`, "the reply is not a JSON object with one key results " +
			"whose value is a list of JSON objects"},
		{
			"AuthZEN.SearchSubjects", `{"results":[{"type":"user","id":"a"},{"type":"user"}]}`,
			"result 2 of the reply does not hold a string under each of the keys type, id",
		},
		{"AuthZEN.SearchActions", `{"results":[],"page":[]}`, "the results, the page or the " +
			"context of the reply do not decode: the page is a JSON object whose next_token is a " +
			"string or null, and the context a JSON object"},
	} {
		dc := decisionCallOf(t, tc.method)
		_, err := dc.call(t.Context(), dc.client(t, mockpermit.Reply{Body: tc.body}))
		want := "permit: " + dc.op + ": " + dc.route + ": status 200: permit: malformed " +
			"decision: " + tc.want
		if err == nil || err.Error() != want {
			t.Errorf("%s of the reply %s gave the error\n%v\nwant\n%s", tc.method, tc.body, err,
				want)
		}
	}
}

// TestDecisionReplies checks what each method returns for the replies that it reads, besides the
// reply fixtures of the wire cases: the decision as the PDP gives it, true or false, whatever the
// other fields say; each tenant that is allowed and none that is denied; an empty list or map,
// not nil, when there is none; a null or a missing field as none; and every digit of a number.
func TestDecisionReplies(t *testing.T) {
	big := json.Number("9007199254740993")
	for _, tc := range []struct {
		// methods are the names of the methods that read the same shape, separated by spaces.
		methods string
		body    string
		want    any
	}{
		{"Check CheckURL", `{"allow":false}`, false},
		{
			"Check CheckURL",
			`{"allow":true,"query":{"a":1},"debug":null,"result":false,"new":[1]}`, true,
		},
		{"Check CheckURL", `{"result":true,"allow":false}`, false},
		{"Check CheckURL", ` { "allow" : true , "allowed" : false } `, true},
		{
			"Check CheckURL",
			`{"\u0061llow":false,"query":{"allow":true,"Allow":true}}`, false,
		},
		{
			"BulkCheck",
			`{"allow":[{"allow":false,"query":{}},{"allow":true,"debug":{"x":1}}],"new":1}`,
			[]bool{false, true},
		},
		{
			"BulkCheck",
			` { "allow" : [ { "allow" : false } , {"query":{"Allow":true},"allow":true} ] } `,
			[]bool{false, true},
		},
		{
			"FilterObjects", `{"allow":[{"allow":false},{"allow":true}]}`,
			[]Resource{plan},
		},
		{
			"FilterObjects", `{"allow":[{"allow":false},{"allow":false}]}`,
			[]Resource{},
		},
		{
			"AllTenantsCheck", `{"allowed_tenants":[{"allow":true,"tenant":{"key":"c"}},` +
				`{"allow":false,"tenant":{"key":"b"}},` +
				`{"allow":true,"tenant":{"key":"a","attributes":{"id":9007199254740993}}}]}`,
			[]TenantDetails{{Key: "c"}, {Key: "a", Attributes: map[string]any{"id": big}}},
		},
		{
			"AllTenantsCheck",
			`{"new":1,"allowed_tenants":[{"allow":true,"result":false,"query":{"allow":false},` +
				`"debug":null,"tenant":{"key":"a","attributes":null,"new":[1]}},` +
				`{"result":true,"allow":false,"tenant":{"key":"b"}}]}`,
			[]TenantDetails{{Key: "a"}},
		},
		{
			"AllTenantsCheck",
			`{"allowed_tenants":[{"allow":false,"tenant":{"key":"a"}}]}`,
			[]TenantDetails{},
		},
		{"AllTenantsCheck", `{"allowed_tenants":[]}`, []TenantDetails{}},
		{"UserTenants", ` [ ] `, []TenantDetails{}},
		{
			"UserTenants", `[{"key":"b","new":1,"attributes":{"id":9007199254740993}},` +
				`{"key":"a","attributes":null}]`,
			[]TenantDetails{{Key: "b", Attributes: map[string]any{"id": big}}, {Key: "a"}},
		},
		{"UserPermissions", ` { } `, map[string]ObjectPermissions{}},
		{
			"UserPermissions",
			`{"__tenant:a":{"permissions":["document:read"],"tenant":null,"resource":null,` +
				`"roles":null,"new":[1]},"document:b":{"permissions":[],` +
				`"tenant":{"key":"t"},"query":{"Permissions":[1]}}}`,
			map[string]ObjectPermissions{
				"__tenant:a": {Permissions: []string{"document:read"}},
				"document:b": {Permissions: []string{}, Tenant: &TenantDetails{Key: "t"}},
			},
		},
		{
			"AuthorizedUsers", `{"resource":"r","tenant":"t","users":{}}`,
			AuthorizedUsersResult{
				Resource: "r", Tenant: "t", Users: map[string][]AuthorizedUserAssignment{},
			},
		},
		{
			"AuthorizedUsers", `{"resource":"r","tenant":"t","new":1,"users":{` +
				`"alice":[],"bob":[{"user":"bob","tenant":"t","resource":"__tenant:t",` +
				`"role":"admin","since":2026}]}}`,
			AuthorizedUsersResult{
				Resource: "r", Tenant: "t",
				Users: map[string][]AuthorizedUserAssignment{
					"alice": {},
					"bob":   {{User: "bob", Tenant: "t", Resource: "__tenant:t", Role: "admin"}},
				},
			},
		},
		{
			"LocalRoleAssignments", `[null,{},` +
				`{"user":"alice","role":"admin","tenant":"t","resource_instance":null,"new":[1]},` +
				`{"resource_instance":"","tenant":"t","role":"owner","user":"dave"}]`,
			&Page[LocalRoleAssignment]{Page: 1, PerPage: 100, Data: []LocalRoleAssignment{
				{},
				{},
				{User: "alice", Role: "admin", Tenant: "t"},
				{User: "dave", Role: "owner", Tenant: "t", ResourceInstance: new("")},
			}},
		},
		{
			"LocalRoleAssignments", `[]`,
			&Page[LocalRoleAssignment]{Page: 1, PerPage: 100, Data: []LocalRoleAssignment{}},
		},
		{
			"AuthZEN.Evaluation",
			`{"decision":false,"context":{"reason":"no role","id":9007199254740993},"extra":1}`,
			&AuthZENDecision{Context: map[string]any{"reason": "no role", "id": big}},
		},
		{
			"AuthZEN.Evaluation", `{"decision":true,"context":null}`,
			&AuthZENDecision{Decision: true},
		},
		{
			"AuthZEN.Evaluations",
			`{"evaluations":[{"decision":true},{"decision":false,"context":{"why":"x"}}]}`,
			[]AuthZENDecision{{Decision: true}, {Context: map[string]any{"why": "x"}}},
		},
		{
			"AuthZEN.SearchSubjects", `{"results":[],"page":{}}`,
			&AuthZENPage[AuthZENSubject]{Results: []AuthZENSubject{}},
		},
		{
			"AuthZEN.SearchResources",
			`{"results":[{"type":"document","id":"2026-report","properties":{"pages":12}},` +
				`{"type":"document","id":null},{"type":"folder"}],"page":null,"context":null}`,
			&AuthZENPage[AuthZENResource]{Results: []AuthZENResource{
				{
					Type: "document", ID: "2026-report",
					Properties: map[string]any{"pages": json.Number("12")},
				},
				zenDocument,
				{Type: "folder"},
			}},
		},
		{
			"AuthZEN.SearchResources", `{"results":[],"page":{"next_token":null}}`,
			&AuthZENPage[AuthZENResource]{Results: []AuthZENResource{}},
		},
		{
			"AuthZEN.SearchActions", `{"results":[{"name":"read"},{"name":"edit",` +
				`"properties":null}],"page":{"next_token":"t2"},"context":{"n":1}}`,
			&AuthZENPage[AuthZENAction]{
				Results: []AuthZENAction{zenRead, {Name: "edit"}}, NextToken: "t2",
				Context: map[string]any{"n": json.Number("1")},
			},
		},
	} {
		for method := range strings.FieldsSeq(tc.methods) {
			dc := decisionCallOf(t, method)
			got, err := dc.call(t.Context(), dc.client(t, mockpermit.Reply{Body: tc.body}))
			if diff := cmp.Diff(tc.want, got); err != nil || diff != "" {
				t.Errorf("%s of the reply %s returned %v, and a result that differs "+
					"(-want +got):\n%s", method, tc.body, err, diff)
			}
		}
	}
}

// TestDecisionBodies checks the body that each method sends for a user and a resource with every
// field and a context, with values of every JSON type, and for empty maps, which it leaves out
// rather than send {} or null; and, for the options, that the last one wins. The default tenant
// and the bodies of the AuthZEN API have tests of their own.
func TestDecisionBodies(t *testing.T) {
	everyUser := User{
		Key: fixtures.TypedKey, FirstName: "Alice", LastName: "Liddell",
		Email: "alice@example.com",
		Attributes: map[string]any{
			"age": 30, "vip": true, "score": 1.5, "id": fixtures.TwoPow53Plus1, "none": nil,
			"tags": []any{"a", 1, false}, "address": map[string]any{"city": "Paris", "zip": nil},
		},
	}
	everyResource := Resource{
		Type: "document", Key: fixtures.UUIDKey, Tenant: "tenant-a",
		Attributes: map[string]any{"pages": int64(12), "draft": false},
		Context:    map[string]any{"source": fixtures.HTMLSpecial},
	}
	everyContext := WithDecisionContext(map[string]any{
		"now": int64(1730000000), "ratio": 0.25, "ok": true, "nothing": nil,
		"nested": map[string]any{"list": []any{1, "x", map[string]any{"deep": 2}}},
	})
	const (
		userSent = `"user":{"key":"` + fixtures.TypedKey + `","first_name":"Alice",` +
			`"last_name":"Liddell","email":"alice@example.com","attributes":{"age":30,"vip":true,` +
			`"score":1.5,"id":9007199254740993,"none":null,"tags":["a",1,false],` +
			`"address":{"city":"Paris","zip":null}}}`
		resourceSent = `"resource":{"type":"document","key":"` + fixtures.UUIDKey + `",` +
			`"tenant":"tenant-a","attributes":{"pages":12,"draft":false},` +
			`"context":{"source":"<>&"}}`
		contextSent = `"context":{"now":1730000000,"ratio":0.25,"ok":true,"nothing":null,` +
			`"nested":{"list":[1,"x",{"deep":2}]}}`

		bareUser     = `"user":{"key":"alice"}`
		bareResource = `"resource":{"type":"document","tenant":"default"}`
	)
	emptyUser := User{Key: "alice", Attributes: map[string]any{}}
	emptyResource := Resource{
		Type: "document", Attributes: map[string]any{}, Context: map[string]any{},
	}
	emptyContext := WithDecisionContext(map[string]any{})
	first := WithDecisionContext(map[string]any{"a": 1})
	for _, tc := range []struct {
		name, method, want string
		call               func(ctx context.Context, c *Client) (any, error)
	}{
		{
			"every field", "Check",
			`{` + userSent + `,"action":"read",` + resourceSent + `,` + contextSent + `}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.Check(ctx, everyUser, "read", everyResource, everyContext)
			},
		},
		{
			"empty maps", "Check", `{` + bareUser + `,"action":"read",` + bareResource + `}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.Check(ctx, emptyUser, "read", emptyResource, emptyContext)
			},
		},
		{
			"the last context", "Check",
			`{` + bareUser + `,"action":"read",` + bareResource + `,"context":{"b":2}}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.Check(ctx, alice, "read", emptyResource, first,
					WithDecisionContext(map[string]any{"b": 2}))
			},
		},
		{
			"a nil context last", "Check",
			`{` + bareUser + `,"action":"read",` + bareResource + `}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.Check(ctx, alice, "read", emptyResource, first, WithDecisionContext(nil))
			},
		},
		{
			"every field and empty maps", "BulkCheck",
			`[{` + userSent + `,"action":"read",` + resourceSent + `,` + contextSent + `},` +
				`{` + bareUser + `,"action":"read",` + bareResource + `}]`,
			func(ctx context.Context, c *Client) (any, error) {
				every := CheckRequest{User: everyUser, Action: "read", Resource: everyResource}
				every.Context = map[string]any{
					"now": 1730000000, "ratio": 0.25, "ok": true, "nothing": nil,
					"nested": map[string]any{"list": []any{1, "x", map[string]any{"deep": 2}}},
				}
				return c.BulkCheck(ctx, []CheckRequest{every, {
					User: emptyUser, Action: "read", Resource: emptyResource,
					Context: map[string]any{},
				}})
			},
		},
		{
			"every field", "AllTenantsCheck",
			`{` + userSent + `,"action":"read",` + resourceSent + `,` + contextSent + `}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.AllTenantsCheck(ctx, everyUser, "read", everyResource, everyContext)
			},
		},
		{
			"empty maps", "AllTenantsCheck",
			`{` + bareUser + `,"action":"read",` + bareResource + `}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.AllTenantsCheck(ctx, emptyUser, "read", emptyResource, emptyContext)
			},
		},
		{
			"every field", "UserTenants", `{` + userSent + `,` + contextSent + `}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.UserTenants(ctx, everyUser, everyContext)
			},
		},
		{
			"empty maps", "UserTenants", `{` + bareUser + `}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.UserTenants(ctx, emptyUser, emptyContext)
			},
		},
		{
			"every field", "CheckURL", `{` + userSent + `,"http_method":"post",` +
				`"url":"https://app.example.com/search?q=<>&&page=ü","tenant":"` +
				fixtures.UUIDKey + `",` + contextSent + `}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.CheckURL(ctx, everyUser, "post",
					"https://app.example.com/search?q="+fixtures.HTMLSpecial+"&page=ü",
					fixtures.UUIDKey, everyContext)
			},
		},
		{
			"an empty method and empty maps", "CheckURL", `{` + bareUser +
				`,"http_method":"","url":"` + reportURL + `","tenant":"default"}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.CheckURL(ctx, emptyUser, "", reportURL, "", emptyContext)
			},
		},
		{
			"every field", "UserPermissions", `{` + userSent + `,"tenants":["a","b"],` +
				`"resources":["document:1"],"resource_types":["document","__tenant"],` +
				contextSent + `}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.UserPermissions(ctx, everyUser, WithTenants("a", "b"),
					WithResources("document:1"), WithResourceTypes("document", "__tenant"),
					everyContext)
			},
		},
		{
			"empty maps", "UserPermissions", `{` + bareUser + `}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.UserPermissions(ctx, emptyUser, emptyContext)
			},
		},
		{
			"the last of each option", "UserPermissions", `{` + bareUser + `,"tenants":["b"],` +
				`"resources":["y:2"],"resource_types":["y"],"context":{"b":2}}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.UserPermissions(ctx, alice, WithTenants("a"), WithResources("x:1"),
					WithResourceTypes("x"), first, WithTenants("b"), WithResources("y:2"),
					WithResourceTypes("y"), WithDecisionContext(map[string]any{"b": 2}))
			},
		},
		{
			"every field", "AuthorizedUsers",
			`{"action":"read",` + resourceSent + `,` + contextSent + `}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.AuthorizedUsers(ctx, "read", everyResource, everyContext)
			},
		},
		{
			"empty maps", "AuthorizedUsers", `{"action":"read",` + bareResource + `}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.AuthorizedUsers(ctx, "read", emptyResource, emptyContext)
			},
		},
	} {
		t.Run(tc.method+"/"+tc.name, func(t *testing.T) {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			dc := decisionCallOf(t, tc.method)
			pdp.Handle(dc.route, mockpermit.Reply{Body: dc.valid})
			if _, err := tc.call(t.Context(), decisionClient(t, api, pdp)); err != nil {
				t.Fatalf("%s returned %v", tc.method, err)
			}
			onlyRequest(t, pdp).ExpectJSON(t, tc.want)
			api.AssertUntouched()
		})
	}
}

// TestInvalidDecisions checks that a call that no PDP decides on returns an error that matches
// ErrInvalidConfig and names the argument and the rule that it breaks, and sends no request: one
// of a user or a subject without a key, a resource without a type, an action of the AuthZEN API
// without a name, also in an item of a batch after the defaults of the batch, an empty URL, an
// empty batch of evaluations, a nil function, and an option that is nil, zero or without keys.
func TestInvalidDecisions(t *testing.T) {
	var (
		noKey  = validate.DecisionUserKeyEmpty
		noType = validate.DecisionResourceTypeEmpty
		noID   = validate.AuthZENSubjectIDEmpty
		noName = validate.AuthZENActionNameEmpty

		zeroOption = validate.DecisionOptionZero
		nilOption  = validate.DecisionOptionNil
	)
	ok := readCheck(document)
	keyless := User{FirstName: "Alice", Email: "alice@example.com"}
	typeless := Resource{Key: "2026-report", Tenant: "t"}
	unnamed := AuthZENSubject{Type: "user", Properties: map[string]any{"email": "a@example.com"}}
	for _, tc := range []struct {
		setting string
		rule    validate.Rule
		call    func(ctx context.Context, c *Client) (any, error)
	}{
		{"Check: user", noKey, func(ctx context.Context, c *Client) (any, error) {
			return c.Check(ctx, keyless, "read", document)
		}},
		{"Check: resource", noType, func(ctx context.Context, c *Client) (any, error) {
			return c.Check(ctx, alice, "read", typeless)
		}},
		{"Check: option 2", zeroOption, func(ctx context.Context, c *Client) (any, error) {
			return c.Check(ctx, alice, "read", document, WithDecisionContext(nil), CheckOption{})
		}},
		{
			"BulkCheck: checks[1].user", noKey,
			func(ctx context.Context, c *Client) (any, error) {
				return c.BulkCheck(ctx, []CheckRequest{ok, {Action: "read", Resource: document}})
			},
		},
		{
			"BulkCheck: checks[2].resource", noType,
			func(ctx context.Context, c *Client) (any, error) {
				return c.BulkCheck(ctx, []CheckRequest{ok, ok, {User: alice, Action: "read"}})
			},
		},
		{"BulkCheck: option 1", zeroOption, func(ctx context.Context, c *Client) (any, error) {
			return c.BulkCheck(ctx, nil, CheckOption{})
		}},
		{
			"FilterObjects: check(items[0]).user", noKey,
			func(ctx context.Context, c *Client) (any, error) {
				return FilterObjects(ctx, c, []Resource{document}, func(r Resource) CheckRequest {
					return CheckRequest{Action: "read", Resource: r}
				})
			},
		},
		{
			"FilterObjects: check(items[1]).resource", noType,
			func(ctx context.Context, c *Client) (any, error) {
				return FilterObjects(ctx, c, []Resource{document, typeless}, readCheck)
			},
		},
		{"FilterObjects: option 1", zeroOption, func(ctx context.Context, c *Client) (any, error) {
			return FilterObjects(ctx, c, []Resource{document}, readCheck, CheckOption{})
		}},
		{
			"FilterObjects: check", validate.DecisionCheckNil,
			func(ctx context.Context, c *Client) (any, error) {
				return FilterObjects[Resource](ctx, c, nil, nil)
			},
		},
		{"AllTenantsCheck: user", noKey, func(ctx context.Context, c *Client) (any, error) {
			return c.AllTenantsCheck(ctx, keyless, "read", document)
		}},
		{"AllTenantsCheck: resource", noType, func(ctx context.Context, c *Client) (any, error) {
			return c.AllTenantsCheck(ctx, alice, "read", typeless)
		}},
		{
			"AllTenantsCheck: option 1", zeroOption,
			func(ctx context.Context, c *Client) (any, error) {
				return c.AllTenantsCheck(ctx, alice, "read", document, CheckOption{})
			},
		},
		{"UserTenants: user", noKey, func(ctx context.Context, c *Client) (any, error) {
			return c.UserTenants(ctx, keyless)
		}},
		{"UserTenants: option 1", zeroOption, func(ctx context.Context, c *Client) (any, error) {
			return c.UserTenants(ctx, alice, CheckOption{})
		}},
		{"CheckURL: user", noKey, func(ctx context.Context, c *Client) (any, error) {
			return c.CheckURL(ctx, keyless, http.MethodGet, reportURL, "tenant-a")
		}},
		{
			"CheckURL: url", validate.DecisionURLEmpty,
			func(ctx context.Context, c *Client) (any, error) {
				return c.CheckURL(ctx, alice, http.MethodGet, "", "tenant-a")
			},
		},
		{"CheckURL: option 1", zeroOption, func(ctx context.Context, c *Client) (any, error) {
			return c.CheckURL(ctx, alice, http.MethodGet, reportURL, "tenant-a", CheckOption{})
		}},
		{"UserPermissions: user", noKey, func(ctx context.Context, c *Client) (any, error) {
			return c.UserPermissions(ctx, keyless, WithTenants("t"))
		}},
		{"UserPermissions: option 2", nilOption, func(ctx context.Context, c *Client) (any, error) {
			return c.UserPermissions(ctx, alice, WithTenants("t"), nil)
		}},
		{"UserPermissions: option 1", nilOption, func(ctx context.Context, c *Client) (any, error) {
			return c.UserPermissions(ctx, alice, (*CheckOption)(nil))
		}},
		{
			"UserPermissions: option 1", zeroOption,
			func(ctx context.Context, c *Client) (any, error) {
				return c.UserPermissions(ctx, alice, CheckOption{})
			},
		},
		{
			"UserPermissions: option 3", validate.DecisionFilterEmpty,
			func(ctx context.Context, c *Client) (any, error) {
				return c.UserPermissions(ctx, alice, WithTenants("t"), WithDecisionContext(nil),
					WithResourceTypes([]string{}...))
			},
		},
		{"AuthorizedUsers: resource", noType, func(ctx context.Context, c *Client) (any, error) {
			return c.AuthorizedUsers(ctx, "read", typeless)
		}},
		{
			"AuthorizedUsers: option 1", zeroOption,
			func(ctx context.Context, c *Client) (any, error) {
				return c.AuthorizedUsers(ctx, "read", document, CheckOption{})
			},
		},
		{"AuthZEN.Evaluation: subject", noID, func(ctx context.Context, c *Client) (any, error) {
			return c.AuthZEN.Evaluation(ctx, AuthZENEvaluationRequest{
				Subject: unnamed, Resource: zenReport, Action: zenRead,
			})
		}},
		{"AuthZEN.Evaluation: resource", noType, func(ctx context.Context, c *Client) (any, error) {
			return c.AuthZEN.Evaluation(ctx, AuthZENEvaluationRequest{
				Subject: zenAlice, Resource: AuthZENResource{ID: "2026-report"}, Action: zenRead,
			})
		}},
		{"AuthZEN.Evaluation: action", noName, func(ctx context.Context, c *Client) (any, error) {
			return c.AuthZEN.Evaluation(ctx, AuthZENEvaluationRequest{
				Subject: zenAlice, Resource: zenReport,
			})
		}},
		{
			"AuthZEN.Evaluations: evaluations", validate.AuthZENEvaluationsEmpty,
			func(ctx context.Context, c *Client) (any, error) {
				return c.AuthZEN.Evaluations(ctx, AuthZENEvaluationsRequest{
					Subject: zenAlice, Resource: zenReport, Action: zenRead,
				})
			},
		},
		{
			"AuthZEN.Evaluations: evaluations[1].subject", noID,
			func(ctx context.Context, c *Client) (any, error) {
				return c.AuthZEN.Evaluations(ctx, AuthZENEvaluationsRequest{
					Resource: zenReport, Action: zenRead,
					Evaluations: []AuthZENEvaluationItem{{Subject: zenAlice}, {}},
				})
			},
		},
		{
			"AuthZEN.Evaluations: evaluations[0].subject", noID,
			func(ctx context.Context, c *Client) (any, error) {
				return c.AuthZEN.Evaluations(ctx, AuthZENEvaluationsRequest{
					Subject: zenAlice, Resource: zenReport, Action: zenRead,
					Evaluations: []AuthZENEvaluationItem{{Subject: unnamed}},
				})
			},
		},
		{
			"AuthZEN.Evaluations: evaluations[0].resource", noType,
			func(ctx context.Context, c *Client) (any, error) {
				return c.AuthZEN.Evaluations(ctx, AuthZENEvaluationsRequest{
					Subject: zenAlice, Action: zenRead,
					Evaluations: []AuthZENEvaluationItem{{Context: map[string]any{"a": 1}}},
				})
			},
		},
		{
			"AuthZEN.Evaluations: evaluations[2].action", noName,
			func(ctx context.Context, c *Client) (any, error) {
				return c.AuthZEN.Evaluations(ctx, AuthZENEvaluationsRequest{
					Subject: zenAlice, Resource: zenReport,
					Evaluations: []AuthZENEvaluationItem{
						{Action: zenRead},
						{Action: zenRead},
						{Action: AuthZENAction{Properties: map[string]any{}}},
					},
				})
			},
		},
		{
			"AuthZEN.SearchSubjects: resource", noType,
			func(ctx context.Context, c *Client) (any, error) {
				return c.AuthZEN.SearchSubjects(ctx, AuthZENSubjectSearchRequest{Action: zenRead})
			},
		},
		{
			"AuthZEN.SearchSubjectsAll: action", noName,
			func(ctx context.Context, c *Client) (any, error) {
				return itemsOf(c.AuthZEN.SearchSubjectsAll(ctx,
					AuthZENSubjectSearchRequest{Resource: zenReport}))
			},
		},
		{
			"AuthZEN.SearchResources: subject", noID,
			func(ctx context.Context, c *Client) (any, error) {
				return c.AuthZEN.SearchResources(ctx, AuthZENResourceSearchRequest{
					Resource: zenDocument, Action: zenRead,
				})
			},
		},
		{
			"AuthZEN.SearchResources: resource", noType,
			func(ctx context.Context, c *Client) (any, error) {
				return c.AuthZEN.SearchResources(ctx, AuthZENResourceSearchRequest{
					Subject: zenAlice, Action: zenRead,
				})
			},
		},
		{
			"AuthZEN.SearchResourcesAll: action", noName,
			func(ctx context.Context, c *Client) (any, error) {
				return itemsOf(c.AuthZEN.SearchResourcesAll(ctx, AuthZENResourceSearchRequest{
					Subject: zenAlice, Resource: zenDocument,
				}))
			},
		},
		{"AuthZEN.SearchActions: subject", noID, func(ctx context.Context, c *Client) (any, error) {
			return c.AuthZEN.SearchActions(ctx, AuthZENActionSearchRequest{Resource: zenReport})
		}},
		{
			"AuthZEN.SearchActionsAll: resource", noType,
			func(ctx context.Context, c *Client) (any, error) {
				return itemsOf(c.AuthZEN.SearchActionsAll(ctx,
					AuthZENActionSearchRequest{Subject: zenAlice}))
			},
		},
	} {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		got, err := tc.call(t.Context(), decisionClient(t, api, pdp))
		want := "permit: invalid configuration: " + tc.setting + ": " + tc.rule.Message
		if !errors.Is(err, ErrInvalidConfig) || err.Error() != want {
			t.Errorf("the call returned\n%v\nwant\n%s", err, want)
		}
		method, _, _ := strings.Cut(tc.setting, ":")
		decisionCallOf(t, method).expectNothing(t, got)
		pdp.AssertUntouched()
		api.AssertUntouched()
	}
}

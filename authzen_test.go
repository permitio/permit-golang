package permit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/testkit/concurrent"
	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
)

// The routes of the AuthZEN API, as mockpermit.Server.Handle takes them.
const (
	authzenMetadataRoute    = "GET /.well-known/authzen-configuration"
	authzenEvaluationRoute  = "POST /access/v1/evaluation"
	authzenEvaluationsRoute = "POST /access/v1/evaluations"
	authzenSubjectsRoute    = "POST /access/v1/search/subject"
	authzenResourcesRoute   = "POST /access/v1/search/resource"
	authzenActionsRoute     = "POST /access/v1/search/action"
)

// The subject, the resources and the action of the AuthZEN tests that do not test them.
var (
	zenAlice    = AuthZENSubject{Type: "user", ID: "alice"}
	zenReport   = AuthZENResource{Type: "document", ID: "2026-report"}
	zenDocument = AuthZENResource{Type: "document"}
	zenRead     = AuthZENAction{Name: "read"}
)

// zenEvaluation is the request of the AuthZEN tests that do not test it.
var zenEvaluation = AuthZENEvaluationRequest{
	Subject: zenAlice, Resource: zenReport, Action: zenRead,
}

// zenEvaluations returns a request of n evaluations of zenEvaluation's subject, the default, on
// zenReport, each with its own action.
func zenEvaluations(n int) AuthZENEvaluationsRequest {
	items := make([]AuthZENEvaluationItem, n)
	for i := range items {
		items[i] = AuthZENEvaluationItem{Resource: zenReport, Action: zenRead}
	}
	return AuthZENEvaluationsRequest{Subject: zenAlice, Evaluations: items}
}

// The searches of the AuthZEN tests that do not test them.
var (
	zenSubjectSearch = AuthZENSubjectSearchRequest{
		Subject: AuthZENSearchSubject{Type: "user"}, Resource: zenReport, Action: zenRead,
	}
	zenResourceSearch = AuthZENResourceSearchRequest{
		Subject: zenAlice, Resource: zenDocument, Action: zenRead,
	}
	zenActionSearch = AuthZENActionSearchRequest{Subject: zenAlice, Resource: zenReport}
)

// authzenItems ranges over seq, the iterator of a search of the AuthZEN API, to its end, and
// returns its items, or nil and the first error that it yields.
func authzenItems[T any](seq iter.Seq2[T, error]) ([]T, error) {
	var items []T
	for item, err := range seq {
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

// zenMetadataBody is a reply of the metadata of the AuthZEN API, of a PDP at pdp.example.com.
const zenMetadataBody = `{"policy_decision_point":"https://pdp.example.com",` +
	`"access_evaluation_endpoint":"https://pdp.example.com/access/v1/evaluation",` +
	`"access_evaluations_endpoint":"https://pdp.example.com/access/v1/evaluations",` +
	`"search_subject_endpoint":"https://pdp.example.com/access/v1/search/subject",` +
	`"search_action_endpoint":"https://pdp.example.com/access/v1/search/action",` +
	`"search_resource_endpoint":"https://pdp.example.com/access/v1/search/resource"}`

// authzenCall is a call of a method of AuthZENService.
type authzenCall struct {
	// method names the method.
	method string

	// op is the ID of the operation that the call sends.
	op string

	// route is the route of the operation, as mockpermit.Server.Handle takes it.
	route string

	// valid is a reply body in 200-299 of the route that the method reads.
	valid string

	// zero is the result that the method returns with an error.
	zero any

	// call makes the call with c, and returns its result and its error.
	call func(ctx context.Context, c *Client) (any, error)
}

// authzenCalls are a call of each method of AuthZENService.
var authzenCalls = []authzenCall{
	{
		"Metadata", opAuthZENMetadata, authzenMetadataRoute, zenMetadataBody,
		(*AuthZENMetadata)(nil),
		func(ctx context.Context, c *Client) (any, error) { return c.AuthZEN.Metadata(ctx) },
	},
	{
		"Evaluation", opAuthZENEvaluation, authzenEvaluationRoute, `{"decision":true}`,
		(*AuthZENDecision)(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return c.AuthZEN.Evaluation(ctx, zenEvaluation)
		},
	},
	{
		"Evaluations", opAuthZENEvaluations, authzenEvaluationsRoute,
		`{"evaluations":[{"decision":true}]}`, []AuthZENDecision(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return c.AuthZEN.Evaluations(ctx, zenEvaluations(1))
		},
	},
	{
		"SearchSubjects", opAuthZENSubjects, authzenSubjectsRoute, `{"results":[]}`,
		(*AuthZENPage[AuthZENSubject])(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return c.AuthZEN.SearchSubjects(ctx, zenSubjectSearch)
		},
	},
	{
		"SearchSubjectsAll", opAuthZENSubjects, authzenSubjectsRoute, `{"results":[]}`,
		[]AuthZENSubject(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return authzenItems(c.AuthZEN.SearchSubjectsAll(ctx, zenSubjectSearch))
		},
	},
	{
		"SearchResources", opAuthZENResources, authzenResourcesRoute, `{"results":[]}`,
		(*AuthZENPage[AuthZENResource])(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return c.AuthZEN.SearchResources(ctx, zenResourceSearch)
		},
	},
	{
		"SearchResourcesAll", opAuthZENResources, authzenResourcesRoute, `{"results":[]}`,
		[]AuthZENResource(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return authzenItems(c.AuthZEN.SearchResourcesAll(ctx, zenResourceSearch))
		},
	},
	{
		"SearchActions", opAuthZENActions, authzenActionsRoute, `{"results":[]}`,
		(*AuthZENPage[AuthZENAction])(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return c.AuthZEN.SearchActions(ctx, zenActionSearch)
		},
	},
	{
		"SearchActionsAll", opAuthZENActions, authzenActionsRoute, `{"results":[]}`,
		[]AuthZENAction(nil),
		func(ctx context.Context, c *Client) (any, error) {
			return authzenItems(c.AuthZEN.SearchActionsAll(ctx, zenActionSearch))
		},
	},
}

// TestAuthZENBodies checks the body that each method of AuthZENService sends, against the golden
// file of its operation and of the input: the required fields alone, every field with values of
// every JSON type, empty maps, which it leaves out rather than send {}, the defaults of a batch
// of evaluations with its options, and the page of a search. Metadata sends a GET without a
// body. Nothing reaches the API.
func TestAuthZENBodies(t *testing.T) {
	everyEvaluation := AuthZENEvaluationRequest{
		Subject: AuthZENSubject{
			Type: "user", ID: "alice",
			Properties: map[string]any{
				"email": "alice@example.com", "age": 30, "id": fixtures.TwoPow53Plus1,
			},
		},
		Resource: AuthZENResource{
			Type: "document", ID: fixtures.UUIDKey,
			Properties: map[string]any{"tenant": "tenant-a", "pages": int64(12), "draft": false},
		},
		Action: AuthZENAction{Name: "read", Properties: map[string]any{"method": "GET"}},
		Context: map[string]any{
			"now": int64(1730000000), "ratio": 0.25, "nothing": nil, "html": fixtures.HTMLSpecial,
			"nested": map[string]any{"list": []any{1, "x"}},
		},
	}
	emptyMaps := AuthZENEvaluationRequest{
		Subject:  AuthZENSubject{Type: "user", ID: "alice", Properties: map[string]any{}},
		Resource: AuthZENResource{Type: "document", Properties: map[string]any{}},
		Action:   AuthZENAction{Name: "read", Properties: map[string]any{}},
		Context:  map[string]any{},
	}
	defaults := AuthZENEvaluationsRequest{
		Subject: zenAlice,
		Context: map[string]any{"now": 1},
		Evaluations: []AuthZENEvaluationItem{
			{Resource: zenReport, Action: zenRead},
			{
				Resource: AuthZENResource{
					Type: "document", ID: "2027-plan",
					Properties: map[string]any{"tenant": "tenant-b"},
				},
				Action:  AuthZENAction{Name: "edit"},
				Context: map[string]any{"now": 2},
			},
			{
				Subject: AuthZENSubject{Type: "user", ID: "bob"}, Resource: zenReport,
				Action: zenRead,
			},
		},
		Options: map[string]any{"evaluations_semantic": AuthZENSemanticDenyOnFirstDeny},
	}
	items := AuthZENEvaluationsRequest{
		Resource: zenReport,
		Action:   zenRead,
		Evaluations: []AuthZENEvaluationItem{
			{Subject: zenAlice},
			{
				Subject: AuthZENSubject{Type: "user", ID: "bob", Properties: map[string]any{}},
				Context: map[string]any{},
			},
		},
	}
	everySubjectSearch := AuthZENSubjectSearchRequest{
		Subject: AuthZENSearchSubject{
			Type: "user", Properties: map[string]any{"department": "sales"},
		},
		Resource: AuthZENResource{
			Type: "document", ID: "2026-report", Properties: map[string]any{"tenant": "tenant-a"},
		},
		Action:  AuthZENAction{Name: "read", Properties: map[string]any{"method": "GET"}},
		Context: map[string]any{"now": int64(1730000000)},
		Page:    &AuthZENPageRequest{NextToken: "page-2", Size: 50},
	}
	everyResourceSearch := AuthZENResourceSearchRequest{
		Subject: AuthZENSubject{
			Type: "user", ID: "alice", Properties: map[string]any{"email": "alice@example.com"},
		},
		Resource: AuthZENResource{
			Type: "document", Properties: map[string]any{"tenant": "tenant-a"},
		},
		Action:  AuthZENAction{Name: "edit"},
		Context: map[string]any{"source": fixtures.HTMLSpecial},
		Page:    &AuthZENPageRequest{Size: 10},
	}
	everyActionSearch := AuthZENActionSearchRequest{
		Subject: zenAlice,
		Resource: AuthZENResource{
			Type: "document", Properties: map[string]any{"tenant": "tenant-a"},
		},
		Context: map[string]any{"now": 1},
		Page:    &AuthZENPageRequest{NextToken: "page-3"},
	}
	evaluation := func(r AuthZENEvaluationRequest) func(ctx context.Context, c *Client) error {
		return func(ctx context.Context, c *Client) error {
			_, err := c.AuthZEN.Evaluation(ctx, r)
			return err
		}
	}
	for _, tc := range []struct {
		name, route, reply, golden string
		call                       func(ctx context.Context, c *Client) error
	}{
		{
			"an evaluation of the required fields", authzenEvaluationRoute, `{"decision":true}`,
			"access_evaluation_handler.required.golden",
			evaluation(AuthZENEvaluationRequest{
				Subject: zenAlice, Resource: zenDocument, Action: zenRead,
			}),
		},
		{
			"an evaluation of every field", authzenEvaluationRoute, `{"decision":true}`,
			"access_evaluation_handler.every-field.golden", evaluation(everyEvaluation),
		},
		{
			"an evaluation with empty maps", authzenEvaluationRoute, `{"decision":true}`,
			"access_evaluation_handler.required.golden", evaluation(emptyMaps),
		},
		{
			"evaluations with defaults and options", authzenEvaluationsRoute,
			`{"evaluations":[{"decision":false}]}`, "access_evaluations_handler.defaults.golden",
			func(ctx context.Context, c *Client) error {
				_, err := c.AuthZEN.Evaluations(ctx, defaults)
				return err
			},
		},
		{
			"evaluations of their own subjects", authzenEvaluationsRoute,
			`{"evaluations":[{"decision":true},{"decision":false}]}`,
			"access_evaluations_handler.items.golden",
			func(ctx context.Context, c *Client) error {
				_, err := c.AuthZEN.Evaluations(ctx, items)
				return err
			},
		},
		{
			"a subject search of the required fields", authzenSubjectsRoute, `{"results":[]}`,
			"search_subject_handler.required.golden",
			func(ctx context.Context, c *Client) error {
				_, err := c.AuthZEN.SearchSubjects(ctx, zenSubjectSearch)
				return err
			},
		},
		{
			"a subject search of every field", authzenSubjectsRoute, `{"results":[]}`,
			"search_subject_handler.every-field.golden",
			func(ctx context.Context, c *Client) error {
				_, err := c.AuthZEN.SearchSubjects(ctx, everySubjectSearch)
				return err
			},
		},
		{
			"a resource search of the required fields", authzenResourcesRoute, `{"results":[]}`,
			"search_resource_handler.required.golden",
			func(ctx context.Context, c *Client) error {
				_, err := c.AuthZEN.SearchResources(ctx, zenResourceSearch)
				return err
			},
		},
		{
			"a resource search of every field", authzenResourcesRoute, `{"results":[]}`,
			"search_resource_handler.every-field.golden",
			func(ctx context.Context, c *Client) error {
				_, err := c.AuthZEN.SearchResources(ctx, everyResourceSearch)
				return err
			},
		},
		{
			"an action search of the required fields", authzenActionsRoute, `{"results":[]}`,
			"search_action_handler.required.golden",
			func(ctx context.Context, c *Client) error {
				_, err := c.AuthZEN.SearchActions(ctx, zenActionSearch)
				return err
			},
		},
		{
			"an action search of every field", authzenActionsRoute, `{"results":[]}`,
			"search_action_handler.every-field.golden",
			func(ctx context.Context, c *Client) error {
				_, err := c.AuthZEN.SearchActions(ctx, everyActionSearch)
				return err
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			pdp.Handle(tc.route, mockpermit.Reply{Body: tc.reply})
			if err := tc.call(t.Context(), decisionClient(t, api, pdp)); err != nil {
				t.Fatalf("the call returned %v", err)
			}
			onlyRequest(t, pdp).ExpectBytes(t, filepath.Join("testdata", "golden", tc.golden))
			api.AssertUntouched()
		})
	}
	t.Run("the metadata", func(t *testing.T) {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		pdp.Handle(authzenMetadataRoute, mockpermit.Reply{Body: authzenCalls[0].valid})
		if _, err := decisionClient(t, api, pdp).AuthZEN.Metadata(t.Context()); err != nil {
			t.Fatalf("Metadata returned %v", err)
		}
		r := onlyRequest(t, pdp)
		if r.Method != http.MethodGet || r.RawPath != "/.well-known/authzen-configuration" ||
			r.RawQuery != "" || len(r.Body) != 0 {
			t.Errorf("Metadata sent %s %s?%s with the body %q, want a GET of the route without "+
				"a query or a body", r.Method, r.RawPath, r.RawQuery, r.Body)
		}
		api.AssertUntouched()
	})
}

// TestAuthZENReplies checks what each method of AuthZENService returns for each shape of reply
// that it reads: a decision with a context of any JSON values, whose numbers keep every digit,
// or with null or no context; a decision for each evaluation of a batch; a page of a search with
// a next_token, with an empty token, a null one, an empty page, a null page or none, whose items
// may hold properties and, for a resource, a null ID; and the metadata. A field that a type does
// not have is ignored.
func TestAuthZENReplies(t *testing.T) {
	big := json.Number("9007199254740993")
	for _, tc := range []struct {
		name, route, body string
		call              func(ctx context.Context, c *Client) (any, error)
		want              any
	}{
		{
			"a decision that allows", authzenEvaluationRoute, `{"decision":true}`,
			authzenCalls[1].call, &AuthZENDecision{Decision: true},
		},
		{
			"a decision with a context", authzenEvaluationRoute,
			`{"decision":false,"context":{"reason":"no role","id":9007199254740993},"extra":1}`,
			authzenCalls[1].call,
			&AuthZENDecision{Context: map[string]any{"reason": "no role", "id": big}},
		},
		{
			"a decision with a null context", authzenEvaluationRoute,
			`{"decision":true,"context":null}`, authzenCalls[1].call,
			&AuthZENDecision{Decision: true},
		},
		{
			"the decisions of a batch", authzenEvaluationsRoute,
			`{"evaluations":[{"decision":true},{"decision":false,"context":{"why":"x"}}]}`,
			func(ctx context.Context, c *Client) (any, error) {
				return c.AuthZEN.Evaluations(ctx, zenEvaluations(2))
			},
			[]AuthZENDecision{{Decision: true}, {Context: map[string]any{"why": "x"}}},
		},
		{
			"subjects with a next token", authzenSubjectsRoute,
			`{"results":[{"type":"user","id":"alice"},{"type":"user","id":"bob",` +
				`"properties":{"email":"bob@example.com"}}],"page":{"next_token":"t2"},` +
				`"context":{"n":1}}`,
			authzenCalls[3].call,
			&AuthZENPage[AuthZENSubject]{
				Results: []AuthZENSubject{
					zenAlice,
					{
						Type: "user", ID: "bob",
						Properties: map[string]any{"email": "bob@example.com"},
					},
				},
				NextToken: "t2",
				Context:   map[string]any{"n": json.Number("1")},
			},
		},
		{
			"subjects of an empty page", authzenSubjectsRoute, `{"results":[],"page":{}}`,
			authzenCalls[3].call, &AuthZENPage[AuthZENSubject]{Results: []AuthZENSubject{}},
		},
		{
			"resources with an ID of null", authzenResourcesRoute,
			`{"results":[{"type":"document","id":"2026-report","properties":{"pages":12}},` +
				`{"type":"document","id":null},{"type":"folder"}],"page":null,"context":null}`,
			authzenCalls[5].call,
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
			"resources with a null next token", authzenResourcesRoute,
			`{"results":[],"page":{"next_token":null}}`, authzenCalls[5].call,
			&AuthZENPage[AuthZENResource]{Results: []AuthZENResource{}},
		},
		{
			"actions with an empty next token", authzenActionsRoute,
			`{"results":[{"name":"read"},{"name":"edit","properties":null}],` +
				`"page":{"next_token":""}}`,
			authzenCalls[7].call,
			&AuthZENPage[AuthZENAction]{Results: []AuthZENAction{zenRead, {Name: "edit"}}},
		},
		{
			"actions without a page", authzenActionsRoute,
			`{"results":[{"name":"read","properties":{"method":"GET"}}]}`, authzenCalls[7].call,
			&AuthZENPage[AuthZENAction]{Results: []AuthZENAction{
				{Name: "read", Properties: map[string]any{"method": "GET"}},
			}},
		},
		{
			"the metadata", authzenMetadataRoute,
			replyFixtureOf(t, "authzen_metadata_handler.200.json"), authzenCalls[0].call,
			&AuthZENMetadata{
				PolicyDecisionPoint:       "http://localhost:7766",
				AccessEvaluationEndpoint:  "http://localhost:7766/access/v1/evaluation",
				AccessEvaluationsEndpoint: "http://localhost:7766/access/v1/evaluations",
				SearchSubjectEndpoint:     "http://localhost:7766/access/v1/search/subject",
				SearchActionEndpoint:      "http://localhost:7766/access/v1/search/action",
				SearchResourceEndpoint:    "http://localhost:7766/access/v1/search/resource",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			pdp.Handle(tc.route, mockpermit.Reply{Body: tc.body})
			got, err := tc.call(t.Context(), decisionClient(t, api, pdp))
			if err != nil {
				t.Fatalf("the call returned %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("the call returned a result that differs (-want +got):\n%s", diff)
			}
			api.AssertUntouched()
		})
	}
}

// TestAuthZENEvaluationsCount checks the number of decisions that Evaluations reads for a batch
// of three, by the value of the last decision of the reply: three, whatever its decisions,
// without options, with the semantic execute_all or with a semantic that is not a string; and
// with deny_on_first_deny or permit_on_first_permit, an AuthZENSemantic or a string, one or two
// too when the last decision is the one that stops the batch, false or true, as a PDP may stop
// at it. Any other reply is an *Error that matches ErrMalformedDecision.
func TestAuthZENEvaluationsCount(t *testing.T) {
	decisions := func(n int, last bool) string {
		items := slices.Repeat([]string{`{"decision":` + strconv.FormatBool(!last) + `}`}, n)
		if n > 0 {
			items[n-1] = `{"decision":` + strconv.FormatBool(last) + `}`
		}
		return `{"evaluations":[` + strings.Join(items, ",") + `]}`
	}
	key := canary.Key("count")
	for _, tc := range []struct {
		semantic any
		// whenFalse and whenTrue are the numbers of decisions of a valid reply whose last
		// decision is false and true.
		whenFalse, whenTrue []int
	}{
		{nil, []int{3}, []int{3}},
		{AuthZENSemanticExecuteAll, []int{3}, []int{3}},
		{1, []int{3}, []int{3}},
		{AuthZENSemanticDenyOnFirstDeny, []int{1, 2, 3}, []int{3}},
		{"deny_on_first_deny", []int{1, 2, 3}, []int{3}},
		{AuthZENSemanticPermitOnFirstPermit, []int{3}, []int{1, 2, 3}},
		{"permit_on_first_permit", []int{3}, []int{1, 2, 3}},
	} {
		for n := range 5 {
			for _, last := range []bool{false, true} {
				api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
				body := decisions(n, last)
				pdp.Handle(authzenEvaluationsRoute, mockpermit.Reply{Body: body})
				r := zenEvaluations(3)
				if tc.semantic != nil {
					r.Options = map[string]any{"evaluations_semantic": tc.semantic}
				}
				got, err := decisionClient(t, api, pdp).AuthZEN.Evaluations(t.Context(), r)
				valid := tc.whenFalse
				if last {
					valid = tc.whenTrue
				}
				switch {
				case slices.Contains(valid, n):
					if err != nil || len(got) != n || got[n-1].Decision != last {
						t.Errorf("%v: the reply %s gave %v, %v; want its %d decisions", tc.semantic,
							body, got, err, n)
					}
				default:
					expectMalformed(t, err, opAuthZENEvaluations, body, key)
					if got != nil {
						t.Errorf("%v: the reply %s gave %v with the error", tc.semantic, body, got)
					}
				}
			}
		}
	}
}

// TestMalformedAuthZENReplies checks that each method of AuthZENService but Metadata returns an
// *Error that matches ErrMalformedDecision, never a result, for each reply in 200-299 that is not
// of the shape it reads: a decision that is not a JSON object with one key decision, spelled so,
// whose value is true or false, and a context that is a JSON object or null; a batch whose
// evaluations is not a list of such decisions; and a page of a search whose results is not a
// list of JSON objects that hold the fields of an item as strings, or whose page or context is
// not a JSON object or null. A key that differs in case or is there twice is malformed too. The
// Error holds nothing of the body.
func TestMalformedAuthZENReplies(t *testing.T) {
	key := canary.Key("authzen")
	common := []string{
		``, `null`, `[]`, `true`, `"x"`, `{`, `{} {}`, `<html>` + key + `</html>`,
	}
	decisions := []string{
		`{}`, `{"decision":null}`, `{"decision":"true"}`, `{"decision":1}`, `{"Decision":true}`,
		`{"decision":true,"decision":false}`, `{"decision":true,"DECISION":true}`,
		`{"decision":true,"context":[]}`, `{"decision":true,"context":"` + key + `"}`,
	}
	batches := []string{
		`{}`, `{"evaluations":null}`, `{"evaluations":{}}`, `{"evaluations":[]}`,
		`{"evaluations":[{"decision":true}]}`,
		`{"evaluations":[{"decision":true},{"decision":true},{"decision":true}]}`,
		`{"evaluations":[{"decision":true},{"decision":null}]}`,
		`{"evaluations":[{"decision":true},true]}`,
		`{"Evaluations":[{"decision":true},{"decision":true}]}`,
		`{"evaluations":[{"decision":true},{"decision":false,"context":7}]}`,
		`{"evaluations":[{"decision":true},{"Decision":false}]}`,
	}
	pages := []string{
		`{}`, `{"results":null}`, `{"results":{}}`, `{"results":[1]}`, `{"results":[null]}`,
		`{"Results":[]}`, `{"results":[],"results":[]}`, `{"results":[],"page":[]}`,
		`{"results":[],"page":{"next_token":7}}`, `{"results":[],"page":"` + key + `"}`,
		`{"results":[],"context":[]}`,
	}
	batch := authzenCall{
		method: "Evaluations", op: opAuthZENEvaluations, route: authzenEvaluationsRoute,
		zero: []AuthZENDecision(nil),
		call: func(ctx context.Context, c *Client) (any, error) {
			return c.AuthZEN.Evaluations(ctx, zenEvaluations(2))
		},
	}
	subjects := append(slices.Clone(pages), `{"results":[{"type":"user"}]}`,
		`{"results":[{"id":"alice"}]}`, `{"results":[{"type":"user","id":7}]}`,
		`{"results":[{"type":"user","id":null}]}`,
		`{"results":[{"type":"user","id":"a","ID":"b"}]}`)
	resources := append(slices.Clone(pages), `{"results":[{"id":"a"}]}`,
		`{"results":[{"type":null}]}`, `{"results":[{"type":"document","id":7}]}`,
		`{"results":[{"type":"document","properties":[]}]}`)
	actions := append(slices.Clone(pages), `{"results":[{}]}`, `{"results":[{"name":null}]}`,
		`{"results":[{"Name":"read"}]}`, `{"results":[{"name":"read","name":"edit"}]}`)
	for _, tc := range []struct {
		call   authzenCall
		bodies []string
	}{
		{authzenCalls[1], append(slices.Clone(common), decisions...)},
		{batch, append(slices.Clone(common), batches...)},
		{authzenCalls[3], append(slices.Clone(common), subjects...)},
		{authzenCalls[4], []string{`{"results":[{"type":"user"}]}`, `<html>` + key + `</html>`}},
		{authzenCalls[5], append(slices.Clone(common), resources...)},
		{authzenCalls[6], []string{`{"results":[{"id":"a"}]}`, `null`}},
		{authzenCalls[7], append(slices.Clone(common), actions...)},
		{authzenCalls[8], []string{`{"results":[{"name":1}]}`, `[]`}},
	} {
		for _, body := range tc.bodies {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			pdp.Handle(tc.call.route, mockpermit.Reply{Body: body})
			got, err := tc.call.call(t.Context(), decisionClient(t, api, pdp))
			expectMalformed(t, err, tc.call.op, body, key)
			if diff := cmp.Diff(tc.call.zero, got); diff != "" {
				t.Errorf("%s returned a result with the error of the reply %q (-want +got):\n%s",
					tc.call.method, body, diff)
			}
		}
	}
}

// TestMalformedAuthZENItem checks that the error of a reply with a malformed decision or result
// names it by its position from 1, that of a batch the number of decisions of the reply and of
// the evaluations, and that of a short batch whose last decision does not stop it those numbers
// and the semantic of the batch.
func TestMalformedAuthZENItem(t *testing.T) {
	for _, tc := range []struct {
		call       authzenCall
		body, want string
	}{
		{
			authzenCall{
				op: opAuthZENEvaluations, route: authzenEvaluationsRoute,
				call: func(ctx context.Context, c *Client) (any, error) {
					return c.AuthZEN.Evaluations(ctx, zenEvaluations(3))
				},
			},
			`{"evaluations":[{"decision":true},{"decision":false},{"decision":1}]}`,
			"decision 3 of the reply",
		},
		{
			authzenCall{
				op: opAuthZENEvaluations, route: authzenEvaluationsRoute,
				call: func(ctx context.Context, c *Client) (any, error) {
					return c.AuthZEN.Evaluations(ctx, zenEvaluations(3))
				},
			},
			`{"evaluations":[{"decision":true},{"decision":false}]}`,
			"the number of decisions in the reply, 2, is not that of the evaluations, 3",
		},
		{
			authzenCall{
				op: opAuthZENEvaluations, route: authzenEvaluationsRoute,
				call: func(ctx context.Context, c *Client) (any, error) {
					r := zenEvaluations(3)
					r.Options = map[string]any{"evaluations_semantic": "deny_on_first_deny"}
					return c.AuthZEN.Evaluations(ctx, r)
				},
			},
			`{"evaluations":[{"decision":true},{"decision":true}]}`,
			"the number of decisions in the reply, 2, is less than that of the evaluations, 3, " +
				"and its last decision is not the one that stops a batch of deny_on_first_deny",
		},
		{
			authzenCall{
				op: opAuthZENEvaluations, route: authzenEvaluationsRoute,
				call: func(ctx context.Context, c *Client) (any, error) {
					r := zenEvaluations(3)
					r.Options = map[string]any{
						"evaluations_semantic": AuthZENSemanticPermitOnFirstPermit,
					}
					return c.AuthZEN.Evaluations(ctx, r)
				},
			},
			`{"evaluations":[{"decision":false}]}`,
			"the number of decisions in the reply, 1, is less than that of the evaluations, 3, " +
				"and its last decision is not the one that stops a batch of permit_on_first_permit",
		},
		{
			authzenCalls[3], `{"results":[{"type":"user","id":"a"},{"type":"user","id":"b"},` +
				`{"type":"user"}]}`,
			"result 3 of the reply",
		},
	} {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		pdp.Handle(tc.call.route, mockpermit.Reply{Body: tc.body})
		_, err := tc.call.call(t.Context(), decisionClient(t, api, pdp))
		if !errors.Is(err, ErrMalformedDecision) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("the reply %s gave %v, want an error that matches ErrMalformedDecision "+
				"and says %q", tc.body, err, tc.want)
		}
	}
}

// TestMalformedAuthZENMetadata checks that Metadata returns an *Error with the status of the
// reply that names the JSON object it reads, and holds nothing of the body, for a reply in
// 200-299 that is not a JSON object of the metadata.
func TestMalformedAuthZENMetadata(t *testing.T) {
	key := canary.Key("metadata")
	for _, body := range []string{
		``, `null`, `[]`, `"` + key + `"`, `{"policy_decision_point":7}`, `{} {}`,
	} {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		pdp.Handle(authzenMetadataRoute, mockpermit.Reply{Body: body})
		got, err := decisionClient(t, api, pdp).AuthZEN.Metadata(t.Context())
		e := mustError(t, err)
		if got != nil || e.StatusCode != http.StatusOK || e.Op != opAuthZENMetadata ||
			e.Err == nil || e.Body != nil || errors.Is(err, ErrMalformedDecision) ||
			strings.Contains(err.Error(), key) {
			t.Errorf("the reply %q gave %v, %v; want only a *Error with status 200 that names "+
				"the JSON object and holds nothing of the body", body, got, err)
		}
	}
}

// TestAuthZENErrorReplies checks that a reply with an error status is an *Error of the call, with
// the status and the text body of the reply, for each method of AuthZENService: one that ends
// the call, such as 400, 401 or 403, which have the hint about the API key of the PDP, or 422, and
// a 500 or a 429 after the retries. The AuthZEN API answers an error with a text body, so the
// Error has no Detail. Nothing reaches the API.
func TestAuthZENErrorReplies(t *testing.T) {
	text := http.Header{"Content-Type": {"text/plain; charset=utf-8"}, "Retry-After": {"0"}}
	for _, tc := range []struct {
		status int
		body   string
		hint   string
	}{
		{status: http.StatusBadRequest, body: "No evaluations provided"},
		{status: http.StatusUnauthorized, body: "Authentication required", hint: hintPDPKey},
		{status: http.StatusForbidden, body: "Access denied", hint: hintPDPKey},
		{
			status: http.StatusUnprocessableEntity,
			body:   "Failed to deserialize the JSON body: missing field `subject`",
		},
		{status: http.StatusTooManyRequests, body: "Too Many Requests"},
		{status: http.StatusInternalServerError, body: "Internal error"},
	} {
		retried := tc.status == http.StatusTooManyRequests ||
			tc.status == http.StatusInternalServerError
		for _, ac := range authzenCalls {
			t.Run(ac.method+"/"+http.StatusText(tc.status), func(t *testing.T) {
				api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
				reply := mockpermit.Reply{Status: tc.status, Body: tc.body, Header: text}
				replies := []mockpermit.Reply{reply}
				if retried {
					replies = append(replies, reply)
				}
				pdp.Handle(ac.route, replies...)
				c := decisionClient(t, api, pdp, WithRetry(RetryPolicy{MaxRetries: 1}))
				got, err := ac.call(t.Context(), c)
				method, route, _ := strings.Cut(ac.route, " ")
				want := &Error{
					Op: ac.op, Method: method, Route: route, StatusCode: tc.status,
					Hint: tc.hint, Body: []byte(tc.body),
				}
				if diff := cmp.Diff(want, err); diff != "" {
					t.Errorf("%s returned an error that differs (-want +got):\n%s", ac.method,
						diff)
				}
				if diff := cmp.Diff(ac.zero, got); diff != "" {
					t.Errorf("%s returned a result with its error (-want +got):\n%s", ac.method,
						diff)
				}
				if n := len(pdp.Requests()); n != len(replies) {
					t.Errorf("%s sent %d requests for status %d, want %d", ac.method, n,
						tc.status, len(replies))
				}
				api.AssertUntouched()
			})
		}
	}
}

// TestAuthZENOfBothPDPs checks that the PDP container and the cloud PDP both serve each route of
// the AuthZEN API: each method returns the result of the reply of each, and sends one request.
func TestAuthZENOfBothPDPs(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind mockpermit.PDPKind
	}{{"container", mockpermit.Container}, {"cloud", mockpermit.Cloud}} {
		for _, ac := range authzenCalls {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t, tc.kind)
			pdp.Handle(ac.route, mockpermit.Reply{Body: ac.valid})
			if _, err := ac.call(t.Context(), decisionClient(t, api, pdp)); err != nil {
				t.Errorf("%s of the %s PDP returned %v", ac.method, tc.name, err)
			}
			if n := len(pdp.Requests()); n != 1 {
				t.Errorf("%s sent %d requests to the %s PDP, want 1", ac.method, n, tc.name)
			}
			api.AssertUntouched()
		}
	}
}

// TestInvalidAuthZENCalls checks that a call of AuthZENService whose request cannot be decided
// returns an error that matches ErrInvalidConfig, names the method and the field, and sends no
// request: a subject without an ID, a resource without a type and an action without a name, of a
// request or, in a batch, of an evaluation after its defaults, and a batch without evaluations.
// An iterator yields the error once.
func TestInvalidAuthZENCalls(t *testing.T) {
	const config = "permit: invalid configuration: "
	const (
		noID = "the subject ID is empty; give the key of the user, such as alice, as the PDP " +
			"decides for the user whose key is the ID"
		noType = "the resource type is empty; give the key of the resource type, such as " +
			"document, as the PDP rejects a request without one"
		noName = "the action name is empty; give the key of the action, such as read, as the " +
			"PDP decides on the action of that key"
		noItems = "the list of evaluations is empty; give at least one, as the PDP rejects a " +
			"request without one"
	)
	evaluation := func(r AuthZENEvaluationRequest) func(ctx context.Context, c *Client) error {
		return func(ctx context.Context, c *Client) error {
			_, err := c.AuthZEN.Evaluation(ctx, r)
			return err
		}
	}
	evaluations := func(r AuthZENEvaluationsRequest) func(ctx context.Context, c *Client) error {
		return func(ctx context.Context, c *Client) error {
			_, err := c.AuthZEN.Evaluations(ctx, r)
			return err
		}
	}
	unnamed := AuthZENSubject{Type: "user", Properties: map[string]any{"email": "a@example.com"}}
	for _, tc := range []struct {
		want string
		call func(ctx context.Context, c *Client) error
	}{
		{"AuthZEN.Evaluation: subject: " + noID, evaluation(AuthZENEvaluationRequest{
			Subject: unnamed, Resource: zenReport, Action: zenRead,
		})},
		{"AuthZEN.Evaluation: resource: " + noType, evaluation(AuthZENEvaluationRequest{
			Subject: zenAlice, Resource: AuthZENResource{ID: "2026-report"}, Action: zenRead,
		})},
		{"AuthZEN.Evaluation: action: " + noName, evaluation(AuthZENEvaluationRequest{
			Subject: zenAlice, Resource: zenReport,
		})},
		{"AuthZEN.Evaluations: evaluations: " + noItems, evaluations(AuthZENEvaluationsRequest{
			Subject: zenAlice, Resource: zenReport, Action: zenRead,
		})},
		{
			"AuthZEN.Evaluations: evaluations[1].subject: " + noID,
			evaluations(AuthZENEvaluationsRequest{
				Resource: zenReport, Action: zenRead,
				Evaluations: []AuthZENEvaluationItem{{Subject: zenAlice}, {}},
			}),
		},
		{
			"AuthZEN.Evaluations: evaluations[0].subject: " + noID,
			evaluations(AuthZENEvaluationsRequest{
				Subject: zenAlice, Resource: zenReport, Action: zenRead,
				Evaluations: []AuthZENEvaluationItem{{Subject: unnamed}},
			}),
		},
		{
			"AuthZEN.Evaluations: evaluations[0].resource: " + noType,
			evaluations(AuthZENEvaluationsRequest{
				Subject: zenAlice, Action: zenRead,
				Evaluations: []AuthZENEvaluationItem{{Context: map[string]any{"a": 1}}},
			}),
		},
		{
			"AuthZEN.Evaluations: evaluations[2].action: " + noName,
			evaluations(AuthZENEvaluationsRequest{
				Subject: zenAlice, Resource: zenReport,
				Evaluations: []AuthZENEvaluationItem{
					{Action: zenRead},
					{Action: zenRead},
					{Action: AuthZENAction{Properties: map[string]any{}}},
				},
			}),
		},
		{"AuthZEN.SearchSubjects: resource: " + noType, func(ctx context.Context, c *Client) error {
			_, err := c.AuthZEN.SearchSubjects(ctx, AuthZENSubjectSearchRequest{Action: zenRead})
			return err
		}},
		{"AuthZEN.SearchSubjects: action: " + noName, func(ctx context.Context, c *Client) error {
			_, err := c.AuthZEN.SearchSubjects(ctx, AuthZENSubjectSearchRequest{
				Resource: zenReport,
			})
			return err
		}},
		{
			"AuthZEN.SearchSubjectsAll: resource: " + noType,
			func(ctx context.Context, c *Client) error {
				_, err := authzenItems(c.AuthZEN.SearchSubjectsAll(ctx,
					AuthZENSubjectSearchRequest{Action: zenRead}))
				return err
			},
		},
		{"AuthZEN.SearchResources: subject: " + noID, func(ctx context.Context, c *Client) error {
			_, err := c.AuthZEN.SearchResources(ctx, AuthZENResourceSearchRequest{
				Resource: zenDocument, Action: zenRead,
			})
			return err
		}},
		{
			"AuthZEN.SearchResources: resource: " + noType,
			func(ctx context.Context, c *Client) error {
				_, err := c.AuthZEN.SearchResources(ctx, AuthZENResourceSearchRequest{
					Subject: zenAlice, Action: zenRead,
				})
				return err
			},
		},
		{"AuthZEN.SearchResources: action: " + noName, func(ctx context.Context, c *Client) error {
			_, err := c.AuthZEN.SearchResources(ctx, AuthZENResourceSearchRequest{
				Subject: zenAlice, Resource: zenDocument,
			})
			return err
		}},
		{
			"AuthZEN.SearchResourcesAll: subject: " + noID,
			func(ctx context.Context, c *Client) error {
				_, err := authzenItems(c.AuthZEN.SearchResourcesAll(ctx,
					AuthZENResourceSearchRequest{Resource: zenDocument, Action: zenRead}))
				return err
			},
		},
		{"AuthZEN.SearchActions: subject: " + noID, func(ctx context.Context, c *Client) error {
			_, err := c.AuthZEN.SearchActions(ctx, AuthZENActionSearchRequest{Resource: zenReport})
			return err
		}},
		{"AuthZEN.SearchActions: resource: " + noType, func(ctx context.Context, c *Client) error {
			_, err := c.AuthZEN.SearchActions(ctx, AuthZENActionSearchRequest{Subject: zenAlice})
			return err
		}},
		{
			"AuthZEN.SearchActionsAll: resource: " + noType,
			func(ctx context.Context, c *Client) error {
				_, err := authzenItems(c.AuthZEN.SearchActionsAll(ctx,
					AuthZENActionSearchRequest{Subject: zenAlice}))
				return err
			},
		},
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

// TestAuthZENSearchAllFollowsTheToken checks that the iterator of a search reads each page that
// the next_token of the page before it names, from the page of the request: it yields the items of
// every page, in order, sends each token in the page of the next request with the size of the
// request, and stops after a page without a next_token or with an empty one. A loop that stops
// early asks for no other page, and each loop reads the pages again.
func TestAuthZENSearchAllFollowsTheToken(t *testing.T) {
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	pages := []mockpermit.Reply{
		{Body: `{"results":[{"name":"read"},{"name":"edit"}],"page":{"next_token":"t2"}}`},
		{Body: `{"results":[],"page":{"next_token":"t3"}}`},
		{Body: `{"results":[{"name":"share"}],"page":{"next_token":""}}`},
	}
	pdp.Handle(authzenActionsRoute, append(append(slices.Clone(pages), pages...),
		pages[0])...)
	c := decisionClient(t, api, pdp)
	search := zenActionSearch
	search.Page = &AuthZENPageRequest{NextToken: "t1", Size: 2}
	want := []AuthZENAction{zenRead, {Name: "edit"}, {Name: "share"}}
	for loop := range 2 {
		got, errs := collect(t, c.AuthZEN.SearchActionsAll(t.Context(), search))
		if diff := cmp.Diff(want, got); diff != "" || errs != nil {
			t.Errorf("loop %d yielded %v, and items that differ (-want +got):\n%s", loop, errs,
				diff)
		}
	}
	for item, err := range c.AuthZEN.SearchActionsAll(t.Context(), search) {
		if err != nil || item.Name != "read" {
			t.Errorf("the loop that stops early got %v, %v; want read", item, err)
		}
		break
	}
	requests := pdp.Requests()
	if len(requests) != 7 {
		t.Fatalf("the PDP got %d requests, want 7", len(requests))
	}
	const body = `{"subject":{"type":"user","id":"alice"},` +
		`"resource":{"type":"document","id":"2026-report"},"page":{"next_token":"%s","size":2}}`
	for i, token := range []string{"t1", "t2", "t3", "t1", "t2", "t3", "t1"} {
		requests[i].ExpectJSON(t, strings.Replace(body, "%s", token, 1))
	}
	api.AssertUntouched()
}

// TestAuthZENSearchAllStops checks how the iterator of a search ends: after the items of a page,
// with an *Error that matches ErrMalformedDecision when the next_token of the page is one that
// the loop sent already, as a PDP whose pages repeat would keep it reading; and with the error of
// a page that fails, once, after the items of the pages before it.
func TestAuthZENSearchAllStops(t *testing.T) {
	key := canary.Key("pages")
	for _, tc := range []struct {
		name    string
		replies []mockpermit.Reply
		want    []string
		check   func(t *testing.T, err error)
	}{
		{
			name: "a token of an earlier page",
			replies: []mockpermit.Reply{
				{Body: `{"results":[{"type":"user","id":"alice"}],"page":{"next_token":"t2"}}`},
				{Body: `{"results":[{"type":"user","id":"bob"}],"page":{"next_token":"t1"}}`},
			},
			want: []string{"alice", "bob"},
			check: func(t *testing.T, err error) {
				t.Helper()
				expectMalformed(t, err, opAuthZENSubjects, "", key)
			},
		},
		{
			name: "the token of the page itself",
			replies: []mockpermit.Reply{
				{Body: `{"results":[{"type":"user","id":"alice"}],"page":{"next_token":"t2"}}`},
				{Body: `{"results":[],"page":{"next_token":"t2"}}`},
			},
			want: []string{"alice"},
			check: func(t *testing.T, err error) {
				t.Helper()
				expectMalformed(t, err, opAuthZENSubjects, "", key)
			},
		},
		{
			name: "a page that fails",
			replies: []mockpermit.Reply{
				{Body: `{"results":[{"type":"user","id":"alice"}],"page":{"next_token":"t2"}}`},
				{Status: http.StatusForbidden, Body: "Access denied"},
			},
			want: []string{"alice"},
			check: func(t *testing.T, err error) {
				t.Helper()
				if e := mustError(t, err); e.StatusCode != http.StatusForbidden {
					t.Errorf("the iterator yielded %v, want the 403 of the second page", err)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			pdp.Handle(authzenSubjectsRoute, tc.replies...)
			search := zenSubjectSearch
			search.Page = &AuthZENPageRequest{NextToken: "t1"}
			got, errs := collect(t, decisionClient(t, api, pdp).AuthZEN.SearchSubjectsAll(
				t.Context(), search))
			var ids []string
			for _, subject := range got {
				ids = append(ids, subject.ID)
			}
			if diff := cmp.Diff(tc.want, ids); diff != "" || len(errs) != 1 {
				t.Fatalf("the iterator yielded the errors %v, and subjects that differ "+
					"(-want +got):\n%s", errs, diff)
			}
			tc.check(t, errs[0])
			if n := len(pdp.Requests()); n != len(tc.replies) {
				t.Errorf("the PDP got %d requests, want %d", n, len(tc.replies))
			}
			api.AssertUntouched()
		})
	}
}

// TestAuthZENSearchAllIsSafeForConcurrentUse ranges one iterator of each search from 8
// goroutines at once, under -race, against a PDP that answers each request by the next_token of
// its page, and checks that each loop yields the result of each of the 3 pages, in order: each
// loop sends the next_token of the page that it read last, whatever the other loops send.
func TestAuthZENSearchAllIsSafeForConcurrentUse(t *testing.T) {
	pages := map[string]struct{ key, next string }{
		"": {"p1", "t2"}, "t2": {"p2", "t3"}, "t3": {"p3", ""},
	}
	ctx := t.Context()
	for _, tc := range []struct {
		method string
		route  string
		result string
		loop   func(c *Client) func() ([]string, error)
	}{
		{
			method: "SearchSubjectsAll", route: authzenSubjectsRoute,
			result: `{"type":"user","id":"%s"}`,
			loop: func(c *Client) func() ([]string, error) {
				return searchKeys(c.AuthZEN.SearchSubjectsAll(ctx, zenSubjectSearch),
					func(s AuthZENSubject) string { return s.ID })
			},
		},
		{
			method: "SearchResourcesAll", route: authzenResourcesRoute,
			result: `{"type":"document","id":"%s"}`,
			loop: func(c *Client) func() ([]string, error) {
				return searchKeys(c.AuthZEN.SearchResourcesAll(ctx, zenResourceSearch),
					func(r AuthZENResource) string { return r.ID })
			},
		},
		{
			method: "SearchActionsAll", route: authzenActionsRoute, result: `{"name":"%s"}`,
			loop: func(c *Client) func() ([]string, error) {
				return searchKeys(c.AuthZEN.SearchActionsAll(ctx, zenActionSearch),
					func(a AuthZENAction) string { return a.Name })
			},
		},
	} {
		t.Run(tc.method, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,
				r *http.Request,
			) {
				var body struct {
					Page AuthZENPageRequest `json:"page"`
				}
				err := json.NewDecoder(r.Body).Decode(&body)
				page, ok := pages[body.Page.NextToken]
				route := r.Method + " " + r.URL.Path
				if err != nil || route != tc.route || !ok {
					t.Errorf("the PDP got the request %s with the page %+v: %v", route,
						body.Page, err)
					http.Error(w, "no such page", http.StatusBadRequest)
					return
				}
				_, _ = fmt.Fprintf(w, `{"results":[`+tc.result+`],"page":{"next_token":"%s"}}`,
					page.key, page.next)
			}))
			t.Cleanup(srv.Close)
			loop := tc.loop(urlClient(t, mockpermit.APIKey, srv.URL))
			err := concurrent.Run(t, 8, 30*time.Second, func(_ context.Context, i int) error {
				got, err := loop()
				if err != nil {
					return fmt.Errorf("loop %d yielded %v, then the error %w", i, got, err)
				}
				if want := []string{"p1", "p2", "p3"}; !slices.Equal(got, want) {
					return fmt.Errorf("loop %d yielded %v, want %v", i, got, want)
				}
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
}

// searchKeys returns a loop over seq, the iterator of a search of the AuthZEN API, to its end,
// that returns the key of each item, or the keys before the first error and the error.
func searchKeys[T any](seq iter.Seq2[T, error], key func(T) string) func() ([]string, error) {
	return func() ([]string, error) {
		var keys []string
		for item, err := range seq {
			if err != nil {
				return keys, err
			}
			keys = append(keys, key(item))
		}
		return keys, nil
	}
}

// TestAuthZENAfterClose checks that each method of AuthZENService returns ErrClosed after Close,
// and sends no request.
func TestAuthZENAfterClose(t *testing.T) {
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	c := decisionClient(t, api, pdp)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	for _, ac := range authzenCalls {
		if _, err := ac.call(t.Context(), c); !errors.Is(err, ErrClosed) {
			t.Errorf("%s after Close returned %v, want ErrClosed", ac.method, err)
		}
	}
	pdp.AssertUntouched()
	api.AssertUntouched()
}

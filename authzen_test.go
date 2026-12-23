package permit

import (
	"context"
	"encoding/json"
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

// TestAuthZENBodies checks the body that each method of AuthZENService sends, against the golden
// file of its operation and of the input: the required fields alone, every field with values of
// every JSON type, empty maps, which it leaves out rather than send {}, the defaults of a batch
// of evaluations with its options, and the page of a search. Nothing reaches
// the API.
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
	// The request leaves out the empty maps of the batch and of its second evaluation.
	items := AuthZENEvaluationsRequest{
		Subject:  AuthZENSubject{Properties: map[string]any{}},
		Resource: zenReport,
		Action:   zenRead,
		Context:  map[string]any{},
		Options:  map[string]any{},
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
	emptySubjectSearch := zenSubjectSearch
	emptySubjectSearch.Subject.Properties = map[string]any{}
	emptySubjectSearch.Resource.Properties = map[string]any{}
	emptySubjectSearch.Action.Properties = map[string]any{}
	emptySubjectSearch.Context = map[string]any{}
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
	emptyResourceSearch := zenResourceSearch
	emptyResourceSearch.Subject.Properties = map[string]any{}
	emptyResourceSearch.Resource.Properties = map[string]any{}
	emptyResourceSearch.Action.Properties = map[string]any{}
	emptyResourceSearch.Context = map[string]any{}
	emptyActionSearch := zenActionSearch
	emptyActionSearch.Subject.Properties = map[string]any{}
	emptyActionSearch.Resource.Properties = map[string]any{}
	emptyActionSearch.Context = map[string]any{}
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
			"a subject search with empty maps", authzenSubjectsRoute, `{"results":[]}`,
			"search_subject_handler.required.golden",
			func(ctx context.Context, c *Client) error {
				_, err := c.AuthZEN.SearchSubjects(ctx, emptySubjectSearch)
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
			"a resource search with empty maps", authzenResourcesRoute, `{"results":[]}`,
			"search_resource_handler.required.golden",
			func(ctx context.Context, c *Client) error {
				_, err := c.AuthZEN.SearchResources(ctx, emptyResourceSearch)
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
		{
			"an action search with empty maps", authzenActionsRoute, `{"results":[]}`,
			"search_action_handler.required.golden",
			func(ctx context.Context, c *Client) error {
				_, err := c.AuthZEN.SearchActions(ctx, emptyActionSearch)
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
}

// TestAuthZENEvaluationsCount checks the number of decisions that Evaluations reads for a batch
// of three, by the value of the last decision of the reply: three, whatever its decisions,
// without options, with the semantic execute_all or with a semantic that is not a string; and
// with deny_on_first_deny or permit_on_first_permit, an AuthZENSemantic or a string, one or two
// too when the last decision is the one that stops the batch, false or true, as a PDP may stop
// at it. Any other reply is an *Error that matches ErrMalformedDecision and says what is wrong
// with the number.
func TestAuthZENEvaluationsCount(t *testing.T) {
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
		{"deny_on_first_deny", []int{1, 2, 3}, []int{3}},
		{AuthZENSemanticPermitOnFirstPermit, []int{3}, []int{1, 2, 3}},
	} {
		for n := range 5 {
			for _, last := range []bool{false, true} {
				items := slices.Repeat(
					[]string{`{"decision":` + strconv.FormatBool(!last) + `}`},
					n,
				)
				if n > 0 {
					items[n-1] = `{"decision":` + strconv.FormatBool(last) + `}`
				}
				body := `{"evaluations":[` + strings.Join(items, ",") + `]}`
				c := decisionCallOf(
					t,
					"AuthZEN.Evaluations",
				).client(t, mockpermit.Reply{Body: body})
				r := zenEvaluations(3)
				if tc.semantic != nil {
					r.Options = map[string]any{"evaluations_semantic": tc.semantic}
				}
				got, err := c.AuthZEN.Evaluations(t.Context(), r)
				valid := tc.whenFalse
				if last {
					valid = tc.whenTrue
				}
				if slices.Contains(valid, n) {
					if err != nil || len(got) != n || got[n-1].Decision != last {
						t.Errorf("%v: the reply %s gave %v, %v; want its %d decisions", tc.semantic,
							body, got, err, n)
					}
					continue
				}
				expectMalformed(t, err, opAuthZENEvaluations, body, key)
				want := fmt.Sprintf("the number of decisions in the reply, %d, is not that of "+
					"the evaluations, 3", n)
				if stops := len(valid) == 1 && len(tc.whenFalse)+len(tc.whenTrue) > 2; stops &&
					(n == 1 || n == 2) {
					want = fmt.Sprintf("the number of decisions in the reply, %d, is less than "+
						"that of the evaluations, 3, and its last decision is not the one that "+
						"stops a batch of %v", n, tc.semantic)
				}
				if got != nil || !strings.HasSuffix(err.Error(), want) {
					t.Errorf("%v: the reply %s gave %v, and the error\n%v\nwant one that ends "+
						"with\n%s", tc.semantic, body, got, err, want)
				}
			}
		}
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

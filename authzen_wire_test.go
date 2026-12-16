package permit_test

import (
	"context"
	"encoding/json"
	"iter"
	"net/http"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
)

// The subject, the resource and the action of the wire cases of the AuthZEN API.
var (
	wireZenAlice  = permit.AuthZENSubject{Type: "user", ID: "alice"}
	wireZenReport = permit.AuthZENResource{
		Type: "document", ID: "2026-report", Properties: map[string]any{"tenant": "tenant-a"},
	}
	wireZenRead = permit.AuthZENAction{Name: "read"}
)

// The bodies of the wire cases of the AuthZEN API that more than one case sends.
const (
	wireZenAliceBody  = `{"type":"user","id":"alice"}`
	wireZenReportBody = `{"type":"document","id":"2026-report","properties":{"tenant":"tenant-a"}}`
)

// zenTextError returns the error reply of the AuthZEN API with status and text, a text body, and
// the *permit.Error that a call of op, sent as method to route, returns for it.
func zenTextError(op, method, route string, status int, text string,
) (mockpermit.Reply, *permit.Error) {
	reply := mockpermit.Reply{
		Status: status, Body: text,
		Header: http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
	}
	return reply, &permit.Error{
		Op: op, Method: method, Route: route, StatusCode: status, Body: []byte(text),
	}
}

// firstZen returns the first n items that seq yields, and ends the loop there, so that it asks
// for no page past them; or the first error that seq yields.
func firstZen[T any](seq iter.Seq2[T, error], n int) ([]T, error) {
	var got []T
	for item, err := range seq {
		if err != nil {
			return nil, err
		}
		got = append(got, item)
		if len(got) == n {
			break
		}
	}
	return got, nil
}

// zenSubjects, zenResources and zenActions are the results of the reply fixtures of the three
// searches.
var (
	zenSubjects = []permit.AuthZENSubject{
		wireZenAlice,
		{Type: "user", ID: "bob", Properties: map[string]any{"email": "bob@example.com"}},
	}
	zenResources = []permit.AuthZENResource{
		{
			Type: "document", ID: "2026-report",
			Properties: map[string]any{"pages": json.Number("12")},
		},
		{Type: "document", ID: "2027-plan"},
	}
	zenActions = []permit.AuthZENAction{{Name: "read"}, {Name: "edit"}}
)

// authzenCases returns the wire cases of the AuthZEN API of the PDP: the metadata, an
// evaluation, a batch of evaluations, and each search, a page and the first page of its iterator,
// which asks for no other. They go to the PDP and never to the API.
func authzenCases() []wireCase {
	const (
		metadataRoute    = "/.well-known/authzen-configuration"
		evaluationRoute  = "/access/v1/evaluation"
		evaluationsRoute = "/access/v1/evaluations"
		subjectsRoute    = "/access/v1/search/subject"
		resourcesRoute   = "/access/v1/search/resource"
		actionsRoute     = "/access/v1/search/action"
	)
	metadataError, metadataErr := zenTextError("authzen_metadata_handler", http.MethodGet,
		metadataRoute, http.StatusUnauthorized, "Authentication required")
	metadataErr.Hint = permit.HintPDPKey
	evaluationError, evaluationErr := zenTextError("access_evaluation_handler",
		http.MethodPost, evaluationRoute, http.StatusBadRequest, "Invalid request body")
	evaluationsError, evaluationsErr := zenTextError("access_evaluations_handler",
		http.MethodPost, evaluationsRoute, http.StatusBadRequest, "No evaluations provided")
	subjectsError, subjectsErr := zenTextError("search_subject_handler", http.MethodPost,
		subjectsRoute, http.StatusForbidden, "Access denied")
	subjectsErr.Hint = permit.HintPDPKey
	resourcesError, resourcesErr := zenTextError("search_resource_handler", http.MethodPost,
		resourcesRoute, http.StatusBadRequest, "Invalid request body")
	actionsError, actionsErr := zenTextError("search_action_handler", http.MethodPost,
		actionsRoute, http.StatusBadRequest, "Invalid request body")
	subjectSearch := permit.AuthZENSubjectSearchRequest{
		Subject: permit.AuthZENSearchSubject{Type: "user"}, Resource: wireZenReport,
		Action: wireZenRead,
	}
	const subjectSearchBody = `{"subject":{"type":"user"},"resource":` + wireZenReportBody +
		`,"action":{"name":"read"}}`
	resourceSearch := permit.AuthZENResourceSearchRequest{
		Subject: wireZenAlice, Resource: permit.AuthZENResource{Type: "document"},
		Action: wireZenRead, Context: map[string]any{"source": "app"},
	}
	const resourceSearchBody = `{"subject":` + wireZenAliceBody + `,` +
		`"resource":{"type":"document"},"action":{"name":"read"},"context":{"source":"app"}}`
	actionSearch := permit.AuthZENActionSearchRequest{
		Subject: wireZenAlice, Resource: wireZenReport,
		Page: &permit.AuthZENPageRequest{NextToken: "page-2", Size: 20},
	}
	const actionSearchBody = `{"subject":` + wireZenAliceBody + `,"resource":` +
		wireZenReportBody + `,"page":{"next_token":"page-2","size":20}}`
	return []wireCase{
		{
			Method: "AuthZENService.Metadata",
			Op:     "authzen_metadata_handler",
			Route:  "GET " + metadataRoute,
			Modes:  []wireMode{pdpMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.AuthZEN.Metadata(ctx)
			},
			Request: wireRequest{RawPath: metadataRoute},
			Reply: mockpermit.Reply{
				Body: replyFixture("authzen_metadata_handler.200.json"),
			},
			WantResult: &permit.AuthZENMetadata{
				PolicyDecisionPoint:       "http://localhost:7766",
				AccessEvaluationEndpoint:  "http://localhost:7766/access/v1/evaluation",
				AccessEvaluationsEndpoint: "http://localhost:7766/access/v1/evaluations",
				SearchSubjectEndpoint:     "http://localhost:7766/access/v1/search/subject",
				SearchActionEndpoint:      "http://localhost:7766/access/v1/search/action",
				SearchResourceEndpoint:    "http://localhost:7766/access/v1/search/resource",
			},
			ErrorReply: metadataError,
			WantErr:    metadataErr,
		},
		{
			Method: "AuthZENService.Evaluation",
			Op:     "access_evaluation_handler",
			Route:  "POST " + evaluationRoute,
			Modes:  []wireMode{pdpMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.AuthZEN.Evaluation(ctx, permit.AuthZENEvaluationRequest{
					Subject: wireZenAlice, Resource: wireZenReport, Action: wireZenRead,
					Context: map[string]any{"ip": "192.0.2.1"},
				})
			},
			Request: wireRequest{
				RawPath: evaluationRoute,
				Body: `{"subject":` + wireZenAliceBody + `,"resource":` + wireZenReportBody +
					`,"action":{"name":"read"},"context":{"ip":"192.0.2.1"}}`,
			},
			Reply: mockpermit.Reply{
				Body: replyFixture("access_evaluation_handler.200.json"),
			},
			WantResult: &permit.AuthZENDecision{
				Decision: true,
				Context:  map[string]any{"reason": "alice is an editor in tenant-a"},
			},
			ErrorReply: evaluationError,
			WantErr:    evaluationErr,
		},
		{
			Method: "AuthZENService.Evaluations",
			Op:     "access_evaluations_handler",
			Route:  "POST " + evaluationsRoute,
			Modes:  []wireMode{pdpMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.AuthZEN.Evaluations(ctx, permit.AuthZENEvaluationsRequest{
					Resource: wireZenReport, Action: wireZenRead,
					Evaluations: []permit.AuthZENEvaluationItem{
						{Subject: wireZenAlice},
						{Subject: permit.AuthZENSubject{Type: "user", ID: "bob"}},
					},
					Options: map[string]any{
						"evaluations_semantic": permit.AuthZENSemanticExecuteAll,
					},
				})
			},
			Request: wireRequest{
				RawPath: evaluationsRoute,
				Body: `{"resource":` + wireZenReportBody + `,"action":{"name":"read"},` +
					`"evaluations":[{"subject":` + wireZenAliceBody + `},` +
					`{"subject":{"type":"user","id":"bob"}}],` +
					`"options":{"evaluations_semantic":"execute_all"}}`,
			},
			Reply: mockpermit.Reply{
				Body: replyFixture("access_evaluations_handler.200.json"),
			},
			WantResult: []permit.AuthZENDecision{
				{Decision: true},
				{Context: map[string]any{"reason": "bob has no role in tenant-a"}},
			},
			ErrorReply: evaluationsError,
			WantErr:    evaluationsErr,
		},
		{
			Method: "AuthZENService.SearchSubjects",
			Op:     "search_subject_handler",
			Route:  "POST " + subjectsRoute,
			Modes:  []wireMode{pdpMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.AuthZEN.SearchSubjects(ctx, subjectSearch)
			},
			Request: wireRequest{RawPath: subjectsRoute, Body: subjectSearchBody},
			Reply: mockpermit.Reply{
				Body: replyFixture("search_subject_handler.200.json"),
			},
			WantResult: &permit.AuthZENPage[permit.AuthZENSubject]{Results: zenSubjects},
			ErrorReply: subjectsError,
			WantErr:    subjectsErr,
		},
		{
			Method: "AuthZENService.SearchSubjectsAll",
			Op:     "search_subject_handler",
			Route:  "POST " + subjectsRoute,
			Modes:  []wireMode{pdpMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return firstZen(c.AuthZEN.SearchSubjectsAll(ctx, subjectSearch), 2)
			},
			Request: wireRequest{RawPath: subjectsRoute, Body: subjectSearchBody},
			Reply: mockpermit.Reply{
				Body: replyFixture("search_subject_handler.200.json"),
			},
			WantResult: zenSubjects,
			ErrorReply: subjectsError,
			WantErr:    subjectsErr,
		},
		{
			Method: "AuthZENService.SearchResources",
			Op:     "search_resource_handler",
			Route:  "POST " + resourcesRoute,
			Modes:  []wireMode{pdpMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.AuthZEN.SearchResources(ctx, resourceSearch)
			},
			Request: wireRequest{RawPath: resourcesRoute, Body: resourceSearchBody},
			Reply: mockpermit.Reply{
				Body: replyFixture("search_resource_handler.200.json"),
			},
			WantResult: &permit.AuthZENPage[permit.AuthZENResource]{Results: zenResources},
			ErrorReply: resourcesError,
			WantErr:    resourcesErr,
		},
		{
			Method: "AuthZENService.SearchResourcesAll",
			Op:     "search_resource_handler",
			Route:  "POST " + resourcesRoute,
			Modes:  []wireMode{pdpMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return firstZen(c.AuthZEN.SearchResourcesAll(ctx, resourceSearch), 2)
			},
			Request: wireRequest{RawPath: resourcesRoute, Body: resourceSearchBody},
			Reply: mockpermit.Reply{
				Body: replyFixture("search_resource_handler.200.json"),
			},
			WantResult: zenResources,
			ErrorReply: resourcesError,
			WantErr:    resourcesErr,
		},
		{
			Method: "AuthZENService.SearchActions",
			Op:     "search_action_handler",
			Route:  "POST " + actionsRoute,
			Modes:  []wireMode{pdpMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.AuthZEN.SearchActions(ctx, actionSearch)
			},
			Request: wireRequest{RawPath: actionsRoute, Body: actionSearchBody},
			Reply: mockpermit.Reply{
				Body: replyFixture("search_action_handler.200.json"),
			},
			WantResult: &permit.AuthZENPage[permit.AuthZENAction]{Results: zenActions},
			ErrorReply: actionsError,
			WantErr:    actionsErr,
		},
		{
			Method: "AuthZENService.SearchActionsAll",
			Op:     "search_action_handler",
			Route:  "POST " + actionsRoute,
			Modes:  []wireMode{pdpMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return firstZen(c.AuthZEN.SearchActionsAll(ctx, actionSearch), 2)
			},
			Request: wireRequest{RawPath: actionsRoute, Body: actionSearchBody},
			Reply: mockpermit.Reply{
				Body: replyFixture("search_action_handler.200.json"),
			},
			WantResult: zenActions,
			ErrorReply: actionsError,
			WantErr:    actionsErr,
		},
	}
}

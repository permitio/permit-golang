package permit_test

import (
	"context"
	"iter"
	"net/http"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// The error bodies of the Permit API in the wire cases of the operation approvals.
const (
	operationApprovalForbiddenBody = `{"error_code":"FORBIDDEN","title":"Forbidden",` +
		`"message":"the user may not review the operation approval","id":"req-91"}`
	operationApprovalNotFoundBody = `{"error_code":"NOT_FOUND","title":"Not Found",` +
		`"message":"the operation approval does not exist","id":"req-92"}`
	operationApprovalMissingResourceBody = `{"detail":[{"loc":["body",` +
		`"access_request_details","resource"],"msg":"field required",` +
		`"type":"value_error.missing"}]}`
	elementsSessionUnauthorizedBody = `{"error_code":"UNAUTHORIZED","title":"Unauthorized",` +
		`"message":"the login has expired","id":"req-90"}`
)

// The routes of the calls of an ElementsSession, and the path of its config that the session of
// the wire cases names with the scope p and e: its key holds a |, which the path escapes.
const (
	sessionConfigRoute = "/v2/elements/{proj_id}/{env_id}/config/{elements_config_id}"
	sessionConfigPath  = "/v2/elements/p/e/config/approvals%7Ceu"
)

// wireElementsSession is the ElementsSession of the wire cases, with the token of the login of the
// Examples, which their server serves with HandleAs.
func wireElementsSession() permit.ElementsSession {
	return permit.ElementsSession{
		ElementsConfigKey: "approvals|eu", Token: models.NewSecret(mockpermit.ElementsToken),
	}
}

// operationApprovalOf returns an operation approval of the reply fixtures, of the environment of
// the scope fixture, with the fields that every reply of the fixtures has.
func operationApprovalOf(id int, status models.RequestStatus, created, updated string,
	details models.OperationApprovalDetails,
) models.OperationApprovalRead {
	return models.OperationApprovalRead{
		ID: resourceID(id), OrganizationID: exampleOrganizationID, ProjectID: exampleProjectID,
		EnvironmentID: exampleEnvironmentID, CreatedAt: at(created), UpdatedAt: at(updated),
		Details: details, Status: status, Type: models.RequestTypeOperationApproval,
	}
}

// pendingOperationApproval is the pending approval of carol of an operation on the instance
// prod-eu, as the reply fixtures create_operation_approval.200.json and
// list_operation_approvals.200.json hold it.
func pendingOperationApproval() models.OperationApprovalRead {
	r := operationApprovalOf(911, models.RequestStatusPending, "2026-10-16T08:00:00Z",
		"2026-10-16T08:00:00Z", models.OperationApprovalDetails{
			Tenant: resourceID(931), Resource: resourceID(932),
			ResourceInstance: resourceID(951), ElementConfigID: resourceID(961),
		})
	r.Reason, r.RequestingUserID = "Deploy the <release> & notes", resourceID(921)
	return r
}

// approvedOperationApproval is the approved approval of dave of an operation on the instance
// staging, without the config, as the reply fixtures get_operation_approval.200.json and
// list_operation_approvals.200.json hold it.
func approvedOperationApproval() models.OperationApprovalRead {
	r := operationApprovalOf(912, models.RequestStatusApproved, "2026-10-15T09:30:00Z",
		"2026-10-15T10:00:00.123456", models.OperationApprovalDetails{
			Tenant: resourceID(931), Resource: resourceID(932),
			ResourceInstance: resourceID(952),
		})
	r.Reason, r.RequestingUserID = "Rotate the keys", resourceID(922)
	r.ReviewerUserID, r.ReviewedAt = resourceID(923), at("2026-10-15T10:00:00.123456")
	r.ReviewerComment = "Go ahead"
	return r
}

// listedOperationApprovals are the approvals of the reply fixture
// list_operation_approvals.200.json, each with its requester and the keys of its resource and
// instance.
func listedOperationApprovals() []models.OperationApprovalList {
	return []models.OperationApprovalList{
		{
			OperationApprovalRead: pendingOperationApproval(),
			RequestingUserEmail:   "carol@example.com", RequestingUserFirstName: "Carol",
			RequestingUserLastName: "Danvers", ResourceKey: "deployment",
			ResourceInstanceKey: "prod-eu",
		},
		{
			OperationApprovalRead: approvedOperationApproval(),
			RequestingUserEmail:   "dave@example.com", RequestingUserFirstName: "Dave",
			RequestingUserLastName: "Lister", ResourceKey: "deployment",
			ResourceInstanceKey: "staging",
		},
	}
}

// reviewedOperationApproval returns the pending approval of carol as a review at 09:00 leaves it,
// with the status and the comment, and with the reviewer when reviewer is set.
func reviewedOperationApproval(status models.RequestStatus, reviewer bool, comment string,
) models.OperationApprovalRead {
	r := pendingOperationApproval()
	r.Status, r.UpdatedAt = status, at("2026-10-16T09:00:00Z")
	if reviewer {
		r.ReviewerUserID = resourceID(923)
	}
	r.ReviewerComment = comment
	return r
}

// first returns the first n items of seq, stopping the loop there, or the first error it yields.
func first[T any](seq iter.Seq2[T, error], n int) ([]T, error) {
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

// sessionError returns the *permit.Error of a reply of the API with status and body, an error
// body of the API with code, title, message and id, to the call of op along route with method.
func sessionError(op, method, route string, status int, body string, fields [4]string,
) *permit.Error {
	e := projectError(op, method, route, status, body)
	e.Code, e.Title, e.Detail, e.RequestID = fields[0], fields[1], fields[2], fields[3]
	return e
}

// elementsSessionCases returns the wire cases of the access requests and the operation approvals
// that a call makes as the user of a login of Permit Elements. Each sends one request to the API,
// with the token of wireElementsSession in Authorization in place of the API key, which its
// server serves with HandleAs, along a route of /v2/elements/ that the runner's scope fills, p
// and e, as WithScope gives it, and none runs through the PDP container, which does not serve
// them.
func elementsSessionCases() []wireCase {
	cases := sessionAccessRequestCases()
	cases = append(cases, operationApprovalCases()...)
	for i := range cases {
		cases[i].Credential = mockpermit.ElementsToken
	}
	return cases
}

// sessionAccessRequestCases returns the wire cases of the access requests of an ElementsSession.
func sessionAccessRequestCases() []wireCase {
	const (
		requestsRoute = sessionConfigRoute + "/access_requests"
		requestRoute  = requestsRoute + "/{access_request_id}"
		requestsPath  = sessionConfigPath + "/access_requests"
		opPart        = "_v2_elements__proj_id___env_id__config__elements_config_id__" +
			"access_requests"
		listOp    = "list_access_requests" + opPart + "_get"
		createOp  = "create_access_request" + opPart + "_post"
		getOp     = "get_access_request" + opPart + "__access_request_id__get"
		approveOp = "approve_access_request" + opPart + "__access_request_id__approve_put"
		denyOp    = "deny_access_request" + opPart + "__access_request_id__deny_put"
		cancelOp  = "cancel_access_request" + opPart + "__access_request_id__cancel_put"
		reviewOp  = "update_access_request_reviewer" + opPart +
			"__access_request_id__reviewer_patch"
	)
	unauthorized := sessionError(listOp, http.MethodGet, requestsRoute,
		http.StatusUnauthorized, elementsSessionUnauthorizedBody,
		[4]string{"UNAUTHORIZED", "Unauthorized", "the login has expired", "req-90"})
	forbidden := func(op, method, route string) *permit.Error {
		return sessionError(op, method, route, http.StatusForbidden, accessRequestForbiddenBody,
			[4]string{
				"FORBIDDEN", "Forbidden", "the user may not review the access request",
				"req-81",
			})
	}
	notFound := func(op, method, route string) *permit.Error {
		return sessionError(op, method, route, http.StatusNotFound, accessRequestNotFoundBody,
			[4]string{"NOT_FOUND", "Not Found", "the access request does not exist", "req-82"})
	}
	createErr := projectError(createOp, http.MethodPost, requestsRoute,
		http.StatusUnprocessableEntity, accessRequestMissingRoleBody)
	createErr.Detail = "body.access_request_details.role: field required"
	id := resourceID(811)
	session := wireElementsSession()
	return []wireCase{
		{
			Method: "ElementsService.ListAccessRequests",
			Op:     listOp,
			Route:  "GET " + requestsRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.Elements.ListAccessRequests(ctx, session,
					&permit.ElementsAccessRequestsListOptions{
						ListOptions: permit.ListOptions{Page: 2, PerPage: 10},
						Status:      models.RequestStatusPending, Tenant: "acme|eu",
						Role: "editor", Resource: "document",
						ResourceInstance: "readme & notes",
					})
			},
			Request: wireRequest{
				RawPath: requestsPath,
				RawQuery: "page=2&per_page=10&resource=document" +
					"&resource_instance_id=readme+%26+notes&role=editor&status=pending" +
					"&tenant=acme%7Ceu",
			},
			Reply: mockpermit.Reply{Body: replyFixture("list_access_requests.200.json")},
			WantResult: &permit.Page[models.AccessRequestList]{
				Data: listedAccessRequests(), Page: 2, PerPage: 10, TotalCount: new(2),
				PageCount: new(2),
			},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusUnauthorized, Body: elementsSessionUnauthorizedBody,
			},
			WantErr: unauthorized,
		},
		{
			Method: "ElementsService.AllAccessRequests",
			Op:     listOp,
			Route:  "GET " + requestsRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return first(c.Elements.AllAccessRequests(ctx, session, nil), 2)
			},
			Request:    wireRequest{RawPath: requestsPath, RawQuery: "page=1&per_page=100"},
			Reply:      mockpermit.Reply{Body: replyFixture("list_access_requests.200.json")},
			WantResult: listedAccessRequests(),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: accessRequestForbiddenBody,
			},
			WantErr: forbidden(listOp, http.MethodGet, requestsRoute),
		},
		{
			Method: "ElementsService.GetAccessRequest",
			Op:     getOp,
			Route:  "GET " + requestRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.Elements.GetAccessRequest(ctx, session, resourceID(812))
			},
			Request:    wireRequest{RawPath: requestsPath + "/" + resourceID(812)},
			Reply:      mockpermit.Reply{Body: replyFixture("get_access_request.200.json")},
			WantResult: new(approvedAccessRequest()),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusNotFound, Body: accessRequestNotFoundBody,
			},
			WantErr: notFound(getOp, http.MethodGet, requestRoute),
		},
		{
			Method: "ElementsService.CreateAccessRequest",
			Op:     createOp,
			Route:  "POST " + requestsRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.Elements.CreateAccessRequest(ctx, session,
					models.AccessRequestUserCreate{
						Details: models.AccessRequestCreateDetails{
							Tenant: "acme|eu", Role: "editor",
						},
						Reason: "I edit the <docs> & the specs",
					})
			},
			Request: wireRequest{
				RawPath: requestsPath,
				Body: `{"access_request_details":{"tenant":"acme|eu","role":"editor"},` +
					`"reason":"I edit the <docs> & the specs"}`,
			},
			Reply:      mockpermit.Reply{Body: replyFixture("create_access_request.200.json")},
			WantResult: new(pendingAccessRequest()),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusUnprocessableEntity, Body: accessRequestMissingRoleBody,
			},
			WantErr: createErr,
		},
		{
			Method: "ElementsService.ApproveAccessRequest",
			Op:     approveOp,
			Route:  "PUT " + requestRoute + "/approve",
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.Elements.ApproveAccessRequest(ctx, session, id,
					models.AccessRequestReview{ReviewerComment: "Welcome aboard"})
			},
			Request: wireRequest{
				RawPath: requestsPath + "/" + id + "/approve",
				Body:    `{"reviewer_comment":"Welcome aboard"}`,
			},
			Reply: mockpermit.Reply{Body: replyFixture("approve_access_request.200.json")},
			WantResult: &models.AccessRequestApproved{AccessRequestRead: reviewedAccessRequest(
				models.RequestStatusApproved, true, "Welcome aboard")},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: accessRequestForbiddenBody,
			},
			WantErr: forbidden(approveOp, http.MethodPut, requestRoute+"/approve"),
		},
		{
			Method: "ElementsService.DenyAccessRequest",
			Op:     denyOp,
			Route:  "PUT " + requestRoute + "/deny",
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.Elements.DenyAccessRequest(ctx, session, id,
					models.AccessRequestReviewDeny{ReviewerComment: "Ask your manager"})
			},
			Request: wireRequest{
				RawPath: requestsPath + "/" + id + "/deny",
				Body:    `{"reviewer_comment":"Ask your manager"}`,
			},
			Reply: mockpermit.Reply{Body: replyFixture("deny_access_request.200.json")},
			WantResult: &models.AccessRequestDenied{AccessRequestRead: reviewedAccessRequest(
				models.RequestStatusDenied, true, "Ask your manager")},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusNotFound, Body: accessRequestNotFoundBody,
			},
			WantErr: notFound(denyOp, http.MethodPut, requestRoute+"/deny"),
		},
		{
			Method: "ElementsService.CancelAccessRequest",
			Op:     cancelOp,
			Route:  "PUT " + requestRoute + "/cancel",
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.Elements.CancelAccessRequest(ctx, session, id)
			},
			Request: wireRequest{RawPath: requestsPath + "/" + id + "/cancel"},
			Reply:   mockpermit.Reply{Body: replyFixture("cancel_access_request.200.json")},
			WantResult: &models.AccessRequestCanceled{AccessRequestRead: reviewedAccessRequest(
				models.RequestStatusCanceled, false, "")},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: accessRequestForbiddenBody,
			},
			WantErr: forbidden(cancelOp, http.MethodPut, requestRoute+"/cancel"),
		},
		{
			Method: "ElementsService.UpdateAccessRequestReviewer",
			Op:     reviewOp,
			Route:  "PATCH " + requestRoute + "/reviewer",
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.Elements.UpdateAccessRequestReviewer(ctx, session, id,
					models.AccessRequestReview{
						ReviewerComment: "Viewer is enough", Role: "viewer",
					})
			},
			Request: wireRequest{
				RawPath: requestsPath + "/" + id + "/reviewer",
				Body:    `{"reviewer_comment":"Viewer is enough","role":"viewer"}`,
			},
			Reply: mockpermit.Reply{
				Body: replyFixture("update_access_request_reviewer.200.json"),
			},
			WantResult: func() *models.AccessRequestRead {
				r := reviewedAccessRequest(models.RequestStatusPending, false, "Viewer is enough")
				r.Details.Role = resourceID(842)
				return &r
			}(),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: accessRequestForbiddenBody,
			},
			WantErr: forbidden(reviewOp, http.MethodPatch, requestRoute+"/reviewer"),
		},
	}
}

// operationApprovalCases returns the wire cases of the operation approvals of an ElementsSession.
func operationApprovalCases() []wireCase {
	const (
		approvalsRoute = sessionConfigRoute + "/operation_approval"
		approvalRoute  = approvalsRoute + "/{operation_approval_id}"
		approvalsPath  = sessionConfigPath + "/operation_approval"
	)
	forbidden := func(op, method, route string) *permit.Error {
		return sessionError(op, method, route, http.StatusForbidden,
			operationApprovalForbiddenBody, [4]string{
				"FORBIDDEN", "Forbidden",
				"the user may not review the operation approval", "req-91",
			})
	}
	notFound := func(op, method, route string) *permit.Error {
		return sessionError(op, method, route, http.StatusNotFound,
			operationApprovalNotFoundBody, [4]string{
				"NOT_FOUND", "Not Found",
				"the operation approval does not exist", "req-92",
			})
	}
	createErr := projectError("create_operation_approval", http.MethodPost, approvalsRoute,
		http.StatusUnprocessableEntity, operationApprovalMissingResourceBody)
	createErr.Detail = "body.access_request_details.resource: field required"
	id := resourceID(911)
	session := wireElementsSession()
	return []wireCase{
		{
			Method: "ElementsService.ListOperationApprovals",
			Op:     "list_operation_approvals",
			Route:  "GET " + approvalsRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.Elements.ListOperationApprovals(ctx, session,
					&permit.OperationApprovalsListOptions{
						ListOptions: permit.ListOptions{Page: 2, PerPage: 10},
						Status:      models.RequestStatusPending, Resource: "deployment",
						ResourceInstance: "prod eu",
					})
			},
			Request: wireRequest{
				RawPath: approvalsPath,
				RawQuery: "page=2&per_page=10&resource=deployment" +
					"&resource_instance=prod+eu&status=pending",
			},
			Reply: mockpermit.Reply{Body: replyFixture("list_operation_approvals.200.json")},
			WantResult: &permit.Page[models.OperationApprovalList]{
				Data: listedOperationApprovals(), Page: 2, PerPage: 10, TotalCount: new(2),
				PageCount: new(1),
			},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusNotFound, Body: operationApprovalNotFoundBody,
			},
			WantErr: notFound("list_operation_approvals", http.MethodGet, approvalsRoute),
		},
		{
			Method: "ElementsService.AllOperationApprovals",
			Op:     "list_operation_approvals",
			Route:  "GET " + approvalsRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return first(c.Elements.AllOperationApprovals(ctx, session, nil), 2)
			},
			Request:    wireRequest{RawPath: approvalsPath, RawQuery: "page=1&per_page=100"},
			Reply:      mockpermit.Reply{Body: replyFixture("list_operation_approvals.200.json")},
			WantResult: listedOperationApprovals(),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: operationApprovalForbiddenBody,
			},
			WantErr: forbidden("list_operation_approvals", http.MethodGet, approvalsRoute),
		},
		{
			Method: "ElementsService.GetOperationApproval",
			Op:     "get_operation_approval",
			Route:  "GET " + approvalRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.Elements.GetOperationApproval(ctx, session, resourceID(912))
			},
			Request:    wireRequest{RawPath: approvalsPath + "/" + resourceID(912)},
			Reply:      mockpermit.Reply{Body: replyFixture("get_operation_approval.200.json")},
			WantResult: new(approvedOperationApproval()),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: operationApprovalForbiddenBody,
			},
			WantErr: forbidden("get_operation_approval", http.MethodGet, approvalRoute),
		},
		{
			Method: "ElementsService.CreateOperationApproval",
			Op:     "create_operation_approval",
			Route:  "POST " + approvalsRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.Elements.CreateOperationApproval(ctx, session,
					models.OperationApprovalUserCreate{
						Details: models.OperationApprovalCreateDetails{
							Tenant: "acme|eu", Resource: "deployment",
							ResourceInstance: "prod-eu",
						},
						Reason: "Deploy the <release> & notes",
					})
			},
			Request: wireRequest{
				RawPath: approvalsPath,
				Body: `{"access_request_details":{"tenant":"acme|eu","resource":"deployment",` +
					`"resource_instance":"prod-eu"},"reason":"Deploy the <release> & notes"}`,
			},
			Reply: mockpermit.Reply{
				Body: replyFixture("create_operation_approval.200.json"),
			},
			WantResult: new(pendingOperationApproval()),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusUnprocessableEntity,
				Body:   operationApprovalMissingResourceBody,
			},
			WantErr: createErr,
		},
		{
			Method: "ElementsService.ApproveOperationApproval",
			Op:     "approve_operation_approval",
			Route:  "PUT " + approvalRoute + "/approve",
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.Elements.ApproveOperationApproval(ctx, session, id,
					models.OperationApprovalReview{ReviewerComment: "Ship it"})
			},
			Request: wireRequest{
				RawPath: approvalsPath + "/" + id + "/approve",
				Body:    `{"reviewer_comment":"Ship it"}`,
			},
			Reply: mockpermit.Reply{
				Body: replyFixture("approve_operation_approval.200.json"),
			},
			WantResult: &models.OperationApprovalApproved{
				OperationApprovalRead: reviewedOperationApproval(models.RequestStatusApproved,
					true, "Ship it"),
			},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: operationApprovalForbiddenBody,
			},
			WantErr: forbidden("approve_operation_approval", http.MethodPut,
				approvalRoute+"/approve"),
		},
		{
			Method: "ElementsService.DenyOperationApproval",
			Op:     "deny_operation_approval",
			Route:  "PUT " + approvalRoute + "/deny",
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.Elements.DenyOperationApproval(ctx, session, id,
					models.OperationApprovalReview{})
			},
			Request: wireRequest{
				RawPath: approvalsPath + "/" + id + "/deny",
				Body:    `{}`,
			},
			Reply: mockpermit.Reply{Body: replyFixture("deny_operation_approval.200.json")},
			WantResult: &models.OperationApprovalDenied{
				OperationApprovalRead: reviewedOperationApproval(models.RequestStatusDenied,
					true, "Not this week"),
			},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusNotFound, Body: operationApprovalNotFoundBody,
			},
			WantErr: notFound("deny_operation_approval", http.MethodPut, approvalRoute+"/deny"),
		},
		{
			Method: "ElementsService.CancelOperationApproval",
			Op:     "cancel_operation_approval",
			Route:  "PUT " + approvalRoute + "/cancel",
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.Elements.CancelOperationApproval(ctx, session, id)
			},
			Request: wireRequest{RawPath: approvalsPath + "/" + id + "/cancel"},
			Reply: mockpermit.Reply{
				Body: replyFixture("cancel_operation_approval.200.json"),
			},
			WantResult: &models.OperationApprovalCanceled{
				OperationApprovalRead: reviewedOperationApproval(models.RequestStatusCanceled,
					false, ""),
			},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: operationApprovalForbiddenBody,
			},
			WantErr: forbidden("cancel_operation_approval", http.MethodPut,
				approvalRoute+"/cancel"),
		},
		{
			Method: "ElementsService.UpdateOperationApprovalReviewer",
			Op:     "update_operation_approval_reviewer",
			Route:  "PATCH " + approvalRoute + "/reviewer",
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.Elements.UpdateOperationApprovalReviewer(ctx, session, id,
					models.OperationApprovalReview{ReviewerComment: "Waiting for the window"})
			},
			Request: wireRequest{
				RawPath: approvalsPath + "/" + id + "/reviewer",
				Body:    `{"reviewer_comment":"Waiting for the window"}`,
			},
			Reply: mockpermit.Reply{
				Body: replyFixture("update_operation_approval_reviewer.200.json"),
			},
			WantResult: new(reviewedOperationApproval(models.RequestStatusPending, false,
				"Waiting for the window")),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: operationApprovalForbiddenBody,
			},
			WantErr: forbidden("update_operation_approval_reviewer", http.MethodPatch,
				approvalRoute+"/reviewer"),
		},
	}
}

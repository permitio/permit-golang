package permit_test

import (
	"context"
	"iter"
	"net/http"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// The error bodies of the Permit API in the wire cases of the access requests.
const (
	accessRequestUnauthorizedBody = `{"error_code":"UNAUTHORIZED","title":"Unauthorized",` +
		`"message":"the user does not belong to the tenant","id":"req-80"}`
	accessRequestForbiddenBody = `{"error_code":"FORBIDDEN","title":"Forbidden",` +
		`"message":"the user may not review the access request","id":"req-81"}`
	accessRequestNotFoundBody = `{"error_code":"NOT_FOUND","title":"Not Found",` +
		`"message":"the access request does not exist","id":"req-82"}`
	accessRequestMissingRoleBody = `{"detail":[{"loc":["body","access_request_details",` +
		`"role"],"msg":"field required","type":"value_error.missing"}]}`
)

// The keys of the ElementsUser of the wire cases, and the path of the access requests that they
// name with the scope p and e. The user key holds @, + and ., which the path sends as they are,
// and the tenant key a |, which it escapes as %7C.
var (
	wireAccessRequestUser = permit.ElementsUser{
		ElementsConfigKey: "access-requests", UserKey: "alice+dev@example.com",
		TenantKey: "acme|eu",
	}
	wireAccessRequestPath = "/v2/facts/p/e/access_requests/access-requests/user/" +
		"alice+dev@example.com/tenant/acme%7Ceu"
)

// accessRequestOf returns an access request of the reply fixtures, of the environment of the
// scope fixture, with the fields that every reply of the fixtures has.
func accessRequestOf(id int, status models.RequestStatus, created, updated string,
	details models.AccessRequestDetails,
) models.AccessRequestRead {
	return models.AccessRequestRead{
		ID: resourceID(id), OrganizationID: exampleOrganizationID, ProjectID: exampleProjectID,
		EnvironmentID: exampleEnvironmentID, CreatedAt: at(created), UpdatedAt: at(updated),
		Details: details, Status: status, Type: models.RequestTypeAccessRequest,
	}
}

// pendingAccessRequest is the pending request of alice for the role editor in the tenant, as
// the reply fixtures create_access_request.200.json and list_access_requests.200.json hold it.
func pendingAccessRequest() models.AccessRequestRead {
	r := accessRequestOf(811, models.RequestStatusPending, "2026-10-15T08:00:00Z",
		"2026-10-15T08:00:00Z", models.AccessRequestDetails{
			Tenant: resourceID(831), Resource: resourceID(832), Role: resourceID(841),
			ElementConfigID: resourceID(861),
		})
	r.Reason, r.RequestingUserID = "I edit the <docs> & the specs", resourceID(821)
	return r
}

// approvedAccessRequest is the approved request of bob for the role viewer on a resource
// instance, with every field, as the reply fixtures get_access_request.200.json and
// list_access_requests.200.json hold it.
func approvedAccessRequest() models.AccessRequestRead {
	r := accessRequestOf(812, models.RequestStatusApproved, "2026-10-14T09:30:00Z",
		"2026-10-14T10:00:00.123456", models.AccessRequestDetails{
			Tenant: resourceID(831), Resource: resourceID(833),
			ResourceInstance: resourceID(851), Role: resourceID(842),
			ElementConfigID: resourceID(861),
		})
	r.Reason, r.RequestingUserID = "Quarterly review", resourceID(822)
	r.ReviewerUserID, r.ReviewedAt = resourceID(823), at("2026-10-14T10:00:00.123456")
	r.ReviewerComment = "Approved for Q4"
	return r
}

// listedAccessRequests are the requests of the reply fixture list_access_requests.200.json, each
// with the email address and the names of its requester.
func listedAccessRequests() []models.AccessRequestList {
	return []models.AccessRequestList{
		{
			AccessRequestRead: pendingAccessRequest(), RequestingUserEmail: "alice@example.com",
			RequestingUserFirstName: "Alice", RequestingUserLastName: "Liddell",
		},
		{
			AccessRequestRead: approvedAccessRequest(), RequestingUserEmail: "bob@example.com",
			RequestingUserFirstName: "Bob", RequestingUserLastName: "Builder",
		},
	}
}

// reviewedAccessRequest returns the pending request of alice as a review at 09:00 leaves it, with
// the status, and with the reviewer and the comment when reviewer is set.
func reviewedAccessRequest(status models.RequestStatus, reviewer bool, comment string,
) models.AccessRequestRead {
	r := pendingAccessRequest()
	r.Status, r.UpdatedAt = status, at("2026-10-15T09:00:00Z")
	if reviewer {
		r.ReviewerUserID, r.ReviewedAt = resourceID(823), at("2026-10-15T09:00:00Z")
	}
	r.ReviewerComment = comment
	return r
}

// firstAccessRequests returns the first n access requests of seq, stopping the loop there, or the
// first error it yields.
func firstAccessRequests(seq iter.Seq2[models.AccessRequestList, error], n int,
) ([]models.AccessRequestList, error) {
	var got []models.AccessRequestList
	for request, err := range seq {
		if err != nil {
			return nil, err
		}
		got = append(got, request)
		if len(got) == n {
			break
		}
	}
	return got, nil
}

// accessRequestCases returns the wire cases of the access requests that a call makes with the API
// key, as a user of a tenant. Each sends one request to the API, along a route of /v2/facts/ that
// the runner's scope fills, p and e, as WithScope gives it, and none runs through the PDP
// container, which does not serve them. The ElementsUser of each case is wireAccessRequestUser,
// whose keys hold characters that the path sends as they are, and a | that it escapes.
func accessRequestCases() []wireCase {
	const (
		requestsRoute = "/v2/facts/{proj_id}/{env_id}/access_requests/{elements_config_id}/" +
			"user/{user_id}/tenant/{tenant_id}"
		requestRoute = requestsRoute + "/{access_request_id}"
	)
	unauthorized := projectError("list_access_requests", http.MethodGet, requestsRoute,
		http.StatusUnauthorized, accessRequestUnauthorizedBody)
	unauthorized.Code, unauthorized.Title, unauthorized.RequestID = "UNAUTHORIZED",
		"Unauthorized", "req-80"
	unauthorized.Detail = "the user does not belong to the tenant"
	forbidden := func(op, method, route string) *permit.Error {
		e := projectError(op, method, route, http.StatusForbidden, accessRequestForbiddenBody)
		e.Code, e.Title, e.RequestID = "FORBIDDEN", "Forbidden", "req-81"
		e.Detail = "the user may not review the access request"
		return e
	}
	notFound := func(op, method, route string) *permit.Error {
		e := projectError(op, method, route, http.StatusNotFound, accessRequestNotFoundBody)
		e.Code, e.Title, e.RequestID = "NOT_FOUND", "Not Found", "req-82"
		e.Detail = "the access request does not exist"
		return e
	}
	createErr := projectError("create_access_request", http.MethodPost, requestsRoute,
		http.StatusUnprocessableEntity, accessRequestMissingRoleBody)
	createErr.Detail = "body.access_request_details.role: field required"
	id := resourceID(811)
	return []wireCase{
		{
			Method: "AccessRequestsService.List",
			Op:     "list_access_requests",
			Route:  "GET " + requestsRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.AccessRequests.List(ctx, wireAccessRequestUser,
					&permit.AccessRequestsListOptions{
						ListOptions: permit.ListOptions{Page: 2, PerPage: 10},
						Status:      models.RequestStatusPending, Role: "editor",
						Resource: "document", ResourceInstance: "readme & notes",
					})
			},
			Request: wireRequest{
				RawPath: wireAccessRequestPath,
				RawQuery: "page=2&per_page=10&resource=document" +
					"&resource_instance_id=readme+%26+notes&role=editor&status=pending",
			},
			Reply: mockpermit.Reply{Body: replyFixture("list_access_requests.200.json")},
			WantResult: &permit.Page[models.AccessRequestList]{
				Data: listedAccessRequests(), Page: 2, PerPage: 10, TotalCount: new(2),
				PageCount: new(2),
			},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusUnauthorized, Body: accessRequestUnauthorizedBody,
			},
			WantErr: unauthorized,
		},
		{
			Method: "AccessRequestsService.All",
			Op:     "list_access_requests",
			Route:  "GET " + requestsRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return firstAccessRequests(c.AccessRequests.All(ctx, wireAccessRequestUser, nil),
					2)
			},
			Request: wireRequest{
				RawPath:  wireAccessRequestPath,
				RawQuery: "page=1&per_page=100",
			},
			Reply:      mockpermit.Reply{Body: replyFixture("list_access_requests.200.json")},
			WantResult: listedAccessRequests(),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: accessRequestForbiddenBody,
			},
			WantErr: forbidden("list_access_requests", http.MethodGet, requestsRoute),
		},
		{
			Method: "AccessRequestsService.Get",
			Op:     "get_access_request",
			Route:  "GET " + requestRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.AccessRequests.Get(ctx, wireAccessRequestUser, resourceID(812))
			},
			Request:    wireRequest{RawPath: wireAccessRequestPath + "/" + resourceID(812)},
			Reply:      mockpermit.Reply{Body: replyFixture("get_access_request.200.json")},
			WantResult: new(approvedAccessRequest()),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusNotFound, Body: accessRequestNotFoundBody,
			},
			WantErr: notFound("get_access_request", http.MethodGet, requestRoute),
		},
		{
			Method: "AccessRequestsService.Create",
			Op:     "create_access_request",
			Route:  "POST " + requestsRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.AccessRequests.Create(ctx, wireAccessRequestUser,
					models.AccessRequestUserCreate{
						Details: models.AccessRequestCreateDetails{
							Tenant: "acme|eu", Role: "editor",
						},
						Reason: "I edit the <docs> & the specs",
					})
			},
			Request: wireRequest{
				RawPath: wireAccessRequestPath,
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
			Method: "AccessRequestsService.Approve",
			Op:     "approve_access_request",
			Route:  "PUT " + requestRoute + "/approve",
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.AccessRequests.Approve(ctx, wireAccessRequestUser, id,
					models.AccessRequestReview{ReviewerComment: "Welcome aboard"})
			},
			Request: wireRequest{
				RawPath: wireAccessRequestPath + "/" + id + "/approve",
				Body:    `{"reviewer_comment":"Welcome aboard"}`,
			},
			Reply: mockpermit.Reply{Body: replyFixture("approve_access_request.200.json")},
			WantResult: &models.AccessRequestApproved{AccessRequestRead: reviewedAccessRequest(
				models.RequestStatusApproved, true, "Welcome aboard")},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: accessRequestForbiddenBody,
			},
			WantErr: forbidden("approve_access_request", http.MethodPut,
				requestRoute+"/approve"),
		},
		{
			Method: "AccessRequestsService.Deny",
			Op:     "deny_access_request",
			Route:  "PUT " + requestRoute + "/deny",
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.AccessRequests.Deny(ctx, wireAccessRequestUser, id,
					models.AccessRequestReviewDeny{ReviewerComment: "Ask your manager"})
			},
			Request: wireRequest{
				RawPath: wireAccessRequestPath + "/" + id + "/deny",
				Body:    `{"reviewer_comment":"Ask your manager"}`,
			},
			Reply: mockpermit.Reply{Body: replyFixture("deny_access_request.200.json")},
			WantResult: &models.AccessRequestDenied{AccessRequestRead: reviewedAccessRequest(
				models.RequestStatusDenied, true, "Ask your manager")},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusNotFound, Body: accessRequestNotFoundBody,
			},
			WantErr: notFound("deny_access_request", http.MethodPut, requestRoute+"/deny"),
		},
		{
			Method: "AccessRequestsService.Cancel",
			Op:     "cancel_access_request",
			Route:  "PUT " + requestRoute + "/cancel",
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.AccessRequests.Cancel(ctx, wireAccessRequestUser, id)
			},
			Request: wireRequest{RawPath: wireAccessRequestPath + "/" + id + "/cancel"},
			Reply:   mockpermit.Reply{Body: replyFixture("cancel_access_request.200.json")},
			WantResult: &models.AccessRequestCanceled{AccessRequestRead: reviewedAccessRequest(
				models.RequestStatusCanceled, false, "")},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: accessRequestForbiddenBody,
			},
			WantErr: forbidden("cancel_access_request", http.MethodPut,
				requestRoute+"/cancel"),
		},
		{
			Method: "AccessRequestsService.UpdateReviewer",
			Op:     "update_access_request_reviewer",
			Route:  "PATCH " + requestRoute + "/reviewer",
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.AccessRequests.UpdateReviewer(ctx, wireAccessRequestUser, id,
					models.AccessRequestReview{
						ReviewerComment: "Viewer is enough", Role: "viewer",
					})
			},
			Request: wireRequest{
				RawPath: wireAccessRequestPath + "/" + id + "/reviewer",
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
			WantErr: forbidden("update_access_request_reviewer", http.MethodPatch,
				requestRoute+"/reviewer"),
		},
	}
}

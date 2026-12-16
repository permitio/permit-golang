package permit

import (
	"context"
	"iter"

	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// sessionRequestsOp is the part of the IDs of the operations of the access requests of a login of
// Permit Elements that names their route, as in list_access_requests<sessionRequestsOp>_get.
const sessionRequestsOp = "_v2_elements__proj_id___env_id__config__" +
	"elements_config_id__access_requests"

// The IDs of the operations of the access requests that a call makes as the user of a login of
// Permit Elements.
const (
	opListSessionAccessRequests  = "list_access_requests" + sessionRequestsOp + "_get"
	opCreateSessionAccessRequest = "create_access_request" + sessionRequestsOp + "_post"
	opGetSessionAccessRequest    = "get_access_request" + sessionRequestsOp +
		"__access_request_id__get"
	opApproveSessionAccessRequest = "approve_access_request" + sessionRequestsOp +
		"__access_request_id__approve_put"
	opDenySessionAccessRequest = "deny_access_request" + sessionRequestsOp +
		"__access_request_id__deny_put"
	opCancelSessionAccessRequest = "cancel_access_request" + sessionRequestsOp +
		"__access_request_id__cancel_put"
	opUpdateSessionAccessRequestReviewer = "update_access_request_reviewer" + sessionRequestsOp +
		"__access_request_id__reviewer_patch"
)

// ElementsAccessRequestsListOptions are the page and the filters of
// [ElementsService.ListAccessRequests] and [ElementsService.AllAccessRequests]. Each filter that
// is set keeps only the access requests that match it, and the call sends it, as it is given, in
// the query parameter that its doc comment names. A filter that is not set, as each is in the zero
// ElementsAccessRequestsListOptions, is not sent.
type ElementsAccessRequestsListOptions struct {
	// ListOptions picks the page and the number of access requests on it, sent in page and
	// per_page. With a PerPage of 0, ListAccessRequests leaves the number to the API, which gives
	// 30, and AllAccessRequests asks for 100, the most that the API gives.
	ListOptions

	// Status keeps the requests with this status, such as [models.RequestStatusPending], sent
	// in the query parameter status. Empty keeps the requests of every status.
	Status models.RequestStatus

	// Tenant keeps the requests for a role in the tenant with this key or ID, sent in the query
	// parameter tenant. Give the tenant of the login: the API does not limit the list to it, so
	// an empty Tenant, which sends no tenant filter, keeps the requests of every tenant of the
	// environment.
	Tenant string

	// Role keeps the requests for the role with this key or ID, sent in the query parameter
	// role. Empty keeps the requests for every role.
	Role string

	// Resource keeps the requests for a role on the resource with this key or ID, sent in the
	// query parameter resource. The API stores a request filed through a config of tenants on the
	// built-in resource of the tenants, whatever resource it names, so a Resource that names
	// another resource leaves those requests out. Empty keeps the requests for every resource.
	Resource string

	// ResourceInstance keeps the requests for a role on the resource instance with this key or
	// ID, sent in the query parameter resource_instance_id: the key of the instance alone, such
	// as readme, not document:readme. The API requires it for a config of resource instances,
	// and ignores it for a config of tenants. Empty leaves it out.
	ResourceInstance string
}

// sessionAccessRequestsListRequest returns the request of a list of the access requests as
// session, with the filters of opts, and the page that opts asks for. A nil opts is the zero
// ElementsAccessRequestsListOptions. The request holds copies of the values of opts, so a later
// change to opts does not change it.
func sessionAccessRequestsListRequest(session ElementsSession,
	opts *ElementsAccessRequestsListOptions,
) (request, ListOptions, error) {
	var o ElementsAccessRequestsListOptions
	if opts != nil {
		o = *opts
	}
	r, err := sessionRequest(opListSessionAccessRequests, session, nil)
	if err != nil {
		return request{}, ListOptions{}, err
	}
	r.query = &wire.Query{}
	addFilters(r.query, param{"status", string(o.Status)}, param{"tenant", o.Tenant},
		param{"role", o.Role}, param{"resource", o.Resource},
		param{"resource_instance_id", o.ResourceInstance})
	return r, o.ListOptions, nil
}

// accessRequestParam returns the path parameter of the access request whose ID is id.
func accessRequestParam(id string) param {
	return param{name: "access_request_id", value: id}
}

// ListAccessRequests returns one page of the access requests of the environment that the user of
// session may see, those that match each filter of opts, in the order of the API's reply, with GET
// {config}/access_requests. The permission level of the user's roles in the config of session
// decides which requests the user sees: a user at LEVEL_1 or LEVEL_2, who may review requests, sees
// the requests that any user filed, and a user at LEVEL_3 sees the requests that the user filed.
// The list is not limited to the tenant of the login, nor, unlike [AccessRequestsService.List], to
// the requests filed through the config of session: without the Tenant of opts, a reviewer sees
// the requests of every tenant of the environment, each with the email address and the names of
// the user who filed it. So pass the filters of opts to narrow it, the Tenant of the login first.
// A nil opts, like the zero ElementsAccessRequestsListOptions, asks for the first page of the
// requests of every tenant, with the API's default of 30 requests on it; the API gives at most 100
// on a page. The page holds the counts that the reply reports. [ElementsService.AllAccessRequests]
// reads every page. The route is in early access, as [ElementsService] says.
//
// ListAccessRequests is sent with the token of session, in place of the API key; its client has
// an environment-level API key of the environment of the login, or a key of a wider level and
// [WithScope], as ElementsService says. The call changes nothing, so it sends its request again
// after a 500, 502, 503 or 504 reply or a failed connection, as after a 429.
//
// ListAccessRequests returns every failure as an error, and never a page with it:
//
//   - a token of session that [ElementsSession] does not allow, or a key of its config with a
//     character that it does not allow: an error that matches [ErrInvalidConfig], and no request
//     at all;
//   - a scope without an environment, a key of the config that is empty, . or .., or a Page or a
//     PerPage less than zero: an error that matches ErrInvalidConfig, and no request for the
//     list; without WithScope, the lookup of the scope comes first;
//   - a reply with an error status: an [Error] with the status and the body of the reply, such
//     as one that matches [ErrUnauthorized] when the token is not that of a login, [ErrForbidden]
//     when the user's permission level in the config is LEVEL_4 or none, or [ErrNotFound] for a
//     config that the environment does not have, or a tenant, a role or a resource of a filter
//     that it does not have; or 422 for a PerPage above 100;
//   - a reply in 200-299 that is not the paginated JSON object of access requests: an Error that
//     says so;
//   - a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsService) ListAccessRequests(ctx context.Context, session ElementsSession,
	opts *ElementsAccessRequestsListOptions,
) (*Page[models.AccessRequestList], error) {
	r, page, err := sessionAccessRequestsListRequest(session, opts)
	return sessionPage[models.AccessRequestList](ctx, s.client, r, page, err)
}

// AllAccessRequests returns an iterator over the access requests of the environment that the user
// of session may see, those that match each filter of opts, for a range loop. It reads the pages
// in turn, as [ElementsService.ListAccessRequests] reads one, from the page of opts.Page on, or
// the first, each of opts.PerPage requests, or else of 100, the most that the API gives on a page.
// It stops after the first page without requests, or, when the loop started at the first page,
// after the page that the total_count of its reply shows to be the last, and never because a page
// holds fewer requests than it asked for. It yields nothing from a page that holds the same items
// as the page before it, and it stops at the second such page in a row, which is how a route that
// ignores the page number answers. It asks for the next page only when the loop wants a request
// past the last of a page, so a loop that stops early sends no other request. It reads session
// and opts when it is called: a later change to opts does not change the iterator. Each loop over
// the iterator reads the requests again, from the first page that opts asks for. The pages are
// requests of their own, so a request filed or reviewed during a loop can move the others from
// one page to the next. The route is in early access, as [ElementsService] says.
//
// AllAccessRequests is sent with the token of session, as ListAccessRequests is, with an
// environment-level API key of the environment of the login, or a key of a wider level and
// [WithScope], for the scope; each loop gets the scope as ListAccessRequests does before its
// first page. Each page is a call of its own, with its own timeout and retries. When session, the
// scope or a page fails, with one of the errors that ListAccessRequests returns, the iterator
// yields its error once, with the zero AccessRequestList, and stops. The iterator holds the token
// until it is no longer used. After [Client.Close], it yields an error that matches [ErrClosed] and
// sends no request.
func (s *ElementsService) AllAccessRequests(ctx context.Context, session ElementsSession,
	opts *ElementsAccessRequestsListOptions,
) iter.Seq2[models.AccessRequestList, error] {
	r, page, err := sessionAccessRequestsListRequest(session, opts)
	return sessionAll[models.AccessRequestList](ctx, s.client, r, page, err)
}

// GetAccessRequest returns the access request whose ID is accessRequestID to the user of session
// when the user may review it, with GET {config}/access_requests/{access_request_id}: the API
// answers 403 to any other user, the user who filed the request too. A user may review a request
// for a role that the config lists under one of LEVEL_1 to LEVEL_4, when the user is at LEVEL_1, or
// at LEVEL_2 and the role is not at LEVEL_1. The route is in early access, as [ElementsService]
// says.
//
// GetAccessRequest is sent with the token of session, in place of the API key; its client has an
// environment-level API key of the environment of the login, or a key of a wider level and
// [WithScope], as ElementsService says. The call changes nothing, so it sends its request again
// after a 500, 502, 503 or 504 reply or a failed connection, as after a 429.
//
// GetAccessRequest returns an error, and no access request:
//
//   - for a token of session that [ElementsSession] does not allow, or a key of its config or an
//     accessRequestID with a character that it does not allow: an error that matches
//     [ErrInvalidConfig], and no request at all;
//   - for a scope without an environment, or a key of the config or an accessRequestID that is
//     empty, . or ..: an error that matches ErrInvalidConfig, and no request for the access
//     request; without WithScope, the lookup of the scope comes first;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     such as one that matches [ErrUnauthorized] when the token is not that of a login,
//     [ErrForbidden] when the user may not review the request, or [ErrNotFound] when the
//     environment has no such config or request;
//   - for a reply in 200-299 that is not a JSON object of an access request: an Error that says
//     so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsService) GetAccessRequest(ctx context.Context, session ElementsSession,
	accessRequestID string,
) (*models.AccessRequestRead, error) {
	r, err := sessionRequest(opGetSessionAccessRequest, session, nil,
		accessRequestParam(accessRequestID))
	return sessionDo[models.AccessRequestRead](ctx, s.client, r, err)
}

// CreateAccessRequest files an access request as the user of session, through its config, with
// POST {config}/access_requests, and returns it as the API stores it, pending, with its ID. The
// request holds the details of create, and its reason when it is set, as
// [models.AccessRequestUserCreate] says. The tenant of the details must be the tenant of the
// login. The route is in early access, as [ElementsService] says.
//
// CreateAccessRequest is sent with the token of session, in place of the API key; its client has
// an environment-level API key of the environment of the login, or a key of a wider level and
// [WithScope], as ElementsService says. It is sent again only after a 429, which the API did not
// act on: after a 500, 502, 503 or 504 reply or a failed connection, the API may have filed the
// request, so CreateAccessRequest returns that error, and [ElementsService.ListAccessRequests]
// with the status pending tells whether the request exists.
//
// CreateAccessRequest returns an error, and no access request:
//
//   - for a token of session that [ElementsSession] does not allow, or a key of its config with a
//     character that it does not allow: an error that matches [ErrInvalidConfig], and no request
//     at all;
//   - for a scope without an environment, or a key of the config that is empty, . or ..: an error
//     that matches ErrInvalidConfig, and no request for the access request; without WithScope,
//     the lookup of the scope comes first;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     such as one that matches [ErrUnauthorized] when the token is not that of a login,
//     [ErrForbidden] when the tenant of the details is not that of the login, or [ErrNotFound]
//     for a config or a role that the environment does not have;
//   - for a reply in 200-299 that is not a JSON object of an access request: an Error that says
//     so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsService) CreateAccessRequest(ctx context.Context, session ElementsSession,
	create models.AccessRequestUserCreate,
) (*models.AccessRequestRead, error) {
	r, err := sessionRequest(opCreateSessionAccessRequest, session, create)
	return sessionDo[models.AccessRequestRead](ctx, s.client, r, err)
}

// ApproveAccessRequest approves the pending access request whose ID is accessRequestID, as the
// user of session, a reviewer of the request, with PUT
// {config}/access_requests/{access_request_id}/approve, and returns it as the API stores it,
// approved. The API assigns the role of the request to the user who filed it. An approval reads
// only the comment of review: the request holds ReviewerComment when it is set, and {} without
// it, and a review that sets Role is an error that matches [ErrInvalidConfig], with no request
// sent. A user may not approve a request that the user filed. The route is in early access, as
// [ElementsService] says.
//
// ApproveAccessRequest is sent with the token of session, in place of the API key; its client has
// an environment-level API key of the environment of the login, or a key of a wider level and
// [WithScope], as ElementsService says. Approving a request twice leaves it approved, so the call
// sends its request again after a 500, 502, 503 or 504 reply or a failed connection, as after a
// 429; when the first attempt approved the request and its reply was lost, the API answers the
// second with 403, as the request is no longer pending, so after an error that matches
// [ErrForbidden], [ElementsService.GetAccessRequest] tells whether the request is approved.
//
// ApproveAccessRequest returns an error, and no access request:
//
//   - for a token of session that [ElementsSession] does not allow, a key of its config or an
//     accessRequestID with a character that it does not allow, or a review that sets Role: an
//     error that matches [ErrInvalidConfig], and no request at all;
//   - for a scope without an environment, or a key of the config or an accessRequestID that is
//     empty, . or ..: an error that matches ErrInvalidConfig, and no request for the access
//     request; without WithScope, the lookup of the scope comes first;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     such as one that matches [ErrUnauthorized] when the token is not that of a login,
//     [ErrForbidden] when the user may not review the request, filed it, or the request is no
//     longer pending, or [ErrNotFound] when the environment has no such config or request;
//   - for a reply in 200-299 that is not a JSON object of an access request: an Error that says
//     so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsService) ApproveAccessRequest(ctx context.Context, session ElementsSession,
	accessRequestID string, review models.AccessRequestReview,
) (*models.AccessRequestApproved, error) {
	r, err := sessionRequest(opApproveSessionAccessRequest, session, review,
		accessRequestParam(accessRequestID))
	if err == nil && review.Role != "" {
		err = &configError{
			setting: opApproveSessionAccessRequest + ": AccessRequestReview",
			rule:    validate.AccessRequestApproveRole,
		}
	}
	return sessionDo[models.AccessRequestApproved](ctx, s.client, r, err)
}

// DenyAccessRequest denies the pending access request whose ID is accessRequestID, as the user of
// session, a reviewer of the request, with PUT {config}/access_requests/{access_request_id}/deny,
// and returns it as the API stores it, denied. The request holds the comment of review when it is
// set, and {} for the zero [models.AccessRequestReviewDeny]. A user may not deny a request that the
// user filed. The route is in early access, as [ElementsService] says.
//
// DenyAccessRequest is sent with the token of session, in place of the API key; its client has an
// environment-level API key of the environment of the login, or a key of a wider level and
// [WithScope], as ElementsService says. Denying a request twice leaves it denied, so the call sends
// its request again after a 500, 502, 503 or 504 reply or a failed connection, as after a 429;
// when the first attempt denied the request and its reply was lost, the API answers the second
// with 403, as the request is no longer pending, so after an error that matches [ErrForbidden],
// [ElementsService.GetAccessRequest] tells whether the request is denied.
//
// DenyAccessRequest returns an error, and no access request, as
// [ElementsService.ApproveAccessRequest] does for a review without Role.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsService) DenyAccessRequest(ctx context.Context, session ElementsSession,
	accessRequestID string, review models.AccessRequestReviewDeny,
) (*models.AccessRequestDenied, error) {
	r, err := sessionRequest(opDenySessionAccessRequest, session, review,
		accessRequestParam(accessRequestID))
	return sessionDo[models.AccessRequestDenied](ctx, s.client, r, err)
}

// CancelAccessRequest cancels the pending access request whose ID is accessRequestID, as the user
// of session, the user who filed it, with PUT {config}/access_requests/{access_request_id}/cancel,
// and returns it as the API stores it, canceled. The request has no body. A user at LEVEL_1,
// LEVEL_2 or LEVEL_3 of the config may cancel a request of the user's own. The route is in early
// access, as [ElementsService] says.
//
// CancelAccessRequest is sent with the token of session, in place of the API key; its client has
// an environment-level API key of the environment of the login, or a key of a wider level and
// [WithScope], as ElementsService says. Canceling a request twice leaves it canceled, so the call
// sends its request again after a 500, 502, 503 or 504 reply or a failed connection, as after a
// 429; when the first attempt canceled the request and its reply was lost, the API answers the
// second with 403, as the request is no longer pending, so after an error that matches
// [ErrForbidden], [ElementsService.ListAccessRequests] tells whether the request is canceled, as
// the user who filed it may not be able to get it.
//
// CancelAccessRequest returns an error, and no access request, as
// [ElementsService.DenyAccessRequest] does, such as one that matches [ErrForbidden] when the user
// did not file the request, the request is no longer pending, or the user's permission level in
// the config is LEVEL_4 or none.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsService) CancelAccessRequest(ctx context.Context, session ElementsSession,
	accessRequestID string,
) (*models.AccessRequestCanceled, error) {
	r, err := sessionRequest(opCancelSessionAccessRequest, session, nil,
		accessRequestParam(accessRequestID))
	return sessionDo[models.AccessRequestCanceled](ctx, s.client, r, err)
}

// UpdateAccessRequestReviewer changes the pending access request whose ID is accessRequestID, as
// the user of session, a reviewer of the request, with PATCH
// {config}/access_requests/{access_request_id}/reviewer, and returns it as the API stores it,
// still pending: the role that it asks for becomes the role of review when Role is set, and its
// reviewer's comment becomes that of review. The request holds the fields of review that are set,
// and {} for the zero [models.AccessRequestReview]. The user must be able to review the request for
// its role and for the role of review. At the time of this release, a change of the role leaves the
// request without the config that it was filed through: the ElementConfigID of the reply is empty,
// and [AccessRequestsService.List], which lists the requests filed through a config, no longer
// lists the request, while [ElementsService.ListAccessRequests] still does. The route is in early
// access, as [ElementsService] says.
//
// UpdateAccessRequestReviewer is sent with the token of session, in place of the API key; its
// client has an environment-level API key of the environment of the login, or a key of a wider
// level and [WithScope], as ElementsService says. Sending the same change twice leaves the request
// as sending it once does, so the call sends its request again after a 500, 502, 503 or 504 reply
// or a failed connection, as after a 429.
//
// UpdateAccessRequestReviewer returns an error, and no access request, as
// [ElementsService.DenyAccessRequest] does, such as one that matches [ErrNotFound] for a role of
// review that the environment does not have.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsService) UpdateAccessRequestReviewer(ctx context.Context,
	session ElementsSession, accessRequestID string, review models.AccessRequestReview,
) (*models.AccessRequestRead, error) {
	r, err := sessionRequest(opUpdateSessionAccessRequestReviewer, session, review,
		accessRequestParam(accessRequestID))
	return sessionDo[models.AccessRequestRead](ctx, s.client, r, err)
}

package permit

import (
	"context"
	"iter"

	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// The IDs of the operations of the access requests that a call makes with the client's API key,
// as a user of a tenant.
const (
	opListAccessRequests          = "list_access_requests"
	opCreateAccessRequest         = "create_access_request"
	opGetAccessRequest            = "get_access_request"
	opApproveAccessRequest        = "approve_access_request"
	opDenyAccessRequest           = "deny_access_request"
	opCancelAccessRequest         = "cancel_access_request"
	opUpdateAccessRequestReviewer = "update_access_request_reviewer"
)

// ElementsUser names the user that a call of [AccessRequestsService] acts as: the user, the
// tenant that the user acts in, and the config of Permit Elements that the access requests are
// filed through, each by its key or its ID. Any user in the tenant may file a request. The API
// decides who sees which requests, and who may review one, from the user's roles in the tenant and
// the permission levels that the config gives those roles, as the component of the config would
// for that user.
//
// Each field is a UUID, or a key made only of ASCII letters, digits and the characters | @ + - .
// and _, other than . and ..; the call sends it as one segment of the path. A value with any other
// character, such as a / or a space, could make the request name another user, tenant or config,
// so the call returns an error that matches [ErrInvalidConfig] and sends no request. Name an
// object whose key holds another character by its ID.
type ElementsUser struct {
	// ElementsConfigKey is the key or the ID of the config of Permit Elements that the requests
	// are filed through, such as one of the type [models.ElementsTypeApprovalFlow].
	ElementsConfigKey string

	// UserKey is the key or the ID of the user that the call acts as.
	UserKey string

	// TenantKey is the key or the ID of the tenant that the user acts in. The user must be in the
	// tenant, with a role or without one, as [TenantsService.AddUser] adds it.
	TenantKey string
}

// AccessRequestsListOptions are the page and the filters of [AccessRequestsService.List] and
// [AccessRequestsService.All]. Each filter that is set keeps only the access requests that match
// it, and the call sends it, as it is given, in the query parameter that its doc comment names. A
// filter that is not set, as each is in the zero AccessRequestsListOptions, is not sent.
type AccessRequestsListOptions struct {
	// ListOptions picks the page and the number of access requests on it, sent in page and
	// per_page. With a PerPage of 0, List leaves the number to the API, which gives 30, and All
	// asks for 100, the most that the API gives.
	ListOptions

	// Status keeps the requests with this status, such as [models.RequestStatusPending], sent
	// in the query parameter status. Empty keeps the requests of every status.
	Status models.RequestStatus

	// Role keeps the requests for the role with this key or ID, sent in the query parameter
	// role. Empty keeps the requests for every role.
	Role string

	// Resource keeps the requests for a role on the resource with this key or ID, sent in the
	// query parameter resource. Empty keeps the requests for every resource.
	Resource string

	// ResourceInstance keeps the requests for a role on the resource instance with this key or
	// ID, sent in the query parameter resource_instance_id: the key of the instance alone, such
	// as readme, not document:readme. The API requires it for a config of resource instances,
	// and ignores it for a config of tenants. Empty leaves it out.
	ResourceInstance string
}

// AccessRequestsService files, lists, reads and reviews the access requests of an environment, as
// a user of a tenant, with the client's API key; [Client.AccessRequests] holds it. An access
// request asks for a role in a tenant, or, through a config of Permit Elements of resource
// instances, a role on one resource instance. A user files it through a config of Permit
// Elements. While it is pending, the user who filed it can cancel it, as
// [AccessRequestsService.Cancel] says, and a reviewer can deny it or approve it; an approval
// assigns the role to the user who filed it.
//
// Early access: the API's spec marks the routes of the access requests as early access (EAP), so
// the API may change them before they are generally available, and a call that the API no longer
// accepts returns the API's error.
//
// Each method takes the [ElementsUser] that it acts as, and the API answers as the component of
// the config would for that user: 401 when the environment has no such user or tenant, or the
// user is not in the tenant; that 401 is about the user of the path, not the API key; 403
// when the permission level of the user's roles in the config does not let the user do what the
// call asks; and 404 when the environment has no such config. Each value of the ElementsUser, and
// the ID of an access request, is a key or an ID that the method checks, as ElementsUser says,
// before it sends anything. The calls that a user who logged in to Elements makes with the session
// of Elements are not in this service.
//
// Each route is under the route of the access requests of an ElementsUser, which the methods
// write as {requests}:
//
//	{requests} = /v2/facts/{proj_id}/{env_id}/access_requests/
//	             {elements_config_id}/user/{user_id}/tenant/{tenant_id}
//
// The client sends them to the API in both modes: a client with [WithFactsViaPDP] sends them to
// the API too, with the project and the environment of its scope, and never to the PDP, and no
// call waits for sync.
//
// Its calls act on the environment of the client's scope, whose project and environment fill the
// route: those that [WithScope] gives, or else those of the client's API key, which the first call
// that needs them looks up once, as [Client.Scope] says. A scope without an environment, such as
// that of a project-level API key without WithScope, is an error that matches [ErrInvalidConfig],
// and the call sends no request for its operation. Each method is sent with an environment-level
// API key of the environment, or with a key of a wider level and WithScope.
type AccessRequestsService struct {
	client *Client
}

// accessRequestKeyByte reports whether c may be in a key or an ID that names an access request
// or whom a call acts as: an ASCII letter or digit, or one of | @ + - . and _.
func accessRequestKeyByte(c byte) bool {
	switch {
	case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		return true
	default:
		return c == '|' || c == '@' || c == '+' || c == '-' || c == '.' || c == '_'
	}
}

// accessRequestRequest returns the request of the operation op as user, with the extra params
// after those of user, such as the ID of an access request. It returns an error that matches
// ErrInvalidConfig, and names the placeholder of the route, when a value holds a character that
// accessRequestKeyByte does not allow; an empty value, . and .. are left to the rules of the path.
func accessRequestRequest(op string, user ElementsUser, extra ...string) (request, error) {
	params := append([]string{user.ElementsConfigKey, user.UserKey, user.TenantKey}, extra...)
	names := []string{"elements_config_id", "user_id", "tenant_id", "access_request_id"}
	if err := checkKeyBytes(op, names, params); err != nil {
		return request{}, err
	}
	return request{op: op, target: apiTarget, params: params}, nil
}

// checkKeyBytes returns an error that matches ErrInvalidConfig, and names the placeholder of the
// route of op, names[i], for the first of values, values[i], that holds a character that
// accessRequestKeyByte does not allow, or nil when none does.
func checkKeyBytes(op string, names, values []string) error {
	for i, value := range values {
		for j := range len(value) {
			if !accessRequestKeyByte(value[j]) {
				return &configError{
					setting: op + ": {" + names[i] + "}",
					rule:    validate.PathSegmentCharacters,
				}
			}
		}
	}
	return nil
}

// accessRequestCall makes the call of op as user, with the extra params and the body, in the
// environment of the client's scope, and returns the access request of its reply, a T.
func accessRequestCall[T any](ctx context.Context, s *AccessRequestsService, op string,
	user ElementsUser, body any, extra ...string,
) (*T, error) {
	if err := s.client.checkOpen(); err != nil {
		return nil, err
	}
	r, err := accessRequestRequest(op, user, extra...)
	if err != nil {
		return nil, err
	}
	r.body = body
	if r, err = s.client.inScope(ctx, r); err != nil {
		return nil, err
	}
	return do[T](ctx, s.client, r)
}

// accessRequestsListRequest returns the request of a list of the access requests as user, with
// the filters of opts, and the page that opts asks for. A nil opts is the zero
// AccessRequestsListOptions. The request holds copies of the values of opts, so a later change to
// opts does not change it.
func accessRequestsListRequest(user ElementsUser, opts *AccessRequestsListOptions,
) (request, ListOptions, error) {
	r, err := accessRequestRequest(opListAccessRequests, user)
	if err != nil {
		return request{}, ListOptions{}, err
	}
	var o AccessRequestsListOptions
	if opts != nil {
		o = *opts
	}
	query := &wire.Query{}
	for _, filter := range []struct{ name, value string }{
		{"status", string(o.Status)},
		{"role", o.Role},
		{"resource", o.Resource},
		{"resource_instance_id", o.ResourceInstance},
	} {
		if filter.value != "" {
			query.AddString(filter.name, &filter.value)
		}
	}
	r.query = query
	return r, o.ListOptions, nil
}

// List returns one page of the access requests filed through the config of user that the user may
// see, those that match each filter of opts, in the order of the API's reply, with GET {requests}.
// A user whose permission level in the config lets the user review requests sees every request
// filed through it; another user sees at most the requests that the user filed. A nil opts, like
// the zero AccessRequestsListOptions, asks for the first page of the requests, with the API's
// default of 30 requests on it; the API gives at most 100 on a page. The page holds the counts that
// the reply reports. [AccessRequestsService.All] reads every page. The route is in early access, as
// [AccessRequestsService] says.
//
// List is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as [AccessRequestsService] says. The call changes nothing, so it sends its request
// again after a 500, 502, 503 or 504 reply or a failed connection, as after a 429.
//
// List returns every failure as an error, and never a page with it:
//
//   - a value of user with a character that [ElementsUser] does not allow: an error that matches
//     [ErrInvalidConfig], and no request at all;
//   - a scope without an environment, a value of user that is empty, . or .., or a Page or a
//     PerPage less than zero: an error that matches ErrInvalidConfig, and no request for the
//     list; without WithScope, the lookup of the scope comes first;
//   - a reply with an error status, such as 404 for a config, a role or a resource that the
//     environment does not have, 422 for a PerPage above 100, or 401 when the environment has no
//     such user or tenant, or the user is not in the tenant, a 401 that is about the user of
//     the path, not the API key: an [Error] with the status and the body of the reply;
//   - a reply in 200-299 that is not the paginated JSON object of access requests: an Error that
//     says so;
//   - a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *AccessRequestsService) List(ctx context.Context, user ElementsUser,
	opts *AccessRequestsListOptions,
) (*Page[models.AccessRequestList], error) {
	if err := s.client.checkOpen(); err != nil {
		return nil, err
	}
	r, page, err := accessRequestsListRequest(user, opts)
	if err != nil {
		return nil, err
	}
	if r, err = s.client.inScope(ctx, r); err != nil {
		return nil, err
	}
	return listPage[models.AccessRequestList](ctx, s.client, r, pageShape, page)
}

// All returns an iterator over the access requests filed through the config of user that the
// user may see, those that match each filter of opts, for a range loop. It reads the pages in
// turn, as [AccessRequestsService.List] reads one, from the page of opts.Page on, or the first,
// each of opts.PerPage requests, or else of 100, the most that the API gives on a page. It stops
// after the first page without requests, or, when the loop started at the first page, after the
// page that the total_count of its reply shows to be the last, and never because a page holds
// fewer requests than it asked for. It yields nothing from a page that holds the same items as the
// page before it, and it stops at the second such page in a row, which is how a route that ignores
// the page number answers. It asks for the next page only when the loop wants a request past the
// last of a page, so a loop that stops early sends no other request. It reads user and opts when
// it is called: a later change to opts does not change the iterator. Each loop over the iterator
// reads the requests again, from the first page that opts asks for. The pages are requests of
// their own, so a request filed or reviewed during a loop can move the others from one page to the
// next. The route is in early access, as [AccessRequestsService] says.
//
// All is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as List is; each loop gets the scope as List does before its first page. Each
// page is a call of its own, with its own timeout and retries. When user, the scope or a page
// fails, with one of the errors that List returns, the iterator yields its error once, with the
// zero AccessRequestList, and stops. After [Client.Close], it yields an error that matches
// [ErrClosed] and sends no request.
func (s *AccessRequestsService) All(ctx context.Context, user ElementsUser,
	opts *AccessRequestsListOptions,
) iter.Seq2[models.AccessRequestList, error] {
	r, page, built := accessRequestsListRequest(user, opts)
	if built != nil {
		return func(yield func(models.AccessRequestList, error) bool) {
			err := s.client.checkOpen()
			if err == nil {
				err = built
			}
			yield(models.AccessRequestList{}, err)
		}
	}
	return allInScope[models.AccessRequestList](ctx, s.client, r, pageShape, page)
}

// Get returns the access request whose ID is accessRequestID to a user who may review it, with
// GET {requests}/{access_request_id}: the API answers 403 to any other user, the user who filed
// the request too. The route is in early access, as [AccessRequestsService] says.
//
// Get is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as [AccessRequestsService] says. The call changes nothing, so it sends its request
// again after a 500, 502, 503 or 504 reply or a failed connection, as after a 429.
//
// Get returns an error, and no access request:
//
//   - for a value of user, or an accessRequestID, with a character that [ElementsUser] does not
//     allow: an error that matches [ErrInvalidConfig], and no request at all;
//   - for a scope without an environment, or a value of user or an accessRequestID that is
//     empty, . or ..: an error that matches ErrInvalidConfig, and no request for the access
//     request; without WithScope, the lookup of the scope comes first;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     such as one that matches [ErrForbidden] when the user may not review the request,
//     [ErrNotFound] when the environment has no such config or request, or [ErrUnauthorized]
//     when the environment has no such user or tenant, or the user is not in the tenant, a
//     401 that is about the user of the path, not the API key;
//   - for a reply in 200-299 that is not a JSON object of an access request: an Error that says
//     so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *AccessRequestsService) Get(ctx context.Context, user ElementsUser,
	accessRequestID string,
) (*models.AccessRequestRead, error) {
	return accessRequestCall[models.AccessRequestRead](ctx, s, opGetAccessRequest, user, nil,
		accessRequestID)
}

// Create files an access request as user, through the config of user, with POST {requests}, and
// returns it as the API stores it, pending, with its ID. The request holds the details of create,
// and its reason when it is set, as [models.AccessRequestUserCreate] says. The tenant of the
// details must be the tenant of user. The route is in early access, as [AccessRequestsService]
// says.
//
// Create is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as [AccessRequestsService] says. It is sent again only after a 429, which the API
// did not act on: after a 500, 502, 503 or 504 reply or a failed connection, the API may have
// filed the request, so Create returns that error, and [AccessRequestsService.List] with the
// status pending tells whether the request exists.
//
// Create returns an error, and no access request:
//
//   - for a value of user with a character that [ElementsUser] does not allow: an error that
//     matches [ErrInvalidConfig], and no request at all;
//   - for a scope without an environment, or a value of user that is empty, . or ..: an error
//     that matches ErrInvalidConfig, and no request for the access request; without WithScope,
//     the lookup of the scope comes first;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     such as one that matches [ErrForbidden] when the tenant of the details is not that of user,
//     [ErrConflict] when the user has the same request pending already, or [ErrNotFound] for a
//     config or a role that the environment does not have;
//   - for a reply in 200-299 that is not a JSON object of an access request: an Error that says
//     so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *AccessRequestsService) Create(ctx context.Context, user ElementsUser,
	create models.AccessRequestUserCreate,
) (*models.AccessRequestRead, error) {
	return accessRequestCall[models.AccessRequestRead](ctx, s, opCreateAccessRequest, user,
		create)
}

// Approve approves the pending access request whose ID is accessRequestID, as user, a reviewer of
// the config of user, with PUT {requests}/{access_request_id}/approve, and returns it as the API
// stores it, approved. The API assigns the role of the request to the user who filed it. An
// approval reads only the comment of review: the request holds ReviewerComment when it is set,
// and {} without it, and a review that sets Role is an error that matches [ErrInvalidConfig],
// with no request sent. A user may not approve a request that the user filed. The route is in
// early access, as [AccessRequestsService] says.
//
// Approve is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as [AccessRequestsService] says. Approving a request twice leaves it approved, so
// the call sends its request again after a 500, 502, 503 or 504 reply or a failed connection, as
// after a 429; when the first attempt approved the request and its reply was lost, the API
// answers the second with 403, as the request is no longer pending, so after an error that
// matches [ErrForbidden], [AccessRequestsService.Get] tells whether the request is approved.
//
// Approve returns an error, and no access request:
//
//   - for a value of user, or an accessRequestID, with a character that [ElementsUser] does not
//     allow, or for a review that sets Role: an error that matches [ErrInvalidConfig], and no
//     request at all;
//   - for a scope without an environment, or a value of user or an accessRequestID that is
//     empty, . or ..: an error that matches ErrInvalidConfig, and no request for the access
//     request; without WithScope, the lookup of the scope comes first;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     such as one that matches [ErrForbidden] when the user may not review the request, filed
//     it, or the request is no longer pending, or [ErrNotFound] when the environment has no such
//     request;
//   - for a reply in 200-299 that is not a JSON object of an access request: an Error that says
//     so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *AccessRequestsService) Approve(ctx context.Context, user ElementsUser,
	accessRequestID string, review models.AccessRequestReview,
) (*models.AccessRequestApproved, error) {
	if err := s.client.checkOpen(); err != nil {
		return nil, err
	}
	if review.Role != "" {
		return nil, &configError{
			setting: opApproveAccessRequest + ": AccessRequestReview",
			rule:    validate.AccessRequestApproveRole,
		}
	}
	return accessRequestCall[models.AccessRequestApproved](ctx, s, opApproveAccessRequest, user,
		review, accessRequestID)
}

// Deny denies the pending access request whose ID is accessRequestID, as user, a reviewer of the
// config of user, with PUT {requests}/{access_request_id}/deny, and returns it as the API stores
// it, denied. The request holds the comment of review when it is set, and {} for the zero
// [models.AccessRequestReviewDeny]. A user may not deny a request that the user filed. The route is
// in early access, as [AccessRequestsService] says.
//
// Deny is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as [AccessRequestsService] says. Denying a request twice leaves it denied, so the
// call sends its request again after a 500, 502, 503 or 504 reply or a failed connection, as
// after a 429; when the first attempt denied the request and its reply was lost, the API answers
// the second with 403, as the request is no longer pending, so after an error that matches
// [ErrForbidden], [AccessRequestsService.Get] tells whether the request is denied.
//
// Deny returns an error, and no access request, as [AccessRequestsService.Approve] does for a
// review without Role.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *AccessRequestsService) Deny(ctx context.Context, user ElementsUser,
	accessRequestID string, review models.AccessRequestReviewDeny,
) (*models.AccessRequestDenied, error) {
	return accessRequestCall[models.AccessRequestDenied](ctx, s, opDenyAccessRequest, user,
		review, accessRequestID)
}

// Cancel cancels the pending access request whose ID is accessRequestID, as user, the user who
// filed it, with PUT {requests}/{access_request_id}/cancel, and returns it as the API stores it,
// canceled. The request has no body. The route is in early access, as [AccessRequestsService] says.
//
// At the time of this release, the API takes the call only for a user at LEVEL_1 or LEVEL_2 of the
// config: it answers 403 to any other user, also for a request that the user filed. A user at
// LEVEL_3 can cancel a request with [ElementsService.CancelAccessRequest], after a login.
//
// Cancel is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as [AccessRequestsService] says. Canceling a request twice leaves it canceled, so
// the call sends its request again after a 500, 502, 503 or 504 reply or a failed connection, as
// after a 429; when the first attempt canceled the request and its reply was lost, the API
// answers the second with 403, as the request is no longer pending, so after an error that
// matches [ErrForbidden], [AccessRequestsService.List] tells whether the request is canceled, as
// the user who filed it may not be able to get it.
//
// Cancel returns an error, and no access request, as [AccessRequestsService.Deny] does, such as
// one that matches [ErrForbidden] when user did not file the request, the permission level of user
// does not let user cancel it, or the request is no longer pending.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *AccessRequestsService) Cancel(ctx context.Context, user ElementsUser,
	accessRequestID string,
) (*models.AccessRequestCanceled, error) {
	return accessRequestCall[models.AccessRequestCanceled](ctx, s, opCancelAccessRequest, user,
		nil, accessRequestID)
}

// UpdateReviewer changes the review of the pending access request whose ID is accessRequestID, as
// user, a reviewer of the config of user, with PATCH {requests}/{access_request_id}/reviewer, such
// as the role that it asks for, and returns it as the API stores it. The request holds the fields
// of review that are set, and {} for the zero [models.AccessRequestReview]. The route is in early
// access, as [AccessRequestsService] says.
//
// At the time of this release, the API refuses the call with an API key: it answers 403 to every
// user, whatever the permission level of the user's roles in the config, and changes nothing, so
// UpdateReviewer returns an error that matches [ErrForbidden]. A call that the API accepts returns
// the request as the API stores it, still pending.
//
// UpdateReviewer is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as [AccessRequestsService] says. Sending the same change twice leaves the request
// as sending it once does, so the call sends its request again after a 500, 502, 503 or 504 reply
// or a failed connection, as after a 429.
//
// UpdateReviewer returns an error, and no access request, as [AccessRequestsService.Deny] does.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *AccessRequestsService) UpdateReviewer(ctx context.Context, user ElementsUser,
	accessRequestID string, review models.AccessRequestReview,
) (*models.AccessRequestRead, error) {
	return accessRequestCall[models.AccessRequestRead](ctx, s, opUpdateAccessRequestReviewer,
		user, review, accessRequestID)
}

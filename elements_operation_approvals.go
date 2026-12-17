package permit

import (
	"context"
	"iter"

	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// The IDs of the operations of the operation approvals that a call makes as the user of a login of
// Permit Elements.
const (
	opListOperationApprovals          = "list_operation_approvals"
	opCreateOperationApproval         = "create_operation_approval"
	opGetOperationApproval            = "get_operation_approval"
	opApproveOperationApproval        = "approve_operation_approval"
	opDenyOperationApproval           = "deny_operation_approval"
	opCancelOperationApproval         = "cancel_operation_approval"
	opUpdateOperationApprovalReviewer = "update_operation_approval_reviewer"
)

// OperationApprovalsListOptions are the page and the filters of
// [ElementsService.ListOperationApprovals] and [ElementsService.AllOperationApprovals]. Each
// filter that is set keeps only the operation approvals that match it, and the call sends it, as
// it is given, in the query parameter that its doc comment names. A filter that is not set, as
// each is in the zero OperationApprovalsListOptions, is not sent.
type OperationApprovalsListOptions struct {
	// ListOptions picks the page and the number of operation approvals on it, sent in page and
	// per_page. With a PerPage of 0, ListOperationApprovals leaves the number to the API, which
	// gives 30, and AllOperationApprovals asks for 100, the most that the API gives.
	ListOptions

	// Status keeps the approvals with this status, such as [models.RequestStatusPending], sent in
	// the query parameter status. Empty keeps the approvals of every status.
	Status models.RequestStatus

	// Resource keeps the approvals of an operation on an instance of the resource with this key or
	// ID, sent in the query parameter resource. Empty keeps the approvals of every resource.
	Resource string

	// ResourceInstance keeps the approvals of an operation on the resource instance with this key
	// or ID, sent in the query parameter resource_instance. Empty keeps the approvals of every
	// instance.
	ResourceInstance string
}

// operationApprovalsListRequest returns the request of a list of the operation approvals as
// session, with the filters of opts, and the page that opts asks for. A nil opts is the zero
// OperationApprovalsListOptions. The request holds copies of the values of opts, so a later
// change to opts does not change it.
func operationApprovalsListRequest(session ElementsSession, opts *OperationApprovalsListOptions,
) (request, ListOptions, error) {
	var o OperationApprovalsListOptions
	if opts != nil {
		o = *opts
	}
	r, err := sessionRequest(opListOperationApprovals, session, nil)
	if err != nil {
		return request{}, ListOptions{}, err
	}
	r.query = &wire.Query{}
	addFilters(r.query, param{"status", string(o.Status)}, param{"resource", o.Resource},
		param{"resource_instance", o.ResourceInstance})
	return r, o.ListOptions, nil
}

// operationApprovalParam returns the path parameter of the operation approval whose ID is id.
func operationApprovalParam(id string) param {
	return param{name: "operation_approval_id", value: id}
}

// ListOperationApprovals returns one page of the operation approvals of the tenant of the login of
// session that its user may review, those that match each filter of opts, in the order of the
// API's reply, with GET {config}/operation_approval. A user may review an approval of an
// operation on a resource instance when the user has the role _Reviewer_ of its resource on the
// instance, and that role grants the action review of the resource. When the API creates a config
// of the type [models.ElementsTypeOperationApproval] whose settings name the resource, it adds the
// actions operate, review, approve and deny that the resource lacks, and the roles _Reviewer_ and
// _Approved_ of the resource. At the time of this release it adds a role only when no resource of
// the environment has a role with that key yet, so create the two roles of a second resource
// yourself: _Reviewer_ with the actions review, approve and deny, and _Approved_ with the action
// operate. Each approval holds the email address and the names of its requester and the keys of its
// resource and of its resource instance. At the time of this release, the API counts in total_count
// the approvals of the tenant that match the filters, cuts them into pages, and only then leaves
// out of each page those that the user may not review: a page can hold fewer approvals than it
// asked for, or none, while a later page holds more. A nil opts, like the zero
// OperationApprovalsListOptions, asks for the first page, with the API's default of 30 approvals on
// it; the API gives at most 100 on a page. The page holds the counts that the reply reports.
// [ElementsService.AllOperationApprovals] reads every page. The route is in early access, as
// [ElementsService] says.
//
// ListOperationApprovals is sent with the token of session, in place of the API key; its client
// has an environment-level API key of the environment of the login, or a key of a wider level and
// [WithScope], as ElementsService says. The call changes nothing, so it sends its request again
// after a 500, 502, 503 or 504 reply or a failed connection, as after a 429.
//
// ListOperationApprovals returns every failure as an error, and never a page with it:
//
//   - a token of session that [ElementsSession] does not allow, or a key of its config with a
//     character that it does not allow: an error that matches [ErrInvalidConfig], and no request
//     at all;
//   - a scope without an environment, a key of the config that is empty, . or .., or a Page or a
//     PerPage less than zero: an error that matches ErrInvalidConfig, and no request for the
//     list; without WithScope, the lookup of the scope comes first;
//   - a reply with an error status: an [Error] with the status and the body of the reply, such
//     as one that matches [ErrUnauthorized] when the token is not that of a login, or
//     [ErrNotFound] for a config that the environment does not have, or a resource or a resource
//     instance of a filter that it does not have; or 422 for a PerPage above 100;
//   - a reply in 200-299 that is not the paginated JSON object of operation approvals: an Error
//     that says so;
//   - a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsService) ListOperationApprovals(ctx context.Context, session ElementsSession,
	opts *OperationApprovalsListOptions,
) (*Page[models.OperationApprovalList], error) {
	r, page, err := operationApprovalsListRequest(session, opts)
	return sessionPage[models.OperationApprovalList](ctx, s.client, r, page, err)
}

// AllOperationApprovals returns an iterator over the operation approvals of the tenant of the
// login of session that its user may review, those that match each filter of opts, for a range
// loop. It reads the pages in turn, as [ElementsService.ListOperationApprovals] reads one, from
// the page of opts.Page on, or the first, each of opts.PerPage approvals, or else of 100, the most
// that the API gives on a page. It stops after the page whose number times its size reaches the
// total_count of its reply, and reads on past a page without approvals before it, as
// ListOperationApprovals says that such a page can be inside the count; for a reply without a
// total_count it stops after the first page without approvals. It never stops because a page holds
// fewer approvals than it asked for. It yields nothing from a page that holds the same items as the
// page before it, and it stops at the second such page in a row, which is how a route that ignores
// the page number answers. It asks for the next page only when the loop wants an approval past the
// last of a page, so a loop that stops early sends no other request. It reads session and opts when
// it is called: a later change to opts does not change the iterator. Each loop over the iterator
// reads the approvals again, from the first page that opts asks for. The pages are requests of
// their own, so an approval filed or reviewed during a loop can move the others from one page to
// the next. The route is in early access, as [ElementsService] says.
//
// AllOperationApprovals is sent with the token of session, as ListOperationApprovals is, with an
// environment-level API key of the environment of the login, or a key of a wider level and
// [WithScope], for the scope; each loop gets the scope as ListOperationApprovals does before its
// first page. Each page is a call of its own, with its own timeout and retries. When session, the
// scope or a page fails, with one of the errors that ListOperationApprovals returns, the iterator
// yields its error once, with the zero OperationApprovalList, and stops. The iterator holds the
// token until it is no longer used. After [Client.Close], it yields an error that matches
// [ErrClosed] and sends no request.
func (s *ElementsService) AllOperationApprovals(ctx context.Context, session ElementsSession,
	opts *OperationApprovalsListOptions,
) iter.Seq2[models.OperationApprovalList, error] {
	r, page, err := operationApprovalsListRequest(session, opts)
	return sessionAll[models.OperationApprovalList](ctx, s.client, r, page, err)
}

// GetOperationApproval returns the operation approval whose ID is operationApprovalID to the user
// of session when the user filed it or may review it, as [ElementsService.ListOperationApprovals]
// says, with GET {config}/operation_approval/{operation_approval_id}: the API answers 403 to any
// other user. The route is in early access, as [ElementsService] says.
//
// GetOperationApproval is sent with the token of session, in place of the API key; its client has
// an environment-level API key of the environment of the login, or a key of a wider level and
// [WithScope], as ElementsService says. The call changes nothing, so it sends its request again
// after a 500, 502, 503 or 504 reply or a failed connection, as after a 429.
//
// GetOperationApproval returns an error, and no operation approval:
//
//   - for a token of session that [ElementsSession] does not allow, or a key of its config or an
//     operationApprovalID with a character that it does not allow: an error that matches
//     [ErrInvalidConfig], and no request at all;
//   - for a scope without an environment, or a key of the config or an operationApprovalID that
//     is empty, . or ..: an error that matches ErrInvalidConfig, and no request for the
//     approval; without WithScope, the lookup of the scope comes first;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     such as one that matches [ErrUnauthorized] when the token is not that of a login,
//     [ErrForbidden] when the user neither filed the approval nor may review it, or [ErrNotFound]
//     when the environment has no such config or approval;
//   - for a reply in 200-299 that is not a JSON object of an operation approval: an Error that
//     says so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsService) GetOperationApproval(ctx context.Context, session ElementsSession,
	operationApprovalID string,
) (*models.OperationApprovalRead, error) {
	r, err := sessionRequest(opGetOperationApproval, session, nil,
		operationApprovalParam(operationApprovalID))
	return sessionDo[models.OperationApprovalRead](ctx, s.client, r, err)
}

// CreateOperationApproval files an operation approval as the user of session, through its config,
// with POST {config}/operation_approval, and returns it as the API stores it, pending, with its
// ID. The request holds the details of create, and its reason when it is set, as
// [models.OperationApprovalUserCreate] says: the API finds the resource instance of the details
// by its key or its ID in the resource, and creates it in the tenant of the details when the
// resource has no such instance, with a key of its own when the details name none. Give the tenant
// of the login as the Tenant of the details: an approval is listed to the logins of its tenant, and
// decided by them. The route is in early access, as [ElementsService] says.
//
// CreateOperationApproval is sent with the token of session, in place of the API key; its client
// has an environment-level API key of the environment of the login, or a key of a wider level and
// [WithScope], as ElementsService says. It is sent again only after a 429, which the API did not
// act on: after a 500, 502, 503 or 504 reply or a failed connection, the API may have filed the
// approval, so CreateOperationApproval returns that error, and
// [ElementsService.ListOperationApprovals] of a reviewer, with the status pending, tells whether
// the approval exists.
//
// CreateOperationApproval returns an error, and no operation approval:
//
//   - for a token of session that [ElementsSession] does not allow, or a key of its config with a
//     character that it does not allow: an error that matches [ErrInvalidConfig], and no request
//     at all;
//   - for a scope without an environment, or a key of the config that is empty, . or ..: an error
//     that matches ErrInvalidConfig, and no request for the approval; without WithScope, the
//     lookup of the scope comes first;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     such as one that matches [ErrUnauthorized] when the token is not that of a login,
//     [ErrConflict] when the user has the same approval pending already, or [ErrNotFound] for a
//     config, a resource or a tenant that the environment does not have;
//   - for a reply in 200-299 that is not a JSON object of an operation approval: an Error that
//     says so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsService) CreateOperationApproval(ctx context.Context, session ElementsSession,
	create models.OperationApprovalUserCreate,
) (*models.OperationApprovalRead, error) {
	r, err := sessionRequest(opCreateOperationApproval, session, create)
	return sessionDo[models.OperationApprovalRead](ctx, s.client, r, err)
}

// ApproveOperationApproval approves the pending operation approval whose ID is
// operationApprovalID, as the user of session, a reviewer of the approval whose role _Reviewer_
// also grants the action approve of the resource, with PUT
// {config}/operation_approval/{operation_approval_id}/approve, and returns it as the API stores
// it, approved. The API assigns the role _Approved_ of the resource on the resource instance to
// the user who filed the approval, in its tenant. The request holds the comment of review when it
// is set, and {} for the zero [models.OperationApprovalReview]. A user may not approve an approval
// that the user filed. The route is in early access, as [ElementsService] says.
//
// ApproveOperationApproval is sent with the token of session, in place of the API key; its client
// has an environment-level API key of the environment of the login, or a key of a wider level and
// [WithScope], as ElementsService says. Approving an approval twice leaves it approved, so the
// call sends its request again after a 500, 502, 503 or 504 reply or a failed connection, as after
// a 429; when the first attempt approved it and its reply was lost, the API answers the second with
// 403, as the approval is no longer pending, so after an error that matches [ErrForbidden],
// [ElementsService.GetOperationApproval] tells whether the approval is approved.
//
// ApproveOperationApproval returns an error, and no operation approval:
//
//   - for a token of session that [ElementsSession] does not allow, or a key of its config or an
//     operationApprovalID with a character that it does not allow: an error that matches
//     [ErrInvalidConfig], and no request at all;
//   - for a scope without an environment, or a key of the config or an operationApprovalID that
//     is empty, . or ..: an error that matches ErrInvalidConfig, and no request for the
//     approval; without WithScope, the lookup of the scope comes first;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     such as one that matches [ErrUnauthorized] when the token is not that of a login,
//     [ErrForbidden] when the user may not approve the approval, filed it, or the approval is no
//     longer pending, or when the user who filed it is not in its tenant, or [ErrNotFound]
//     when the environment has no such config or approval;
//   - for a reply in 200-299 that is not a JSON object of an operation approval: an Error that
//     says so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsService) ApproveOperationApproval(ctx context.Context, session ElementsSession,
	operationApprovalID string, review models.OperationApprovalReview,
) (*models.OperationApprovalApproved, error) {
	r, err := sessionRequest(opApproveOperationApproval, session, review,
		operationApprovalParam(operationApprovalID))
	return sessionDo[models.OperationApprovalApproved](ctx, s.client, r, err)
}

// DenyOperationApproval denies the pending operation approval whose ID is operationApprovalID, as
// the user of session, a reviewer of the approval whose role _Reviewer_ also grants the action
// deny of the resource, with PUT {config}/operation_approval/{operation_approval_id}/deny, and
// returns it as the API stores it, denied. The request holds the comment of review when it is set,
// and {} for the zero [models.OperationApprovalReview]. A user may not deny an approval that the
// user filed. The route is in early access, as [ElementsService] says.
//
// DenyOperationApproval is sent with the token of session, in place of the API key; its client has
// an environment-level API key of the environment of the login, or a key of a wider level and
// [WithScope], as ElementsService says. Denying an approval twice leaves it denied, so the call
// sends its request again after a 500, 502, 503 or 504 reply or a failed connection, as after a
// 429; when the first attempt denied it and its reply was lost, the API answers the second with
// 403, as the approval is no longer pending, so after an error that matches [ErrForbidden],
// [ElementsService.GetOperationApproval] tells whether the approval is denied.
//
// DenyOperationApproval returns an error, and no operation approval, as
// [ElementsService.ApproveOperationApproval] does, such as one that matches [ErrForbidden] when
// the user may not deny the approval, filed it, or the approval is no longer pending.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsService) DenyOperationApproval(ctx context.Context, session ElementsSession,
	operationApprovalID string, review models.OperationApprovalReview,
) (*models.OperationApprovalDenied, error) {
	r, err := sessionRequest(opDenyOperationApproval, session, review,
		operationApprovalParam(operationApprovalID))
	return sessionDo[models.OperationApprovalDenied](ctx, s.client, r, err)
}

// CancelOperationApproval cancels the pending operation approval whose ID is operationApprovalID,
// as the user of session, the user who filed it, with PUT
// {config}/operation_approval/{operation_approval_id}/cancel, and returns it as the API stores it,
// canceled. The request has no body. The route is in early access, as [ElementsService] says.
//
// CancelOperationApproval is sent with the token of session, in place of the API key; its client
// has an environment-level API key of the environment of the login, or a key of a wider level and
// [WithScope], as ElementsService says. Canceling an approval twice leaves it canceled, so the
// call sends its request again after a 500, 502, 503 or 504 reply or a failed connection, as after
// a 429; when the first attempt canceled it and its reply was lost, the API answers the second
// with 403, as the approval is no longer pending, so after an error that matches [ErrForbidden],
// [ElementsService.GetOperationApproval] tells whether the approval is canceled.
//
// CancelOperationApproval returns an error, and no operation approval, as
// [ElementsService.DenyOperationApproval] does, such as one that matches [ErrForbidden] when the
// user did not file the approval or the approval is no longer pending.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsService) CancelOperationApproval(ctx context.Context, session ElementsSession,
	operationApprovalID string,
) (*models.OperationApprovalCanceled, error) {
	r, err := sessionRequest(opCancelOperationApproval, session, nil,
		operationApprovalParam(operationApprovalID))
	return sessionDo[models.OperationApprovalCanceled](ctx, s.client, r, err)
}

// UpdateOperationApprovalReviewer sets the reviewer's comment of the pending operation approval
// whose ID is operationApprovalID, as the user of session, a reviewer of the approval, with PATCH
// {config}/operation_approval/{operation_approval_id}/reviewer, and returns it as the API stores
// it, still pending. The request holds the comment of review when it is set, and {} for the zero
// [models.OperationApprovalReview]. The route is in early access, as [ElementsService] says.
//
// UpdateOperationApprovalReviewer is sent with the token of session, in place of the API key; its
// client has an environment-level API key of the environment of the login, or a key of a wider
// level and [WithScope], as ElementsService says. Sending the same comment twice leaves the
// approval as sending it once does, so the call sends its request again after a 500, 502, 503 or
// 504 reply or a failed connection, as after a 429.
//
// UpdateOperationApprovalReviewer returns an error, and no operation approval, as
// [ElementsService.DenyOperationApproval] does, such as one that matches [ErrForbidden] when the
// user may not review the approval or the approval is no longer pending.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsService) UpdateOperationApprovalReviewer(ctx context.Context,
	session ElementsSession, operationApprovalID string, review models.OperationApprovalReview,
) (*models.OperationApprovalRead, error) {
	r, err := sessionRequest(opUpdateOperationApprovalReviewer, session, review,
		operationApprovalParam(operationApprovalID))
	return sessionDo[models.OperationApprovalRead](ctx, s.client, r, err)
}

package models

// RequestStatus is the status of an access request: pending until a reviewer approves or denies
// it, or the user who filed it cancels it. It is an open enum, as [AttributeType] describes.
type RequestStatus string

// The values of RequestStatus that this version of the SDK knows.
const (
	// RequestStatusPending is pending: no one has reviewed or canceled the request yet.
	RequestStatusPending RequestStatus = "pending"

	// RequestStatusApproved is approved: a reviewer approved the request, and the API gave the
	// requester the role that it asks for.
	RequestStatusApproved RequestStatus = "approved"

	// RequestStatusDenied is denied: a reviewer denied the request.
	RequestStatusDenied RequestStatus = "denied"

	// RequestStatusCanceled is canceled: the user who filed the request canceled it.
	RequestStatusCanceled RequestStatus = "canceled"
)

// Known reports whether s is one of the constants of RequestStatus, the values that this version
// of the SDK knows.
func (s RequestStatus) Known() bool {
	switch s {
	case RequestStatusPending, RequestStatusApproved, RequestStatusDenied,
		RequestStatusCanceled:
		return true
	default:
		return false
	}
}

// RequestType is the type of a request that a reviewer approves or denies, such as an access
// request. It is an open enum, as [AttributeType] describes.
type RequestType string

// The values of RequestType that this version of the SDK knows.
const (
	// RequestTypeAccessRequest is access_request, a request for a role.
	RequestTypeAccessRequest RequestType = "access_request"

	// RequestTypeOperationApproval is operation_approval, a request to approve an operation.
	RequestTypeOperationApproval RequestType = "operation_approval"
)

// Known reports whether t is one of the constants of RequestType, the values that this version
// of the SDK knows.
func (t RequestType) Known() bool {
	switch t {
	case RequestTypeAccessRequest, RequestTypeOperationApproval:
		return true
	default:
		return false
	}
}

// AccessRequestCreateDetails is what an access request to file asks for, as
// [AccessRequestUserCreate] holds it: a role in a tenant, or, through a config of Permit Elements
// of resource instances, a role on a resource instance. Tenant and Role are required, and the
// request always holds them; Resource and ResourceInstance are left out when they are empty.
type AccessRequestCreateDetails struct {
	// Tenant is the key or the ID of the tenant, which must be the tenant that the call acts in.
	Tenant string `json:"tenant"`

	// Role is the key or the ID of the role that the user asks for, such as editor. Ask for a role
	// that the config lists under one of LEVEL_1 to LEVEL_4, as no user may review a request for
	// another.
	Role string `json:"role"`

	// Resource is the key or the ID of the resource of the role, such as document, for a config
	// of resource instances; the API ignores it for a config of tenants. Empty leaves it out.
	Resource string `json:"resource,omitzero"`

	// ResourceInstance is the key or the ID of the resource instance that the role is on, which a
	// config of resource instances needs, with Resource. Empty leaves it out.
	ResourceInstance string `json:"resource_instance,omitzero"`
}

// AccessRequestUserCreate is an access request to file, as AccessRequestsService.Create of the
// root package sends it: what it asks for, and why. Details is required, and the request always
// holds it; Reason is left out when it is empty.
type AccessRequestUserCreate struct {
	// Details are what the request asks for: the tenant and the role, and the resource or the
	// resource instance of the role.
	Details AccessRequestCreateDetails `json:"access_request_details"`

	// Reason is why the user asks for the role, which the reviewers see. Empty leaves it out.
	Reason string `json:"reason,omitzero"`
}

// AccessRequestReview is the review of a pending access request that a reviewer approves or
// changes, as the Approve and the UpdateReviewer methods of AccessRequestsService of the root
// package send it. Each field is left out when it is empty, so the zero AccessRequestReview sends
// {}.
type AccessRequestReview struct {
	// ReviewerComment is the reviewer's comment, which the requester sees. Give it in each review:
	// empty leaves it out, and the request then has no comment, also when an earlier review gave
	// one.
	ReviewerComment string `json:"reviewer_comment,omitzero"`

	// Role is the key or the ID of a role for the request to ask for in place of its role, which
	// UpdateReviewer sends. Empty leaves it out. Approve refuses a review that sets it.
	Role string `json:"role,omitzero"`
}

// AccessRequestReviewDeny is the review of a pending access request that a reviewer denies, as
// AccessRequestsService.Deny of the root package sends it. Its field is left out when it is empty,
// so the zero AccessRequestReviewDeny sends {}.
type AccessRequestReviewDeny struct {
	// ReviewerComment is the reviewer's comment, which the requester sees. Give it in each review:
	// empty leaves it out, and the request then has no comment, also when an earlier review gave
	// one.
	ReviewerComment string `json:"reviewer_comment,omitzero"`
}

// AccessRequestDetails is what an access request asks for, as the API returns it in an
// [AccessRequestRead]: the tenant, the resource and the role, each by its ID, and the resource
// instance and the config of Permit Elements of the request when the reply holds them.
type AccessRequestDetails struct {
	// Tenant is the ID of the tenant.
	Tenant string `json:"tenant"`

	// Resource is the ID of the resource of the role: that of the tenant resource for a role in
	// the tenant.
	Resource string `json:"resource"`

	// ResourceInstance is the resource instance that the role is on, or empty for a role in the
	// tenant, or when the reply holds none.
	ResourceInstance string `json:"resource_instance,omitzero"`

	// Role is the ID of the role.
	Role string `json:"role"`

	// ElementConfigID is the ID of the config of Permit Elements that the request was filed
	// through, or empty when the reply holds none.
	ElementConfigID string `json:"element_config_id,omitzero"`
}

// AccessRequestRead is an access request of an environment, as the API returns it: what it asks
// for, who filed it and why, and its status, with its reviewer once a reviewer approved or denied
// it. Its IDs are UUIDs, which the API may send without hyphens.
type AccessRequestRead struct {
	// ID is the request's ID.
	ID string `json:"id"`

	// OrganizationID is the ID of the request's organization.
	OrganizationID string `json:"organization_id"`

	// ProjectID is the ID of the request's project.
	ProjectID string `json:"project_id"`

	// EnvironmentID is the ID of the request's environment.
	EnvironmentID string `json:"environment_id"`

	// CreatedAt is when the request was filed.
	CreatedAt Time `json:"created_at"`

	// UpdatedAt is when the request was last changed.
	UpdatedAt Time `json:"updated_at"`

	// Details are what the request asks for.
	Details AccessRequestDetails `json:"access_request_details"`

	// Reason is why the requester asks for the role, or empty when the request gives none.
	Reason string `json:"reason,omitzero"`

	// Status is the request's status, such as [RequestStatusPending].
	Status RequestStatus `json:"status"`

	// Type is the type of the request, [RequestTypeAccessRequest], or empty when the reply holds
	// none.
	Type RequestType `json:"type,omitzero"`

	// RequestingUserID is the ID of the user who filed the request, or empty when the reply
	// holds none.
	RequestingUserID string `json:"requesting_user_id,omitzero"`

	// ReviewerUserID is the ID of the user who approved or denied the request, or empty before a
	// review.
	ReviewerUserID string `json:"reviewer_user_id,omitzero"`

	// ReviewedAt is when a reviewer approved or denied the request, or the zero Time before a
	// review.
	ReviewedAt Time `json:"reviewed_at,omitzero"`

	// ReviewerComment is the reviewer's comment, or empty when the request has none.
	ReviewerComment string `json:"reviewer_comment,omitzero"`
}

// AccessRequestList is an access request of an environment, as a list of the access requests
// returns it: an [AccessRequestRead], whose fields it promotes, with the email address and the
// names of the user who filed it.
type AccessRequestList struct {
	// AccessRequestRead holds the fields of the request that every reply holds.
	AccessRequestRead

	// RequestingUserEmail is the email address of the user who filed the request, or empty when
	// the reply holds none.
	RequestingUserEmail string `json:"requesting_user_email,omitzero"`

	// RequestingUserFirstName is the first name of the user who filed the request, or empty
	// when the reply holds none.
	RequestingUserFirstName string `json:"requesting_user_first_name,omitzero"`

	// RequestingUserLastName is the last name of the user who filed the request, or empty when
	// the reply holds none.
	RequestingUserLastName string `json:"requesting_user_last_name,omitzero"`
}

// AccessRequestApproved is an access request that a reviewer approved, as the approval returns
// it: an [AccessRequestRead], whose fields it promotes, whose status is [RequestStatusApproved].
type AccessRequestApproved struct {
	// AccessRequestRead holds the fields of the request.
	AccessRequestRead
}

// AccessRequestDenied is an access request that a reviewer denied, as the denial returns it: an
// [AccessRequestRead], whose fields it promotes, whose status is [RequestStatusDenied].
type AccessRequestDenied struct {
	// AccessRequestRead holds the fields of the request.
	AccessRequestRead
}

// AccessRequestCanceled is an access request that the user who filed it canceled, as the cancel
// returns it: an [AccessRequestRead], whose fields it promotes, whose status is
// [RequestStatusCanceled].
type AccessRequestCanceled struct {
	// AccessRequestRead holds the fields of the request.
	AccessRequestRead
}

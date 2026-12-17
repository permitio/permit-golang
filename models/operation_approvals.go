package models

// OperationApprovalCreateDetails is the operation that an operation approval to file asks a
// reviewer to approve, as [OperationApprovalUserCreate] holds it: an operation on a resource
// instance, of a resource, in a tenant. Tenant and Resource are required, and the request always
// holds them; ResourceInstance is left out when it is empty.
type OperationApprovalCreateDetails struct {
	// Tenant is the key or the ID of the tenant of the resource instance: the tenant of the login
	// that files the approval.
	Tenant string `json:"tenant"`

	// Resource is the key or the ID of the resource of the instance, such as document.
	Resource string `json:"resource"`

	// ResourceInstance is the key or the ID of the resource instance that the operation is on,
	// such as readme. The API creates an instance of Resource in Tenant with this key when the
	// resource has none, and an instance with a key of its own when ResourceInstance is empty,
	// which leaves it out.
	ResourceInstance string `json:"resource_instance,omitzero"`
}

// OperationApprovalUserCreate is an operation approval to file, as
// ElementsService.CreateOperationApproval of the root package sends it: the operation, and why.
// Details is required, and the request always holds it; Reason is left out when it is empty.
type OperationApprovalUserCreate struct {
	// Details are the operation: the tenant, the resource and the resource instance.
	Details OperationApprovalCreateDetails `json:"access_request_details"`

	// Reason is why the user asks for the operation, which the reviewers see. Empty leaves it
	// out.
	Reason string `json:"reason,omitzero"`
}

// OperationApprovalReview is the review of a pending operation approval that a reviewer approves,
// denies or comments on, as the ApproveOperationApproval, DenyOperationApproval and
// UpdateOperationApprovalReviewer methods of ElementsService of the root package send it. Its
// field is left out when it is empty, so the zero OperationApprovalReview sends {}.
type OperationApprovalReview struct {
	// ReviewerComment is the reviewer's comment, which the requester sees. Give it in each review:
	// empty leaves it out, and the approval then has no comment, also when an earlier review gave
	// one.
	ReviewerComment string `json:"reviewer_comment,omitzero"`
}

// OperationApprovalDetails is the operation that an operation approval asks to approve, as the API
// returns it in an [OperationApprovalRead]: the tenant, the resource and the resource instance,
// each by its ID, and the config of Permit Elements that the approval was filed through when the
// reply holds it.
type OperationApprovalDetails struct {
	// Tenant is the ID of the tenant.
	Tenant string `json:"tenant"`

	// Resource is the ID of the resource of the instance.
	Resource string `json:"resource"`

	// ResourceInstance is the ID of the resource instance that the operation is on.
	ResourceInstance string `json:"resource_instance"`

	// ElementConfigID is the ID of the config of Permit Elements that the approval was filed
	// through, or empty when the reply holds none.
	ElementConfigID string `json:"element_config_id,omitzero"`
}

// OperationApprovalRead is an operation approval of an environment, as the API returns it: the
// operation that it asks to approve, who filed it and why, and its status, with its reviewer once
// a reviewer approved or denied it. Its IDs are UUIDs, which the API may send without hyphens.
type OperationApprovalRead struct {
	// ID is the approval's ID.
	ID string `json:"id"`

	// OrganizationID is the ID of the approval's organization.
	OrganizationID string `json:"organization_id"`

	// ProjectID is the ID of the approval's project.
	ProjectID string `json:"project_id"`

	// EnvironmentID is the ID of the approval's environment.
	EnvironmentID string `json:"environment_id"`

	// CreatedAt is when the approval was filed.
	CreatedAt Time `json:"created_at"`

	// UpdatedAt is when the approval was last changed.
	UpdatedAt Time `json:"updated_at"`

	// Details are the operation that the approval asks to approve.
	Details OperationApprovalDetails `json:"access_request_details"`

	// Reason is why the requester asks for the operation, or empty when the approval gives none.
	Reason string `json:"reason,omitzero"`

	// Status is the approval's status, such as [RequestStatusPending].
	Status RequestStatus `json:"status"`

	// Type is the type of the request, [RequestTypeOperationApproval], or empty when the reply
	// holds none.
	Type RequestType `json:"type,omitzero"`

	// RequestingUserID is the ID of the user who filed the approval.
	RequestingUserID string `json:"requesting_user_id"`

	// ReviewerUserID is the ID of the user who approved or denied the approval, or empty before a
	// review.
	ReviewerUserID string `json:"reviewer_user_id,omitzero"`

	// ReviewedAt is when a reviewer approved or denied the approval, or the zero Time when the
	// reply holds none.
	ReviewedAt Time `json:"reviewed_at,omitzero"`

	// ReviewerComment is the reviewer's comment, or empty when the approval has none.
	ReviewerComment string `json:"reviewer_comment,omitzero"`
}

// OperationApprovalList is an operation approval of an environment, as a list of the operation
// approvals returns it: an [OperationApprovalRead], whose fields it promotes, with the email
// address and the names of the user who filed it, and the keys of the resource and of the resource
// instance.
type OperationApprovalList struct {
	// OperationApprovalRead holds the fields of the approval that every reply holds.
	OperationApprovalRead

	// RequestingUserEmail is the email address of the user who filed the approval, or empty when
	// the reply holds none.
	RequestingUserEmail string `json:"requesting_user_email,omitzero"`

	// RequestingUserFirstName is the first name of the user who filed the approval, or empty
	// when the reply holds none.
	RequestingUserFirstName string `json:"requesting_user_first_name,omitzero"`

	// RequestingUserLastName is the last name of the user who filed the approval, or empty when
	// the reply holds none.
	RequestingUserLastName string `json:"requesting_user_last_name,omitzero"`

	// ResourceKey is the key of the resource of the instance, or empty when the reply holds none.
	ResourceKey string `json:"resource_key,omitzero"`

	// ResourceInstanceKey is the key of the resource instance, or empty when the reply holds
	// none.
	ResourceInstanceKey string `json:"resource_instance_key,omitzero"`
}

// OperationApprovalApproved is an operation approval that a reviewer approved, as the approval
// returns it: an [OperationApprovalRead], whose fields it promotes, whose status is
// [RequestStatusApproved].
type OperationApprovalApproved struct {
	// OperationApprovalRead holds the fields of the approval.
	OperationApprovalRead
}

// OperationApprovalDenied is an operation approval that a reviewer denied, as the denial returns
// it: an [OperationApprovalRead], whose fields it promotes, whose status is [RequestStatusDenied].
type OperationApprovalDenied struct {
	// OperationApprovalRead holds the fields of the approval.
	OperationApprovalRead
}

// OperationApprovalCanceled is an operation approval that the user who filed it canceled, as the
// cancel returns it: an [OperationApprovalRead], whose fields it promotes, whose status is
// [RequestStatusCanceled].
type OperationApprovalCanceled struct {
	// OperationApprovalRead holds the fields of the approval.
	OperationApprovalRead
}

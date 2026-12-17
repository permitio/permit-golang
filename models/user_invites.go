package models

// UserInviteStatus is the status of a user invite. It is an open enum, as [AttributeType]
// describes.
type UserInviteStatus string

// The values of UserInviteStatus that this version of the SDK knows.
const (
	// UserInviteStatusPending is pending.
	UserInviteStatusPending UserInviteStatus = "pending"

	// UserInviteStatusApproved is approved.
	UserInviteStatusApproved UserInviteStatus = "approved"
)

// Known reports whether s is one of the constants of UserInviteStatus, the values that this
// version of the SDK knows.
func (s UserInviteStatus) Known() bool {
	switch s {
	case UserInviteStatusPending, UserInviteStatusApproved:
		return true
	default:
		return false
	}
}

// ElementsUserInviteCreate is an invite of a user to an environment to create: the key, the email
// address and the name of the user, the role, the tenant and the resource instance of the invite,
// each by its ID, and the status of the invite. The spec requires each field, and the request
// holds each, also when it is empty, but a Key, a FirstName, a LastName or a ResourceInstanceID
// that is unset, which it leaves out.
type ElementsUserInviteCreate struct {
	// Key is the key of the invited user, such as alice@example.com: letters, digits and the
	// characters | @ + - . _. [Some] sends the key, and Permit Elements then approves the invite
	// only with a token that carries that user key; [Null] sends null, for an invite without a
	// key, which Permit Elements approves with a token whose verified email is the invite's.
	// Unset, the zero value, leaves the field out, though the spec requires it, so set it with
	// Some or Null.
	Key Optional[string] `json:"key,omitzero"`

	// Status is the status of the invite, such as UserInviteStatusPending.
	Status UserInviteStatus `json:"status"`

	// Email is the email address of the invited user.
	Email string `json:"email"`

	// FirstName is the first name of the invited user: [Some] sends it, and [Null] sends null,
	// for an invite without one. Unset leaves the field out, though the spec requires it, so set
	// it with Some or Null.
	FirstName Optional[string] `json:"first_name,omitzero"`

	// LastName is the last name of the invited user: [Some] sends it, and [Null] sends null, for
	// an invite without one. Unset leaves the field out, though the spec requires it, so set it
	// with Some or Null.
	LastName Optional[string] `json:"last_name,omitzero"`

	// RoleID is the ID of the role of the invited user, a UUID.
	RoleID string `json:"role_id"`

	// TenantID is the ID of the tenant of the invited user, a UUID.
	TenantID string `json:"tenant_id"`

	// ResourceInstanceID is the ID of the resource instance of the invited user, a UUID: [Some]
	// sends the ID, and [Null] sends null for an invite without a resource instance, one whose
	// target is a tenant, which the API takes, and its reply then holds no ID. Unset, the zero
	// value, leaves the field out, though the spec requires it, so set it with Some or Null.
	ResourceInstanceID Optional[string] `json:"resource_instance_id,omitzero"`
}

// ElementsUserInviteUpdate is the new content of a user invite, as an update sends it. The spec
// requires each field of an update, as it does of a create, so the request holds each field, also
// when it is empty, but a Key, a FirstName, a LastName or a ResourceInstanceID that is unset,
// which it leaves out: an update that sets each of them sends the whole invite.
type ElementsUserInviteUpdate struct {
	// Key is the key of the invited user, such as alice@example.com: letters, digits and the
	// characters | @ + - . _. [Some] sends the key, and Permit Elements then approves the invite
	// only with a token that carries that user key; [Null] sends null, for an invite without a
	// key, which Permit Elements approves with a token whose verified email is the invite's.
	// Unset, the zero value, leaves the field out, though the spec requires it, so set it with
	// Some or Null.
	Key Optional[string] `json:"key,omitzero"`

	// Status is the status of the invite, such as UserInviteStatusPending.
	Status UserInviteStatus `json:"status"`

	// Email is the email address of the invited user.
	Email string `json:"email"`

	// FirstName is the first name of the invited user: [Some] sends it, and [Null] sends null,
	// for an invite without one. Unset leaves the field out, though the spec requires it, so set
	// it with Some or Null.
	FirstName Optional[string] `json:"first_name,omitzero"`

	// LastName is the last name of the invited user: [Some] sends it, and [Null] sends null, for
	// an invite without one. Unset leaves the field out, though the spec requires it, so set it
	// with Some or Null.
	LastName Optional[string] `json:"last_name,omitzero"`

	// RoleID is the ID of the role of the invited user, a UUID.
	RoleID string `json:"role_id"`

	// TenantID is the ID of the tenant of the invited user, a UUID.
	TenantID string `json:"tenant_id"`

	// ResourceInstanceID is the ID of the resource instance of the invited user, a UUID: [Some]
	// sends the ID, and [Null] sends null for an invite without a resource instance, one whose
	// target is a tenant, which the API takes, and its reply then holds no ID. Unset, the zero
	// value, leaves the field out, though the spec requires it, so set it with Some or Null.
	ResourceInstanceID Optional[string] `json:"resource_instance_id,omitzero"`
}

// ElementsUserInviteRead is a user invite of an environment, as the API returns it.
type ElementsUserInviteRead struct {
	// ID is the invite's ID, a UUID.
	ID string `json:"id"`

	// OrganizationID is the ID of the invite's organization.
	OrganizationID string `json:"organization_id"`

	// ProjectID is the ID of the invite's project.
	ProjectID string `json:"project_id"`

	// EnvironmentID is the ID of the invite's environment.
	EnvironmentID string `json:"environment_id"`

	// CreatedAt is when the invite was created.
	CreatedAt Time `json:"created_at"`

	// UpdatedAt is when the invite was last changed.
	UpdatedAt Time `json:"updated_at"`

	// Key is the key of the invited user, or empty when the reply holds null.
	Key string `json:"key"`

	// Status is the status of the invite.
	Status UserInviteStatus `json:"status"`

	// Email is the email address of the invited user.
	Email string `json:"email"`

	// FirstName is the first name of the invited user, or empty when the reply holds null.
	FirstName string `json:"first_name"`

	// LastName is the last name of the invited user, or empty when the reply holds null.
	LastName string `json:"last_name"`

	// RoleID is the ID of the role of the invited user.
	RoleID string `json:"role_id"`

	// TenantID is the ID of the tenant of the invited user.
	TenantID string `json:"tenant_id"`

	// ResourceInstanceID is the ID of the resource instance of the invited user, empty when the
	// reply holds no ID, as for an invite that a create or an update sent null for.
	ResourceInstanceID string `json:"resource_instance_id"`
}

// ElementsUserInviteApprove is the approval of a user invite: the email address of the invited
// user, as the invite holds it, the key of the user, and the attributes of a user that the
// approval creates. Each field is required, and the request always holds it:
// UserInvitesService.Approve of the root package sends {} for nil Attributes.
type ElementsUserInviteApprove struct {
	// Email is the email address of the invited user. The API's documentation says that the API
	// answers 400 when it is not the email address of the invite.
	Email string `json:"email"`

	// Key is the key of the invited user, such as alice@example.com: the approval takes the user
	// that has it already, or creates one with it. The invite holds it afterwards.
	Key string `json:"key"`

	// Attributes are the attributes of the user that the approval creates, which the request
	// always holds: UserInvitesService.Approve sends {} for nil, as it does for an empty map. Set
	// those of a user that the environment has already with UsersService.Update.
	Attributes Attributes `json:"attributes"`
}

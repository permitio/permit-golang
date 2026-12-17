package models

// ElementsType is the type of a config of Permit Elements, the kind of component of a user
// interface that it configures, such as user management. It is an open enum, as [AttributeType]
// describes.
type ElementsType string

// The values of ElementsType that this version of the SDK knows.
const (
	// ElementsTypeUserManagement is user_management, the management of the users of a tenant.
	ElementsTypeUserManagement ElementsType = "user_management"

	// ElementsTypeAuditLog is audit_log, the audit log of a tenant.
	ElementsTypeAuditLog ElementsType = "audit_log"

	// ElementsTypeApprovalFlow is approval_flow, the access requests of the users of a tenant.
	ElementsTypeApprovalFlow ElementsType = "approval_flow"

	// ElementsTypeOperationApproval is operation_approval, the approvals of operations.
	ElementsTypeOperationApproval ElementsType = "operation_approval"

	// ElementsTypeApprovalManagement is approval_management, the review of the requests.
	ElementsTypeApprovalManagement ElementsType = "approval_management"
)

// Known reports whether t is one of the constants of ElementsType, the values that this version
// of the SDK knows.
func (t ElementsType) Known() bool {
	switch t {
	case ElementsTypeUserManagement, ElementsTypeAuditLog, ElementsTypeApprovalFlow,
		ElementsTypeOperationApproval, ElementsTypeApprovalManagement:
		return true
	default:
		return false
	}
}

// ElementsPermissionLevel is a permission level of Permit Elements, which a config of Elements
// gives the roles that it lists under it, such as LEVEL_1. It is an open enum, as
// [AttributeType] describes.
type ElementsPermissionLevel string

// The values of ElementsPermissionLevel that this version of the SDK knows.
const (
	// ElementsPermissionLevel1 is LEVEL_1.
	ElementsPermissionLevel1 ElementsPermissionLevel = "LEVEL_1"

	// ElementsPermissionLevel2 is LEVEL_2.
	ElementsPermissionLevel2 ElementsPermissionLevel = "LEVEL_2"

	// ElementsPermissionLevel3 is LEVEL_3.
	ElementsPermissionLevel3 ElementsPermissionLevel = "LEVEL_3"

	// ElementsPermissionLevel4 is LEVEL_4.
	ElementsPermissionLevel4 ElementsPermissionLevel = "LEVEL_4"

	// ElementsPermissionLevelHidden is HIDDEN.
	ElementsPermissionLevelHidden ElementsPermissionLevel = "HIDDEN"

	// ElementsPermissionLevelUnconfigured is UNCONFIGURED.
	ElementsPermissionLevelUnconfigured ElementsPermissionLevel = "UNCONFIGURED"
)

// Known reports whether l is one of the constants of ElementsPermissionLevel, the values that
// this version of the SDK knows.
func (l ElementsPermissionLevel) Known() bool {
	switch l {
	case ElementsPermissionLevel1, ElementsPermissionLevel2, ElementsPermissionLevel3,
		ElementsPermissionLevel4, ElementsPermissionLevelHidden,
		ElementsPermissionLevelUnconfigured:
		return true
	default:
		return false
	}
}

// WebhookType is the type of a webhook, such as the webhook of a config of Permit Elements. It
// is an open enum, as [AttributeType] describes.
type WebhookType string

// The values of WebhookType that this version of the SDK knows.
const (
	// WebhookTypeElements is elements, the webhook of a config of Permit Elements.
	WebhookTypeElements WebhookType = "elements"

	// WebhookTypePDPSyncError is pdp_sync_error.
	WebhookTypePDPSyncError WebhookType = "pdp_sync_error"
)

// Known reports whether t is one of the constants of WebhookType, the values that this version
// of the SDK knows.
func (t WebhookType) Known() bool {
	switch t {
	case WebhookTypeElements, WebhookTypePDPSyncError:
		return true
	default:
		return false
	}
}

// ElementsConfigCreate is a config of Permit Elements to create in an environment, as
// ElementsConfigsService.Create of the root package sends it. Key, Name, ElementsType, Settings
// and RolesToLevels are required, and the request always holds them: Create sends {} for nil
// Settings and for nil RolesToLevels. EmailNotifications and Webhook are left out of the request
// when they are their zero values.
type ElementsConfigCreate struct {
	// Key is the config's key, a URL-friendly name of letters, digits, - and _, such as
	// approvals, which a call may give in place of its ID. It cannot be changed later.
	Key string `json:"key"`

	// Name is the config's name.
	Name string `json:"name"`

	// ElementsType is the type of the component that the config configures, such as
	// ElementsTypeUserManagement.
	ElementsType ElementsType `json:"elements_type"`

	// Settings are the options of the component, such as its primary color: a map from each
	// option's name to its value, a string, an integer, a boolean or nil, which sends null. The
	// API stores a number with a fraction, such as 1.5, as a string, "1.5".
	Settings map[string]any `json:"settings"`

	// EmailNotifications says whether the component sends email notifications to its users with
	// the email provider of the environment. False leaves it out, and the API's default is false.
	EmailNotifications bool `json:"email_notifications,omitzero"`

	// RolesToLevels lists, under each permission level, the roles that hold it, each by its key
	// or its ID, such as {ElementsPermissionLevel1: {"admin"}}.
	RolesToLevels map[ElementsPermissionLevel][]string `json:"roles_to_levels"`

	// Webhook is the webhook of the config, which Permit calls with the component's events. Nil
	// leaves it out.
	Webhook *WebhookCreateWithElements `json:"webhook,omitzero"`
}

// ElementsConfigUpdate is a change to a config of Permit Elements, as
// ElementsConfigsService.Update of the root package sends it: the request holds RolesToLevels,
// which the spec requires, {} for nil, and Update sends only the other fields you set.
type ElementsConfigUpdate struct {
	// Name is the config's new name. Empty leaves it out.
	Name string `json:"name,omitzero"`

	// ElementsType is the new type of the component that the config configures. Empty leaves it
	// out.
	ElementsType ElementsType `json:"elements_type,omitzero"`

	// Settings are the new options of the component, which replace its options as a whole: a map
	// from each option's name to its value, a string, an integer, a boolean or nil, as the
	// Settings of [ElementsConfigCreate] are. Nil leaves them out; an empty map that is not nil
	// sends {}.
	Settings map[string]any `json:"settings,omitzero"`

	// EmailNotifications says whether the component sends email notifications. Nil leaves it
	// out.
	EmailNotifications *bool `json:"email_notifications,omitzero"`

	// RolesToLevels lists, under each permission level, the roles that hold it, each by its key
	// or its ID. The API gives each role that it lists the level that it lists it under, and
	// keeps the level of each role that it does not list, so an empty map changes no level.
	RolesToLevels map[ElementsPermissionLevel][]string `json:"roles_to_levels"`

	// Webhook is the new webhook of the config, which replaces its URL and its bearer token
	// together: a webhook whose URL is empty gets the API's error. Nil leaves it out.
	Webhook *WebhookUpdate `json:"webhook,omitzero"`
}

// ElementsConfigRead is a config of Permit Elements of an environment, as the API returns it.
type ElementsConfigRead struct {
	// Key is the config's key, which a call may give in place of its ID.
	Key string `json:"key"`

	// ID is the config's ID, a UUID.
	ID string `json:"id"`

	// OrganizationID is the ID of the config's organization.
	OrganizationID string `json:"organization_id"`

	// ProjectID is the ID of the config's project.
	ProjectID string `json:"project_id"`

	// EnvironmentID is the ID of the config's environment.
	EnvironmentID string `json:"environment_id"`

	// CreatedAt is when the config was created.
	CreatedAt Time `json:"created_at"`

	// UpdatedAt is when the config was last changed.
	UpdatedAt Time `json:"updated_at"`

	// IsActive reports whether the config is in use: it is false until a user first loads the
	// component.
	IsActive bool `json:"is_active"`

	// Name is the config's name.
	Name string `json:"name"`

	// ElementsType is the type of the component that the config configures.
	ElementsType ElementsType `json:"elements_type"`

	// Settings are the options of the component, with each number as a [json.Number].
	Settings map[string]any `json:"settings"`

	// EmailNotifications reports whether the component sends email notifications.
	EmailNotifications bool `json:"email_notifications,omitzero"`

	// RolesToLevels lists, under each permission level, the roles that hold it.
	RolesToLevels map[ElementsPermissionLevel][]PermissionLevelRoleRead `json:"roles_to_levels"`

	// Webhook is the webhook of the config, without its bearer token, which the API never
	// returns, or nil when the config has none.
	Webhook *WebhookRead `json:"webhook,omitzero"`
}

// PermissionLevelRoleRead is a role that holds a permission level of a config of Permit
// Elements, as [ElementsConfigRead] lists it.
type PermissionLevelRoleRead struct {
	// ID is the role's ID, a UUID.
	ID string `json:"id"`

	// Key is the role's key.
	Key string `json:"key"`

	// Name is the role's name.
	Name string `json:"name"`

	// ResourceID is the ID of the resource of the role, a UUID: that of the tenant resource for
	// a role of the environment.
	ResourceID string `json:"resource_id"`
}

// WebhookCreateWithElements is the webhook of a config of Permit Elements to create, as
// [ElementsConfigCreate] holds it: the URL that Permit sends the component's events to, and the
// bearer token that it sends with them. The request holds the URL, and the bearer token when it
// is not empty.
type WebhookCreateWithElements struct {
	// URL is the URL that Permit sends the events to with POST. The API takes only a URL that
	// uses https, names its host by a name of at most 253 characters, not by an IP address, and
	// carries no user name or password, and whose host resolves to public internet addresses only
	// when the API looks it up. It answers any other URL, also one whose host does not resolve,
	// with status 400 and the error code INVALID_INPUT, but takes an empty URL, which Permit
	// sends no events to.
	URL string `json:"url"`

	// BearerToken is the token that Permit sends with each event, which the server of URL can
	// check: a [Secret], which prints a marker in place of the credential. The request sends its
	// Value, and the client keeps the credential out of its errors and log lines. The empty
	// Secret leaves it out.
	BearerToken Secret `json:"bearer_token,omitzero"`
}

// WebhookUpdate is the new webhook of a config of Permit Elements, as [ElementsConfigUpdate]
// holds it. The API replaces the URL and the bearer token of the webhook together, and answers a
// webhook without a URL with an error.
type WebhookUpdate struct {
	// URL is the URL that Permit sends the events to with POST. Empty leaves it out, which the
	// API answers with an error. A URL other than the webhook's own must meet the rule that the
	// API applies to the URL of [WebhookCreateWithElements].
	URL string `json:"url,omitzero"`

	// BearerToken is the token that Permit sends with each event, a [Secret], as for
	// [WebhookCreateWithElements]. The empty Secret leaves it out, and the webhook then has no
	// token.
	BearerToken Secret `json:"bearer_token,omitzero"`
}

// WebhookRead is a webhook of an environment, as the API returns it, without its bearer token.
type WebhookRead struct {
	// Type is the type of the webhook, such as WebhookTypeElements.
	Type WebhookType `json:"type"`

	// ID is the webhook's ID, a UUID.
	ID string `json:"id"`

	// OrganizationID is the ID of the webhook's organization.
	OrganizationID string `json:"organization_id"`

	// ProjectID is the ID of the webhook's project.
	ProjectID string `json:"project_id"`

	// EnvironmentID is the ID of the webhook's environment.
	EnvironmentID string `json:"environment_id"`

	// CreatedAt is when the webhook was created.
	CreatedAt Time `json:"created_at"`

	// UpdatedAt is when the webhook was last changed.
	UpdatedAt Time `json:"updated_at"`

	// URL is the URL that Permit sends the events to.
	URL string `json:"url"`
}

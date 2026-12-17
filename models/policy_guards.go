package models

// PolicyGuardScopeRead is a policy guard scope of the organization, as the API returns it: the
// projects that it guards and, through PolicyGuardsService.ListRules of the root package, the
// rules that it applies to each of their environments. Policy guards are in early access.
type PolicyGuardScopeRead struct {
	// Key is the scope's key, a URL-friendly name such as production, which a call may give in
	// place of its ID.
	Key string `json:"key"`

	// ID is the scope's ID, a UUID.
	ID string `json:"id"`

	// OrganizationID is the ID of the scope's organization.
	OrganizationID string `json:"organization_id"`

	// Details are the projects that the scope guards, one detail each, or nil when the reply
	// holds none.
	Details []PolicyGuardScopeDetail `json:"policy_guard_scope_details,omitzero"`
}

// PolicyGuardScopeDetail is a project that a policy guard scope guards, as the API returns it.
type PolicyGuardScopeDetail struct {
	// ProjectID is the ID of the project.
	ProjectID string `json:"project_id"`
}

// PolicyGuardScopeCreate is a policy guard scope to create. Key is required, and the request
// always holds it; Details is left out when it is nil, and the API creates a scope that guards no
// project.
type PolicyGuardScopeCreate struct {
	// Key is the scope's key, a URL-friendly name such as production.
	Key string `json:"key"`

	// Details are the projects that the scope guards from its creation, one detail each. Nil
	// leaves them out, and an empty list that is not nil sends [].
	Details []PolicyGuardScopeDetailCreate `json:"policy_guard_scope_details,omitzero"`
}

// PolicyGuardScopeDetailCreate is a project for a policy guard scope to guard from its creation.
type PolicyGuardScopeDetailCreate struct {
	// ProjectID is the key or the ID of the project, such as my-project.
	ProjectID string `json:"project_id"`
}

// PolicyGuardScopeAssociate is a project to associate with a policy guard scope, or to
// disassociate from it. ProjectID is required, and the request always holds it.
type PolicyGuardScopeAssociate struct {
	// ProjectID is the key or the ID of the project, such as my-project.
	ProjectID string `json:"project_id"`
}

// PolicyGuardConditionSet is the user set or the resource set of a policy guard rule: a condition
// on one attribute, such as the users whose department is finance. Each field is required, and
// a request always holds each.
type PolicyGuardConditionSet struct {
	// Key is the set's key.
	Key string `json:"key"`

	// Attribute is the attribute that the condition reads, such as department.
	Attribute string `json:"attribute"`

	// Operator is the operator of the condition, such as equals.
	Operator string `json:"operator"`

	// Value is the value that the condition compares the attribute with, such as finance.
	Value string `json:"value"`
}

// PolicyGuardRuleCreate is a policy guard rule to create: whether a role or a user set may do an
// action on a resource in every environment that the scope guards. IsAllowed, ResourceKey and
// ActionKey are required, and the request always holds them, IsAllowed also when it is false. A
// rule also needs either RoleKey or UserSet, and not both. Each other field that is its zero value
// (empty for a string, nil for a pointer) is left out of the request.
type PolicyGuardRuleCreate struct {
	// IsAllowed says whether the rule allows the permission: true gives it to the role or to the
	// user set in each environment that the scope guards, and false, in a rule of a role without
	// a ResourceSet, takes it from the role there. Each rule locks its permission in those
	// environments against further changes.
	IsAllowed bool `json:"is_allowed"`

	// ResourceKey is the key of the resource, such as document.
	ResourceKey string `json:"resource_key"`

	// RoleKey is the key of the role, such as viewer. Empty leaves it out, for a rule of a user
	// set.
	RoleKey string `json:"role_key,omitzero"`

	// ActionKey is the key of the action, such as read.
	ActionKey string `json:"action_key"`

	// ResourceSet is the resource set that the permission applies to. Nil leaves it out.
	ResourceSet *PolicyGuardConditionSet `json:"resource_set,omitzero"`

	// UserSet is the user set that the permission applies to, in place of a role. Nil leaves it
	// out, for a rule of a role.
	UserSet *PolicyGuardConditionSet `json:"user_set,omitzero"`
}

// PolicyGuardRuleItem names a policy guard rule to delete, by the fields that a
// [PolicyGuardRuleCreate] gives it. ResourceKey and ActionKey are required, and the request
// always holds them; each other field that is its zero value is left out of the request.
type PolicyGuardRuleItem struct {
	// ResourceKey is the key of the rule's resource, such as document.
	ResourceKey string `json:"resource_key"`

	// RoleKey is the key of the rule's role, such as viewer. Empty leaves it out.
	RoleKey string `json:"role_key,omitzero"`

	// ActionKey is the key of the rule's action, such as read.
	ActionKey string `json:"action_key"`

	// ResourceSet is the rule's resource set. Nil leaves it out.
	ResourceSet *PolicyGuardConditionSet `json:"resource_set,omitzero"`

	// UserSet is the rule's user set. Nil leaves it out.
	UserSet *PolicyGuardConditionSet `json:"user_set,omitzero"`
}

// PolicyGuardRuleRead is a policy guard rule of a scope, as the API returns it.
type PolicyGuardRuleRead struct {
	// IsAllowed says whether the rule allows the permission, and locks it in each environment
	// that the scope guards.
	IsAllowed bool `json:"is_allowed"`

	// ResourceKey is the key of the rule's resource.
	ResourceKey string `json:"resource_key"`

	// RoleKey is the key of the rule's role, or empty when it has none.
	RoleKey string `json:"role_key,omitzero"`

	// ActionKey is the key of the rule's action.
	ActionKey string `json:"action_key"`

	// ResourceSet is the rule's resource set, or nil when it has none.
	ResourceSet *PolicyGuardConditionSet `json:"resource_set,omitzero"`

	// UserSet is the rule's user set, or nil when it has none.
	UserSet *PolicyGuardConditionSet `json:"user_set,omitzero"`

	// ScopeID is the ID of the rule's scope.
	ScopeID string `json:"scope_id"`

	// OrganizationID is the ID of the rule's organization.
	OrganizationID string `json:"organization_id"`

	// ID is the rule's ID, a UUID.
	ID string `json:"id"`
}

// TaskResultPolicyGuardScopeRead is the task that applies the rules of a policy guard scope to the
// environments that it guards, which runs in the background, as the AssociateProject and the
// CreateRule methods of PolicyGuardsService of the root package return it: its ID and its status,
// with the scope, or the error that ended the task, when the reply holds them.
type TaskResultPolicyGuardScopeRead struct {
	// TaskID is the task's ID.
	TaskID string `json:"task_id"`

	// Status is the task's status, such as [TaskStatusProcessing] or [TaskStatusSuccess].
	Status TaskStatus `json:"status"`

	// Result is the scope, without its Details, or nil when the reply holds none, such as before
	// the task ends. PolicyGuardsService.GetScope returns the projects that the scope guards.
	Result *PolicyGuardScopeRead `json:"result,omitzero"`

	// Error is the error that ended the task, or nil when the reply holds none.
	Error *ErrorDetails `json:"error,omitzero"`
}

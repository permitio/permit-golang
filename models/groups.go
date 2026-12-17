package models

// GroupCreate is a group to create in an environment, in a tenant, to which users can then be
// assigned: the spec names it by the key of its instance and the key of the resource of that
// instance, group by default. GroupInstanceKey and GroupTenant are required, and the request
// always holds them; a GroupResourceTypeKey that is empty is left out of the request, and the API
// takes group, its default.
type GroupCreate struct {
	// GroupInstanceKey is the group's instance key, such as engineering. The calls of a group take
	// it in their path, after the key of its resource and a : when that is not group, such as
	// team:engineering.
	GroupInstanceKey string `json:"group_instance_key"`

	// GroupResourceTypeKey is the key of the resource of the group's instance. Empty leaves it
	// out, and the API takes its default, group.
	GroupResourceTypeKey string `json:"group_resource_type_key,omitzero"`

	// GroupTenant is the key of the group's tenant, such as tenant-a.
	GroupTenant string `json:"group_tenant"`
}

// GroupRead is a group as the API returns it to a create and to the assignment of a user: its
// instance key, its tenant, the roles assigned to it and the IDs of its users.
type GroupRead struct {
	// AssignedRoles are the roles assigned to the group, as the reply lists them: in the reply to
	// an assignment, each as <resource>:<instance>#<role>, such as document:doc-1#editor, with the
	// group's own role member among them, which GroupsService.ListRoles of the root package leaves
	// out. Nil when the reply holds none, and an empty slice that is not nil when it holds [].
	AssignedRoles []string `json:"assigned_roles,omitzero"`

	// GroupInstanceKey is the group's instance key, such as engineering.
	GroupInstanceKey string `json:"group_instance_key"`

	// GroupResourceTypeKey is the key of the resource of the group's instance, such as group, or
	// empty when the reply leaves it out.
	GroupResourceTypeKey string `json:"group_resource_type_key,omitzero"`

	// GroupTenant is the key of the group's tenant.
	GroupTenant string `json:"group_tenant"`

	// Users are the IDs of the users in the group, each a UUID: nil when the reply holds none, and
	// an empty slice that is not nil when it holds [].
	Users []string `json:"users,omitzero"`
}

// GroupReadSchema is a group as the API returns it to a get and in a list: its instance key, its
// tenant and its ID.
type GroupReadSchema struct {
	// GroupInstanceKey is the group's instance key, such as engineering.
	GroupInstanceKey string `json:"group_instance_key"`

	// GroupResourceTypeKey is the key of the resource of the group's instance, such as group, or
	// empty when the reply leaves it out.
	GroupResourceTypeKey string `json:"group_resource_type_key,omitzero"`

	// GroupTenant is the key of the group's tenant.
	GroupTenant string `json:"group_tenant"`

	// ID is the group's ID, a UUID, in the reply to a get and in the list of the groups. In the
	// lists of the children and of the parents of a group, do not use it as the ID of the group:
	// GroupsService.Get of the root package returns that.
	ID string `json:"id"`
}

// GroupAssignUser holds the tenant of a group, as the assignment of a user to the group and the
// removal of the user send it. Tenant is required, and the request always holds it.
type GroupAssignUser struct {
	// Tenant is the key or the ID of the group's tenant, such as tenant-a. The API requires it and
	// does not use it: the user is assigned and removed in the tenant of the group, whatever
	// Tenant says.
	Tenant string `json:"tenant"`
}

// GroupUserReadSchema is a user in a group, as the list of the users of a group returns it.
type GroupUserReadSchema struct {
	// ID is the user's ID, a UUID.
	ID string `json:"id"`

	// Key is the user's key, such as a user ID of the application's identity provider.
	Key string `json:"key"`
}

// GroupAddRole is a role on a resource instance to assign to a group or to remove from it: the
// role, its resource, the resource instance and the tenant of the group. Each field is required,
// and the request always holds it.
type GroupAddRole struct {
	// Role is the key or the ID of the role, such as editor.
	Role string `json:"role"`

	// Resource is the key of the resource that the role belongs to, such as document. Only the
	// removal of a role takes its ID too.
	Resource string `json:"resource"`

	// ResourceInstance is the key of the resource instance that the role belongs to, such as
	// doc-1. Only the removal of a role takes its ID too.
	ResourceInstance string `json:"resource_instance"`

	// Tenant is the key or the ID of the group's tenant, such as tenant-a. The API requires it and
	// does not use it: the role is assigned and removed in the tenant of the group, whatever
	// Tenant says.
	Tenant string `json:"tenant"`
}

// GroupAssignment names the group whose roles the members of another group get, or no longer get.
// GroupInstanceKey is required, and the request always holds it.
type GroupAssignment struct {
	// GroupInstanceKey names the group by the plain key of its instance, such as engineering, or,
	// as the API's documentation says, by the ID of the group's resource instance. The API answers
	// the form <resource_key>:<resource_instance_key>, such as group:engineering, with 404.
	GroupInstanceKey string `json:"group_instance_key"`
}

// GroupRoleReadSchema is a role of a group, as the list of the roles of a group returns it: the
// key of the role, and the resource and the resource instance that it belongs to.
type GroupRoleReadSchema struct {
	// Key is the role's key, such as editor.
	Key string `json:"key"`

	// Resource is the resource that the role belongs to.
	Resource GroupRoleResourceReadOnly `json:"resource"`

	// ResourceInstance is the resource instance that the role belongs to.
	ResourceInstance GroupRoleResourceReadOnly `json:"resource_instance"`
}

// GroupRoleResourceReadOnly is the resource or the resource instance of a [GroupRoleReadSchema]:
// its ID and its key.
type GroupRoleResourceReadOnly struct {
	// ID is the ID of the resource or of the resource instance, a UUID.
	ID string `json:"id"`

	// Key is the key of the resource or of the resource instance, as the reply gives it.
	Key string `json:"key"`
}

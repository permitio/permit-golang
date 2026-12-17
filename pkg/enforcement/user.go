package enforcement

// Deprecated: not exposed in v2: the PDP decides with the roles that are assigned to the user in
// Permit, so assign roles with role assignments. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-6.
type AssignedRole struct {
	Role   string
	Tenant string
}

// Deprecated: use a permit.User struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-5.
type User struct {
	Key        string                 `json:"key,omitempty"`
	FirstName  string                 `json:"first_name,omitempty"`
	LastName   string                 `json:"last_name,omitempty"`
	Email      string                 `json:"email,omitempty"`
	Roles      []AssignedRole         `json:"roles,omitempty"`
	Attributes map[string]interface{} `json:"attributes,omitempty"`
}

// Deprecated: use a permit.User struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-5.
func UserBuilder(key string) *User {
	return &User{
		Key: key,
	}
}

// Deprecated: use a permit.User struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-5.
func (u *User) WithFirstName(firstName string) *User {
	u.FirstName = firstName
	return u
}

// Deprecated: use a permit.User struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-5.
func (u *User) WithLastName(lastName string) *User {
	u.LastName = lastName
	return u
}

// Deprecated: use a permit.User struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-5.
func (u *User) WithEmail(email string) *User {
	u.Email = email
	return u
}

// Deprecated: not exposed in v2: the PDP decides with the roles that are assigned to the user in
// Permit, so assign roles with role assignments. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-6.
func (u *User) WithRoles(roles []AssignedRole) *User {
	u.Roles = roles
	return u
}

// Deprecated: use a permit.User struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-5.
func (u *User) WithAttributes(attributes map[string]interface{}) *User {
	u.Attributes = attributes
	return u
}

// Deprecated: use a permit.User struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-5.
func (u *User) Build() User {
	return *u
}

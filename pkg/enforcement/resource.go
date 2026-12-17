package enforcement

// Deprecated: v2 has no such interface: its permit.FilterObjects filters values of your own type.
// See https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-3.
type ResourceI interface {
	// Deprecated: use permit.Resource.Key of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-8.
	GetID() string
	// Deprecated: use a permit.Resource struct literal of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-7.
	GetType() string
	// Deprecated: use a permit.Resource struct literal of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-7.
	GetTenant() string
	// Deprecated: use a permit.Resource struct literal of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-7.
	GetAttributes() map[string]interface{}
	// Deprecated: use a permit.Resource struct literal of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-7.
	GetContext() map[string]string
}

// Deprecated: use a permit.Resource struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-7.
type Resource struct {
	Type       string                 `json:"type,omitempty"`
	ID         string                 `json:"id,omitempty"`
	Key        string                 `json:"key,omitempty"`
	Tenant     string                 `json:"tenant,omitempty"`
	Attributes map[string]interface{} `json:"attributes,omitempty"`
	Context    map[string]string      `json:"context,omitempty"`
}

// Deprecated: use permit.Resource.Key of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-8.
func (r *Resource) GetID() string {
	return r.ID
}

// Deprecated: use a permit.Resource struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-7.
func (r *Resource) GetType() string {
	return r.Type
}

// Deprecated: use a permit.Resource struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-7.
func (r *Resource) GetTenant() string {
	return r.Tenant
}

// Deprecated: use a permit.Resource struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-7.
func (r *Resource) GetAttributes() map[string]interface{} {
	return r.Attributes
}

// Deprecated: use a permit.Resource struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-7.
func (r *Resource) GetContext() map[string]string {
	return r.Context
}

// Deprecated: use a permit.Resource struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-7.
func ResourceBuilder(resourceType string) *Resource {
	return &Resource{
		Type: resourceType,
	}
}

// Deprecated: use permit.Resource.Key of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-8.
func (r *Resource) WithID(ID string) *Resource {
	r.ID = ID
	return r
}

// Deprecated: use a permit.Resource struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-7.
func (r *Resource) WithKey(key string) *Resource {
	r.Key = key
	return r
}

// Deprecated: use a permit.Resource struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-7.
func (r *Resource) WithTenant(tenant string) *Resource {
	r.Tenant = tenant
	return r
}

// Deprecated: use a permit.Resource struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-7.
func (r *Resource) WithAttributes(attributes map[string]interface{}) *Resource {
	r.Attributes = attributes
	return r
}

// Deprecated: use a permit.Resource struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-7.
func (r *Resource) WithContext(context map[string]string) *Resource {
	r.Context = context
	return r
}

// Deprecated: use a permit.Resource struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-7.
func (r *Resource) Build() Resource {
	if r.Tenant == "" {
		r.Tenant = DefaultTenant
	}
	return *r
}

// withKeyFromID returns r with Key set to ID when Key is empty. The PDP identifies a resource
// instance by "key" and ignores "id", so a resource that has only an ID would otherwise be checked
// as its type alone.
func withKeyFromID(r Resource) Resource {
	if r.Key == "" {
		r.Key = r.ID
	}
	return r
}

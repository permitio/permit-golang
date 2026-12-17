package permit

import (
	"context"

	"github.com/permitio/permit-golang/pkg/api"
	config "github.com/permitio/permit-golang/pkg/config"
	"github.com/permitio/permit-golang/pkg/enforcement"
	"github.com/permitio/permit-golang/pkg/models"
)

// Deprecated: use permit.Client of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-9.
type Client struct {
	config      config.PermitConfig
	Api         *api.PermitApiClient
	Elements    *api.Elements
	enforcement *enforcement.PermitEnforcer
}

// Deprecated: use permit.New of v2, with options, instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-3.
var New = NewPermit

// Deprecated: use permit.New of v2, with options, instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-3.
func NewPermit(config config.PermitConfig) *Client {
	apiClient := api.NewPermitApiClient(&config)
	enforcerClient := enforcement.NewPermitEnforcerClient(&config)
	return &Client{
		config:      config,
		Api:         apiClient,
		Elements:    apiClient.Elements,
		enforcement: enforcerClient,
	}
}

// Deprecated: use permit.UsersService.Sync of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-users-5.
func (c *Client) SyncUser(ctx context.Context, user models.UserCreate) (*models.UserRead, error) {
	return c.Api.Users.SyncUser(ctx, user)
}

// Deprecated: use permit.Client.Check of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-1.
func (c *Client) Check(user enforcement.User, action enforcement.Action, resource enforcement.Resource) (bool, error) {
	return c.enforcement.Check(user, action, resource)
}

// Deprecated: use permit.Client.BulkCheck of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-2.
func (c *Client) BulkCheck(requests ...enforcement.CheckRequest) ([]bool, error) {
	return c.enforcement.BulkCheck(requests...)
}

// Deprecated: use permit.FilterObjects of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-3.
func (c *Client) FilterObjects(user enforcement.User, action enforcement.Action, context map[string]string, resources ...enforcement.ResourceI) ([]enforcement.ResourceI, error) {
	return c.enforcement.FilterObjects(user, action, context, resources...)
}

// Deprecated: use permit.Client.AllTenantsCheck of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-23.
func (c *Client) AllTenantsCheck(user enforcement.User, action enforcement.Action, resource enforcement.Resource) ([]enforcement.TenantDetails, error) {
	return c.enforcement.AllTenantsCheck(user, action, resource)
}

// Deprecated: use permit.Client.UserPermissions of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-15.
func (c *Client) GetUserPermissions(user enforcement.User, tenants ...string) (enforcement.UserPermissions, error) {
	return c.enforcement.GetUserPermissions(user, tenants...)
}

// Deprecated: use permit.Client.UserPermissions of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-15.
func (c *Client) GetUserPermissionsWithOptions(user enforcement.User, opts ...enforcement.UserPermissionsOption) (enforcement.UserPermissions, error) {
	return c.enforcement.GetUserPermissionsWithOptions(user, opts...)
}

// Deprecated: not exposed in v2, which declares no interface for its client: declare an interface
// in your own code with the methods you call. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-10.
type PermitInterface interface {
	// Deprecated: use permit.Client.Check of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-1.
	Check(user enforcement.User, action enforcement.Action, resource enforcement.Resource) (bool, error)
	// Deprecated: use permit.Client.BulkCheck of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-2.
	BulkCheck(requests ...enforcement.CheckRequest) ([]bool, error)
	// Deprecated: use permit.FilterObjects of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-3.
	FilterObjects(user enforcement.User, action enforcement.Action, context map[string]string, resources ...enforcement.ResourceI) ([]enforcement.ResourceI, error)
	// Deprecated: use permit.Client.AllTenantsCheck of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-23.
	AllTenantsCheck(user enforcement.User, action enforcement.Action, resource enforcement.Resource) ([]enforcement.TenantDetails, error)
	// Deprecated: use permit.Client.UserPermissions of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-15.
	GetUserPermissions(user enforcement.User, tenants ...string) (enforcement.UserPermissions, error)
	// Deprecated: use permit.Client.UserPermissions of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-15.
	GetUserPermissionsWithOptions(user enforcement.User, opts ...enforcement.UserPermissionsOption) (enforcement.UserPermissions, error)
	// Deprecated: use permit.UsersService.Sync of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-users-5.
	SyncUser(ctx context.Context, user models.UserCreate) (*models.UserRead, error)
}

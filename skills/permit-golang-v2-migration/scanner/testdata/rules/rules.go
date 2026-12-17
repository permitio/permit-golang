// Package rules uses v1 in each way that the scanner has a rule for, one declaration a rule.
package rules

import (
	"context"

	"github.com/permitio/permit-golang/pkg/api"             // v1: github.com/permitio/permit-golang/pkg/api
	"github.com/permitio/permit-golang/pkg/config"          // v1: github.com/permitio/permit-golang/pkg/config
	"github.com/permitio/permit-golang/pkg/enforcement"     // v1: github.com/permitio/permit-golang/pkg/enforcement
	failures "github.com/permitio/permit-golang/pkg/errors" // v1: github.com/permitio/permit-golang/pkg/errors
	"github.com/permitio/permit-golang/pkg/models"          // v1: github.com/permitio/permit-golang/pkg/models
	_ "github.com/permitio/permit-golang/pkg/openapi"       // v1: github.com/permitio/permit-golang/pkg/openapi
	"github.com/permitio/permit-golang/pkg/permit"          // v1: github.com/permitio/permit-golang/pkg/permit
)

// A name of a renamed import is reported under its package's name.
var _ = failures.NotFound // v1: errors.NotFound

// A name that v1 does not have, or that the model leaves out, is still reported.
var (
	_ = permit.Missing        // v1: permit.Missing
	_ = models.PtrString("x") // v1: models.PtrString
)

// The methods of a client, and of its services, which the client's fields lead to. The fields
// are no uses.
func services(c *permit.Client) { // v1: permit.Client
	c.SyncUser(context.Background(), models.UserCreate{}) // v1: permit.Client.SyncUser models.UserCreate
	c.Elements.LoginAs()                                  // v1: api.Elements.LoginAs
	users := c.Api.Users
	users.Delete()                       // v1: api.Users.Delete
	c.Api.Tenants.WaitForSync().Delete() // v1: api.Tenants.WaitForSync api.Tenants.Delete
	_ = permit.Client{Api: nil}          // v1: permit.Client
	c.Api.ConditionSets.Create()         // v1: api.ConditionSets.Create
	c.Api.Elements.LoginAs()             // v1: api.Elements.LoginAs
	c.Api.Environments.Create()          // v1: api.Environments.Create
	c.Api.ImplicitGrants.Create()        // v1: api.ImplicitGrants.Create
	c.Api.Projects.Create()              // v1: api.Projects.Create
	c.Api.ProxyConfigs.Create()          // v1: api.ProxyConfigs.Create
	c.Api.RelationshipTuples.Create()    // v1: api.RelationshipTuples.Create
	c.Api.ResourceActionGroups.Create()  // v1: api.ResourceActionGroups.Create
	c.Api.ResourceActions.Create()       // v1: api.ResourceActions.Create
	c.Api.ResourceAttributes.Create()    // v1: api.ResourceAttributes.Create
	c.Api.ResourceInstances.Create()     // v1: api.ResourceInstances.Create
	c.Api.ResourceRelations.Create()     // v1: api.ResourceRelations.Create
	c.Api.ResourceRoles.Create()         // v1: api.ResourceRoles.Create
	c.Api.Resources.Create()             // v1: api.Resources.Create
	c.Api.RoleAssignments.List()         // v1: api.RoleAssignments.List
	c.Api.Roles.Create()                 // v1: api.Roles.Create
	c.Api.Users.Create()                 // v1: api.Users.Create
}

// The results of the functions and methods that return a v1 value.
var (
	_ = permit.New().Check                                            // v1: permit.New permit.Client.Check
	_ = permit.NewPermit().Check                                      // v1: permit.NewPermit permit.Client.Check
	_ = config.NewConfigBuilder().WithPdpUrl().Build                  // v1: config.NewConfigBuilder config.PermitConfig.WithPdpUrl config.PermitConfig.Build
	_ = config.NewPermitConfig().Build().GetToken                     // v1: config.NewPermitConfig config.PermitConfig.Build config.PermitConfig.GetToken
	_ = config.PermitConfig{}.GetContext().GetProject                 // v1: config.PermitConfig config.PermitConfig.GetContext config.PermitContext.GetProject
	_ = config.NewPermitContext().GetContext().GetProject             // v1: config.NewPermitContext config.PermitContext.GetContext config.PermitContext.GetProject
	_ = enforcement.UserBuilder("u").WithEmail("e").Build().WithRoles // v1: enforcement.UserBuilder enforcement.User.WithEmail enforcement.User.Build enforcement.User.WithRoles
	_ = enforcement.ResourceBuilder("r").Build().GetID                // v1: enforcement.ResourceBuilder enforcement.Resource.Build enforcement.Resource.GetID
	_ = enforcement.NewPermitEnforcerClient().Check                   // v1: enforcement.NewPermitEnforcerClient enforcement.PermitEnforcer.Check
	_ = api.NewPermitApiClient().SetContext                           // v1: api.NewPermitApiClient api.PermitApiClient.SetContext
	_ = api.NewPermitBaseFactsApi().WaitForSync                       // v1: api.NewPermitBaseFactsApi api.PermitBaseFactsApi.WaitForSync
	_ = api.NewUsersApi().Create                                      // v1: api.NewUsersApi api.Users.Create
)

// A method promoted from an embedded type of v1, and a method expression.
type wrapper struct{ *permit.Client } // v1: permit.Client

func (w wrapper) check() { w.Check() } // v1: permit.Client.Check

var _ = (*permit.Client).AllTenantsCheck // v1: permit.Client permit.Client.AllTenantsCheck

// The methods and fields of a value of models: a constructor's result, a composite literal, a
// parameter, a field, a result of a function, and a constant.
type state struct{ user *models.UserRead } // v1: models.UserRead

func read() *models.UserRead { return nil } // v1: models.UserRead

func values(s state, r models.UserRead) { // v1: models.UserRead
	u := models.NewUserCreate("k")                     // v1: models.NewUserCreate
	u.SetEmail("e")                                    // v1: models.UserCreate.SetEmail
	_ = models.NewUserCreateWithDefaults().Key         // v1: models.NewUserCreateWithDefaults models.UserCreate.Key
	c := &models.UserCreate{Key: "k"}                  // v1: models.UserCreate
	_, _, _, _ = c.Key, r.Email, s.user.ID, read().Key // v1: models.UserCreate.Key models.UserRead.Email models.UserRead.ID models.UserRead.Key
	_ = models.STRING.Ptr()                            // v1: models.STRING models.AttributeType.Ptr
}

// What a call of the API or a method of models returns is not followed.
func results(c *permit.Client, r models.UserRead) { // v1: permit.Client models.UserRead
	u, _ := c.Api.Users.Get()     // v1: api.Users.Get
	_ = u.Email                   // v1 missed: models.UserRead.Email
	_ = r.GetAttributes().Missing // v1: models.UserRead.GetAttributes
}

// Names of the code's own: a local name that shadows an import, a method of error, and a method of
// a type with the name of one of v1.
type Client struct{}

func (Client) Check() {}

func own(c Client, err error) string {
	config := map[string]int{}
	_ = config.Build
	c.Check()
	return err.Error()
}

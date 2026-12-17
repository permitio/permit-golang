package permit

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// resourceClient returns a client of api with the scope of the project p and the environment e,
// and opts, whose PDP is a server that fails the test when anything reaches it.
func resourceClient(t *testing.T, api *mockpermit.Server, opts ...Option) *Client {
	t.Helper()
	return projectClient(t, api, append([]Option{WithScope("p", "e")}, opts...)...)
}

// resourceBlocksInEachState returns the actions, the attributes and the roles of a resource whose
// Optional fields are in each state: null, an empty value and left out.
func resourceBlocksInEachState() (map[string]models.ActionBlockEditable,
	map[string]models.AttributeBlockEditable, map[string]models.RoleBlockEditable,
) {
	null, empty := models.Null[string](), models.Some("")
	noAttributes := models.Null[models.Attributes]()
	emptyAttributes := models.Some(models.Attributes{})
	actions := map[string]models.ActionBlockEditable{
		"read":  {Description: null, Attributes: noAttributes},
		"share": {},
		"write": {Description: empty, Attributes: emptyAttributes},
	}
	attributes := map[string]models.AttributeBlockEditable{
		"owner":  {Type: models.AttributeTypeString, Description: null},
		"public": {Type: models.AttributeTypeBool},
		"size":   {Type: models.AttributeTypeNumber, Description: empty},
	}
	roles := map[string]models.RoleBlockEditable{
		"editor": {
			Name: "E", Description: null, Attributes: noAttributes,
			GrantedTo: models.Null[models.DerivedRoleBlockEdit](),
		},
		"reader": {Name: "R"},
		"writer": {
			Name: "W", Description: empty, Attributes: emptyAttributes,
			GrantedTo: models.Some(models.DerivedRoleBlockEdit{
				UsersWithRole: []models.DerivedRoleRuleCreate{},
			}),
		},
	}
	return actions, attributes, roles
}

// everyResourceField returns the maps of a resource with an entry each, every field of each entry
// set, and values that an encoder may change: 2^53+1, a line separator and <, > and &.
func everyResourceField() (map[string]models.ActionBlockEditable,
	map[string]models.AttributeBlockEditable, map[string]models.RoleBlockEditable,
) {
	actions := map[string]models.ActionBlockEditable{"read": {
		Name: "<R> & S", Description: models.Some("a" + fixtures.LineSeparator + "b"),
		Attributes: models.Some(models.Attributes{"n": fixtures.TwoPow53Plus1}),
	}}
	attributes := map[string]models.AttributeBlockEditable{
		"owner": {Type: models.AttributeTypeString, Description: models.Some("d")},
		"later": {Type: "added_later"},
	}
	roles := map[string]models.RoleBlockEditable{"editor": {
		Name: "E", Description: models.Some("d"), Permissions: []string{"read"},
		Attributes: models.Some(models.Attributes{}), Extends: []string{},
		GrantedTo: models.Some(models.DerivedRoleBlockEdit{
			UsersWithRole: []models.DerivedRoleRuleCreate{{
				Role: "admin", OnResource: "folder", LinkedByRelation: "parent",
				When: &models.DerivationSettings{NoDirectRolesOnObject: true},
			}},
			When: &models.DerivationSettings{},
		}),
	}}
	return actions, attributes, roles
}

// TestResourceBodies checks the bodies of Create, Replace and Update byte for byte against the
// golden files in testdata/golden: a create and a replace with the required fields only, which
// always send the actions, {} for an empty map and null for a nil one, and with every field; a
// replace that sends null, and one that sends an empty value, for each Optional field; the zero
// update, which sends {}; an update that sends null for each Optional field; one with each map
// nil, which sends none; one with each map empty, which sends {} for each; one with a partial map
// of actions, which sends that map as it is; one that sets every field; and a replace and an
// update whose actions, attributes and roles send null and an empty value for each Optional
// field, and leave it out.
func TestResourceBodies(t *testing.T) {
	actions, attributes, roles := everyResourceField()
	stateActions, stateAttributes, stateRoles := resourceBlocksInEachState()
	create := func(resource models.ResourceCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.Resources.Create(ctx, resource)
			return err
		}
	}
	replace := func(resource models.ResourceReplace) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.Resources.Replace(ctx, "r", resource)
			return err
		}
	}
	update := func(change models.ResourceUpdate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.Resources.Update(ctx, "r", change)
			return err
		}
	}
	empty := map[string]models.ActionBlockEditable{}
	checkGoldenBodies(t, map[string]goldenCall{
		"create_resource.required": create(models.ResourceCreate{
			Key: "r", Name: "R", Actions: empty,
		}),
		"create_resource.nil-actions": create(models.ResourceCreate{Key: "r", Name: "R"}),
		"create_resource.every-field": create(models.ResourceCreate{
			Key: "r", Name: "R", URN: "prn:p:e:r", Description: "d", Actions: actions,
			TypeAttributes: models.Attributes{"n": fixtures.TwoPow53Plus1},
			Attributes:     attributes, Roles: roles,
			Relations: map[string]string{"parent": "folder"},
		}),
		"replace_resource.required": replace(models.ResourceReplace{Name: "R", Actions: empty}),
		"replace_resource.every-field": replace(models.ResourceReplace{
			Name: "R", URN: "prn:p:e:r", Description: models.Some("d"), Actions: actions,
			TypeAttributes: models.Some(models.Attributes{}),
			Attributes:     attributes, Roles: roles,
			Relations: map[string]string{"parent": "folder"},
		}),
		"replace_resource.null": replace(models.ResourceReplace{
			Name: "R", Description: models.Null[string](), Actions: empty,
			TypeAttributes: models.Null[models.Attributes](),
		}),
		"replace_resource.empty": replace(models.ResourceReplace{
			Name: "R", Description: models.Some(""), Actions: empty,
			TypeAttributes: models.Some(models.Attributes{}),
		}),
		"replace_resource.blocks": replace(models.ResourceReplace{
			Name: "R", Actions: stateActions, Attributes: stateAttributes, Roles: stateRoles,
		}),
		"update_resource.unset": update(models.ResourceUpdate{}),
		"update_resource.null": update(models.ResourceUpdate{
			Description:    models.Null[string](),
			TypeAttributes: models.Null[models.Attributes](),
		}),
		"update_resource.empty-maps": update(models.ResourceUpdate{
			Actions: empty, TypeAttributes: models.Some(models.Attributes{}),
			Attributes: map[string]models.AttributeBlockEditable{},
			Roles:      map[string]models.RoleBlockEditable{}, Relations: map[string]string{},
		}),
		"update_resource.partial-map": update(models.ResourceUpdate{
			Actions: map[string]models.ActionBlockEditable{"read": {}},
		}),
		"update_resource.blocks": update(models.ResourceUpdate{
			Actions: stateActions, Attributes: stateAttributes, Roles: stateRoles,
		}),
		"update_resource.values": update(models.ResourceUpdate{
			Name: "R", URN: "prn:p:e:r", Description: models.Some(""), Actions: actions,
			TypeAttributes: models.Some(models.Attributes{"n": 1}),
			Attributes:     attributes, Roles: roles,
			Relations: map[string]string{"parent": "folder"},
		}),
	})
}

// TestResourceBodiesThatCannotBeJSON checks that a create, a replace and an update that hold a
// value that JSON cannot hold, in the type attributes of the resource or in the attributes of a
// role, are errors that match ErrInvalidConfig and name the operation, and send no request.
func TestResourceBodiesThatCannotBeJSON(t *testing.T) {
	api := mockpermit.NewAPI(t)
	c := resourceClient(t, api)
	_, createErr := c.Resources.Create(t.Context(), models.ResourceCreate{
		Key: "r", Name: "R", TypeAttributes: models.Attributes{"c": make(chan int)},
	})
	_, replaceErr := c.Resources.Replace(t.Context(), "r", models.ResourceReplace{
		Name: "R", TypeAttributes: models.Some(models.Attributes{"n": math.NaN()}),
	})
	_, updateErr := c.Resources.Update(t.Context(), "r", models.ResourceUpdate{
		Roles: map[string]models.RoleBlockEditable{"r": {
			Name: "R", Attributes: models.Some(models.Attributes{"f": func() {}}),
		}},
	})
	for op, err := range map[string]error{
		opCreateResource: createErr, opReplaceResource: replaceErr, opUpdateResource: updateErr,
	} {
		if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), op) {
			t.Errorf("%s returned %v, want an error that matches ErrInvalidConfig and names it",
				op, err)
		}
	}
	api.AssertUntouched()
}

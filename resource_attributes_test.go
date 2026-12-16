package permit

import (
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the attributes of a resource whose requests have a body, as
// mockpermit.Server.Handle takes them.
const (
	createResourceAttributeRoute = "POST /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/" +
		"attributes"
	updateResourceAttributeRoute = "PATCH /v2/schema/{proj_id}/{env_id}/resources/" +
		"{resource_id}/attributes/{attribute_id}"
)

// TestResourceAttributeBodies checks the bodies of Create and Update byte for byte against the
// golden files in testdata/golden: a create with the required fields only, and one with every
// field, with a type that the SDK does not know, which it sends as it is, and a description that
// an encoder may change, with a line separator and <, > and &; the zero update, which sends {};
// an update that sends null for the description; one that sends an empty description; and one
// that sets every field.
func TestResourceAttributeBodies(t *testing.T) {
	description := "<a>&" + fixtures.LineSeparator + "b"
	create := func(attribute models.ResourceAttributeCreate) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.ResourceAttributes.Create(t.Context(), "r", attribute)
			return err
		}
	}
	update := func(change models.ResourceAttributeUpdate) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.ResourceAttributes.Update(t.Context(), "r", "a", change)
			return err
		}
	}
	checkBodies(t, `{}`, []bodyCase{
		{
			"create_resource_attribute.required.golden", createResourceAttributeRoute,
			create(models.ResourceAttributeCreate{Key: "a", Type: models.AttributeTypeBool}),
		},
		{
			"create_resource_attribute.every-field.golden", createResourceAttributeRoute,
			create(models.ResourceAttributeCreate{
				Key: "a", Type: "geo_point", Description: description,
			}),
		},
		{
			"update_resource_attribute.unset.golden", updateResourceAttributeRoute,
			update(models.ResourceAttributeUpdate{}),
		},
		{
			"update_resource_attribute.null.golden", updateResourceAttributeRoute,
			update(models.ResourceAttributeUpdate{Description: models.Null[string]()}),
		},
		{
			"update_resource_attribute.empty-values.golden", updateResourceAttributeRoute,
			update(models.ResourceAttributeUpdate{Description: models.Some("")}),
		},
		{
			"update_resource_attribute.values.golden", updateResourceAttributeRoute,
			update(models.ResourceAttributeUpdate{
				Type: models.AttributeTypeObjectArray, Description: models.Some(description),
			}),
		},
	})
}

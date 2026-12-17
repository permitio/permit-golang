package permit

import (
	"context"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/models"
)

// TestResourceAttributeBodies checks the bodies of Create and Update byte for byte against the
// golden files in testdata/golden: a create with the required fields only, and one with every
// field, with a type that the SDK does not know, which it sends as it is, and a description that
// an encoder may change, with a line separator and <, > and &; the zero update, which sends {};
// an update that sends null for the description; one that sends an empty description; and one
// that sets every field.
func TestResourceAttributeBodies(t *testing.T) {
	description := "<a>&" + fixtures.LineSeparator + "b"
	create := func(attribute models.ResourceAttributeCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.ResourceAttributes.Create(ctx, "r", attribute)
			return err
		}
	}
	update := func(change models.ResourceAttributeUpdate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.ResourceAttributes.Update(ctx, "r", "a", change)
			return err
		}
	}
	checkGoldenBodies(t, map[string]goldenCall{
		"create_resource_attribute.required": create(models.ResourceAttributeCreate{
			Key: "a", Type: models.AttributeTypeBool,
		}),
		"create_resource_attribute.every-field": create(models.ResourceAttributeCreate{
			Key: "a", Type: "geo_point", Description: description,
		}),
		"update_resource_attribute.unset": update(models.ResourceAttributeUpdate{}),
		"update_resource_attribute.null": update(models.ResourceAttributeUpdate{
			Description: models.Null[string](),
		}),
		"update_resource_attribute.empty-values": update(models.ResourceAttributeUpdate{
			Description: models.Some(""),
		}),
		"update_resource_attribute.values": update(models.ResourceAttributeUpdate{
			Type: models.AttributeTypeObjectArray, Description: models.Some(description),
		}),
	})
}

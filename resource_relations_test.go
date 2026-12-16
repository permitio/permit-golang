package permit

import (
	"context"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/models"
)

// TestResourceRelationBodies checks the bodies of Create byte for byte: a relation with the
// required fields only; the zero relation, which still sends the key, the name and the subject,
// empty; and one with every field, whose description holds characters that an encoder may change.
func TestResourceRelationBodies(t *testing.T) {
	create := func(relation models.RelationCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.ResourceRelations.Create(ctx, "document", relation)
			return err
		}
	}
	checkGoldenBodies(t, map[string]goldenCall{
		"create_resource_relation.required": create(models.RelationCreate{
			Key: "parent", Name: "Parent", SubjectResource: "folder",
		}),
		"create_resource_relation.zero": create(models.RelationCreate{}),
		"create_resource_relation.every-field": create(models.RelationCreate{
			Key: "parent", Name: "Parent",
			Description:     "a" + fixtures.LineSeparator + "b <c> & d",
			SubjectResource: fixtures.UUIDKey,
		}),
	})
}

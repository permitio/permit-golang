package permit

import (
	"context"
	"testing"

	"github.com/permitio/permit-golang/v2/models"
)

// TestRelationshipTupleBodies checks the bodies of BulkCreate and BulkDelete, whose items are those
// of Create and Delete, byte for byte: a tuple in a tenant; one without a tenant, which leaves it
// out, whose subject holds characters that an encoder may escape; the zero tuple, which holds the
// subject, the relation and the object, empty; and nil tuples, which send [].
func TestRelationshipTupleBodies(t *testing.T) {
	create := func(tuples ...models.RelationshipTupleCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			return c.RelationshipTuples.BulkCreate(ctx, tuples)
		}
	}
	remove := func(tuples ...models.RelationshipTupleDelete) goldenCall {
		return func(ctx context.Context, c *Client) error {
			return c.RelationshipTuples.BulkDelete(ctx, tuples)
		}
	}
	checkGoldenBodies(t, map[string]goldenCall{
		"bulk_create_relationship_tuples.items": create(
			models.RelationshipTupleCreate{
				Subject: "folder:f1", Relation: "parent", Object: "document:doc-1",
				Tenant: "tenant-a",
			},
			models.RelationshipTupleCreate{
				Subject: "folder:<f&2>", Relation: "parent", Object: "document:doc-2",
			},
			models.RelationshipTupleCreate{},
		),
		"bulk_create_relationship_tuples.empty": create(),
		"bulk_delete_relationship_tuples.items": remove(
			models.RelationshipTupleDelete{
				Subject: "folder:f1", Relation: "parent", Object: "document:doc-1",
			},
			models.RelationshipTupleDelete{
				Subject: "folder:<f&2>", Relation: "parent", Object: "document:doc-2",
			},
			models.RelationshipTupleDelete{},
		),
		"bulk_delete_relationship_tuples.empty": remove(),
	})
}

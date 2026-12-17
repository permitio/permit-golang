package permit_test

import (
	"context"
	"fmt"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
)

// Make the folder folder:f1 the parent of the document document:doc-1 in the tenant tenant-a,
// list the relationship tuples of the folder, then the same relationship tuples with the details
// of their objects, and delete the new one. Without WithScope, the client acts on the environment
// of its API key, which it looks up with the first call.
func ExampleRelationshipTuplesService() {
	client, err := permit.New(
		permit.WithAPIKey(exampleAPIKey),
		permit.WithAPIURL(exampleAPIURL),
		permit.WithPDPURL(examplePDPURL),
	)
	if err != nil {
		fmt.Println(err)
		return
	}
	defer client.Close()

	ctx := context.Background()
	created, err := client.RelationshipTuples.Create(ctx, models.RelationshipTupleCreate{
		Subject: "folder:f1", Relation: "parent", Object: "document:doc-1", Tenant: "tenant-a",
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("created:", created.Subject, created.Relation, created.Object)

	opts := &permit.RelationshipTuplesListOptions{Subject: "folder:f1", Relation: "parent"}
	for tuple, err := range client.RelationshipTuples.All(ctx, opts) {
		if err != nil {
			fmt.Println(err)
			return
		}
		fmt.Println(tuple.Subject, tuple.Relation, tuple.Object, "in", tuple.Tenant)
	}

	page, err := client.RelationshipTuples.ListDetailed(ctx, opts)
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, tuple := range page.Data {
		if tuple.ObjectDetails != nil {
			fmt.Println(tuple.Object, "-", tuple.ObjectDetails.Resource,
				tuple.ObjectDetails.Attributes)
		}
	}

	err = client.RelationshipTuples.Delete(ctx, models.RelationshipTupleDelete{
		Subject: created.Subject, Relation: created.Relation, Object: created.Object,
	})
	fmt.Println("deleted:", err == nil)
	// Output:
	// created: folder:f1 parent document:doc-1
	// folder:f1 parent document:doc-1 in tenant-a
	// folder:f1 parent document:doc-2 in tenant-a
	// document:doc-1 - document map[pages:12]
	// document:doc-2 - document map[]
	// deleted: true
}

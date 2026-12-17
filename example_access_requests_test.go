package permit_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
)

// File an access request as alice, a user of the tenant acme, for the role editor, through the
// config access-requests of Permit Elements, of the type approval_flow; list the requests as
// carol, whose role in the tenant lets her review them, reading every page; and approve alice's
// request as carol, which gives alice the role. The routes of the access requests are in early
// access. The calls of AccessRequestsService act on the environment of the client's scope:
// WithScope gives it here, and without it, the client looks up the scope of its
// environment-level API key.
func ExampleAccessRequestsService() {
	client, err := permit.New(
		permit.WithAPIKey(exampleAPIKey),
		permit.WithAPIURL(exampleAPIURL),
		permit.WithPDPURL(examplePDPURL),
		permit.WithScope("my-project", "production"),
	)
	if err != nil {
		fmt.Println(err)
		return
	}
	defer client.Close()

	ctx := context.Background()
	alice := permit.ElementsUser{
		ElementsConfigKey: "access-requests", UserKey: "alice", TenantKey: "acme",
	}
	request, err := client.AccessRequests.Create(ctx, alice, models.AccessRequestUserCreate{
		Details: models.AccessRequestCreateDetails{Tenant: "acme", Role: "editor"},
		Reason:  "I edit the docs",
	})
	if errors.Is(err, permit.ErrUnauthorized) {
		fmt.Println("alice has no role in the tenant acme")
		return
	}
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("filed", request.ID, request.Status)

	carol := permit.ElementsUser{
		ElementsConfigKey: "access-requests", UserKey: "carol", TenantKey: "acme",
	}
	for listed, err := range client.AccessRequests.All(ctx, carol, nil) {
		if err != nil {
			fmt.Println(err)
			return
		}
		fmt.Println("request", listed.ID, listed.Status, "of", listed.RequestingUserEmail)
	}

	approved, err := client.AccessRequests.Approve(ctx, carol, request.ID,
		models.AccessRequestReview{ReviewerComment: "Welcome aboard"})
	if errors.Is(err, permit.ErrForbidden) {
		fmt.Println("carol may not review the request")
		return
	}
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(approved.Status, "with the comment", approved.ReviewerComment)
	// Output:
	// filed 00000000-0000-4000-8000-000000000811 pending
	// request 00000000-0000-4000-8000-000000000811 pending of alice@example.com
	// request 00000000-0000-4000-8000-000000000812 approved of bob@example.com
	// approved with the comment Welcome aboard
}

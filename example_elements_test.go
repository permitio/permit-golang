package permit_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
)

// Log in to Permit Elements as a user in a tenant, and send the user's browser to the URL of the
// reply, which completes the login. The credentials of the reply print a marker in their place,
// and encoding/json writes the marker too; read each with its Value method, such as to redirect
// the browser with http.Redirect(w, r, login.RedirectURL.Value(), http.StatusFound), or to send
// the login to the browser as JSON, with json.NewEncoder(w).Encode(forBrowser).
func ExampleElementsService() {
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

	login, err := client.Elements.LoginAs(context.Background(), models.UserLoginRequestInput{
		UserID: "alice", TenantID: "tenant-a",
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("token:", login.Token)
	fmt.Println("bearer token:", login.ElementBearerToken)
	fmt.Println("redirect URL:", login.RedirectURL)
	forBrowser := map[string]string{
		"token":                login.Token.Value(),
		"redirect_url":         login.RedirectURL.Value(),
		"element_bearer_token": login.ElementBearerToken.Value(),
	}
	fmt.Println("has a redirect URL:", forBrowser["redirect_url"] != "")
	// Output:
	// token: [REDACTED]
	// bearer token: [REDACTED]
	// redirect URL: [REDACTED]
	// has a redirect URL: true
}

// Log in to Permit Elements as carol, a user of the tenant acme whose role lets her review access
// requests, and act as her with the ElementsSession built from the reply: list the access
// requests through the config access-requests, of the type approval_flow. The call gives the
// tenant of the login as the Tenant filter, as every list of a session should: an ElementsSession
// holds no tenant, and the call adds no filter of its own. The calls of an ElementsSession act on
// the environment of the client's scope: WithScope gives it here, and without it, the client looks
// up the scope of its environment-level API key. Their routes are in early access.
func ExampleElementsService_session() {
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
	login, err := client.Elements.LoginAs(ctx, models.UserLoginRequestInput{
		UserID: "carol", TenantID: "acme",
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	session := permit.ElementsSession{
		ElementsConfigKey: "access-requests", Token: login.ElementBearerToken,
	}
	page, err := client.Elements.ListAccessRequests(ctx, session,
		&permit.ElementsAccessRequestsListOptions{Tenant: "acme"})
	if errors.Is(err, permit.ErrForbidden) {
		fmt.Println("carol's level in the config does not let her see access requests")
		return
	}
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, request := range page.Data {
		fmt.Println("request", request.ID, request.Status, "of", request.RequestingUserEmail)
	}
	// Output:
	// request 00000000-0000-4000-8000-000000000811 pending of alice@example.com
	// request 00000000-0000-4000-8000-000000000812 approved of bob@example.com
}

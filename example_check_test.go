package permit_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/permitio/permit-golang/v2"
)

// Ask the PDP whether a user may read one document, with the context of the request. Check
// returns false only when the PDP denies; a reply that is not a decision is an error that matches
// ErrMalformedDecision, never a silent false.
func ExampleClient_Check() {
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

	allowed, err := client.Check(context.Background(),
		permit.User{Key: "alice", Attributes: map[string]any{"department": "finance"}},
		"read",
		permit.Resource{Type: "document", Key: "2026-report", Tenant: "tenant-a"},
		permit.WithDecisionContext(map[string]any{"business_hours": true}),
	)
	if errors.Is(err, permit.ErrMalformedDecision) {
		fmt.Println("the PDP answered with no decision")
		return
	}
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("alice may read the report:", allowed)
	// Output:
	// alice may read the report: true
}

// Ask the PDP for several decisions in one request, for different users, actions, resources and
// tenants. The decisions come back in the order of the checks.
func ExampleClient_BulkCheck() {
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

	decisions, err := client.BulkCheck(context.Background(), []permit.CheckRequest{
		{
			User:     permit.User{Key: "alice"},
			Action:   "read",
			Resource: permit.Resource{Type: "document", Key: "2026-report", Tenant: "tenant-a"},
		},
		{
			User:     permit.User{Key: "bob"},
			Action:   "delete",
			Resource: permit.Resource{Type: "document", Key: "memo", Tenant: "tenant-b"},
			Context:  map[string]any{"business_hours": false},
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(decisions)
	// Output:
	// [true false]
}

// Give the checks of a bulk check a context that they share, such as where the request comes
// from. Each check sends the shared context with its own Context merged over it, key by key and
// into nested maps: here the second check sends
// {"request": {"ip": "192.0.2.1", "path": "/memo"}, "business_hours": false}.
func ExampleClient_BulkCheck_sharedContext() {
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

	alice := permit.User{Key: "alice"}
	decisions, err := client.BulkCheck(context.Background(), []permit.CheckRequest{
		{
			User:     alice,
			Action:   "read",
			Resource: permit.Resource{Type: "document", Key: "2026-report", Tenant: "tenant-a"},
		},
		{
			User:     alice,
			Action:   "edit",
			Resource: permit.Resource{Type: "document", Key: "memo", Tenant: "tenant-a"},
			Context: map[string]any{
				"request":        map[string]any{"path": "/memo"},
				"business_hours": false,
			},
		},
	}, permit.WithDecisionContext(map[string]any{
		"request": map[string]any{"ip": "192.0.2.1"},
	}))
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(decisions)
	// Output:
	// [true false]
}

// Keep the documents that a user may read, each checked as its own instance, in one request to
// the PDP. FilterObjects takes values of the application's own type, here document, with a
// function that returns the check of each, and returns the allowed values as they were given.
func ExampleFilterObjects() {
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

	type document struct {
		ID     string
		Title  string
		Tenant string
	}
	documents := []document{
		{ID: "2026-report", Title: "The 2026 report", Tenant: "tenant-a"},
		{ID: "memo", Title: "A memo", Tenant: "tenant-a"},
	}
	readable, err := permit.FilterObjects(context.Background(), client, documents,
		func(d document) permit.CheckRequest {
			return permit.CheckRequest{
				User:     permit.User{Key: "alice"},
				Action:   "read",
				Resource: permit.Resource{Type: "document", Key: d.ID, Tenant: d.Tenant},
			}
		})
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, d := range readable {
		fmt.Println(d.Title)
	}
	// Output:
	// The 2026 report
}

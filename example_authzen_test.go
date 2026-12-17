package permit_test

import (
	"context"
	"fmt"

	"github.com/permitio/permit-golang/v2"
)

// Ask the AuthZEN API of the PDP whether alice may read a document of tenant-a, ask the same of
// alice and bob in one batch, whose evaluations take the resource and the action of the batch,
// and list the users who may read the document, reading every page.
func ExampleAuthZENService() {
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
	alice := permit.AuthZENSubject{Type: "user", ID: "alice"}
	report := permit.AuthZENResource{
		Type: "document", ID: "2026-report", Properties: map[string]any{"tenant": "tenant-a"},
	}
	read := permit.AuthZENAction{Name: "read"}

	decision, err := client.AuthZEN.Evaluation(ctx, permit.AuthZENEvaluationRequest{
		Subject: alice, Resource: report, Action: read,
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("alice may read the report:", decision.Decision)

	subjects := []permit.AuthZENSubject{alice, {Type: "user", ID: "bob"}}
	decisions, err := client.AuthZEN.Evaluations(ctx, permit.AuthZENEvaluationsRequest{
		Resource: report,
		Action:   read,
		Evaluations: []permit.AuthZENEvaluationItem{
			{Subject: subjects[0]}, {Subject: subjects[1]},
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	for i, d := range decisions {
		fmt.Println(subjects[i].ID, "may read the report:", d.Decision)
	}

	search := permit.AuthZENSubjectSearchRequest{
		Subject: permit.AuthZENSearchSubject{Type: "user"}, Resource: report, Action: read,
	}
	for subject, err := range client.AuthZEN.SearchSubjectsAll(ctx, search) {
		if err != nil {
			fmt.Println(err)
			return
		}
		fmt.Println("a reader of the report:", subject.ID)
	}
	// Output:
	// alice may read the report: true
	// alice may read the report: true
	// bob may read the report: false
	// a reader of the report: alice
}

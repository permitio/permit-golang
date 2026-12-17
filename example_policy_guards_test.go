package permit_test

import (
	"context"
	"fmt"
	"time"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
)

// Create a policy guard scope that guards a project, add a rule to it that lets viewers read
// documents in every environment of the project, and list the rules of the scope. Policy guards
// are in early access. Their calls need no scope of the client, so a client with an
// organization-level API key, whose scope has no project and no environment, needs no
// WithScope.
func ExamplePolicyGuardsService() {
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
	scope, err := client.PolicyGuards.CreateScope(ctx, models.PolicyGuardScopeCreate{
		Key:     "new-scope",
		Details: []models.PolicyGuardScopeDetailCreate{{ProjectID: "my-project"}},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(scope.Key, "guards", len(scope.Details), "project")

	task, err := client.PolicyGuards.CreateRule(ctx, scope.Key, models.PolicyGuardRuleCreate{
		IsAllowed: true, ResourceKey: "document", RoleKey: "viewer", ActionKey: "read",
	}, &permit.TaskOptions{Wait: 5 * time.Second})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("the task that applies the rule is", task.Status)

	for rule, err := range client.PolicyGuards.AllRules(ctx, scope.Key, nil) {
		if err != nil {
			fmt.Println(err)
			return
		}
		fmt.Printf("%s on %s: allowed=%t\n", rule.ActionKey, rule.ResourceKey, rule.IsAllowed)
	}
	// Output:
	// new-scope guards 1 project
	// the task that applies the rule is processing
	// read on document: allowed=true
	// delete on document: allowed=false
}

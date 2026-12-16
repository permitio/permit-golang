package permit_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
)

// Create a config of Permit Elements for the management of the users of a tenant, which gives
// the role admin the permission level LEVEL_1 and sends the component's events to a webhook, list
// the configs, reading every page, rename the config, and delete it. The routes of the configs are
// in early access. The calls of ElementsConfigsService act on the environment of the client's
// scope: WithScope gives it here, and without it, the client looks up the scope of its
// environment-level API key. The webhook URL is a placeholder: the API takes only a host that
// resolves to public addresses, so give the URL of your own server.
func ExampleElementsConfigsService() {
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
	config, err := client.ElementsConfigs.Create(ctx, models.ElementsConfigCreate{
		Key:          "user-management",
		Name:         "User management",
		ElementsType: models.ElementsTypeUserManagement,
		Settings:     map[string]any{"primary_color": "#3366ff"},
		RolesToLevels: map[models.ElementsPermissionLevel][]string{
			models.ElementsPermissionLevel1: {"admin"},
		},
		Webhook: &models.WebhookCreateWithElements{
			URL:         "https://hooks.example.com/elements",
			BearerToken: models.NewSecret("example-webhook-token"),
		},
	})
	if errors.Is(err, permit.ErrConflict) {
		fmt.Println("the environment has a config user-management already")
		return
	}
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("created", config.Key, "of type", config.ElementsType)

	for config, err := range client.ElementsConfigs.All(ctx, nil) {
		if err != nil {
			fmt.Println(err)
			return
		}
		fmt.Println("config:", config.Key, config.ElementsType)
	}

	config, err = client.ElementsConfigs.Update(ctx, config.Key, models.ElementsConfigUpdate{
		Name: "Users",
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("renamed to", config.Name)

	if err := client.ElementsConfigs.Delete(ctx, config.Key); err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("deleted the config")
	// Output:
	// created user-management of type user_management
	// config: user-management user_management
	// config: audit-log audit_log
	// renamed to Users
	// deleted the config
}

package permit_test

import (
	"context"
	"encoding/json"
	"iter"
	"net/http"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// The error bodies of the Permit API in the wire cases of the configs of Permit Elements.
const (
	elementsConfigForbiddenBody = `{"error_code":"FORBIDDEN","title":"Forbidden",` +
		`"message":"the API key may not act on the Elements configs of the environment",` +
		`"id":"req-50"}`
	elementsConfigNotFoundBody = `{"error_code":"NOT_FOUND","title":"Not Found",` +
		`"message":"the Elements config does not exist","id":"req-51"}`
	elementsConfigConflictBody = `{"error_code":"DUPLICATE_ENTITY","title":"Conflict",` +
		`"message":"an Elements config with the key user-management exists already",` +
		`"id":"req-52"}`
	elementsConfigMissingURLBody = `{"detail":[{"loc":["body","webhook","url"],` +
		`"msg":"field required","type":"value_error.missing"}]}`
)

// elementsRole returns a role of the reply fixtures of the configs, of the tenant resource.
func elementsRole(id int, key, name string) models.PermissionLevelRoleRead {
	return models.PermissionLevelRoleRead{
		ID: resourceID(id), Key: key, Name: name, ResourceID: resourceID(513),
	}
}

// elementsWebhook returns the webhook of the config user-management of the reply fixtures, last
// changed at updated.
func elementsWebhook(updated string) *models.WebhookRead {
	return &models.WebhookRead{
		Type: models.WebhookTypeElements, ID: resourceID(521),
		OrganizationID: exampleOrganizationID, ProjectID: exampleProjectID,
		EnvironmentID: exampleEnvironmentID, CreatedAt: at("2026-10-15T08:00:00Z"),
		UpdatedAt: at(updated), URL: "https://hooks.example.com/elements",
	}
}

// userManagementConfig is the config user-management of the reply fixtures
// get_elements_config.200.json and create_elements_config.200.json, with every field. Its settings
// hold the number as a json.Number, as the client decodes it.
func userManagementConfig() *models.ElementsConfigRead {
	return &models.ElementsConfigRead{
		Key: "user-management", ID: resourceID(501), OrganizationID: exampleOrganizationID,
		ProjectID: exampleProjectID, EnvironmentID: exampleEnvironmentID,
		CreatedAt: at("2026-10-15T08:00:00Z"), UpdatedAt: at("2026-10-15T08:00:00Z"),
		IsActive: true, Name: "User management", ElementsType: models.ElementsTypeUserManagement,
		Settings: map[string]any{
			"primary_color": "#3366ff", "max_users": json.Number("50"), "show_header": true,
		},
		EmailNotifications: true,
		RolesToLevels: map[models.ElementsPermissionLevel][]models.PermissionLevelRoleRead{
			models.ElementsPermissionLevel1:      {elementsRole(511, "admin", "Admin")},
			models.ElementsPermissionLevel2:      {elementsRole(512, "viewer", "Viewer")},
			models.ElementsPermissionLevelHidden: {},
		},
		Webhook: elementsWebhook("2026-10-15T08:00:00Z"),
	}
}

// listedElementsConfigs are the configs of the reply fixture list_elements_configs.200.json:
// user-management, and audit-log, which has no webhook and leaves out its email notifications.
func listedElementsConfigs() []models.ElementsConfigRead {
	audit := models.ElementsConfigRead{
		Key: "audit-log", ID: resourceID(502), OrganizationID: exampleOrganizationID,
		ProjectID: exampleProjectID, EnvironmentID: exampleEnvironmentID,
		CreatedAt: at("2026-10-14T09:30:00Z"), UpdatedAt: at("2026-10-14T10:00:00Z"),
		IsActive: true, Name: "Audit log", ElementsType: models.ElementsTypeAuditLog,
		Settings: map[string]any{},
		RolesToLevels: map[models.ElementsPermissionLevel][]models.PermissionLevelRoleRead{
			models.ElementsPermissionLevel1: {elementsRole(511, "admin", "Admin")},
		},
	}
	return []models.ElementsConfigRead{*userManagementConfig(), audit}
}

// updatedElementsConfig is the config of the reply fixture update_elements_config.200.json,
// renamed, without email notifications, and with its webhook changed at the time of the update.
func updatedElementsConfig() *models.ElementsConfigRead {
	c := userManagementConfig()
	c.Name, c.EmailNotifications = "Users", false
	c.UpdatedAt = at("2026-10-15T13:00:00.123456")
	c.Webhook = elementsWebhook("2026-10-15T13:00:00.123456")
	return c
}

// firstElementsConfigs returns the first n configs of seq, stopping the loop there, or the first
// error it yields.
func firstElementsConfigs(seq iter.Seq2[models.ElementsConfigRead, error], n int,
) ([]models.ElementsConfigRead, error) {
	var got []models.ElementsConfigRead
	for config, err := range seq {
		if err != nil {
			return nil, err
		}
		got = append(got, config)
		if len(got) == n {
			break
		}
	}
	return got, nil
}

// elementsConfigCases returns the wire cases of the configs of Permit Elements of an environment.
// Each sends one request to the API, along a route of /v2/elements/ that the runner's scope fills,
// p and e, as WithScope gives it, and none runs through the PDP container, which does not serve
// them. The keys of the configs hold characters that the path escapes, a slash, a percent sign and
// a letter outside ASCII, as a/b and 50%é do, and a key has a leading dot, .hidden, which the path
// sends as it is. Delete sends its key without the /config segment of the other routes, as the
// spec's route has it. Create and Update send the bearer token of a webhook as the credential.
func elementsConfigCases() []wireCase {
	const (
		configsRoute = "/v2/elements/{proj_id}/{env_id}/config"
		configRoute  = configsRoute + "/{elements_config_id}"
		deleteRoute  = "/v2/elements/{proj_id}/{env_id}/{elements_config_id}"
		configs      = "/v2/elements/p/e/config"
	)
	forbidden := func(op, method, route string) *permit.Error {
		e := projectError(op, method, route, http.StatusForbidden, elementsConfigForbiddenBody)
		e.Code, e.Title, e.RequestID = "FORBIDDEN", "Forbidden", "req-50"
		e.Detail = "the API key may not act on the Elements configs of the environment"
		return e
	}
	listErr := projectError("list_elements_configs", http.MethodGet, configsRoute,
		http.StatusUnprocessableEntity, perPageBody)
	listErr.Detail = "query.per_page: ensure this value is less than or equal to 100"
	getErr := projectError("get_elements_config", http.MethodGet, configRoute,
		http.StatusNotFound, elementsConfigNotFoundBody)
	getErr.Code, getErr.Title, getErr.RequestID = "NOT_FOUND", "Not Found", "req-51"
	getErr.Detail = "the Elements config does not exist"
	createErr := projectError("create_elements_config", http.MethodPost, configsRoute,
		http.StatusConflict, elementsConfigConflictBody)
	createErr.Code, createErr.Title, createErr.RequestID = "DUPLICATE_ENTITY", "Conflict",
		"req-52"
	createErr.Detail = "an Elements config with the key user-management exists already"
	updateErr := projectError("update_elements_config", http.MethodPatch, configRoute,
		http.StatusUnprocessableEntity, elementsConfigMissingURLBody)
	updateErr.Detail = "body.webhook.url: field required"
	return []wireCase{
		{
			Method: "ElementsConfigsService.List",
			Op:     "list_elements_configs",
			Route:  "GET " + configsRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.ElementsConfigs.List(ctx, &permit.ListOptions{Page: 2, PerPage: 10})
			},
			Request: wireRequest{RawPath: configs, RawQuery: "page=2&per_page=10"},
			Reply:   mockpermit.Reply{Body: replyFixture("list_elements_configs.200.json")},
			WantResult: &permit.Page[models.ElementsConfigRead]{
				Data: listedElementsConfigs(), Page: 2, PerPage: 10, TotalCount: new(2),
				PageCount: new(1),
			},
			ErrorReply: mockpermit.Reply{Status: http.StatusUnprocessableEntity, Body: perPageBody},
			WantErr:    listErr,
		},
		{
			Method: "ElementsConfigsService.All",
			Op:     "list_elements_configs",
			Route:  "GET " + configsRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return firstElementsConfigs(c.ElementsConfigs.All(ctx, nil), 2)
			},
			Request:    wireRequest{RawPath: configs, RawQuery: "page=1&per_page=100"},
			Reply:      mockpermit.Reply{Body: replyFixture("list_elements_configs.200.json")},
			WantResult: listedElementsConfigs(),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: elementsConfigForbiddenBody,
			},
			WantErr: forbidden("list_elements_configs", http.MethodGet, configsRoute),
		},
		{
			Method: "ElementsConfigsService.Get",
			Op:     "get_elements_config",
			Route:  "GET " + configRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.ElementsConfigs.Get(ctx, "a/b")
			},
			Request:    wireRequest{RawPath: configs + "/a%2Fb"},
			Reply:      mockpermit.Reply{Body: replyFixture("get_elements_config.200.json")},
			WantResult: userManagementConfig(),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusNotFound, Body: elementsConfigNotFoundBody,
			},
			WantErr: getErr,
		},
		{
			Method: "ElementsConfigsService.Create",
			Op:     "create_elements_config",
			Route:  "POST " + configsRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.ElementsConfigs.Create(ctx, models.ElementsConfigCreate{
					Key:          "user-management",
					Name:         "User management",
					ElementsType: models.ElementsTypeUserManagement,
					Settings: map[string]any{
						"primary_color": "#3366ff", "max_users": 50, "show_header": true,
					},
					EmailNotifications: true,
					RolesToLevels: map[models.ElementsPermissionLevel][]string{
						models.ElementsPermissionLevel1:      {"admin"},
						models.ElementsPermissionLevel2:      {"viewer"},
						models.ElementsPermissionLevelHidden: {},
					},
					Webhook: &models.WebhookCreateWithElements{
						URL:         "https://hooks.example.com/elements",
						BearerToken: models.NewSecret("opaque-hook-value"),
					},
				})
			},
			Request: wireRequest{
				RawPath: configs,
				Body: `{"key":"user-management","name":"User management",` +
					`"elements_type":"user_management","settings":{"max_users":50,` +
					`"primary_color":"#3366ff","show_header":true},"email_notifications":true,` +
					`"roles_to_levels":{"HIDDEN":[],"LEVEL_1":["admin"],"LEVEL_2":["viewer"]},` +
					`"webhook":{"url":"https://hooks.example.com/elements",` +
					`"bearer_token":"opaque-hook-value"}}`,
			},
			Reply:      mockpermit.Reply{Body: replyFixture("create_elements_config.200.json")},
			WantResult: userManagementConfig(),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusConflict, Body: elementsConfigConflictBody,
			},
			WantErr: createErr,
		},
		{
			Method: "ElementsConfigsService.Update",
			Op:     "update_elements_config",
			Route:  "PATCH " + configRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.ElementsConfigs.Update(ctx, ".hidden", models.ElementsConfigUpdate{
					Name: "Users", EmailNotifications: new(false),
					Webhook: &models.WebhookUpdate{
						URL:         "https://hooks.example.com/elements",
						BearerToken: models.NewSecret("opaque-hook-value"),
					},
				})
			},
			Request: wireRequest{
				RawPath: configs + "/.hidden",
				Body: `{"name":"Users","email_notifications":false,"roles_to_levels":{},` +
					`"webhook":{"url":"https://hooks.example.com/elements",` +
					`"bearer_token":"opaque-hook-value"}}`,
			},
			Reply:      mockpermit.Reply{Body: replyFixture("update_elements_config.200.json")},
			WantResult: updatedElementsConfig(),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusUnprocessableEntity, Body: elementsConfigMissingURLBody,
			},
			WantErr: updateErr,
		},
		{
			Method: "ElementsConfigsService.Delete",
			Op:     "delete_elements_config",
			Route:  "DELETE " + deleteRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return wireNoResult{}, c.ElementsConfigs.Delete(ctx, "50%é")
			},
			Request:    wireRequest{RawPath: "/v2/elements/p/e/50%25%C3%A9"},
			Reply:      mockpermit.Reply{Status: http.StatusNoContent},
			WantResult: wireNoResult{},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: elementsConfigForbiddenBody,
			},
			WantErr: forbidden("delete_elements_config", http.MethodDelete, deleteRoute),
		},
	}
}

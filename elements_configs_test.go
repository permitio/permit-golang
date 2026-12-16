package permit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/redact"
	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the configs of Permit Elements, as mockpermit.Server.Handle takes them.
const (
	elementsConfigsPath       = "/v2/elements/{proj_id}/{env_id}/config"
	listElementsConfigsRoute  = "GET " + elementsConfigsPath
	createElementsConfigRoute = "POST " + elementsConfigsPath
	getElementsConfigRoute    = "GET " + elementsConfigsPath + "/{elements_config_id}"
	updateElementsConfigRoute = "PATCH " + elementsConfigsPath + "/{elements_config_id}"
)

// The credentials of the tests of the bearer tokens of the webhooks of the configs. None has the
// shape of a Permit API key, which the client hides whatever it holds, so only the scrub of the
// field bearer_token and the client's Set hide them.
const (
	elementsHookValue      = "opaque-hook-value"
	elementsOtherHookValue = "opaque-other-hook-value"
)

// elementsConfigReadBody is the body of a reply of the API that holds a config, as each call of
// one config returns it.
const elementsConfigReadBody = `{"key":"user-management","id":` +
	`"00000000-0000-4000-8000-000000000501","name":"User management",` +
	`"elements_type":"user_management","settings":{},"roles_to_levels":{}}`

// elementsConfigFields is the config of the tests, as a create sends it.
var elementsConfigFields = models.ElementsConfigCreate{
	Key: "user-management", Name: "User management",
	ElementsType: models.ElementsTypeUserManagement,
	Settings:     map[string]any{"primary_color": "#3366ff"},
	RolesToLevels: map[models.ElementsPermissionLevel][]string{
		models.ElementsPermissionLevel1: {"admin"},
	},
}

// TestElementsConfigsAllGetsTheScopeInEachLoop checks that All, without WithScope, looks up the
// scope in each loop over the iterator, before its first page, and not when it is called: a
// lookup that fails ends that loop with its error, and the next loop looks the scope up again.
func TestElementsConfigsAllGetsTheScopeInEachLoop(t *testing.T) {
	const body = `{"error_code":"FORBIDDEN","title":"Forbidden","message":"no"}`
	api := mockpermit.NewAPI(t)
	api.Handle(scopeRoute, mockpermit.Reply{Status: http.StatusForbidden, Body: body},
		scopeReply(t, ""))
	api.Handle(listElementsConfigsRoute,
		mockpermit.Reply{Body: `{"data":[` + elementsConfigReadBody + `],"total_count":1}`})
	seq := projectClient(t, api).ElementsConfigs.All(t.Context(), nil)
	if items, errs := collect(t, seq); len(items) != 0 || len(errs) != 1 ||
		!errors.Is(errs[0], ErrForbidden) {
		t.Errorf("the first loop yielded %d configs and the errors %v, want one error that "+
			"matches ErrForbidden", len(items), errs)
	}
	if items, errs := collect(t, seq); len(items) != 1 || errs != nil {
		t.Errorf("the second loop yielded %d configs and the errors %v, want 1", len(items), errs)
	}
	var paths []string
	for _, r := range api.Requests() {
		paths = append(paths, r.RawPath)
	}
	want := []string{
		"/v2/api-key/scope", "/v2/api-key/scope",
		"/v2/elements/" + scopeProjectID + "/" + scopeEnvironmentID + "/config",
	}
	if diff := cmp.Diff(want, paths); diff != "" {
		t.Errorf("the requests differ (-want +got):\n%s", diff)
	}
}

// TestElementsConfigBodies checks the bodies of Create and Update byte for byte against the
// golden files in testdata/golden: a create and an update with every field, whose values keep
// <, > and & as they are, and whose webhook sends the credential of its bearer token; a create
// with the required fields only, and the zero create, which send {} for nil settings and for nil
// roles of the levels and leave out the email notifications and the webhook; a webhook without a
// bearer token, which leaves it out; the zero update, which sends only {} for the roles of the
// levels, as the spec requires them; and an update with empty settings and email notifications of
// false, which sends both.
func TestElementsConfigBodies(t *testing.T) {
	every := models.ElementsConfigCreate{
		Key: "user-management", Name: "<Users> & " + fixtures.LineSeparator + "co",
		ElementsType: models.ElementsTypeUserManagement,
		Settings: map[string]any{
			"primary_color": "#3366ff", "max_users": 50, "show_header": true,
		},
		EmailNotifications: true,
		RolesToLevels: map[models.ElementsPermissionLevel][]string{
			models.ElementsPermissionLevel1:      {"admin", fixtures.UUIDKey},
			models.ElementsPermissionLevel2:      {"viewer"},
			models.ElementsPermissionLevelHidden: {},
		},
		Webhook: &models.WebhookCreateWithElements{
			URL:         "https://hooks.example.com/elements?a=<b>&c",
			BearerToken: models.NewSecret(elementsHookValue),
		},
	}
	required := models.ElementsConfigCreate{
		Key: "audit-log", Name: "Audit log", ElementsType: models.ElementsTypeAuditLog,
	}
	noToken := required
	noToken.Webhook = &models.WebhookCreateWithElements{URL: "https://hooks.example.com/e"}
	everyUpdate := models.ElementsConfigUpdate{
		Name: every.Name, ElementsType: models.ElementsTypeApprovalFlow,
		Settings: every.Settings, EmailNotifications: new(true),
		RolesToLevels: map[models.ElementsPermissionLevel][]string{
			models.ElementsPermissionLevel3: {"editor"},
		},
		Webhook: &models.WebhookUpdate{
			URL: "https://hooks.example.com/v2", BearerToken: models.NewSecret(elementsHookValue),
		},
	}
	falseAndEmpty := models.ElementsConfigUpdate{
		Settings: map[string]any{}, EmailNotifications: new(false),
	}
	create := func(config models.ElementsConfigCreate) func(context.Context, *Client) error {
		return func(ctx context.Context, c *Client) error {
			_, err := c.ElementsConfigs.Create(ctx, config)
			return err
		}
	}
	update := func(u models.ElementsConfigUpdate) func(context.Context, *Client) error {
		return func(ctx context.Context, c *Client) error {
			_, err := c.ElementsConfigs.Update(ctx, "user-management", u)
			return err
		}
	}
	for _, tc := range []struct {
		golden string
		route  string
		call   func(context.Context, *Client) error
	}{
		{"create_elements_config.every-field.golden", createElementsConfigRoute, create(every)},
		{"create_elements_config.required.golden", createElementsConfigRoute, create(required)},
		{
			"create_elements_config.zero.golden", createElementsConfigRoute,
			create(models.ElementsConfigCreate{}),
		},
		{
			"create_elements_config.webhook-without-token.golden", createElementsConfigRoute,
			create(noToken),
		},
		{
			"update_elements_config.every-field.golden", updateElementsConfigRoute,
			update(everyUpdate),
		},
		{
			"update_elements_config.zero.golden", updateElementsConfigRoute,
			update(models.ElementsConfigUpdate{}),
		},
		{
			"update_elements_config.false-and-empty.golden", updateElementsConfigRoute,
			update(falseAndEmpty),
		},
	} {
		t.Run(tc.golden, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(tc.route, mockpermit.Reply{Body: elementsConfigReadBody})
			if err := tc.call(t.Context(), resourceClient(t, api)); err != nil {
				t.Fatalf("the call returned %v", err)
			}
			requests := api.Requests()
			if len(requests) != 1 {
				t.Fatalf("the call sent %d requests, want 1", len(requests))
			}
			requests[0].ExpectBytes(t, filepath.Join("testdata", "golden", tc.golden))
		})
	}
}

// TestElementsConfigModelsHideTheToken checks that the models of a create and an update encode
// and print the marker in place of the bearer token of their webhook, so that an application
// that logs or encodes them shows no credential, while the calls send it.
func TestElementsConfigModelsHideTheToken(t *testing.T) {
	create := models.ElementsConfigCreate{Webhook: &models.WebhookCreateWithElements{
		URL: "https://hooks.example.com/e", BearerToken: models.NewSecret(elementsHookValue),
	}}
	update := models.ElementsConfigUpdate{Webhook: &models.WebhookUpdate{
		URL: "https://hooks.example.com/e", BearerToken: models.NewSecret(elementsHookValue),
	}}
	scanner := canary.NewScanner(elementsHookValue)
	for _, v := range []any{create, update, *create.Webhook, *update.Webhook} {
		encoded, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("json.Marshal(%T) returned %v", v, err)
		}
		out := fmt.Sprintf("%v %+v %#v %s", v, v, v, encoded)
		_, _ = scanner.Write([]byte(out))
		if !strings.Contains(string(encoded), redact.Marker) {
			t.Errorf("json.Marshal(%T) = %s, want the marker in place of the bearer token", v,
				encoded)
		}
	}
	scanner.Check(t)
}

// TestElementsConfigTokensJoinTheClientSet checks that the bearer token of a webhook that Create
// or Update sends joins the client's Set when it has at least 8 bytes, and not when it has fewer,
// so that the error of the call itself and of a later call, and the client's Debug lines, hold
// the marker in its place wherever the reply echoes it: in the input of a 422, in a message and
// in a detail; and that the token of 7 bytes keeps the diagnostics that hold it.
func TestElementsConfigTokensJoinTheClientSet(t *testing.T) {
	echoes := map[string]func(value string) string{
		"the input of the webhook": func(value string) string {
			return `{"detail":[{"loc":["body","webhook"],"msg":"value is not valid",` +
				`"type":"value_error","input":{"url":"u","bearer_token":"` + value + `"}}]}`
		},
		"a message": func(value string) string {
			return `{"error_code":"VALIDATION_ERROR","title":"Unprocessable",` +
				`"message":"the token ` + value + ` is not valid"}`
		},
		"a detail": func(value string) string {
			return `{"detail":"the token ` + value + ` is not valid"}`
		},
	}
	calls := map[string]struct {
		route string
		call  func(ctx context.Context, c *Client, token string) error
	}{
		"Create": {createElementsConfigRoute, func(ctx context.Context, c *Client,
			token string,
		) error {
			config := elementsConfigFields
			config.Webhook = &models.WebhookCreateWithElements{
				URL: "https://hooks.example.com/e", BearerToken: models.NewSecret(token),
			}
			_, err := c.ElementsConfigs.Create(ctx, config)
			return err
		}},
		"Update": {updateElementsConfigRoute, func(ctx context.Context, c *Client,
			token string,
		) error {
			_, err := c.ElementsConfigs.Update(ctx, "k", models.ElementsConfigUpdate{
				Webhook: &models.WebhookUpdate{
					URL: "https://hooks.example.com/e", BearerToken: models.NewSecret(token),
				},
			})
			return err
		}},
	}
	for echoName, echo := range echoes {
		for callName, m := range calls {
			t.Run(echoName+"/"+callName, func(t *testing.T) {
				logger, logged := debugLog()
				api := mockpermit.NewAPI(t)
				reply := mockpermit.Reply{
					Status: http.StatusUnprocessableEntity, Body: echo(elementsHookValue),
				}
				api.Handle(m.route, reply)
				api.Handle(getElementsConfigRoute, reply)
				c := resourceClient(t, api, WithLogger(logger))
				err := m.call(t.Context(), c, elementsHookValue)
				_, later := c.ElementsConfigs.Get(t.Context(), "k")
				scanner := canary.NewScanner(elementsHookValue)
				for _, err := range []error{err, later} {
					e := mustError(t, err)
					if e.StatusCode != http.StatusUnprocessableEntity ||
						!bytes.Contains(e.Body, []byte(redact.Marker)) {
						t.Errorf("the call returned %+v, want the 422 with the marker in its "+
							"body", err)
					}
					_, _ = fmt.Fprintf(scanner, "%v %+v %#v %s %s %s", err, err, e, e.Body,
						e.Detail, e.Title)
				}
				_, _ = scanner.Write(logged())
				scanner.Check(t)
				if !c.secrets.Contains(elementsHookValue) {
					t.Errorf("the token that %s sent did not join the client's Set", callName)
				}
			})
		}
	}
	t.Run("a token of 7 bytes", func(t *testing.T) {
		const short = "token-7"
		api := mockpermit.NewAPI(t)
		api.Handle(updateElementsConfigRoute, mockpermit.Reply{
			Status: http.StatusBadRequest, Body: `{"detail":"the token ` + short + ` is bad"}`,
		})
		c := resourceClient(t, api)
		err := calls["Update"].call(t.Context(), c, short)
		if got, want := mustError(t, err).Detail, "the token "+short+" is bad"; got != want {
			t.Errorf("Detail = %q, want %q", got, want)
		}
		if c.secrets.Contains(short) {
			t.Errorf("the client's Set holds the token of 7 bytes %s", short)
		}
	})
}

// TestElementsConfigWebhookSendsOtherTokens checks that each of two updates sends the credential
// of the bearer token of its own webhook, and that both join the client's Set.
func TestElementsConfigWebhookSendsOtherTokens(t *testing.T) {
	api := mockpermit.NewAPI(t)
	api.Handle(updateElementsConfigRoute, mockpermit.Reply{Body: elementsConfigReadBody},
		mockpermit.Reply{Body: elementsConfigReadBody})
	c := resourceClient(t, api)
	for _, token := range []string{elementsHookValue, elementsOtherHookValue} {
		if _, err := c.ElementsConfigs.Update(t.Context(), "k", models.ElementsConfigUpdate{
			Webhook: &models.WebhookUpdate{
				URL: "https://hooks.example.com/e", BearerToken: models.NewSecret(token),
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	requests := api.Requests()
	if len(requests) != 2 {
		t.Fatalf("the calls sent %d requests, want 2", len(requests))
	}
	for i, token := range []string{elementsHookValue, elementsOtherHookValue} {
		requests[i].ExpectJSON(t, `{"roles_to_levels":{},"webhook":`+
			`{"url":"https://hooks.example.com/e","bearer_token":"`+token+`"}}`)
		if !c.secrets.Contains(token) {
			t.Errorf("the token %s did not join the client's Set", token)
		}
	}
}

package permit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/redact"
	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the proxy configs that the tests use, as mockpermit.Server.Handle takes them.
const (
	listProxyConfigsRoute  = "GET /v2/facts/{proj_id}/{env_id}/proxy_configs"
	createProxyConfigRoute = "POST /v2/facts/{proj_id}/{env_id}/proxy_configs"
	getProxyConfigRoute    = "GET /v2/facts/{proj_id}/{env_id}/proxy_configs/" +
		"{proxy_config_id}"
	updateProxyConfigRoute = "PATCH /v2/facts/{proj_id}/{env_id}/proxy_configs/" +
		"{proxy_config_id}"
	deleteProxyConfigRoute = "DELETE /v2/facts/{proj_id}/{env_id}/proxy_configs/" +
		"{proxy_config_id}"
)

// The credentials of the tests of the secrets of the proxy configs. None has the shape of a
// Permit API key, which the client hides whatever it holds, so only the scrub of the field secret
// and the client's Set hide them.
const (
	proxyBearerValue = "opaque-bearer-value"
	proxyBasicValue  = "opaque-user:opaque-pass"
	proxyHeaderValue = "opaque-header-value"
	proxyRegionValue = "opaque-region-value"
)

// proxyConfigBody returns the body of a reply of the API that holds the proxy config key, named
// as its key, with secret, the JSON text of its secret, and the auth mechanism mechanism, which
// the body leaves out when it is empty.
func proxyConfigBody(key, mechanism, secret string) string {
	body := `{"key":"` + key + `","name":"` + key + `","secret":` + secret
	if mechanism != "" {
		body += `,"auth_mechanism":"` + mechanism + `"`
	}
	return body + "}"
}

// bearerConfigBody is the body of a reply of the API that holds the proxy config payments, whose
// secret is a Bearer token.
var bearerConfigBody = proxyConfigBody("payments", "Bearer", `"`+proxyBearerValue+`"`)

// The ProxySecrets of the credentials. headersJSON is the JSON text of headersSecret as a request
// sends it and a reply returns it.
var (
	basicSecret   = models.ProxySecret{Basic: new(models.NewSecret(proxyBasicValue))}
	bearerSecret  = models.ProxySecret{Bearer: new(models.NewSecret(proxyBearerValue))}
	headersSecret = models.ProxySecret{Headers: map[string]models.Secret{
		"X-Api-Key": models.NewSecret(proxyHeaderValue),
		"X-Region":  models.NewSecret(proxyRegionValue),
	}}
	headersJSON = `{"X-Api-Key":"` + proxyHeaderValue + `","X-Region":"` + proxyRegionValue +
		`"}`
)

// TestProxyConfigsStayOnTheAPI checks that a client with WithFactsViaPDP and WithWaitForSync sends
// each call of the proxy configs, whose routes are under /v2/facts/ too, to the API, without a
// header of a wait, and nothing to the PDP, which does not serve them: a call that went there
// would hand it the credentials of the config.
func TestProxyConfigsStayOnTheAPI(t *testing.T) {
	api := mockpermit.NewAPI(t)
	config, list := mockpermit.Reply{Body: bearerConfigBody}, mockpermit.Reply{Body: `[]`}
	api.Handle(listProxyConfigsRoute, list, list)
	api.Handle(getProxyConfigRoute, config)
	api.Handle(createProxyConfigRoute, config)
	api.Handle(updateProxyConfigRoute, config)
	api.Handle(deleteProxyConfigRoute, mockpermit.Reply{Status: http.StatusNoContent})
	c := resourceClient(t, api, WithFactsViaPDP(), WithWaitForSync(time.Second))
	ctx := t.Context()
	_, listErr := c.ProxyConfigs.List(ctx, nil)
	_, getErr := c.ProxyConfigs.Get(ctx, "payments")
	_, createErr := c.ProxyConfigs.Create(ctx, models.ProxyConfigCreate{
		Key: "payments", Name: "payments", Secret: bearerSecret,
	})
	_, updateErr := c.ProxyConfigs.Update(ctx, "payments",
		models.ProxyConfigUpdate{Secret: bearerSecret})
	for name, err := range map[string]error{
		"List": listErr, "All": firstError(c.ProxyConfigs.All(ctx, nil)), "Get": getErr,
		"Create": createErr, "Update": updateErr, "Delete": c.ProxyConfigs.Delete(ctx, "payments"),
	} {
		if err != nil {
			t.Errorf("%s returned %v", name, err)
		}
	}
	for _, r := range api.Requests() {
		if r.Header.Get("X-Wait-Timeout") != "" || r.Header.Get("X-Timeout-Policy") != "" {
			t.Errorf("%s %s carries a wait: %v", r.Method, r.RawPath, r.Header)
		}
	}
}

// TestProxyConfigBodies checks the bodies of Create and Update byte for byte against the golden
// files in testdata/golden, with the credentials of the secret in place of the markers that the
// model's own JSON holds, and the auth mechanism of its branch when the call leaves it empty: a
// create with the required fields only, with a Bearer token; one with a Basic credential, its
// auth mechanism and a mapping rule of the required fields only, which leaves the others out; and
// one with every field, with a secret of headers, a name, a URL and a header that an encoder may
// change, with a line separator and <, > and &, a URL type and an HTTP method that the SDK does
// not know, which it sends as they are, an empty map of headers of a rule, which sends {}, and a
// priority of 0, which it sends; an update of the secret alone, which an update always sends; one
// with a secret of one header and an empty list of rules, which sends []; and one that sets every
// field, with a rule to delete.
func TestProxyConfigBodies(t *testing.T) {
	odd := "<a>&" + fixtures.LineSeparator + "b"
	create := func(config models.ProxyConfigCreate) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.ProxyConfigs.Create(t.Context(), config)
			return err
		}
	}
	update := func(change models.ProxyConfigUpdate) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.ProxyConfigs.Update(t.Context(), "payments", change)
			return err
		}
	}
	for _, tc := range []struct {
		golden string
		route  string
		call   func(c *Client) error
	}{
		{
			"create_proxy_config.required.golden", createProxyConfigRoute,
			create(models.ProxyConfigCreate{
				Key: "k", Name: "n", Secret: bearerSecret,
			}),
		},
		{
			"create_proxy_config.basic.golden", createProxyConfigRoute,
			create(models.ProxyConfigCreate{
				Key: "k", Name: "n", AuthMechanism: models.AuthMechanismBasic, Secret: basicSecret,
				MappingRules: []models.MappingRule{{
					URL: "https://api.example.com/r", HTTPMethod: models.MethodsGet, Resource: "r",
				}},
			}),
		},
		{
			"create_proxy_config.every-field.golden", createProxyConfigRoute,
			create(models.ProxyConfigCreate{
				Key: "payments", Name: odd, AuthMechanism: models.AuthMechanismHeaders,
				Secret: models.ProxySecret{Headers: map[string]models.Secret{
					"X-Api-Key": models.NewSecret(proxyHeaderValue),
					"X-Region":  models.NewSecret("<eu>&" + fixtures.LineSeparator),
				}},
				MappingRules: []models.MappingRule{
					{
						URL: "https://api.example.com/a?b=<c>&d", URLType: "glob",
						HTTPMethod: "connect", Resource: "order", Headers: map[string]string{},
						Action: "create", Priority: new(0),
					},
					{
						URL: "https://api.example.com/x", HTTPMethod: models.MethodsGet,
						Resource: "r", Headers: map[string]string{"X-B": "2", "X-A": "1"},
					},
				},
			}),
		},
		{
			"update_proxy_config.secret-only.golden", updateProxyConfigRoute,
			update(models.ProxyConfigUpdate{Secret: bearerSecret}),
		},
		{
			"update_proxy_config.empty.golden", updateProxyConfigRoute,
			update(models.ProxyConfigUpdate{
				Secret: models.ProxySecret{Headers: map[string]models.Secret{
					"X-Api-Key": models.NewSecret(proxyHeaderValue),
				}},
				MappingRules: []models.MappingRuleUpdate{},
			}),
		},
		{
			"update_proxy_config.every-field.golden", updateProxyConfigRoute,
			update(models.ProxyConfigUpdate{
				Name: "Payments", AuthMechanism: models.AuthMechanismBasic, Secret: basicSecret,
				MappingRules: []models.MappingRuleUpdate{
					{
						URL: "https://api.example.com/orders", HTTPMethod: models.MethodsGet,
						Resource: "order", ShouldDelete: true,
					},
					{
						URL: "https://api.example.com/invoices/.*", URLType: models.URLTypeRegex,
						HTTPMethod: models.MethodsPost, Resource: "invoice",
						Headers: map[string]string{"X-A": "1"}, Action: "create",
						Priority: new(5),
					},
				},
			}),
		},
	} {
		t.Run(tc.golden, func(t *testing.T) {
			checkGolden(t, tc.golden, tc.route, mockpermit.Reply{Body: bearerConfigBody}, tc.call)
		})
	}
}

// TestProxyConfigSecretsRoundTrip checks that a secret of each auth mechanism, Basic, Bearer and
// Headers, goes to the API and back unchanged: Create and Update send its credentials in the form
// of its branch, a JSON string or a JSON object of strings; and Create, Update and Get each read
// a reply that holds the secret in that form into the same branch with the same credentials.
// Create and Update send the auth mechanism of the branch that the secret sets when AuthMechanism
// is empty; AuthMechanism when it names that branch; and a mechanism that the SDK does not know as
// it is, for the API to decide on.
func TestProxyConfigSecretsRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name      string
		mechanism models.AuthMechanism
		secret    models.ProxySecret
		sent      string
		want      models.AuthMechanism
	}{
		{
			"Basic, left empty", "",
			basicSecret,
			`"` + proxyBasicValue + `"`, models.AuthMechanismBasic,
		},
		{
			"Bearer, left empty", "", bearerSecret,
			`"` + proxyBearerValue + `"`, models.AuthMechanismBearer,
		},
		{"Headers, left empty", "", headersSecret, headersJSON, models.AuthMechanismHeaders},
		{
			"Headers, named", models.AuthMechanismHeaders, headersSecret, headersJSON,
			models.AuthMechanismHeaders,
		},
		{
			"a mechanism that the SDK does not know", "Digest", bearerSecret,
			`"` + proxyBearerValue + `"`, "Digest",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := string(tc.want)
			reply := mockpermit.Reply{Body: proxyConfigBody("payments", want, tc.sent)}
			api := mockpermit.NewAPI(t)
			api.Handle(createProxyConfigRoute, reply)
			api.Handle(updateProxyConfigRoute, reply)
			api.Handle(getProxyConfigRoute, reply)
			c := resourceClient(t, api)
			ctx := t.Context()
			created, createErr := c.ProxyConfigs.Create(ctx, models.ProxyConfigCreate{
				Key: "payments", Name: "payments", AuthMechanism: tc.mechanism, Secret: tc.secret,
			})
			updated, updateErr := c.ProxyConfigs.Update(ctx, "payments", models.ProxyConfigUpdate{
				AuthMechanism: tc.mechanism, Secret: tc.secret,
			})
			got, getErr := c.ProxyConfigs.Get(ctx, "payments")
			config := &models.ProxyConfigRead{
				Key: "payments", Name: "payments", AuthMechanism: tc.want, Secret: tc.secret,
			}
			for name, read := range map[string]struct {
				config *models.ProxyConfigRead
				err    error
			}{
				"Create": {created, createErr}, "Update": {updated, updateErr},
				"Get": {got, getErr},
			} {
				if diff := cmp.Diff(config, read.config); diff != "" || read.err != nil {
					t.Errorf("%s returned %v and a config that differs (-want +got):\n%s", name,
						read.err, diff)
				}
			}
			requests := api.Requests()
			if len(requests) != 3 {
				t.Fatalf("the calls sent %d requests, want 3", len(requests))
			}
			requests[0].ExpectJSON(t, `{"key":"payments","name":"payments","auth_mechanism":"`+
				want+`","secret":`+tc.sent+`}`)
			requests[1].ExpectJSON(t, `{"auth_mechanism":"`+want+`","secret":`+tc.sent+`}`)
		})
	}
}

// TestInvalidProxyConfigSecrets checks that Create and Update of a secret that holds no
// credential, as it sets none of Basic, Bearer and Headers or the one that it sets is empty or
// has an empty value, or that sets more than one, also when one of them is empty, or with an
// auth mechanism that names another branch than the one that it sets, return an error that
// matches ErrInvalidConfig and names the operation, the secret or the auth mechanism and the rule
// that the call breaks, and send no request, not even the lookup of the scope, which the client
// without WithScope would send first; and that none of the credentials of such a secret joins
// the client's Set.
func TestInvalidProxyConfigSecrets(t *testing.T) {
	const basic, token, header = "opaque-rejected-user:pw", "opaque-rejected-token", "opaque-x"
	for name, tc := range map[string]struct {
		mechanism models.AuthMechanism
		secret    models.ProxySecret
		rule      validate.Rule
	}{
		"the zero ProxySecret": {"", models.ProxySecret{}, validate.ProxyConfigSecretNone},
		"an empty Basic": {
			"",
			models.ProxySecret{Basic: new(models.NewSecret(""))},
			validate.ProxyConfigSecretNone,
		},
		"an empty map of headers": {
			"",
			models.ProxySecret{Headers: map[string]models.Secret{}},
			validate.ProxyConfigSecretNone,
		},
		"a header without a value": {
			models.AuthMechanismHeaders,
			models.ProxySecret{Headers: map[string]models.Secret{
				"X-A": models.NewSecret(header), "X-B": {},
			}},
			validate.ProxyConfigSecretNone,
		},
		"Basic and Bearer": {
			"",
			models.ProxySecret{
				Basic: new(models.NewSecret(basic)), Bearer: new(models.NewSecret(token)),
			},
			validate.ProxyConfigSecretMany,
		},
		"Bearer and an empty map of headers": {
			"",
			models.ProxySecret{
				Bearer: new(models.NewSecret(token)), Headers: map[string]models.Secret{},
			},
			validate.ProxyConfigSecretMany,
		},
		"Basic for a Bearer token": {
			models.AuthMechanismBasic,
			models.ProxySecret{Bearer: new(models.NewSecret(token))},
			validate.ProxyConfigAuthMechanismMismatch,
		},
		"Headers for a Basic credential": {
			models.AuthMechanismHeaders,
			models.ProxySecret{Basic: new(models.NewSecret(basic))},
			validate.ProxyConfigAuthMechanismMismatch,
		},
	} {
		t.Run(name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			c := projectClient(t, api)
			ctx := t.Context()
			_, createErr := c.ProxyConfigs.Create(ctx, models.ProxyConfigCreate{
				Key: "k", Name: "n", AuthMechanism: tc.mechanism, Secret: tc.secret,
			})
			_, updateErr := c.ProxyConfigs.Update(ctx, "k", models.ProxyConfigUpdate{
				AuthMechanism: tc.mechanism, Secret: tc.secret,
			})
			setting := "secret"
			if tc.rule == validate.ProxyConfigAuthMechanismMismatch {
				setting = "auth_mechanism"
			}
			for op, err := range map[string]error{
				opCreateProxyConfig: createErr, opUpdateProxyConfig: updateErr,
			} {
				want := ErrInvalidConfig.Error() + ": " + op + ": " + setting + ": " +
					tc.rule.Message
				if !errors.Is(err, ErrInvalidConfig) || err.Error() != want {
					t.Errorf("%s returned %v, want\n%s", op, err, want)
				}
			}
			api.AssertUntouched()
			for _, value := range []string{basic, token, header} {
				if c.secrets.Contains(value) {
					t.Errorf("the credential %s of a secret that was not sent joined the Set",
						value)
				}
			}
		})
	}
}

// TestProxyConfigErrorsHoldNoSecret checks that a 422 to Create or Update whose body echoes the
// secret of the request, of each auth mechanism, leaves no credential in the error: not in its
// Body, its Detail, its Title or its text, nor in the client's Debug line of the call, each of
// which shows the marker instead. The body echoes the secret as the API's validation errors do,
// in the input of an error whose loc names the secret, or of one whose loc names the whole body;
// or as text, in the message of a Permit error or in a detail that is a string. The credentials
// are not in the shape of a Permit API key: the field secret, and the client's Set, to which the
// call adds the credentials that it sends, hide them.
func TestProxyConfigErrorsHoldNoSecret(t *testing.T) {
	secrets := map[string]struct {
		secret models.ProxySecret
		sent   string
		values []string
	}{
		"Basic": {
			basicSecret,
			`"` + proxyBasicValue + `"`,
			[]string{proxyBasicValue},
		},
		"Bearer": {
			bearerSecret, `"` + proxyBearerValue + `"`,
			[]string{proxyBearerValue},
		},
		"Headers": {headersSecret, headersJSON, []string{proxyHeaderValue, proxyRegionValue}},
	}
	echoes := map[string]func(sent string, values []string) string{
		"the input of the secret": func(sent string, _ []string) string {
			return `{"detail":[{"loc":["body","secret"],"msg":"value is not valid",` +
				`"type":"value_error","input":` + sent + `}]}`
		},
		"the input of the body": func(sent string, _ []string) string {
			return `{"detail":[{"loc":["body"],"msg":"the body is not valid",` +
				`"type":"value_error","input":{"key":"k","secret":` + sent + `}}]}`
		},
		"a message": func(_ string, values []string) string {
			return `{"error_code":"VALIDATION_ERROR","title":"Unprocessable",` +
				`"message":"the credential ` + strings.Join(values, " and ") + ` is not valid"}`
		},
		"a detail": func(_ string, values []string) string {
			return `{"detail":"invalid credentials: ` + strings.Join(values, ", ") + `"}`
		},
	}
	calls := map[string]struct {
		route string
		call  func(ctx context.Context, c *Client, secret models.ProxySecret) error
	}{
		"Create": {createProxyConfigRoute, func(ctx context.Context, c *Client,
			secret models.ProxySecret,
		) error {
			_, err := c.ProxyConfigs.Create(ctx, models.ProxyConfigCreate{
				Key: "k", Name: "n", Secret: secret,
			})
			return err
		}},
		"Update": {updateProxyConfigRoute, func(ctx context.Context, c *Client,
			secret models.ProxySecret,
		) error {
			_, err := c.ProxyConfigs.Update(ctx, "k", models.ProxyConfigUpdate{Secret: secret})
			return err
		}},
	}
	for secretName, s := range secrets {
		for echoName, echo := range echoes {
			for callName, m := range calls {
				t.Run(secretName+"/"+echoName+"/"+callName, func(t *testing.T) {
					logger, logged := debugLog()
					api := mockpermit.NewAPI(t)
					api.Handle(m.route, mockpermit.Reply{
						Status: http.StatusUnprocessableEntity, Body: echo(s.sent, s.values),
					})
					c := resourceClient(t, api, WithLogger(logger))
					err := m.call(t.Context(), c, s.secret)
					e := mustError(t, err)
					if e.StatusCode != http.StatusUnprocessableEntity ||
						!bytes.Contains(e.Body, []byte(redact.Marker)) {
						t.Errorf("the call returned %+v, want the 422 with the marker in its body",
							err)
					}
					scanner := canary.NewScanner(s.values...)
					_, _ = fmt.Fprintf(scanner, "%v %+v %#v %s %s %s %s", err, err, e, e.Body,
						e.Detail, e.Title, e.Error())
					_, _ = scanner.Write(logged())
					scanner.Check(t)
				})
			}
		}
	}
}

// TestShortProxySecretValuesKeepDiagnostics checks that the value of a header of a secret of
// headers that has fewer than 8 bytes, such as a version 2, does not join the client's Set: the
// error of the call keeps it in its request ID and its detail, and the call's Debug line keeps it
// in its route, while the value of the other header, which is longer, is replaced in the detail.
func TestShortProxySecretValuesKeepDiagnostics(t *testing.T) {
	const (
		version   = "2"
		requestID = "req-2026-10-16-2"
	)
	logger, logged := debugLog()
	api := mockpermit.NewAPI(t)
	api.Handle(createProxyConfigRoute, mockpermit.Reply{
		Status: http.StatusConflict,
		Body: `{"id":"` + requestID + `","detail":"config 2 holds ` + proxyHeaderValue +
			` already"}`,
	})
	c := resourceClient(t, api, WithLogger(logger))
	_, err := c.ProxyConfigs.Create(t.Context(), models.ProxyConfigCreate{
		Key: "payments", Name: "payments", Secret: models.ProxySecret{
			Headers: map[string]models.Secret{
				"X-Api-Key": models.NewSecret(proxyHeaderValue),
				"X-Version": models.NewSecret(version),
			},
		},
	})
	e := mustError(t, err)
	if e.RequestID != requestID {
		t.Errorf("RequestID = %q, want %q unchanged", e.RequestID, requestID)
	}
	if want := "config 2 holds " + redact.Marker + " already"; e.Detail != want {
		t.Errorf("Detail = %q, want %q", e.Detail, want)
	}
	if c.secrets.Contains(version) || !c.secrets.Contains(proxyHeaderValue) {
		t.Errorf("the client's Set holds %s: %t, and %s: %t; want only the longer value",
			version, c.secrets.Contains(version), proxyHeaderValue,
			c.secrets.Contains(proxyHeaderValue))
	}
	lines := jsonLines(t, logged())
	if len(lines) != 1 {
		t.Fatalf("the call logged %d lines, want 1: %s", len(lines), logged())
	}
	if got, want := lines[0]["route"], "/v2/facts/{proj_id}/{env_id}/proxy_configs"; got != want {
		t.Errorf("the Debug line's route is %v, want %s", got, want)
	}
}

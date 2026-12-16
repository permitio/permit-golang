package permit

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/redact"
	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// The credentials of the replies of TestCredentialsOfRepliesStayHidden. None has the shape of a
// Permit API key, which the client hides whatever it holds, so only the client's Set hides them.
const (
	replyValue      = "opaque-reply-value"
	replyOtherValue = "opaque-reply-other-value"
)

// credentialCall is a call whose reply holds credentials.
type credentialCall struct {
	name, route string
	// reply is the body of a reply that holds credentials, the credentials in their order.
	reply       string
	credentials []string
	// malformed are bodies that are no reply of the route, as a credential in them is not a
	// string or stands in another place. Each holds a text that starts with opaque.
	malformed []string
	// call returns the result of the call and the credentials in it.
	call func(ctx context.Context, c *Client) (any, []string, error)
}

// credentialCalls are the calls of the API keys, of the proxy configs and of the statistics of an
// environment whose replies hold credentials.
var credentialCalls = []credentialCall{
	{
		name: "APIKeys.GetEnvironmentKey", route: environmentKeyRoute,
		reply: apiKeyBody("k", replyValue), credentials: []string{replyValue},
		call: func(ctx context.Context, c *Client) (any, []string, error) {
			return apiKeySecret(c.APIKeys.GetEnvironmentKey(ctx, "p", "e"))
		},
	},
	{
		name: "APIKeys.List", route: listAPIKeysRoute,
		reply: `{"data":[` + apiKeyBody("k", replyValue) + `,` +
			apiKeyBody("l", replyOtherValue) + `],"total_count":2}`,
		credentials: []string{replyValue, replyOtherValue},
		malformed:   []string{`{"data":[{"secret":["opaque-listed"]}]}`},
		call: func(ctx context.Context, c *Client) (any, []string, error) {
			page, err := c.APIKeys.List(ctx, nil)
			if err != nil {
				return nil, nil, err
			}
			return page.Data, []string{
				page.Data[0].Secret.Value(), page.Data[1].Secret.Value(),
			}, nil
		},
	},
	{
		name: "APIKeys.Get", route: getAPIKeyRoute,
		reply: apiKeyBody("k", replyValue), credentials: []string{replyValue},
		malformed: []string{
			`"opaque-string"`, `{"secret":["opaque-listed"]}`,
			`{"secret":{"value":"opaque-nested"}}`,
		},
		call: func(ctx context.Context, c *Client) (any, []string, error) {
			return apiKeySecret(c.APIKeys.Get(ctx, "k"))
		},
	},
	{
		name: "APIKeys.Create", route: createAPIKeyRoute,
		reply: apiKeyBody("k", replyValue), credentials: []string{replyValue},
		call: func(ctx context.Context, c *Client) (any, []string, error) {
			return apiKeySecret(c.APIKeys.Create(ctx, models.APIKeyCreate{OrganizationID: "o"}))
		},
	},
	{
		name: "APIKeys.RotateSecret", route: rotateAPIKeyRoute,
		reply: apiKeyBody("k", replyValue), credentials: []string{replyValue},
		call: func(ctx context.Context, c *Client) (any, []string, error) {
			return apiKeySecret(c.APIKeys.RotateSecret(ctx, "k"))
		},
	},
	{
		name: "ProxyConfigs.List", route: listProxyConfigsRoute,
		reply: `[` + proxyConfigBody("ledger", "Basic", `"`+replyValue+`"`) + `,` +
			proxyConfigBody("billing", "Bearer", `"`+replyOtherValue+`"`) + `]`,
		credentials: []string{replyValue, replyOtherValue},
		malformed:   []string{`[{"key":"k","secret":{"X-A":["opaque-listed"]}}]`},
		call: func(ctx context.Context, c *Client) (any, []string, error) {
			page, err := c.ProxyConfigs.List(ctx, nil)
			if err != nil {
				return nil, nil, err
			}
			return page.Data, []string{
				page.Data[0].Secret.Basic.Value(), page.Data[1].Secret.Bearer.Value(),
			}, nil
		},
	},
	{
		name: "ProxyConfigs.Get", route: getProxyConfigRoute,
		reply: proxyConfigBody("payments", "Headers",
			`{"X-Api-Key":"`+replyValue+`","X-Region":"`+replyOtherValue+`"}`),
		credentials: []string{replyValue, replyOtherValue},
		malformed: []string{
			`"opaque-string"`, `{"key":"k","secret":["opaque-listed"]}`,
			`{"key":"k","secret":{"X-A":{"v":"opaque-nested"}}}`,
			`{"key":"k","secret":{"X-A":"opaque-header","X-B":1}}`,
		},
		call: func(ctx context.Context, c *Client) (any, []string, error) {
			config, err := c.ProxyConfigs.Get(ctx, "payments")
			if err != nil {
				return nil, nil, err
			}
			headers := config.Secret.Headers
			return config, []string{
				headers["X-Api-Key"].Value(), headers["X-Region"].Value(),
			}, nil
		},
	},
	{
		name: "ProxyConfigs.Create", route: createProxyConfigRoute,
		reply:       proxyConfigBody("payments", "Bearer", `"`+replyValue+`"`),
		credentials: []string{replyValue},
		call: func(ctx context.Context, c *Client) (any, []string, error) {
			return bearerToken(c.ProxyConfigs.Create(ctx, models.ProxyConfigCreate{
				Key: "payments", Name: "payments", Secret: bearerSecret(proxyBearerValue),
			}))
		},
	},
	{
		name: "ProxyConfigs.Update", route: updateProxyConfigRoute,
		reply:       proxyConfigBody("payments", "Bearer", `"`+replyValue+`"`),
		credentials: []string{replyValue},
		call: func(ctx context.Context, c *Client) (any, []string, error) {
			return bearerToken(c.ProxyConfigs.Update(ctx, "payments",
				models.ProxyConfigUpdate{Secret: bearerSecret(proxyBearerValue)}))
		},
	},
	{
		name: "Environments.Stats", route: statsEnvironmentRoute,
		reply: `{"key":"production","id":"e","name":"Production","pdp_configs":[{"id":"c",` +
			`"client_secret":"` + replyValue + `","opal_server_access_token":"` +
			replyOtherValue + `"}],"stats":{}}`,
		credentials: []string{replyValue, replyOtherValue},
		malformed: []string{
			`{"pdp_configs":[{"client_secret":["opaque-listed"]}]}`,
			`{"pdp_configs":[{"opal_server_access_token":{"v":"opaque-nested"}}]}`,
		},
		call: func(ctx context.Context, c *Client) (any, []string, error) {
			stats, err := c.Environments.Stats(ctx, "p", "e")
			if err != nil {
				return nil, nil, err
			}
			config := stats.PDPConfigs[0]
			return stats, []string{
				config.ClientSecret.Value(), config.OPALServerAccessToken.Value(),
			}, nil
		},
	},
}

// apiKeySecret returns key with its secret, or err.
func apiKeySecret(key *models.APIKeyRead, err error) (any, []string, error) {
	if err != nil {
		return nil, nil, err
	}
	return key, []string{key.Secret.Value()}, nil
}

// bearerToken returns config with the Bearer token of its secret, or err.
func bearerToken(config *models.ProxyConfigRead, err error) (any, []string, error) {
	if err != nil {
		return nil, nil, err
	}
	return config, []string{config.Secret.Bearer.Value()}, nil
}

// TestCredentialsOfRepliesStayHidden checks that the credentials of the reply of each call of
// credentialCalls reach the caller, join the client's Set, and stay hidden from then on, with
// slog's JSON and text handlers at Debug: neither the client's Debug lines, nor what the
// application logs or prints of the result, nor a later error of the client whose body echoes
// them outside a credential field, as a message can, holds one; each shows the marker in its
// place. The same error before the call shows them as they are, which proves that no pattern
// finds them and that the call added them.
func TestCredentialsOfRepliesStayHidden(t *testing.T) {
	for _, tc := range credentialCalls {
		for handlerName, newHandler := range logHandlers {
			t.Run(tc.name+" "+handlerName, func(t *testing.T) {
				echoed := func(values []string) string {
					return "the credentials " + strings.Join(values, " and ") + " are revoked"
				}
				markers := make([]string, len(tc.credentials))
				for i := range markers {
					markers[i] = redact.Marker
				}
				echo := mockpermit.Reply{
					Status: http.StatusBadRequest,
					Body:   `{"detail":"` + echoed(tc.credentials) + `"}`,
				}
				var logs bytes.Buffer
				logger := slog.New(newHandler(&logs))
				api := mockpermit.NewAPI(t)
				api.Handle(tc.route, mockpermit.Reply{Body: tc.reply})
				api.Handle(getProjectRoute, echo, echo)
				c := resourceClient(t, api, WithLogger(logger))
				ctx := t.Context()
				_, err := c.Projects.Get(ctx, "p")
				if e := mustError(t, err); e.Detail != echoed(tc.credentials) {
					t.Fatalf("before the call, the error has the detail %q, want the credentials "+
						"as they are", e.Detail)
				}
				logs.Reset()

				result, got, err := tc.call(ctx, c)
				if diff := cmp.Diff(tc.credentials, got); diff != "" || err != nil {
					t.Fatalf("the call returned %v and credentials that differ (-want +got):\n%s",
						err, diff)
				}
				for _, value := range tc.credentials {
					if !c.secrets.Contains(value) {
						t.Errorf("the credential %s did not join the client's Set", value)
					}
				}
				logger.DebugContext(ctx, "the application's result", "result", result)
				if n := strings.Count(logs.String(), redact.Marker); n != len(tc.credentials) {
					t.Errorf("the log of the result shows the marker %d times, want it in place "+
						"of each of the %d credentials:\n%s", n, len(tc.credentials), &logs)
				}
				printed := fmt.Sprintf("%v %+v %#v", result, result, result)
				if n := strings.Count(printed, redact.Marker); n != 3*len(tc.credentials) {
					t.Errorf("%%v, %%+v and %%#v of the result show the marker %d times, want it "+
						"in place of each of the %d credentials:\n%s", n, len(tc.credentials),
						printed)
				}

				before := logs.Len()
				_, err = c.Projects.Get(ctx, "p")
				e := mustError(t, err)
				if want := echoed(markers); e.Detail != want ||
					string(e.Body) != `{"detail":"`+want+`"}` {
					t.Errorf("after the call, the error has the detail %q and the body %q, want "+
						"the marker in place of each credential", e.Detail, e.Body)
				}
				if !bytes.Contains(logs.Bytes()[before:], []byte(redact.Marker)) {
					t.Errorf("the Debug line of the error does not show the marker:\n%s", &logs)
				}
				scanner := canary.NewScanner(tc.credentials...)
				_, _ = fmt.Fprintf(scanner, "%s %v %+v %#v %s %s", printed, err, err, e, e.Body,
					e.Detail)
				_, _ = scanner.Write(logs.Bytes())
				scanner.Check(t)
			})
		}
	}
}

// TestMalformedCredentialsStayHidden checks that a reply in 200-299 whose credential is not a
// string, or that is another value than the route's reply, is an *Error without the body of the
// reply, and that neither the error nor the client's Debug line holds a part of the body.
func TestMalformedCredentialsStayHidden(t *testing.T) {
	for _, tc := range credentialCalls {
		for _, body := range tc.malformed {
			logger, logged := debugLog()
			api := mockpermit.NewAPI(t)
			api.Handle(tc.route, mockpermit.Reply{Body: body})
			_, _, err := tc.call(t.Context(), resourceClient(t, api, WithLogger(logger)))
			if e := mustError(t, err); e.StatusCode != http.StatusOK || e.Body != nil {
				t.Errorf("%s of the reply %s returned %+v, want an error of the 200 without the "+
					"body", tc.name, body, err)
			}
			held := fmt.Sprintf("%v %+v %#v %s", err, err, err, logged())
			if strings.Contains(held, "opaque") || len(logged()) == 0 {
				t.Errorf("%s of the reply %s: the error or the Debug line holds a part of the "+
					"reply, or no line was logged:\n%s", tc.name, body, held)
			}
		}
	}
}

package permit

import (
	"context"
	"iter"

	"github.com/permitio/permit-golang/v2/internal/redact"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// opElementsLoginAs is the ID of the operation of the login to Permit Elements.
const opElementsLoginAs = "elements_login_as"

// ElementsService logs a user of the application in to Permit Elements, the components of a user
// interface that Permit serves for an application to embed, and acts as the user of such a login
// on the access requests and the operation approvals of a config of Permit Elements;
// [Client.Elements] holds it.
//
// [ElementsService.LoginAs] needs no scope: its route names no project and no environment, so it
// sends no lookup of the scope of the API key, and reads none of [WithScope]. The published spec
// of the API does not list its route, so the SDK sends it as v1 and the other Permit SDKs do.
//
// Each other method acts as the user of a login, with the token of the login that its
// [ElementsSession] holds, which it sends in place of the client's API key, on the routes that the
// components of Permit Elements call: the API decides what the call may do from the roles of the
// login's user in the login's tenant, as the component of the config would for that user. Those
// methods are in early access: the API's spec marks their routes as early access (EAP), so the API
// may change them before they are generally available, and a call that the API no longer accepts
// returns the API's error. Each route is under the route of the config of the ElementsSession,
// which the methods write as {config}:
//
//	{config} = /v2/elements/{proj_id}/{env_id}/config/{elements_config_id}
//
// Those calls act on the environment of the client's scope, which must be the environment of the
// login, and whose project and environment fill the route: those that [WithScope] gives, or else
// those of the client's API key, which the first call that needs them looks up once, with the API
// key, as [Client.Scope] says. A scope without an environment, such as that of a project-level API
// key without WithScope, is an error that matches [ErrInvalidConfig], and the call sends no
// request for its operation. The client to call them with has an environment-level API key of the
// environment of the login, or a key of a wider level and WithScope. The client sends them to the
// API in both modes: a client with [WithFactsViaPDP] sends them to the API too, and never to the
// PDP, and no call waits for sync.
type ElementsService struct {
	client *Client
}

// minElementsToken is the fewest characters of the token of an ElementsSession: as the Python SDK
// takes it, and more than the 8 bytes that a credential needs to join a redact.Set.
const minElementsToken = 12

// ElementsSession names the login of Permit Elements that a call of [ElementsService] other than
// LoginAs acts as: the token of the login, and the config of Permit Elements of the call's route.
// The permission levels of the config decide what the user may do with access requests; with
// operation approvals, the user's roles on each resource instance decide it instead, as
// [ElementsService.ListOperationApprovals] says. Build one from the reply of
// [ElementsService.LoginAs]:
//
//	session := permit.ElementsSession{
//		ElementsConfigKey: "approvals", Token: login.ElementBearerToken,
//	}
//
// Each call sends Token in its Authorization header in place of the client's API key, and the
// client keeps nothing of it: the call's errors and Debug lines show the marker, the word REDACTED
// in square brackets, in its place, as they do for the API key, and it never joins the
// credentials that the client keeps.
// Token is a [models.Secret], so an ElementsSession prints the marker in its place too. A Token
// that is empty, shorter than 12 characters, or holds a character other than printable ASCII
// without a space is an error that matches [ErrInvalidConfig], which does not hold it, and the
// call sends no request; the token of a login is longer and holds no other character. The API
// answers a token that is not that of a login, such as one that expired, with 401, which matches
// [ErrUnauthorized].
//
// ElementsConfigKey is a UUID, or a key made only of ASCII letters, digits and the characters | @
// + - . and _, other than . and .., as the ID of an access request or an operation approval that a
// method takes is; the call sends it as one segment of the path. A value with any other character,
// such as a / or a space, could make the request name another config or route, so the call returns
// an error that matches [ErrInvalidConfig] and sends no request. Name a config whose key holds
// another character by its ID.
type ElementsSession struct {
	// ElementsConfigKey is the key or the ID of the config of Permit Elements of the calls, such
	// as one of the type [models.ElementsTypeApprovalFlow] for the access requests, whose
	// permission levels decide what the user may do with them, or of the type
	// [models.ElementsTypeOperationApproval] for the operation approvals, which the user's roles
	// on each resource instance decide instead.
	ElementsConfigKey string

	// Token is the token of the login, the ElementBearerToken of the reply of
	// [ElementsService.LoginAs].
	Token models.Secret
}

// param is a parameter of a request: the name of its placeholder, such as access_request_id, or of
// its query parameter, such as status, and its value.
type param struct {
	name, value string
}

// sessionRequest returns the request of the operation op as session, with body and the params of
// after, which follow the config in the route, that carries the token of session in place of the
// API key. It returns an error that matches ErrInvalidConfig, and does not hold the token, for a
// token that validate.ElementsTokenInvalid rejects, and, naming the placeholder of the route, for
// a key or an ID with a character that accessRequestKeyByte does not allow; an empty value, . and
// .. are left to the rules of the path.
func sessionRequest(op string, session ElementsSession, body any, after ...param,
) (request, error) {
	if !validElementsToken(session.Token.Value()) {
		return request{}, &configError{
			setting: op + ": ElementsSession.Token", rule: validate.ElementsTokenInvalid,
		}
	}
	names, params := []string{"elements_config_id"}, []string{session.ElementsConfigKey}
	for _, p := range after {
		names, params = append(names, p.name), append(params, p.value)
	}
	if err := checkKeyBytes(op, names, params); err != nil {
		return request{}, err
	}
	return request{
		op: op, target: apiTarget, params: params, body: body,
		bearer: redact.NewSecret(session.Token.Value()),
	}, nil
}

// validElementsToken reports whether token may be the token of a login of Permit Elements: at
// least minElementsToken characters, each printable ASCII other than a space.
func validElementsToken(token string) bool {
	if len(token) < minElementsToken {
		return false
	}
	for i := range len(token) {
		if token[i] < '!' || token[i] > '~' {
			return false
		}
	}
	return true
}

// sessionDo makes the call of r, a request of sessionRequest, in the environment of the client's
// scope, and returns the object of its reply, a T; or the error of the client after Close, and
// else built, the error of the request, when it is not nil, without a request.
func sessionDo[T any](ctx context.Context, c *Client, r request, built error) (*T, error) {
	if err := c.checkOpen(); err != nil {
		return nil, err
	}
	if built != nil {
		return nil, built
	}
	r, err := c.inScope(ctx, r)
	if err != nil {
		return nil, err
	}
	return do[T](ctx, c, r)
}

// sessionPage reads the page of page of the list of r, a request of sessionRequest, in the
// environment of the client's scope; or returns the error of the client after Close, and else
// built, the error of the request, when it is not nil, without a request.
func sessionPage[T any](ctx context.Context, c *Client, r request, page ListOptions,
	built error,
) (*Page[T], error) {
	if err := c.checkOpen(); err != nil {
		return nil, err
	}
	if built != nil {
		return nil, built
	}
	r, err := c.inScope(ctx, r)
	if err != nil {
		return nil, err
	}
	return listPage[T](ctx, c, r, pageShape, page)
}

// sessionAll returns the iterator over the items of the pages of the list of r, a request of
// sessionRequest, from the page of page, as allInScope reads them; or, when built, the error of
// the request, is not nil, an iterator that yields once the error of the client after Close, and
// else built.
func sessionAll[T any](ctx context.Context, c *Client, r request, page ListOptions,
	built error,
) iter.Seq2[T, error] {
	if built != nil {
		return func(yield func(T, error) bool) {
			var zero T
			err := c.checkOpen()
			if err == nil {
				err = built
			}
			yield(zero, err)
		}
	}
	return allInScope[T](ctx, c, r, pageShape, page)
}

// addFilters adds to query each filter whose value is not empty, by the name of its query
// parameter, in order.
func addFilters(query *wire.Query, filters ...param) {
	for _, filter := range filters {
		if filter.value != "" {
			query.AddString(filter.name, &filter.value)
		}
	}
}

// LoginAs logs in to Permit Elements as the user that login names, in its tenant, with
// POST /v2/auth/elements_login_as, and returns the reply: the URL to send the user's browser to,
// which completes the login, and the tokens of the login. The request's body holds the UserID
// and the TenantID of login, each the key or the ID, both sent also when empty.
//
// LoginAs is sent with an environment-level API key, of the environment of the user and the
// tenant: the route names no project and no environment. The API answers a key of a wider level,
// and an environment-level key with read access only, with a 200 whose Error is Forbidden access
// and whose ErrorCode is 403. The call sends no lookup of the scope of the API key and reads none
// of [WithScope], and with [WithFactsViaPDP] it still goes to the API. It is sent again only
// after a 429, which the API did not act on: after a 500, 502, 503 or 504 reply or a failed
// connection, the API may have logged the user in, so LoginAs returns that error.
//
// The RedirectURL, the Token and the ElementBearerToken of the reply are each a [models.Secret],
// which prints a marker in place of the credential: read it with [models.Secret.Value].
// encoding/json writes the marker for each of the three too, so code that sends the login to a
// browser as JSON builds that JSON from the Value of each field. A reply in 200-299 whose Error
// and ErrorCode say that the login failed is returned as it is, with no error. The API sets the
// Token, the ElementBearerToken and the RedirectURL of a login that succeeds, which logs the user
// in by its keys or by its IDs, and an empty Error and a zero ErrorCode. For a login that fails,
// such as one of a user or a tenant that the environment does not have, or of a user without a
// role in the tenant, it sets the Error, such as User not found, the ErrorCode, such as 404, and
// a RedirectURL to an error page, and no token.
//
// The client keeps no login's credentials: they are the user's, not the client's, so the set of
// credentials that the client keeps out of its errors and log lines, such as its API key, does not
// grow with logins. An error reply of LoginAs has the three replaced in its body. A credential's
// Value that the application passes to another call as plain data, such as the value of an
// attribute, is not replaced in that call's errors and log lines.
//
// LoginAs returns an error, and no reply:
//
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     such as one whose Detail names each field that the API rejects for a 422;
//   - for a reply in 200-299 that is not a JSON object of a login: an Error that says so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsService) LoginAs(ctx context.Context, login models.UserLoginRequestInput,
) (*models.EmbeddedLoginRequestOutput, error) {
	r := request{op: opElementsLoginAs, target: apiTarget, body: login}
	return do[models.EmbeddedLoginRequestOutput](ctx, s.client, r)
}

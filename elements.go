package permit

import (
	"context"

	"github.com/permitio/permit-golang/v2/models"
)

// opElementsLoginAs is the ID of the operation of the login to Permit Elements.
const opElementsLoginAs = "elements_login_as"

// ElementsService logs a user of the application in to Permit Elements, the components of a user
// interface that Permit serves for an application to embed; [Client.Elements] holds it.
//
// Its calls need no scope: the route names no project and no environment, so they send no lookup
// of the scope of the API key, and read none of [WithScope]. The published spec of the API does
// not list the route, so the SDK sends it as v1 and the other Permit SDKs do.
type ElementsService struct {
	client *Client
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

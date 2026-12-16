package models

import "encoding/json"

// UserLoginRequestInput names the user to log in to Permit Elements as, and the tenant that the
// login gives access to, as ElementsService.LoginAs of the root package sends it. Both fields are
// required and always sent: an empty one is sent as the empty string.
type UserLoginRequestInput struct {
	// UserID is the key or the ID of the user to log in as.
	UserID string `json:"user_id"`

	// TenantID is the key or the ID of the tenant that the login gives access to.
	TenantID string `json:"tenant_id"`
}

// EmbeddedLoginRequestOutput is the reply to a login to Permit Elements: the URL to send the
// user's browser to, which completes the login, and the tokens of the login. RedirectURL, Token
// and ElementBearerToken are each a [Secret], which prints a marker in place of the credential:
// read it with [Secret.Value]. When the login failed, Error and ErrorCode say why.
type EmbeddedLoginRequestOutput struct {
	// Error is the message of the error when the login failed, or empty when the reply holds
	// none.
	Error string `json:"error,omitzero"`

	// ErrorCode is the code of the error when the login failed, or 0 when the reply holds none.
	ErrorCode int `json:"error_code,omitzero"`

	// Token is the token of the login, or the empty Secret when the reply holds none.
	Token Secret `json:"token,omitzero"`

	// Extra is the extra data of the login, or empty when the reply holds none.
	Extra string `json:"extra,omitzero"`

	// RedirectURL is the URL to send the user's browser to, to complete the login. It is a Secret,
	// as the URL that completes a login can hold its token.
	RedirectURL Secret `json:"redirect_url"`

	// ElementBearerToken is the bearer token of the login, or the empty Secret when the reply
	// holds none.
	ElementBearerToken Secret `json:"element_bearer_token,omitzero"`
}

// loginContent is the body of Content: the URL that completes a login.
type loginContent struct {
	URL string `json:"url"`
}

// Content returns the body that the login route of an application returns to the login method of
// Permit Elements of a bearer token or of a header, as the other Permit SDKs return it: the JSON
// object {"url": ...} with the value of RedirectURL, such as {"url":"https://..."}, as
// encoding/json writes it: an &, a < and a > of the URL are written as \u0026, \u003c and \u003e,
// which a JSON decoder reads back. It is a [Secret], as the URL completes the login, so it prints a
// marker in place of the body: write its [Secret.Value] as the body of the reply, with the
// Content-Type application/json. A login whose RedirectURL is empty gives {"url":""}. Content is in
// early access, as the login of Permit Elements of a bearer token or of a header is.
func (o EmbeddedLoginRequestOutput) Content() Secret {
	//nolint:errchkjson // A struct of one string always encodes.
	body, _ := json.Marshal(loginContent{URL: o.RedirectURL.Value()})
	return NewSecret(string(body))
}

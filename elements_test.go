package permit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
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

// elementsLoginRoute is the route of the login of Permit Elements, as mockpermit.Server.Handle
// takes it.
const elementsLoginRoute = "POST /v2/auth/elements_login_as"

// The credentials of the replies of the tests of the redaction of a login. They are not in the
// shape of a Permit API key, which the client hides whatever it holds, so only the client's Set
// hides them.
const (
	loginTokenValue    = "opaque-login-token"
	loginBearerValue   = "opaque-bearer-token"
	loginRedirectValue = "https://api.example.com/v2/auth/login_elements?code=opaque-redirect"
)

// loginReplyBody is a reply of the API to a login, with the credentials of the tests of the
// redaction.
const loginReplyBody = `{"token":"` + loginTokenValue + `","redirect_url":"` +
	loginRedirectValue + `","element_bearer_token":"` + loginBearerValue + `"}`

// someLogin is the login of the tests that do not test the body.
var someLogin = models.UserLoginRequestInput{UserID: "alice", TenantID: "tenant-a"}

// TestElementsLoginAsBodies checks the body of a login byte for byte against the golden files in
// testdata/golden: the zero UserLoginRequestInput sends both fields, which the API requires, as
// empty strings; and a user and a tenant with characters that an encoder may escape keep <, > and
// &, and send U+2028 and U+2029 escaped, as encoding/json writes them.
func TestElementsLoginAsBodies(t *testing.T) {
	for _, tc := range []struct {
		golden string
		login  models.UserLoginRequestInput
	}{
		{"elements_login_as.zero.golden", models.UserLoginRequestInput{}},
		{
			"elements_login_as.every-field.golden", models.UserLoginRequestInput{
				UserID: fixtures.UUIDKey,
				TenantID: fixtures.HTMLSpecial + " " + fixtures.LineSeparator +
					fixtures.ParagraphSeparator,
			},
		},
	} {
		t.Run(tc.golden, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(elementsLoginRoute, mockpermit.Reply{Body: loginReplyBody})
			if _, err := projectClient(t, api).Elements.LoginAs(t.Context(), tc.login); err != nil {
				t.Fatalf("LoginAs returned %v", err)
			}
			requests := api.Requests()
			if len(requests) != 1 {
				t.Fatalf("LoginAs sent %d requests, want 1", len(requests))
			}
			requests[0].ExpectBytes(t, filepath.Join("testdata", "golden", tc.golden))
		})
	}
}

// TestElementsLoginCredentials checks the credentials of the reply to a login, its token, its
// bearer token and its redirect URL. The login that LoginAs returns holds each, which its Value
// method gives, and prints the marker in place of each with fmt's verbs, slog's text and JSON
// handlers and encoding/json. None joins the client's Set, which keeps only the client's own
// credentials. An error reply of the route that holds them under their field names holds the
// marker in place of each in its body, and none of them in its text, its Detail or the client's
// Debug lines, as the client replaces those fields in every error reply of the route.
func TestElementsLoginCredentials(t *testing.T) {
	values := []string{loginTokenValue, loginBearerValue, loginRedirectValue}
	const detail = "the login has expired"
	errorBody := `{"detail":"` + detail + `","token":"` + loginTokenValue + `","redirect_url":"` +
		loginRedirectValue + `","element_bearer_token":"` + loginBearerValue + `"}`
	logger, logged := debugLog()
	api := mockpermit.NewAPI(t)
	api.Handle(elementsLoginRoute, mockpermit.Reply{Body: loginReplyBody},
		mockpermit.Reply{Status: http.StatusBadRequest, Body: errorBody})
	c := projectClient(t, api, WithLogger(logger))
	ctx := t.Context()
	login, err := c.Elements.LoginAs(ctx, someLogin)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{
		login.Token.Value(), login.ElementBearerToken.Value(), login.RedirectURL.Value(),
	}
	if diff := cmp.Diff(values, got); diff != "" {
		t.Fatalf("the login holds credentials that differ (-want +got):\n%s", diff)
	}
	for _, value := range values {
		if c.secrets.Contains(value) {
			t.Errorf("the credential %s of the login joined the client's Set", value)
		}
	}

	var printed bytes.Buffer
	_, _ = fmt.Fprintf(&printed, "%v %+v %#v %s\n", *login, *login, *login, login.Token)
	text := slog.New(slog.NewTextHandler(&printed, nil))
	text.Info("the login", "login", *login, "credential", login.Token)
	jsonLog := slog.New(slog.NewJSONHandler(&printed, nil))
	jsonLog.Info("the login", "login", *login, "credential", login.Token)
	encoded, err := json.Marshal(login)
	if err != nil {
		t.Fatal(err)
	}
	printed.Write(encoded)
	scanner := canary.NewScanner(values...)
	_, _ = scanner.Write(printed.Bytes())
	scanner.Check(t)
	const markers = 6*3 + 3 // Six printings of the login, and three of the token alone.
	if n := bytes.Count(printed.Bytes(), []byte(redact.Marker)); n != markers {
		t.Errorf("the printed login shows the marker %d times, want it in place of each "+
			"credential, %d times:\n%s", n, markers, printed.Bytes())
	}

	_, err = c.Elements.LoginAs(ctx, someLogin)
	e := mustError(t, err)
	if e.StatusCode != http.StatusBadRequest || e.Detail != detail ||
		bytes.Count(e.Body, []byte(redact.Marker)) != len(values) {
		t.Errorf("the 400 returned %#v, want its detail and its body with the marker in place "+
			"of each credential", e)
	}
	if !bytes.Contains(logged(), []byte(`"status":400`)) {
		t.Errorf("the client wrote no Debug line for the 400:\n%s", logged())
	}
	scanner = canary.NewScanner(values...)
	_, _ = fmt.Fprintf(scanner, "%v %+v %#v %s %s", err, err, e, e.Body, e.Detail)
	_, _ = scanner.Write(logged())
	scanner.Check(t)
}

// TestElementsLoginsAddNothingToTheSet checks that 100 logins through one client, each with its
// own token, bearer token and redirect URL, add none of their 300 credentials to the client's Set,
// so that the Set of a server that logs its users in does not grow with each login.
func TestElementsLoginsAddNothingToTheSet(t *testing.T) {
	const logins = 100
	values := make([]string, 0, 3*logins)
	replies := make([]mockpermit.Reply, 0, logins)
	for i := range logins {
		token := fmt.Sprintf("opaque-login-token-%03d", i)
		bearer := fmt.Sprintf("opaque-bearer-token-%03d", i)
		redirect := fmt.Sprintf("https://api.example.com/v2/auth/login_elements?code=opaque-%03d",
			i)
		values = append(values, token, bearer, redirect)
		replies = append(replies, mockpermit.Reply{Body: `{"token":"` + token +
			`","redirect_url":"` + redirect + `","element_bearer_token":"` + bearer + `"}`})
	}
	api := mockpermit.NewAPI(t)
	api.Handle(elementsLoginRoute, replies...)
	c := projectClient(t, api)
	for i := range logins {
		login, err := c.Elements.LoginAs(t.Context(), someLogin)
		if err != nil {
			t.Fatalf("login %d returned %v", i, err)
		}
		got := []string{
			login.Token.Value(), login.ElementBearerToken.Value(), login.RedirectURL.Value(),
		}
		if diff := cmp.Diff(values[3*i:3*i+3], got); diff != "" {
			t.Fatalf("login %d holds credentials that differ (-want +got):\n%s", i, diff)
		}
	}
	var joined []string
	for _, value := range values {
		if c.secrets.Contains(value) {
			joined = append(joined, value)
		}
	}
	if len(joined) > 0 {
		t.Errorf("%d of the %d credentials of the logins joined the client's Set, such as %s",
			len(joined), len(values), joined[0])
	}
}

// TestElementsLoginAsReturnsAFailedLogin checks that a reply in 200-299 that says that the login
// failed, with an error and its code and without a token, is returned as it is, with no error.
func TestElementsLoginAsReturnsAFailedLogin(t *testing.T) {
	api := mockpermit.NewAPI(t)
	api.Handle(elementsLoginRoute, mockpermit.Reply{
		Body: `{"error":"USER_NOT_FOUND","error_code":404,"extra":"the user is not in the tenant"}`,
	})
	login, err := projectClient(t, api).Elements.LoginAs(t.Context(), someLogin)
	if err != nil {
		t.Fatalf("LoginAs returned %v, want the reply", err)
	}
	want := &models.EmbeddedLoginRequestOutput{
		Error: "USER_NOT_FOUND", ErrorCode: http.StatusNotFound,
		Extra: "the user is not in the tenant",
	}
	if diff := cmp.Diff(want, login); diff != "" {
		t.Errorf("LoginAs returned a login that differs (-want +got):\n%s", diff)
	}
}

// TestMalformedElementsLoginHoldsNoToken checks that the error of a reply in 200-299 that is not a
// login, as its token is not a string, does not hold the token.
func TestMalformedElementsLoginHoldsNoToken(t *testing.T) {
	for _, body := range []string{
		`{"token":{"value":"opaque-nested-token"}}`, `{"token":["opaque-listed-token"]}`,
	} {
		api := mockpermit.NewAPI(t)
		api.Handle(elementsLoginRoute, mockpermit.Reply{Body: body})
		_, err := projectClient(t, api).Elements.LoginAs(t.Context(), someLogin)
		e := mustError(t, err)
		if strings.Contains(fmt.Sprintf("%v %+v %#v %s", err, err, e, e.Body), "opaque") {
			t.Errorf("the error of the reply %q holds its token: %+v", body, err)
		}
	}
}

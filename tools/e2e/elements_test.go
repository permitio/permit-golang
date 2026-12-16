//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/internal/testhook"
	"github.com/permitio/permit-golang/v2/models"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework/seed"
)

// elementsLoginAs is the scenario of the login of Permit Elements. It seeds a user with a role in
// a tenant, and lists the role assignments of the user with the environment-level API key of the
// run, which must hold that role in that tenant. Its subtest token_and_redirect_url then logs in
// as that user in that tenant with the same key, whose scope the call does not look up, and
// expects a token, a bearer token and a redirect URL, without an error, as the API answers a
// login of a user with a role in the tenant. The login's credentials join the secrets that no
// Debug log of the run may hold, as scanLogin says.
func elementsLoginAs(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		const tenant, user, role = "elements-tenant", "elements-user", "elements-member"
		s.seed(t, world{
			roles: []seed.Role{{Key: role}}, tenants: []string{tenant}, users: []string{user},
			assignments: []seed.RoleAssignment{{User: user, Role: role, Tenant: tenant}},
		})
		c := s.client(t, s.env.APIKey())
		page, err := c.RoleAssignments.List(s.ctx(t), &permit.RoleAssignmentsListOptions{
			Users: []string{user}, Tenants: []string{tenant},
		})
		if err != nil {
			t.Fatalf("List of the role assignments of the user %s: %v", user, err)
		}
		if len(page.Data) != 1 || page.Data[0].Role != role || page.Data[0].Tenant != tenant {
			t.Fatalf("the user %s has the role assignments %+v, want the role %s in the tenant "+
				"%s, which the login needs", user, page.Data, role, tenant)
		}
		t.Run("token_and_redirect_url", func(t *testing.T) {
			login, err := c.Elements.LoginAs(s.ctx(t), models.UserLoginRequestInput{
				UserID: user, TenantID: tenant,
			})
			if err != nil {
				t.Fatalf("LoginAs of the user %s in the tenant %s: %v", user, tenant, err)
			}
			if login.Error != "" || login.ErrorCode != 0 {
				t.Errorf("LoginAs returned the error %q of the code %d, want a login", login.Error,
					login.ErrorCode)
			}
			for name, credential := range map[string]models.Secret{
				"token": login.Token, "bearer token": login.ElementBearerToken,
				"redirect URL": login.RedirectURL,
			} {
				if credential.Value() == "" {
					t.Errorf("LoginAs returned a login without a %s", name)
				}
			}
			s.scanLogin(t, login)
		})
	}
}

// scanLogin adds the credentials of login, a login of Permit Elements, to the secrets that
// logsHoldNoKey scans the Debug logs of the run for, each unless they hold it already: its token,
// its bearer token, and its redirect URL when that holds neither, as the scan for a credential
// covers a redirect URL that holds it, and the control of the scan, which finds each secret
// exactly once, would find that credential twice. It fails t for a credential shorter than
// minScannedKey. A login without a token failed, and adds nothing: its redirect URL is that of an
// error page.
func (s *suite) scanLogin(t *testing.T, login *models.EmbeddedLoginRequestOutput) {
	t.Helper()
	token, bearer := login.Token.Value(), login.ElementBearerToken.Value()
	if token == "" {
		return
	}
	credentials := []string{token}
	if bearer != "" {
		credentials = append(credentials, bearer)
	}
	redirect := login.RedirectURL.Value()
	if redirect != "" && !slices.ContainsFunc(credentials, func(credential string) bool {
		return strings.Contains(redirect, credential)
	}) {
		credentials = append(credentials, redirect)
	}
	for _, credential := range credentials {
		switch {
		case len(credential) < minScannedKey:
			t.Errorf("a credential of a login of Permit Elements has %d characters; the scan of "+
				"the logs needs %d or more", len(credential), minScannedKey)
		case !slices.Contains(s.secrets, credential):
			s.secrets = append(s.secrets, credential)
		}
	}
}

// TestLoginCredentialsScanned runs the scenarios that log in to Permit Elements in a dry run of
// its own, whose clients reach the fake through a proxy that keeps the token, the bearer token
// and the redirect URL of each login that the fake answers. Each token and bearer token must have
// joined the secrets that logs_hold_no_key scans the Debug logs of the run for, and each redirect
// URL too, or hold one of them; the scan of the run's logs, its control included, must then pass.
func TestLoginCredentialsScanned(t *testing.T) {
	record, err := testhook.Create(filepath.Join(t.TempDir(), "record.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := record.Close(0); closeErr != nil {
			t.Errorf("closing the record: %v", closeErr)
		}
	})
	s := startSuite(t, dryRunConfig, record)
	target, err := url.Parse(s.apiURL)
	if err != nil {
		t.Fatal(err)
	}
	type loginReply struct {
		Token       string `json:"token"`
		Bearer      string `json:"element_bearer_token"`
		RedirectURL string `json:"redirect_url"`
	}
	var mu sync.Mutex
	var logins []loginReply
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(target) },
		ModifyResponse: func(resp *http.Response) error {
			if resp.Request.URL.Path != "/v2/auth/elements_login_as" {
				return nil
			}
			body, err := io.ReadAll(resp.Body)
			if closeErr := resp.Body.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				return err
			}
			resp.Body = io.NopCloser(bytes.NewReader(body))
			var login loginReply
			if err := json.Unmarshal(body, &login); err != nil {
				return err
			}
			mu.Lock()
			defer mu.Unlock()
			logins = append(logins, login)
			return nil
		},
	}
	server := httptest.NewServer(proxy)
	t.Cleanup(server.Close)
	s.apiURL = server.URL
	loginScenarios := []string{
		"elements_login_as", "elements_session_access_requests", "operation_approval_lifecycle",
	}
	var ran []string
	for _, sc := range dryRunConfig.plan(cloudScenarios) {
		if slices.Contains(loginScenarios, sc.name) {
			s.pdpURL, s.pdp = s.fakePDPs[sc.calls], sc.calls
			t.Run(sc.name, sc.run(s))
			ran = append(ran, sc.name)
		}
	}
	if !slices.Equal(ran, loginScenarios) {
		t.Fatalf("ran the scenarios %q, want %q", ran, loginScenarios)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(logins) == 0 {
		t.Fatal("the proxy saw no login")
	}
	for i, login := range logins {
		for _, credential := range []struct{ name, value string }{
			{"token", login.Token}, {"bearer token", login.Bearer},
		} {
			if !slices.Contains(s.secrets, credential.value) {
				t.Errorf("the %s of login %d is not a secret that the scan looks for",
					credential.name, i)
			}
		}
		if !slices.ContainsFunc(s.secrets, func(secret string) bool {
			return strings.Contains(login.RedirectURL, secret)
		}) {
			t.Errorf("the redirect URL of login %d holds no secret that the scan looks for", i)
		}
	}
	t.Run("logs_hold_no_key", logsHoldNoKey(s))
}

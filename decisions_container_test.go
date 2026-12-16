package permit

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/transport"
)

// The routes of the decisions of decisions_container.go, as mockpermit.Server.Handle takes them.
const (
	allTenantsRoute  = "POST /allowed/all-tenants"
	userTenantsRoute = "POST /user-tenants"
	checkURLRoute    = "POST /allowed_url"
)

// The reply fixtures of the three routes, in testdata/replies, as the wire cases serve them.
const (
	allTenantsFixture  = "is_allowed_all_tenants_allowed_all_tenants_post.200.json"
	userTenantsFixture = "Get_User_Tenants_user_tenants_post.200.json"
	checkURLFixture    = "is_allowed_url_allowed_url_post.200.json"
)

// reportURL is the URL of the checks of a URL of the tests that do not test it.
const reportURL = "https://app.example.com/documents/2026-report"

// FuzzContainerDecisionReplies checks the readers of the replies of the tenants on any body: each
// returns a list of tenants or an *Error that matches ErrMalformedDecision, never both and never
// a panic. The tenants that readAllowedTenants returns are at most the decisions of the reply.
func FuzzContainerDecisionReplies(f *testing.F) {
	for _, body := range []string{
		replyFixtureOf(f, allTenantsFixture), replyFixtureOf(f, userTenantsFixture),
		`{"allowed_tenants":[]}`, `[]`, `null`, `{"allowed_tenants":[{"allow":true}]}`,
		`[{"Key":"a"}]`, `{"allowed_tenants":[{"allow":false,"tenant":{"key":"a","key":"b"}}]}`,
	} {
		f.Add([]byte(body))
	}
	allTenantsOp, userTenantsOp := defaultOp(f, opAllTenantsCheck), defaultOp(f, opUserTenants)
	f.Fuzz(func(t *testing.T, body []byte) {
		reply := transport.Reply{Status: http.StatusOK, Body: body}
		allowed, err := readAllowedTenants(allTenantsOp, reply)
		checkFuzzResult(t, "readAllowedTenants", body, allowed != nil, err)
		var decisions struct {
			AllowedTenants []json.RawMessage `json:"allowed_tenants"`
		}
		if err == nil && (json.Unmarshal(body, &decisions) != nil ||
			len(allowed) > len(decisions.AllowedTenants)) {
			t.Errorf("readAllowedTenants of %q returned %d tenants of %d decisions", body,
				len(allowed), len(decisions.AllowedTenants))
		}
		tenants, err := readTenants(userTenantsOp, reply)
		checkFuzzResult(t, "readTenants", body, tenants != nil, err)
		var items []json.RawMessage
		if err == nil && (json.Unmarshal(body, &items) != nil || len(items) != len(tenants)) {
			t.Errorf("readTenants of %q returned %d tenants of %d items", body, len(tenants),
				len(items))
		}
	})
}

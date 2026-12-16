package permit

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/transport"
)

// The routes of the PDP's lists of who may do what, as mockpermit.Server.Handle takes them.
const (
	userPermissionsRoute = "POST /user-permissions"
	authorizedUsersRoute = "POST /authorized_users"
)

// The reply fixtures of the two routes, in testdata/replies, as the wire cases serve them.
const (
	permissionsFixture     = "Get_User_Permissions_user_permissions_post.200.json"
	authorizedUsersFixture = "authorized_users_authorized_users_post.200.json"
)

// replyFixtureOf returns the reply fixture name of testdata/replies, and fails tb when it cannot be
// read.
func replyFixtureOf(tb testing.TB, name string) string {
	tb.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "replies", name))
	if err != nil {
		tb.Fatal(err)
	}
	return string(data)
}

// defaultOp returns the operation id of rest.Default, and fails tb when it holds none.
func defaultOp(tb testing.TB, id string) rest.Op {
	tb.Helper()
	op, ok := rest.Default().Op(id)
	if !ok {
		tb.Fatalf("rest.Default holds no operation %s", id)
	}
	return op
}

// TestPermissionsFiltersKeepTheirKeys checks that a filter keeps the keys it was given, although
// the caller changes the slice that it passed with ..., between building the option and the call.
func TestPermissionsFiltersKeepTheirKeys(t *testing.T) {
	keys := []string{"a", "b"}
	opts := []PermissionsOption{
		WithTenants(keys...), WithResources(keys...),
		WithResourceTypes(keys...),
	}
	keys[0] = "changed"
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	pdp.Handle(userPermissionsRoute, mockpermit.Reply{Body: `{}`})
	if _, err := decisionClient(t, api, pdp).UserPermissions(t.Context(), alice,
		opts...); err != nil {
		t.Fatalf("UserPermissions returned %v", err)
	}
	onlyRequest(t, pdp).ExpectJSON(t, `{"user":{"key":"alice"},"tenants":["a","b"],`+
		`"resources":["a","b"],"resource_types":["a","b"]}`)
}

// FuzzPermissionsReplies checks the readers of the two replies on any body: each returns a result
// or an *Error that matches ErrMalformedDecision, never both and never a panic. A result of
// UserPermissions has an entry for each key of the reply, each with a list of permissions, and
// one of AuthorizedUsers has a list of assignments for each of its users.
func FuzzPermissionsReplies(f *testing.F) {
	for _, body := range []string{
		replyFixtureOf(f, permissionsFixture), replyFixtureOf(f, authorizedUsersFixture),
		`{}`, `null`, `{"a:b":{"permissions":[]},"a:b":{"permissions":[]}}`,
		`{"resource":"r","tenant":"t","users":{"alice":[{}]}}`,
		`{"a:b":{"Permissions":[]}}`, `{"permissions":{"a:b":{"permissions":["x:y"]}}}`,
	} {
		f.Add([]byte(body))
	}
	permissionsOp, usersOp := defaultOp(f, opUserPermissions), defaultOp(f, opAuthorizedUsers)
	f.Fuzz(func(t *testing.T, body []byte) {
		reply := transport.Reply{Status: http.StatusOK, Body: body}
		permissions, err := readPermissions(permissionsOp, reply)
		checkFuzzResult(t, "readPermissions", body, permissions != nil, err)
		for key, p := range permissions {
			if p.Permissions == nil {
				t.Errorf("readPermissions of %q returned no list of permissions under %q", body,
					key)
			}
		}
		var keys map[string]json.RawMessage
		if err == nil && (json.Unmarshal(body, &keys) != nil || len(keys) != len(permissions)) {
			t.Errorf("readPermissions of %q returned %d entries for the keys %v", body,
				len(permissions), keys)
		}
		users, err := readAuthorizedUsers(usersOp, reply)
		checkFuzzResult(t, "readAuthorizedUsers", body, users.Users != nil, err)
		for user, assignments := range users.Users {
			if assignments == nil {
				t.Errorf("readAuthorizedUsers of %q returned no assignments for %q", body, user)
			}
		}
	})
}

// checkFuzzResult checks that a reader of a reply, name, returned a result, as got says, or an
// error that matches ErrMalformedDecision, and not both, for body.
func checkFuzzResult(t *testing.T, name string, body []byte, got bool, err error) {
	t.Helper()
	if got == (err != nil) || err != nil && !errors.Is(err, ErrMalformedDecision) {
		t.Errorf("%s of %q returned a result: %t, and the error %v; want a result or an error "+
			"that matches ErrMalformedDecision", name, body, got, err)
	}
}

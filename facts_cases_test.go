package permit_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
)

// factsWait is the timeout of the waits of the tests below, which a request carries as 1.5.
const factsWait = 1500 * time.Millisecond

// waitsSent returns the wait headers of each request that server got, such as "1.5 fail", and ""
// for a request without them.
func waitsSent(server *mockpermit.Server) []string {
	var sent []string
	for _, r := range server.Requests() {
		var values []string
		for _, name := range wireWaitHeaderNames {
			values = append(values, r.Header.Values(name)...)
		}
		sent = append(sent, strings.Join(values, " "))
	}
	return sent
}

// TestFactsWaitForSync checks the wait for sync of each call of the facts API:
//   - through the copy that the WaitForSync of its service returns, a call that the PDP container
//     waits on carries the timeout and the last policy, and the service itself still sends none;
//   - with a policy that is not one, such a call is an error, as is every other call through the
//     copy, and every call of a client that sends facts to the API: each names the operation and
//     the rule, and sends nothing, not even the lookup of the scope;
//   - with WithWaitForSync, the calls that the container waits on carry the wait of the client, and
//     the others none, and no error.
func TestFactsWaitForSync(t *testing.T) {
	fail := permit.WithSyncPolicy(permit.SyncPolicyFail)
	for c, mode := range wireCaseModes(t) {
		op, ok := rest.Default().Op(c.Op)
		if !ok || !op.Facts {
			continue
		}
		t.Run(c.Method+"/"+string(mode), func(t *testing.T) {
			rejects := func(rule validate.Rule, policies ...permit.SyncOption) {
				t.Helper()
				client := serveCase(t, c, mode).client(t, mode)
				waitForSync(client, factsWait, policies...)
				got, err := c.Call(t.Context(), client)
				if want := invalidConfig(c.Op, rule); !errors.Is(err, permit.ErrInvalidConfig) ||
					err.Error() != want || !isNoResult(got) {
					t.Errorf("the call of the copy returned %+v and %v, want the error %s", got,
						err, want)
				}
			}
			if mode == apiMode {
				rejects(validate.WaitForSyncFactsViaAPI, fail)
				return
			}
			want := ""
			if op.WaitsForSync {
				want = "1.5 fail"
				rejects(validate.WaitForSyncPolicyUnknown, fail, permit.WithSyncPolicy("FAIL"))
				checkWaitOfACopy(t, c, want,
					permit.WithSyncPolicy(permit.SyncPolicyIgnore), fail)
			} else {
				rejects(validate.WaitForSyncNotWaiting, fail)
			}
			s := serveCase(t, c, mode, c.Reply)
			client := s.client(t, mode, permit.WithWaitForSync(factsWait, fail))
			checkFactsResult(t, c, client)
			if got := waitsSent(s.to); !slices.Equal(got, []string{want}) {
				t.Errorf(
					"the call of a client that waits sent the waits %q, want %q once",
					got,
					want,
				)
			}
		})
	}
}

// checkFactsResult checks that the call of c through client returns the result of its reply.
func checkFactsResult(t *testing.T, c wireCase, client *permit.Client) {
	t.Helper()
	got, err := c.Call(t.Context(), client)
	if diff := cmp.Diff(c.WantResult, got); err != nil || diff != "" {
		t.Errorf("the call returned %v and a result that differs (-want +got):\n%s", err, diff)
	}
}

// checkWaitOfACopy checks that the call of c through copies of WaitForSync with policies sends the
// wait want, and then the call through the services that the copies are of sends none.
func checkWaitOfACopy(t *testing.T, c wireCase, want string, policies ...permit.SyncOption) {
	t.Helper()
	s := serveCase(t, c, factsViaPDPMode, c.Reply, c.Reply)
	client := s.client(t, factsViaPDPMode)
	tenants, users, assignments := client.Tenants, client.Users, client.RoleAssignments
	instances, tuples := client.ResourceInstances, client.RelationshipTuples
	waitForSync(client, factsWait, policies...)
	checkFactsResult(t, c, client)
	client.Tenants, client.Users, client.RoleAssignments = tenants, users, assignments
	client.ResourceInstances, client.RelationshipTuples = instances, tuples
	checkFactsResult(t, c, client)
	if got := waitsSent(s.to); !slices.Equal(got, []string{want, ""}) {
		t.Errorf("the calls of the copy and of its service sent the waits %q, want %q and none",
			got, want)
	}
}

// TestFactsOptionsChangeNoOtherCall runs the wire case of each call that is not of the facts API
// with a client of WithFactsViaPDP and WithWaitForSync: it goes to the same server along the same
// path, without a wait, also when its route is under /v2/facts, as that of a set rule or an invite.
func TestFactsOptionsChangeNoOtherCall(t *testing.T) {
	withFacts := func(tb testing.TB, api, pdp *mockpermit.Server, opts ...permit.Option,
	) *permit.Client {
		tb.Helper()
		return wireTestClient(tb, api, pdp, append(opts, permit.WithFactsViaPDP(),
			permit.WithWaitForSync(factsWait))...)
	}
	for c, mode := range wireCaseModes(t) {
		if op, ok := rest.Default().Op(c.Op); !ok || !op.Facts {
			runWireCase(t, c, mode, withFacts)
		}
	}
}

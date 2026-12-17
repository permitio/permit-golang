package permit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/testkit/concurrent"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
)

// opFactsUpdate is the test-only operation of the facts tests, a write that the PDP container waits
// on.
var opFactsUpdate = rest.Op{
	ID: "test_facts_update", Method: http.MethodPatch,
	Route: rest.TestPrefix + "v2/facts/{proj_id}/{env_id}/objects/{object_id}", Facts: true,
	WaitsForSync: true, KeyLevel: rest.EnvironmentLevel, RequestModel: "TestObject",
	ResponseModel: "TestObject",
}

// pdpUpdateRoute is the route of opFactsUpdate on the PDP container.
const pdpUpdateRoute = "PATCH /__test/facts/objects/{object_id}"

// factsClient returns a test client with opFactsUpdate whose URLs point at api and pdp, with
// mockpermit's API key and opts, and closes it when the test ends.
func factsClient(t *testing.T, api, pdp *mockpermit.Server, opts ...Option) *Client {
	t.Helper()
	clearEnv(t)
	base := []Option{WithAPIKey(mockpermit.APIKey), WithAPIURL(api.URL), WithPDPURL(pdp.URL)}
	c := newTestClient(t, append(base, opts...), opFactsUpdate)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// update makes a call of opFactsUpdate for the object key, with the body {"key": key}, through
// f, as a method of a facts service does.
func update(ctx context.Context, f facts, key string) (*testObject, error) {
	r, err := f.prepare(ctx, request{
		op: opFactsUpdate.ID, params: []string{key}, body: testObject{Key: key},
	})
	if err != nil {
		return nil, err
	}
	return do[testObject](ctx, f.client, r)
}

// waitHeaders returns the wait headers of a request: X-Wait-Timeout and X-Timeout-Policy, each
// "-" when the request has none.
func waitHeaders(h http.Header) string {
	values := []string{"-", "-"}
	for i, name := range []string{headerWaitTimeout, headerTimeoutPolicy} {
		if v, ok := h[name]; ok {
			values[i] = strings.Join(v, ",")
		}
	}
	return values[0] + " " + values[1]
}

// TestWaitForSyncHeaders checks the wait headers of a write that the PDP container waits on, from
// the wait of the client, WithWaitForSync, that of a copy of WaitForSync, or both: the timeout of
// the copy replaces that of the client, also with 0, and its policy does when the copy gives one;
// without one, the copy sends the client's policy. A wait without a policy sends none.
func TestWaitForSyncHeaders(t *testing.T) {
	failAfter2s := []Option{WithWaitForSync(2*time.Second, WithSyncPolicy(SyncPolicyFail))}
	for _, tc := range []struct {
		name   string
		client []Option
		// call is the wait of the copy that makes the write, or nil for the client's facts.
		call *syncWait
		want string
	}{
		{name: "no wait", want: "- -"},
		{name: "the client's wait", client: failAfter2s, want: "2 fail"},
		{name: "the client's 0", client: []Option{WithWaitForSync(0)}, want: "0 -"},
		{name: "the copy's 0", call: &syncWait{}, want: "0 -"},
		{
			name: "the copy's 0 and the client's policy", client: failAfter2s, call: &syncWait{},
			want: "0 fail",
		},
		{
			name: "the copy's wait without a limit and its policy", client: failAfter2s,
			call: &syncWait{timeout: -time.Second, policy: SyncPolicyIgnore}, want: "-1 ignore",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			pdp.Handle(pdpUpdateRoute, mockpermit.Reply{Body: `{"key":"a"}`})
			f := facts{client: factsClient(t, api, pdp, append(tc.client, WithFactsViaPDP())...)}
			if tc.call != nil {
				f = f.withWait(*tc.call)
			}
			if got, err := update(t.Context(), f, "a"); err != nil || got.Key != "a" {
				t.Fatalf("the write returned %+v, %v; want the object a", got, err)
			}
			if got := waitHeaders(onlyRequest(t, pdp).Header); got != tc.want {
				t.Errorf("the write sent the wait %q, want %q", got, tc.want)
			}
		})
	}
}

// TestWaitForSyncPolicies checks the options of WaitForSync: the last policy counts, and a policy
// that is not one, the zero SyncOption too, is an error that matches ErrInvalidConfig, whatever
// policy comes before or after it, and sends nothing, not even the lookup of the scope.
func TestWaitForSyncPolicies(t *testing.T) {
	fail, ignore := WithSyncPolicy(SyncPolicyFail), WithSyncPolicy(SyncPolicyIgnore)
	for _, tc := range []struct {
		opts  []SyncOption
		valid bool
	}{
		{[]SyncOption{ignore, fail}, true},
		{[]SyncOption{{}}, false},
		{[]SyncOption{fail, WithSyncPolicy("FAIL")}, false},
		{[]SyncOption{{}, fail}, false},
	} {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		if tc.valid {
			pdp.Handle(pdpUpdateRoute, mockpermit.Reply{Body: `{"key":"a"}`})
		}
		f := facts{client: factsClient(t, api, pdp, WithFactsViaPDP())}
		_, err := update(t.Context(), f.withWait(newSyncWait(time.Second, tc.opts)), "a")
		if tc.valid {
			if got := waitHeaders(onlyRequest(t, pdp).Header); err != nil || got != "1 fail" {
				t.Errorf("the policies %q returned %v and sent the wait %q, want 1 fail", tc.opts,
					err, got)
			}
			continue
		}
		want := "permit: invalid configuration: test_facts_update: " +
			validate.WaitForSyncPolicyUnknown.Message
		if !errors.Is(err, ErrInvalidConfig) || err.Error() != want {
			t.Errorf("the policies %q returned %v, want %q", tc.opts, err, want)
		}
		api.AssertUntouched()
		pdp.AssertUntouched()
	}
}

func TestWaitSeconds(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0:                       "0",
		time.Nanosecond:         "0.000000001",
		1118 * time.Millisecond: "1.118",
		10 * time.Second:        "10",
		math.MaxInt64:           "9223372036.854775807",
		-time.Nanosecond:        "-1",
		math.MinInt64:           "-1",
	} {
		if got := waitSeconds(d); got != want {
			t.Errorf("waitSeconds(%v) = %q, want %q", d, got, want)
		}
	}
}

// TestPrepareRejectsOtherOperations checks that prepare returns an error for an operation that is
// not one of facts and for one that the registry does not hold.
func TestPrepareRejectsOtherOperations(t *testing.T) {
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	f := facts{client: factsClient(t, api, pdp)}
	for op, want := range map[string]string{
		opListRoles: "permit: list_roles is not an operation of the facts API; send it to its " +
			"own server",
		"test_nothing": "permit: the operation test_nothing is not in the client's operation " +
			"registry",
	} {
		r, err := f.prepare(t.Context(), request{op: op})
		if err == nil || err.Error() != want || errors.Is(err, ErrInvalidConfig) {
			t.Errorf("prepare of %s returned %+v, %v; want %q", op, r, err, want)
		}
	}
	api.AssertUntouched()
	pdp.AssertUntouched()
}

// TestFactsConcurrentWaits makes 100 calls at once under -race, which a start barrier releases
// together: the even ones wait for sync, each with a timeout of its own and alternately each
// policy, through copies of one facts, and the odd ones do not wait, through that facts itself.
// Each request must carry the wait of its own call, and a call that does not wait none.
func TestFactsConcurrentWaits(t *testing.T) {
	const calls = 100
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	replies := make([]mockpermit.Reply, calls)
	for i := range replies {
		replies[i] = mockpermit.Reply{Body: `{"key":"k"}`}
	}
	pdp.Handle(pdpUpdateRoute, replies...)
	plain := facts{client: factsClient(t, api, pdp, WithFactsViaPDP())}
	policies := []SyncPolicy{SyncPolicyFail, SyncPolicyIgnore}
	want := func(i int) string {
		if i%2 == 1 {
			return "- -"
		}
		seconds := strconv.FormatFloat(float64(i)/1000, 'f', -1, 64)
		return seconds + " " + string(policies[i/2%2])
	}
	err := concurrent.Run(t, calls, 30*time.Second, func(ctx context.Context, i int) error {
		f := plain
		if i%2 == 0 {
			f = plain.withWait(syncWait{
				timeout: time.Duration(i) * time.Millisecond, policy: policies[i/2%2],
			})
		}
		_, err := update(ctx, f, "k"+strconv.Itoa(i))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	requests := pdp.Requests()
	if len(requests) != calls {
		t.Fatalf("the PDP got %d requests, want %d", len(requests), calls)
	}
	for _, r := range requests {
		i, err := strconv.Atoi(strings.TrimPrefix(r.RawPath, "/__test/facts/objects/k"))
		if err != nil {
			t.Fatalf("a request went to %s: %v", r.RawPath, err)
		}
		if got := waitHeaders(r.Header); got != want(i) {
			t.Errorf("the request of call %d carries the wait %q, want %q", i, got, want(i))
		}
	}
	api.AssertUntouched()
}

// TestNewWarnsAboutFactsViaTheCloudPDP checks that New warns once, with the PDP URL, when
// WithFactsViaPDP sends facts to the cloud PDP, whether an option or the environment gives its
// URL, and not for another host or without the option.
func TestNewWarnsAboutFactsViaTheCloudPDP(t *testing.T) {
	const cloud = "https://cloudpdp.api.permit.io"
	for _, tc := range []struct {
		name string
		// pdpURL is the PDP URL from an option; empty to leave the option out.
		pdpURL string
		// envPDPURL is the value of PERMIT_PDP_URL; empty to leave it unset.
		envPDPURL string
		viaPDP    bool
		warn      bool
	}{
		{name: "the cloud PDP", pdpURL: cloud, viaPDP: true, warn: true},
		{
			name:   "in upper case, with a port, a path and a dot at the end of the host",
			pdpURL: "HTTP://CLOUDPDP.API.PERMIT.IO.:443/x/", viaPDP: true, warn: true,
		},
		{name: "from the environment", envPDPURL: cloud, viaPDP: true, warn: true},
		{name: "without the option", pdpURL: cloud},
		{name: "the default PDP URL", viaPDP: true},
		{
			name: "a host that ends in the cloud PDP's", viaPDP: true,
			pdpURL: "https://eu.cloudpdp.api.permit.io",
		},
		{
			name: "a host that starts with the cloud PDP's", viaPDP: true,
			pdpURL: "https://cloudpdp.api.permit.io.example.com",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			if tc.envPDPURL != "" {
				t.Setenv(envPDPURL, tc.envPDPURL)
			}
			var out bytes.Buffer
			opts := []Option{
				WithAPIKey(canary.Key("cloudpdp")), WithAPIURL(codeURL),
				WithLogger(slog.New(logHandlers["JSON"](&out))),
			}
			if tc.pdpURL != "" {
				opts = append(opts, WithPDPURL(tc.pdpURL))
			}
			if tc.viaPDP {
				opts = append(opts, WithFactsViaPDP())
			}
			c := mustNew(t, opts...)
			got := jsonLines(t, out.Bytes())
			if !tc.warn {
				if len(got) != 0 {
					t.Errorf("New logged %d lines, want none: %v", len(got), got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("New logged %d lines, want 1 warning: %v", len(got), got)
			}
			if got[0]["level"] != "WARN" || got[0]["url"] != c.pdpURL ||
				!strings.HasPrefix(fmt.Sprint(got[0]["msg"]), "permit: ") {
				t.Errorf("New logged %v, want a warning whose message starts with permit: and "+
					"whose url is %s", got[0], c.pdpURL)
			}
		})
	}
}

package permit

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the PDP's decisions, as mockpermit.Server.Handle takes them.
const (
	checkRoute     = "POST /allowed"
	bulkCheckRoute = "POST /allowed/bulk"
)

// decisionClient returns a client whose URLs point at api and pdp, with mockpermit's API key and
// opts, and closes it when the test ends.
func decisionClient(t *testing.T, api, pdp *mockpermit.Server, opts ...Option) *Client {
	t.Helper()
	clearEnv(t)
	base := []Option{WithAPIKey(mockpermit.APIKey), WithAPIURL(api.URL), WithPDPURL(pdp.URL)}
	c := mustNew(t, append(base, opts...)...)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// onlyRequest returns the one request that server got, and fails the test when it got another
// number of requests.
func onlyRequest(t *testing.T, server *mockpermit.Server) mockpermit.Request {
	t.Helper()
	requests := server.Requests()
	if len(requests) != 1 {
		t.Fatalf("the PDP got %d requests, want 1", len(requests))
	}
	return requests[0]
}

// The user, the action and the resource of the tests that do not test them.
var (
	alice    = User{Key: "alice"}
	document = Resource{Type: "document", Key: "2026-report"}
)

// readCheck returns the check whether alice may read resource, which the tests of FilterObjects
// give it for a []Resource.
func readCheck(resource Resource) CheckRequest {
	return CheckRequest{User: alice, Action: "read", Resource: resource}
}

// report is a type of an application's own, whose values the tests of FilterObjects filter: a
// document with an ID, in a tenant, with a number of pages.
type report struct {
	ID     string
	Tenant string
	Pages  int
}

// reportCheck returns the check whether alice may read r: the instance r.ID of document in the
// tenant of r, with its pages as an attribute.
func reportCheck(r report) CheckRequest {
	return CheckRequest{User: alice, Action: "read", Resource: Resource{
		Type: "document", Key: r.ID, Tenant: r.Tenant, Attributes: map[string]any{"pages": r.Pages},
	}}
}

// TestDecisionsMergeTheSharedContext checks that BulkCheck and FilterObjects send the context of
// WithDecisionContext with the context of each check merged over it: as it is for a check without
// a context, and else with the keys of both, the check's value where both have a key, and the
// maps inside merged key by key. Neither the shared context nor a check's context changes. Each
// sends its checks in one request and keeps their order: BulkCheck returns a decision for each, and
// FilterObjects calls check once for each value, of a type of the caller's, and returns the values
// that the PDP allows.
func TestDecisionsMergeTheSharedContext(t *testing.T) {
	shared := func() map[string]any {
		return map[string]any{
			"now": 1, "flags": []any{"a"},
			"request": map[string]any{"ip": "192.0.2.1", "headers": map[string]any{"agent": "x"}},
		}
	}
	own := func() []map[string]any {
		return []map[string]any{
			nil,
			{"now": 2},
			{"request": map[string]any{"headers": map[string]any{"lang": "en"}, "path": "/r"}},
			{"request": "none", "flags": []any{"b"}, "extra": nil},
		}
	}
	const body = `[
		{"user":{"key":"alice"},"action":"read","resource":{"type":"document","key":"q1",
			"tenant":"t1","attributes":{"pages":1}},
			"context":{"now":1,"flags":["a"],
				"request":{"ip":"192.0.2.1","headers":{"agent":"x"}}}},
		{"user":{"key":"alice"},"action":"read","resource":{"type":"document","key":"q2",
			"tenant":"t1","attributes":{"pages":2}},
			"context":{"now":2,"flags":["a"],
				"request":{"ip":"192.0.2.1","headers":{"agent":"x"}}}},
		{"user":{"key":"alice"},"action":"read","resource":{"type":"document","key":"q3",
			"tenant":"t1","attributes":{"pages":3}},
			"context":{"now":1,"flags":["a"],
				"request":{"ip":"192.0.2.1","headers":{"agent":"x","lang":"en"},"path":"/r"}}},
		{"user":{"key":"alice"},"action":"read","resource":{"type":"document","key":"q4",
			"tenant":"t1","attributes":{"pages":4}},
			"context":{"now":1,"flags":["b"],"request":"none","extra":null}}
	]`
	reports := []report{
		{ID: "q1", Tenant: "t1", Pages: 1},
		{ID: "q2", Tenant: "t1", Pages: 2},
		{ID: "q3", Tenant: "t1", Pages: 3},
		{ID: "q4", Tenant: "t1", Pages: 4},
	}
	const reply = `{"allow":[{"allow":true},{"allow":true},{"allow":false},{"allow":true}]}`
	for name, call := range map[string]func(c *Client, s map[string]any,
		contexts []map[string]any) error{
		"BulkCheck": func(c *Client, s map[string]any, contexts []map[string]any) error {
			checks := make([]CheckRequest, len(reports))
			for i, r := range reports {
				checks[i] = reportCheck(r)
				checks[i].Context = contexts[i]
			}
			got, err := c.BulkCheck(t.Context(), checks, WithDecisionContext(s))
			if diff := cmp.Diff([]bool{true, true, false, true}, got); err == nil && diff != "" {
				t.Errorf("BulkCheck returned decisions that differ (-want +got):\n%s", diff)
			}
			return err
		},
		"FilterObjects": func(c *Client, s map[string]any, contexts []map[string]any) error {
			i := 0
			got, err := FilterObjects(t.Context(), c, reports, func(r report) CheckRequest {
				check := reportCheck(r)
				check.Context = contexts[i]
				i++
				return check
			}, WithDecisionContext(s))
			want := []report{reports[0], reports[1], reports[3]}
			if diff := cmp.Diff(want, got); err == nil && diff != "" {
				t.Errorf("FilterObjects returned reports that differ (-want +got):\n%s", diff)
			}
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			pdp.Handle(bulkCheckRoute, mockpermit.Reply{Body: reply})
			s, contexts := shared(), own()
			if err := call(decisionClient(t, api, pdp), s, contexts); err != nil {
				t.Fatalf("%s returned %v", name, err)
			}
			onlyRequest(t, pdp).ExpectJSON(t, body)
			if diff := cmp.Diff(shared(), s); diff != "" {
				t.Errorf("%s changed the shared context (-before +after):\n%s", name, diff)
			}
			if diff := cmp.Diff(own(), contexts); diff != "" {
				t.Errorf("%s changed the contexts of the checks (-before +after):\n%s", name,
					diff)
			}
			api.AssertUntouched()
		})
	}
}

// TestMergeContext checks the context that a check sends, its own context merged over the shared
// context of its call: the keys of both; for a key of both, two maps merged key by key at every
// depth, and else the check's value, a null, a list, a nil map and a map of another type too; the
// shared context for a check without a context, and the check's own for a call without one.
func TestMergeContext(t *testing.T) {
	for _, tc := range []struct {
		name        string
		shared, own map[string]any
		want        map[string]any
	}{
		{name: "neither", want: nil},
		{
			name: "the shared context alone", shared: map[string]any{"a": 1},
			want: map[string]any{"a": 1},
		},
		{
			name: "the shared context and an empty map", shared: map[string]any{"a": 1},
			own: map[string]any{}, want: map[string]any{"a": 1},
		},
		{name: "the own context alone", own: map[string]any{"a": 1}, want: map[string]any{"a": 1}},
		{
			name: "a key of both", shared: map[string]any{"a": 1, "b": "x"},
			own:  map[string]any{"a": 2, "c": true},
			want: map[string]any{"a": 2, "b": "x", "c": true},
		},
		{
			name: "maps at every depth",
			shared: map[string]any{
				"a": map[string]any{"b": map[string]any{"c": 1, "d": 1}, "e": 1},
			},
			own: map[string]any{"a": map[string]any{"b": map[string]any{"d": 2, "f": 2}}},
			want: map[string]any{
				"a": map[string]any{"b": map[string]any{"c": 1, "d": 2, "f": 2}, "e": 1},
			},
		},
		{
			name: "a value over a map", shared: map[string]any{"a": map[string]any{"b": 1}},
			own: map[string]any{"a": "x"}, want: map[string]any{"a": "x"},
		},
		{
			name: "a map over a value", shared: map[string]any{"a": "x"},
			own:  map[string]any{"a": map[string]any{"b": 1}},
			want: map[string]any{"a": map[string]any{"b": 1}},
		},
		{
			name: "a nil map over a map", shared: map[string]any{"a": map[string]any{"b": 1}},
			own:  map[string]any{"a": map[string]any(nil)},
			want: map[string]any{"a": map[string]any(nil)},
		},
		{
			name: "a map over a nil map", shared: map[string]any{"a": map[string]any(nil)},
			own:  map[string]any{"a": map[string]any{"b": 1}},
			want: map[string]any{"a": map[string]any{"b": 1}},
		},
		{
			name: "a list over a list", shared: map[string]any{"a": []any{1, 2}},
			own: map[string]any{"a": []any{3}}, want: map[string]any{"a": []any{3}},
		},
		{
			name:   "a map over a map of another type",
			shared: map[string]any{"a": map[string]string{"c": "x"}},
			own:    map[string]any{"a": map[string]any{"b": 1}},
			want:   map[string]any{"a": map[string]any{"b": 1}},
		},
		{
			name:   "a models.Attributes over a map",
			shared: map[string]any{"a": map[string]any{"b": 1}},
			own:    map[string]any{"a": models.Attributes{"c": "x"}},
			want:   map[string]any{"a": models.Attributes{"c": "x"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := mergeContext(tc.shared, tc.own)
			if diff := cmp.Diff(tc.want, nonEmpty(got)); diff != "" {
				t.Errorf("mergeContext(%v, %v) differs (-want +got):\n%s", tc.shared, tc.own,
					diff)
			}
		})
	}
}

// deepMergeOracle merges own over shared as the deep merge of a dict does, the reference that
// FuzzMergeContext compares mergeContext with: each key of own replaces the value of shared,
// unless both values are maps, which it merges in the same way. It returns a new map, also for
// two empty maps, and a new map for each pair of maps that it merges. A nil map is not a map here,
// as JSON writes it as null.
func deepMergeOracle(shared, own map[string]any) map[string]any {
	merged := map[string]any{}
	maps.Copy(merged, shared)
	for key, value := range own {
		sharedMap, sharedOK := merged[key].(map[string]any)
		ownMap, ownOK := value.(map[string]any)
		if sharedOK && ownOK && sharedMap != nil && ownMap != nil {
			merged[key] = deepMergeOracle(sharedMap, ownMap)
		} else {
			merged[key] = value
		}
	}
	return merged
}

// FuzzMergeContext checks mergeContext against deepMergeOracle for two JSON objects, and that it
// changes neither of them.
func FuzzMergeContext(f *testing.F) {
	f.Add(`{"a":{"b":{"c":1,"d":1},"e":1},"f":[1]}`, `{"a":{"b":{"d":2,"f":2}},"f":{"g":null}}`)
	f.Add(`{"a":{"b":1}}`, `{"a":null}`)
	f.Add(`{"a":{}}`, `{"a":{"b":{}}}`)
	f.Add(`{"a":{"b":1}}`, `{"a":{}}`)
	f.Add(`{}`, `{"a":1}`)
	f.Add(`{"a":1}`, `{}`)
	f.Fuzz(func(t *testing.T, sharedJSON, ownJSON string) {
		shared, own := fuzzObject(sharedJSON), fuzzObject(ownJSON)
		got := nonEmpty(mergeContext(shared, own))
		want := nonEmpty(deepMergeOracle(shared, own))
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("mergeContext(%s, %s) differs (-want +got):\n%s", sharedJSON, ownJSON, diff)
		}
		if diff := cmp.Diff(fuzzObject(sharedJSON), shared); diff != "" {
			t.Errorf("mergeContext changed the shared context %s:\n%s", sharedJSON, diff)
		}
		if diff := cmp.Diff(fuzzObject(ownJSON), own); diff != "" {
			t.Errorf("mergeContext changed the own context %s:\n%s", ownJSON, diff)
		}
	})
}

// TestNoChecksSendNothing checks that BulkCheck and FilterObjects of no checks send no request
// and return an empty list, with a context of the call too, and after Close an error that matches
// ErrClosed, as Check does. FilterObjects calls check for no item.
func TestNoChecksSendNothing(t *testing.T) {
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	c := decisionClient(t, api, pdp)
	shared := WithDecisionContext(map[string]any{"now": 1})
	for _, checks := range [][]CheckRequest{nil, {}} {
		if got, err := c.BulkCheck(t.Context(), checks, shared); err != nil || got == nil ||
			len(got) != 0 {
			t.Errorf("BulkCheck(%#v) returned %#v, %v; want an empty list", checks, got, err)
		}
	}
	calls := 0
	for _, items := range [][]report{nil, {}} {
		got, err := FilterObjects(t.Context(), c, items, func(r report) CheckRequest {
			calls++
			return reportCheck(r)
		}, shared)
		if err != nil || got == nil || len(got) != 0 {
			t.Errorf("FilterObjects(%#v) returned %#v, %v; want an empty list", items, got, err)
		}
	}
	if calls != 0 {
		t.Errorf("FilterObjects of no items called check %d times, want none", calls)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	_, checkErr := c.Check(t.Context(), alice, "read", document)
	_, bulkErr := c.BulkCheck(t.Context(), nil)
	_, filterErr := FilterObjects(t.Context(), c, nil, readCheck)
	for name, err := range map[string]error{
		"Check": checkErr, "BulkCheck": bulkErr, "FilterObjects": filterErr,
	} {
		if !errors.Is(err, ErrClosed) {
			t.Errorf("%s after Close returned %v, want ErrClosed", name, err)
		}
	}
	pdp.AssertUntouched()
	api.AssertUntouched()
}

// fuzzFields returns the n fields of s, a fuzz input, separated by NUL bytes: those that s holds,
// each made valid UTF-8, which encoding/json writes as it is, then empty ones.
func fuzzFields(s string, n int) []string {
	fields := strings.SplitN(s, "\x00", n)
	for i, field := range fields {
		fields[i] = strings.ToValidUTF8(field, "�")
	}
	for len(fields) < n {
		fields = append(fields, "")
	}
	return fields
}

// fuzzObject returns the JSON object that s holds, with each number as a json.Number, or nil when
// s holds none.
func fuzzObject(s string) map[string]any {
	var m map[string]any
	if wire.Decode([]byte(s), &m) != nil {
		return nil
	}
	return m
}

// putText sets m[name] to text, when text is not empty.
func putText(m map[string]any, name, text string) {
	if text != "" {
		m[name] = text
	}
}

// putObject sets m[name] to object, when object is not empty.
func putObject(m map[string]any, name string, object map[string]any) {
	if len(object) > 0 {
		m[name] = object
	}
}

// FuzzCheckBody checks that the body of a check holds each input as it was given, and nothing
// else: the key, the names and the email of the user, the action, and the type and the key of the
// resource, each as given, also when empty for the key of the user, the action and the type,
// which are required, and left out when empty for the others; the tenant of the resource as
// given, or default when empty; and the maps of attributes and of context, with JSON values of
// any type, as given, or left out when empty. The strings of texts and the JSON objects of
// objects are separated by NUL bytes.
func FuzzCheckBody(f *testing.F) {
	f.Add("alice\x00Alice\x00Liddell\x00alice@example.com\x00read\x00document\x002026-report\x00"+
		"tenant-a", []byte(`{"age":30,"big":9007199254740993}`+"\x00"+`{"pages":1.5e3}`+"\x00"+
		`{"from":"<>&"}`+"\x00"+`{"now":1730000000,"nested":{"a":[1,true,null,"x"]}}`))
	f.Add("\x00\x00\x00\x00\x00\x00\x00", []byte("{}\x00null\x00[]\x00\"x\""))
	f.Fuzz(func(t *testing.T, texts string, objects []byte) {
		s := fuzzFields(texts, 8)
		o := fuzzFields(string(objects), 4)
		check := CheckRequest{
			User: User{
				Key: s[0], FirstName: s[1], LastName: s[2], Email: s[3],
				Attributes: fuzzObject(o[0]),
			},
			Action: s[4],
			Resource: Resource{
				Type: s[5], Key: s[6], Tenant: s[7], Attributes: fuzzObject(o[1]),
				Context: fuzzObject(o[2]),
			},
			Context: fuzzObject(o[3]),
		}
		body, err := wire.Encode(check.sent(defaultTenant))
		if err != nil {
			t.Fatalf("encoding %#v: %v", check, err)
		}
		var got map[string]any
		if err := wire.Decode(body, &got); err != nil {
			t.Fatalf("the body %s does not decode: %v", body, err)
		}
		user := map[string]any{"key": check.User.Key}
		putText(user, "first_name", check.User.FirstName)
		putText(user, "last_name", check.User.LastName)
		putText(user, "email", check.User.Email)
		putObject(user, "attributes", check.User.Attributes)
		tenant := check.Resource.Tenant
		if tenant == "" {
			tenant = "default"
		}
		resource := map[string]any{"type": check.Resource.Type, "tenant": tenant}
		putText(resource, "key", check.Resource.Key)
		putObject(resource, "attributes", check.Resource.Attributes)
		putObject(resource, "context", check.Resource.Context)
		want := map[string]any{"user": user, "action": check.Action, "resource": resource}
		putObject(want, "context", check.Context)
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("the body %s differs from the check (-want +got):\n%s", body, diff)
		}
	})
}

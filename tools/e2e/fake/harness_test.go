package fake

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// projectKey is the project's API key of the fakes of these tests.
const projectKey = "permit_key_FAKEfaketest"

// unspecifiedRoutes are the routes of the fakes of these tests that the specs do not have: those
// of operations that the fake does not know, and two that match the same paths.
var unspecifiedRoutes = []Route{
	{"GET", "/v2/facts/{proj_id}/{env_id}/users/bulk", "bulk_users"},
	{"POST", "/v2/facts/{proj_id}/{env_id}/users/{user_id}", "post_user"},
	{"DELETE", "/v2/facts/{proj_id}/{env_id}/users", "delete_users"},
	{"PUT", "/v2/projects/{proj_id}/envs/{env_id}/copy", "copy_environment"},
	{"POST", "/v2/same/{first}", "same_first"},
	{"POST", "/v2/same/{second}", "same_second"},
}

// specOperations returns the operationId of each operation of the spec snapshot name of
// tools/specs, by its method and its path, such as "GET /v2/projects". It reads the snapshot itself
// rather than through tools/drift, which needs the SDK's module, which the copy of this module that
// the mutation tests run in does not hold.
func specOperations(name string) (map[string]string, error) {
	data, err := os.ReadFile("../../specs/" + name + ".json")
	if err != nil {
		return nil, err
	}
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"` //nolint:tagliatelle // OpenAPI's name.
		} `json:"paths"`
	}
	if err := json.Unmarshal(data, &spec); err != nil {
		return nil, err
	}
	operations := map[string]string{}
	for path, methods := range spec.Paths {
		for method, op := range methods {
			operations[strings.ToUpper(method)+" "+path] = op.OperationID
		}
	}
	if len(operations) == 0 {
		return nil, errors.New("the spec " + name + " has no operations")
	}
	return operations, nil
}

// routes returns the routes of the control plane's spec and of the login of Permit Elements, which
// the dry run of the live suite serves too, and unspecifiedRoutes. A route with a parameter comes
// before the one with a literal in its place, so that the fake finds neither by the order alone.
var routes = sync.OnceValues(func() ([]Route, error) {
	var all []Route
	for _, spec := range []string{"control-plane", "elements-login"} {
		operations, err := specOperations(spec)
		if err != nil {
			return nil, err
		}
		for _, operation := range slices.Backward(slices.Sorted(maps.Keys(operations))) {
			method, path, _ := strings.Cut(operation, " ")
			all = append(all, Route{Method: method, Template: path, Op: operations[operation]})
		}
	}
	return append(all, unspecifiedRoutes...), nil
})

// recordingTB is a testing.TB that keeps the errors that the fake reports, rather than failing
// the test.
type recordingTB struct {
	*testing.T

	mu     sync.Mutex
	errors []string
}

func (tb *recordingTB) Errorf(format string, args ...any) {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	tb.errors = append(tb.errors, fmt.Sprintf(format, args...))
}

func (tb *recordingTB) Fatal(args ...any) {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	tb.errors = append(tb.errors, fmt.Sprint(args...))
}

// take returns the errors that tb kept, and forgets them.
func (tb *recordingTB) take() []string {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	errs := tb.errors
	tb.errors = nil
	return errs
}

// harness is a fake with the TB that it reports to.
type harness struct {
	t    *testing.T
	tb   *recordingTB
	fake *Fake

	// names are the values of the $names of the steps, and keys the API keys of their "by". key is
	// the name of the one that a step without a "by" carries.
	names, keys map[string]string
	key         string
}

// newHarness starts a fake of routes, whose check rejects a body that holds "bad" and cannot
// check one that holds "unknown", and which lists the relations of a resource as the paginated
// object of the Permit API.
func newHarness(t *testing.T) *harness {
	t.Helper()
	return harnessWith(t, func(op string) bool { return op == "list_resource_relations" })
}

// harnessWith is newHarness with paged as the Config.Paged of the fake.
func harnessWith(t *testing.T, paged func(op string) bool) *harness {
	t.Helper()
	served, err := routes()
	if err != nil {
		t.Fatal(err)
	}
	tb := &recordingTB{T: t}
	f := New(tb, Config{
		Routes: served, Check: checkTestBody, Project: "proj", ProjectAPIKey: projectKey,
		Paged: paged,
	})
	t.Cleanup(func() {
		if errs := tb.take(); errs != nil {
			t.Errorf("the fake reported errors that the test did not take: %q", errs)
		}
	})
	return &harness{
		t: t, tb: tb, fake: f, key: "project", names: map[string]string{
			"envs": "/v2/projects/proj/envs", "facts": "/v2/facts/proj/dev",
			"schema": "/v2/schema/proj/dev", "project": f.ProjectID(), "org": f.org,
		},
		keys: map[string]string{
			"project": projectKey, "nobody": "", "unknown": "permit_key_FAKEunknown",
		},
	}
}

// newEnvironment starts the fake of newHarness with the environment dev, whose API key "by dev"
// gives.
func newEnvironment(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	h.environment("dev")
	return h
}

// checkTestBody is the check of the bodies of the fakes of these tests, as newHarness says.
func checkTestBody(op string, body []byte) ([]string, error) {
	switch {
	case strings.Contains(string(body), "unknown"):
		return nil, errors.New("no schema for " + op)
	case strings.Contains(string(body), "bad"):
		return []string{"#/key is bad"}, nil
	}
	return nil, nil
}

// environment creates the environment key in the project, keeps its ID as $<key> and its API key
// as "by <key>", and returns the API key.
func (h *harness) environment(key string) string {
	h.t.Helper()
	h.keys[key] = text(h.run(steps{
		{"POST $envs by project as " + key, `{"key": "` + key + `"}`, "200"},
		{"GET /v2/api-key/proj/" + key + " by project", "", "200"},
	}), "secret")
	return h.keys[key]
}

// step is a request to a fake and the reply that a test wants for it.
//
// call is the method and the path, and after them "by" and the name in harness.keys of the API
// key of the request, harness.key without it, and "as" and the name under which the harness
// keeps the ID that the reply holds: "POST $facts/users by dev as alice". body is the request's
// body, if any. want is the status, and after it, when the test reads the reply, the message of
// an error, "=" and the JSON that the reply equals, or a JSON pattern that the reply fits, as
// mismatch says. A $name in any of them is the value of that name in harness.names.
//
// The fake must report no error for the request to its TB, but for a want of 501, for which it
// must report the one that it does not implement the request.
type step struct{ call, body, want string }

// steps are requests that a test sends in order.
type steps []step

// run sends each request of all and fails the test for each that does not get what it wants. It
// returns the reply to the last one, or nil when that is no object.
func (h *harness) run(all steps) object {
	h.t.Helper()
	var reply object
	for _, s := range all {
		report := ""
		if strings.HasPrefix(s.want, "501") {
			report = "): the fake does not implement this request"
		}
		reply = h.send(s, report)
	}
	return reply
}

// reports is run for requests for each of which the fake must report one error, which holds
// report.
func (h *harness) reports(report string, all steps) {
	h.t.Helper()
	for _, s := range all {
		h.send(s, report)
	}
}

// send sends the request of s and fails the test when the reply is not what s wants, or the fake
// does not report report, or nothing when that is empty. It returns the reply, or nil when it is
// no object.
func (h *harness) send(s step, report string) object {
	h.t.Helper()
	call, body, want := strings.Fields(h.expand(s.call)), h.expand(s.body), h.expand(s.want)
	key, as := h.keys[h.key], ""
	for i := 2; i < len(call); i += 2 {
		if call[i] == "as" {
			as = call[i+1]
			continue
		}
		var ok bool
		if key, ok = h.keys[call[i+1]]; !ok || call[i] != "by" {
			h.t.Fatalf("the step %q names no key that the test has", s.call)
		}
	}
	status, reply := h.do(call[0], call[1], body, key)
	if why := unwanted(want, status, reply); why != "" {
		h.t.Errorf("%s %s\n\tanswered %d %v\n\twant %s\n\t%s", strings.Join(call, " "), body,
			status, reply, want, why)
	}
	errs := h.tb.take()
	if report == "" && len(errs) > 0 ||
		report != "" && (len(errs) != 1 || !strings.Contains(errs[0], report)) {
		h.t.Errorf("%s %s\n\treported %q\n\twant %q", strings.Join(call, " "), body, errs, report)
	}
	o, _ := reply.(object)
	if as != "" {
		if h.names[as] = text(o, "id"); h.names[as] == "" {
			h.t.Fatalf("%s %s answered %v, which holds no ID", strings.Join(call, " "), body, reply)
		}
	}
	return o
}

// expand returns s with the value of each $name of it.
func (h *harness) expand(s string) string {
	h.t.Helper()
	return os.Expand(s, func(name string) string {
		value, ok := h.names[name]
		if !ok {
			h.t.Fatalf("the test has no $%s, which %q names", name, s)
		}
		return value
	})
}

// unwanted returns why the reply to a request, with status, is not the one that want, that of a
// step, describes, or "" when it is.
func unwanted(want string, status int, reply any) string {
	code, rest, _ := strings.Cut(want, " ")
	pattern, exact := strings.CutPrefix(rest, "= ")
	isPattern := rest != "" && strings.Contains(`{["`, rest[:1])
	switch {
	case code != strconv.Itoa(status):
		return "the status differs"
	case rest == "":
		return ""
	case !exact && !isPattern:
		o, _ := reply.(object)
		if text(o, "message") != rest && text(o, "detail") != rest {
			return "the message differs"
		}
		return ""
	}
	var value any
	if err := json.Unmarshal([]byte(pattern), &value); err != nil {
		return "the test wants no JSON: " + err.Error()
	}
	if exact && !reflect.DeepEqual(value, reply) {
		return "the reply differs"
	} else if exact {
		return ""
	}
	return mismatch(value, reply)
}

// mismatch returns why got does not fit want, a decoded JSON pattern, or "" when it does. An
// object fits a pattern that is an object when its fields fit those of the pattern, whatever
// others it has, and a string when that is its name, as nameOf gives it. An array fits one of as
// many values that its own fit, in order. The string "*" fits each value but null and the empty
// string, and as the pattern of a field, "-" wants the object without the field.
func mismatch(want, got any) string {
	switch want := want.(type) {
	case object:
		o, ok := got.(object)
		if !ok {
			return fmt.Sprintf("%v is no object", got)
		}
		for _, name := range slices.Sorted(maps.Keys(want)) {
			value, held := o[name]
			switch {
			case want[name] == "-" && !held:
				continue
			case want[name] == "-" || !held:
				return fmt.Sprintf("the field %s is %v, held: %t", name, value, held)
			}
			if why := mismatch(want[name], value); why != "" {
				return name + ": " + why
			}
		}
		return ""
	case []any:
		list, ok := got.([]any)
		if !ok || len(list) != len(want) {
			return fmt.Sprintf("%v is no list of %d", got, len(want))
		}
		for i := range want {
			if why := mismatch(want[i], list[i]); why != "" {
				return fmt.Sprintf("at %d, %s", i, why)
			}
		}
		return ""
	case string:
		if o, ok := got.(object); ok {
			got = nameOf(o)
		}
		if want == "*" && got != nil && got != "" {
			return ""
		}
	}
	if got != want {
		return fmt.Sprintf("%v, want %v", got, want)
	}
	return ""
}

// list is the want of a step whose reply is an array of the objects names, as nameOf names them.
func list(names ...string) string {
	return "200 " + jsonOf(append([]string{}, names...))
}

// page is the want of a step whose reply is the paginated object of the Permit API with the
// objects names, as nameOf names them, which are all that the list has.
func page(names ...string) string {
	return pageOf(len(names), names...)
}

// pageOf is page for a list that has total objects.
func pageOf(total int, names ...string) string {
	return fmt.Sprintf(`200 {"data": %s, "total_count": %d, "page_count": %d}`,
		jsonOf(append([]string{}, names...)), total, len(names))
}

// jsonOf returns v, a value of a test, as JSON.
func jsonOf(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(data)
}

// do sends method to path, of the fake's API unless it is a URL, with body, unless it is empty,
// and key, and returns the status and the decoded reply.
func (h *harness) do(method, path, body, key string) (int, any) {
	h.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	if strings.HasPrefix(path, "/") {
		path = h.fake.URL() + path
	}
	req, err := http.NewRequestWithContext(h.t.Context(), method, path, reader)
	if err != nil {
		h.t.Fatal(err)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatal(err)
	}
	var reply any
	if len(data) > 0 {
		if err := json.Unmarshal(data, &reply); err != nil {
			h.t.Fatalf("%s %s: the reply %q is not JSON", method, path, data)
		}
	}
	return resp.StatusCode, reply
}

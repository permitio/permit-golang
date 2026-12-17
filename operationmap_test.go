package permit_test

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
)

// operationMapFile maps each public method to the operations that its wire cases send. It is
// built from the code, so that tools/cmd/apicoverage, which reads it with the request record,
// can name the method that covers an operation: a request record holds no method names.
const operationMapFile = "testdata/operation-map.json"

// operationMap is the content of testdata/operation-map.json.
type operationMap struct {
	// Methods maps each public method that has a wire case, such as UsersService.Get, to the
	// operationIds of its cases, sorted.
	Methods map[string][]string `json:"methods"`

	// FactsViaPDP maps each public method whose wire cases run in factsViaPDPMode, such as
	// UsersService.Create, to the routes under /facts that those cases send to the PDP
	// container, such as "POST /facts/users", sorted. The container's spec gives these routes
	// operationIds of their own, which no wire case names, so tools/cmd/apicoverage reads the
	// routes to find the rows of coverage.yaml that each method reaches through the container.
	FactsViaPDP map[string][]string `json:"facts_via_pdp,omitempty"`
}

// buildOperationMap returns the operation map of the wire cases.
func buildOperationMap(cases []wireCase) operationMap {
	m := operationMap{Methods: map[string][]string{}, FactsViaPDP: map[string][]string{}}
	for _, c := range cases {
		if !slices.Contains(m.Methods[c.Method], c.Op) {
			m.Methods[c.Method] = append(m.Methods[c.Method], c.Op)
		}
		route, ok := factsViaPDP(c.Route)
		if ok && slices.Contains(c.Modes, factsViaPDPMode) &&
			!slices.Contains(m.FactsViaPDP[c.Method], route) {
			m.FactsViaPDP[c.Method] = append(m.FactsViaPDP[c.Method], route)
		}
	}
	for _, ops := range m.Methods {
		slices.Sort(ops)
	}
	for _, routes := range m.FactsViaPDP {
		slices.Sort(routes)
	}
	return m
}

// encode returns the content of testdata/operation-map.json for m: JSON with sorted keys and an
// indent of two spaces, and a final newline.
func (m operationMap) encode(t *testing.T) []byte {
	t.Helper()
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatalf("encoding the operation map: %v", err)
	}
	return append(data, '\n')
}

// unregisteredOps returns a problem for each wire case whose Op the registry does not hold.
func unregisteredOps(cases []wireCase, registry *rest.Registry) []string {
	var problems []string
	for _, c := range cases {
		if _, ok := registry.Op(c.Op); !ok {
			problems = append(problems, fmt.Sprintf("the wire case of %s names the operation %s, "+
				"which the operation registry does not hold; add its rest.Op to internal/rest, "+
				"or fix the case's Op", c.Method, c.Op))
		}
	}
	return problems
}

// TestOperationMap checks testdata/operation-map.json against the wire cases, and rewrites it
// with -update. It checks that the operation registry holds the Op of every wire case. It takes
// part in the request record, which tools/cmd/apicoverage reads with the map.
func TestOperationMap(t *testing.T) {
	mockpermit.RecordTest(t)
	cases := wireCases(t)
	for _, problem := range unregisteredOps(cases, rest.Default()) {
		t.Error(problem)
	}
	built := buildOperationMap(cases).encode(t)
	if *update {
		if err := os.WriteFile(operationMapFile, built, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", operationMapFile)
	}
	file, err := os.ReadFile(operationMapFile)
	if err != nil {
		t.Fatalf("%v; write the map with go test -run TestOperationMap -update .", err)
	}
	if diff := snapshotDiff(string(file), string(built)); diff != "" {
		t.Errorf("%s is stale (-file +wire cases):\n%s\nRewrite it with go test -run "+
			"TestOperationMap -update . and review its diff.", operationMapFile, diff)
	}
}

func TestUnregisteredOps(t *testing.T) {
	cases := append(scopeCases(), wireCase{Method: "UsersService.Get", Op: "no_such_op"})
	got := unregisteredOps(cases, rest.Default())
	want := []string{
		"the wire case of UsersService.Get names the operation no_such_op, which the operation " +
			"registry does not hold; add its rest.Op to internal/rest, or fix the case's Op",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unregisteredOps differs (-want +got):\n%s", diff)
	}
}

// TestBuildOperationMap checks the map of a method with more than one operation and more than one
// route, some of them repeated, and of a method that no case calls through the PDP container.
func TestBuildOperationMap(t *testing.T) {
	const users = "GET /v2/facts/{proj_id}/{env_id}/users"
	both := []wireMode{apiMode, factsViaPDPMode}
	got := buildOperationMap([]wireCase{
		{Method: "Client.Scope", Op: "get_scope", Route: "GET /v2/scope", Modes: both[:1]},
		{Method: "UsersService.Get", Op: "get_user", Route: users + "/{id}/more", Modes: both},
		{Method: "UsersService.Get", Op: "a_first_op", Route: users + "/{id}", Modes: both},
		{Method: "UsersService.Get", Op: "get_user", Route: users + "/{id}", Modes: both},
		{Method: "UsersService.List", Op: "list_users", Route: users, Modes: both[:1]},
	})
	want := operationMap{
		Methods: map[string][]string{
			"Client.Scope":      {"get_scope"},
			"UsersService.Get":  {"a_first_op", "get_user"},
			"UsersService.List": {"list_users"},
		},
		FactsViaPDP: map[string][]string{
			"UsersService.Get": {"GET /facts/users/{id}", "GET /facts/users/{id}/more"},
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("buildOperationMap differs (-want +got):\n%s", diff)
	}
}

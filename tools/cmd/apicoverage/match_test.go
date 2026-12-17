package main

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// mustTemplate parses a template that a test knows is valid.
func mustTemplate(t *testing.T, path string) template {
	t.Helper()
	tmpl, err := parseTemplate(path)
	if err != nil {
		t.Fatal(err)
	}
	return tmpl
}

func TestParseTemplate(t *testing.T) {
	for path, want := range map[string]template{
		"/allowed": {segments: []segment{{literal: "allowed"}}},
		"/v2/{proj_id}/x": {segments: []segment{
			{literal: "v2"}, {param: true}, {literal: "x"},
		}},
		"/facts/{full_path}": {segments: []segment{{literal: "facts"}, {param: true}}, rest: true},
		"/{full_path}/x":     {segments: []segment{{param: true}, {literal: "x"}}},
		"/v2/email_templates/": {segments: []segment{
			{literal: "v2"}, {literal: "email_templates"}, {literal: ""},
		}},
	} {
		got, err := parseTemplate(path)
		if err != nil {
			t.Errorf("parseTemplate(%q) returned %v", path, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("parseTemplate(%q) = %+v, want %+v", path, got, want)
		}
	}
	for path, want := range map[string]string{
		"/":        "does not start with / and a segment",
		"v2/x":     "does not start with /",
		"/v2//x":   `has an empty segment`,
		"/v2/{x":   `has the segment "{x"`,
		"/v2/x}":   `has the segment "x}"`,
		"/v2/{}":   `has the segment "{}"`,
		"/v2/{{x}": `has the segment "{{x}"`,
	} {
		if _, err := parseTemplate(path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("parseTemplate(%q) returned %v, want an error that contains %q", path, err,
				want)
		}
	}
}

func TestMoreLiteral(t *testing.T) {
	for _, tc := range []struct{ name, more, less string }{
		{"more literal segments", "/groups/direct", "/groups/{key}"},
		{"more literal segments after a parameter", "/{x}/b/c", "/a/{x}/{y}"},
		{"no {full_path}", "/facts/{x}", "/facts/{full_path}"},
		{"a literal segment before the other's", "/a/b/{x}", "/a/{x}/c"},
	} {
		more, less := mustTemplate(t, tc.more), mustTemplate(t, tc.less)
		if !moreLiteral(more, less) || moreLiteral(less, more) {
			t.Errorf("%s: a path that matches %q and %q does not belong to the first", tc.name,
				tc.more, tc.less)
		}
	}
	if same := mustTemplate(t, "/a/{x}"); moreLiteral(same, same) {
		t.Error("a template is more literal than itself")
	}
}

func TestMountResolve(t *testing.T) {
	m := mount{prefix: mustTemplate(t, "/v2/facts/{proj_id}/{env_id}"), sameAs: []string{"facts"}}
	for path, want := range map[string][]string{
		"/v2/facts/p/e/users/u": {"facts", "users", "u"},
		"/v2/facts/p/e":         nil,
		"/v2/facts//e/users":    nil,
		"/v2/fact/p/e/users":    nil,
	} {
		segments, err := splitPath(path)
		if err != nil {
			t.Fatal(err)
		}
		got, err := m.resolve(segments)
		if !slices.Equal(got, want) || (err == nil) != (want != nil) {
			t.Errorf("resolve(%q) = %q, %v; want %q", path, got, err, want)
		}
	}
}

// TestMatch checks which row of the fixture each request matches.
func TestMatch(t *testing.T) {
	f := newFixture(t)
	in, err := readInputs(options{specs: f.specs, opMap: f.opMap, records: []string{f.wire}})
	if err != nil {
		t.Fatal(err)
	}
	c := &checker{in: in}
	for _, tc := range []struct {
		target, method, path string
		want                 string
	}{
		{"api", "GET", "/v2/schema/p/e/groups/direct", "GET /v2/schema/{proj_id}/{env_id}/" +
			"groups/direct"},
		{"api", "GET", "/v2/schema/p/e/groups/g", "GET /v2/schema/{proj_id}/{env_id}/groups/" +
			"{group_instance_key}"},
		{"api", "GET", "/v2/schema/p/e/groups/a%2Fb", "GET /v2/schema/{proj_id}/{env_id}/" +
			"groups/{group_instance_key}"},
		{"api", "GET", "/v2/schema/p/e/groups/direct/users", "GET /v2/schema/{proj_id}/" +
			"{env_id}/groups/{group_instance_key}/users"},
		{"api", "GET", "/v2/schema/p/e/groups/", ""},
		{"api", "GET", "/v2/facts/p/e/email_templates/", "GET /v2/facts/{proj_id}/{env_id}/" +
			"email_templates/"},
		{"api", "GET", "/v2/facts/p/e/email_templates", ""},
		{"api", "GET", "/v2/%66acts/p/e/users/u", "GET /v2/facts/{proj_id}/{env_id}/users/" +
			"{user_id}"},
		{"api", "POST", "/v2/api-key/scope", ""},
		{"api", "GET", "/v2/api-key/scope/x", ""},
		{"api", "POST", "/v2/auth/elements_login_as", "POST /v2/auth/elements_login_as"},
		{"api", "POST", "/allowed", ""},
		{"api", "GET", "/v2/x/%zz", ""},
		{"pdp", "POST", "/allowed", "POST /allowed"},
		{"pdp", "POST", "/facts/users", "POST /facts/users"},
		{"pdp", "GET", "/facts/users/u", "ANY /facts/{full_path}"},
		{"pdp", "DELETE", "/facts/users/u/roles", "ANY /facts/{full_path}"},
		{"pdp", "POST", "/v2/facts/p/e/users", "POST /facts/users"},
		{"pdp", "GET", "/v2/facts/p/e/tenants/t/users", "ANY /facts/{full_path}"},
		{"pdp", "OPTIONS", "/facts/users/u", ""},
		{"pdp", "GET", "/facts/users//x", ""},
		{"pdp", "GET", "/facts", ""},
		{"pdp", "GET", "/health", "GET /health"},
		{"pdp", "GET", "/v2/api-key/scope", ""},
	} {
		got := c.match(request{target: tc.target, method: tc.method, path: tc.path})
		route := ""
		if got != nil {
			route = got.Route
		}
		if route != tc.want {
			t.Errorf("%s %s to the %s matched %q, want %q", tc.method, tc.path, tc.target,
				route, tc.want)
		}
	}
}

// TestRowMatchesMethod checks an ANY row, for which the inventory lists methods, or none.
func TestRowMatchesMethod(t *testing.T) {
	r := &row{method: anyMethod}
	for _, tc := range []struct {
		k    *known
		want bool
	}{
		{&known{methods: []string{"GET", "POST"}}, false},
		{&known{}, true},
		{nil, true},
	} {
		if got := r.matchesMethod("PUT", tc.k); got != tc.want {
			t.Errorf("the row matches PUT with %v: %v, want %v", tc.k, got, tc.want)
		}
	}
}

func TestStageOf(t *testing.T) {
	for _, tc := range []struct {
		op   openAPIOperation
		want string
	}{
		{openAPIOperation{Tags: []string{"Users"}}, stageGA},
		{openAPIOperation{Tags: []string{"Groups", "Policy Guards (EAP)"}}, stageEAP},
		{openAPIOperation{Tags: []string{"OPAL Data ( EAP )"}}, stageEAP},
		{openAPIOperation{Tags: []string{"EAPs"}}, stageGA},
		{
			openAPIOperation{Tags: []string{"Access Requests (EAP)"}, Deprecated: true},
			stageDeprecated,
		},
	} {
		if got := stageOf(tc.op); got != tc.want {
			t.Errorf("stageOf(%+v) = %q, want %q", tc.op, got, tc.want)
		}
	}
}

func TestCell(t *testing.T) {
	if got := cell("a | b\nc"); got != `a \| b c` {
		t.Errorf("cell escaped %q", got)
	}
}

// coveredRequests returns a wire request line for each covered row of the coverage.yaml in
// specs: the row's method, or the first that an ANY row takes, its path as the template, and
// that path with the parameter's name in each parameter.
func coveredRequests(t *testing.T, specs string) []string {
	t.Helper()
	cov, err := readCoverage(filepath.Join(specs, coverageFile))
	if err != nil {
		t.Fatal(err)
	}
	inv, err := readInventory(specs, "")
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	names := strings.NewReplacer("{", "", "}", "")
	for _, r := range append(slices.Clone(cov.ControlPlane), cov.PDP...) {
		if r.Status != statusCovered {
			continue
		}
		target, listed := targetAPI, inv.controlPlane
		if r.section == sectionPDP {
			target, listed = targetPDP, inv.pdp
		}
		i := slices.IndexFunc(routeMethods, func(m string) bool {
			return r.matchesMethod(m, listed[r.Route])
		})
		if i < 0 {
			t.Fatalf("%s takes none of the methods %v", r.name(), routeMethods)
		}
		lines = append(lines, wireLine(target, routeMethods[i], r.path, names.Replace(r.path)))
	}
	return lines
}

// TestCommittedCoverage checks tools/specs/coverage.yaml against the committed specs, with a
// record that holds a request for each covered row, as the wire tests of its methods send. Its
// counts are the sentinel of the classification.
func TestCommittedCoverage(t *testing.T) {
	f := newFixture(t)
	f.write(f.opMap, `{"methods": {}}`)
	specs := filepath.Join("..", "..", "specs")
	code, out := runApicoverage(t, "-specs", specs, "-map", f.opMap,
		f.record("r.jsonl", coveredRequests(t, specs)...))
	if code != exitPassed {
		t.Fatalf("apicoverage exited %d on tools/specs, want 0:\n%s", code, out)
	}
	for _, want := range []string{
		"control-plane: 265 rows: 190 covered, 0 planned, 75 excluded, 0 deferred\n",
		"  GA 215: 154 covered, 0 planned, 61 excluded, 0 deferred, 0 undecided\n",
		"  EAP 41: 35 covered, 0 planned, 6 excluded, 0 deferred, 0 undecided\n",
		"  deprecated 8: 0 covered, 0 planned, 8 excluded, 0 deferred, 0 undecided\n",
		"  SDK-only 1: 1 covered, 0 planned, 0 excluded, 0 deferred\n",
		"pdp: 47 rows: 26 covered, 0 planned, 21 excluded, 0 deferred\n",
		"  GA 45: 25 covered, 0 planned, 20 excluded, 0 deferred, 0 undecided\n",
		"  deprecated 1: 0 covered, 0 planned, 1 excluded, 0 deferred, 0 undecided\n",
		"  SDK-only 1: 1 covered, 0 planned, 0 excluded, 0 deferred\n",
		"PASS: 216 of 312 rows covered",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("apicoverage printed\n%s\nwant %q", out, want)
		}
	}
}

// TestRepositoryRecordFormat reads the golden record of internal/testhook, the writer of the
// records, which is outside this module.
func TestRepositoryRecordFormat(t *testing.T) {
	file := filepath.Join("..", "..", "..", "internal", "testhook", "testdata", "record.jsonl")
	rec, err := readRecord(file, []string{modeWire, modeDryRun, modeLive, modeLocal})
	if err != nil {
		t.Fatal(err)
	}
	var modes []string
	for _, r := range rec.requests {
		modes = append(modes, r.mode)
	}
	if !slices.Equal(modes, []string{modeWire, modeDryRun, modeLive, modeLocal}) ||
		rec.tests != 4 {
		t.Errorf("the golden record holds requests of the modes %q and %d tests, want one of "+
			"each mode and 4 tests", modes, rec.tests)
	}
}

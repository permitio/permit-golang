package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixture is a copy of the fixtures in testdata, in a temporary directory, which a test may
// change.
type fixture struct {
	t     *testing.T
	dir   string
	specs string
	opMap string
	wire  string
}

// newFixture copies testdata/specs, testdata/operation-map.json and testdata/wire.jsonl.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{
		t: t, dir: dir, specs: filepath.Join(dir, "specs"),
		opMap: filepath.Join(dir, "operation-map.json"), wire: filepath.Join(dir, "wire.jsonl"),
	}
	if err := os.CopyFS(f.specs, os.DirFS(filepath.Join("testdata", "specs"))); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"operation-map.json", "wire.jsonl"} {
		f.write(filepath.Join(dir, name), readFile(t, filepath.Join("testdata", name)))
	}
	return f
}

// readFile returns the content of a file.
func readFile(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// write writes a file of the fixture.
func (f *fixture) write(file, content string) {
	f.t.Helper()
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// edit replaces the one occurrence of old in a file of the specs directory with replacement.
func (f *fixture) edit(name, old, replacement string) {
	f.t.Helper()
	file := filepath.Join(f.specs, name)
	data := readFile(f.t, file)
	if n := strings.Count(data, old); n != 1 {
		f.t.Fatalf("%s holds %q %d times, want once", name, old, n)
	}
	f.write(file, strings.Replace(data, old, replacement, 1))
}

// record writes a record of the requests and returns its path: the header, the request lines
// and a trailer of a run that passed.
func (f *fixture) record(name string, requests ...string) string {
	f.t.Helper()
	lines := append([]string{`{"type":"header","format":1}`}, requests...)
	lines = append(lines, `{"type":"session","exit_status":0,"tests":1}`)
	return f.raw(name, strings.Join(lines, "\n")+"\n")
}

// raw writes a record of exactly content and returns its path.
func (f *fixture) raw(name, content string) string {
	f.t.Helper()
	file := filepath.Join(f.dir, name)
	f.write(file, content)
	return file
}

// run runs apicoverage on the fixture with the arguments, which follow -specs and -map, and
// returns its exit code and output.
func (f *fixture) run(args ...string) (int, string) {
	f.t.Helper()
	return runApicoverage(f.t, append([]string{"-specs", f.specs, "-map", f.opMap}, args...)...)
}

// args splits a command line into its arguments, and replaces DIR with the fixture's directory
// and WIRE with its wire record.
func (f *fixture) args(line string) []string {
	args := strings.Fields(line)
	for i, arg := range args {
		args[i] = strings.NewReplacer("DIR", f.dir, "WIRE", f.wire).Replace(arg)
	}
	return args
}

// wantDidNotRun runs apicoverage on the fixture with the arguments, and checks that it did not
// run for the reason want.
func (f *fixture) wantDidNotRun(want string, args ...string) {
	f.t.Helper()
	code, out := f.run(args...)
	if code != exitDidNotRun {
		f.t.Errorf("apicoverage exited %d, want 2", code)
	}
	wantOutput(f.t, out, "DID NOT RUN: ", want)
}

// wantOutput checks that the output holds each wanted text.
func wantOutput(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, text := range want {
		if !strings.Contains(out, text) {
			t.Errorf("apicoverage printed\n%s\nwant %q", out, text)
		}
	}
}

// runApicoverage runs apicoverage with the arguments and returns its exit code and output.
func runApicoverage(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr)
	return code, stdout.String() + stderr.String()
}

// wireLine is a wire request line of a record.
func wireLine(target, method, template, path string) string {
	return `{"type":"request","mode":"wire","target":"` + target + `","method":"` + method +
		`","template":"` + template + `","path":"` + path + `","status":200,"test":"TestX"}`
}

// withMode returns a wire request line with another mode.
func withMode(line, mode string) string {
	return strings.Replace(line, `"wire"`, `"`+mode+`"`, 1)
}

// fixtureMethods are the methods of the fixture's operation map, for maps that add to it.
const fixtureMethods = `"Client.Check": ["is_allowed_allowed_post"], ` +
	`"UsersService.Get": ["get_user"]`

// loginAsRow is the SDK-only row of control-plane in the fixture of coverage.yaml.
const loginAsRow = "  - op: elements_login_as\n    route: \"POST /v2/auth/elements_login_as\"\n" +
	"    stage: GA\n    status: planned\n" +
	"    sdk_only: \"The login-as route is not in the spec.\"\n"

// The wire requests of testdata/wire.jsonl, for records that change it.
var (
	getUser = wireLine("api", "GET", "/v2/facts/{proj_id}/{env_id}/users/{user_id}",
		"/v2/facts/p/e/users/u")
	checkAllowed = wireLine("pdp", "POST", "/allowed", "/allowed")
)

func TestRunPasses(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	code, out := f.run(f.wire)
	if code != exitPassed {
		t.Fatalf("apicoverage exited %d, want 0:\n%s", code, out)
	}
	want := "apicoverage: coverage.yaml and the specs in " + f.specs + "\n" +
		"records: 1 record file, 2 tests, 2 requests: 2 wire, 0 dryrun, 0 live\n" +
		"control-plane: 11 rows: 1 covered, 5 planned, 4 excluded, 1 deferred\n" +
		"  GA 8: 1 covered, 4 planned, 2 excluded, 1 deferred, 0 undecided\n" +
		"  EAP 1: 0 covered, 0 planned, 1 excluded, 0 deferred, 0 undecided\n" +
		"  deprecated 1: 0 covered, 0 planned, 1 excluded, 0 deferred, 0 undecided\n" +
		"  SDK-only 1: 0 covered, 1 planned, 0 excluded, 0 deferred\n" +
		"pdp: 7 rows: 1 covered, 2 planned, 3 excluded, 1 deferred\n" +
		"  GA 5: 1 covered, 1 planned, 2 excluded, 1 deferred, 0 undecided\n" +
		"  deprecated 1: 0 covered, 0 planned, 1 excluded, 0 deferred, 0 undecided\n" +
		"  SDK-only 1: 0 covered, 1 planned, 0 excluded, 0 deferred\n" +
		"e2e of the 2 covered rows: 0 cloud, 0 local, 0 local-only, 0 advisory, 0 dry run, " +
		"2 none; dry run: the records hold no live request, and a request of a scenario run " +
		"offline is no end-to-end evidence\n" +
		"covered: control-plane GET /v2/facts/{proj_id}/{env_id}/users/{user_id} (get_user): " +
		"UsersService.Get; 1 request; e2e none\n" +
		"covered: pdp POST /allowed (is_allowed_allowed_post): Client.Check; 1 request; e2e " +
		"none\n" +
		"PASS: 2 of 18 rows covered, every GA operation decided, and the records agree with " +
		"coverage.yaml\n"
	if out != want {
		t.Errorf("apicoverage printed\n%s\nwant\n%s", out, want)
	}
}

// TestRunFails checks one change to the fixtures per rule that fails the check, each with the
// problem it reports.
func TestRunFails(t *testing.T) {
	t.Parallel()
	const (
		cp    = "control-plane.json"
		scope = "control-plane GET /v2/api-key/scope: "
	)
	getScope := wireLine("api", "GET", "/v2/api-key/scope", "/v2/api-key/scope")
	for _, tc := range []struct {
		name string
		// old, in a file of the specs directory, becomes repl. methods are more methods of the
		// operation map, with what follows them. requests are the record instead of wire.jsonl,
		// and local the request of the local record.
		file, old, repl string
		methods         string
		requests        []string
		local           string
		want            string
	}{
		{
			name: "an undecided GA operation", file: cp, old: `"paths": {`,
			repl: `"paths": {"/v2/tenants": {"get": {"operationId": "list_tenants"}},`,
			want: "control-plane GET /v2/tenants (list_tenants): a GA operation without a row " +
				"in coverage.yaml; add a row that decides it",
		},
		{
			name: "an undecided GA route that only the extras list",
			file: pdpExtraFile, old: `"routes": [`,
			repl: `"routes": [{"methods": ["GET"], "path": "/healthy"},`,
			want: "pdp GET /healthy (no operationId): a GA operation without a row",
		},
		{
			name:     "a planned operation that a record reaches",
			requests: []string{getUser, checkAllowed, getScope},
			want: scope + "stale: it is planned, but the records hold 1 request to it; mark it " +
				"covered",
		},
		{
			name:    "a planned operation that a wire case sends",
			methods: `, "Client.Scope": ["get_api_key_scope"]}`,
			want: scope + "stale: it is planned, but the wire cases of Client.Scope send it; " +
				"mark it covered",
		},
		{
			name: "a planned operation that only the local stack reaches", local: getScope,
			want: scope + "stale: it is planned, but the records hold 1 request to it",
		},
		{
			name:     "an excluded operation that a record reaches",
			requests: []string{getUser, checkAllowed, wireLine("api", "GET", "", "/v2/members")},
			want: "control-plane GET /v2/members: it is excluded, but the records hold 1 " +
				"request to it; decide it again",
		},
		{
			name:    "a deferred operation that a wire case sends",
			methods: `, "PDPsService.List": ["list_pdp_configs"]}`,
			want:    "configs: it is deferred, but the wire cases of PDPsService.List send it",
		},
		{
			name:     "a covered operation without a request",
			requests: []string{checkAllowed, checkAllowed},
			want: "control-plane GET /v2/facts/{proj_id}/{env_id}/users/{user_id}: untested: " +
				"it is covered, but the records hold no request to it",
		},
		{
			name:     "a covered operation that only the local stack reaches",
			requests: []string{checkAllowed, checkAllowed}, local: getUser,
			want: "untested: it is covered, but the records hold no request to it",
		},
		{
			name: "an unused sdk_only entry",
			file: coverageFile, old: "    status: planned\n    sdk_only: \"The login-as",
			repl:     "    status: covered\n    sdk_only: \"The login-as",
			requests: []string{getUser, checkAllowed, checkAllowed},
			want: "control-plane POST /v2/auth/elements_login_as: an unused sdk_only entry: it " +
				"is covered, but the records hold no request to it",
		},
		{
			name: "an excluded operation gone from the spec",
			file: cp, old: `"/v2/members"`, repl: `"/v2/member"`,
			want: "control-plane GET /v2/members: the specs no longer list the route; remove " +
				"the row",
		},
		{
			name: "a stage change in coverage.yaml",
			file: coverageFile, old: `scope", stage: GA`, repl: `scope", stage: EAP`,
			want: scope + "stage change: the spec marks it GA, and coverage.yaml says EAP",
		},
		{
			name: "a stage change in the spec",
			file: cp, old: `"operationId": "list_direct_group",`,
			repl: `"deprecated": true, "operationId": "list_direct_group",`,
			want: "groups/direct: stage change: the spec marks it deprecated, and coverage.yaml " +
				"says GA",
		},
		{
			name: "sdk_only on a route that a spec lists",
			file: coverageFile, old: `/groups/direct", stage: GA, status: planned}`,
			repl: `/groups/direct", stage: GA, status: planned, sdk_only: "x"}`,
			want: "groups/direct: the spec lists the route now; remove sdk_only",
		},
		{
			name: "a planned route that no spec lists, without sdk_only",
			file: coverageFile, old: "    sdk_only: \"The catch-all of the facts routes.\"\n",
			want: "pdp ANY /facts/{full_path}: no spec lists the route, so a planned row needs " +
				"sdk_only",
		},
		{
			name: "an op that is not the spec's operationId",
			file: coverageFile, old: "op: list_direct_group,", repl: "op: list_direct_groups,",
			want: `groups/direct: the spec's operationId for the route is list_direct_group, ` +
				`not "list_direct_groups"; fix op`,
		},
		{
			name: "a planned row without an op",
			file: coverageFile, old: "  - op: elements_login_as\n    route:", repl: "  - route:",
			want: "elements_login_as: a planned row needs an op",
		},
		{
			name: "an SDK-only op that is the spec's operationId of another route",
			file: cp, old: `"list_direct_group"`, repl: `"elements_login_as"`,
			want: "elements_login_as: its op elements_login_as is the operationId of another " +
				"route of the spec",
		},
		{
			name: "a reason outside the vocabulary",
			file: coverageFile, old: "reason: account-admin}", repl: "reason: org-admin}",
			want: `control-plane GET /v2/members: the reason "org-admin" is not a key of ` +
				"reasons; use one of account-admin, dashboard-only, deprecated, eap, operator",
		},
		{
			name: "a reason that no row gives",
			file: coverageFile, old: "reasons:\n", repl: "reasons:\n  spare: \"Not used.\"\n",
			want: "reasons: no excluded row gives spare; remove it",
		},
		{
			name:    "an operation of the map without a row",
			methods: `, "UsersService.Detail": ["get_user_detail"]}`,
			want: "testdata/operation-map.json: the wire cases of UsersService.Detail send the " +
				"op get_user_detail, which no row of coverage.yaml has",
		},
		{
			name: "a route through the PDP container without a row",
			methods: `}, "facts_via_pdp": {"UsersService.Get": ` +
				`["OPTIONS /facts/users/{user_id}"]}`,
			want: "testdata/operation-map.json: the wire cases of UsersService.Get send " +
				"OPTIONS /facts/users/{user_id} to the PDP container, which no row of pdp in " +
				"coverage.yaml takes",
		},
		{
			name: "a template of another row",
			requests: []string{getUser, checkAllowed, wireLine("api", "GET",
				"/v2/schema/{p}/{e}/groups/{key}", "/v2/schema/p/e/groups/direct")},
			want: "r.jsonl:4: the template /v2/schema/{p}/{e}/groups/{key} of GET " +
				"/v2/schema/p/e/groups/direct is the route of control-plane GET " +
				"/v2/schema/{proj_id}/{env_id}/groups/{group_instance_key}, but the path " +
				"reaches control-plane GET /v2/schema/{proj_id}/{env_id}/groups/direct",
		},
		{
			name:     "a template of no row",
			requests: []string{getUser, wireLine("pdp", "POST", "/{x}", "/allowed")},
			want: "r.jsonl:3: the template /{x} of POST /allowed is the route of no row, but the " +
				"path reaches pdp POST /allowed",
		},
		{
			name: "an SDK-only parameter that the spec lists now",
			file: cp, old: `"name": "search"`, repl: `"name": "attr_color"`,
			want: "sdk_only_params: the spec lists attr_color for list_roles now; remove the " +
				"entry",
		},
		{
			name: "an SDK-only parameter that the spec lists by name",
			file: coverageFile, old: `param: "attr_*"`, repl: `param: "search"`,
			want: "sdk_only_params: the spec lists search for list_roles now",
		},
		{
			name: "an SDK-only parameter of an operation the SDK does not send",
			file: coverageFile, old: "  - op: list_roles\n", repl: "  - op: get_group\n",
			want: "sdk_only_params: get_group is excluded, so the SDK sends it no parameter; " +
				"remove attr_*",
		},
		{
			name: "an SDK-only parameter of no row",
			file: coverageFile, old: "  - op: list_roles\n", repl: "  - op: list_widgets\n",
			want: "sdk_only_params: list_widgets names no row of coverage.yaml",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			if tc.file != "" {
				f.edit(tc.file, tc.old, tc.repl)
			}
			if tc.methods != "" {
				f.write(f.opMap, `{"methods": {`+fixtureMethods+tc.methods+"}")
			}
			args := []string{f.wire}
			if tc.requests != nil {
				args = []string{f.record("r.jsonl", tc.requests...)}
			}
			if tc.local != "" {
				local := f.record("local.jsonl", withMode(tc.local, modeLocal))
				args = append([]string{"-local", local}, args...)
			}
			code, out := f.run(args...)
			if code != exitFailed || !strings.Contains(out, "\nFAIL: ") {
				t.Errorf("apicoverage exited %d, want 1 and the verdict FAIL", code)
			}
			wantOutput(t, out, "\nproblem: ", tc.want)
		})
	}
}

// TestRunReportsARequestOnce checks that a request that tests send many times is one problem,
// which names the first line that holds it.
func TestRunReportsARequestOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	unknown := wireLine("api", "GET", "", "/v2/unknown")
	testRoute := wireLine("api", "GET", "", "/__test/x")
	misfit := wireLine("api", "GET", "/v2/facts/{proj_id}/{env_id}/users",
		"/v2/facts/p/e/users/u")
	record := f.record("r.jsonl", getUser, checkAllowed, unknown, unknown, testRoute, testRoute,
		misfit, misfit)
	code, out := f.run(record)
	if code != exitFailed {
		t.Errorf("apicoverage exited %d, want 1", code)
	}
	wantOutput(t, out,
		"problem: "+record+":4: an SDK-only request that no row explains: GET /v2/unknown to "+
			"the api (TestX); add a row with sdk_only",
		"problem: "+record+":6: a request to the test-only route GET /__test/x; the record "+
			"must leave out test routes",
		"problem: "+record+":8: the template /v2/facts/{proj_id}/{env_id}/users does not fit "+
			"the path GET /v2/facts/p/e/users/u",
		"FAIL: 3 problems with coverage.yaml, the specs and the records\n",
	)
}

// TestRunLinksTheRoutesOfThePDPContainer checks that the routes under /facts that facts_via_pdp
// of the operation map gives a method link the method to the rows of pdp that they reach: a route
// that the container's spec lists to its own row, and every other route to the catch-all, which
// names a method once however many of its routes reach it. The control plane's row of a method
// keeps the methods of its operation alone.
func TestRunLinksTheRoutesOfThePDPContainer(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.edit(coverageFile, `route: "POST /facts/users", stage: GA, status: planned}`,
		`route: "POST /facts/users", stage: GA, status: covered}`)
	f.edit(coverageFile, "route: \"ANY /facts/{full_path}\"\n    stage: GA\n    status: planned",
		"route: \"ANY /facts/{full_path}\"\n    stage: GA\n    status: covered")
	f.write(f.opMap, `{"methods": {`+fixtureMethods+`}, "facts_via_pdp": {`+
		`"UsersService.Create": ["POST /facts/users"], `+
		`"UsersService.Get": ["GET /facts/users/{user_id}", "GET /facts/users/{user_id}/roles"], `+
		`"UsersService.Delete": ["DELETE /facts/users/{user_id}"]}}`)
	code, out := f.run(f.record("r.jsonl", getUser, checkAllowed,
		wireLine("pdp", "POST", "/facts/users", "/facts/users"),
		wireLine("pdp", "GET", "/facts/users/{user_id}", "/facts/users/u")))
	if code != exitPassed {
		t.Errorf("apicoverage exited %d, want 0", code)
	}
	wantOutput(t, out,
		"covered: control-plane GET /v2/facts/{proj_id}/{env_id}/users/{user_id} (get_user): "+
			"UsersService.Get; 1 request; e2e none\n",
		"covered: pdp POST /facts/users (create_user_facts_users_post): UsersService.Create; "+
			"1 request; e2e none\n",
		"covered: pdp ANY /facts/{full_path} (forward_remaining_requests): UsersService.Delete, "+
			"UsersService.Get; 1 request; e2e none\n",
	)
}

// TestRunCounts checks the counts of what the fixture has none of: a row that counts at the
// stage of its stage_override, operations without a row that are not GA, which pass, and a
// section without SDK-only rows, which has no line for them.
func TestRunCounts(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.edit(coverageFile, "    stage_override:\n      stage: GA\n",
		"    stage_override:\n      stage: EAP\n")
	f.edit("control-plane.json", `"paths": {`, `"paths": {"/v2/guards": {"get": {"operationId": `+
		`"list_guards", "tags": ["Guards (EAP)"]}}, "/v2/old": {"get": {"deprecated": true, `+
		`"operationId": "old"}},`)
	f.edit(coverageFile, loginAsRow, "")
	code, out := f.run(f.wire)
	if code != exitPassed {
		t.Errorf("apicoverage exited %d, want 0", code)
	}
	wantOutput(t, out, "control-plane: 10 rows: 1 covered, 4 planned, 4 excluded, 1 deferred\n"+
		"  GA 7: 1 covered, 3 planned, 2 excluded, 1 deferred, 0 undecided\n"+
		"  EAP 2: 0 covered, 1 planned, 1 excluded, 0 deferred, 1 undecided\n"+
		"  deprecated 1: 0 covered, 0 planned, 1 excluded, 0 deferred, 1 undecided\n"+
		"pdp: 7 rows")
}

// TestRunIgnoresTheNamesInATemplate checks that a template whose parameters have other names
// than the spec's, or that a test wrote with literal segments, passes.
func TestRunIgnoresTheNamesInATemplate(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	code, out := f.run(f.record("r.jsonl", checkAllowed,
		wireLine("api", "GET", "/v2/facts/{p}/{e}/users/{id}", "/v2/facts/p/e/users/u"),
		wireLine("api", "GET", "/v2/facts/p/e/users/u", "/v2/facts/p/e/users/u")))
	if code != exitPassed {
		t.Errorf("apicoverage exited %d, want 0:\n%s", code, out)
	}
}

// TestE2EStates checks what proves a covered row end to end. A request of a scenario run offline
// does not.
func TestE2EStates(t *testing.T) {
	t.Parallel()
	dryRun := withMode(getUser, modeDryRun)
	for _, tc := range []struct {
		name string
		// flags are more flags, whose files are in DIR.
		flags    string
		requests []string
		want     []string
	}{
		{
			name: "a dry run", requests: []string{getUser, checkAllowed, dryRun},
			want: []string{
				"e2e of the 2 covered rows: 0 cloud, 0 local, 0 local-only, 0 advisory, 1 dry " +
					"run, 1 none; dry run: the records hold no live request",
				"(get_user): UsersService.Get; 2 requests; e2e dry run\n",
			},
		},
		{
			name:     "a live request",
			requests: []string{getUser, checkAllowed, dryRun, withMode(getUser, modeLive)},
			want: []string{
				"records: 1 record file, 1 test, 4 requests: 2 wire, 1 dryrun, 1 live\n",
				"e2e of the 2 covered rows: 1 cloud, 0 local, 0 local-only, 0 advisory, 0 dry " +
					"run, 1 none\n",
				"(get_user): UsersService.Get; 3 requests; e2e cloud\n",
			},
		},
		{
			name:     "the local stack and the advisory list",
			flags:    "-local DIR/local.jsonl -advisory DIR/advisory.txt",
			requests: []string{getUser, checkAllowed},
			want: []string{
				"e2e of the 2 covered rows: 0 cloud, 1 local, 0 local-only, 1 advisory, 0 dry " +
					"run, 0 none;",
				"(get_user): UsersService.Get; 1 request; e2e local\n",
				"(is_allowed_allowed_post): Client.Check; 1 request; e2e advisory\n",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.record("local.jsonl", withMode(getUser, modeLocal))
			f.raw("advisory.txt", "# Advisory scenarios.\n\nClient.Check needs a PDP image\n")
			args := append(f.args(tc.flags), f.record("r.jsonl", tc.requests...))
			code, out := f.run(args...)
			if code != exitPassed {
				t.Errorf("apicoverage exited %d, want 0", code)
			}
			wantOutput(t, out, tc.want...)
		})
	}
}

func TestRunLive(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	live := filepath.Join(f.dir, "live")
	if err := os.Mkdir(live, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{controlPlaneFile, pdpCloudFile} {
		f.write(filepath.Join(live, name), readFile(t, filepath.Join(f.specs, name)))
	}
	code, out := f.run("-live", live, f.wire)
	if code != exitPassed {
		t.Errorf("apicoverage exited %d, want 0", code)
	}
	wantOutput(t, out, "apicoverage: coverage.yaml and the specs in "+f.specs+
		", with the live control-plane and cloud PDP specs in "+live+"\n")

	cloud := filepath.Join(live, pdpCloudFile)
	f.write(cloud, `{"paths": {"/allowed/bulk": {"post": {"operationId": "bulk_allowed"}}}}`)
	code, out = f.run("-live", live, f.wire)
	if code != exitFailed {
		t.Errorf("apicoverage exited %d, want 1 for the live spec's new operation", code)
	}
	wantOutput(t, out, "problem: pdp POST /allowed/bulk (bulk_allowed): a GA operation without "+
		"a row")

	if err := os.Remove(cloud); err != nil {
		t.Fatal(err)
	}
	code, out = f.run("-live", live, f.wire)
	if code != exitDidNotRun {
		t.Errorf("apicoverage exited %d, want 2 without the live cloud spec", code)
	}
	wantOutput(t, out, "DID NOT RUN: open "+cloud)
}

func TestRunWritesTheSummary(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	summary := f.raw("summary.md", "earlier steps\n")
	code, out := f.run("-summary", summary, f.record("r.jsonl", getUser, checkAllowed,
		wireLine("api", "GET", "/v2/api-key/scope", "/v2/api-key/scope")))
	if code != exitFailed {
		t.Fatalf("apicoverage exited %d, want 1:\n%s", code, out)
	}
	want := "earlier steps\n### API coverage\n\n" +
		"**FAIL**: 1 problem with coverage.yaml, the specs and the records\n\n" +
		"coverage.yaml and the specs in " + f.specs + ". Records: 1 record file, 1 test, 3 " +
		"requests: 3 wire, 0 dryrun, 0 live.\n\n" +
		"| Section | Stage | Rows | Covered | Planned | Excluded | Deferred | Undecided |\n" +
		"| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |\n" +
		"| control-plane | GA | 8 | 1 | 4 | 2 | 1 | 0 |\n" +
		"| control-plane | EAP | 1 | 0 | 0 | 1 | 0 | 0 |\n" +
		"| control-plane | deprecated | 1 | 0 | 0 | 1 | 0 | 0 |\n" +
		"| control-plane | SDK-only | 1 | 0 | 1 | 0 | 0 |  |\n" +
		"| pdp | GA | 5 | 1 | 1 | 2 | 1 | 0 |\n" +
		"| pdp | deprecated | 1 | 0 | 0 | 1 | 0 | 0 |\n" +
		"| pdp | SDK-only | 1 | 0 | 1 | 0 | 0 |  |\n\n" +
		"e2e of the 2 covered rows: 0 cloud, 0 local, 0 local-only, 0 advisory, 0 dry run, " +
		"2 none; dry run: the records hold no live request, and a request of a scenario run " +
		"offline is no end-to-end evidence.\n\n" +
		"| Route | Op | Methods | Requests | e2e (dry run) |\n" +
		"| --- | --- | --- | ---: | --- |\n" +
		"| control-plane `GET /v2/facts/{proj_id}/{env_id}/users/{user_id}` | `get_user` | " +
		"UsersService.Get | 1 | none |\n" +
		"| pdp `POST /allowed` | `is_allowed_allowed_post` | Client.Check | 1 | none |\n\n" +
		"#### Problems\n\n" +
		"- control-plane GET /v2/api-key/scope: stale: it is planned, but the records hold 1 " +
		"request to it; mark it covered\n\n"
	if got := readFile(t, summary); got != want {
		t.Errorf("the summary is\n%s\nwant\n%s", got, want)
	}
}

func TestRunWritesTheSummaryOfARunThatPassed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.edit(coverageFile, `/users/{user_id}", stage: GA, status: covered}`,
		`/users/{user_id}", stage: GA, status: planned}`)
	f.edit(coverageFile, `route: "POST /allowed", stage: GA, status: covered}`,
		`route: "POST /allowed", stage: GA, status: planned}`)
	f.write(f.opMap, `{"methods": {}}`)
	summary := filepath.Join(f.dir, "summary.md")
	code, out := f.run("-summary", summary, f.record("r.jsonl"))
	if code != exitPassed {
		t.Fatalf("apicoverage exited %d, want 0:\n%s", code, out)
	}
	got := readFile(t, summary)
	for _, want := range []string{
		"**PASS**: 0 of 18 rows covered, every GA operation decided",
		"\nNo row is covered yet.\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the summary is\n%s\nwant %q", got, want)
		}
	}
	if strings.Contains(got, "Problems") {
		t.Errorf("the summary of a run that passed lists problems:\n%s", got)
	}
}

// TestRunDidNotRun checks the command lines that stop the check.
func TestRunDidNotRun(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, args, want string }{
		{"no record", "", "no request record given"},
		{"a bad flag", "-x WIRE", "flag provided but not defined: -x"},
		{"a flag after a record", "WIRE -summary x", "the flag -summary comes after a record"},
		{"an empty -specs", "-specs= WIRE", "-specs is empty"},
		{"an empty -map", "-map= WIRE", "-map is empty"},
		{"a missing record", "DIR/none", "DIR/none: no such file"},
		{"a missing operation map", "-map DIR/none WIRE", "DIR/none: no such file"},
		{"a missing advisory list", "-advisory DIR/none WIRE", "DIR/none: no such file"},
		{"a missing local-only list", "-local-only DIR/none WIRE", "DIR/none: no such file"},
		{
			"a wire request in the local record", "-local=WIRE WIRE",
			`wire.jsonl:2: the mode "wire" is not one of [local] here`,
		},
		{
			"a summary that cannot be written", "-summary DIR WIRE",
			"writing the summary: open DIR",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.wantDidNotRun(strings.ReplaceAll(tc.want, "DIR", f.dir), f.args(tc.args)...)
		})
	}
}

// TestRunRejectsARecord checks that a record that is not complete, or not of the format that
// internal/testhook writes, stops the check.
func TestRunRejectsARecord(t *testing.T) {
	t.Parallel()
	const (
		header  = `{"type":"header","format":1}`
		session = `{"type":"session","exit_status":0,"tests":1}`
	)
	// changed returns getUser with old replaced, and path a request of the path.
	changed := func(old, repl string) string { return strings.Replace(getUser, old, repl, 1) }
	path := func(path string) string { return wireLine("api", "GET", "", path) }
	for _, tc := range []struct {
		name  string
		lines []string
		want  string
	}{
		{"an empty record", nil, "r.jsonl is empty"},
		{
			"no trailer",
			[]string{header, getUser},
			"r.jsonl has no session trailer: the run that wrote it did not finish",
		},
		{
			"tests that failed",
			[]string{header, getUser, `{"type":"session","exit_status":1,"tests":4}`},
			"r.jsonl:3: the tests that wrote the record failed (exit status 1)",
		},
		{
			"no test",
			[]string{header, `{"type":"session","exit_status":0,"tests":0}`},
			"r.jsonl:2: no test took part in the run that wrote the record (tests: 0)",
		},
		{
			"fewer requests than covered rows",
			[]string{header, getUser, session},
			"the records hold 1 request, fewer than the 2 covered rows of coverage.yaml: tests " +
				"did not run",
		},
		{
			"no header",
			[]string{getUser, session},
			"r.jsonl:1: the first line is not the header of a record of format 1",
		},
		{
			"another format",
			[]string{`{"type":"header","format":2}`, session},
			"the first line is not the header",
		},
		{
			"a header with a request's field",
			[]string{`{"type":"header","format":1,"test":"x"}`, session},
			"the first line is not the header",
		},
		{
			"a line after the trailer",
			[]string{header, session, getUser},
			"r.jsonl:3: a line after the session trailer",
		},
		{
			"a trailer with a request's field",
			[]string{header, `{"type":"session","exit_status":0,"tests":1,"test":"x"}`},
			`the session trailer is {"type":"session","exit_status":<code>,"tests":<count>}`,
		},
		{
			"a trailer without a count",
			[]string{header, `{"type":"session","exit_status":0}`},
			"the session trailer is",
		},
		{
			"a line that is not JSON",
			[]string{header, "GET /v2/x", session},
			"r.jsonl:2: not a line of a request record",
		},
		{
			"two values on a line",
			[]string{header, getUser + " " + getUser, session},
			"r.jsonl:2: more than one JSON value",
		},
		{
			"an unknown field",
			[]string{header, changed(`"test"`, `"query":"a=b","test"`)},
			`unknown field "query"`,
		},
		{
			"an unknown line type",
			[]string{header, `{"type":"note"}`, session},
			`the type "note" is not request or session`,
		},
		{
			"a request with a trailer's field",
			[]string{header, changed(`"test"`, `"tests":3,"test"`)},
			"a request line has a field of another line type",
		},
		{
			"a local request",
			[]string{header, withMode(getUser, modeLocal)},
			`the mode "local" is not one of [wire dryrun live] here`,
		},
		{
			"an unknown target",
			[]string{header, changed(`"api"`, `"opa"`)},
			`the target "opa" is not api or pdp`,
		},
		{
			"a lower-case method",
			[]string{header, changed(`"GET"`, `"get"`)},
			`the method "get" is not a request method`,
		},
		{
			"a relative path",
			[]string{header, path("v2/x")},
			`the path "v2/x" does not start with /`,
		},
		{
			"a bad escape",
			[]string{header, path("/v2/%zz")},
			`the path "/v2/%zz" has a bad escape`,
		},
		{
			"a path with a query",
			[]string{header, path("/v2/x?email=a")},
			`r.jsonl:2: the path "/v2/x?email=a" holds a query or a fragment, which a record ` +
				"leaves out",
		},
		{
			"a path with a fragment",
			[]string{header, path("/v2/x#a")},
			`the path "/v2/x#a" holds a query or a fragment`,
		},
		{
			"a status of 600",
			[]string{header, changed("200", "600")},
			"the status must be 0, for no response, or 100 to 599",
		},
		{"a status of 99", []string{header, changed("200", "99")}, "the status must be 0"},
		{"no status", []string{header, changed(`"status":200,`, "")}, "the status must be 0"},
		{
			"no test name",
			[]string{header, changed(`"TestX"`, `""`)},
			"the request names no test",
		},
		{
			"a malformed template",
			[]string{header, wireLine("api", "GET", "/v2/{x", "/v2/x")},
			`the template: the path "/v2/{x" has the segment "{x"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.wantDidNotRun(tc.want, f.raw("r.jsonl", strings.Join(tc.lines, "\n")))
		})
	}
}

// TestRunRejectsTheSpecs checks that a spec that is missing or that apicoverage cannot read
// stops the check.
func TestRunRejectsTheSpecs(t *testing.T) {
	t.Parallel()
	const healthMethods = "\"methods\": [\n        \"GET\"\n      ],"
	for _, tc := range []struct {
		name, file string
		// old becomes repl; repl is the whole file when old is empty, and no file when both are.
		old, repl string
		want      string
	}{
		{"a missing spec", pdpContainerFile, "", "", "pdp-container.json: no such file"},
		{"a missing extras file", pdpExtraFile, "", "", "pdp-container.extra.json: no such file"},
		{"a missing coverage.yaml", coverageFile, "", "", "coverage.yaml: no such file"},
		{"a spec that is not JSON", pdpCloudFile, "", "{", "parsing SPECS/pdp-cloud.json"},
		{
			"a spec without operations", pdpCloudFile,
			"", `{"paths": {"/x": {"parameters": []}}}`, "pdp-cloud.json lists no operation",
		},
		{
			"an operation without an operationId", pdpCloudFile,
			`"operationId": "allowed_handler",`, "",
			"pdp-cloud.json: POST /allowed has no operationId",
		},
		{
			"an operation that is not an object", pdpCloudFile,
			"", `{"paths": {"/x": {"get": 1}}}`, "pdp-cloud.json: GET /x: json: cannot unmarshal",
		},
		{
			"a malformed path in a spec", pdpCloudFile, `"/allowed": {`, `"/allowed/{x": {`,
			`pdp-cloud.json: the path "/allowed/{x" has the segment "{x"`,
		},
		{
			"extras that are not JSON", pdpExtraFile, "", "[",
			"parsing SPECS/pdp-container.extra.json",
		},
		{
			"an extra route without methods", pdpExtraFile, healthMethods, `"methods": [],`,
			"pdp-container.extra.json: /health has no methods",
		},
		{
			"an extra route with an unknown method", pdpExtraFile,
			healthMethods, `"methods": ["FETCH"],`,
			`pdp-container.extra.json: /health has the method "FETCH"`,
		},
		{
			"a malformed extra route", pdpExtraFile, `"path": "/health"`, `"path": "health"`,
			`pdp-container.extra.json: the path "health" does not start with /`,
		},
		{
			"a malformed mount", pdpExtraFile,
			`"prefix": "/v2/facts/{proj_id}/{env_id}"`, `"prefix": "v2"`,
			"pdp-container.extra.json: the mount v2:",
		},
		{
			"a mount onto a parameter", pdpExtraFile,
			`"same_as": "/facts"`, `"same_as": "/{x}"`,
			`the mount /v2/facts/{proj_id}/{env_id} is the same as "/{x}", which is not a path ` +
				"of literal segments",
		},
		{
			"a malformed mount target", pdpExtraFile,
			`"same_as": "/facts"`, `"same_as": "facts"`, `is the same as "facts"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			file := filepath.Join(f.specs, tc.file)
			switch {
			case tc.old != "":
				f.edit(tc.file, tc.old, tc.repl)
			case tc.repl != "":
				f.write(file, tc.repl)
			default:
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
			}
			f.wantDidNotRun(strings.ReplaceAll(tc.want, "SPECS", f.specs), f.wire)
		})
	}
}

// TestRunRejectsAnOperationMap checks that a malformed operation map stops the check.
func TestRunRejectsAnOperationMap(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, opMap, want string }{
		{"no methods", `{}`, "operation-map.json has no methods object"},
		{"an unknown field", `{"methods": {}, "ops": {}}`, `unknown field "ops"`},
		{
			"a route of the API's path", `{"methods": {}, "facts_via_pdp": {"UsersService.Get": ` +
				`["GET /facts/users/{user_id}", "GET /v2/facts/{proj_id}/{env_id}/users"]}}`,
			`operation-map.json: facts_via_pdp: UsersService.Get sends "GET /v2/facts/{proj_id}/` +
				`{env_id}/users", which is not a method, a space and a path under /facts/`,
		},
		{
			"a route of the method ANY",
			`{"methods": {}, "facts_via_pdp": {"UsersService.Get": ["ANY /facts/users"]}}`,
			`UsersService.Get sends "ANY /facts/users", which is not a method`,
		},
		{
			"a route without a method",
			`{"methods": {}, "facts_via_pdp": {"UsersService.Get": ["/facts/users"]}}`,
			`UsersService.Get sends "/facts/users", which is not a method`,
		},
		{
			"a route of /facts/ alone",
			`{"methods": {}, "facts_via_pdp": {"UsersService.Get": ["GET /facts/"]}}`,
			`UsersService.Get sends "GET /facts/", which is not a method`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.write(f.opMap, tc.opMap)
			f.wantDidNotRun(tc.want, f.wire)
		})
	}
}

// TestRunRejectsAListOfMethods checks that a malformed line of the -advisory or the -local-only
// list, which have one format, stops the check.
func TestRunRejectsAListOfMethods(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, flag, list, want string }{
		{
			"a line without a method", "-advisory", "check it\n",
			`list.txt:1: "check it" does not start with a method, such as UsersService.Get`,
		},
		{
			"a line without a reason", "-advisory", "# x\nClient.Check \n",
			"list.txt:2: Client.Check has no reason",
		},
		{
			"a method listed twice", "-local-only", "Client.Check a\nClient.Check b\n",
			"list.txt:2: Client.Check is listed twice",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.wantDidNotRun(tc.want, tc.flag, f.raw("list.txt", tc.list), f.wire)
		})
	}
}

// TestRunRejectsMalformedCoverage checks that a coverage.yaml whose shape is wrong stops the
// check.
func TestRunRejectsMalformedCoverage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, old, replacement, want string }{
		{
			"an unknown field", "{op: get_api_key_scope,", "{op: get_api_key_scope, tier: P1,",
			"field tier not found",
		},
		{
			"no reasons",
			"  account-admin: \"Account administration.\"\n" +
				"  dashboard-only: \"Dashboard setup.\"\n" +
				"  deprecated: \"Deprecated in the spec.\"\n" +
				"  eap: \"In early access.\"\n" +
				"  operator: \"Routes for whoever runs a PDP.\"\n", "",
			"reasons lists no reason for an excluded row",
		},
		{"a reason key in capitals", "  eap: ", "  EAP: ", `reasons: "EAP" needs a key`},
		{
			"a reason without a sentence", `eap: "In early access."`, `eap: " "`,
			`reasons: "eap" needs a key`,
		},
		{
			"a malformed route", `route: "GET /v2/api-key/scope"`, `route: "GET v2/api-key/scope"`,
			`the path "v2/api-key/scope" does not start with /`,
		},
		{
			"an unknown method", `route: "GET /v2/api-key/scope"`,
			`route: "FETCH /v2/api-key/scope"`,
			`"FETCH /v2/api-key/scope" is not a method`,
		},
		{
			"a malformed op", "{op: get_api_key_scope,", "{op: get-api-key-scope,",
			`op "get-api-key-scope" is not an operationId`,
		},
		{
			"an unknown stage", `"GET /v2/api-key/scope", stage: GA`,
			`"GET /v2/api-key/scope", stage: beta`,
			`stage "beta" is not one of GA, EAP, deprecated`,
		},
		{
			"an unknown status", "stage: GA, status: planned}\n  - {op: list_templates",
			"stage: GA, status: todo}\n  - {op: list_templates",
			`status "todo" is not one of covered, planned, excluded, deferred`,
		},
		{
			"an excluded row without a reason", "status: excluded, reason: account-admin}",
			"status: excluded}", "an excluded row needs a reason",
		},
		{
			"an excluded row with a trigger", "status: excluded, reason: account-admin}",
			"status: excluded, reason: account-admin, trigger: x}", "and no trigger",
		},
		{
			"a deferred row without a trigger", "    trigger: \"Decide again when it is.\"\n", "",
			"a deferred row needs a reason and a trigger",
		},
		{
			"a planned row with a reason", "stage: GA, status: planned}\n  - {op: list_templates",
			"stage: GA, status: planned, reason: x}\n  - {op: list_templates",
			"a planned row has no reason or trigger",
		},
		{
			"an excluded row with sdk_only", "status: excluded, reason: account-admin}",
			"status: excluded, reason: account-admin, sdk_only: x}",
			"sdk_only is for a row that the SDK sends, covered or planned, and this one is " +
				"excluded",
		},
		{
			"an empty sdk_only", `sdk_only: "The login-as route is not in the spec."`,
			`sdk_only: " "`, "sdk_only is empty",
		},
		{
			"a stage override without a reason",
			`      reason: "The summary says EAP; the tag is GA."`,
			`      reason: ""`, "stage_override needs a stage and a reason",
		},
		{
			"a stage override of an unknown stage", "    stage_override:\n      stage: GA\n",
			"    stage_override:\n      stage: preview\n", "stage_override needs a stage",
		},
		{
			"two rows of a route", "  - {op: list_direct_group,",
			"  - {op: list_direct_group2, route: \"GET /v2/schema/{proj_id}/{env_id}/groups/" +
				"direct\", stage: GA, status: planned}\n  - {op: list_direct_group,",
			"control-plane GET /v2/schema/{proj_id}/{env_id}/groups/direct has two rows",
		},
		{
			"two rows with an op", "{op: list_direct_group,", "{op: get_api_key_scope,",
			"and control-plane GET /v2/schema/{proj_id}/{env_id}/groups/direct have the same " +
				"op get_api_key_scope",
		},
		{"an empty row", "pdp:\n", "pdp:\n  -\n", "pdp: row 1 is empty"},
		{
			"a malformed SDK-only parameter", `param: "attr_*"`, `param: "attr *"`,
			"sdk_only_params: entry 1 needs an op, a param",
		},
		{
			"an SDK-only parameter without a reason",
			`    reason: "Attribute filters that the spec does not list."`, `    reason: ""`,
			"sdk_only_params: entry 1 needs",
		},
		{
			"an SDK-only parameter listed twice", "sdk_only_params:\n",
			"sdk_only_params:\n  - {op: list_roles, param: \"attr_*\", reason: x}\n",
			"sdk_only_params: list_roles attr_* is listed twice",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.edit(coverageFile, tc.old, tc.replacement)
			f.wantDidNotRun(tc.want, f.wire)
		})
	}
	t.Run("no rows", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write(filepath.Join(f.specs, coverageFile),
			"reasons:\n  eap: x\ncontrol-plane: []\npdp: []\n")
		f.wantDidNotRun("control-plane and pdp must each have rows", f.wire)
	})
}

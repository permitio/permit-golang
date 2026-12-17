package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/permitio/permit-golang/v2/tools/e2e/framework"
)

// sweepEnvs returns environments of the project at start: two leftovers older than 6 hours, one
// younger, one without a creation time, and others whose keys are not a CI scratch environment's.
func sweepEnvs() []fakeEnv {
	return []fakeEnv{
		{ID: "e1", Key: "gosdk-ci-100-1-pinned", CreatedAt: "2026-12-15T06:00:00Z"},
		{
			ID: "e2", Key: "gosdk-ci-100-1-cloud-sdk-environment",
			CreatedAt: "2026-12-16T05:00:00.123456",
		},
		{ID: "e3", Key: "gosdk-ci-101-1-latest", CreatedAt: "2026-12-16T12:00:00+02:00"},
		{ID: "e4", Key: "gosdk-ci-102-1-cloudpdp"},
		{ID: "e5", Key: "python-sdk-ci-100-1-pinned", CreatedAt: "2026-12-01T00:00:00Z"},
		{ID: "e6", Key: "xgosdk-ci-100-1-pinned", CreatedAt: "2026-12-01T00:00:00Z"},
		{ID: "e7", Key: "gosdk-ci-100-1-pinned-", CreatedAt: "2026-12-01T00:00:00Z"},
		{ID: "e8", Key: "production", CreatedAt: "2025-01-01T00:00:00Z"},
		{ID: "e9", Key: "gosdk-ci-100-1-pinned\n", CreatedAt: "2026-12-01T00:00:00Z"},
	}
}

// listRoute is the route of the first page of the listing.
const listRoute = "GET " + envsPath + "?page=1&per_page=100"

// sweepArgs is the command line of the sweep in list mode; deleteSweep adds -delete=true.
var (
	sweepArgs = []string{
		"sweep", "-older-than-hours", "6", "-summary", "{summary}", "-github-output", "{output}",
	}
	deleteSweep = append(slices.Clone(sweepArgs), "-delete=true")
	deletesOn   = map[string]string{"SCRATCH_ENV_SWEEP": "delete"}
)

func TestSweepLists(t *testing.T) {
	fake := newFake(sweepEnvs()...)

	r := runTool(t, fake, nil, sweepArgs...)

	if got := fake.received(t); !slices.Equal(got, []string{scopeRoute, listRoute}) {
		t.Errorf("requests = %q, want the scope and one page", got)
	}
	if r.exit != exitGone || r.output != "mode=list\nfound=2\ndeleted=0\nfailed=0\nexit=0\n" {
		t.Errorf("exit = %d, outputs %q", r.exit, r.output)
	}
	got := commands(t, r.stdout)
	if !slices.Equal(got, []string{"::notice title=Scratch environment sweep::2 leftover " +
		"scratch environments found; the sweep only lists them until an admin sets the " +
		"repository variable SCRATCH_ENV_SWEEP to delete"}) {
		t.Errorf("commands = %q, want the notice", got)
	}
	wantSummary := "### Scratch environment sweep\n\nMode: list. Environments with the key of " +
		"a CI scratch environment, older than 6 hours: 2. Younger: 1. Without a creation time: " +
		"1.\n\n| Key | ID | Created | Age | Result |\n| --- | --- | --- | --- | --- |\n" +
		"| `gosdk-ci-100-1-cloud-sdk-environment` | `e2` | 2026-12-16T05:00:00.123456 | " +
		"7h0m0s | listed |\n" +
		"| `gosdk-ci-100-1-pinned` | `e1` | 2026-12-15T06:00:00Z | 30h0m0s | listed |\n"
	if r.summary != wantSummary {
		t.Errorf("summary = %q, want %q", r.summary, wantSummary)
	}
	if len(fake.keys()) != len(sweepEnvs()) {
		t.Errorf("the project has %q, want every environment kept", fake.keys())
	}
}

// TestSweepFindsNone checks a sweep that picks nothing: it posts no notice, and its summary has
// no table. It also takes the least age, 1 hour.
func TestSweepFindsNone(t *testing.T) {
	fake := newFake(
		fakeEnv{ID: "e3", Key: "gosdk-ci-101-1-latest", CreatedAt: "2026-12-16T11:30:00Z"},
	)

	r := runTool(t, fake, nil, "sweep", "-older-than-hours", "1", "-summary", "{summary}",
		"-github-output", "{output}")

	if r.exit != exitGone || r.output != "mode=list\nfound=0\ndeleted=0\nfailed=0\nexit=0\n" {
		t.Errorf("exit = %d, outputs %q", r.exit, r.output)
	}
	if got := commands(t, r.stdout); len(got) != 0 {
		t.Errorf("commands = %q, want none", got)
	}
	want := "### Scratch environment sweep\n\nMode: list. Environments with the key of a CI " +
		"scratch environment, older than 1 hours: 0. Younger: 1. Without a creation time: 0.\n"
	if r.summary != want {
		t.Errorf("summary = %q, want %q", r.summary, want)
	}
}

func TestSweepDeletes(t *testing.T) {
	fake := newFake(sweepEnvs()...)

	r := runTool(t, fake, deletesOn, deleteSweep...)

	want := []string{scopeRoute, listRoute}
	for _, env := range []fakeEnv{sweepEnvs()[1], sweepEnvs()[0]} {
		want = append(want, "DELETE "+envsPath+"/"+env.ID, "GET "+envsPath+"/"+env.ID,
			"GET "+envsPath+"/"+env.Key)
	}
	if got := fake.received(t); !slices.Equal(got, want) {
		t.Errorf("requests = %q, want %q", got, want)
	}
	var kept []string
	for _, env := range sweepEnvs()[2:] {
		kept = append(kept, env.Key)
	}
	if got := fake.keys(); !slices.Equal(got, kept) {
		t.Errorf("the project has %q, want %q", got, kept)
	}
	if r.exit != exitGone || r.output != "mode=delete\nfound=2\ndeleted=2\nfailed=0\nexit=0\n" ||
		len(commands(t, r.stdout)) != 0 || !strings.Contains(r.summary,
		"| `gosdk-ci-100-1-pinned` | `e1` | 2026-12-15T06:00:00Z | 30h0m0s | deleted |") {
		t.Errorf("exit = %d, outputs %q, summary:\n%s", r.exit, r.output, r.summary)
	}
}

// TestSweepNeedsTheVariable checks that the sweep deletes only when -delete is given and the
// repository variable SCRATCH_ENV_SWEEP is delete, and lists otherwise.
func TestSweepNeedsTheVariable(t *testing.T) {
	for _, tc := range []struct {
		name     string
		variable string
		args     []string
		warning  bool
	}{
		{"-delete without the variable", "", deleteSweep, true},
		{"-delete with Delete", "Delete", deleteSweep, true},
		{"-delete with a space after delete", "delete ", deleteSweep, true},
		{"the variable without -delete", "delete", sweepArgs, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFake(sweepEnvs()...)

			r := runTool(t, fake, map[string]string{"SCRATCH_ENV_SWEEP": tc.variable}, tc.args...)

			if got := fake.received(t); !slices.Equal(got, []string{scopeRoute, listRoute}) {
				t.Errorf("requests = %q, want the scope and the listing only", got)
			}
			if r.exit != exitGone || !strings.HasPrefix(r.output, "mode=list\nfound=2\n") {
				t.Errorf("exit = %d, outputs %q; want list mode", r.exit, r.output)
			}
			warned := slices.ContainsFunc(commands(t, r.stdout), func(c string) bool {
				return strings.HasPrefix(c, "::warning title=Scratch environment sweep::-delete "+
					"was given, but the repository variable SCRATCH_ENV_SWEEP is not delete")
			})
			if warned != tc.warning {
				t.Errorf("warned = %t, want %t:\n%s", warned, tc.warning, r.stdout)
			}
		})
	}
}

func TestSweepLeaks(t *testing.T) {
	fake := newFake(sweepEnvs()...)
	fake.staleKey = 1000

	r := runTool(t, fake, deletesOn, deleteSweep...)

	if r.exit != exitLeft || r.output != "mode=delete\nfound=2\ndeleted=0\nfailed=2\nexit=1\n" {
		t.Errorf("exit = %d, outputs %q", r.exit, r.output)
	}
	why := "GET " + envsPath + "/gosdk-ci-100-1-pinned still finds it after its delete, and " +
		"its time limit ends before another delete"
	got := commands(t, r.stdout)
	if len(got) != 2 || got[1] != "::warning title=Scratch environment leaked::the scratch "+
		"environment gosdk-ci-100-1-pinned may still exist: "+why {
		t.Errorf("commands = %q, want a warning for each", got)
	}
	if !strings.Contains(r.summary, "| `gosdk-ci-100-1-pinned` | `e1` | 2026-12-15T06:00:00Z | "+
		"30h0m0s | may still exist: "+why+" |") {
		t.Errorf("summary:\n%s", r.summary)
	}
}

// TestSweepHidesTheKey checks that the warning and the row in the summary of an environment that
// may still exist, which give the last error, do not show a key that the error quotes from a reply.
func TestSweepHidesTheKey(t *testing.T) {
	fake := newFake(sweepEnvs()...)
	redirect := answer{status: http.StatusFound, location: "%" + fakeKey}
	fake.scripted["DELETE "+envsPath+"/e1"] = slices.Repeat([]answer{redirect}, 20)

	r := runTool(t, fake, deletesOn, deleteSweep...)

	if r.exit != exitLeft || r.output != "mode=delete\nfound=2\ndeleted=1\nfailed=1\nexit=1\n" {
		t.Errorf("exit = %d, outputs %q", r.exit, r.output)
	}
	if got := commands(t, r.stdout); len(got) != 1 || !strings.Contains(got[0], `"%25[key]"`) {
		t.Errorf("commands = %q, want the leak's warning with [key] in the key's place", got)
	}
	if !strings.Contains(r.summary, `"%[key]"`) {
		t.Errorf("summary:\n%s\nwant a row with [key] in the key's place", r.summary)
	}
}

// TestSweepPages checks that the listing reads page after page until a short page, a page with
// no new environment, or the 100th page.
func TestSweepPages(t *testing.T) {
	var many []fakeEnv
	for i := range 250 {
		many = append(many, fakeEnv{
			ID:  fmt.Sprintf("id-%d", i),
			Key: fmt.Sprintf("gosdk-ci-%d-1-pinned", i), CreatedAt: "2026-12-01T00:00:00Z",
		})
	}
	fake := newFake(many...)
	r := runTool(t, fake, nil, sweepArgs...)
	if got := fake.received(t); r.exit != exitGone || len(got) != 4 ||
		!strings.HasPrefix(r.output, "mode=list\nfound=250\n") {
		t.Errorf("exit = %d, outputs %q, requests %q; want 250 found in 3 pages", r.exit, r.output,
			got)
	}

	fake = newFake()
	fake.listPage = func(int) []fakeEnv { return many[:100] }
	r = runTool(t, fake, nil, sweepArgs...)
	if got := fake.received(t); r.exit != exitGone || len(got) != 3 ||
		!strings.HasPrefix(r.output, "mode=list\nfound=100\n") {
		t.Errorf("exit = %d, outputs %q, requests %q; want a stop at the repeated page", r.exit,
			r.output, got)
	}

	fake = newFake()
	fake.listPage = func(page int) []fakeEnv {
		envs := make([]fakeEnv, 100)
		for i := range envs {
			envs[i] = fakeEnv{ID: fmt.Sprintf("p%d-%d", page, i), Key: "other"}
		}
		return envs
	}
	r = runTool(t, fake, nil, sweepArgs...)
	if got := fake.received(t); r.exit != exitDidNotRun || len(got) != 101 ||
		r.output != "mode=list\nexit=2\n" || !strings.Contains(r.stdout,
		"the project has more than 100 pages of 100 environments") {
		t.Errorf("exit = %d, outputs %q, %d requests; want 2 after 100 pages", r.exit, r.output,
			len(got))
	}
}

func TestSweepDidNotRun(t *testing.T) {
	const usage = "usage: scratchenvs sweep -older-than-hours n [-delete] [-summary file] " +
		"[-github-output file]"
	for _, tc := range []struct {
		name string
		args []string
		vars map[string]string
		list []answer
		want string
		// log is what the log says why, when the error does not.
		log string
		// parseFails says that the command line does not parse, so no outputs are written.
		parseFails bool
	}{
		{
			name: "no age", args: []string{"sweep", "-github-output", "{output}"},
			want: usage + ", where n is at least 1",
		},
		{name: "an age under an hour", args: []string{
			"sweep", "-older-than-hours", "0",
			"-github-output", "{output}",
		}, want: usage + ", where n is at least 1"},
		{name: "an argument", args: append(slices.Clone(sweepArgs), "x"), want: usage},
		{name: "a -delete that is not a boolean", args: append(slices.Clone(sweepArgs),
			"-delete="), want: usage, parseFails: true},
		{
			name: "no key", vars: map[string]string{"PERMIT_E2E_PROJECT_KEY": ""},
			want: "PERMIT_E2E_PROJECT_KEY is not set",
		},
		{
			name: "a listing that answers 403", list: []answer{{status: 403, body: injected}},
			want: "the environments of the project could not be listed: " + listRoute +
				" answered 403",
			log: listRoute + " answered 403: ::error::injected ##[error]injected",
		},
		{
			name: "a listing that is not a list", list: []answer{{status: 200, body: "{}"}},
			want: "the environments of the project could not be listed: " + listRoute +
				" did not reply with a list of environments",
		},
		{
			name: "an environment without an ID", list: []answer{{
				status: 200,
				body:   `[{"key": "gosdk-ci-1-1-pinned"}]`,
			}},
			want: "the environments of the project could not be listed: " + listRoute +
				" listed an environment without an ID or a key",
		},
		{
			name: "a listing that stays busy", list: slices.Repeat([]answer{{status: 503}}, 20),
			want: "the environments of the project could not be listed: " + listRoute +
				" answered 503, and its time limit ends before another try",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFake(sweepEnvs()...)
			fake.scripted[listRoute] = tc.list
			args := tc.args
			if args == nil {
				args = sweepArgs
			}

			r := runTool(t, fake, tc.vars, args...)

			got := commands(t, r.stdout)
			if r.exit != exitDidNotRun || len(got) != 1 ||
				!strings.HasPrefix(got[0], "::error title=scratchenvs::"+tc.want) ||
				!strings.Contains(r.stdout, tc.log) {
				t.Errorf("exit = %d, commands %q; want 2, an error with %q and a log with %q:\n%s",
					r.exit, got, tc.want, tc.log, r.stdout)
			}
			wantOutput := "mode=list\nexit=2\n"
			if tc.parseFails || !slices.Contains(args, "{output}") {
				wantOutput = ""
			}
			if r.output != wantOutput {
				t.Errorf("outputs = %q, want %q", r.output, wantOutput)
			}
			if len(fake.keys()) != len(sweepEnvs()) {
				t.Errorf("the project has %q, want every environment kept", fake.keys())
			}
		})
	}
}

// TestSweepWriteFails checks that a sweep whose summary or outputs cannot be written exits 2.
func TestSweepWriteFails(t *testing.T) {
	dir := t.TempDir()
	for _, flag := range []string{"-summary", "-github-output"} {
		fake := newFake(sweepEnvs()...)
		r := runTool(t, fake, nil, "sweep", "-older-than-hours", "6", flag, dir)
		got := commands(t, r.stdout)
		if r.exit != exitDidNotRun || len(got) != 2 || !strings.HasPrefix(got[1],
			"::error title=scratchenvs::the ") {
			t.Errorf("%s naming a directory: exit = %d, commands %q; want 2", flag, r.exit, got)
		}
	}
}

func TestCreatedAt(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  time.Time
		ok    bool
	}{
		{"2026-12-16T05:00:00Z", time.Date(2026, 12, 16, 5, 0, 0, 0, time.UTC), true},
		{"2026-12-16T07:00:00+02:00", time.Date(2026, 12, 16, 5, 0, 0, 0, time.UTC), true},
		{"2026-12-16T05:00:00.5", time.Date(2026, 12, 16, 5, 0, 0, 5e8, time.UTC), true},
		{"2026-12-16T05:00:00", time.Date(2026, 12, 16, 5, 0, 0, 0, time.UTC), true},
		{"", time.Time{}, false},
		{"2026-12-16", time.Time{}, false},
		{"yesterday", time.Time{}, false},
	} {
		got, ok := createdAt(tc.value)
		if !got.Equal(tc.want) || ok != tc.ok {
			t.Errorf("createdAt(%q) = %s, %t; want %s, %t", tc.value, got, ok, tc.want, tc.ok)
		}
	}
}

// TestSweepKey checks the bounds of sweepKey: each part at its widest matches, and one more
// character of width in any part does not, nor does another repository's key.
func TestSweepKey(t *testing.T) {
	number := strings.Repeat("9", 20)
	leg := "a" + strings.Repeat("b", 15)
	name := "c" + strings.Repeat("d", 63)
	for _, key := range []string{
		"gosdk-ci-1-1-pinned",
		"gosdk-ci-1234-2-cloud-sdk-environment",
		"gosdk-ci-1-1-a-0",
		"gosdk-ci-1-1-a1-b-",
		"gosdk-ci-" + number + "-" + number + "-" + leg + "-" + name,
	} {
		if !sweepKey.MatchString(key) {
			t.Errorf("sweepKey does not match %q", key)
		}
	}
	for _, key := range []string{
		"gosdk-ci-9" + number + "-1-pinned",
		"gosdk-ci-1-9" + number + "-pinned",
		"gosdk-ci-1-1-" + leg + "b",
		"gosdk-ci-1-1-pinned-" + name + "d",
		"",
		"gosdk-ci--1-pinned",
		"gosdk-ci-1--pinned",
		"gosdk-ci-a-1-pinned",
		"gosdk-ci-1-1-",
		"gosdk-ci-1-1-1pinned",
		"gosdk-ci-1-1-Pinned",
		"gosdk-ci-1-1-pinned-",
		"gosdk-ci-1-1-pinned--x",
		"gosdk-ci-1-1-pinned-X",
		"gosdk-ci-1-1-pinned-a_b",
		"gosdk-ci-1-1-pinned\n",
		"gosdk-ci-1-1-pinned-x\n",
		" gosdk-ci-1-1-pinned",
		"xgosdk-ci-1-1-pinned",
		"gosdk_ci-1-1-pinned",
		"python-sdk-ci-1-1-pinned",
		"gosdk-ci-1-1",
	} {
		if sweepKey.MatchString(key) {
			t.Errorf("sweepKey matches %q", key)
		}
	}
}

// TestRepositorySweepKeyCoversCI checks that sweepKey matches the keys of the scratch
// environments that CI creates: e2e-env.sh's for each leg of ci.yml, and those of the scenarios
// of tools/e2e, as tools/e2e/framework builds them at the widest run and attempt. It reads files
// outside the module, so its name keeps it out of the mutation tests.
func TestRepositorySweepKeyCoversCI(t *testing.T) {
	read := func(path string) string {
		data, err := os.ReadFile(filepath.Join("..", "..", "..", path))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if !strings.Contains(read(".github/scripts/e2e-env.sh"),
		"env_key=gosdk-ci-$run-$attempt-$leg\n") {
		t.Error("e2e-env.sh does not name its environment gosdk-ci-<run>-<attempt>-<leg>")
	}
	legs := regexp.MustCompile(`(?m)^ +LEG: (\S+)$`).FindAllStringSubmatch(
		read(".github/workflows/ci.yml"), -1)
	var names []string
	scenarios, err := filepath.Glob(filepath.Join("..", "..", "e2e", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range scenarios {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`prefix\.Key\("([^"]+)"\)`).FindAllStringSubmatch(
			string(data), -1) {
			names = append(names, m[1])
		}
	}
	if len(legs) != 3 || !slices.Contains(names, "sdk-environment") {
		t.Fatalf("found the legs %q and the names %q, want 3 legs and sdk-environment", legs,
			names)
	}
	number := strings.Repeat("9", 20)
	for _, leg := range append(legs, []string{"", "cloud"}) {
		prefix, err := framework.NewPrefix(number, number, leg[1])
		if err != nil {
			t.Fatal(err)
		}
		keys := []string{string(prefix)}
		for _, name := range names {
			keys = append(keys, prefix.Key(name))
		}
		for _, key := range keys {
			if !sweepKey.MatchString(key) {
				t.Errorf("sweepKey does not match %q", key)
			}
		}
	}
}

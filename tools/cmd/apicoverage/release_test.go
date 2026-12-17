package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// decideEveryRow rewrites the fixture's coverage.yaml without a planned row: each planned row of
// a route of a spec is excluded, and the planned row of the SDK-only route, with the
// sdk_only_params entry, is gone.
func decideEveryRow(t *testing.T, f *fixture) {
	t.Helper()
	file := filepath.Join(f.specs, coverageFile)
	decided := strings.NewReplacer(
		"stage: GA, status: planned}", "stage: GA, status: excluded, reason: operator}",
		"    status: planned\n    stage_override:",
		"    status: excluded\n    reason: operator\n    stage_override:",
		loginAsRow, "",
		"  - op: forward_remaining_requests\n    route: \"ANY /facts/{full_path}\"\n"+
			"    stage: GA\n    status: planned\n"+
			"    sdk_only: \"The catch-all of the facts routes.\"\n",
		"  - {route: \"ANY /facts/{full_path}\", stage: GA, status: excluded, reason: operator}\n",
	).Replace(readFile(t, file))
	decided, _, _ = strings.Cut(decided, "sdk_only_params:")
	if strings.Contains(decided, "planned") {
		t.Fatalf("coverage.yaml still has a planned row:\n%s", decided)
	}
	f.write(file, decided)
}

func TestRelease(t *testing.T) {
	t.Parallel()
	live, dryRun := withMode(getUser, modeLive), withMode(getUser, modeDryRun)
	tests := []struct {
		name string
		// planned keeps the planned rows of the fixture.
		planned bool
		// requests are the requests of a record next to the wire record; localOnly and advisory
		// are the lines of the lists.
		requests            []string
		localOnly, advisory string
		wantExit            int
		want                []string
	}{
		{
			name:     "every covered row in the cloud or advisory",
			requests: []string{live}, advisory: "Client.Check the PDP image may lag\n",
			wantExit: exitPassed,
			want: []string{
				"e2e of the 2 covered rows: 1 cloud, 0 local, 0 local-only, 1 advisory, 0 dry " +
					"run, 0 none\n",
				"PASS: 2 of 17 rows covered",
			},
		},
		{
			name:      "a local-only method",
			requests:  []string{dryRun},
			localOnly: "# The local stack.\n\nUsersService.Get org-key api.users\n",
			advisory:  "Client.Check the PDP image may lag\n",
			wantExit:  exitPassed,
			want:      []string{"(get_user): UsersService.Get; 2 requests; e2e local-only\n"},
		},
		{
			name:    "a remaining planned row",
			planned: true, requests: []string{live}, advisory: "Client.Check lags\n",
			wantExit: exitFailed,
			want: []string{
				"problem: control-plane GET /v2/api-key/scope: planned: a release covers every " +
					"operation it plans; cover it, or exclude or defer it with a reason\n",
				"problem: pdp ANY /facts/{full_path}: planned: ",
				"FAIL: 7 problems with coverage.yaml",
			},
		},
		{
			name:     "a covered row that only a dry run reached",
			requests: []string{dryRun}, advisory: "Client.Check lags\n",
			wantExit: exitFailed,
			want: []string{
				"problem: control-plane GET /v2/facts/{proj_id}/{env_id}/users/{user_id}: e2e " +
					"dry run: a release needs each covered row proven end to end: by a live " +
					"request of the e2e job, by the run against a full local stack, or by a " +
					"method on the -local-only or -advisory list\n",
				"FAIL: 1 problem with coverage.yaml",
			},
		},
		{
			name:     "a covered row that no scenario reached",
			requests: []string{live},
			wantExit: exitFailed,
			want: []string{
				"problem: pdp POST /allowed: e2e none: a release needs each covered row",
				"FAIL: 1 problem with coverage.yaml",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			if !tt.planned {
				decideEveryRow(t, f)
			}
			args := []string{"-release"}
			if tt.localOnly != "" {
				args = append(args, "-local-only", f.raw("local-only.txt", tt.localOnly))
			}
			if tt.advisory != "" {
				args = append(args, "-advisory", f.raw("advisory.txt", tt.advisory))
			}
			args = append(args, f.wire, f.record("e2e.jsonl", tt.requests...))

			code, out := f.run(args...)

			if code != tt.wantExit {
				t.Errorf("apicoverage exited %d, want %d:\n%s", code, tt.wantExit, out)
			}
			wantOutput(t, out, tt.want...)
		})
	}
}

// TestReleaseOfARouteOfThePDPContainer checks a covered row of the PDP container that only a
// wire test reaches, POST /facts/users, in a release whose local-only list names the method that
// sends it: with the route in facts_via_pdp of the operation map, the row has the method, and the
// list proves it; without it, the row has no method that a list could name, and it fails, as a
// live request of the e2e job is the only proof left for it. A live request proves it either way.
func TestReleaseOfARouteOfThePDPContainer(t *testing.T) {
	t.Parallel()
	const (
		methods    = `{"methods": {` + fixtureMethods + "}"
		unlinked   = methods + "}"
		linked     = methods + `, "facts_via_pdp": {"UsersService.Create": ["POST /facts/users"]}}`
		createUser = "POST /facts/users (create_user_facts_users_post): "
	)
	wire := wireLine("pdp", "POST", "/facts/users", "/facts/users")
	live, liveCreate := withMode(getUser, modeLive), withMode(wire, modeLive)
	tests := []struct {
		name, opMap string
		requests    []string
		wantExit    int
		want        string
	}{
		{
			name:  "the method of a linked route on the local-only list",
			opMap: linked, requests: []string{live}, wantExit: exitPassed,
			want: createUser + "UsersService.Create; 1 request; e2e local-only\n",
		},
		{
			name:  "a route that no method sends",
			opMap: unlinked, requests: []string{live}, wantExit: exitFailed,
			want: "problem: pdp POST /facts/users: e2e none: a release needs each covered row " +
				"proven end to end",
		},
		{
			name:  "a live request to a route that no method sends",
			opMap: unlinked, requests: []string{live, liveCreate}, wantExit: exitPassed,
			want: createUser + "no wire case names it; 2 requests; e2e cloud\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			decideEveryRow(t, f)
			f.edit(coverageFile, `route: "POST /facts/users", stage: GA, status: excluded, `+
				`reason: operator}`, `route: "POST /facts/users", stage: GA, status: covered}`)
			f.write(f.opMap, tt.opMap)
			localOnly := f.raw("local-only.txt", "UsersService.Create org-key api.users\n")
			advisory := f.raw("advisory.txt", "Client.Check the PDP image may lag\n")

			code, out := f.run("-release", "-local-only", localOnly, "-advisory", advisory,
				f.record("wire.jsonl", getUser, checkAllowed, wire),
				f.record("e2e.jsonl", tt.requests...))

			if code != tt.wantExit || !strings.Contains(out, tt.want) {
				t.Errorf("apicoverage exited %d and printed\n%s\nwant %d and %q", code, out,
					tt.wantExit, tt.want)
			}
		})
	}
}

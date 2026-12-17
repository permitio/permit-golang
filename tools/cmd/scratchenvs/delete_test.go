package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// The routes of the environment of the pinned leg, by its ID and by its key, and of the scope.
const (
	scopeRoute = "GET /v2/api-key/scope"
	byID       = envsPath + "/env-id-1"
	byKey      = envsPath + "/" + pinnedKey
)

// pinnedEnvs returns the environments of the pinned and the latest legs of run 1234, attempt 2.
func pinnedEnvs() []fakeEnv {
	return []fakeEnv{
		{ID: "env-id-1", Key: pinnedKey, CreatedAt: "2026-12-16T11:50:00Z"},
		{ID: "env-id-2", Key: "gosdk-ci-1234-2-latest", CreatedAt: "2026-12-16T11:50:00Z"},
	}
}

// deleteArgs is the command line of the delete step of the pinned leg.
var deleteArgs = []string{"delete", "-leg", "pinned", "-summary", "{summary}"}

// assertDeleted checks that a delete exited 0 having sent want, left only the latest leg's
// environment, and wrote no summary and no annotation.
func assertDeleted(t *testing.T, fake *fakePermit, r result, want []string) {
	t.Helper()
	if got := fake.received(t); !slices.Equal(got, want) {
		t.Errorf("requests = %q, want %q", got, want)
	}
	if r.exit != exitGone || r.summary != "" || len(commands(t, r.stdout)) != 0 {
		t.Errorf("exit = %d, summary %q, commands %q; want 0 and neither", r.exit, r.summary,
			commands(t, r.stdout))
	}
	if got := fake.keys(); !slices.Equal(got, []string{"gosdk-ci-1234-2-latest"}) {
		t.Errorf("the project has %q, want the latest leg's environment only", got)
	}
}

func TestDelete(t *testing.T) {
	fake := newFake(pinnedEnvs()...)

	r := runTool(t, fake, nil, deleteArgs...)

	assertDeleted(t, fake, r, []string{
		scopeRoute, "GET " + byID, "DELETE " + byID, "GET " + byID, "GET " + byKey,
	})
	if !strings.Contains(r.stdout, "deleted the scratch environment "+pinnedKey+": a get of "+
		"its ID and a get of its key both answer 404") || len(r.waits) != 0 {
		t.Errorf("waits %v, stdout:\n%s", r.waits, r.stdout)
	}
}

// TestDeleteFoundByKeyAfterItsDelete checks that an environment that a get of its key still
// finds after its delete is deleted again, after waits of 2 and then 4 seconds.
func TestDeleteFoundByKeyAfterItsDelete(t *testing.T) {
	fake := newFake(pinnedEnvs()...)
	fake.staleKey = 2

	r := runTool(t, fake, nil, deleteArgs...)

	again := []string{"DELETE " + byID, "DELETE " + byKey, "GET " + byID, "GET " + byKey}
	want := []string{scopeRoute, "GET " + byID, "DELETE " + byID, "GET " + byID, "GET " + byKey}
	want = append(append(want, again...), again...)
	assertDeleted(t, fake, r, want)
	if !slices.Equal(r.waits, []time.Duration{2 * time.Second, 4 * time.Second}) ||
		!strings.Contains(r.stdout, "GET "+byKey+" still finds "+pinnedKey+" after its "+
			"delete; deleting it again in 2s") {
		t.Errorf("waits = %v, want 2s and 4s; stdout:\n%s", r.waits, r.stdout)
	}
}

// TestDeleteRetries checks that a request is sent again after no reply and after a 408, 429,
// 500, 502, 503 or 504, after the longer of the backoff and the Retry-After header, in seconds
// or as a date, which counts for at most a minute.
func TestDeleteRetries(t *testing.T) {
	fake := newFake(pinnedEnvs()...)
	at := start.Add((5 + 4 + 8 + 60) * time.Second)
	fake.scripted["DELETE "+byID] = []answer{
		{status: http.StatusTooManyRequests, body: injected, retryAfter: "5"},
		{status: http.StatusServiceUnavailable, body: injected},
		{status: 0},
		{status: http.StatusRequestTimeout, retryAfter: "600"},
		{status: http.StatusGatewayTimeout, retryAfter: at.Add(45 * time.Second).Format(
			http.TimeFormat)},
	}
	fake.scripted["GET "+byKey] = []answer{
		{status: http.StatusInternalServerError}, {status: http.StatusBadGateway},
	}

	r := runTool(t, fake, nil, deleteArgs...)

	deletes := slices.Repeat([]string{"DELETE " + byID}, 6)
	want := append([]string{scopeRoute, "GET " + byID}, deletes...)
	want = append(want, "GET "+byID, "GET "+byKey, "GET "+byKey, "GET "+byKey)
	assertDeleted(t, fake, r, want)
	wantWaits := []time.Duration{
		5 * time.Second,  // 429: Retry-After 5 is longer than the backoff of 2s
		4 * time.Second,  // 503: the backoff doubled
		8 * time.Second,  // no reply
		time.Minute,      // 408: Retry-After 600, which counts for a minute
		45 * time.Second, // 504: Retry-After as a date 45s on
		2 * time.Second,  // 500: a new request starts at the first backoff again
		4 * time.Second,  // 502
	}
	if !slices.Equal(r.waits, wantWaits) {
		t.Errorf("waits = %v, want %v", r.waits, wantWaits)
	}
	for _, want := range []string{
		"DELETE " + byID + " answered 429: ::error::injected ##[error]injected\n" +
			"scratchenvs: trying again in 5s\n",
		"DELETE " + byID + " got no reply: EOF\nscratchenvs: trying again in 8s\n",
		"GET " + byKey + " answered 502\nscratchenvs: trying again in 4s\n",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("stdout does not log %q:\n%s", want, r.stdout)
		}
	}
}

// assertLeaked checks that a delete exited 1 with the leak's warning and summary line, which
// say why.
func assertLeaked(t *testing.T, r result, why string) {
	t.Helper()
	got := commands(t, r.stdout)
	if r.exit != exitLeft || !slices.Equal(got, []string{
		"::warning title=Scratch environment leaked::the scratch environment " + pinnedKey +
			" may still exist: " + why + "; the daily sweep lists it",
	}) {
		t.Errorf("exit = %d, commands %q; want 1 and the leak's warning with %q", r.exit, got, why)
	}
	if want := "- The scratch environment `" + pinnedKey + "` may still exist: " + why +
		".\n"; r.summary != want || strings.Contains(r.stdout, "writing the summary") {
		t.Errorf("summary = %q, want %q, and no error about it in the log:\n%s", r.summary, want,
			r.stdout)
	}
}

// TestDeleteGivesUp checks that a request that keeps getting a 503 is sent again until the next
// wait would end after the 3 minutes of the environment.
func TestDeleteGivesUp(t *testing.T) {
	fake := newFake(pinnedEnvs()...)
	fake.scripted["DELETE "+byID] = slices.Repeat([]answer{{status: 503, body: "busy"}}, 20)

	r := runTool(t, fake, nil, deleteArgs...)

	assertLeaked(t, r, "DELETE "+byID+" answered 503, and its time limit ends before another "+
		"try")
	if !strings.Contains(r.stdout, "DELETE "+byID+" answered 503: busy\n") {
		t.Errorf("the log does not show the reply:\n%s", r.stdout)
	}
	want := []time.Duration{
		2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second,
		30 * time.Second, 30 * time.Second, 30 * time.Second, 30 * time.Second,
	}
	if !slices.Equal(r.waits, want) {
		t.Errorf("waits = %v, want %v, which add up to the 3 minutes", r.waits, want)
	}
	if got := fake.received(t); len(got) != 12 || got[11] != "DELETE "+byID {
		t.Errorf("requests = %q, want the scope, the get and 10 deletes by ID", got)
	}
}

// TestDeleteHidesTheKey checks that the leak's warning and its line in the summary, which give the
// last error, do not show a key that the error quotes from a reply.
func TestDeleteHidesTheKey(t *testing.T) {
	fake := newFake(pinnedEnvs()...)
	redirect := answer{status: http.StatusFound, location: "%" + fakeKey}
	fake.scripted["DELETE "+byID] = slices.Repeat([]answer{redirect}, 20)

	r := runTool(t, fake, nil, deleteArgs...)

	if got := commands(t, r.stdout); len(got) != 1 || !strings.Contains(got[0], `"%25[key]"`) {
		t.Errorf("commands = %q, want the leak's warning with [key] in the key's place", got)
	}
	if !strings.Contains(r.summary, `"%[key]"`) {
		t.Errorf("summary = %q, want the leak's line with [key] in the key's place", r.summary)
	}
}

// TestDeleteSummaryFails checks that a summary that cannot be written is logged, and changes
// neither the leak's warning nor the exit code.
func TestDeleteSummaryFails(t *testing.T) {
	fake := newFake(pinnedEnvs()...)
	fake.scripted["DELETE "+byID] = []answer{{status: http.StatusForbidden}}

	r := runTool(t, fake, nil, "delete", "-leg", "pinned", "-summary", t.TempDir())

	if got := commands(t, r.stdout); r.exit != exitLeft || len(got) != 1 ||
		!strings.Contains(r.stdout, "writing the summary: ") {
		t.Errorf("exit = %d, commands %q; want 1, the leak's warning and the summary's error in "+
			"the log:\n%s", r.exit, got, r.stdout)
	}
}

// TestDeleteStillFound checks that an environment that a get of its key keeps finding is
// deleted again until the next wait would end after the 3 minutes of the environment.
func TestDeleteStillFound(t *testing.T) {
	fake := newFake(pinnedEnvs()...)
	fake.staleKey = 1000

	r := runTool(t, fake, nil, deleteArgs...)

	assertLeaked(t, r, "GET "+byKey+" still finds it after its delete, and its time limit ends "+
		"before another delete")
	var total time.Duration
	for _, wait := range r.waits {
		total += wait
	}
	if total != 3*time.Minute {
		t.Errorf("waits = %v, which add up to %s, want 3m", r.waits, total)
	}
}

// TestDeleteFails checks that a reply that is neither what the delete needs nor one to try again
// after ends it, and that the log shows the reply, with the key hidden.
func TestDeleteFails(t *testing.T) {
	// The log shows the start of a reply; a key after untilCut begins before the cut and ends
	// after it.
	untilCut := strings.Repeat("x", excerptLimit-len(fakeKey)/2)
	for _, tc := range []struct {
		name, route string
		answer      answer
		why, log    string
	}{
		{
			name: "a delete that answers 409 and shows the key", route: "DELETE " + byID,
			answer: answer{status: http.StatusConflict, body: "Bearer " + fakeKey},
			why:    "DELETE " + byID + " answered 409", log: ": Bearer [key]\n",
		},
		{
			name: "a delete that answers 403 and shows the key at the cut", route: "DELETE " + byID,
			answer: answer{status: http.StatusForbidden, body: untilCut + fakeKey},
			why:    "DELETE " + byID + " answered 403", log: ": " + untilCut + "[key]\n",
		},
		{
			name: "a get that answers 403", route: "GET " + byKey,
			answer: answer{status: http.StatusForbidden, body: "no"},
			why:    "GET " + byKey + " answered 403", log: ": no\n",
		},
		{
			name: "a check of the ID that answers 403", route: "GET " + byID,
			answer: answer{status: http.StatusForbidden, body: "no"},
			why:    "GET " + byID + " answered 403", log: ": no\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFake(pinnedEnvs()...)
			fake.scripted[tc.route] = []answer{tc.answer}

			r := runTool(t, fake, nil, deleteArgs...)

			assertLeaked(t, r, tc.why)
			if !strings.Contains(r.stdout, tc.why+tc.log) {
				t.Errorf("the log does not show the reply %q:\n%s", tc.log, r.stdout)
			}
			if len(r.waits) != 0 {
				t.Errorf("waits = %v, want none: the request is not sent again", r.waits)
			}
		})
	}
}

// TestDeleteByKey checks the deletes that go by the environment's key: without a recorded ID,
// with one that answers 404, with one that is not an ID, and with one that names another
// environment, which is left alone.
func TestDeleteByKey(t *testing.T) {
	for _, tc := range []struct {
		name, id string
		want     []string
		warning  string
	}{
		{
			name: "no ID",
			want: []string{scopeRoute, "DELETE " + byKey, "GET " + byKey},
		},
		{
			name: "an ID that answers 404", id: "env-id-9",
			want: []string{
				scopeRoute, "GET " + envsPath + "/env-id-9", "DELETE " + envsPath + "/env-id-9",
				"DELETE " + byKey, "GET " + envsPath + "/env-id-9", "GET " + byKey,
			},
		},
		{
			name: "not an ID", id: "../env-id-2",
			want:    []string{scopeRoute, "DELETE " + byKey, "GET " + byKey},
			warning: "PERMIT_E2E_ENV_ID is not an ID, so scratchenvs deletes " + pinnedKey,
		},
		{
			name: "another environment's ID", id: "env-id-2",
			want: []string{
				scopeRoute, "GET " + envsPath + "/env-id-2", "DELETE " + byKey,
				"GET " + byKey,
			},
			warning: "a get of PERMIT_E2E_ENV_ID does not show " + pinnedKey + ", so " +
				"scratchenvs leaves that ID alone",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFake(pinnedEnvs()...)
			if tc.id != "env-id-2" {
				fake.envs[0].ID = "env-id-0"
			}

			r := runTool(t, fake, map[string]string{"PERMIT_E2E_ENV_ID": tc.id}, deleteArgs...)

			if got := fake.received(t); !slices.Equal(got, tc.want) {
				t.Errorf("requests = %q, want %q", got, tc.want)
			}
			if got := fake.keys(); r.exit != exitGone ||
				!slices.Equal(got, []string{"gosdk-ci-1234-2-latest"}) {
				t.Errorf("exit = %d, the project has %q; want 0 and the latest leg's only",
					r.exit, got)
			}
			got := commands(t, r.stdout)
			if tc.warning == "" && len(got) != 0 || tc.warning != "" && (len(got) != 1 ||
				!strings.HasPrefix(got[0], "::warning title=Scratch environment::"+tc.warning)) {
				t.Errorf("commands = %q, want the warning %q", got, tc.warning)
			}
		})
	}
}

// TestDeleteAnotherRecordedKey checks that a PERMIT_E2E_ENV_KEY that names another environment
// is reported, and that only the job's own environment is deleted.
func TestDeleteAnotherRecordedKey(t *testing.T) {
	envs := append(pinnedEnvs(), fakeEnv{ID: "env-id-3", Key: "python-sdk-ci-1-1-pinned"})
	fake := newFake(envs...)

	r := runTool(t, fake, map[string]string{"PERMIT_E2E_ENV_KEY": "python-sdk-ci-1-1-pinned"},
		deleteArgs...)

	if got := fake.keys(); r.exit != exitGone ||
		!slices.Equal(got, []string{"gosdk-ci-1234-2-latest", "python-sdk-ci-1-1-pinned"}) {
		t.Errorf("exit = %d, the project has %q; want 0, and the other key kept", r.exit, got)
	}
	got := commands(t, r.stdout)
	if len(got) != 1 || got[0] != "::warning title=Scratch environment::PERMIT_E2E_ENV_KEY does "+
		"not name "+pinnedKey+", the environment of this job, so scratchenvs deletes "+
		pinnedKey+" only" {
		t.Errorf("commands = %q, want the warning about the recorded key", got)
	}
}

// TestDeleteNothingCreated checks that delete sends nothing when the leg created no environment:
// it had no key, or its create step did not reach the create.
func TestDeleteNothingCreated(t *testing.T) {
	for _, tc := range []struct{ name, unset, want string }{
		{"no key", "PERMIT_E2E_PROJECT_KEY", "PERMIT_E2E_PROJECT_KEY is not set, so the pinned " +
			"leg created no environment"},
		{"no create", "PERMIT_E2E_ENV_KEY", "PERMIT_E2E_ENV_KEY is not set, so the pinned leg " +
			"sent no create of " + pinnedKey},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFake(pinnedEnvs()...)

			r := runTool(t, fake, map[string]string{tc.unset: ""}, deleteArgs...)

			if got := fake.received(t); r.exit != exitGone || len(got) != 0 ||
				!strings.Contains(r.stdout, tc.want) {
				t.Errorf("exit = %d, requests %q; want 0, none and %q:\n%s", r.exit, got,
					tc.want, r.stdout)
			}
		})
	}
}

func TestDeleteDidNotRun(t *testing.T) {
	const usage = "usage: scratchenvs delete -leg leg [-summary file]"
	for _, tc := range []struct {
		name  string
		args  []string
		vars  map[string]string
		scope []answer
		want  string
	}{
		{name: "no leg", args: []string{"delete"}, want: usage},
		{
			name: "a leg with an upper-case letter", args: []string{"delete", "-leg", "Pinned"},
			want: usage,
		},
		{
			name: "a leg of 17 characters", args: []string{"delete", "-leg", "pinned01234567890"},
			want: usage,
		},
		{name: "an argument", args: []string{"delete", "-leg", "pinned", "x"}, want: usage},
		{name: "an unknown flag", args: []string{"delete", "-key", "x"}, want: usage},
		{
			name: "a run that is not a number", vars: map[string]string{"GITHUB_RUN_ID": "12a"},
			want: "GITHUB_RUN_ID and GITHUB_RUN_ATTEMPT must be decimal numbers",
		},
		{
			name: "no attempt", vars: map[string]string{"GITHUB_RUN_ATTEMPT": ""},
			want: "GITHUB_RUN_ID and GITHUB_RUN_ATTEMPT must be decimal numbers",
		},
		{
			name: "no API URL", vars: map[string]string{"PERMIT_E2E_API_URL": ""},
			want: "PERMIT_E2E_API_URL is not set",
		},
		{
			name: "an API URL with a path",
			vars: map[string]string{"PERMIT_E2E_API_URL": "https://api.example.com/v2"},
			want: "PERMIT_E2E_API_URL is not an https URL of a host",
		},
		{
			name: "a 401 to the scope", scope: []answer{{status: 401, body: injected}},
			want: "the key's scope could not be read, so " + pinnedKey + " was not deleted: " +
				"GET /v2/api-key/scope answered 401",
		},
		{
			name: "an environment's key", scope: []answer{{
				status: 200,
				body:   `{"project_id": "project-id-1", "environment_id": "env-id-1"}`,
			}},
			want: "the key's scope could not be read, so " + pinnedKey + " was not deleted: " +
				"the key's scope names an environment",
		},
		{
			name: "an organization's key", scope: []answer{{
				status: 200,
				body:   `{"organization_id": "org-1", "project_id": null}`,
			}},
			want: "the key's scope could not be read, so " + pinnedKey + " was not deleted: " +
				"the key's scope names no project",
		},
		{
			name: "a scope that is not JSON", scope: []answer{{status: 200, body: "<html>"}},
			want: "the key's scope could not be read, so " + pinnedKey + " was not deleted: " +
				"GET /v2/api-key/scope did not reply with a scope",
		},
		{
			name: "a scope that echoes the key",
			scope: slices.Repeat([]answer{{status: 503, body: "Bearer " + fakeKey}},
				20),
			want: "the key's scope could not be read, so " + pinnedKey + " was not deleted: " +
				"GET /v2/api-key/scope answered 503, and its time limit ends",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFake(pinnedEnvs()...)
			fake.scripted[scopeRoute] = tc.scope
			args := tc.args
			if args == nil {
				args = deleteArgs
			}

			r := runTool(t, fake, tc.vars, args...)

			got := commands(t, r.stdout)
			if r.exit != exitDidNotRun || len(got) != 1 ||
				!strings.HasPrefix(got[0], "::error title=scratchenvs::"+tc.want) {
				t.Errorf("exit = %d, commands %q; want 2 and an error with %q", r.exit, got,
					tc.want)
			}
			for _, request := range fake.received(t) {
				if request != scopeRoute {
					t.Errorf("scratchenvs sent %s", request)
				}
			}
		})
	}
}

// TestDeleteFollowsNoRedirect checks that a redirect is a reply that the delete did not need,
// and that the key never goes to where it points.
func TestDeleteFollowsNoRedirect(t *testing.T) {
	elsewhere := newFake()
	server := httptest.NewServer(elsewhere)
	t.Cleanup(server.Close)
	fake := newFake(pinnedEnvs()...)
	fake.scripted["DELETE "+byID] = []answer{{
		status:   http.StatusTemporaryRedirect,
		location: server.URL + byID,
	}}

	r := runTool(t, fake, nil, deleteArgs...)

	assertLeaked(t, r, "DELETE "+byID+" answered 307")
	if got := elsewhere.received(t); len(got) != 0 {
		t.Errorf("the redirect's target received %q", got)
	}
}

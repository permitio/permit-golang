package scripts

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// The API keys of the fake Permit API: the project-level key the scripts send, and the API key
// of the scratch environment that it creates.
const (
	fakeProjectKey = "permit_key_FAKEproject"
	fakeEnvKey     = "permit_key_FAKEenvironment"
)

// The requests with which e2e-env.sh creates the scratch environment gosdk-ci-1234-2-pinned of
// the project of the key's scope, project-id-1.
const (
	readScope  = "GET /v2/api-key/scope"
	createEnv  = "POST /v2/projects/project-id-1/envs"
	readAPIKey = "GET /v2/api-key/project-id-1/env-id-1"
	createdEnv = `{"id": "env-id-1", "key": "gosdk-ci-1234-2-pinned", "project_id": "project-id-1"}`
	// keyLine is what create appends to GITHUB_ENV before it sends the create: the key of the
	// scratch environment, which scratchenvs reads when the create fails or the job stops.
	keyLine = "PERMIT_E2E_ENV_KEY=gosdk-ci-1234-2-pinned\n"
)

// permitReply is a reply of the fake Permit API.
type permitReply struct {
	status int
	body   string
}

// fakePermit is a fake of the Permit API, which answers each request as the API does, or with
// the reply that replies has for its method and path. It keeps the method and path of each
// request, and the body of the last one that has one.
type fakePermit struct {
	replies map[string]permitReply
	// on is called with the method and path of each request, when it is set.
	on func(request string)

	mu       sync.Mutex
	requests []string
	body     string
}

func (f *fakePermit) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	request := r.Method + " " + r.URL.Path
	body, err := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, request)
	if len(body) > 0 {
		f.body = string(body)
	}
	if f.on != nil {
		f.on(request)
	}
	reply, ok := f.replies[request]
	switch {
	case err != nil || r.Header.Get("Authorization") != "Bearer "+fakeProjectKey:
		reply = permitReply{http.StatusTeapot, "the request has no body, or not the project's key"}
	case ok:
	case request == readScope:
		reply = permitReply{http.StatusOK, `{"project_id": "project-id-1", "environment_id": null}`}
	case request == createEnv:
		reply = permitReply{http.StatusCreated, createdEnv}
	case request == readAPIKey:
		reply = permitReply{http.StatusOK, `{"secret": "` + fakeEnvKey + `"}`}
	default:
		reply = permitReply{http.StatusNotFound, `{"detail": "not found"}`}
	}
	w.Header().Set("Location", "/elsewhere")
	w.WriteHeader(reply.status)
	_, _ = io.WriteString(w, reply.body)
}

// loopbackEnv lets curl reach a local server directly while the proxy variables point every
// other request at an address that refuses connections.
var loopbackEnv = map[string]string{"NO_PROXY": "127.0.0.1", "no_proxy": "127.0.0.1"}

// curlArgsStub stands in for curl: it appends its arguments to the file CURL_LOG names, a line a
// call, and runs the curl that REAL_CURL names with them.
const curlArgsStub = `#!/bin/sh
printf '%s\n' "$*" >>"$CURL_LOG"
exec "$REAL_CURL" "$@"
`

// e2eEnvRun is a run of e2e-env.sh: its result, the GITHUB_ENV it wrote, and the requests it sent.
type e2eEnvRun struct {
	scriptResult
	githubEnv string
	requests  []string
}

// runE2EEnv runs e2e-env.sh with args against the API fake: in attempt 2 of run 1234, with the
// key of a project, and with vars replacing or adding to that. It fails the test when the output
// shows a key, but for the ::add-mask:: line, or when curl, whose command line other processes of
// the runner could read, gets one there.
func runE2EEnv(t *testing.T, fake *fakePermit, vars map[string]string, args ...string) e2eEnvRun {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Fatal(err)
	}
	root, bin := t.TempDir(), t.TempDir()
	linkScripts(t, root, "e2e-env.sh")
	writeExecutable(t, bin, "curl", curlArgsStub)
	env := map[string]string{
		"PERMIT_E2E_PROJECT_KEY": fakeProjectKey, "PERMIT_E2E_API_URL": server.URL,
		"GITHUB_RUN_ID": "1234", "GITHUB_RUN_ATTEMPT": "2",
		"GITHUB_ENV": filepath.Join(root, "github-env"), "PATH": pathWith(bin),
		"CURL_LOG": filepath.Join(bin, "curl.log"), "REAL_CURL": curl,
	}

	run := e2eEnvRun{scriptResult: runLinked(t, root, environ(env, loopbackEnv, vars),
		"e2e-env.sh", args...)}

	assertNoSecret(t, run.scriptResult)
	assertNoKey(t, "curl's command line", readFile(t, env["CURL_LOG"]))
	if vars["GITHUB_ENV"] == "" {
		run.githubEnv = readFile(t, env["GITHUB_ENV"])
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	run.requests = slices.Clone(fake.requests)
	return run
}

// assertNoSecret fails when the output shows the project's key, or the environment's key outside
// the one ::add-mask:: line.
func assertNoSecret(t *testing.T, result scriptResult) {
	t.Helper()
	assertNoKey(t, "the output", result.stderr+
		strings.Replace(result.stdout, "::add-mask::"+fakeEnvKey+"\n", "", 1))
}

// assertNoKey fails when text, which is what it is named, holds the project's key or the
// environment's.
func assertNoKey(t *testing.T, name, text string) {
	t.Helper()
	for _, key := range []string{fakeProjectKey, fakeEnvKey} {
		if strings.Contains(text, key) {
			t.Errorf("%s shows the key %s:\n%s", name, key, text)
		}
	}
}

// TestE2EEnvCreate checks that create reads the project from the key's scope, makes the scratch
// environment in it, reads its API key, masks the key with workflow commands on, and exports the
// environment's settings. GITHUB_ENV has the environment's key before the create is sent, so that
// scratchenvs has it when the reply is lost or the job stops before the script exports the rest.
func TestE2EEnvCreate(t *testing.T) {
	t.Parallel()
	githubEnv := filepath.Join(t.TempDir(), "github-env")
	fake := &fakePermit{on: func(request string) {
		if request != createEnv {
			return
		}
		if data, err := os.ReadFile(githubEnv); err != nil || string(data) != keyLine {
			t.Errorf("GITHUB_ENV = %q during the create, want %q (%v)", data, keyLine, err)
		}
	}}

	run := runE2EEnv(t, fake, map[string]string{"GITHUB_ENV": githubEnv}, "create", "pinned")

	run.check(t, 0)
	if want := []string{readScope, createEnv, readAPIKey}; !slices.Equal(run.requests, want) {
		t.Errorf("requests = %q, want %q", run.requests, want)
	}
	var body map[string]string
	if err := json.Unmarshal([]byte(fake.body), &body); err != nil {
		t.Fatalf("the body of the create is not JSON: %v", err)
	}
	if body["key"] != "gosdk-ci-1234-2-pinned" || body["name"] != body["key"] ||
		body["description"] == "" {
		t.Errorf("the create sent %q, want the key and name gosdk-ci-1234-2-pinned and a "+
			"description", body)
	}
	if got, want := readFile(t, githubEnv), keyLine+"PERMIT_E2E_ENV_API_KEY="+fakeEnvKey+
		"\nPERMIT_E2E_ENV_ID=env-id-1\nPERMIT_E2E_PROJECT_ID=project-id-1\n"; got != want {
		t.Errorf("GITHUB_ENV = %q, want %q", got, want)
	}
	stopped, after := splitStopped(t, run.stdout)
	if !strings.Contains(stopped, "created the environment gosdk-ci-1234-2-pinned (ID env-id-1") {
		t.Errorf("the log does not name the environment:\n%s", stopped)
	}
	if want := "::add-mask::" + fakeEnvKey + "\ne2e-env: exported the API key, the ID and the " +
		"project ID of gosdk-ci-1234-2-pinned\n"; after != want {
		t.Errorf("printed %q after workflow commands resumed, want %q", after, want)
	}
}

// TestE2EEnvMasksBeforeExport checks that the API key is masked before the script writes it to
// GITHUB_ENV: when the write fails, the mask is out already. GITHUB_ENV becomes a directory, which
// the script cannot write to, while the fake answers the read of the API key, after the script
// wrote the environment's key there.
func TestE2EEnvMasksBeforeExport(t *testing.T) {
	t.Parallel()
	githubEnv := filepath.Join(t.TempDir(), "github-env")
	fake := &fakePermit{on: func(request string) {
		if request != readAPIKey {
			return
		}
		if err := os.Remove(githubEnv); err != nil {
			t.Errorf("removing GITHUB_ENV: %v", err)
		}
		if err := os.Mkdir(githubEnv, 0o700); err != nil {
			t.Errorf("making GITHUB_ENV a directory: %v", err)
		}
	}}

	run := runE2EEnv(t, fake, map[string]string{"GITHUB_ENV": githubEnv}, "create", "pinned")

	run.check(t, 2, "::add-mask::"+fakeEnvKey+"\n",
		"::error title=e2e environment::writing the environment's settings to GITHUB_ENV failed")
}

// TestE2EEnvCreateFails checks the replies on which create fails: what it reports, that it sends
// nothing more, and that it neither exports nor masks an API key. What a reply holds is printed
// with workflow commands stopped.
func TestE2EEnvCreateFails(t *testing.T) {
	t.Parallel()
	const (
		injection   = `{"detail": "::warning::not a command"}`
		notAProject = "PERMIT_E2E_PROJECT_KEY is not a project-level API key: its scope names no " +
			"project"
		notCreated = ", so the environment gosdk-ci-1234-2-pinned was not created"
		notTheOne  = createEnv + " did not reply with the environment gosdk-ci-1234-2-pinned, " +
			"its ID"
		unknownScope = ", so the project of PERMIT_E2E_PROJECT_KEY is not known"
	)
	type failure struct {
		name    string
		request string
		reply   permitReply
		want    string
	}
	failures := []failure{
		{
			"a 500 to the scope",
			readScope,
			permitReply{500, injection},
			" answered 500" + unknownScope,
		},
		{
			// Following it would send the key where the reply points.
			"a redirect of the scope",
			readScope,
			permitReply{302, ""},
			" answered 302" + unknownScope,
		},
		{
			"a scope that is a list", readScope,
			permitReply{200, "[]"},
			" did not reply with a scope" + unknownScope,
		},
		{
			"an environment-level key", readScope,
			permitReply{200, `{"project_id": "project-id-1", "environment_id": "env-id-1"}`},
			notAProject,
		},
		{
			"an organization-level key", readScope,
			permitReply{200, `{"project_id": null, "environment_id": null}`},
			notAProject,
		},
		{
			"a project ID with a slash", readScope,
			permitReply{200, `{"project_id": "a/b", "environment_id": null}`},
			notAProject,
		},
		{
			"an error to the create that names the environment", createEnv,
			permitReply{409, createdEnv},
			createEnv + " answered 409" + notCreated,
		},
		{
			"a created environment without a project ID", createEnv,
			permitReply{201, `{"id": "env-id-1", "key": "gosdk-ci-1234-2-pinned"}`},
			notTheOne,
		},
		{
			"an environment of another key", createEnv,
			permitReply{201, `{"id": "env-id-1", "key": "other", "project_id": "project-id-1"}`},
			notTheOne,
		},
		{
			"a 500 to the read of the API key", readAPIKey,
			permitReply{500, injection},
			" answered 500, so the environment's API key could not be read",
		},
		{
			"an API key with a space", readAPIKey,
			permitReply{200, `{"secret": "permit key FAKE"}`},
			"did not reply with a secret of letters, digits, - and _",
		},
	}
	for request, action := range map[string]string{
		readScope: "read its scope", createEnv: "create environments in it",
		readAPIKey: "read the API key of the environment",
	} {
		for status, text := range map[int]string{401: "401", 403: "403"} {
			failures = append(failures, failure{
				"a " + text + " to " + request, request,
				permitReply{status, injection},
				request + " answered " + text + ": PERMIT_E2E_PROJECT_KEY cannot " + action +
					". The end-to-end jobs need a project-level API key",
			})
		}
	}
	sent := []string{readScope, createEnv, readAPIKey}
	for _, tt := range failures {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := &fakePermit{replies: map[string]permitReply{tt.request: tt.reply}}

			run := runE2EEnv(t, fake, nil, "create", "pinned")

			run.check(t, 2)
			stopped, after := splitStopped(t, run.stdout)
			if !strings.HasPrefix(after, "::error title=e2e environment::") ||
				!strings.Contains(after, tt.want) || strings.Count(after, "\n") != 1 {
				t.Errorf("printed %q after workflow commands resumed, want one error with %q",
					after, tt.want)
			}
			if tt.reply.body == injection && !strings.Contains(stopped, injection) {
				t.Errorf("the log does not show the reply:\n%s", stopped)
			}
			want := sent[:slices.Index(sent, tt.request)+1]
			if !slices.Equal(run.requests, want) {
				t.Errorf("requests = %q, want %q", run.requests, want)
			}
			wantEnv := ""
			if len(want) > 1 {
				wantEnv = keyLine
			}
			if run.githubEnv != wantEnv {
				t.Errorf("GITHUB_ENV = %q, want %q", run.githubEnv, wantEnv)
			}
		})
	}
}

// TestE2EEnvDidNotRun checks the arguments and settings without which the script creates
// nothing. Without the key it fails, so that no run passes the end-to-end jobs without the tests.
func TestE2EEnvDidNotRun(t *testing.T) {
	t.Parallel()
	create := []string{"create", "pinned"}
	for _, tt := range []struct {
		name string
		args []string
		vars map[string]string
		want string
		// requests are sent before the script fails.
		requests []string
	}{
		{name: "no arguments", want: "usage: e2e-env.sh create <leg>"},
		{
			name: "the delete command, which scratchenvs runs", args: []string{"delete", "pinned"},
			want: "usage: e2e-env.sh create <leg>",
		},
		{
			name: "a leg with an upper-case letter", args: []string{"create", "Pinned"},
			want: "the leg is not 1 to 16 lower-case letters and digits",
		},
		{
			name: "no key", args: create, vars: map[string]string{"PERMIT_E2E_PROJECT_KEY": ""},
			want: "PERMIT_E2E_PROJECT_KEY is not set, and no run passes the end-to-end jobs " +
				"without the tests; the jobs read it from the organization secret " +
				"PERMITIO_SDK_CI_PROJECT_API_KEY, which a workflow that calls CI passes\n",
		},
		{
			name: "no API URL", args: create, vars: map[string]string{"PERMIT_E2E_API_URL": ""},
			want: "PERMIT_E2E_API_URL is not set; ci.yml sets it to the URL of the Permit API",
		},
		{
			name: "an API URL with a path", args: create,
			vars: map[string]string{"PERMIT_E2E_API_URL": "https://api.example.com/v2"},
			want: "PERMIT_E2E_API_URL is not an http or https URL of a host",
		},
		{
			name: "a run that is not a number", args: create,
			vars: map[string]string{"GITHUB_RUN_ID": "12a"},
			want: "GITHUB_RUN_ID and GITHUB_RUN_ATTEMPT must be decimal numbers",
		},
		{
			name: "no attempt", args: create, vars: map[string]string{"GITHUB_RUN_ATTEMPT": ""},
			want: "GITHUB_RUN_ID and GITHUB_RUN_ATTEMPT must be decimal numbers",
		},
		{
			name: "no GITHUB_ENV", args: create, vars: map[string]string{"GITHUB_ENV": ""},
			want: "GITHUB_ENV is not set, so nothing can be exported",
		},
		{
			name: "a GITHUB_ENV that cannot be written", args: create,
			vars: map[string]string{"GITHUB_ENV": t.TempDir()}, requests: []string{readScope},
			want: "writing the environment's key to GITHUB_ENV failed",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			run := runE2EEnv(t, &fakePermit{}, tt.vars, tt.args...)

			run.check(t, 2, "::error title=e2e environment::"+tt.want)
			if !slices.Equal(run.requests, tt.requests) || run.githubEnv != "" {
				t.Errorf("the script sent %q and exported %q, want %q and nothing", run.requests,
					run.githubEnv, tt.requests)
			}
		})
	}
}

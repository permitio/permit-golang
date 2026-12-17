package scripts

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// argsStub stands in for the command of its name: it appends its arguments to the file that
// ARGS_LOG names, and runs the command of that name in REAL_PATH with them.
const argsStub = `#!/bin/sh
printf '%s\n' "$*" >>"$ARGS_LOG"
PATH=$REAL_PATH
exec "${0##*/}" "$@"
`

// TestE2EEnvShowsNoPartOfAKey checks that create hides the API keys in a reply before it cuts the
// reply to the 1000 bytes that it prints, as the runner masks a key only as a whole, and that no
// command gets a key as an argument, which ps shows.
func TestE2EEnvShowsNoPartOfAKey(t *testing.T) {
	t.Parallel()
	const (
		scope    = "GET /v2/api-key/scope"
		otherKey = "FAKE-key-of-another-form"
	)
	for _, tt := range []struct{ name, projectKey, failed, echoed string }{
		{"the project's key", fakeProjectKey, scope, fakeProjectKey},
		{"a project's key without the prefix of Permit's keys", otherKey, scope, otherKey},
		{
			"the environment's key", fakeProjectKey, "GET /v2/api-key/project-id-1/env-id-1",
			fakeEnvKey,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			const limit = 1000
			before := strings.Repeat("x", limit-len(tt.echoed)/2)
			after := `"` + strings.Repeat("y", limit)
			replies := map[string]string{
				scope: `{"project_id": "project-id-1", "environment_id": null}`,
				"POST /v2/projects/project-id-1/envs": `{"id": "env-id-1",
					"key": "gosdk-ci-1234-2-pinned", "project_id": "project-id-1"}`,
				tt.failed: before + tt.echoed + after,
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,
				r *http.Request,
			) {
				request := r.Method + " " + r.URL.Path
				if request == tt.failed {
					w.WriteHeader(http.StatusInternalServerError)
				}
				if _, err := io.WriteString(w, replies[request]); err != nil {
					t.Errorf("writing the reply to %s: %v", request, err)
				}
			}))
			t.Cleanup(server.Close)
			root := t.TempDir()
			linkScripts(t, root, "e2e-env.sh")
			writeExecutable(t, root, "args-stub", argsStub)
			for _, command := range []string{"awk", "curl", "head", "jq", "perl", "sed"} {
				linkFile(t, root, "stubs/"+command, filepath.Join(root, "args-stub"))
			}
			path := os.Getenv("PATH") //nolint:forbidigo // the stubs go before it
			log := filepath.Join(root, "args.log")

			run := runScript(t, root, []string{
				"PERMIT_E2E_PROJECT_KEY=" + tt.projectKey, "PERMIT_E2E_API_URL=" + server.URL,
				"GITHUB_RUN_ID=1234", "GITHUB_RUN_ATTEMPT=2",
				"GITHUB_ENV=" + filepath.Join(root, "github-env"),
				"NO_PROXY=127.0.0.1", "no_proxy=127.0.0.1",
				"PATH=" + filepath.Join(root, "stubs") + string(os.PathListSeparator) + path,
				"REAL_PATH=" + path, "ARGS_LOG=" + log,
			}, filepath.Join(root, ".github", "scripts", "e2e-env.sh"), "create", "pinned")

			want := "the reply of " + tt.failed + " was:\n" +
				(before + "[key]" + after)[:limit] + "\n"
			if run.exit != 2 || !strings.Contains(run.stdout, want) {
				t.Errorf("exit = %d, want 2 with %q; stdout:\n%s\nstderr:\n%s", run.exit, want,
					run.stdout, run.stderr)
			}
			args, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(args), tt.projectKey) ||
				strings.Contains(string(args), tt.echoed) {
				t.Errorf("a command got a key as an argument:\n%s", args)
			}
		})
	}
}

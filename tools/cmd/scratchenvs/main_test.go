package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	// fakeKey is the project's API key in every test; no output may show it.
	fakeKey = "permit_key_FAKEsweep"
	// envsPath is the route of the environments of the project of projectScope.
	envsPath = "/v2/projects/project-id-1/envs"
	// projectScope is the scope of a project-level key.
	projectScope = `{"organization_id": "org-1", "project_id": "project-id-1",
		"environment_id": null}`
	// pinnedKey is the key of the environment of the pinned leg of run 1234, attempt 2.
	pinnedKey = "gosdk-ci-1234-2-pinned"
	// injected is a reply body that would issue workflow commands if they were not stopped.
	injected = "::error::injected\n##[error]injected"
)

// start is the time of the fake clock when a test starts.
var start = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

// fakeClock is a clock whose sleep moves its time on at once and records the wait.
type fakeClock struct {
	mu    sync.Mutex
	at    time.Time
	waits []time.Duration
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *fakeClock) sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
	c.waits = append(c.waits, d)
	return nil
}

// fakeEnv is an environment of the fake.
type fakeEnv struct {
	ID        string `json:"id"`
	Key       string `json:"key"`
	CreatedAt string `json:"created_at"`
}

// answer is a scripted reply: a status, a body, and Retry-After and Location headers. Status 0
// closes the connection without a reply.
type answer struct {
	status                     int
	body, retryAfter, location string
}

// fakePermit stands in for the Permit API: it answers the scope of the key, lists, gets and
// deletes the environments of the project project-id-1, and records the requests.
type fakePermit struct {
	mu sync.Mutex
	// scope is the reply to GET /v2/api-key/scope.
	scope string
	envs  []fakeEnv
	// deleted holds the environments that a DELETE removed.
	deleted []fakeEnv
	// staleKey is how many more gets of a deleted environment's key still find it.
	staleKey int
	// scripted holds the replies that come first for a request, by its method and its path with
	// its query, such as "DELETE /v2/projects/project-id-1/envs/env-id-1".
	scripted map[string][]answer
	// listPage, when set, answers each page of the listing instead.
	listPage func(page int) []fakeEnv
	requests []string
	auths    []string
}

func newFake(envs ...fakeEnv) *fakePermit {
	return &fakePermit{scope: projectScope, envs: envs, scripted: map[string][]answer{}}
}

func (f *fakePermit) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	route := r.Method + " " + r.URL.RequestURI()
	f.requests = append(f.requests, route)
	f.auths = append(f.auths, r.Header.Get("Authorization"))
	if queue := f.scripted[route]; len(queue) > 0 {
		f.scripted[route] = queue[1:]
		write(w, queue[0])
		return
	}
	switch {
	case route == http.MethodGet+" /v2/api-key/scope":
		write(w, answer{status: http.StatusOK, body: f.scope})
	case r.Method == http.MethodGet && r.URL.Path == envsPath:
		write(w, f.page(r))
	case strings.HasPrefix(r.URL.Path, envsPath+"/"):
		write(w, f.one(r.Method, strings.TrimPrefix(r.URL.Path, envsPath+"/")))
	default:
		write(w, answer{status: http.StatusNotFound, body: `{"detail": "not found"}`})
	}
}

// page answers a page of the listing.
func (f *fakePermit) page(r *http.Request) answer {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	var envs []fakeEnv
	if f.listPage != nil {
		envs = f.listPage(page)
	} else {
		from := min(max(page-1, 0)*perPage, len(f.envs))
		envs = f.envs[from:min(from+perPage, len(f.envs))]
	}
	body, _ := json.Marshal(append([]fakeEnv{}, envs...))
	return answer{status: http.StatusOK, body: string(body)}
}

// one answers a get or a delete of the environment ref, an ID or a key.
func (f *fakePermit) one(method, ref string) answer {
	i := slices.IndexFunc(f.envs, func(e fakeEnv) bool { return e.ID == ref || e.Key == ref })
	switch {
	case method == http.MethodGet && i >= 0:
		body, _ := json.Marshal(f.envs[i])
		return answer{status: http.StatusOK, body: string(body)}
	case method == http.MethodGet && f.staleKey > 0 &&
		slices.ContainsFunc(f.deleted, func(e fakeEnv) bool { return e.Key == ref }):
		f.staleKey--
		return answer{status: http.StatusOK, body: `{"key": "` + ref + `"}`}
	case method == http.MethodDelete && i >= 0:
		f.deleted = append(f.deleted, f.envs[i])
		f.envs = slices.Delete(f.envs, i, i+1)
		return answer{status: http.StatusNoContent}
	}
	return answer{status: http.StatusNotFound, body: `{"detail": "not found"}`}
}

// keys returns the keys of the environments that the fake still has.
func (f *fakePermit) keys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var keys []string
	for _, env := range f.envs {
		keys = append(keys, env.Key)
	}
	return keys
}

// received returns the requests the fake received, and checks that each carried the key.
func (f *fakePermit) received(t *testing.T) []string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, auth := range f.auths {
		if auth != "Bearer "+fakeKey {
			t.Errorf("a request carried Authorization %q, want the key", auth)
		}
	}
	return slices.Clone(f.requests)
}

func write(w http.ResponseWriter, a answer) {
	if a.status == 0 {
		if hijacker, ok := w.(http.Hijacker); ok {
			if conn, _, err := hijacker.Hijack(); err == nil {
				_ = conn.Close()
			}
		}
		return
	}
	if a.retryAfter != "" {
		w.Header().Set("Retry-After", a.retryAfter)
	}
	if a.location != "" {
		w.Header().Set("Location", a.location)
	}
	w.WriteHeader(a.status)
	_, _ = w.Write([]byte(a.body))
}

// result is what a run of scratchenvs did.
type result struct {
	exit                    int
	stdout, summary, output string
	waits                   []time.Duration
}

// runTool runs scratchenvs with args against fake, with the settings of the pinned leg of run
// 1234, attempt 2, which vars overrides; an empty value unsets a setting. "{summary}" and
// "{output}" in args become the paths of files that result returns.
func runTool(t *testing.T, fake *fakePermit, vars map[string]string, args ...string) result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	dir := t.TempDir()
	summary, output := filepath.Join(dir, "summary"), filepath.Join(dir, "output")
	env := map[string]string{
		"PERMIT_E2E_PROJECT_KEY": fakeKey, "PERMIT_E2E_API_URL": server.URL,
		"GITHUB_RUN_ID": "1234", "GITHUB_RUN_ATTEMPT": "2",
		"PERMIT_E2E_ENV_KEY": pinnedKey, "PERMIT_E2E_ENV_ID": "env-id-1",
	}
	maps.Copy(env, vars)
	args = slices.Clone(args)
	for i, arg := range args {
		args[i] = strings.NewReplacer("{summary}", summary, "{output}", output).Replace(arg)
	}
	clock := &fakeClock{at: start}
	tokens := 0
	var stdout strings.Builder
	exit := run(t.Context(), args, &stdout, system{
		getenv:    func(name string) string { return env[name] },
		transport: server.Client().Transport,
		now:       clock.now,
		sleep:     clock.sleep,
		token: func() string {
			tokens++
			return "token" + strconv.Itoa(tokens)
		},
	})
	r := result{exit: exit, stdout: stdout.String(), waits: clock.waits}
	r.summary, r.output = readFile(t, summary), readFile(t, output)
	for _, text := range []string{r.stdout, r.summary, r.output} {
		if strings.Contains(text, fakeKey) {
			t.Errorf("scratchenvs printed the key:\n%s", text)
		}
	}
	if strings.Contains(strings.Join(commands(t, r.stdout), "\n"), "injected") {
		t.Errorf("a reply issued a workflow command:\n%s", r.stdout)
	}
	return r
}

// readFile returns the content of the file at path, or "" when there is none.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

// commands returns the lines of stdout that the runner would take as workflow commands, other
// than the stop and resume lines, and checks that scratchenvs stops commands first and resumes
// them at its end.
func commands(t *testing.T, stdout string) []string {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	if !strings.HasPrefix(lines[0], "::stop-commands::") {
		t.Errorf("the first line is %q, want a ::stop-commands:: line", lines[0])
	}
	var found []string
	stopped := ""
	for _, line := range lines {
		switch {
		case stopped != "" && line == "::"+stopped+"::":
			stopped = ""
		case stopped != "":
		case strings.HasPrefix(line, "::stop-commands::"):
			stopped = strings.TrimPrefix(line, "::stop-commands::")
		case strings.HasPrefix(line, "::") || strings.Contains(line, "##["):
			found = append(found, line)
		}
	}
	if stopped != "" {
		t.Errorf("the output ends with workflow commands stopped:\n%s", stdout)
	}
	return found
}

func TestRetryAfter(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  time.Duration
		ok    bool
	}{
		{"0", 0, true},
		{"7", 7 * time.Second, true},
		{start.Add(9 * time.Second).Format(http.TimeFormat), 9 * time.Second, true},
		{start.Add(-time.Hour).Format(http.TimeFormat), 0, true},
		{"", 0, false},
		{"-1", 0, false},
		{"1.5", 0, false},
		{"soon", 0, false},
	} {
		got, ok := retryAfter(tc.value, start)
		if got != tc.want || ok != tc.ok {
			t.Errorf("retryAfter(%q) = %s, %t; want %s, %t", tc.value, got, ok, tc.want, tc.ok)
		}
	}
}

func TestAPIURL(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"https://api.permit.io", "https://api.permit.io"},
		{"https://api.permit.io/", "https://api.permit.io"},
		{"http://127.0.0.1:8080", "http://127.0.0.1:8080"},
		{"http://[::1]:8080", "http://[::1]:8080"},
		{"http://localhost:8080", "http://localhost:8080"},
		{"", ""},
		{"https://api.permit.io/v2", ""},
		{"https://api.permit.io?x=1", ""},
		{"https://user@api.permit.io", ""},
		{"http://api.permit.io", ""},
		{"http://10.0.0.1", ""},
		{"ftp://127.0.0.1", ""},
		{"api.permit.io", ""},
	} {
		got, err := apiURL(tc.raw)
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("apiURL(%q) = %q, %v; want %q", tc.raw, got, err, tc.want)
		}
	}
}

func TestDidNotRun(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"no command", nil, "usage: scratchenvs {delete | sweep}"},
		{"another command", []string{"list"}, "usage: scratchenvs {delete | sweep}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFake()
			r := runTool(t, fake, nil, tc.args...)
			got := commands(t, r.stdout)
			if r.exit != exitDidNotRun || len(got) != 1 ||
				!strings.HasPrefix(got[0], "::error title=scratchenvs::"+tc.want) {
				t.Errorf("exit = %d, commands %q; want 2 and an error with %q", r.exit, got,
					tc.want)
			}
			if requests := fake.received(t); len(requests) != 0 {
				t.Errorf("scratchenvs sent %q", requests)
			}
		})
	}
}

func TestExcerpt(t *testing.T) {
	c := &client{out: &printer{redact: strings.NewReplacer()}}
	long := strings.Repeat("x", excerptLimit-1) + "é" + "tail"
	for _, tc := range []struct{ body, want string }{
		{"", ""},
		{"  two\r\nlines\t", "two lines"},
		{strings.Repeat("y", excerptLimit), strings.Repeat("y", excerptLimit)},
		{long, strings.Repeat("x", excerptLimit-1) + "..."},
	} {
		if got := c.excerpt(reply{body: []byte(tc.body)}); got != tc.want {
			t.Errorf("excerpt(%q) = %q, want %q", tc.body, got, tc.want)
		}
	}
}

func TestSleep(t *testing.T) {
	if err := sleep(t.Context(), time.Millisecond); err != nil {
		t.Errorf("sleep = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := sleep(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("sleep with an ended context = %v, want context.Canceled", err)
	}
	if a, b := randomToken(), randomToken(); len(a) != 32 || a == b {
		t.Errorf("randomToken = %q and %q, want two different 32-digit tokens", a, b)
	}
}

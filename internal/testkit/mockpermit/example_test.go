package mockpermit

import (
	"bytes"
	"errors"
	"flag"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// failedExampleRun makes the test binary run as that of a package whose tests pass while a server
// of StartExample found a problem, for TestExampleServersRunFailsTheRun.
var failedExampleRun = flag.Bool("failed-example-run", false,
	"run the tests through ExampleServers.Run with a problem found")

func TestMain(m *testing.M) {
	flag.Parse()
	if !*failedExampleRun {
		os.Exit(m.Run())
	}
	servers := StartExample()
	servers.API.report.Errorf("a problem")
	os.Exit(servers.Run(m))
}

// startExample starts the servers of StartExample and stops them when t ends, in case the test
// did not.
func startExample(t *testing.T) *ExampleServers {
	t.Helper()
	e := StartExample()
	t.Cleanup(e.API.srv.Close)
	t.Cleanup(e.PDP.srv.Close)
	return e
}

// TestStartExampleCollectsFailures checks that finish reports the failures of both servers, those
// of their requests and those found at the end, and fails a run that passed, and keeps the exit
// code of one that failed.
func TestStartExampleCollectsFailures(t *testing.T) {
	for code, want := range map[int]int{0: 1, 3: 3} {
		e := startExample(t)
		client := newClient(t)
		call{method: http.MethodPost, path: "/allowed", auth: []string{"bearer " + APIKey}}.send(t,
			client, e.PDP)
		call{method: http.MethodGet, path: "/v2//x"}.send(t, client, e.API)
		for _, s := range []*Server{e.API, e.PDP} {
			s.Handle("GET /unused", Reply{})
			s.FailRequests("GET /unused", http.StatusInternalServerError, 0)
		}

		var report strings.Builder
		if got := e.finish(&report, code); got != want {
			t.Errorf("finish(%d) = %d, want %d", code, got, want)
		}
		for _, failure := range []string{
			"mockpermit PDP: POST /allowed: the Authorization",
			"mockpermit API: GET /v2//x: the path has an empty",
			`mockpermit API: FailRequests("GET /unused", 500, 0) answered no request`,
			`mockpermit PDP: FailRequests("GET /unused", 500, 0) answered no request`,
		} {
			if !strings.Contains(report.String(), failure) {
				t.Errorf("finish(%d) wrote %q, want %q in it", code, report.String(), failure)
			}
		}
	}
}

func TestStartExampleRepliesStartOver(t *testing.T) {
	e := startExample(t)
	e.PDP.Handle("POST /allowed", Reply{Body: `{"allow":true}`}, Reply{Body: `{"allow":false}`})
	e.API.Handle("GET /v2/api-key/scope", Reply{})
	client := newClient(t)

	var bodies []string
	for range 3 {
		bodies = append(bodies, call{method: http.MethodPost, path: "/allowed"}.send(t, client,
			e.PDP).body)
	}

	if want := `{"allow":true} {"allow":false} {"allow":true}`; strings.Join(bodies, " ") != want {
		t.Errorf("the replies were %q, want %s", bodies, want)
	}
	var report strings.Builder
	if code := e.finish(&report, 0); code != 0 || report.String() != "" {
		t.Errorf("finish() = %d and wrote %q, want 0 and nothing: an unused reply is no failure "+
			"for Examples", code, report.String())
	}
}

// TestExampleServersRunFailsTheRun runs this test binary again with failedExampleRun: Run must make
// it exit 1, though its tests pass, and write the problem to standard error.
func TestExampleServersRunFailsTheRun(t *testing.T) {
	run := exec.CommandContext(t.Context(), os.Args[0], "-failed-example-run", "-test.run=^$")
	var stdout, stderr bytes.Buffer
	run.Stdout, run.Stderr = &stdout, &stderr
	err := run.Run()

	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Errorf("the test binary returned %v, want exit status 1", err)
	}
	if out := stdout.String(); !strings.Contains(out, "PASS\n") {
		t.Errorf("the test binary wrote %q to standard output; want the run to pass, so that "+
			"only the servers fail it", out)
	}
	want := "a problem\nFAIL: the mockpermit servers of the Examples failed the run; " +
		"problems found: 1\n"
	if !strings.Contains(stderr.String(), want) {
		t.Errorf("the test binary wrote %q to standard error, want %q", stderr.String(), want)
	}
}

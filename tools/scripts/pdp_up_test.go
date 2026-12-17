package scripts

import (
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// dockerStub stands in for docker. It appends its arguments and the PDP's settings in its
// environment to the file STUB_LOG names, and acts by its first arguments:
//
//   - pull, image inspect and run succeed, and image inspect prints a digest;
//   - container inspect prints STUB_STATE;
//   - logs prints a PDP's log with the lines of two health checks and a line that looks like a
//     workflow command;
//   - rm prints STUB_RM to standard error and fails when it is set.
const dockerStub = `#!/bin/sh
printf '%s|PDP_API_KEY=%s|PDP_CONTROL_PLANE=%s\n' "$*" "${PDP_API_KEY-unset}" \
	"${PDP_CONTROL_PLANE-unset}" >>"$STUB_LOG"
case "$1 $2" in
"pull "*) echo "pulled" ;;
"image inspect") echo "permitio/pdp-v2@sha256:0123456789abcdef" ;;
"run "*) echo "0123456789ab" ;;
"container inspect") echo "$STUB_STATE" ;;
"logs "*)
	echo 'INFO: the PDP started'
	echo 'INFO: 127.0.0.1:50000 - "GET /healthy HTTP/1.1" 200 OK'
	echo '::warning::a line of the PDP'
	echo 'INFO: 127.0.0.1:50001 - "GET /ready HTTP/1.1" 200 OK'
	echo 'INFO: the policy is synced'
	;;
"rm "*)
	if [ -n "$STUB_RM" ]; then
		echo "$STUB_RM" >&2
		exit 1
	fi
	echo permit-e2e-pdp
	;;
*) exit 99 ;;
esac
`

// pinnedImage is the image the tests start, with a digest.
const pinnedImage = "permitio/pdp-v2:0.9.16@sha256:" +
	"e3cf30794ec2d256636b4714641df46e51ee58a3f1f0d24c606e214e0bf8669a"

// runPDPUp runs pdp-up.sh with args and the stub docker first on PATH: with the pinned image,
// the environment's key, an API URL and vars replacing or adding to that. It returns the result
// and what the stub logged, and fails the test when the output or docker's command line shows the
// environment's key.
func runPDPUp(t *testing.T, vars map[string]string, args ...string) (scriptResult, string) {
	t.Helper()
	root, bin := t.TempDir(), t.TempDir()
	linkScripts(t, root, "pdp-up.sh")
	writeExecutable(t, bin, "docker", dockerStub)
	log := filepath.Join(bin, "docker.log")

	result := runLinked(t, root, environ(map[string]string{
		"PATH": pathWith(bin), "STUB_LOG": log, "STUB_STATE": "running", "STUB_RM": "",
		"PDP_IMAGE": pinnedImage, "PDP_PORT": "", "PDP_HEALTH_TIMEOUT": "",
		"PERMIT_E2E_ENV_API_KEY": fakeEnvKey, "PERMIT_E2E_API_URL": "https://api.example.test",
	}, loopbackEnv, vars), "pdp-up.sh", args...)

	assertNoSecret(t, result)
	docker := readFile(t, log)
	for line := range strings.Lines(docker) {
		arguments, _, _ := strings.Cut(line, "|")
		assertNoKey(t, "docker's command line", arguments)
	}
	return result, docker
}

// startHealth starts a stand-in PDP whose /healthy answers as answer does, given how many times
// it has been asked, this time included. It returns its port.
func startHealth(t *testing.T, answer func(w http.ResponseWriter, r *http.Request, asked int64),
) string {
	t.Helper()
	var asked atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthy" {
			t.Errorf("the PDP was asked %s, want /healthy", r.URL.Path)
		}
		answer(w, r, asked.Add(1))
	}))
	t.Cleanup(server.Close)
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

// TestPDPUp checks that up starts the image with the environment's key passed by name, on the
// loopback address only, prints the digest it resolved to, and waits until /healthy answers 200.
func TestPDPUp(t *testing.T) {
	t.Parallel()
	port := startHealth(t, func(w http.ResponseWriter, _ *http.Request, asked int64) {
		if asked == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})

	result, docker := runPDPUp(t, map[string]string{"PDP_PORT": port}, "up")

	result.check(t, 0,
		"pdp-up: "+pinnedImage+" resolved to permitio/pdp-v2@sha256:0123456789abcdef\n",
		"pdp-up: http://127.0.0.1:"+port+"/healthy answered 200 after ")
	wantRun := "run --detach --name permit-e2e-pdp --publish 127.0.0.1:" + port +
		":7000 --env PDP_API_KEY --env PDP_CONTROL_PLANE " + pinnedImage + "|PDP_API_KEY=" +
		fakeEnvKey + "|PDP_CONTROL_PLANE=https://api.example.test\n"
	if !strings.HasPrefix(docker, "pull --quiet "+pinnedImage+"|") ||
		!strings.Contains(docker, wantRun) {
		t.Errorf("docker was run with:\n%s\nwant a pull, and the line %q", docker, wantRun)
	}
}

// TestPDPUpStopped checks that up fails at once when the container stops running, and the
// settings that it takes when they are not set: the PDP listens on 127.0.0.1:7766, the port of the
// SDK's default PDP URL, and has 300 seconds to become healthy.
func TestPDPUpStopped(t *testing.T) {
	t.Parallel()

	result, docker := runPDPUp(t, map[string]string{"STUB_STATE": "exited"}, "up")

	result.check(t, 2,
		"pdp-up: waiting up to 300 seconds for http://127.0.0.1:7766/healthy to answer 200\n",
		"::error title=PDP::the PDP container permit-e2e-pdp is exited, not running")
	if want := " --publish 127.0.0.1:7766:7000 "; !strings.Contains(docker, want) {
		t.Errorf("docker was run with:\n%s\nwant %q", docker, want)
	}
}

// TestPDPUpBoundedByTime checks that the wait for /healthy ends once PDP_HEALTH_TIMEOUT seconds
// have passed, however many tries that is, and also when the PDP never answers: not before, and
// at most the two seconds that bash's whole-second clock may add and one try of 5 seconds after.
func TestPDPUpBoundedByTime(t *testing.T) {
	t.Parallel()
	const timeout = time.Second
	for name, hangs := range map[string]bool{"unhealthy": false, "hanging": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var first atomic.Pointer[time.Time]
			port := startHealth(t, func(w http.ResponseWriter, r *http.Request, _ int64) {
				now := time.Now()
				first.CompareAndSwap(nil, &now)
				if hangs {
					<-r.Context().Done()
					return
				}
				w.WriteHeader(http.StatusServiceUnavailable)
			})
			start := time.Now()

			result, _ := runPDPUp(t, map[string]string{
				"PDP_PORT": port, "PDP_HEALTH_TIMEOUT": "1",
			}, "up")
			end := time.Now()

			result.check(t, 2, "::error title=PDP::http://127.0.0.1:"+port+"/healthy did not "+
				"answer 200 within 1 seconds")
			if first.Load() == nil {
				t.Fatal("up never asked /healthy")
			}
			if took := end.Sub(start); took < timeout {
				t.Errorf("up took %s, want at least the %s of PDP_HEALTH_TIMEOUT", took, timeout)
			}
			if waited, limit := end.Sub(*first.Load()), timeout+7*time.Second; waited > limit {
				t.Errorf("up waited %s after its first try, want at most %s", waited, limit)
			}
		})
	}
}

// TestPDPLogs checks that logs prints the PDP's log without the lines of the health checks,
// with workflow commands stopped.
func TestPDPLogs(t *testing.T) {
	t.Parallel()

	result, docker := runPDPUp(t, nil, "logs")

	result.check(t, 0)
	stopped, after := splitStopped(t, result.stdout)
	const want = "pdp-up: the log of permit-e2e-pdp, without the lines of the health checks:\n" +
		"INFO: the PDP started\n::warning::a line of the PDP\nINFO: the policy is synced\n"
	if stopped != want || after != "" || !strings.HasPrefix(docker, "logs permit-e2e-pdp|") {
		t.Errorf("printed:\n%s\nwant:\n%s\nfrom docker logs permit-e2e-pdp, not:\n%s",
			result.stdout, want, docker)
	}
}

// TestPDPDown checks that down removes the container, and passes when there is none.
func TestPDPDown(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, rm string
		exit     int
		want     string
	}{
		{name: "removed", want: "pdp-up: removed permit-e2e-pdp\n"},
		{
			name: "no container",
			rm:   "Error response from daemon: No such container: permit-e2e-pdp",
			want: "pdp-up: permit-e2e-pdp does not exist, so there is nothing to remove\n",
		},
		{
			name: "docker fails", exit: 2, rm: "permission denied",
			want: "::error title=PDP::docker rm --force permit-e2e-pdp failed\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result, docker := runPDPUp(t, map[string]string{"STUB_RM": tt.rm}, "down")

			result.check(t, tt.exit, tt.want)
			if !strings.HasPrefix(docker, "rm --force permit-e2e-pdp|") {
				t.Errorf("docker was run with:\n%s\nwant rm --force permit-e2e-pdp", docker)
			}
		})
	}
}

// TestPDPUpDidNotRun checks the arguments and settings without which pdp-up.sh does not run, and
// that it starts no container then.
func TestPDPUpDidNotRun(t *testing.T) {
	t.Parallel()
	up := []string{"up"}
	for _, tt := range []struct {
		name string
		args []string
		vars map[string]string
		want string
	}{
		{name: "no command", want: "usage: pdp-up.sh {up | logs | down}\n"},
		{name: "two commands", args: []string{"up", "down"}, want: "usage: pdp-up.sh"},
		{name: "another command", args: []string{"start"}, want: "usage: pdp-up.sh"},
		{
			name: "no key", args: up, vars: map[string]string{"PERMIT_E2E_ENV_API_KEY": ""},
			want: "PERMIT_E2E_ENV_API_KEY is not set; e2e-env.sh create exports it\n",
		},
		{
			name: "no API URL", args: up, vars: map[string]string{"PERMIT_E2E_API_URL": ""},
			want: "PERMIT_E2E_API_URL is not set; ci.yml sets it to the URL of the Permit API",
		},
		{
			name: "an image with an option", args: up,
			vars: map[string]string{"PDP_IMAGE": "permitio/pdp-v2 --privileged"},
			want: "PDP_IMAGE is not an image reference",
		},
		{
			name: "a port that is not a number", args: up,
			vars: map[string]string{"PDP_PORT": "77a"},
			want: "PDP_PORT is not a port number",
		},
		{
			name: "a timeout that is not a number", args: up,
			vars: map[string]string{"PDP_HEALTH_TIMEOUT": "5m"},
			want: "PDP_HEALTH_TIMEOUT is not a number of seconds",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result, docker := runPDPUp(t, tt.vars, tt.args...)

			result.check(t, 2, "::error title=PDP::"+tt.want)
			if docker != "" {
				t.Errorf("docker was run with:\n%s", docker)
			}
		})
	}
}

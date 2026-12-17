// Command scratchenvs deletes the scratch environments that CI creates in the Permit project of
// the end-to-end tests, and sweeps up the ones that runs left behind.
//
// Usage:
//
//	scratchenvs delete -leg leg [-summary file]
//	scratchenvs sweep -older-than-hours n [-delete] [-summary file] [-github-output file]
//
// delete deletes the scratch environment of one leg of a CI run, gosdk-ci-<run>-<attempt>-<leg>,
// where GITHUB_RUN_ID and GITHUB_RUN_ATTEMPT give the run and its attempt; the jobs of
// .github/workflows/ci.yml run it in their last step. It does nothing when PERMIT_E2E_PROJECT_KEY
// or PERMIT_E2E_ENV_KEY is empty: the leg created no environment, as .github/scripts/e2e-env.sh
// create writes PERMIT_E2E_ENV_KEY to GITHUB_ENV before it sends the create. A
// PERMIT_E2E_ENV_KEY that names another environment is reported, and that environment is left
// alone. delete deletes the environment by the ID in PERMIT_E2E_ENV_ID once a get of that ID
// shows the environment's key, and by its key when there is no such ID or the ID answers 404.
//
// sweep lists the environments of the project and picks those whose key matches sweepKey: the
// form above, or that form followed by -<name>, the form of the environments that the scenarios
// of tools/e2e create. Of those, it picks the ones older than -older-than-hours, at least 1, so
// that it never picks the environment of a run that is still going. It lists them and deletes
// nothing, unless -delete is given and SCRATCH_ENV_SWEEP is delete; then it deletes each one as
// delete does. It never touches another key: the CI of other repositories shares the project.
// Once its command line parses, it writes mode and exit to the -github-output file, and found,
// deleted and failed once it listed the environments, as name=value lines for GITHUB_OUTPUT, and
// its report, with the ID, the creation time and the result of each environment it picked, to
// the -summary file.
//
// An environment is gone once a get of its ID and a get of its key both answer 404; the API may
// find a deleted environment by its key for a while. While either finds it, scratchenvs deletes
// it again, after a wait that starts at 2 seconds and doubles up to 30, for at most 3 minutes an
// environment. A request that gets no reply, or a reply with status 408, 429, 500, 502, 503 or
// 504, is sent again after the wait that its Retry-After header asks for, at most a minute, and
// never sooner than a backoff that starts at 2 seconds and doubles up to 30, while the time limit
// allows another try; each request times out after 30 seconds. An environment that may still
// exist gets a ::warning:: annotation and a line in the -summary file, with what the API
// answered; the log shows the start of each reply that was not what a request needed.
//
// Both commands read the project's API key from PERMIT_E2E_PROJECT_KEY, and the project from the
// key's scope, GET /v2/api-key/scope, which must name a project and no environment.
// PERMIT_E2E_API_URL is the URL of the Permit API: https, or http to a loopback address. The key
// is sent only in the Authorization header, scratchenvs follows no redirect, and it never prints
// the key or writes it to a file. Its output runs with workflow commands stopped by a
// ::stop-commands:: line; only its own annotations, whose text holds fixed words, checked values,
// statuses and the errors of requests that got no reply, are printed with them on.
//
// Exit codes:
//
//	0  delete: the environment is gone, or the leg created none; sweep: every environment it
//	   picked is gone, or it only listed them
//	1  an environment may still exist
//	2  scratchenvs did not run: the command line or a setting is wrong, the key's scope cannot be
//	   read or is not a project's, the environments cannot be listed, or the summary or the
//	   outputs cannot be written
//
// Build it before use, because go run reports every non-zero exit as 1:
//
//	go -C tools build -o ../bin/scratchenvs ./cmd/scratchenvs
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

const (
	exitGone      = 0
	exitLeft      = 1
	exitDidNotRun = 2
)

var (
	// sweepKey matches the key of a scratch environment of this repository's CI, and nothing
	// else: gosdk-ci-<run>-<attempt>-<leg>, which e2e-env.sh creates, or that key followed by
	// -<name>, which the scenarios of tools/e2e create, with the bounds of NewPrefix and Key in
	// tools/e2e/framework. The CI of other repositories shares the project, so the pattern is
	// anchored at both ends and each part is bounded.
	sweepKey = regexp.MustCompile(
		`^gosdk-ci-[0-9]{1,20}-[0-9]{1,20}-[a-z][a-z0-9]{0,15}(?:-[a-z0-9][a-z0-9-]{0,63})?$`)
	// legPattern matches the leg of a CI job, such as pinned.
	legPattern = regexp.MustCompile(`^[a-z][a-z0-9]{0,15}$`)
	// numberPattern matches a run ID or a run attempt.
	numberPattern = regexp.MustCompile(`^[0-9]{1,20}$`)
	// idPattern matches the ID of a project or an environment.
	idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

// system is what scratchenvs uses from the machine it runs on: its environment, the transport
// that carries its requests, its clock, and the source of the tokens that stop workflow commands.
type system struct {
	getenv    func(string) string
	transport http.RoundTripper
	now       func() time.Time
	sleep     func(ctx context.Context, d time.Duration) error
	token     func() string
}

func main() {
	sys := system{
		getenv:    os.Getenv, //nolint:forbidigo // scratchenvs reads its key from the environment.
		transport: http.DefaultTransport,
		now:       time.Now,
		sleep:     sleep,
		token:     randomToken,
	}
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, sys))
}

// run runs the command of args, and returns the exit code.
func run(ctx context.Context, args []string, stdout io.Writer, sys system) int {
	out := &printer{w: stdout, token: sys.token, redact: strings.NewReplacer()}
	if key := sys.getenv("PERMIT_E2E_PROJECT_KEY"); key != "" {
		out.redact = strings.NewReplacer(key, "[key]")
	}
	out.stop()
	defer out.resume()
	if len(args) == 0 {
		return out.didNotRun("usage: scratchenvs {delete | sweep} [flags]")
	}
	switch args[0] {
	case "delete":
		return runDelete(ctx, args[1:], out, sys)
	case "sweep":
		return runSweep(ctx, args[1:], out, sys)
	}
	return out.didNotRun("usage: scratchenvs {delete | sweep} [flags]")
}

// newClient returns a client of the API at PERMIT_E2E_API_URL with the key key.
func newClient(key string, out *printer, sys system) (*client, error) {
	base, err := apiURL(sys.getenv("PERMIT_E2E_API_URL"))
	if err != nil {
		return nil, err
	}
	return &client{
		base: base, key: key, out: out, now: sys.now, sleep: sys.sleep,
		http: &http.Client{
			Transport: sys.transport,
			Timeout:   requestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// apiURL returns the scheme and host of raw, the URL of the Permit API, or an error when it is
// not an https URL of a host, or an http URL of a loopback address, without a path.
func apiURL(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("PERMIT_E2E_API_URL is not set; ci.yml sets it to the URL of the " +
			"Permit API")
	}
	u, err := url.Parse(raw)
	bad := errors.New("PERMIT_E2E_API_URL is not an https URL of a host, or an http URL of a " +
		"loopback address, without a path")
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		strings.Trim(u.Path, "/") != "" {
		return "", bad
	}
	switch u.Scheme {
	case "https":
	case "http":
		host := u.Hostname()
		if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return "", bad
		}
	default:
		return "", bad
	}
	return u.Scheme + "://" + u.Host, nil
}

// newFlags returns a flag set named name that writes its usage to out, with its workflow
// commands stopped.
func newFlags(name string, out *printer) *flag.FlagSet {
	flags := flag.NewFlagSet("scratchenvs "+name, flag.ContinueOnError)
	flags.SetOutput(out.w)
	return flags
}

// printer prints the output of scratchenvs with workflow commands stopped, and resumes them only
// to print an annotation. It writes the summary and the outputs too.
type printer struct {
	w io.Writer
	// token returns a new random token for a ::stop-commands:: line.
	token func() string
	// stopped is the token that stopped workflow commands, or "" while they run.
	stopped string
	// redact hides the project's API key in everything printed or written to a file.
	redact *strings.Replacer
}

// stop stops workflow commands with a new token.
func (p *printer) stop() {
	p.stopped = p.token()
	fmt.Fprintf(p.w, "::stop-commands::%s\n", p.stopped)
}

// resume resumes workflow commands when they are stopped.
func (p *printer) resume() {
	if p.stopped != "" {
		fmt.Fprintf(p.w, "::%s::\n", p.stopped)
		p.stopped = ""
	}
}

// logf prints a line of the log.
func (p *printer) logf(format string, args ...any) {
	fmt.Fprintf(p.w, "scratchenvs: %s\n", p.redact.Replace(fmt.Sprintf(format, args...)))
}

// annotate prints a workflow command such as ::warning title=t::message, with commands resumed
// for that line only. message must hold fixed words and checked values only.
func (p *printer) annotate(level, title, message string) {
	p.resume()
	escaped := strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(
		p.redact.Replace(message))
	fmt.Fprintf(p.w, "::%s title=%s::%s\n", level, title, escaped)
	p.stop()
}

// appendFile appends text to the file at path, which the runner gives as GITHUB_STEP_SUMMARY or
// GITHUB_OUTPUT.
func (p *printer) appendFile(path, text string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(p.redact.Replace(text))
	return errors.Join(err, f.Close())
}

// didNotRun prints why scratchenvs did not run as an error annotation, and returns exitDidNotRun.
func (p *printer) didNotRun(message string) int {
	p.annotate("error", "scratchenvs", message)
	return exitDidNotRun
}

// sleep waits for d, or until ctx ends.
func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// randomToken returns 16 random bytes in hex.
func randomToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand.Read never returns an error.
	return hex.EncodeToString(b)
}

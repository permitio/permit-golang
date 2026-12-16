package leak

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/permitio/permit-golang/v2/internal/testkit/faketb"
)

// thisPackage is the import path of this package, as stacks name its functions.
const thisPackage = "github.com/permitio/permit-golang/v2/internal/testkit/leak"

// TestCheck checks what Check reports when a test ends, on the fake time of a synctest bubble: a
// goroutine that still runs after the grace period, once it has passed, and neither one that ends
// within it nor one that ran before Check.
func TestCheck(t *testing.T) {
	for name, tt := range map[string]struct {
		before, after time.Duration // how long a goroutine started before or after Check runs
		want          bool
	}{
		"still running":  {after: grace + time.Second, want: true},
		"stops in time":  {after: grace - time.Second},
		"started before": {before: grace + time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				defer time.Sleep(2 * grace) // the goroutines of a bubble must end before it
				ft := faketb.New(t)
				go time.Sleep(tt.before)
				Check(ft)
				go time.Sleep(tt.after)

				start := time.Now()
				ft.End()
				elapsed, errs := time.Since(start), ft.Take()

				if !tt.want {
					if len(errs) != 0 {
						t.Errorf("Check reported %q, want nothing", errs)
					}
					return
				}
				if len(errs) != 1 || elapsed < grace {
					t.Fatalf("Check reported %q after %v, want one error after %v", errs, elapsed,
						grace)
				}
				for _, want := range []string{
					"leak: 1 goroutines that the test started still run 5s after it ended:\n\n" +
						"goroutine ",
					"time.Sleep(",
					"created by " + thisPackage + ".TestCheck.",
				} {
					if !strings.Contains(errs[0], want) {
						t.Errorf("Check reported %q, want it to contain %q", errs[0], want)
					}
				}
			})
		})
	}
}

// TestCheckPassesAClosedServer is how a wire test uses Check: first, so that its check runs after
// the server is closed and the client's connections are closed.
func TestCheckPassesAClosedServer(t *testing.T) {
	Check(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(srv.Close)
	client := &http.Client{Transport: &http.Transport{}}
	t.Cleanup(client.CloseIdleConnections)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
}

// TestGoroutinesGrowsItsBuffer counts only the goroutines it starts, by the "created by" line of
// their stacks: another goroutine can start or exit between two calls of goroutines().
func TestGoroutinesGrowsItsBuffer(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	const started = 100
	for range started {
		go func() { <-release }()
	}
	after, err := goroutines()
	if err != nil {
		t.Fatal(err)
	}
	mine := 0
	for _, stack := range after {
		if strings.Contains(stack, "\ncreated by "+thisPackage+".TestGoroutinesGrowsItsBuffer ") {
			mine++
		}
	}
	if mine != started {
		t.Errorf("goroutines() found %d goroutines created by this test after it started %d",
			mine, started)
	}
	for id, stack := range after {
		if !strings.HasPrefix(stack, fmt.Sprintf("goroutine %d [", id)) {
			t.Errorf("goroutines()[%d] = %q, want the stack of goroutine %d", id, stack, id)
		}
	}
}

func TestParseStacks(t *testing.T) {
	first := "goroutine 1 [running]:\nmain.main()\n\t/src/main.go:5 +0x1d"
	second := "goroutine 22 [chan receive, 2 minutes]:\nmain.wait()\n\t/src/main.go:9 +0x2a\n" +
		"created by main.main in goroutine 1\n\t/src/main.go:6 +0x3b"
	got, err := parseStacks(first + "\n\n" + second + "\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1] != first || got[22] != second {
		t.Errorf("parseStacks() = %v, want goroutines 1 and 22", got)
	}
}

func TestParseStacksRejectsAnUnknownFormat(t *testing.T) {
	for _, dump := range []string{
		"",
		"thread 1 [running]:\nmain.main()",
		"goroutine 1 [running]:\nmain.main()\n\ngoroutine one [running]:\nmain.f()",
	} {
		if got, err := parseStacks(dump); err == nil ||
			!strings.Contains(err.Error(), "does not start with \"goroutine <ID> \"") {
			t.Errorf("parseStacks(%q) = %v, %v, want an error about the stack's first line", dump,
				got, err)
		}
	}
}

package framework

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// textOf is the text of err, and "" for nil.
func textOf(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestNewPrefix(t *testing.T) {
	p, err := NewPrefix("1234", "2", "cloud")
	if err != nil || p != "gosdk-ci-1234-2-cloud" {
		t.Fatalf("NewPrefix = %q, %v; want gosdk-ci-1234-2-cloud", p, err)
	}
	if got := p.Key("user-1"); got != "gosdk-ci-1234-2-cloud-user-1" {
		t.Errorf("Key(user-1) = %q", got)
	}
	for _, tc := range []struct{ run, attempt, leg, want string }{
		{"", "1", "cloud", `the run "" is not a decimal number`},
		{"12a", "1", "cloud", `the run "12a"`},
		{"123456789012345678901", "1", "cloud", "the run"},
		{"1", "", "cloud", `the attempt "" is not a decimal number`},
		{"1", "-1", "cloud", `the attempt "-1"`},
		{"1", "1", "", `the leg ""`},
		{"1", "1", "Cloud", `the leg "Cloud"`},
		{"1", "1", "1cloud", `the leg "1cloud"`},
		{"1", "1", "cloud-a", `the leg "cloud-a"`},
		{"1", "1", "abcdefghijklmnopq", "the leg"},
	} {
		if _, err := NewPrefix(tc.run, tc.attempt, tc.leg); err == nil ||
			!strings.Contains(err.Error(), tc.want) {
			t.Errorf("NewPrefix(%q, %q, %q) returned %v, want an error with %q", tc.run,
				tc.attempt, tc.leg, err, tc.want)
		}
	}
	if p, err := NewPrefix("0", "1", "abcdefghijklmnop"); err != nil || len(p) != 29 {
		t.Errorf("a leg of 16 characters: NewPrefix = %q, %v", p, err)
	}
}

func TestPrefixKeyPanics(t *testing.T) {
	for _, bad := range []string{"", "User", "-user", "a_b", strings.Repeat("a", 65)} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Key(%q) did not panic", bad)
				}
			}()
			Prefix("gosdk-ci-1-1-cloud").Key(bad)
		}()
	}
	if got := Prefix("p").Key(strings.Repeat("a", 64)); len(got) != 66 {
		t.Errorf("a name of 64 characters gives the key %q", got)
	}
}

// TestPoll checks that Poll tries until it is done, until a try fails, or until its timeout, which
// neither a long interval nor a slow try stretches and after which no try starts.
func TestPoll(t *testing.T) {
	boom := errors.New("boom")
	after := func(n int, err error) func(context.Context, int) (bool, error) {
		return func(_ context.Context, try int) (bool, error) { return try == n, err }
	}
	for _, tc := range []struct {
		name              string
		timeout, interval time.Duration
		try               func(ctx context.Context, try int) (bool, error)
		tries             int
		elapsed           time.Duration
		is                error
		err               string
	}{
		{
			"done on the third try", time.Minute, time.Second, after(3, nil), 3,
			2 * time.Second, nil, "",
		},
		{"a try that fails", time.Minute, time.Second, after(1, boom), 1, 0, boom, "boom"},
		{
			"never done", 30 * time.Second, 10 * time.Second, after(0, nil), 3,
			30 * time.Second, nil, "framework: not done after 30s (3 tries)",
		},
		{
			"an interval past the timeout", 30 * time.Second, time.Hour, after(0, nil), 1,
			30 * time.Second, nil, "framework: not done after 30s (1 tries)",
		},
		{
			"a try that waits for its context", 20 * time.Second, time.Hour,
			func(ctx context.Context, _ int) (bool, error) {
				<-ctx.Done()
				return false, ctx.Err()
			}, 1, 20 * time.Second, context.DeadlineExceeded,
			"framework: not done after 20s (1 tries): context deadline exceeded",
		},
	} {
		synctest.Test(t, func(t *testing.T) {
			start, tries := time.Now(), 0
			err := Poll(
				t.Context(),
				tc.timeout,
				tc.interval,
				func(ctx context.Context) (bool, error) {
					tries++
					return tc.try(ctx, tries)
				},
			)
			if textOf(err) != tc.err || tc.is != nil && !errors.Is(err, tc.is) {
				t.Errorf("%s: Poll returned %v, want %q", tc.name, err, tc.err)
			}
			if elapsed := time.Since(start); tries != tc.tries || elapsed != tc.elapsed {
				t.Errorf("%s: Poll took %d tries and %s, want %d and %s", tc.name, tries, elapsed,
					tc.tries, tc.elapsed)
			}
		})
	}
	ended, end := context.WithCancel(t.Context())
	end()
	if err := Poll(ended, time.Hour, time.Hour, func(context.Context) (bool, error) {
		return false, nil
	}); !errors.Is(err, context.Canceled) {
		t.Errorf("Poll with an ended context returned %v", err)
	}
}

func TestNewAPIErrors(t *testing.T) {
	client := &http.Client{}
	for _, tc := range []struct{ url, key, want string }{
		{"://x", "k", "the API URL"},
		{"ftp://example.com", "k", "is not an http or https URL"},
		{"https://", "k", "is not an http or https URL"},
		{"https://example.com?a=1", "k", "has a query"},
		{"https://example.com#f", "k", "has a query"},
		{"https://u@example.com", "k", "has a query, a fragment or a user"},
		{"https://example.com", "", "needs an API key"},
	} {
		if _, err := NewAPI(tc.url, tc.key, client); err == nil ||
			!strings.Contains(err.Error(), tc.want) {
			t.Errorf("NewAPI(%q, %q) returned %v, want an error with %q", tc.url, tc.key, err,
				tc.want)
		}
	}
	if _, err := NewAPI("https://example.com", "k", nil); err == nil {
		t.Error("NewAPI without a client returned no error")
	}
	if _, err := NewAPI("http://example.com/base", "k", client); err != nil {
		t.Errorf("NewAPI of a URL with a path: %v", err)
	}
}

// exchange is a request that a test server received.
type exchange struct {
	method, path, auth, accept, contentType, body string
}

// reply writes the reply of a test server to a request.
type reply func(w http.ResponseWriter)

// script is a test server that answers each request with the next of its replies, and records
// the requests.
type script struct {
	mu       sync.Mutex
	replies  []reply
	received []exchange
}

func (s *script) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.received = append(s.received, exchange{
		r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Accept"),
		r.Header.Get("Content-Type"), string(body),
	})
	if len(s.replies) == 0 {
		http.Error(w, "no reply left", http.StatusTeapot)
		return
	}
	next := s.replies[0]
	s.replies = s.replies[1:]
	next(w)
}

// requests returns the requests that s received. A client can see a closed connection before the
// handler that closed it returns.
func (s *script) requests() []exchange {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.received)
}

// answer returns a reply of status with header and body.
func answer(status int, body string, header ...string) reply {
	return func(w http.ResponseWriter) {
		for i := 0; i+1 < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// newScripted returns an API of a test server that answers with replies, and records each wait
// of the API in waits instead of waiting.
func newScripted(t *testing.T, replies ...reply) (*API, *script,
	*[]time.Duration,
) {
	t.Helper()
	s := &script{replies: replies}
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	api, err := NewAPI(server.URL, "permit_key_FAKEapi", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	waits := &[]time.Duration{}
	api.sleep = func(ctx context.Context, d time.Duration) error {
		*waits = append(*waits, d)
		return ctx.Err()
	}
	api.jitter = func() float64 { return 0.5 }
	api.interval = time.Millisecond
	return api, s, waits
}

func TestAPIDo(t *testing.T) {
	api, s, _ := newScripted(t, answer(201, `{"id": "e1"}`), answer(200, `ok`))
	reply, err := api.Do(t.Context(), Request{
		Method: "POST", Path: "/v2/a%2Fb",
		Body: map[string]string{"key": "k"},
	})
	if err != nil || reply.Status != 201 || string(reply.Body) != `{"id": "e1"}` {
		t.Errorf("Do = %+v, %v", reply, err)
	}
	if _, err := api.Do(t.Context(), Request{Method: "GET", Path: "/v2/x"}); err != nil {
		t.Fatal(err)
	}
	want := []exchange{
		{
			"POST", "/v2/a/b", "Bearer permit_key_FAKEapi", "application/json", "application/json",
			`{"key":"k"}`,
		},
		{"GET", "/v2/x", "Bearer permit_key_FAKEapi", "application/json", "", ""},
	}
	if !slices.Equal(s.received, want) {
		t.Errorf("the server received %+v, want %+v", s.received, want)
	}
	if _, err := api.Do(t.Context(), Request{
		Method: "POST", Path: "/x",
		Body: func() {},
	}); err == nil || !strings.Contains(err.Error(), "encoding the body") {
		t.Errorf("Do of a body that JSON cannot encode returned %v", err)
	}
	if _, err := api.Do(t.Context(), Request{Method: "BAD METHOD", Path: "/x"}); err == nil {
		t.Error("Do of a request that cannot be built returned no error")
	}
}

// hangUp is a reply that closes the connection without an answer.
func hangUp(w http.ResponseWriter) {
	if hijacker, ok := w.(http.Hijacker); ok {
		if conn, _, err := hijacker.Hijack(); err == nil {
			_ = conn.Close()
		}
	}
}

// TestAPIDoRetries checks which requests Do sends again, each with its body, how long it waits
// before that, and what it returns in the end: after no reply, a 408, 500, 502, 503 or 504, and a
// 429; but a POST, on which the API may have acted, only after a 408 and a 429. The requests whose
// connection closes are PUTs, which the HTTP transport, unlike a GET, never resends itself.
func TestAPIDoRetries(t *testing.T) {
	const ms = time.Millisecond
	tenTimes := func(r reply) []reply {
		return slices.Repeat([]reply{r}, 10)
	}
	// Each wait is half of the backoff and, as the jitter is one half, half of the other half.
	nineWaits := []time.Duration{
		750 * ms, 1500 * ms, 3000 * ms, 6000 * ms, 12000 * ms, 22500 * ms, 22500 * ms, 22500 * ms,
		22500 * ms,
	}
	inAnHour := time.Now().Add(time.Hour).UTC().Format(http.TimeFormat)
	for _, tc := range []struct {
		name, method string
		replies      []reply
		status       int
		err          string
		waits        []time.Duration
	}{
		{
			"every failure that it retries", "PUT",
			[]reply{
				hangUp, answer(408, ""), answer(500, ""), answer(502, "", "Retry-After", "3"),
				answer(503, ""), answer(504, ""), answer(429, ""), answer(201, ""),
			},
			201, "",
			[]time.Duration{
				750 * ms, 1500 * ms, 3000 * ms, 3000 * ms, 6000 * ms, 12000 * ms, 22500 * ms,
			},
		},
		{
			"waits that the API asks for, of at most 30 seconds", "DELETE",
			[]reply{
				answer(429, "", "Retry-After", "2"), answer(429, "", "Retry-After", "nonsense"),
				answer(429, "", "Retry-After", "120"), answer(429, "", "Retry-After", inAnHour),
				answer(200, ""),
			},
			200, "",
			[]time.Duration{2000 * ms, 750 * ms, 30000 * ms, 30000 * ms},
		},
		{
			"429s without end", "GET", tenTimes(answer(429, "")), 429,
			"framework: GET /v2/x: still 429 after 10 attempts", nineWaits,
		},
		{
			"503s without end", "GET", tenTimes(answer(503, "")), 503,
			"framework: GET /v2/x: still 503 after 10 attempts", nineWaits,
		},
		{
			"no reply without end", "PUT", tenTimes(hangUp), 0,
			"framework: PUT /v2/x: no reply after 10 attempts: ", nineWaits,
		},
		{
			"a POST without a reply", "POST",
			[]reply{hangUp},
			0,
			"framework: POST /v2/x: no reply, and a POST is not sent again: ", nil,
		},
		{"a POST answered 500", "POST", []reply{answer(500, "")}, 500, "", nil},
		{"a POST answered 503", "POST", []reply{answer(503, "")}, 503, "", nil},
		{
			"a POST answered 408 and 429", "POST",
			[]reply{answer(408, ""), answer(429, ""), answer(200, "")},
			200, "",
			[]time.Duration{750 * ms, 1500 * ms},
		},
		{"a GET answered 400", "GET", []reply{answer(400, "")}, 400, "", nil},
		{"a GET answered 404", "GET", []reply{answer(404, "")}, 404, "", nil},
		{"a GET answered 409", "GET", []reply{answer(409, "")}, 409, "", nil},
		{"a GET answered 501", "GET", []reply{answer(501, "")}, 501, "", nil},
		{"a GET answered 505", "GET", []reply{answer(505, "")}, 505, "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, s, waits := newScripted(t, tc.replies...)
			reply, err := api.Do(t.Context(), Request{Method: tc.method, Path: "/v2/x", Body: "b"})
			if reply.Status != tc.status || (err == nil) != (tc.err == "") ||
				!strings.HasPrefix(textOf(err), tc.err) {
				t.Errorf("Do = %+v, %v; want the status %d and the error %q", reply, err, tc.status,
					tc.err)
			}
			if !slices.Equal(*waits, tc.waits) {
				t.Errorf("the waits were %v, want %v", *waits, tc.waits)
			}
			received := s.requests()
			if len(received) != len(tc.replies) {
				t.Errorf("Do sent %d requests, want %d", len(received), len(tc.replies))
			}
			for _, got := range received {
				if got.method != tc.method || got.body != `"b"` {
					t.Errorf("an attempt sent %+v, want the %s with its body", got, tc.method)
				}
			}
		})
	}
}

// TestAPIDoOutlastsAMinuteOf429s checks that the waits of Do add up to more than a minute when the
// API answers each attempt with 429 and no Retry-After, as the Permit API does while a window of
// its rate limits is full, even with the shortest waits that the jitter gives.
func TestAPIDoOutlastsAMinuteOf429s(t *testing.T) {
	api, _, waits := newScripted(t,
		slices.Repeat([]reply{answer(429, "")}, defaultRetry.Attempts)...)
	api.jitter = func() float64 { return 0 }
	if _, err := api.Do(t.Context(), Request{Method: "GET", Path: "/v2/x"}); err == nil {
		t.Error("Do of an API that answers 429 without end returned no error")
	}
	var waited time.Duration
	for _, wait := range *waits {
		waited += wait
	}
	if waited <= time.Minute {
		t.Errorf("Do waited %s, want more than a minute", waited)
	}
}

// TestAPIDoStopsWithItsContext checks that Do sends nothing once its context has ended, and stops
// when the context ends while it waits to send a request again.
func TestAPIDoStopsWithItsContext(t *testing.T) {
	r := Request{Method: "PUT", Path: "/v2/x"}
	ended, end := context.WithCancel(t.Context())
	end()
	api, s, waits := newScripted(t)
	if _, err := api.Do(ended, r); !errors.Is(err, context.Canceled) ||
		len(s.requests()) != 0 || len(*waits) != 0 {
		t.Errorf("Do whose context has ended returned %v after %d requests and %d waits, want the "+
			"context's error at once", err, len(s.requests()), len(*waits))
	}
	for want, first := range map[string]reply{
		"PUT /v2/x: waiting to retry a 429":    answer(429, ""),
		"PUT /v2/x: waiting to retry no reply": hangUp,
	} {
		api, s, _ := newScripted(t, first, answer(200, ""))
		api.sleep = func(context.Context, time.Duration) error { return context.DeadlineExceeded }
		if _, err := api.Do(t.Context(), r); !errors.Is(err, context.DeadlineExceeded) ||
			!strings.Contains(err.Error(), want) || len(s.requests()) != 1 {
			t.Errorf("Do whose wait ends returned %v after %d requests, want %q after one", err,
				len(s.requests()), want)
		}
	}
}

func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		value string
		want  time.Duration
		ok    bool
	}{
		{"0", 0, true},
		{"7", 7 * time.Second, true},
		{"Thu, 15 Oct 2026 12:00:09 GMT", 9 * time.Second, true},
		{"Thu, 15 Oct 2026 11:00:00 GMT", 0, true},
		{"", 0, false},
		{"-1", 0, false},
		{"soon", 0, false},
	} {
		got, ok := retryAfter(tc.value, now)
		if got != tc.want || ok != tc.ok {
			t.Errorf("retryAfter(%q) = %s, %t; want %s, %t", tc.value, got, ok, tc.want, tc.ok)
		}
	}
}

// TestAPICall checks that Call decodes a reply of a status of 2xx, and returns an error with the
// status and the first 300 bytes of the body of any other, and that of a request without a reply.
func TestAPICall(t *testing.T) {
	long := strings.Repeat("x", 400)
	for _, tc := range []struct {
		status    int
		body, err string
	}{
		{299, "", ""},
		{302, "", "framework: PUT /v2/x answered 302: "},
		{422, long, "framework: PUT /v2/x answered 422: " + long[:300] + "..."},
		{501, long[:300], "framework: PUT /v2/x answered 501: " + long[:300]},
	} {
		api, _, _ := newScripted(t, answer(tc.status, tc.body))
		err := api.Call(t.Context(), Request{Method: "PUT", Path: "/v2/x"}, nil)
		if textOf(err) != tc.err {
			t.Errorf("Call of a %d returned %v, want %q", tc.status, err, tc.err)
		}
	}
	var out struct {
		ID string `json:"id"`
	}
	api, _, _ := newScripted(t, answer(200, `{"id": "e1"}`), answer(200, "not json"), hangUp)
	r := Request{Method: "POST", Path: "/v2/x"}
	if err := api.Call(t.Context(), r, &out); err != nil || out.ID != "e1" {
		t.Errorf("Call returned %v and decoded %+v, want the ID e1", err, out)
	}
	for _, want := range []string{"decoding the reply", "no reply"} {
		if err := api.Call(t.Context(), r, &out); !strings.Contains(textOf(err), want) {
			t.Errorf("Call returned %v, want an error with %q", err, want)
		}
	}
}

// TestRemover checks that a removal, with the identity of the object in its path or in its body,
// is done once the API answers 200, 204 or 404, and fails otherwise.
func TestRemover(t *testing.T) {
	api, s, _ := newScripted(t, answer(200, ""), answer(204, ""), answer(404, ""),
		answer(409, "in use"), answer(204, ""))
	for i, want := range []string{"", "", "", "framework: DELETE /v2/x/1 answered 409: in use"} {
		err := api.Remover("/v2/x/1")(t.Context())
		if textOf(err) != want {
			t.Errorf("the removal %d returned %v, want %q", i, err, want)
		}
	}
	body := map[string]string{"user": "u1"}
	if err := api.RemoverWithBody("/v2/x", body)(t.Context()); err != nil {
		t.Errorf("a removal with a body returned %v", err)
	}
	const key = "Bearer permit_key_FAKEapi"
	inPath := exchange{"DELETE", "/v2/x/1", key, "application/json", "", ""}
	want := []exchange{
		inPath, inPath, inPath, inPath,
		{"DELETE", "/v2/x", key, "application/json", "application/json", `{"user":"u1"}`},
	}
	if got := s.requests(); !slices.Equal(got, want) {
		t.Errorf("the removals sent %+v, want %+v", got, want)
	}
	api.sleep = func(context.Context, time.Duration) error { return context.DeadlineExceeded }
	s.replies = []reply{hangUp}
	if err := api.Remover("/v2/x/1")(t.Context()); err == nil {
		t.Error("a removal without a reply returned no error")
	}
}

// TestChecksOfAbsence checks that the check of an object by its own route, and the one by a list,
// pass only once the object is gone, and fail on a reply that does not tell whether it is.
func TestChecksOfAbsence(t *testing.T) {
	const path = "/v2/x?user=u1"
	absence := func(api *API, timeout time.Duration) func(context.Context) error {
		return api.Absence(path, timeout)
	}
	unlisted := func(api *API, timeout time.Duration) func(context.Context) error {
		return api.Unlisted(path, timeout, func(body []byte) (bool, error) {
			if string(body) == "not a list" {
				return false, errors.New("decoding the list: no")
			}
			return strings.Contains(string(body), `"u1"`), nil
		})
	}
	for _, tc := range []struct {
		name    string
		check   func(api *API, timeout time.Duration) func(context.Context) error
		replies []reply
		err     string
	}{
		{
			"an object that goes away", absence,
			[]reply{answer(200, ""), answer(200, ""), answer(404, "")},
			"",
		},
		{
			"an object that may not be read", absence,
			[]reply{answer(403, "no")},
			"framework: GET " + path + " answered 403: no",
		},
		{
			"an object that leaves the list", unlisted,
			[]reply{answer(200, `["u1", "u2"]`), answer(200, `["u2"]`)},
			"",
		},
		{
			"a list that is gone", unlisted,
			[]reply{answer(404, "")},
			"",
		},
		{
			"a list that may not be read", unlisted,
			[]reply{answer(403, "no")},
			"framework: GET " + path + " answered 403: no",
		},
		{
			"a list without a body", unlisted,
			[]reply{answer(204, "")},
			"framework: GET " + path + " answered 204: ",
		},
		{
			"a reply that is not a list", unlisted,
			[]reply{answer(200, "not a list")},
			"framework: GET " + path + ": decoding the list: no",
		},
	} {
		api, s, _ := newScripted(t, tc.replies...)
		err := tc.check(api, time.Minute)(t.Context())
		if textOf(err) != tc.err {
			t.Errorf("%s: the check returned %v, want %q", tc.name, err, tc.err)
		}
		want := slices.Repeat([]exchange{{
			"GET", "/v2/x", "Bearer permit_key_FAKEapi", "application/json", "", "",
		}}, len(tc.replies))
		if got := s.requests(); !slices.Equal(got, want) {
			t.Errorf("%s: the check sent %+v, want %d GETs", tc.name, got, len(want))
		}
	}
	for _, check := range []func(*API, time.Duration) func(context.Context) error{
		absence, unlisted,
	} {
		api, _, _ := newScripted(t, answer(200, `["u1"]`))
		api.interval = time.Hour
		const want = "framework: not done after 50ms (1 tries)"
		if err := check(api, 50*time.Millisecond)(t.Context()); err == nil ||
			!strings.HasPrefix(err.Error(), want) {
			t.Errorf("the check of an object that stays returned %v, want %q", err, want)
		}
		api, _, _ = newScripted(t, hangUp)
		api.sleep = func(context.Context, time.Duration) error { return context.DeadlineExceeded }
		if err := check(api, time.Minute)(t.Context()); err == nil {
			t.Error("a check without a reply returned no error")
		}
	}
}

func TestLedger(t *testing.T) {
	var order []string
	failing := map[string]error{}
	step := func(what string) func(context.Context) error {
		return func(context.Context) error {
			order = append(order, what)
			return failing[what]
		}
	}
	var l Ledger
	if err := l.Reconcile(); err != nil || l.Counts() != (Counts{}) {
		t.Errorf("an empty ledger: %v, %v", err, l.Counts())
	}
	boom := errors.New("boom")
	failing["remove b"], failing["verify c"] = boom, boom
	for _, name := range []string{"a", "b", "c"} {
		l.Register(name, step("remove "+name), step("verify "+name))
	}
	err := l.Teardown(t.Context())
	if err == nil || !strings.Contains(err.Error(), "removing b: boom") ||
		!strings.Contains(err.Error(), "checking that c is gone: boom") {
		t.Errorf("Teardown returned %v", err)
	}
	wantOrder := []string{"remove c", "verify c", "remove b", "remove a", "verify a"}
	if !slices.Equal(order, wantOrder) {
		t.Errorf("Teardown ran %v, want %v", order, wantOrder)
	}
	if got := l.Counts(); got != (Counts{Registered: 3, Completed: 2, Verified: 1}) {
		t.Errorf("Counts = %v", got)
	}
	err = l.Reconcile()
	want := "the ledger does not reconcile, registered=3 completed=2 verified=1: " +
		"b (not removed), c (removed, not checked to be gone)"
	if err == nil || err.Error() != want {
		t.Errorf("Reconcile = %v, want %q", err, want)
	}
	order = nil
	clear(failing)
	l.Register("b2", step("remove b2"), step("verify b2"))
	if err := l.Teardown(t.Context()); err != nil {
		t.Errorf("a second Teardown, with what failed fixed: %v", err)
	}
	wantOrder = []string{"remove b2", "verify b2", "verify c", "remove b", "verify b"}
	if !slices.Equal(order, wantOrder) {
		t.Errorf("a second Teardown ran %v, want %v", order, wantOrder)
	}
	if err := l.Reconcile(); err != nil {
		t.Errorf("Reconcile after the teardown completed: %v", err)
	}
	if got := l.Counts().String(); got != "registered=4 completed=4 verified=4" {
		t.Errorf("Counts().String() = %q", got)
	}
}

// TestLedgerChecksBeforeTheNextRemoval tears down one ledger that holds an environment and a user
// in it, whose removal does nothing. Once the environment is deleted, the user reads as gone, as
// every object of a deleted environment does, so the user must be checked before that.
func TestLedgerChecksBeforeTheNextRemoval(t *testing.T) {
	var order []string
	environment := true
	var l Ledger
	l.Register("environment e", func(context.Context) error {
		order = append(order, "remove e")
		environment = false
		return nil
	}, func(context.Context) error {
		order = append(order, "verify e")
		return nil
	})
	l.Register("user u", func(context.Context) error {
		order = append(order, "remove u")
		return nil
	}, func(context.Context) error {
		order = append(order, "verify u")
		if environment {
			return errors.New("still there")
		}
		return nil
	})
	err := l.Teardown(t.Context())
	if want := "checking that user u is gone: still there"; err == nil || err.Error() != want {
		t.Errorf("Teardown returned %v, want %q", err, want)
	}
	wantOrder := []string{"remove u", "verify u", "remove e", "verify e"}
	if !slices.Equal(order, wantOrder) {
		t.Errorf("Teardown ran %v, want %v", order, wantOrder)
	}
	want := "the ledger does not reconcile, registered=2 completed=2 verified=1: " +
		"user u (removed, not checked to be gone)"
	if err := l.Reconcile(); err == nil || err.Error() != want {
		t.Errorf("Reconcile = %v, want %q", err, want)
	}
}

func TestReadKeys(t *testing.T) {
	dir := t.TempDir()
	write := func(content string) string {
		path := filepath.Join(dir, "keys.yaml")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for content, want := range map[string]bool{
		"organization_key: true\n":             true,
		"# a comment\norganization_key: false": false,
	} {
		if keys, err := ReadKeys(write(content)); err != nil || keys.OrganizationKey != want {
			t.Errorf("ReadKeys(%q) = %+v, %v", content, keys, err)
		}
	}
	for content, wantErr := range map[string]string{
		"":                                 "parsing",
		"organization_key: maybe\n":        "parsing",
		"organization_key: true\nextra: 1": "field extra not found",
		"# nothing set\n{}":                "does not set organization_key",
	} {
		if _, err := ReadKeys(write(content)); err == nil ||
			!strings.Contains(err.Error(), wantErr) {
			t.Errorf("ReadKeys(%q) returned %v, want an error with %q", content, err, wantErr)
		}
	}
	if _, err := ReadKeys(filepath.Join(dir, "none.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ReadKeys of a missing file returned %v", err)
	}
}

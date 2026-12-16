package permit

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/redact"
	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
)

// testObject is the model of the replies of the test-only operations.
type testObject struct {
	Key string `json:"key"`
	N   int    `json:"n,omitempty"`
}

// The test-only operations of the transport tests.
var (
	opGet = rest.Op{
		ID: "test_get", Method: http.MethodGet, Route: rest.TestPrefix + "objects/{object_id}",
		Idempotent: true, KeyLevel: rest.EnvironmentLevel, ResponseModel: "TestObject",
	}
	opList = rest.Op{
		ID: "test_list", Method: http.MethodGet, Route: rest.TestPrefix + "objects",
		Idempotent: true, KeyLevel: rest.EnvironmentLevel, MaxPerPage: 100,
		ResponseModel: "TestObject",
	}
	opCreate = rest.Op{
		ID: "test_create", Method: http.MethodPost, Route: rest.TestPrefix + "objects",
		KeyLevel: rest.EnvironmentLevel, RequestModel: "TestObject", ResponseModel: "TestObject",
	}
	opFire = rest.Op{
		ID: "test_fire", Method: http.MethodPost, Route: rest.TestPrefix + "fire",
		KeyLevel: rest.EnvironmentLevel,
	}
	opDeleteSelf = rest.Op{
		ID: "test_delete_self", Method: http.MethodDelete,
		Route:      rest.TestPrefix + "objects/{object_id}",
		Idempotent: true, DeleteSelf: true, KeyLevel: rest.EnvironmentLevel,
	}
	opFact = rest.Op{
		ID: "test_fact", Method: http.MethodGet,
		Route:      rest.TestPrefix + "v2/facts/{proj_id}/{env_id}/fact",
		Idempotent: true, Facts: true, KeyLevel: rest.EnvironmentLevel,
		ResponseModel: "TestObject",
	}
	opSigning = rest.Op{
		ID: "test_signing", Method: http.MethodPost, Route: rest.TestPrefix + "signing",
		KeyLevel: rest.EnvironmentLevel, SensitiveBodyFields: []string{"signing_value"},
		ReplyCredentials: []string{"issued_value"}, ResponseModel: "TestObject",
	}
	opUnnamed = rest.Op{
		ID: "test_unnamed", Method: http.MethodGet, Route: rest.TestPrefix + "unnamed",
		Idempotent: true, KeyLevel: rest.EnvironmentLevel,
	}
)

// testOps are the test-only operations that the transport tests register.
var testOps = []rest.Op{
	opGet, opList, opCreate, opFire, opDeleteSelf, opFact, opSigning, opUnnamed,
}

// route returns the route of op as mockpermit.Server.Handle takes it.
func route(op rest.Op) string { return op.Method + " " + op.Route }

// wireClient returns a test client with testOps whose URLs point at api and pdp, with
// mockpermit's API key and opts.
func wireClient(t *testing.T, api, pdp *mockpermit.Server, opts ...Option) *Client {
	t.Helper()
	clearEnv(t)
	base := []Option{
		WithAPIKey(mockpermit.APIKey), WithAPIURL(api.URL), WithPDPURL(pdp.URL),
	}
	return newTestClient(t, append(base, opts...), testOps...)
}

// urlClient returns a test client with testOps and the API key given whose URLs both point at
// url.
func urlClient(t *testing.T, key, url string, opts ...Option) *Client {
	t.Helper()
	clearEnv(t)
	base := []Option{WithAPIKey(key), WithAPIURL(url), WithPDPURL(url)}
	return newTestClient(t, append(base, opts...), testOps...)
}

// get returns the request of opGet for the object key.
func get(key string) request {
	return request{op: opGet.ID, target: apiTarget, params: []string{key}}
}

// issueRequest is the request of opSigning, whose reply holds a credential under issued_value,
// its ReplyCredentials.
var issueRequest = request{op: opSigning.ID, target: apiTarget}

// mustError returns err as a *Error, and fails the test when it is not one.
func mustError(t *testing.T, err error) *Error {
	t.Helper()
	e, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("the call returned %v (%T), want a *Error", err, err)
	}
	return e
}

// isNilResult reports whether v, the result of a call, is a nil pointer, as a call that fails
// returns.
func isNilResult(v any) bool {
	p := reflect.ValueOf(v)
	return p.Kind() == reflect.Pointer && p.IsNil()
}

// TestRepliesAfterWhiteSpace checks that white space before the value of a reply, which JSON
// allows, does not hide the object or the list that it holds.
func TestRepliesAfterWhiteSpace(t *testing.T) {
	const space = " \r\n\t"
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	api.Handle(route(opGet), mockpermit.Reply{Body: space + `{"key":"b"}`})
	api.Handle(route(opList), mockpermit.Reply{Body: space + `[{"key":"b"}]`})
	c := wireClient(t, api, pdp)
	want := testObject{Key: "b"}
	got, err := do[testObject](t.Context(), c, get("b"))
	if err != nil || *got != want {
		t.Errorf("do returned %v, %v; want %v", got, err, want)
	}
	list, err := doList[testObject](t.Context(), c, request{op: opList.ID, target: apiTarget},
		arrayShape)
	if err != nil || !slices.Equal(list.Data, []testObject{want}) {
		t.Errorf("doList returned %v, %v; want a list of %v", list.Data, err, want)
	}
}

// TestDecodeErrorsWithoutAModel checks the text of a decode error for an operation that names
// no model: of an empty body, and of a list whose call names no shape, which no body fits.
func TestDecodeErrorsWithoutAModel(t *testing.T) {
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	api.Handle(route(opUnnamed), mockpermit.Reply{}, mockpermit.Reply{Body: "[]"})
	c := wireClient(t, api, pdp)
	r := request{op: opUnnamed.ID, target: apiTarget}
	_, err := do[testObject](t.Context(), c, r)
	want := "the reply is not a valid JSON object"
	if e := mustError(t, err); !strings.HasSuffix(e.Error(), want) {
		t.Errorf("do returned %v, want %q", err, want)
	}
	_, err = doList[testObject](t.Context(), c, r, 0)
	want = "the reply is not a valid list of items"
	if e := mustError(t, err); !strings.HasSuffix(e.Error(), want) {
		t.Errorf("doList returned %v, want %q", err, want)
	}
}

// replyTransport is an http.RoundTripper that answers every request with status and a text body,
// without a connection, so that a test can give a client the URL of the cloud PDP and send
// nothing out. It records the host of each request.
type replyTransport struct {
	status int
	body   string

	mu    sync.Mutex
	hosts []string
}

func (rt *replyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		_, err := io.Copy(io.Discard, req.Body)
		if closeErr := req.Body.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return nil, err
		}
	}
	rt.mu.Lock()
	rt.hosts = append(rt.hosts, req.URL.Host)
	rt.mu.Unlock()
	return &http.Response{
		StatusCode:    rt.status,
		Header:        http.Header{"Content-Type": {"text/plain"}},
		Body:          io.NopCloser(strings.NewReader(rt.body)),
		ContentLength: int64(len(rt.body)),
		Request:       req,
	}, nil
}

// TestErrorHints checks the Hint of the error of a reply: a 401 or a 403 of a PDP other than the
// cloud PDP, and a 501 of the cloud PDP, at any case of its host, have their hint, which the text
// of the error ends with; another status, the cloud PDP's 401, and every reply of the API have
// none. The client's transport answers without a connection, so that the PDP URL can be the
// cloud PDP's.
func TestErrorHints(t *testing.T) {
	const cloudPDP = "https://cloudpdp.api.permit.io"
	for _, tc := range []struct {
		name   string
		pdpURL string
		target target
		status int
		want   string
	}{
		{"a 401 of the PDP container", codeURL, pdpTarget, 401, hintPDPKey},
		{"a 403 of the PDP container", codeURL, pdpTarget, 403, hintPDPKey},
		{"a 400 of the PDP container", codeURL, pdpTarget, 400, ""},
		{"a 501 of the PDP container", codeURL, pdpTarget, 501, ""},
		{"a 401 of the API", codeURL, apiTarget, 401, ""},
		{"a 501 of the cloud PDP", cloudPDP, pdpTarget, 501, hintCloudPDPPolicy},
		{
			"a 501 of the cloud PDP at another case of its host",
			"HTTP://CloudPDP.api.permit.io.:443/x", pdpTarget, 501, hintCloudPDPPolicy,
		},
		{"a 401 of the cloud PDP", cloudPDP, pdpTarget, 401, ""},
		{"a 500 of the cloud PDP", cloudPDP, pdpTarget, 500, ""},
		{"a 501 of the API with the cloud PDP", cloudPDP, apiTarget, 501, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := &replyTransport{status: tc.status, body: "rejected"}
			key := canary.Key("hint")
			c := urlClient(t, key, codeURL, WithPDPURL(tc.pdpURL), WithRetry(RetryPolicy{}),
				WithHTTPClient(&http.Client{Transport: rt}))
			r := get("a")
			r.target = tc.target

			_, err := do[testObject](t.Context(), c, r)

			e := mustError(t, err)
			if e.Hint != tc.want {
				t.Errorf("Hint = %q, want %q", e.Hint, tc.want)
			}
			want := "permit: test_get: GET /__test/objects/{object_id}: status " +
				strconv.Itoa(tc.status)
			if tc.want != "" {
				want += ": " + tc.want
			}
			if e.Error() != want {
				t.Errorf("Error() = %q, want %q", e.Error(), want)
			}
			scanner := canary.NewScanner(key)
			_, _ = scanner.Write([]byte(e.Error()))
			scanner.Check(t)
			to := codeURL
			if tc.target == pdpTarget {
				to = tc.pdpURL
			}
			sentTo, parseErr := url.Parse(to)
			if parseErr != nil {
				t.Fatal(parseErr)
			}
			if len(rt.hosts) != 1 || rt.hosts[0] != sentTo.Host {
				t.Errorf("the transport got the requests to %q, want one to %s", rt.hosts,
					sentTo.Host)
			}
		})
	}
}

// TestDoOfADeleteSelfOperationKeepsNotFound checks that a call that reads a value gets
// ErrNotFound for a 404 also from a DeleteSelf operation: it has no value to return for it. The
// error is the reply's, not one of decoding the reply's body as a value.
func TestDoOfADeleteSelfOperationKeepsNotFound(t *testing.T) {
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	api.Handle(route(opDeleteSelf), mockpermit.Reply{
		Status: http.StatusNotFound,
		Body:   `{"error_code":"NOT_FOUND","title":"Not Found","message":"no such object"}`,
	})
	got, err := do[testObject](t.Context(), wireClient(t, api, pdp),
		request{op: opDeleteSelf.ID, target: apiTarget, params: []string{"a"}})
	if got != nil || !errors.Is(err, ErrNotFound) {
		t.Fatalf("do returned %v, %v; want ErrNotFound", got, err)
	}
	if e := mustError(t, err); e.Code != "NOT_FOUND" || e.Err != nil {
		t.Errorf("do returned %#v, want the 404 with what its body says", e)
	}
}

// countingTransport counts the requests that a client sends through it, and fails each.
type countingTransport struct {
	requests atomic.Int32
}

func (c *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	c.requests.Add(1)
	return nil, errors.New("countingTransport sends nothing")
}

// TestCallsThatSendNothing checks the calls that fail before a request: one whose parameters do not
// fill the route, one whose body cannot be JSON, one of an operation that the registry does not
// hold, and one that names no server. TestEveryKeyInThePath checks the parameters that no escaping
// keeps in one segment of the path.
func TestCallsThatSendNothing(t *testing.T) {
	counter := &countingTransport{}
	c := urlClient(t, canary.Key("nothing"), codeURL,
		WithHTTPClient(&http.Client{Transport: counter}))
	for _, tc := range []struct {
		name       string
		r          request
		wantText   string
		wantConfig bool
	}{
		{
			"a missing parameter",
			request{op: opGet.ID, target: apiTarget},
			"permit: test_get: the route \"/__test/objects/{object_id}\" has 1 placeholders, " +
				"and 0 values fill them", false,
		},
		{
			"a body that cannot be JSON",
			request{op: opCreate.ID, target: apiTarget, body: math.NaN()},
			"permit: invalid configuration: test_create: the request body cannot be written as " +
				"JSON: json: unsupported value: NaN", true,
		},
		{
			"an unknown operation",
			request{op: "test_nothing", target: apiTarget},
			"permit: the operation test_nothing is not in the client's operation registry", false,
		},
		{
			"no server",
			request{op: opFire.ID},
			"permit: test_fire: the call names no server to send its request to", false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := do[testObject](t.Context(), c, tc.r)
			if err == nil || err.Error() != tc.wantText {
				t.Errorf("do returned %v, want %q", err, tc.wantText)
			}
			if got := errors.Is(err, ErrInvalidConfig); got != tc.wantConfig {
				t.Errorf("errors.Is(err, ErrInvalidConfig) = %t, want %t", got, tc.wantConfig)
			}
			if _, ok := errors.AsType[*Error](err); ok {
				t.Errorf("do returned a *Error, %v, for a call that sent no request", err)
			}
		})
	}
	if n := counter.requests.Load(); n != 0 {
		t.Errorf("the calls sent %d requests, want none", n)
	}
}

// TestTimeoutOfACall checks when a call ends whose reply takes 10 seconds: at the deadline of its
// context when it has one, whatever the timeouts of the client; and otherwise after the API
// timeout for a call to the API and for a facts call through the PDP container, which sends it on
// to the API, and after the PDP timeout for any other call to the PDP. A call that ends before its
// reply returns a *Error without a status that matches context.DeadlineExceeded.
func TestTimeoutOfACall(t *testing.T) {
	const short, slow, long = time.Second, 10 * time.Second, time.Minute
	shortAPI := []Option{WithAPITimeout(short), WithPDPTimeout(long)}
	shortPDP := []Option{WithAPITimeout(long), WithPDPTimeout(short)}
	toAPI, toPDP := get("a"), get("a")
	toPDP.target = pdpTarget
	factToPDP := request{op: opFact.ID, target: pdpTarget}
	for _, tc := range []struct {
		name string
		opts []Option
		r    request
		// deadline is how long after its start the context of the call ends, or 0 for never.
		deadline time.Duration
		// want is how long the call takes.
		want time.Duration
	}{
		{"the API with a short API timeout", shortAPI, toAPI, 0, short},
		{"the API with a short PDP timeout", shortPDP, toAPI, 0, slow},
		{"the PDP with a short PDP timeout", shortPDP, toPDP, 0, short},
		{"the PDP with a short API timeout", shortAPI, toPDP, 0, slow},
		{"a fact through the PDP with a short API timeout", shortAPI, factToPDP, 0, short},
		{"a fact through the PDP with a short PDP timeout", shortPDP, factToPDP, 0, slow},
		{"a deadline after a short timeout", shortAPI, toAPI, long, slow},
		{"a deadline before a long timeout", shortPDP, toAPI, short, short},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply := replyOK
			reply.delay = slow
			c, _ := scriptedClient(t, []step{reply}, tc.opts...)
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				if tc.deadline != 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tc.deadline)
					defer cancel()
				}
				start := time.Now()
				_, err := do[testObject](ctx, c, tc.r)
				checkElapsed(t, start, tc.want)
				if tc.want == slow {
					if err != nil {
						t.Errorf("the call returned %v, want the reply", err)
					}
					return
				}
				if e := mustError(t, err); !errors.Is(err, context.DeadlineExceeded) ||
					e.StatusCode != 0 {
					t.Errorf("the call returned %v, want an error that matches "+
						"context.DeadlineExceeded, without a status", err)
				}
			})
		})
	}
}

// TestCutReply checks a reply whose body ends before its Content-Length: a *Error with the
// reply's status and the cause.
func TestCutReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, buf, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = buf.WriteString("HTTP/1.1 404 Not Found\r\nContent-Length: 100\r\n\r\n{")
		_ = buf.Flush()
	}))
	t.Cleanup(srv.Close)
	_, err := do[testObject](t.Context(), urlClient(t, canary.Key("cut"), srv.URL,
		WithRetry(RetryPolicy{})), get("a"))
	e := mustError(t, err)
	if e.StatusCode != http.StatusNotFound || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("do returned %v with the status %d, want the 404 and an unexpected EOF", err,
			e.StatusCode)
	}
}

// debugLog returns a logger that writes slog's JSON lines at Debug to a buffer that is safe for
// concurrent use, and a function that returns what it holds.
func debugLog() (*slog.Logger, func() []byte) {
	var (
		mu  sync.Mutex
		out bytes.Buffer
	)
	w := writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return out.Write(p)
	})
	logger := slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return logger, func() []byte {
		mu.Lock()
		defer mu.Unlock()
		return bytes.Clone(out.Bytes())
	}
}

// writerFunc is an io.Writer that calls itself.
type writerFunc func(p []byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// TestDebugLineForEachAttempt checks the Debug line of each attempt: the route template, never
// the path with its parameters; the status, 0 without a reply; the attempt; the duration; and
// the error of an attempt that failed, with the credentials replaced. The error of a request
// without a reply, whose cause names its URL, does not name the object either. The clients send
// each request once; TestRetryDebugLines checks the lines of a call that retries.
func TestDebugLineForEachAttempt(t *testing.T) {
	logger, logged := debugLog()
	once := WithRetry(RetryPolicy{})
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	api.Handle(route(opGet),
		mockpermit.Reply{Body: `{"key":"a"}`},
		mockpermit.Reply{Status: 500, Body: `{"message":"refused ` + mockpermit.APIKey + `"}`},
	)
	c := wireClient(t, api, pdp, WithLogger(logger), once)
	if _, err := do[testObject](t.Context(), c, get("alice")); err != nil {
		t.Fatal(err)
	}
	if _, err := do[testObject](t.Context(), c, get("alice")); err == nil {
		t.Fatal("the 500 gave no error")
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	offline := urlClient(t, canary.Key("debugoffline"), gone.URL, WithLogger(logger), once)
	_, err := do[testObject](t.Context(), offline, get("alice"))
	if e := mustError(t, err); e.StatusCode != 0 {
		t.Errorf("a closed server gave %v, want an error without a status", err)
	}

	lines := jsonLines(t, logged())
	if len(lines) != 3 {
		t.Fatalf("the client wrote %d lines, want one for each attempt, 3:\n%s", len(lines),
			logged())
	}
	for i, want := range []struct {
		status    float64
		errorText string
	}{
		{200, ""},
		{500, "permit: test_get: GET /__test/objects/{object_id}: status 500: refused " +
			redact.Marker},
		{0, "permit: test_get: GET /__test/objects/{object_id}: "},
	} {
		line := lines[i]
		duration, _ := line["duration"].(float64)
		errorText, _ := line["error"].(string)
		if line["level"] != "DEBUG" || line["msg"] != "permit: request" ||
			line["route"] != opGet.Route || line["status"] != want.status ||
			line["attempt"] != 1.0 || duration <= 0 || !strings.HasPrefix(errorText,
			want.errorText) || (want.errorText == "") != (line["error"] == nil) {
			t.Errorf("line %d is %v, want the status %v and the error %q", i, line,
				want.status, want.errorText)
		}
	}
	scanner := canary.NewScanner(mockpermit.APIKey, canary.Key("debugoffline"), "alice")
	_, _ = scanner.Write(logged())
	_, _ = scanner.Write([]byte(err.Error()))
	scanner.Check(t)
}

// TestCallsKeepTheCredentialsTheyReturn checks that the values of an operation's
// ReplyCredentials in a reply in 200-299, every string inside them, join the client's Set, so that
// the client's later errors and log lines replace them; and that no other value does: not that of
// a field of its SensitiveBodyFields, not that of a key that names a credential, such as
// access_token, in the reply of an operation that names no ReplyCredentials, and nothing of a
// call of the operation that reads no body.
func TestCallsKeepTheCredentialsTheyReturn(t *testing.T) {
	const (
		issued  = "opaque-issued-value-one"
		nested  = "opaque-issued-nested"
		unread  = "opaque-issued-value-two"
		signing = "opaque-signing-value"
		access  = "opaque-access-value"
	)
	logger, logged := debugLog()
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	api.Handle(route(opSigning),
		mockpermit.Reply{Body: `{"key":"a","issued_value":{"header":"` + issued +
			`","more":["` + nested + `"]},"signing_value":"` + signing + `"}`},
		mockpermit.Reply{Body: `{"key":"b","issued_value":"` + unread + `"}`},
	)
	api.Handle(route(opCreate), mockpermit.Reply{
		Status: http.StatusCreated,
		Body:   `{"key":"c","access_token":"` + access + `","token_type":"bearer-type"}`,
	})
	api.Handle(route(opGet), mockpermit.Reply{
		Status: http.StatusBadRequest,
		Body: `{"message":"the values ` + issued + `, ` + nested + ` and ` + access +
			` expired"}`,
	})
	c := wireClient(t, api, pdp, WithLogger(logger))
	if c.secrets.Contains(issued) {
		t.Fatal("the Set holds the value before a call returned it")
	}
	got, err := do[testObject](t.Context(), c, issueRequest)
	if err != nil || got.Key != "a" {
		t.Fatalf("do returned %v, %v", got, err)
	}
	if !c.secrets.Contains(issued) || !c.secrets.Contains(nested) {
		t.Error("a value of the reply credentials did not join the client's Set")
	}
	if c.secrets.Contains(signing) {
		t.Error("the value of a sensitive field of the reply joined the client's Set")
	}
	got, err = do[testObject](t.Context(), c, request{
		op: opCreate.ID, target: apiTarget, body: testObject{Key: "c"},
	})
	if err != nil || got.Key != "c" {
		t.Fatalf("do returned %v, %v", got, err)
	}
	if c.secrets.Contains(access) || c.secrets.Contains("bearer-type") {
		t.Error("the Set holds a value of a reply whose operation names no reply credentials")
	}
	if err = c.doNoValue(t.Context(), issueRequest); err != nil {
		t.Fatal(err)
	}
	if c.secrets.Contains(unread) {
		t.Error("a call that reads no body added a value to the Set")
	}
	_, err = do[testObject](t.Context(), c, get("a"))
	e := mustError(t, err)
	if e.StatusCode != http.StatusBadRequest || !strings.Contains(e.Detail, access) {
		t.Fatalf("the 400 gave %v, want its detail with the value of access_token as it is", err)
	}
	scanner := canary.NewScanner(issued, nested)
	_, _ = scanner.Write([]byte(err.Error()))
	_, _ = scanner.Write(logged())
	scanner.Check(t)
}

// TestDataRepliesAddNothingToTheSet checks that the values that a client reads as data do not
// join its Set, not even under a key that names a credential: the attribute password of a user in
// a list, and the attribute token of an instance. A later error whose body echoes both in its
// message shows them as they are, as the client keeps none of the application's data.
func TestDataRepliesAddNothingToTheSet(t *testing.T) {
	const password, token = "opaque-user-password", "opaque-instance-token"
	api := mockpermit.NewAPI(t)
	api.Handle(listUsersRoute, mockpermit.Reply{
		Body: `{"data":[{"key":"u1","attributes":{"password":"` + password + `"}}],` +
			`"total_count":1}`,
	})
	api.Handle(getInstanceRoute, mockpermit.Reply{Body: strings.Replace(instanceBody,
		`"attributes":{}`, `"attributes":{"token":"`+token+`"}`, 1)})
	api.Handle(getUserRoute, mockpermit.Reply{
		Status: http.StatusBadRequest,
		Body:   `{"message":"the user of ` + password + ` and ` + token + ` is locked"}`,
	})
	c := userClient(t, api)
	ctx := t.Context()
	users, errs := collect(t, c.Users.All(ctx, nil))
	if errs != nil || len(users) != 1 || users[0].Attributes["password"] != password {
		t.Fatalf("All yielded %+v and the errors %v, want the user with its password", users, errs)
	}
	instance, err := c.ResourceInstances.Get(ctx, "document:doc-1")
	if err != nil || instance.Attributes["token"] != token {
		t.Fatalf("Get returned %+v, %v; want the instance with its token", instance, err)
	}
	if c.secrets.Contains(password) || c.secrets.Contains(token) {
		t.Error("a value that the client read as data joined its Set")
	}
	_, err = c.Users.Get(ctx, "alice")
	if e := mustError(t, err); !strings.Contains(e.Detail, password) ||
		!strings.Contains(e.Detail, token) {
		t.Errorf("the error of a later call has the detail %q, want both values as they are",
			e.Detail)
	}
}

// TestErrorRepliesHideTheSensitiveFieldsOfTheirRoute checks that the body of an error reply keeps
// the values of its operation's SensitiveBodyFields and ReplyCredentials out, also values that no
// call returned before, which the client's Set does not hold.
func TestErrorRepliesHideTheSensitiveFieldsOfTheirRoute(t *testing.T) {
	values := []string{"opaque-signing-in-error", "opaque-issued-in-error"}
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	api.Handle(route(opSigning), mockpermit.Reply{
		Status: http.StatusBadRequest,
		Body: `{"signing_value":"` + values[0] + `","issued_value":"` + values[1] +
			`","message":"x"}`,
	})
	c := wireClient(t, api, pdp)
	_, err := do[testObject](t.Context(), c, issueRequest)
	e := mustError(t, err)
	if e.StatusCode != http.StatusBadRequest || e.Detail != "x" {
		t.Fatalf("do returned %#v, want the 400 with what its body says", e)
	}
	if bytes.Count(e.Body, []byte(redact.Marker)) != len(values) {
		t.Errorf("the error's body is %q, want the value of each field replaced with %s", e.Body,
			redact.Marker)
	}
	for _, value := range values {
		if c.secrets.Contains(value) || bytes.Contains(e.Body, []byte(value)) {
			t.Errorf("the client's Set or the error's body holds %s", value)
		}
	}
}

// TestErrorsOfLongBodies checks the errors of replies whose body is long. The SDK reads 1 MiB of a
// body. One of at most that size, such as the validation error of a bulk call, keeps its details
// and hides its credentials by their names. A longer one no longer parses as JSON, so nothing in it
// says what is a credential: Body keeps none of a body that starts as a JSON object or list, and
// the start of any other text with the credentials that a search in the text finds replaced. No
// error or log line shows a credential.
func TestErrorsOfLongBodies(t *testing.T) {
	const (
		value  = "hunter2-fish"
		number = "1234567890"
		limit  = 1 << 20
	)
	fields := []ValidationError{
		{Loc: []string{"body", "secret"}, Msg: "too short", Type: "length"},
		{Loc: []string{"body", "name"}, Msg: "too long", Type: "length"},
	}
	const detail = "body.secret: too short; body.name: too long"
	validation := `{"detail":[{"loc":["body","secret"],"msg":"too short","type":"length",` +
		`"input":"` + value + `"},{"loc":["body","name"],"msg":"too long","type":"length","input":"`
	const validationBody = `{"detail":[{"input":"[REDACTED]","loc":["body","secret"],`
	for name, tc := range map[string]struct {
		// The body is head, as many x as give it size bytes, and tail.
		head, tail string
		size       int

		// wantBody is the start of Body, and all of it when wantWhole is set.
		wantBody   string
		wantWhole  bool
		wantDetail string
		wantFields []ValidationError
	}{
		"a validation error over 64 KiB": {
			head: validation, tail: `"}]}`, size: 200 << 10,
			wantBody: validationBody, wantDetail: detail, wantFields: fields,
		},
		"a validation error at the limit": {
			head: validation, tail: `"}]}`, size: limit,
			wantBody: validationBody, wantDetail: detail, wantFields: fields,
		},
		"a validation error over the limit": {
			head: validation, tail: `"}]}`, size: limit + 1,
			wantBody: redact.Marker, wantWhole: true,
		},
		"an object with a list under a credential's name": {
			head: `{"tokens":["` + value + `"],"pad":"`, tail: `"}`, size: limit + 1,
			wantBody: redact.Marker, wantWhole: true,
		},
		"an object with a number under a credential's name": {
			head: `{"password":` + number + `,"pad":"`, tail: `"}`, size: 2 * limit,
			wantBody: redact.Marker, wantWhole: true,
		},
		"an object with a long credential": {
			head: `{"password":"` + value, tail: `"}`, size: limit + 1,
			wantBody: redact.Marker, wantWhole: true,
		},
		"a list after white space": {
			head: " \t\r\n" + `[{"secret":{"value":"` + value + `"}},"`, tail: `"]`,
			size: limit + 1, wantBody: redact.Marker, wantWhole: true,
		},
		"a text at the limit": {
			head: `proxy: "password": "` + value + `" `, size: limit,
			wantBody: `proxy: "password": "[REDACTED]" xxx`,
		},
		"a text over the limit": {
			head: `proxy: "password": "` + value + `" `, size: limit + 1,
			wantBody: `proxy: "password": "[REDACTED]" xxx`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			pad := strings.Repeat("x", tc.size-len(tc.head)-len(tc.tail))
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			api.Handle(route(opGet), mockpermit.Reply{
				Status: http.StatusUnprocessableEntity, Body: tc.head + pad + tc.tail,
			})
			logger, logged := debugLog()
			c := wireClient(t, api, pdp, WithLogger(logger))

			_, err := do[testObject](t.Context(), c, get("o"))

			e := mustError(t, err)
			if !errors.Is(err, ErrValidation) || e.Detail != tc.wantDetail {
				t.Errorf("do returned %v, want a 422 with the detail %q", err, tc.wantDetail)
			}
			if diff := cmp.Diff(tc.wantFields, e.Validation); diff != "" {
				t.Errorf("Validation differs (-want +got):\n%s", diff)
			}
			wantSize := maxErrorBody
			if tc.wantWhole {
				wantSize = len(tc.wantBody)
			}
			if !strings.HasPrefix(string(e.Body), tc.wantBody) || len(e.Body) != wantSize {
				t.Errorf("Body = %.80q (%d bytes), want %d bytes that start with %q", e.Body,
					len(e.Body), wantSize, tc.wantBody)
			}
			for where, text := range map[string]string{
				"Body": string(e.Body), "the error": err.Error(), "the log": string(logged()),
			} {
				if strings.Contains(text, value) || strings.Contains(text, number) {
					t.Errorf("%s shows the credential", where)
				}
			}
		})
	}
}

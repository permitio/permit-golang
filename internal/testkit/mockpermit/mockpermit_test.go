package mockpermit

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/testkit/faketb"
	"github.com/permitio/permit-golang/v2/internal/testkit/leak"
)

const usersRoute = "POST /v2/facts/{proj_id}/{env_id}/users"

func TestAPIKeyIsACanaryKey(t *testing.T) {
	if want := canary.Key("mockpermit"); APIKey != want {
		t.Errorf("APIKey = %q, want canary.Key(\"mockpermit\") = %q", APIKey, want)
	}
}

// TestServesTheRepliesInOrder checks that each request gets the next reply as it was scripted,
// and that only a reply with a body gets a Content-Type.
func TestServesTheRepliesInOrder(t *testing.T) {
	ft := faketb.New(t)
	api := NewAPI(ft)
	client := newClient(t)
	api.Handle(usersRoute,
		Reply{Status: http.StatusCreated, Body: `{"key":"a"}`},
		Reply{
			Status: http.StatusTooManyRequests,
			Header: http.Header{"retry-after": {"2"}, "X-Extra": {"1", "2"}},
			Body:   `{"error_code":"TOO_MANY_REQUESTS"}`,
		},
		Reply{},
		Reply{
			Status: http.StatusOK, Header: http.Header{"Content-Type": {"text/plain"}}, Body: "ok",
		},
		Reply{Status: http.StatusNoContent},
		Reply{Status: http.StatusNotModified},
		Reply{Status: 599},
	)
	post := call{method: http.MethodPost, path: "/v2/facts/proj/env/users", body: `{}`}

	for i, want := range []struct {
		status                         int
		contentType, retryAfter, extra string
		body                           string
	}{
		{status: 201, contentType: "application/json", body: `{"key":"a"}`},
		{
			status: 429, contentType: "application/json", retryAfter: "2", extra: "1,2",
			body: `{"error_code":"TOO_MANY_REQUESTS"}`,
		},
		{status: 200},
		{status: 200, contentType: "text/plain", body: "ok"},
		{status: 204},
		{status: 304},
		{status: 599},
	} {
		got := post.send(t, client, api)
		if got.status != want.status || got.body != want.body ||
			got.header.Get("Content-Type") != want.contentType ||
			got.header.Get("Retry-After") != want.retryAfter ||
			strings.Join(got.header.Values("X-Extra"), ",") != want.extra {
			t.Errorf("request %d: got %d %v %q, want %+v", i+1, got.status, got.header, got.body,
				want)
		}
	}
	ft.End()
	wantFailures(t, ft)
}

func TestRecordsEveryRequest(t *testing.T) {
	ft := faketb.New(t)
	api := NewAPI(ft)
	client := newClient(t)
	api.Handle("PUT /v2/facts/{proj_id}/{env_id}/users/{user_id}", Reply{})

	call{
		method: http.MethodPut, path: "/v2/facts/proj/env/users/a%2Fb?page=2&per_page=10",
		body: `{"key": "a/b"}`,
	}.send(t, client, api)
	call{method: http.MethodGet, path: "/unknown?x"}.send(t, client, api)

	got := api.Requests()
	if len(got) != 2 {
		t.Fatalf("Requests() = %d requests, want 2", len(got))
	}
	put := got[0]
	if put.Method != http.MethodPut || put.RawPath != "/v2/facts/proj/env/users/a%2Fb" ||
		put.RawQuery != "page=2&per_page=10" || string(put.Body) != `{"key": "a/b"}` ||
		put.Header.Get("Authorization") != "Bearer "+APIKey {
		t.Errorf("Requests()[0] = %+v, want the PUT as it was sent", put)
	}
	if unknown := got[1]; unknown.Method != http.MethodGet || unknown.RawPath != "/unknown" ||
		unknown.RawQuery != "x" || len(unknown.Body) != 0 {
		t.Errorf("Requests()[1] = %+v, want the GET the mock refused", unknown)
	}
	wantFailures(t, ft, "mockpermit API: GET /unknown?x: no route")
}

// TestRefusedRequestsFailTheTest checks the requests that a server refuses: the status, the error
// body that says why, and the failure of the test.
func TestRefusedRequestsFailTheTest(t *testing.T) {
	right := "Bearer " + APIKey
	wrongAuth := func(sent ...string) string {
		return fmt.Sprintf("the Authorization header is %q, want exactly [%q]", sent, right)
	}
	for name, tt := range map[string]struct {
		method, path string
		auth         []string
		status       int
		want         string
	}{
		"a literal segment that differs": {
			method: http.MethodGet, path: "/v2/facts/p/e/user", status: http.StatusNotImplemented,
			want: "no route; register it with Handle if the SDK should send this request",
		},
		"one segment more": {
			method: http.MethodPost, path: "/v2/facts/p/e/users/x",
			status: http.StatusNotImplemented, want: "no route",
		},
		"one segment less": {
			method: http.MethodPost, path: "/v2/facts/p/e", status: http.StatusNotImplemented,
			want: "no route",
		},
		"another method": {
			method: http.MethodPut, path: "/v2/facts/p/e/users",
			status: http.StatusMethodNotAllowed, want: "the route has no PUT, only POST and GET",
		},
		"an empty segment": {
			method: http.MethodPost, path: "/v2/facts/p//users", status: http.StatusBadRequest,
			want: "the path has an empty, dot or badly escaped segment, which usually means an " +
				"empty key or ID",
		},
		"no Authorization": {
			method: http.MethodPost, path: "/v2/facts/p/e/users", auth: []string{},
			status: http.StatusUnauthorized, want: wrongAuth([]string{}...),
		},
		"another spelling of Bearer": {
			method: http.MethodPost, path: "/v2/facts/p/e/users",
			auth: []string{"bearer " + APIKey}, status: http.StatusUnauthorized,
			want: wrongAuth("bearer " + APIKey),
		},
		"another key": {
			method: http.MethodPost, path: "/v2/facts/p/e/users",
			auth: []string{"Bearer " + canary.Key("other")}, status: http.StatusUnauthorized,
			want: wrongAuth("Bearer " + canary.Key("other")),
		},
		"two Authorization headers": {
			method: http.MethodPost, path: "/v2/facts/p/e/users", auth: []string{right, right},
			status: http.StatusUnauthorized, want: wrongAuth(right, right),
		},
	} {
		t.Run(name, func(t *testing.T) {
			ft := faketb.New(t)
			api := NewAPI(ft)
			api.Handle(usersRoute, Reply{})
			api.Handle("GET /v2/facts/{proj_id}/{env_id}/users", Reply{})

			got := call{method: tt.method, path: tt.path, auth: tt.auth}.send(t, newClient(t), api)

			want := "mockpermit API: " + tt.method + " " + tt.path + ": " + tt.want
			wantFailures(t, ft, want)
			var body errorBody
			if err := json.Unmarshal([]byte(got.body), &body); err != nil ||
				got.status != tt.status || body.ErrorCode != "MOCKPERMIT" ||
				body.Title != http.StatusText(tt.status) || !strings.Contains(body.Message, want) {
				t.Errorf("got %d %s, want %d and an error body that says why", got.status, got.body,
					tt.status)
			}
		})
	}
}

// TestUnreadableBodyFailsTheTest calls the server's handler itself, as no client can send a body
// that breaks.
func TestUnreadableBodyFailsTheTest(t *testing.T) {
	ft := faketb.New(t)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v2/a",
		iotest.ErrReader(errors.New("the body broke")))
	w := httptest.NewRecorder()

	NewAPI(ft).serve(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
	wantFailures(t, ft, "mockpermit API: POST /v2/a: reading the body: the body broke")
}

// TestHandleAsServesTheCredentialOfTheRoute checks that a route of HandleAs answers only a request
// that carries its credential, and that a route of Handle on the same path, a path that no route
// fits and one that does not split still want APIKey.
func TestHandleAsServesTheCredentialOfTheRoute(t *testing.T) {
	const token, path = "elements-login-token", "/v2/elements/p/e/x"
	right, key := "Bearer "+token, "Bearer "+APIKey
	ft := faketb.New(t)
	api := NewAPI(ft)
	api.HandleAs(token, "GET /v2/elements/{proj_id}/{env_id}/x", Reply{})
	api.Handle("POST /v2/elements/{proj_id}/{env_id}/x", Reply{})
	client := newClient(t)
	for _, tt := range []struct {
		method, path, sent string
		// want is the value that the refusal wants, or empty for a request that gets its reply.
		want string
	}{
		{http.MethodGet, path, right, ""},
		{http.MethodGet, path, key, right},
		{http.MethodPost, path, key, ""},
		{http.MethodPost, path, right, key},
		{http.MethodGet, "/v2/other", right, key},
		{http.MethodGet, "/v2/elements/p//x", right, key},
	} {
		got := call{method: tt.method, path: tt.path, auth: []string{tt.sent}}.send(t, client, api)
		if tt.want == "" {
			if got.status != http.StatusOK {
				t.Errorf("%s %s as %q: status = %d, want 200", tt.method, tt.path, tt.sent,
					got.status)
			}
			wantFailures(t, ft)
			continue
		}
		if got.status != http.StatusUnauthorized {
			t.Errorf("%s %s as %q: status = %d, want 401", tt.method, tt.path, tt.sent, got.status)
		}
		wantFailures(t, ft, fmt.Sprintf("mockpermit API: %s %s: the Authorization header is [%q], "+
			"want exactly [%q]", tt.method, tt.path, tt.sent, tt.want))
	}
	ft.End()
	wantFailures(t, ft)
}

// TestHandleAsRefusesAnEmptyCredential checks that HandleAs with an empty credential fails the
// test and serves no route, and that it fails the test as Handle does for a malformed route.
func TestHandleAsRefusesAnEmptyCredential(t *testing.T) {
	ft := faketb.New(t)
	api := NewAPI(ft)
	api.HandleAs("", "GET /v2/x", Reply{})
	api.HandleAs("token-value", "GET", Reply{})
	wantFailures(t, ft,
		`mockpermit API: HandleAs("GET /v2/x"): the credential is empty; give the one that the `+
			"requests carry",
		`mockpermit API: HandleAs("GET"): `)
	ft.End()
	wantFailures(t, ft)
}

func TestRepliesRunOut(t *testing.T) {
	ft := faketb.New(t)
	api := NewAPI(ft)
	api.Handle(usersRoute, Reply{Body: `{}`})
	client := newClient(t)
	post := call{method: http.MethodPost, path: "/v2/facts/p/e/users"}

	post.send(t, client, api)
	wantFailures(t, ft)
	if got := post.send(t, client, api); got.status != http.StatusNotImplemented {
		t.Errorf("request 2: status = %d, want 501", got.status)
	}
	wantFailures(t, ft, "mockpermit API: POST /v2/facts/p/e/users: "+usersRoute+
		" has 1 replies, and this is request 2 to it")
	ft.End()
	wantFailures(t, ft)
}

func TestUnusedRepliesFailTheTest(t *testing.T) {
	ft := faketb.New(t)
	api := NewAPI(ft)
	api.Handle(usersRoute, Reply{}, Reply{}, Reply{})
	api.Handle("GET /v2/api-key/scope", Reply{})
	call{method: http.MethodPost, path: "/v2/facts/p/e/users"}.send(t, newClient(t), api)

	ft.End()

	wantFailures(t, ft,
		"mockpermit API: "+usersRoute+": 2 of its 3 replies were never used",
		"mockpermit API: GET /v2/api-key/scope: 1 of its 1 replies were never used")
}

// TestHandleRejects checks the routes and the replies that Handle refuses: it fails the test, and
// does not serve the route, whose replies the end of the test would report as unused.
func TestHandleRejects(t *testing.T) {
	one := []Reply{{}}
	for _, tt := range []struct {
		route   string
		replies []Reply
		want    string
	}{
		{"GET", one, "want one of the methods GET, POST, PUT, PATCH, DELETE, a space and a path"},
		{"HEAD /v2/x", one, "want one of the methods"},
		{
			"GET v2/x", one,
			"the path must start with / and have no empty, dot or badly escaped segment",
		},
		{
			"GET /v2/{", one,
			`segment "{": a parameter is a whole segment, such as {user_id}, and a route has no ` +
				"query",
		},
		{"GET /v2/{}", one, `segment "{}"`},
		{"GET /v2/x{id}", one, `segment "x{id}"`},
		{"GET /v2/{id}x", one, `segment "{id}x"`},
		{"GET /v2/{{id}}", one, `segment "{{id}}"`},
		{"GET /v2/x?page=1", one, `segment "x?page=1"`},
		{
			"GET /v2/{a b}", one,
			`segment "{a b}" has a space or a control character, which a client sends escaped; ` +
				"write it escaped, such as %20 for a space",
		},
		{"GET /v2/a\x7fb", one, `segment "a\x7fb" has a space or a control character`},
		{"GET /v2/x", nil, "no replies; give one for each request the route should answer"},
		{
			"GET /v2/x",
			[]Reply{{}, {Status: 199}},
			"reply 1 has status 199; want 0 for 200, or 200 to 599",
		},
		{"GET /v2/x", []Reply{{Status: 600}}, "reply 0 has status 600"},
		{
			"GET /v2/x",
			[]Reply{{Status: 204, Body: `{}`}},
			"reply 0 has status 204 and a body, which an answer with that status cannot carry",
		},
		{
			"GET /v2/x",
			[]Reply{{Status: 304, Body: " "}},
			"reply 0 has status 304 and a body",
		},
		{
			"GET /v2/{collection}/me", one, `a path can fit both the route and "GET ` +
				`/v2/users/{user_id}", which the server serves`,
		},
	} {
		t.Run(tt.route+" "+tt.want, func(t *testing.T) {
			ft := faketb.New(t)
			api := NewAPI(ft)
			api.Handle("GET /v2/users/{user_id}", one...)
			api.Handle("DELETE /v2/users/{user_id}", one...)

			api.Handle(tt.route, tt.replies...)

			wantFailures(t, ft, fmt.Sprintf("mockpermit API: Handle(%q): %s", tt.route, tt.want))
			ft.End()
			wantFailures(t, ft, "GET /v2/users/{user_id}: 1 of its 1 replies were never used",
				"DELETE /v2/users/{user_id}: 1 of its 1 replies were never used")
		})
	}
}

func TestConnectionsCountsNewOnes(t *testing.T) {
	for name, tt := range map[string]struct {
		noKeepAlive bool
		want        int
	}{
		"keep-alive":               {false, 1},
		"a connection per request": {true, 3},
	} {
		t.Run(name, func(t *testing.T) {
			api := NewAPI(t)
			api.Handle("GET /v2/x", Reply{}, Reply{}, Reply{})
			transport := &http.Transport{DisableKeepAlives: tt.noKeepAlive}
			t.Cleanup(transport.CloseIdleConnections)
			for range 3 {
				call{method: http.MethodGet, path: "/v2/x"}.send(t,
					&http.Client{Transport: transport}, api)
			}
			if got := api.Connections(); got != tt.want {
				t.Errorf("Connections() = %d after 3 requests, want %d", got, tt.want)
			}
		})
	}
}

func TestAssertUntouched(t *testing.T) {
	ft := faketb.New(t)
	api, pdp := NewAPI(ft), NewPDP(ft)
	api.Handle("GET /v2/x", Reply{})
	call{method: http.MethodGet, path: "/v2/x"}.send(t, newClient(t), api)

	pdp.AssertUntouched()
	wantFailures(t, ft)
	api.AssertUntouched()
	wantFailures(t, ft, `mockpermit API: want no connection and no request; connections: 1, `+
		`requests: ["GET /v2/x"]`)
}

// TestAssertUntouchedBareConnection checks that a connection with no request counts.
func TestAssertUntouchedBareConnection(t *testing.T) {
	ft := faketb.New(t)
	pdp := NewPDP(ft)
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp",
		strings.TrimPrefix(pdp.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	for deadline := time.Now().Add(5 * time.Second); pdp.Connections() == 0; {
		if time.Now().After(deadline) {
			t.Fatal("the server did not count the connection within 5s")
		}
		time.Sleep(time.Millisecond)
	}

	pdp.AssertUntouched()

	wantFailures(t, ft, "mockpermit PDP: want no connection and no request; connections: 1, "+
		"requests: []")
}

func TestNewPDPRejectsBadKinds(t *testing.T) {
	for _, tt := range []struct {
		kinds []PDPKind
		want  string
	}{
		{
			kinds: []PDPKind{Cloud, Container},
			want:  "mockpermit: NewPDP takes at most one PDPKind, got [1 0]",
		},
		{
			kinds: []PDPKind{7},
			want:  "mockpermit: NewPDP got PDPKind 7, which is neither Container nor Cloud",
		},
	} {
		ft := faketb.New(t)
		if ft.Run(func() { NewPDP(ft, tt.kinds...) }) {
			t.Errorf("NewPDP(%v) returned, want it to end the test with Fatalf", tt.kinds)
		}
		wantFailures(t, ft, tt.want)
	}
}

// TestServersStopWhenTheTestEnds checks that NewAPI and NewPDP leave no goroutine running once
// the test that started them ends.
func TestServersStopWhenTheTestEnds(t *testing.T) {
	leak.Check(t)
	api, pdp := NewAPI(t), NewPDP(t)
	api.Handle("GET /v2/x", Reply{})
	pdp.Handle("POST /allowed", Reply{Body: `{"allow":true}`})
	client := newClient(t)
	call{method: http.MethodGet, path: "/v2/x"}.send(t, client, api)
	call{method: http.MethodPost, path: "/allowed"}.send(t, client, pdp)
}

func TestSplitPath(t *testing.T) {
	for _, tt := range []struct {
		path string
		want []string
	}{
		{"/a/b%2Fc/{d}", []string{"a", "b%2Fc", "{d}"}},
		{"/a/.b/..c/...", []string{"a", ".b", "..c", "..."}},
		{"", nil},
		{"/", nil},
		{"a/b", nil},
		{"/a//b", nil},
		{"/a/", nil},
		{"/./a", nil},
		{"/a/..", nil},
		{"/a/%2e", nil},
		{"/a/%2E%2e", nil},
		{"/a/%zz", nil},
	} {
		got, ok := splitPath(tt.path)
		if ok != (tt.want != nil) || strings.Join(got, "|") != strings.Join(tt.want, "|") {
			t.Errorf("splitPath(%q) = %q, %t, want %q", tt.path, got, ok, tt.want)
		}
	}
}

func TestMatchesAndOverlaps(t *testing.T) {
	for _, tt := range []struct {
		a, b              string
		matches, overlaps bool
	}{
		{a: "/a/b", b: "/a/b", matches: true, overlaps: true},
		{a: "/a/{x}", b: "/a/b", matches: true, overlaps: true},
		{a: "/a/b", b: "/a/{x}", matches: false, overlaps: true},
		{a: "/{x}/b", b: "/a/{y}", matches: false, overlaps: true},
		{a: "/a/{x}", b: "/b/{x}", matches: false, overlaps: false},
		{a: "/a/{x}", b: "/a/b/c", matches: false, overlaps: false},
		{a: "/a/b/c", b: "/a/{x}", matches: false, overlaps: false},
	} {
		a, _ := splitPath(tt.a)
		b, _ := splitPath(tt.b)
		if got := matches(a, b); got != tt.matches {
			t.Errorf("matches(%s, %s) = %t, want %t", tt.a, tt.b, got, tt.matches)
		}
		if got := overlaps(a, b); got != tt.overlaps {
			t.Errorf("overlaps(%s, %s) = %t, want %t", tt.a, tt.b, got, tt.overlaps)
		}
	}
}

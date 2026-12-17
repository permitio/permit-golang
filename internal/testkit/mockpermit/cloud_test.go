package mockpermit

import (
	"net/http"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/faketb"
)

// TestCloudPDPAnswers404 checks that the cloud PDP answers the routes that only the container
// serves with a bare 404 and without failing the test: one listed, one with a parameter, and one
// below each of the facts mounts.
func TestCloudPDPAnswers404(t *testing.T) {
	ft := faketb.New(t)
	pdp := NewPDP(ft, Cloud)
	client := newClient(t)
	for _, c := range []call{
		{method: http.MethodPost, path: "/allowed/all-tenants"},
		{method: http.MethodDelete, path: "/callbacks/k"},
		{method: http.MethodPut, path: "/facts/users/u%2F1"},
		{method: http.MethodPost, path: "/v2/facts/proj/env/users"},
	} {
		got := c.send(t, client, pdp)
		if got.status != http.StatusNotFound || got.body != "" ||
			got.header.Get("Content-Type") != "" {
			t.Errorf("%s %s: got %d, Content-Type %q, body %q; want 404 with an empty body",
				c.method, c.path, got.status, got.header.Get("Content-Type"), got.body)
		}
	}
	ft.End()
	wantFailures(t, ft)
}

// TestCloudPDPFailsOtherRequests checks that the cloud PDP serves the other routes as the
// container does, and fails the test for a request that it cannot answer, also one to a route
// that only the container serves when the request itself is wrong.
func TestCloudPDPFailsOtherRequests(t *testing.T) {
	ft := faketb.New(t)
	pdp := NewPDP(ft, Cloud)
	pdp.Handle("POST /allowed", Reply{Body: `{"allow":true}`})
	client := newClient(t)

	if got := (call{method: http.MethodPost, path: "/allowed"}).send(t, client, pdp); got.status !=
		http.StatusOK || got.body != `{"allow":true}` {
		t.Errorf("POST /allowed: got %d %q, want the reply", got.status, got.body)
	}
	for _, tt := range []struct {
		c      call
		status int
		want   string
	}{
		{
			call{method: http.MethodGet, path: "/v2/facts/proj/env"},
			http.StatusNotImplemented,
			"mockpermit cloud PDP: GET /v2/facts/proj/env: no route",
		},
		{
			call{method: http.MethodGet, path: "/allowed_url"},
			http.StatusNotImplemented,
			"GET /allowed_url: no route",
		},
		{
			call{method: http.MethodPost, path: "/allowed/all-tenants", auth: []string{}},
			http.StatusUnauthorized, "POST /allowed/all-tenants: the Authorization header",
		},
		{
			call{method: http.MethodPost, path: "/facts//users"},
			http.StatusBadRequest,
			"POST /facts//users: the path has an empty",
		},
	} {
		if got := tt.c.send(t, client, pdp); got.status != tt.status {
			t.Errorf("%s %s: status %d, want %d", tt.c.method, tt.c.path, got.status, tt.status)
		}
		wantFailures(t, ft, tt.want)
	}
}

func TestCloudPDPHandleRejects(t *testing.T) {
	ft := faketb.New(t)
	pdp := NewPDP(ft, Cloud)
	for _, route := range []string{
		"GET /callbacks/{id}", "POST /{x}", "PATCH /facts/{collection}/{key}",
		"GET /v2/facts/{proj_id}/{env_id}/users",
	} {
		pdp.Handle(route, Reply{})
		wantFailures(t, ft, "mockpermit cloud PDP: Handle(\""+route+"\"): only the PDP container "+
			"serves the route; the cloud PDP answers it with 404 and an empty body without a route")
	}
	pdp.Handle("GET /facts", Reply{})
	wantFailures(t, ft)
	ft.End()
	wantFailures(t, ft, "GET /facts: 1 of its 1 replies were never used")
}

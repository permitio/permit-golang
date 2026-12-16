package mockpermit

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/faketb"
)

const userRoute = "GET /v2/facts/{proj_id}/{env_id}/users/{user_id}"

func TestFailRequests(t *testing.T) {
	ft := faketb.New(t)
	api := NewAPI(ft)
	api.Handle(userRoute, Reply{Body: `{"key":"first"}`}, Reply{Body: `{"key":"second"}`})
	api.Handle(usersRoute, Reply{Body: `{"key":"created"}`})
	client := newClient(t)
	get := call{method: http.MethodGet, path: "/v2/facts/p/e/users/u"}

	stop := api.FailRequests(userRoute, http.StatusServiceUnavailable, 1)
	answers := []response{get.send(t, client, api), get.send(t, client, api)}
	other := call{method: http.MethodPost, path: "/v2/facts/p/e/users"}.send(t, client, api)
	answers = append(answers, get.send(t, client, api))
	stop()
	answers = append(answers, get.send(t, client, api))

	want := []struct {
		status int
		body   string
	}{
		{http.StatusOK, `{"key":"first"}`},
		{http.StatusServiceUnavailable, faultBody},
		{http.StatusServiceUnavailable, faultBody},
		{http.StatusOK, `{"key":"second"}`},
	}
	for i, got := range answers {
		if got.status != want[i].status || got.body != want[i].body {
			t.Errorf("request %d: got %d %s, want %d %s", i+1, got.status, got.body,
				want[i].status, want[i].body)
		}
	}
	if other.status != http.StatusOK || other.body != `{"key":"created"}` {
		t.Errorf("a request to another route got %d %s, want its reply", other.status, other.body)
	}
	ft.End()
	wantFailures(t, ft)
}

// TestFaultThatNeverFiresFails checks that a fault that answered no request fails the test, once:
// when it is stopped, and at the end of the test when it is still set.
func TestFaultThatNeverFiresFails(t *testing.T) {
	ft := faketb.New(t)
	api := NewAPI(ft)
	api.Handle(userRoute, Reply{}, Reply{})
	client := newClient(t)
	get := call{method: http.MethodGet, path: "/v2/facts/p/e/users/u"}

	stop := api.FailRequests(userRoute, http.StatusNotFound, 2)
	get.send(t, client, api)
	get.send(t, client, api)
	stop()
	wantFailures(t, ft, `mockpermit API: FailRequests("`+userRoute+`", 404, 2) answered no `+
		`request; the route got 2 requests while it was set`)
	stop()
	wantFailures(t, ft)

	api.FailRequests(userRoute, http.StatusBadGateway, 0)
	get.send(t, client, api)
	api.FailRequests(userRoute, http.StatusInternalServerError, 0)
	ft.End()
	wantFailures(t, ft, `mockpermit API: FailRequests("`+userRoute+`", 500, 0) answered no `+
		`request; the route got 0 requests while it was set`)
}

func TestFailRequestsFirstFaultDecides(t *testing.T) {
	ft := faketb.New(t)
	api := NewAPI(ft)
	api.Handle(userRoute, Reply{})
	client := newClient(t)
	get := call{method: http.MethodGet, path: "/v2/facts/p/e/users/u"}

	stopFirst := api.FailRequests(userRoute, 400, 0)
	stopSecond := api.FailRequests(userRoute, 599, 0)
	first := get.send(t, client, api)
	stopFirst()
	second := get.send(t, client, api)
	stopSecond()
	served := get.send(t, client, api)

	if first.status != 400 || second.status != 599 || served.status != 200 {
		t.Errorf("statuses %d, %d, %d; want 400 from the first fault, then 599, then 200",
			first.status, second.status, served.status)
	}
	ft.End()
	wantFailures(t, ft)
}

// TestFailRequestsRejectsBadArguments checks that a refused fault fails the test once and answers
// no request, so that the route serves its reply.
func TestFailRequestsRejectsBadArguments(t *testing.T) {
	for _, tt := range []struct {
		route         string
		status, after int
		want          string
	}{
		{userRoute, 399, 0, "status 399 is not an error status, 400 to 599"},
		{userRoute, 600, 0, "status 600 is not an error status"},
		{userRoute, 500, -1, "after is negative"},
		{
			"GET /v2/facts/{proj_id}/{env_id}/users/{id}", 500, 0,
			"the server does not serve the route; register it with Handle first",
		},
		{
			"DELETE /v2/facts/{proj_id}/{env_id}/users/{user_id}", 500, 0,
			"the server does not serve the route",
		},
		{"GET v2", 500, 0, "the path must start with /"},
	} {
		ft := faketb.New(t)
		api := NewAPI(ft)
		api.Handle(userRoute, Reply{})

		api.FailRequests(tt.route, tt.status, tt.after)()

		wantFailures(t, ft, fmt.Sprintf("mockpermit API: FailRequests(%q, %d, %d): %s", tt.route,
			tt.status, tt.after, tt.want))
		call{method: http.MethodGet, path: "/v2/facts/p/e/users/u"}.send(t, newClient(t), api)
		ft.End()
		wantFailures(t, ft)
	}
}

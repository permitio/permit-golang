package framework

import (
	"net/http"
	"strings"
	"testing"
)

// TestStatusErrorHidesTheKey checks that the error of an unexpected status hides the API key of
// the request before it cuts the reply, so that it shows no part of a key that the cut divides.
func TestStatusErrorHidesTheKey(t *testing.T) {
	before := strings.Repeat("x", 300-len(fakeKey)/2)
	api, _, _ := newScripted(t, answer(http.StatusForbidden, before+fakeKey))
	api.key = fakeKey

	err := api.Call(t.Context(), Request{Method: http.MethodGet, Path: "/v2/x"}, nil)

	want := "framework: GET /v2/x answered 403: " + before + "[key]"
	if err == nil || err.Error() != want {
		t.Errorf("Call = %v, want %s", err, want)
	}
}

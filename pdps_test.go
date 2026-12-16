package permit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/redact"
	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the refreshes of the data of the PDPs, as mockpermit.Server.Handle takes them,
// and the path of the refresh of every PDP under the scope p and e of resourceClient.
const (
	pdpRefreshRoute    = "POST /v2/pdps/{proj_id}/{env_id}/configs/refresh"
	pdpRefreshPDPRoute = "POST /v2/pdps/{proj_id}/{env_id}/configs/{pdp_id}/refresh"
	pdpRefreshPath     = "/v2/pdps/p/e/configs/refresh"
)

// pdpRefreshBody is a reply of the API to a refresh.
const pdpRefreshBody = `{"update_id":"u1","pdp_ids":["pdp-1","pdp-2"]}`

// pdpRefreshCalls are the calls of the refreshes, each with the route that it sends its request to,
// and pdpID for RefreshPDP, the ID of the PDP that it names.
var pdpRefreshCalls = []struct {
	name  string
	route string
	call  func(ctx context.Context, c *Client, pdpID string,
		refresh models.PDPDataRefreshRequest) (*models.PDPDataRefreshResponse, error)
}{
	{
		name: "Refresh", route: pdpRefreshRoute,
		call: func(ctx context.Context, c *Client, _ string,
			refresh models.PDPDataRefreshRequest,
		) (*models.PDPDataRefreshResponse, error) {
			return c.PDPs.Refresh(ctx, refresh)
		},
	},
	{
		name: "RefreshPDP", route: pdpRefreshPDPRoute,
		call: func(ctx context.Context, c *Client, pdpID string,
			refresh models.PDPDataRefreshRequest,
		) (*models.PDPDataRefreshResponse, error) {
			return c.PDPs.RefreshPDP(ctx, pdpID, refresh)
		},
	},
}

// TestPDPRefreshBodies checks the bodies of a refresh byte for byte against the golden files in
// testdata/golden, from Refresh and from RefreshPDP, which send the same body: {} for the zero
// PDPDataRefreshRequest; a reason that an encoder may escape; the shard 0, which a pointer to 0
// sends; and a shard with a reason. Refresh sends a ShardID as it is given, which the API's
// documentation says that it rejects.
func TestPDPRefreshBodies(t *testing.T) {
	reason := "<sync> & " + fixtures.LineSeparator + fixtures.ParagraphSeparator
	for _, tc := range []struct {
		golden  string
		refresh models.PDPDataRefreshRequest
	}{
		{"refresh_pdp_data.empty.golden", models.PDPDataRefreshRequest{}},
		{"refresh_pdp_data.reason.golden", models.PDPDataRefreshRequest{Reason: reason}},
		{"refresh_pdp_data.shard-0.golden", models.PDPDataRefreshRequest{ShardID: new(0)}},
		{
			"refresh_pdp_data.every-field.golden",
			models.PDPDataRefreshRequest{Reason: "reload", ShardID: new(3)},
		},
	} {
		for _, m := range pdpRefreshCalls {
			t.Run(m.name+"/"+tc.golden, func(t *testing.T) {
				api := mockpermit.NewAPI(t)
				api.Handle(m.route, mockpermit.Reply{Body: pdpRefreshBody})
				if _, err := m.call(t.Context(), resourceClient(t, api), "pdp-1",
					tc.refresh); err != nil {
					t.Fatalf("%s returned %v", m.name, err)
				}
				requests := api.Requests()
				if len(requests) != 1 {
					t.Fatalf("%s sent %d requests, want 1", m.name, len(requests))
				}
				requests[0].ExpectBytes(t, filepath.Join("testdata", "golden", tc.golden))
			})
		}
	}
}

// TestPDPRefreshRoutes checks the route of each refresh: Refresh sends the refresh of every PDP of
// the environment, never the route of one PDP; RefreshPDP sends the ID of the PDP as one segment of
// the path, escaped, and an ID that is empty, . or .., or holds a character that no escaping keeps
// in one segment, such as a / or a %, is an error that matches ErrInvalidConfig and names {pdp_id},
// without a request. Each returns the reply.
func TestPDPRefreshRoutes(t *testing.T) {
	want := &models.PDPDataRefreshResponse{UpdateID: "u1", PDPIDs: []string{"pdp-1", "pdp-2"}}
	api := mockpermit.NewAPI(t)
	api.Handle(pdpRefreshRoute, mockpermit.Reply{Body: pdpRefreshBody})
	got, err := resourceClient(t, api).PDPs.Refresh(t.Context(), models.PDPDataRefreshRequest{})
	if diff := cmp.Diff(want, got); diff != "" || err != nil {
		t.Errorf("Refresh returned the error %v and a reply that differs (-want +got):\n%s", err,
			diff)
	}
	if requests := api.Requests(); len(requests) != 1 || requests[0].RawPath != pdpRefreshPath ||
		requests[0].Method != http.MethodPost {
		t.Errorf("Refresh sent %+v, want one POST to %s", requests, pdpRefreshPath)
	}
	for id, escaped := range map[string]string{
		"é":              "%C3%A9",
		fixtures.UUIDKey: fixtures.UUIDKey,
		".hidden":        ".hidden",
	} {
		api := mockpermit.NewAPI(t)
		api.Handle(pdpRefreshPDPRoute, mockpermit.Reply{Body: pdpRefreshBody})
		got, err := resourceClient(t, api).PDPs.RefreshPDP(t.Context(), id,
			models.PDPDataRefreshRequest{})
		if diff := cmp.Diff(want, got); diff != "" || err != nil {
			t.Errorf("RefreshPDP(%q) returned the error %v and a reply that differs "+
				"(-want +got):\n%s", id, err, diff)
		}
		path := "/v2/pdps/p/e/configs/" + escaped + "/refresh"
		if requests := api.Requests(); len(requests) != 1 || requests[0].RawPath != path {
			t.Errorf("RefreshPDP(%q) sent %+v, want one request to %s", id, requests, path)
		}
	}
	for _, id := range []string{"", ".", "..", "a/b", "50%", "a b?c#d"} {
		api := mockpermit.NewAPI(t)
		_, err := resourceClient(t, api).PDPs.RefreshPDP(t.Context(), id,
			models.PDPDataRefreshRequest{})
		named := err != nil && strings.Contains(err.Error(), "{pdp_id}")
		if !errors.Is(err, ErrInvalidConfig) || !named {
			t.Errorf("RefreshPDP(%q) returned %v, want an error that matches ErrInvalidConfig "+
				"and names {pdp_id}", id, err)
		}
		api.AssertUntouched()
	}
}

// TestPDPRefreshesUseTheScope checks that the refreshes act on the environment of the client's
// scope: without WithScope, the client looks up the scope of its API key once, and each call
// fills the route with the project and the environment of an environment-level key. A scope
// without an environment is an error that matches ErrInvalidConfig and names the operation, and
// no call sends a request but the lookup.
func TestPDPRefreshesUseTheScope(t *testing.T) {
	const prefix = "/v2/pdps/" + scopeProjectID + "/" + scopeEnvironmentID + "/configs/"
	ops := []string{opRefreshEnvironmentPDPData, opRefreshPDPData}
	t.Run("an environment-level key", func(t *testing.T) {
		api := mockpermit.NewAPI(t)
		api.Handle(scopeRoute, scopeReply(t, ""))
		c := projectClient(t, api)
		for _, m := range pdpRefreshCalls {
			api.Handle(m.route, mockpermit.Reply{Body: pdpRefreshBody})
			_, err := m.call(t.Context(), c, "pdp-1", models.PDPDataRefreshRequest{})
			if err != nil {
				t.Errorf("%s returned %v", m.name, err)
			}
		}
		requests := api.Requests()
		if len(requests) != 3 || requests[0].RawPath != "/v2/api-key/scope" ||
			requests[1].RawPath != prefix+"refresh" ||
			requests[2].RawPath != prefix+"pdp-1/refresh" {
			t.Errorf("the calls sent %+v, want the lookup of the scope, then a request under %s "+
				"for each call", requests, prefix)
		}
	})
	for _, suffix := range []string{".project", ".organization"} {
		t.Run("the scope of the fixture"+suffix, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(scopeRoute, scopeReply(t, suffix))
			c := projectClient(t, api)
			for i, m := range pdpRefreshCalls {
				_, err := m.call(t.Context(), c, "pdp-1", models.PDPDataRefreshRequest{})
				if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), ops[i]) {
					t.Errorf("%s returned %v, want an error that matches ErrInvalidConfig and "+
						"names %s", m.name, err, ops[i])
				}
			}
			if n := len(api.Requests()); n != 1 {
				t.Errorf("the calls sent %d requests, want only the lookup of the scope", n)
			}
		})
	}
}

// TestPDPRefreshRetries checks that each refresh, which a second request repeats without harm,
// sends its request again after a 503, as after a 429, with the default policy of retries.
func TestPDPRefreshRetries(t *testing.T) {
	again := http.Header{"Retry-After": {"0"}}
	for _, m := range pdpRefreshCalls {
		for _, status := range []int{http.StatusServiceUnavailable, http.StatusTooManyRequests} {
			t.Run(m.name+" after "+strconv.Itoa(status), func(t *testing.T) {
				api := mockpermit.NewAPI(t)
				api.Handle(m.route, mockpermit.Reply{Status: status, Header: again, Body: `{}`},
					mockpermit.Reply{Body: pdpRefreshBody})
				_, err := m.call(t.Context(), resourceClient(t, api), "pdp-1",
					models.PDPDataRefreshRequest{Reason: "reload"})
				if err != nil {
					t.Errorf("%s returned %v, want the reply of the second request", m.name, err)
				}
				requests := api.Requests()
				if len(requests) != 2 {
					t.Fatalf("%s sent %d requests, want 2", m.name, len(requests))
				}
				for _, r := range requests {
					r.ExpectJSON(t, `{"reason":"reload"}`)
				}
			})
		}
	}
}

// TestMalformedPDPRefreshReplies checks that a reply in 200-299 that is not a JSON object of a
// refresh is an *Error that says so, and no reply.
func TestMalformedPDPRefreshReplies(t *testing.T) {
	for _, body := range []string{``, `null`, `[]`, `"a"`, `{"pdp_ids":"pdp-1"}`, `{} {}`} {
		for i, m := range pdpRefreshCalls {
			api := mockpermit.NewAPI(t)
			api.Handle(m.route, mockpermit.Reply{Body: body})
			got, err := m.call(t.Context(), resourceClient(t, api), "pdp-1",
				models.PDPDataRefreshRequest{})
			op := []string{opRefreshEnvironmentPDPData, opRefreshPDPData}[i]
			want := "permit: " + op + ": " + m.route + ": status 200: the reply is not a valid " +
				"models.PDPDataRefreshResponse"
			if e := mustError(t, err); got != nil || e.Error() != want {
				t.Errorf("%s of the reply %q returned %+v and\n%v\nwant no reply and\n%s", m.name,
					body, got, err, want)
			}
		}
	}
}

// TestPDPRefreshesAfterClose checks that each refresh returns ErrClosed after Close, and sends
// nothing, also without WithScope, whose lookup it does not send either.
func TestPDPRefreshesAfterClose(t *testing.T) {
	api := mockpermit.NewAPI(t)
	c := projectClient(t, api)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	for _, m := range pdpRefreshCalls {
		_, err := m.call(t.Context(), c, "pdp-1", models.PDPDataRefreshRequest{})
		if !errors.Is(err, ErrClosed) {
			t.Errorf("%s after Close returned %v, want ErrClosed", m.name, err)
		}
	}
	api.AssertUntouched()
}

// The route of the list of the PDP configs, as mockpermit.Server.Handle takes it, and its path
// under the scope p and e of resourceClient.
const (
	pdpConfigsRoute = "GET /v2/pdps/{proj_id}/{env_id}/configs"
	pdpConfigsPath  = "/v2/pdps/p/e/configs"
)

// The credentials of the PDPs of the replies of the tests of the list of the PDP configs: values
// that no pattern of the redaction finds in the message of an error body, so that only the
// client's set of credentials can replace them there.
const (
	pdpListedClientValue = "pdpclient-listed-value"
	pdpListedAccessValue = "pdpaccess-listed-value"
)

// pdpConfigItem returns the JSON object of the configuration of the PDP pdp<i> as the list of the
// PDP configs returns it, with the PDP's credentials clientSecret and token, and the PDPConfig
// that it decodes into.
func pdpConfigItem(i int, clientSecret, token string) (string, models.PDPConfig) {
	id := "pdp" + strconv.Itoa(i)
	body := `{"id":"` + id + `","name":"PDP ` + strconv.Itoa(i) + `","organization_id":"o",` +
		`"project_id":"p","environment_id":"e","client_secret":"` + clientSecret + `",` +
		`"debug_audit_logs":true,"opal_server_access_token":"` + token + `"}`
	return body, models.PDPConfig{
		ID: id, Name: "PDP " + strconv.Itoa(i), OrganizationID: "o", ProjectID: "p",
		EnvironmentID: "e", DebugAuditLogs: new(true),
	}
}

// pdpConfigsOf returns the configurations of the PDPs pdp<from> to pdp<to-1>, and a reply whose
// body is the JSON array of them, each with credentials of its own, as the API returns them.
func pdpConfigsOf(from, to int) ([]models.PDPConfig, mockpermit.Reply) {
	configs := make([]models.PDPConfig, 0, to-from)
	items := make([]string, 0, to-from)
	for i := from; i < to; i++ {
		suffix := "-value-" + strconv.Itoa(i)
		body, config := pdpConfigItem(i, "pdpclient"+suffix, "pdpaccess"+suffix)
		items = append(items, body)
		configs = append(configs, config)
	}
	return configs, mockpermit.Reply{Body: "[" + strings.Join(items, ",") + "]"}
}

// TestPDPConfigsAllReadsEveryPage checks that PDPsService.All reads the 31 configurations of a
// list, in order, asking for each page in turn: at a per_page of 30, two pages of configurations
// and the empty page after them; at the default per_page of 100, the most that the API gives on
// a page, one page of 31 and the empty page after it; and from page 2 on, when the options start
// there.
func TestPDPConfigsAllReadsEveryPage(t *testing.T) {
	all, _ := pdpConfigsOf(0, 31)
	_, first := pdpConfigsOf(0, 30)
	_, second := pdpConfigsOf(30, 31)
	_, every := pdpConfigsOf(0, 31)
	_, empty := pdpConfigsOf(0, 0)
	for _, tc := range []struct {
		name    string
		opts    *ListOptions
		pages   []mockpermit.Reply
		want    []models.PDPConfig
		queries []string
	}{
		{
			name: "per_page 30", opts: &ListOptions{PerPage: 30},
			pages: []mockpermit.Reply{first, second, empty}, want: all,
			queries: []string{
				"page=1&per_page=30", "page=2&per_page=30", "page=3&per_page=30",
			},
		},
		{
			name: "the default per_page", pages: []mockpermit.Reply{every, empty}, want: all,
			queries: []string{"page=1&per_page=100", "page=2&per_page=100"},
		},
		{
			name: "from page 2", opts: &ListOptions{Page: 2, PerPage: 30},
			pages: []mockpermit.Reply{second, empty}, want: all[30:],
			queries: []string{"page=2&per_page=30", "page=3&per_page=30"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(pdpConfigsRoute, tc.pages...)
			items, errs := collect(t, resourceClient(t, api).PDPs.All(t.Context(), tc.opts))
			if diff := cmp.Diff(tc.want, items); diff != "" || errs != nil {
				t.Errorf("All yielded the errors %v and configurations that differ "+
					"(-want +got):\n%s", errs, diff)
			}
			if diff := cmp.Diff(tc.queries, queries(api)); diff != "" {
				t.Errorf("the queries differ (-want +got):\n%s", diff)
			}
		})
	}
}

// TestPDPConfigsAllYieldsAnErrorOnce checks that a page that fails ends the iterator with its
// error, once, after the configurations of the pages before it, and that the options of All are
// read when it is called: a later change to them changes no request.
func TestPDPConfigsAllYieldsAnErrorOnce(t *testing.T) {
	const body = `{"error_code":"FORBIDDEN","title":"Forbidden","message":"no"}`
	_, first := pdpConfigsOf(0, 30)
	api := mockpermit.NewAPI(t)
	api.Handle(pdpConfigsRoute, first, mockpermit.Reply{Status: http.StatusForbidden, Body: body})
	opts := &ListOptions{PerPage: 30}
	seq := resourceClient(t, api).PDPs.All(t.Context(), opts)
	opts.PerPage, opts.Page = 50, 4
	items, errs := collect(t, seq)
	if len(items) != 30 || len(errs) != 1 || !errors.Is(errs[0], ErrForbidden) {
		t.Errorf("All yielded %d configurations and the errors %v, want 30 and one error that "+
			"matches ErrForbidden", len(items), errs)
	}
	want := []string{"page=1&per_page=30", "page=2&per_page=30"}
	if diff := cmp.Diff(want, queries(api)); diff != "" {
		t.Errorf("the queries differ (-want +got):\n%s", diff)
	}
}

// TestPDPConfigsListReturnsAPage checks the page that List returns: the configurations of the
// reply in its order, the page and the per_page that it asked for, page 1 and no query for nil
// options and for the zero options, and no counts, as the reply is a JSON array. A page without
// configurations has an empty list, not nil.
func TestPDPConfigsListReturnsAPage(t *testing.T) {
	two, twoReply := pdpConfigsOf(0, 2)
	one, oneReply := pdpConfigsOf(0, 1)
	none, noneReply := pdpConfigsOf(0, 0)
	for _, tc := range []struct {
		name  string
		opts  *ListOptions
		reply mockpermit.Reply
		query string
		want  *Page[models.PDPConfig]
	}{
		{
			name: "nil options", reply: twoReply,
			want: &Page[models.PDPConfig]{Data: two, Page: 1},
		},
		{
			name: "the zero options", opts: &ListOptions{}, reply: oneReply,
			want: &Page[models.PDPConfig]{Data: one, Page: 1},
		},
		{
			name: "a page after the last", opts: &ListOptions{Page: 3, PerPage: 30},
			reply: noneReply, query: "page=3&per_page=30",
			want: &Page[models.PDPConfig]{Data: none, Page: 3, PerPage: 30},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(pdpConfigsRoute, tc.reply)
			got, err := resourceClient(t, api).PDPs.List(t.Context(), tc.opts)
			if err != nil {
				t.Fatalf("List returned %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" || got.Data == nil {
				t.Errorf("List returned a page that differs (-want +got), or nil Data:\n%s", diff)
			}
			if requests := api.Requests(); len(requests) != 1 ||
				requests[0].RawPath != pdpConfigsPath || requests[0].RawQuery != tc.query ||
				requests[0].Method != http.MethodGet {
				t.Errorf("List sent %+v, want one GET to %s?%s", requests, pdpConfigsPath,
					tc.query)
			}
		})
	}
}

// TestInvalidPDPConfigListOptions checks that a Page or a PerPage less than zero is an error that
// matches ErrInvalidConfig from List and All, and that neither sends a request.
func TestInvalidPDPConfigListOptions(t *testing.T) {
	for _, opts := range []ListOptions{{Page: -1}, {PerPage: -1}} {
		api := mockpermit.NewAPI(t)
		c := resourceClient(t, api)
		_, err := c.PDPs.List(t.Context(), &opts)
		_, errs := collect(t, c.PDPs.All(t.Context(), &opts))
		for _, err := range append([]error{err}, errs...) {
			if !errors.Is(err, ErrInvalidConfig) {
				t.Errorf("%+v: the call returned %v, want an error that matches ErrInvalidConfig",
					opts, err)
			}
		}
		if len(errs) != 1 {
			t.Errorf("%+v: All yielded the errors %v, want one", opts, errs)
		}
		api.AssertUntouched()
	}
}

// TestPDPConfigsUseTheScope checks that List and All act on the environment of the client's
// scope: without WithScope, the client looks up the scope of its API key once, and each call
// fills the route with the project and the environment of an environment-level key. A scope
// without an environment, that of a project-level or an organization-level key, is an error that
// matches ErrInvalidConfig and names the operation, and no call sends a request but the lookup.
func TestPDPConfigsUseTheScope(t *testing.T) {
	const path = "/v2/pdps/" + scopeProjectID + "/" + scopeEnvironmentID + "/configs"
	t.Run("an environment-level key", func(t *testing.T) {
		api := mockpermit.NewAPI(t)
		api.Handle(scopeRoute, scopeReply(t, ""))
		_, one := pdpConfigsOf(0, 1)
		_, none := pdpConfigsOf(0, 0)
		api.Handle(pdpConfigsRoute, one, one, none)
		c := projectClient(t, api)
		if _, err := c.PDPs.List(t.Context(), nil); err != nil {
			t.Errorf("List returned %v", err)
		}
		if n, errs := counted(t, c.PDPs.All(t.Context(), nil)); n != 1 || errs != nil {
			t.Errorf("All yielded %d configurations and the errors %v, want 1 and none", n, errs)
		}
		requests := api.Requests()
		if len(requests) != 4 || requests[0].RawPath != "/v2/api-key/scope" {
			t.Fatalf("the calls sent %+v, want the lookup of the scope, then a request of List "+
				"and two of All", requests)
		}
		for _, r := range requests[1:] {
			if r.RawPath != path {
				t.Errorf("a call sent its request to %s, want %s", r.RawPath, path)
			}
		}
	})
	for _, suffix := range []string{".project", ".organization"} {
		t.Run("the scope of the fixture"+suffix, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(scopeRoute, scopeReply(t, suffix))
			c := projectClient(t, api)
			_, err := c.PDPs.List(t.Context(), nil)
			_, errs := collect(t, c.PDPs.All(t.Context(), nil))
			if len(errs) != 1 {
				t.Fatalf("All yielded the errors %v, want one", errs)
			}
			for _, err := range []error{err, errs[0]} {
				if !errors.Is(err, ErrInvalidConfig) ||
					!strings.Contains(err.Error(), opListPDPConfigs) {
					t.Errorf("the call returned %v, want an error that matches ErrInvalidConfig "+
						"and names %s", err, opListPDPConfigs)
				}
			}
			if n := len(api.Requests()); n != 1 {
				t.Errorf("the calls sent %d requests, want only the lookup of the scope", n)
			}
		})
	}
}

// TestPDPConfigsListRetries checks that List, which changes nothing, sends its request again after
// a 503, as after a 429, with the default policy of retries.
func TestPDPConfigsListRetries(t *testing.T) {
	again := http.Header{"Retry-After": {"0"}}
	for _, status := range []int{http.StatusServiceUnavailable, http.StatusTooManyRequests} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			want, reply := pdpConfigsOf(0, 2)
			api := mockpermit.NewAPI(t)
			first := mockpermit.Reply{Status: status, Header: again, Body: `{}`}
			api.Handle(pdpConfigsRoute, first, reply)
			page, err := resourceClient(t, api).PDPs.List(t.Context(), nil)
			if err != nil || page == nil || !cmp.Equal(want, page.Data) {
				t.Errorf("List returned %+v and %v, want the page of the second request", page,
					err)
			}
			if n := len(api.Requests()); n != 2 {
				t.Errorf("List sent %d requests, want 2", n)
			}
		})
	}
}

// TestMalformedPDPConfigReplies checks that a reply in 200-299 that is not a JSON array of
// configurations is an *Error that names the model and holds nothing of the body, also a body
// that holds the credentials of a PDP, and no page and no configuration of the iterator; and that
// the client's Debug lines of these calls hold no credential of the bodies.
func TestMalformedPDPConfigReplies(t *testing.T) {
	const want = "permit: list_pdp_configs: GET /v2/pdps/{proj_id}/{env_id}/configs: status " +
		"200: the reply is not a valid list of models.PDPConfig"
	logger, logged := debugLog()
	for _, body := range []string{
		``, `null`, `"a"`, `[1]`, `{"data":[]}`, `{} {}`,
		`{"id":"c","client_secret":"` + pdpListedClientValue + `"}`,
		`[{"id":5,"client_secret":"` + pdpListedClientValue + `","opal_server_access_token":"` +
			pdpListedAccessValue + `"}]`,
	} {
		api := mockpermit.NewAPI(t)
		api.Handle(pdpConfigsRoute, mockpermit.Reply{Body: body}, mockpermit.Reply{Body: body})
		c := resourceClient(t, api, WithLogger(logger))
		page, err := c.PDPs.List(t.Context(), nil)
		if e := mustError(t, err); page != nil || e.Error() != want || e.Body != nil {
			t.Errorf("List of the reply %q returned %+v and\n%v\nwant no page and\n%s", body,
				page, err, want)
		}
		items, errs := collect(t, c.PDPs.All(t.Context(), nil))
		if items != nil || len(errs) != 1 || mustError(t, errs[0]).Error() != want {
			t.Errorf("All of the reply %q yielded %+v and %v, want only the error\n%s", body,
				items, errs, want)
		}
		printed := fmt.Sprintf("%v %+v %#v", err, err, errs)
		if strings.Contains(printed, pdpListedClientValue) ||
			strings.Contains(printed, pdpListedAccessValue) {
			t.Errorf("the errors of the reply %q hold a credential of its body: %s", body,
				printed)
		}
	}
	if bytes.Contains(logged(), []byte(pdpListedClientValue)) ||
		bytes.Contains(logged(), []byte(pdpListedAccessValue)) {
		t.Errorf("the Debug lines hold a credential of a reply:\n%s", logged())
	}
}

// TestPDPConfigsHoldNoCredential checks that List and All hold no credential of the PDPs of their
// reply, the client_secret and the opal_server_access_token of each configuration: the page and
// the configurations hold neither at any depth, and print neither with fmt, slog's text and JSON
// handlers or encoding/json, and the client's Debug lines of the calls hold neither. The
// credentials, which the registry names as the operation's ReplyCredentials, join the client's
// redaction: after the list, the error of a later call whose reply echoes them in its message
// holds the marker in their place, in its text, its Detail and its Body, and so does the
// client's Debug log. A client that did not list the configurations keeps them in the same error,
// which shows that the reply of the list added them.
func TestPDPConfigsHoldNoCredential(t *testing.T) {
	values := []string{pdpListedClientValue, pdpListedAccessValue}
	body, config := pdpConfigItem(1, pdpListedClientValue, pdpListedAccessValue)
	reply := mockpermit.Reply{Body: "[" + body + "]"}
	echo := mockpermit.Reply{
		Status: http.StatusBadRequest,
		Body: `{"detail":"the PDP ` + pdpListedClientValue + ` with ` + pdpListedAccessValue +
			` failed"}`,
	}
	logger, logged := debugLog()
	api := mockpermit.NewAPI(t)
	api.Handle(pdpConfigsRoute, reply, reply, mockpermit.Reply{Body: `[]`})
	api.Handle(pdpRefreshRoute, echo)
	c := resourceClient(t, api, WithLogger(logger))
	page, err := c.PDPs.List(t.Context(), nil)
	if err != nil {
		t.Fatalf("List returned %v", err)
	}
	items, errs := collect(t, c.PDPs.All(t.Context(), nil))
	want := []models.PDPConfig{config}
	if !cmp.Equal(want, page.Data) || !cmp.Equal(want, items) || errs != nil {
		t.Fatalf("List returned %+v and All %+v and %v, want %+v", page.Data, items, errs, want)
	}

	scanner := canary.NewScanner(values...)
	for _, value := range []any{page, items} {
		for _, credential := range values {
			if canary.Holds(value, credential) {
				t.Errorf("the configurations that the calls returned hold %s", credential)
			}
		}
		_, _ = fmt.Fprintf(scanner, "%v %+v %#v\n", value, value, value)
		encoded, jsonErr := json.Marshal(value)
		if jsonErr != nil {
			t.Fatal(jsonErr)
		}
		_, _ = scanner.Write(encoded)
		for _, newHandler := range []func(io.Writer) slog.Handler{
			func(w io.Writer) slog.Handler { return slog.NewTextHandler(w, nil) },
			func(w io.Writer) slog.Handler { return slog.NewJSONHandler(w, nil) },
		} {
			slog.New(newHandler(scanner)).Info("the PDPs", "configs", value)
		}
	}
	_, _ = scanner.Write(logged())
	scanner.Check(t)
	for _, credential := range values {
		if !c.secrets.Contains(credential) {
			t.Errorf("the credential %s that the list returned did not join the client's Set",
				credential)
		}
	}

	_, err = c.PDPs.Refresh(t.Context(), models.PDPDataRefreshRequest{})
	e := mustError(t, err)
	holdsAny := func(text string) bool {
		return strings.Contains(text, pdpListedClientValue) ||
			strings.Contains(text, pdpListedAccessValue)
	}
	if holdsAny(e.Error()) || holdsAny(e.Detail) || holdsAny(string(e.Body)) ||
		holdsAny(fmt.Sprintf("%+v %#v", err, e)) || strings.Count(e.Detail, redact.Marker) != 2 {
		t.Errorf("the error of a reply that echoes the credentials is %q, with the Detail %q "+
			"and the body %q; want the marker in place of each", e.Error(), e.Detail, e.Body)
	}
	if holdsAny(string(logged())) || !bytes.Contains(logged(), []byte(redact.Marker)) {
		t.Errorf("the Debug log holds a credential of a PDP, or no marker:\n%s", logged())
	}

	control := mockpermit.NewAPI(t)
	control.Handle(pdpRefreshRoute, echo)
	_, err = resourceClient(t, control).PDPs.Refresh(t.Context(), models.PDPDataRefreshRequest{})
	if e := mustError(t, err); !strings.Contains(e.Detail, pdpListedClientValue) ||
		!strings.Contains(e.Detail, pdpListedAccessValue) {
		t.Errorf("a client that did not list the configurations returned the Detail %q, want "+
			"the credentials as they are, as no pattern finds them", e.Detail)
	}
}

// TestPDPConfigErrorsHoldNoCredential checks that an error reply of the list whose body holds the
// credentials of a PDP under their fields, as a reply of the list does, is an *Error whose Body,
// text and Debug line hold the marker in their place, and neither credential.
func TestPDPConfigErrorsHoldNoCredential(t *testing.T) {
	body, _ := pdpConfigItem(1, pdpListedClientValue, pdpListedAccessValue)
	logger, logged := debugLog()
	api := mockpermit.NewAPI(t)
	api.Handle(pdpConfigsRoute, mockpermit.Reply{
		Status: http.StatusInternalServerError, Body: `{"detail":[` + body + `]}`,
	})
	c := resourceClient(t, api, WithLogger(logger), WithRetry(RetryPolicy{}))
	page, err := c.PDPs.List(t.Context(), nil)
	e := mustError(t, err)
	if page != nil || e.StatusCode != http.StatusInternalServerError ||
		bytes.Count(e.Body, []byte(redact.Marker)) != 2 {
		t.Errorf("List returned %+v and %#v, want no page and the 500 with the marker in place "+
			"of each credential in its body", page, e)
	}
	scanner := canary.NewScanner(pdpListedClientValue, pdpListedAccessValue)
	_, _ = fmt.Fprintf(scanner, "%v %+v %#v %s %s %s", err, err, e, e.Body, e.Detail, e.Error())
	_, _ = scanner.Write(logged())
	scanner.Check(t)
}

// TestPDPConfigsAfterClose checks that List and All return ErrClosed after Close, and send
// nothing, also without WithScope, whose lookup they do not send either.
func TestPDPConfigsAfterClose(t *testing.T) {
	api := mockpermit.NewAPI(t)
	c := projectClient(t, api)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	_, err := c.PDPs.List(t.Context(), nil)
	_, errs := collect(t, c.PDPs.All(t.Context(), nil))
	if !errors.Is(err, ErrClosed) || len(errs) != 1 || !errors.Is(errs[0], ErrClosed) {
		t.Errorf("List returned %v and All yielded %v after Close, want ErrClosed from each", err,
			errs)
	}
	api.AssertUntouched()
}

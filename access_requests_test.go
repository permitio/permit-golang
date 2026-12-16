package permit

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the access requests, as mockpermit.Server.Handle takes them, and the path of
// the access requests of accessRequestUser with the scope p and e.
const (
	accessRequestsPath = "/v2/facts/{proj_id}/{env_id}/access_requests/" +
		"{elements_config_id}/user/{user_id}/tenant/{tenant_id}"
	accessRequestPath           = accessRequestsPath + "/{access_request_id}"
	listAccessRequestsRoute     = "GET " + accessRequestsPath
	createAccessRequestRoute    = "POST " + accessRequestsPath
	getAccessRequestRoute       = "GET " + accessRequestPath
	approveAccessRequestRoute   = "PUT " + accessRequestPath + "/approve"
	denyAccessRequestRoute      = "PUT " + accessRequestPath + "/deny"
	cancelAccessRequestRoute    = "PUT " + accessRequestPath + "/cancel"
	reviewerAccessRequestRoute  = "PATCH " + accessRequestPath + "/reviewer"
	accessRequestsRaw           = "/v2/facts/p/e/access_requests/approvals/user/alice/tenant/acme"
	accessRequestEmptyPage      = `{"data":[],"total_count":0,"page_count":0}`
	accessRequestTestID         = "00000000-0000-4000-8000-000000000811"
	accessRequestReadBody       = `{"id":"` + accessRequestTestID + `","status":"pending"}`
	accessRequestForbiddenReply = `{"error_code":"FORBIDDEN","title":"Forbidden","message":"no"}`
)

// accessRequestUser is the ElementsUser of the tests: alice, in the tenant acme, through the
// config approvals.
var accessRequestUser = ElementsUser{
	ElementsConfigKey: "approvals", UserKey: "alice", TenantKey: "acme",
}

// accessRequestsOf returns the access requests r<from> to r<to-1>, with only an ID: an empty list
// when to is from.
func accessRequestsOf(from, to int) []models.AccessRequestList {
	items := make([]models.AccessRequestList, 0, to-from)
	for i := from; i < to; i++ {
		items = append(items, models.AccessRequestList{
			AccessRequestRead: models.AccessRequestRead{ID: "r" + strconv.Itoa(i)},
		})
	}
	return items
}

// accessRequestTestCall is a call of a method of the access requests, with the ID of its operation,
// its route and a reply of the API to it. Each call acts as user, and a method that acts on one
// access request takes id, which the others leave out of their requests.
type accessRequestTestCall struct {
	name  string
	op    string
	route string
	reply mockpermit.Reply
	call  func(ctx context.Context, c *Client, user ElementsUser, id string) error
}

// The calls of the methods of the access requests, by what their paths name: the ElementsUser,
// and one access request of it.
var (
	accessRequestUserCalls = []accessRequestTestCall{
		{
			name: "List", op: opListAccessRequests, route: listAccessRequestsRoute,
			reply: mockpermit.Reply{Body: accessRequestEmptyPage},
			call: func(ctx context.Context, c *Client, user ElementsUser, _ string) error {
				_, err := c.AccessRequests.List(ctx, user, nil)
				return err
			},
		},
		{
			name: "Create", op: opCreateAccessRequest, route: createAccessRequestRoute,
			reply: mockpermit.Reply{Body: accessRequestReadBody},
			call: func(ctx context.Context, c *Client, user ElementsUser, _ string) error {
				_, err := c.AccessRequests.Create(ctx, user, models.AccessRequestUserCreate{
					Details: models.AccessRequestCreateDetails{Tenant: "acme", Role: "editor"},
				})
				return err
			},
		},
	}
	accessRequestIDCalls = []accessRequestTestCall{
		{
			name: "Get", op: opGetAccessRequest, route: getAccessRequestRoute,
			reply: mockpermit.Reply{Body: accessRequestReadBody},
			call: func(ctx context.Context, c *Client, user ElementsUser, id string) error {
				_, err := c.AccessRequests.Get(ctx, user, id)
				return err
			},
		},
		{
			name: "Approve", op: opApproveAccessRequest, route: approveAccessRequestRoute,
			reply: mockpermit.Reply{Body: accessRequestReadBody},
			call: func(ctx context.Context, c *Client, user ElementsUser, id string) error {
				_, err := c.AccessRequests.Approve(ctx, user, id, models.AccessRequestReview{})
				return err
			},
		},
		{
			name: "Deny", op: opDenyAccessRequest, route: denyAccessRequestRoute,
			reply: mockpermit.Reply{Body: accessRequestReadBody},
			call: func(ctx context.Context, c *Client, user ElementsUser, id string) error {
				_, err := c.AccessRequests.Deny(ctx, user, id, models.AccessRequestReviewDeny{})
				return err
			},
		},
		{
			name: "Cancel", op: opCancelAccessRequest, route: cancelAccessRequestRoute,
			reply: mockpermit.Reply{Body: accessRequestReadBody},
			call: func(ctx context.Context, c *Client, user ElementsUser, id string) error {
				_, err := c.AccessRequests.Cancel(ctx, user, id)
				return err
			},
		},
		{
			name: "UpdateReviewer", op: opUpdateAccessRequestReviewer,
			route: reviewerAccessRequestRoute,
			reply: mockpermit.Reply{Body: accessRequestReadBody},
			call: func(ctx context.Context, c *Client, user ElementsUser, id string) error {
				_, err := c.AccessRequests.UpdateReviewer(ctx, user, id,
					models.AccessRequestReview{Role: "viewer"})
				return err
			},
		},
	}
)

// accessRequestCalls returns every call of accessRequestUserCalls and accessRequestIDCalls.
func accessRequestCalls() []accessRequestTestCall {
	return append(append([]accessRequestTestCall{}, accessRequestUserCalls...),
		accessRequestIDCalls...)
}

// TestAccessRequestsAllReadsEveryPage checks that All reads the 31 access requests of a list, in
// order, asking for each page in turn: up to the page whose requests reach the total_count of its
// reply, at a per_page of 30 and at the default per_page of 100, the most that the API gives on a
// page; and from page 2 on, when the options start there, up to the empty page after it. Each
// request goes to the access requests of the ElementsUser in the scope, with the filters of the
// options on each page.
func TestAccessRequestsAllReadsEveryPage(t *testing.T) {
	for _, tc := range []struct {
		name    string
		opts    *AccessRequestsListOptions
		replies []mockpermit.Reply
		want    []models.AccessRequestList
		queries []string
	}{
		{
			name: "per_page 30",
			opts: &AccessRequestsListOptions{ListOptions: ListOptions{PerPage: 30}},
			replies: []mockpermit.Reply{
				pageOf(t, accessRequestsOf(0, 30), `,"total_count":31,"page_count":30`),
				pageOf(t, accessRequestsOf(30, 31), `,"total_count":31,"page_count":1`),
			},
			want:    accessRequestsOf(0, 31),
			queries: []string{"page=1&per_page=30", "page=2&per_page=30"},
		},
		{
			name: "the default per_page",
			replies: []mockpermit.Reply{
				pageOf(t, accessRequestsOf(0, 31), `,"total_count":31,"page_count":31`),
			},
			want:    accessRequestsOf(0, 31),
			queries: []string{"page=1&per_page=100"},
		},
		{
			name: "from page 2, of pending requests",
			opts: &AccessRequestsListOptions{
				ListOptions: ListOptions{Page: 2, PerPage: 30},
				Status:      models.RequestStatusPending,
			},
			replies: []mockpermit.Reply{
				pageOf(t, accessRequestsOf(30, 31), `,"total_count":31,"page_count":1`),
				pageOf(t, accessRequestsOf(0, 0), `,"total_count":31,"page_count":0`),
			},
			want: accessRequestsOf(30, 31),
			queries: []string{
				"page=2&per_page=30&status=pending", "page=3&per_page=30&status=pending",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(listAccessRequestsRoute, tc.replies...)
			seq := resourceClient(t, api).AccessRequests.All(t.Context(), accessRequestUser,
				tc.opts)
			items, errs := collect(t, seq)
			if diff := cmp.Diff(tc.want, items); diff != "" || errs != nil {
				t.Errorf("All yielded the errors %v and access requests that differ "+
					"(-want +got):\n%s", errs, diff)
			}
			if diff := cmp.Diff(tc.queries, queries(api)); diff != "" {
				t.Errorf("the queries differ (-want +got):\n%s", diff)
			}
			for _, r := range api.Requests() {
				if r.RawPath != accessRequestsRaw {
					t.Errorf("All sent a request to %s, want %s", r.RawPath, accessRequestsRaw)
				}
			}
		})
	}
}

// TestAccessRequestsAllReadsTheOptionsOnce checks that All keeps the options of its call, so that
// a later change to them changes no request, that a loop that breaks asks for no other page, and
// that each loop over the iterator reads the access requests again from the first page.
func TestAccessRequestsAllReadsTheOptionsOnce(t *testing.T) {
	api := mockpermit.NewAPI(t)
	two := pageOf(t, accessRequestsOf(0, 2), `,"total_count":4,"page_count":2`)
	api.Handle(listAccessRequestsRoute, two, two)
	opts := &AccessRequestsListOptions{ListOptions: ListOptions{PerPage: 2}, Role: "editor"}
	seq := resourceClient(t, api).AccessRequests.All(t.Context(), accessRequestUser, opts)
	opts.Page, opts.PerPage, opts.Role = 5, 50, "viewer"
	for loop := 1; loop <= 2; loop++ {
		for request, err := range seq {
			if err != nil || request.ID != "r0" {
				t.Errorf("loop %d yielded %+v and %v first, want the access request r0", loop,
					request, err)
			}
			break
		}
	}
	first := "page=1&per_page=2&role=editor"
	if diff := cmp.Diff([]string{first, first}, queries(api)); diff != "" {
		t.Errorf("the queries differ (-want +got):\n%s", diff)
	}
}

// TestAccessRequestsAllYieldsAnErrorOnce checks that a page that fails ends All with its error,
// once, after the access requests of the pages before it.
func TestAccessRequestsAllYieldsAnErrorOnce(t *testing.T) {
	api := mockpermit.NewAPI(t)
	api.Handle(listAccessRequestsRoute,
		pageOf(t, accessRequestsOf(0, 30), `,"total_count":60`),
		mockpermit.Reply{Status: http.StatusForbidden, Body: accessRequestForbiddenReply})
	opts := &AccessRequestsListOptions{ListOptions: ListOptions{PerPage: 30}}
	items, errs := collect(t, resourceClient(t, api).AccessRequests.All(t.Context(),
		accessRequestUser, opts))
	if len(items) != 30 || len(errs) != 1 || !errors.Is(errs[0], ErrForbidden) {
		t.Errorf("All yielded %d access requests and the errors %v, want 30 and one error that "+
			"matches ErrForbidden", len(items), errs)
	}
	if n := len(api.Requests()); n != 2 {
		t.Errorf("All sent %d requests, want 2", n)
	}
}

// TestAccessRequestsAllGetsTheScopeInEachLoop checks that All, without WithScope, looks up the
// scope in each loop over the iterator, before its first page, and not when it is called: a
// lookup that fails ends that loop with its error, and the next loop looks the scope up again.
func TestAccessRequestsAllGetsTheScopeInEachLoop(t *testing.T) {
	api := mockpermit.NewAPI(t)
	api.Handle(scopeRoute,
		mockpermit.Reply{Status: http.StatusForbidden, Body: accessRequestForbiddenReply},
		scopeReply(t, ""))
	api.Handle(listAccessRequestsRoute,
		pageOf(t, accessRequestsOf(0, 1), `,"total_count":1,"page_count":1`))
	seq := projectClient(t, api).AccessRequests.All(t.Context(), accessRequestUser, nil)
	if items, errs := collect(t, seq); len(items) != 0 || len(errs) != 1 ||
		!errors.Is(errs[0], ErrForbidden) {
		t.Errorf("the first loop yielded %d access requests and the errors %v, want one error "+
			"that matches ErrForbidden", len(items), errs)
	}
	if items, errs := collect(t, seq); len(items) != 1 || errs != nil {
		t.Errorf("the second loop yielded %d access requests and the errors %v, want 1",
			len(items), errs)
	}
	var paths []string
	for _, r := range api.Requests() {
		paths = append(paths, r.RawPath)
	}
	want := []string{
		"/v2/api-key/scope", "/v2/api-key/scope",
		"/v2/facts/" + scopeProjectID + "/" + scopeEnvironmentID +
			"/access_requests/approvals/user/alice/tenant/acme",
	}
	if diff := cmp.Diff(want, paths); diff != "" {
		t.Errorf("the requests differ (-want +got):\n%s", diff)
	}
}

// TestAccessRequestsListReturnsAPage checks the page that List returns: the access requests of
// the reply in its order, the page and the per_page that it asked for, page 1 and no query for
// nil options, and the counts that the reply reports. A page without access requests has an
// empty list, not nil.
func TestAccessRequestsListReturnsAPage(t *testing.T) {
	for _, tc := range []struct {
		name  string
		opts  *AccessRequestsListOptions
		reply mockpermit.Reply
		query string
		want  *Page[models.AccessRequestList]
	}{
		{
			name:  "nil options",
			reply: pageOf(t, accessRequestsOf(0, 2), `,"total_count":2,"page_count":2`),
			want: &Page[models.AccessRequestList]{
				Data: accessRequestsOf(0, 2), Page: 1, TotalCount: new(2), PageCount: new(2),
			},
		},
		{
			name:  "a page of one",
			opts:  &AccessRequestsListOptions{ListOptions: ListOptions{Page: 3, PerPage: 1}},
			reply: pageOf(t, accessRequestsOf(0, 1), `,"total_count":3`),
			query: "page=3&per_page=1",
			want: &Page[models.AccessRequestList]{
				Data: accessRequestsOf(0, 1), Page: 3, PerPage: 1, TotalCount: new(3),
			},
		},
		{
			name:  "no access requests",
			opts:  &AccessRequestsListOptions{},
			reply: mockpermit.Reply{Body: accessRequestEmptyPage},
			want: &Page[models.AccessRequestList]{
				Data: []models.AccessRequestList{}, Page: 1, TotalCount: new(0),
				PageCount: new(0),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(listAccessRequestsRoute, tc.reply)
			got, err := resourceClient(t, api).AccessRequests.List(t.Context(),
				accessRequestUser, tc.opts)
			if err != nil {
				t.Fatalf("List returned %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" || got.Data == nil {
				t.Errorf("List returned a page that differs (-want +got), or nil Data:\n%s", diff)
			}
			if requests := api.Requests(); len(requests) != 1 ||
				requests[0].RawPath != accessRequestsRaw || requests[0].RawQuery != tc.query {
				t.Errorf("List sent %+v, want one request to %s?%s", requests,
					accessRequestsRaw, tc.query)
			}
		})
	}
}

// TestAccessRequestsListFilters checks the query of each filter of the options: a filter that is
// set is sent in its query parameter, as it is given, escaped where it holds characters that a
// query escapes, and the resource instance in resource_instance_id; a filter that is not set is
// not sent, and the status is sent as the value of the enum, a value that the SDK does not know
// too.
func TestAccessRequestsListFilters(t *testing.T) {
	for _, tc := range []struct {
		name  string
		opts  AccessRequestsListOptions
		query string
	}{
		{
			"the status",
			AccessRequestsListOptions{Status: models.RequestStatusDenied},
			"status=denied",
		},
		{
			"a status the SDK does not know",
			AccessRequestsListOptions{Status: "expired"},
			"status=expired",
		},
		{"the role", AccessRequestsListOptions{Role: "editor"}, "role=editor"},
		{"the resource", AccessRequestsListOptions{Resource: "document"}, "resource=document"},
		{
			"the resource instance",
			AccessRequestsListOptions{ResourceInstance: "a b&c=d"},
			"resource_instance_id=a+b%26c%3Dd",
		},
		{
			"every filter and the page",
			AccessRequestsListOptions{
				ListOptions: ListOptions{Page: 2, PerPage: 5},
				Status:      models.RequestStatusApproved, Role: fixtures.UUIDKey,
				Resource: "document", ResourceInstance: "readme",
			},
			"page=2&per_page=5&resource=document&resource_instance_id=readme&role=" +
				fixtures.UUIDKey + "&status=approved",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(listAccessRequestsRoute, mockpermit.Reply{Body: accessRequestEmptyPage})
			_, err := resourceClient(t, api).AccessRequests.List(t.Context(), accessRequestUser,
				&tc.opts)
			if err != nil {
				t.Fatalf("List returned %v", err)
			}
			if requests := api.Requests(); len(requests) != 1 ||
				requests[0].RawQuery != tc.query {
				t.Errorf("List sent %+v, want one request with the query %s", requests, tc.query)
			}
		})
	}
}

// TestInvalidAccessRequestListOptions checks that a Page or a PerPage less than zero is an error
// that matches ErrInvalidConfig from List and from All, which yields it once, and that neither
// sends a request.
func TestInvalidAccessRequestListOptions(t *testing.T) {
	for _, page := range []ListOptions{{Page: -1}, {PerPage: -1}} {
		api := mockpermit.NewAPI(t)
		c := resourceClient(t, api)
		opts := &AccessRequestsListOptions{ListOptions: page}
		_, listErr := c.AccessRequests.List(t.Context(), accessRequestUser, opts)
		_, allErrs := collect(t, c.AccessRequests.All(t.Context(), accessRequestUser, opts))
		if !errors.Is(listErr, ErrInvalidConfig) || len(allErrs) != 1 ||
			!errors.Is(allErrs[0], ErrInvalidConfig) {
			t.Errorf("%+v: List returned %v and All yielded %v, want one error each that matches "+
				"ErrInvalidConfig", page, listErr, allErrs)
		}
		api.AssertUntouched()
	}
}

// TestAccessRequestsUseTheScope checks that the calls of the access requests act on the
// environment of the client's scope. Without WithScope, the client looks up the scope of its API
// key once, and each call, and the page of a loop over All, fills the route with the project and
// the environment of an environment-level key. A client with WithFactsViaPDP and WithWaitForSync
// sends them to the API too, with no header of a wait for sync, and sends nothing to the PDP,
// whose server fails the test when anything reaches it. A scope without an environment, that of
// a project-level or an organization-level key, is an error that matches ErrInvalidConfig and
// names the operation, and no call sends a request but the lookup.
func TestAccessRequestsUseTheScope(t *testing.T) {
	const prefix = "/v2/facts/" + scopeProjectID + "/" + scopeEnvironmentID +
		"/access_requests/approvals/user/alice/tenant/acme"
	for _, tc := range []struct {
		name string
		opts []Option
	}{
		{"an environment-level key", nil},
		{"an environment-level key with WithFactsViaPDP", []Option{
			WithFactsViaPDP(), WithWaitForSync(time.Second, WithSyncPolicy(SyncPolicyFail)),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(scopeRoute, scopeReply(t, ""))
			for _, m := range accessRequestCalls() {
				replies := []mockpermit.Reply{m.reply}
				if m.op == opListAccessRequests {
					replies = append(replies, m.reply)
				}
				api.Handle(m.route, replies...)
			}
			c := projectClient(t, api, tc.opts...)
			if _, errs := collect(t, c.AccessRequests.All(t.Context(), accessRequestUser,
				nil)); errs != nil {
				t.Errorf("All yielded the errors %v", errs)
			}
			for _, m := range accessRequestCalls() {
				err := m.call(t.Context(), c, accessRequestUser, accessRequestTestID)
				if err != nil {
					t.Errorf("the call of %s returned %v", m.op, err)
				}
			}
			requests := api.Requests()
			if len(requests) != len(accessRequestCalls())+2 ||
				requests[0].RawPath != "/v2/api-key/scope" {
				t.Fatalf("the calls sent %+v, want the lookup of the scope, the page of All "+
					"and one request for each of the %d calls", requests,
					len(accessRequestCalls()))
			}
			for _, r := range requests[1:] {
				if !strings.HasPrefix(r.RawPath, prefix) ||
					r.Header.Get("X-Wait-Timeout") != "" ||
					r.Header.Get("X-Timeout-Policy") != "" {
					t.Errorf("a call sent %s with the headers %v, want a path under %s "+
						"without a wait", r.RawPath, r.Header, prefix)
				}
			}
		})
	}
	for _, suffix := range []string{".project", ".organization"} {
		t.Run("the scope of the fixture"+suffix, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(scopeRoute, scopeReply(t, suffix))
			c := projectClient(t, api)
			for _, m := range accessRequestCalls() {
				err := m.call(t.Context(), c, accessRequestUser, accessRequestTestID)
				if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), m.op) {
					t.Errorf("the call of %s returned %v, want an error that matches "+
						"ErrInvalidConfig and names %s", m.op, err, m.op)
				}
			}
			_, errs := collect(t, c.AccessRequests.All(t.Context(), accessRequestUser, nil))
			if len(errs) != 1 || !errors.Is(errs[0], ErrInvalidConfig) {
				t.Errorf("All yielded %v, want one error that matches ErrInvalidConfig", errs)
			}
			if n := len(api.Requests()); n != 1 {
				t.Errorf("the calls sent %d requests, want only the lookup of the scope", n)
			}
		})
	}
}

// TestAccessRequestKeysInThePath checks that each method sends the config, the user and the
// tenant of its ElementsUser, and the ID of the access request, each as one segment of the path,
// in that order, after the project and the environment of the scope: a key with |, @, +, -, .
// and _, the shape of a UUID, a leading dot and dots inside it, each as it is, but the |, which
// the path escapes.
func TestAccessRequestKeysInThePath(t *testing.T) {
	for _, key := range []string{
		"a|b", "alice+dev@example.com", fixtures.UUIDKey, ".hidden", "v2..x", "a_b-c",
		"00000000000040008000000000000811",
	} {
		segment := strings.ReplaceAll(key, "|", "%7C")
		users := map[string]ElementsUser{
			"/v2/facts/p/e/access_requests/" + segment + "/user/alice/tenant/acme": {
				ElementsConfigKey: key, UserKey: "alice", TenantKey: "acme",
			},
			"/v2/facts/p/e/access_requests/approvals/user/" + segment + "/tenant/acme": {
				ElementsConfigKey: "approvals", UserKey: key, TenantKey: "acme",
			},
			"/v2/facts/p/e/access_requests/approvals/user/alice/tenant/" + segment: {
				ElementsConfigKey: "approvals", UserKey: "alice", TenantKey: key,
			},
		}
		for path, user := range users {
			for _, m := range accessRequestCalls() {
				api := mockpermit.NewAPI(t)
				api.Handle(m.route, m.reply)
				if err := m.call(t.Context(), resourceClient(t, api), user, "r1"); err != nil {
					t.Errorf("%s as %+v returned %v", m.name, user, err)
				}
				want := path
				if requests := api.Requests(); len(requests) != 1 ||
					!strings.HasPrefix(requests[0].RawPath, want) {
					t.Errorf("%s as %+v sent %+v, want one request under %s", m.name, user,
						requests, want)
				}
			}
		}
		for _, m := range accessRequestIDCalls {
			api := mockpermit.NewAPI(t)
			api.Handle(m.route, m.reply)
			err := m.call(t.Context(), resourceClient(t, api), accessRequestUser, key)
			want := accessRequestsRaw + "/" + segment
			if requests := api.Requests(); err != nil || len(requests) != 1 ||
				(requests[0].RawPath != want && !strings.HasPrefix(requests[0].RawPath, want+"/")) {
				t.Errorf("%s(%q) returned %v and sent %+v, want one request to %s", m.name, key,
					err, requests, want)
			}
		}
	}
}

// TestAccessRequestKeysWithOtherCharacters checks that a value of the ElementsUser, or an ID of an
// access request, with a character other than an ASCII letter, a digit or one of | @ + - . and _,
// such as a slash, a percent sign, a space, a question mark, a hash, a colon or a letter outside
// ASCII, is an error that matches ErrInvalidConfig and names the operation and the placeholder,
// with no request at all, not even the lookup of the scope; and that a value that is empty, . or
// .. is an error that matches ErrInvalidConfig and names the placeholder, with no request for the
// operation. All yields such an error once.
func TestAccessRequestKeysWithOtherCharacters(t *testing.T) {
	type place struct {
		placeholder string
		user        func(key string) ElementsUser
		id          bool
	}
	places := []place{
		{"{elements_config_id}", func(k string) ElementsUser {
			return ElementsUser{ElementsConfigKey: k, UserKey: "alice", TenantKey: "acme"}
		}, false},
		{"{user_id}", func(k string) ElementsUser {
			return ElementsUser{ElementsConfigKey: "approvals", UserKey: k, TenantKey: "acme"}
		}, false},
		{"{tenant_id}", func(k string) ElementsUser {
			return ElementsUser{ElementsConfigKey: "approvals", UserKey: "alice", TenantKey: k}
		}, false},
		{"{access_request_id}", func(string) ElementsUser { return accessRequestUser }, true},
	}
	run := func(t *testing.T, key string, p place, m accessRequestTestCall, c *Client) error {
		t.Helper()
		id := "r1"
		if p.id {
			id = key
		}
		return m.call(t.Context(), c, p.user(key), id)
	}
	for _, key := range []string{
		"a/b", "../bob", "50%", "a%2Fb", "a b", "a?b", "a#b", "a:b", "é", "bob\n", "a\\b",
	} {
		for _, p := range places {
			calls := accessRequestCalls()
			if p.id {
				calls = accessRequestIDCalls
			}
			for _, m := range calls {
				api := mockpermit.NewAPI(t)
				err := run(t, key, p, m, projectClient(t, api))
				if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), m.op) ||
					!strings.Contains(err.Error(), p.placeholder) ||
					!strings.Contains(err.Error(), "| @ + - . _") {
					t.Errorf("%s with %q in %s returned %v, want an error that matches "+
						"ErrInvalidConfig and names %s and %s", m.name, key, p.placeholder, err,
						m.op, p.placeholder)
				}
				api.AssertUntouched()
			}
			if !p.id {
				api := mockpermit.NewAPI(t)
				_, errs := collect(t, projectClient(t, api).AccessRequests.All(t.Context(),
					p.user(key), nil))
				if len(errs) != 1 || !errors.Is(errs[0], ErrInvalidConfig) {
					t.Errorf("All with %q in %s yielded %v, want one error that matches "+
						"ErrInvalidConfig", key, p.placeholder, errs)
				}
				api.AssertUntouched()
			}
		}
	}
	for _, key := range []string{"", ".", ".."} {
		for _, p := range places {
			calls := accessRequestCalls()
			if p.id {
				calls = accessRequestIDCalls
			}
			for _, m := range calls {
				api := mockpermit.NewAPI(t)
				err := run(t, key, p, m, resourceClient(t, api))
				if !errors.Is(err, ErrInvalidConfig) ||
					!strings.Contains(err.Error(), p.placeholder) {
					t.Errorf("%s with %q in %s returned %v, want an error that matches "+
						"ErrInvalidConfig and names %s", m.name, key, p.placeholder, err,
						p.placeholder)
				}
				api.AssertUntouched()
			}
		}
	}
}

// TestAccessRequestErrorStatuses checks that the error statuses with which the API answers a user
// who may not act are *Errors that match their sentinels: 401, when the user has no role in the
// tenant, ErrUnauthorized; 403, when the permission level of the user does not let the user act,
// ErrForbidden; and 404, when the environment has no such config or request, ErrNotFound.
func TestAccessRequestErrorStatuses(t *testing.T) {
	for status, sentinel := range map[int]error{
		http.StatusUnauthorized: ErrUnauthorized,
		http.StatusForbidden:    ErrForbidden,
		http.StatusNotFound:     ErrNotFound,
	} {
		for _, m := range accessRequestCalls() {
			api := mockpermit.NewAPI(t)
			api.Handle(m.route, mockpermit.Reply{Status: status, Body: `{"detail":"no"}`})
			err := m.call(t.Context(), resourceClient(t, api), accessRequestUser,
				accessRequestTestID)
			if e := mustError(t, err); !errors.Is(err, sentinel) || e.StatusCode != status ||
				e.Op != m.op || e.Detail != "no" {
				t.Errorf("%s that the API answers with %d returned %v, want the *Error of %s "+
					"that matches %v", m.name, status, err, m.op, sentinel)
			}
		}
	}
}

// TestAccessRequestApproveRole checks that Approve with a review that names a role is an error
// that matches ErrInvalidConfig with the message of its rule, which names the operation, and sends
// no request, not even the lookup of the scope, as the API assigns the role of the request
// whatever the review names; and that after Close, it returns ErrClosed and sends no request.
func TestAccessRequestApproveRole(t *testing.T) {
	api := mockpermit.NewAPI(t)
	c := projectClient(t, api)
	review := models.AccessRequestReview{ReviewerComment: "Welcome", Role: "viewer"}
	_, err := c.AccessRequests.Approve(t.Context(), accessRequestUser, accessRequestTestID, review)
	want := (&configError{
		setting: opApproveAccessRequest + ": AccessRequestReview",
		rule:    validate.AccessRequestApproveRole,
	}).Error()
	if !errors.Is(err, ErrInvalidConfig) || err.Error() != want {
		t.Errorf("Approve with the role %s returned %v, want %s", review.Role, err, want)
	}
	if closeErr := c.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	_, err = c.AccessRequests.Approve(t.Context(), accessRequestUser, accessRequestTestID, review)
	if !errors.Is(err, ErrClosed) {
		t.Errorf("Approve with a role after Close returned %v, want ErrClosed", err)
	}
	api.AssertUntouched()
}

// TestAccessRequestBodies checks the bodies of Create, Approve, Deny and UpdateReviewer byte for
// byte against the golden files in testdata/golden: a create with every field, whose values keep
// <, > and & as they are, and one with the required fields only, which leaves out the reason, the
// resource and the resource instance; a review with every field, which Approve sends without its
// role, as it refuses a role, and the zero review, which sends {}. Cancel sends no body.
func TestAccessRequestBodies(t *testing.T) {
	every := models.AccessRequestUserCreate{
		Details: models.AccessRequestCreateDetails{
			Tenant: "acme", Role: "editor", Resource: "document",
			ResourceInstance: "readme",
		},
		Reason: "<docs> & " + fixtures.LineSeparator + "specs",
	}
	required := models.AccessRequestUserCreate{
		Details: models.AccessRequestCreateDetails{Tenant: "acme", Role: "editor"},
	}
	review := models.AccessRequestReview{ReviewerComment: "<ok> & go", Role: "viewer"}
	create := func(r models.AccessRequestUserCreate) func(context.Context, *Client) error {
		return func(ctx context.Context, c *Client) error {
			_, err := c.AccessRequests.Create(ctx, accessRequestUser, r)
			return err
		}
	}
	approve := func(r models.AccessRequestReview) func(context.Context, *Client) error {
		return func(ctx context.Context, c *Client) error {
			_, err := c.AccessRequests.Approve(ctx, accessRequestUser, accessRequestTestID, r)
			return err
		}
	}
	deny := func(r models.AccessRequestReviewDeny) func(context.Context, *Client) error {
		return func(ctx context.Context, c *Client) error {
			_, err := c.AccessRequests.Deny(ctx, accessRequestUser, accessRequestTestID, r)
			return err
		}
	}
	reviewer := func(r models.AccessRequestReview) func(context.Context, *Client) error {
		return func(ctx context.Context, c *Client) error {
			_, err := c.AccessRequests.UpdateReviewer(ctx, accessRequestUser,
				accessRequestTestID, r)
			return err
		}
	}
	for _, tc := range []struct {
		golden string
		route  string
		call   func(context.Context, *Client) error
	}{
		{"create_access_request.every-field.golden", createAccessRequestRoute, create(every)},
		{"create_access_request.required.golden", createAccessRequestRoute, create(required)},
		{
			"approve_access_request.every-field.golden", approveAccessRequestRoute,
			approve(models.AccessRequestReview{ReviewerComment: review.ReviewerComment}),
		},
		{
			"approve_access_request.zero.golden", approveAccessRequestRoute,
			approve(models.AccessRequestReview{}),
		},
		{
			"deny_access_request.every-field.golden", denyAccessRequestRoute,
			deny(models.AccessRequestReviewDeny{ReviewerComment: "<no> & go"}),
		},
		{
			"deny_access_request.zero.golden", denyAccessRequestRoute,
			deny(models.AccessRequestReviewDeny{}),
		},
		{
			"update_access_request_reviewer.every-field.golden", reviewerAccessRequestRoute,
			reviewer(review),
		},
		{
			"update_access_request_reviewer.zero.golden", reviewerAccessRequestRoute,
			reviewer(models.AccessRequestReview{}),
		},
	} {
		t.Run(tc.golden, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(tc.route, mockpermit.Reply{Body: accessRequestReadBody})
			if err := tc.call(t.Context(), resourceClient(t, api)); err != nil {
				t.Fatalf("the call returned %v", err)
			}
			requests := api.Requests()
			if len(requests) != 1 {
				t.Fatalf("the call sent %d requests, want 1", len(requests))
			}
			requests[0].ExpectBytes(t, filepath.Join("testdata", "golden", tc.golden))
		})
	}
	t.Run("cancel", func(t *testing.T) {
		api := mockpermit.NewAPI(t)
		api.Handle(cancelAccessRequestRoute, mockpermit.Reply{Body: accessRequestReadBody})
		_, err := resourceClient(t, api).AccessRequests.Cancel(t.Context(), accessRequestUser,
			accessRequestTestID)
		if err != nil {
			t.Fatalf("Cancel returned %v", err)
		}
		if requests := api.Requests(); len(requests) != 1 || len(requests[0].Body) != 0 {
			t.Errorf("Cancel sent %+v, want one request without a body", requests)
		}
	})
}

// TestAccessRequestRetries checks when a call of the access requests sends its request again:
// Create, which the API may have acted on, after a 429 only, so a 503 ends it after one request;
// the other calls, which do the same when sent twice, after a 503 too.
func TestAccessRequestRetries(t *testing.T) {
	again := http.Header{"Retry-After": {"0"}}
	limited := mockpermit.Reply{Status: http.StatusTooManyRequests, Header: again, Body: `{}`}
	unavailable := mockpermit.Reply{
		Status: http.StatusServiceUnavailable, Header: again, Body: `{}`,
	}
	type retryCase struct {
		name    string
		route   string
		replies []mockpermit.Reply
		call    func(c *Client) error
		status  int
	}
	var tests []retryCase
	for _, m := range accessRequestCalls() {
		call := func(c *Client) error {
			return m.call(t.Context(), c, accessRequestUser, accessRequestTestID)
		}
		if m.op == opCreateAccessRequest {
			tests = append(tests,
				retryCase{
					name: m.name + " after a 429", route: m.route,
					replies: []mockpermit.Reply{limited, m.reply}, call: call,
				},
				retryCase{
					name: m.name + " after a 503", route: m.route,
					replies: []mockpermit.Reply{unavailable}, call: call,
					status: http.StatusServiceUnavailable,
				})
			continue
		}
		tests = append(tests, retryCase{
			name: m.name + " after a 503", route: m.route,
			replies: []mockpermit.Reply{unavailable, m.reply}, call: call,
		})
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(tc.route, tc.replies...)
			err := tc.call(resourceClient(t, api, WithRetry(RetryPolicy{MaxRetries: 1})))
			if tc.status == 0 && err != nil {
				t.Errorf("the call returned %v, want the result of the second request", err)
			}
			if tc.status != 0 && mustError(t, err).StatusCode != tc.status {
				t.Errorf("the call returned %v, want the error of status %d", err, tc.status)
			}
			if n := len(api.Requests()); n != len(tc.replies) {
				t.Errorf("the call sent %d requests, want %d", n, len(tc.replies))
			}
		})
	}
}

// TestMalformedAccessRequestReplies checks that a reply in 200-299 that is not an access request,
// or for the list not the paginated object of them, such as a JSON array or an object without
// data, is an *Error that names the model of the operation, and nothing else.
func TestMalformedAccessRequestReplies(t *testing.T) {
	const prefix = "permit: "
	for _, m := range accessRequestCalls() {
		if m.op == opListAccessRequests {
			continue
		}
		method, path, _ := strings.Cut(m.route, " ")
		model := map[string]string{
			opApproveAccessRequest: "AccessRequestApproved",
			opDenyAccessRequest:    "AccessRequestDenied",
			opCancelAccessRequest:  "AccessRequestCanceled",
		}[m.op]
		if model == "" {
			model = "AccessRequestRead"
		}
		want := prefix + m.op + ": " + method + " " + path +
			": status 200: the reply is not a valid models." + model
		for _, body := range []string{
			``, `null`, `[]`, `"c"`, `{"id":1}`, `{"access_request_details":{"role":1}}`,
			`{} {}`,
		} {
			api := mockpermit.NewAPI(t)
			api.Handle(m.route, mockpermit.Reply{Body: body})
			err := m.call(t.Context(), resourceClient(t, api), accessRequestUser,
				accessRequestTestID)
			if e := mustError(t, err); e.Error() != want {
				t.Errorf("%s of the reply %q returned\n%v\nwant\n%s", m.name, body, err, want)
			}
		}
	}
	model := "list_access_requests: GET " + accessRequestsPath +
		": status 200: the reply is not a valid list of models.AccessRequestList"
	for _, body := range []string{
		``, `null`, `"c"`, `[]`, `[{"id":"r0"}]`, `{"total_count":0}`,
		`{"data":null,"total_count":0}`, `{"data":[{"id":1}],"total_count":1}`,
		`{"data":[],"total_count":"0"}`,
	} {
		api := mockpermit.NewAPI(t)
		api.Handle(listAccessRequestsRoute, mockpermit.Reply{Body: body})
		got, err := resourceClient(t, api).AccessRequests.List(t.Context(), accessRequestUser,
			nil)
		if e := mustError(t, err); got != nil || e.Error() != prefix+model {
			t.Errorf("List of the reply %q returned %+v and\n%v\nwant no page and\n%s", body, got,
				err, prefix+model)
		}
	}
}

// TestAccessRequestsAfterClose checks that every call of the access requests after Close returns
// an error that matches ErrClosed and sends no request, even with a key that the call refuses.
func TestAccessRequestsAfterClose(t *testing.T) {
	api := mockpermit.NewAPI(t)
	c := projectClient(t, api)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	var errs []error
	for _, m := range accessRequestCalls() {
		errs = append(errs, m.call(t.Context(), c, accessRequestUser, accessRequestTestID),
			m.call(t.Context(), c, ElementsUser{UserKey: "a/b"}, "a/b"))
	}
	for _, user := range []ElementsUser{accessRequestUser, {UserKey: "a/b"}} {
		_, allErrs := collect(t, c.AccessRequests.All(t.Context(), user, nil))
		if len(allErrs) != 1 {
			t.Errorf("All of %+v after Close yielded %v, want ErrClosed once", user, allErrs)
		}
		errs = append(errs, allErrs...)
	}
	for i, err := range errs {
		if !errors.Is(err, ErrClosed) {
			t.Errorf("call %d after Close returned %v, want ErrClosed", i, err)
		}
	}
	api.AssertUntouched()
}

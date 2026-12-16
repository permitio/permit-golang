package permit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// The routes of the configs of Permit Elements, as mockpermit.Server.Handle takes them, and the
// paths of the configs with the scope p and e: that of the list, and that of the delete, which
// has no /config segment.
const (
	elementsConfigsPath         = "/v2/elements/{proj_id}/{env_id}/config"
	elementsConfigPath          = elementsConfigsPath + "/{elements_config_id}"
	listElementsConfigsRoute    = "GET " + elementsConfigsPath
	createElementsConfigRoute   = "POST " + elementsConfigsPath
	getElementsConfigRoute      = "GET " + elementsConfigPath
	updateElementsConfigRoute   = "PATCH " + elementsConfigPath
	deleteElementsConfigRoute   = "DELETE /v2/elements/{proj_id}/{env_id}/{elements_config_id}"
	elementsConfigsRaw          = "/v2/elements/p/e/config"
	elementsConfigDeleteRawBase = "/v2/elements/p/e"
	elementsConfigEmptyPage     = `{"data":[],"total_count":0,"page_count":0}`
)

// The credentials of the tests of the bearer tokens of the webhooks of the configs. None has the
// shape of a Permit API key, which the client hides whatever it holds, so only the scrub of the
// field bearer_token and the client's Set hide them.
const (
	elementsHookValue      = "opaque-hook-value"
	elementsOtherHookValue = "opaque-other-hook-value"
)

// elementsConfigReadBody is the body of a reply of the API that holds a config, as each call of
// one config returns it.
const elementsConfigReadBody = `{"key":"user-management","id":` +
	`"00000000-0000-4000-8000-000000000501","name":"User management",` +
	`"elements_type":"user_management","settings":{},"roles_to_levels":{}}`

// elementsConfigFields is the config of the tests, as a create sends it.
var elementsConfigFields = models.ElementsConfigCreate{
	Key: "user-management", Name: "User management",
	ElementsType: models.ElementsTypeUserManagement,
	Settings:     map[string]any{"primary_color": "#3366ff"},
	RolesToLevels: map[models.ElementsPermissionLevel][]string{
		models.ElementsPermissionLevel1: {"admin"},
	},
}

// elementsConfigsOf returns the configs c<from> to c<to-1>, with only a key: an empty list when
// to is from.
func elementsConfigsOf(from, to int) []models.ElementsConfigRead {
	items := make([]models.ElementsConfigRead, 0, to-from)
	for i := from; i < to; i++ {
		items = append(items, models.ElementsConfigRead{Key: "c" + strconv.Itoa(i)})
	}
	return items
}

// elementsConfigArray returns the reply of the API that holds the configs c<from> to c<to-1> as
// a JSON array, the other form of the list's reply.
func elementsConfigArray(from, to int) mockpermit.Reply {
	bodies := make([]string, 0, to-from)
	for i := from; i < to; i++ {
		bodies = append(bodies, `{"key":"c`+strconv.Itoa(i)+`"}`)
	}
	return mockpermit.Reply{Body: "[" + strings.Join(bodies, ",") + "]"}
}

// elementsConfigCall is a call of a method of the configs, with the ID of its operation, its
// route and a reply of the API to it. Each call takes the key of a config, which a method that
// names no config leaves out of its request.
type elementsConfigCall struct {
	name  string
	op    string
	route string
	reply mockpermit.Reply
	call  func(ctx context.Context, c *Client, key string) error
}

// The calls of the methods of the configs, by what their paths name: nothing but the scope, and
// one config.
var (
	elementsConfigListCalls = []elementsConfigCall{
		{
			name: "List", op: opListElementsConfigs, route: listElementsConfigsRoute,
			reply: mockpermit.Reply{Body: elementsConfigEmptyPage},
			call: func(ctx context.Context, c *Client, _ string) error {
				_, err := c.ElementsConfigs.List(ctx, nil)
				return err
			},
		},
		{
			name: "Create", op: opCreateElementsConfig, route: createElementsConfigRoute,
			reply: mockpermit.Reply{Body: elementsConfigReadBody},
			call: func(ctx context.Context, c *Client, _ string) error {
				_, err := c.ElementsConfigs.Create(ctx, elementsConfigFields)
				return err
			},
		},
	}
	elementsConfigKeyCalls = []elementsConfigCall{
		{
			name: "Get", op: opGetElementsConfig, route: getElementsConfigRoute,
			reply: mockpermit.Reply{Body: elementsConfigReadBody},
			call: func(ctx context.Context, c *Client, key string) error {
				_, err := c.ElementsConfigs.Get(ctx, key)
				return err
			},
		},
		{
			name: "Update", op: opUpdateElementsConfig, route: updateElementsConfigRoute,
			reply: mockpermit.Reply{Body: elementsConfigReadBody},
			call: func(ctx context.Context, c *Client, key string) error {
				_, err := c.ElementsConfigs.Update(ctx, key, models.ElementsConfigUpdate{
					Name: "Users",
				})
				return err
			},
		},
		{
			name: "Delete", op: opDeleteElementsConfig, route: deleteElementsConfigRoute,
			reply: mockpermit.Reply{Status: http.StatusNoContent},
			call: func(ctx context.Context, c *Client, key string) error {
				return c.ElementsConfigs.Delete(ctx, key)
			},
		},
	}
)

// elementsConfigCalls returns every call of elementsConfigListCalls and elementsConfigKeyCalls.
func elementsConfigCalls() []elementsConfigCall {
	return append(append([]elementsConfigCall{}, elementsConfigListCalls...),
		elementsConfigKeyCalls...)
}

// TestElementsConfigsAllReadsEveryPage checks that All reads the 31 configs of a list, in order,
// asking for each page in turn: up to the page whose configs reach the total_count of its reply,
// at a per_page of 30 and at the default per_page of 100, the most that the API gives on a page;
// up to the empty page when the replies are JSON arrays, which report no total_count; and from
// page 2 on, when the options start there, up to the empty page after it. Each request goes to
// the configs of the scope.
func TestElementsConfigsAllReadsEveryPage(t *testing.T) {
	for _, tc := range []struct {
		name    string
		opts    *ListOptions
		replies []mockpermit.Reply
		want    []models.ElementsConfigRead
		queries []string
	}{
		{
			name: "per_page 30",
			opts: &ListOptions{PerPage: 30},
			replies: []mockpermit.Reply{
				pageOf(t, elementsConfigsOf(0, 30), `,"total_count":31,"page_count":30`),
				pageOf(t, elementsConfigsOf(30, 31), `,"total_count":31,"page_count":1`),
			},
			want:    elementsConfigsOf(0, 31),
			queries: []string{"page=1&per_page=30", "page=2&per_page=30"},
		},
		{
			name: "the default per_page",
			replies: []mockpermit.Reply{
				pageOf(t, elementsConfigsOf(0, 31), `,"total_count":31,"page_count":31`),
			},
			want:    elementsConfigsOf(0, 31),
			queries: []string{"page=1&per_page=100"},
		},
		{
			name: "JSON arrays",
			opts: &ListOptions{PerPage: 30},
			replies: []mockpermit.Reply{
				elementsConfigArray(0, 30), elementsConfigArray(30, 31),
				elementsConfigArray(0, 0),
			},
			want: elementsConfigsOf(0, 31),
			queries: []string{
				"page=1&per_page=30", "page=2&per_page=30", "page=3&per_page=30",
			},
		},
		{
			name: "from page 2",
			opts: &ListOptions{Page: 2, PerPage: 30},
			replies: []mockpermit.Reply{
				pageOf(t, elementsConfigsOf(30, 31), `,"total_count":31,"page_count":1`),
				pageOf(t, elementsConfigsOf(0, 0), `,"total_count":31,"page_count":0`),
			},
			want:    elementsConfigsOf(30, 31),
			queries: []string{"page=2&per_page=30", "page=3&per_page=30"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(listElementsConfigsRoute, tc.replies...)
			seq := resourceClient(t, api).ElementsConfigs.All(t.Context(), tc.opts)
			items, errs := collect(t, seq)
			if diff := cmp.Diff(tc.want, items); diff != "" || errs != nil {
				t.Errorf("All yielded the errors %v and configs that differ (-want +got):\n%s",
					errs, diff)
			}
			if diff := cmp.Diff(tc.queries, queries(api)); diff != "" {
				t.Errorf("the queries differ (-want +got):\n%s", diff)
			}
			for _, r := range api.Requests() {
				if r.RawPath != elementsConfigsRaw {
					t.Errorf("All sent a request to %s, want %s", r.RawPath, elementsConfigsRaw)
				}
			}
		})
	}
}

// TestElementsConfigsAllReadsTheOptionsOnce checks that All keeps the options of its call, so
// that a later change to them changes no request, that a loop that breaks asks for no other page,
// and that each loop over the iterator reads the configs again from the first page.
func TestElementsConfigsAllReadsTheOptionsOnce(t *testing.T) {
	api := mockpermit.NewAPI(t)
	two := pageOf(t, elementsConfigsOf(0, 2), `,"total_count":4,"page_count":2`)
	api.Handle(listElementsConfigsRoute, two, two)
	opts := &ListOptions{PerPage: 2}
	seq := resourceClient(t, api).ElementsConfigs.All(t.Context(), opts)
	opts.Page, opts.PerPage = 5, 50
	for loop := 1; loop <= 2; loop++ {
		for config, err := range seq {
			if err != nil || config.Key != "c0" {
				t.Errorf("loop %d yielded %+v and %v first, want the config c0", loop, config, err)
			}
			break
		}
	}
	first := "page=1&per_page=2"
	if diff := cmp.Diff([]string{first, first}, queries(api)); diff != "" {
		t.Errorf("the queries differ (-want +got):\n%s", diff)
	}
}

// TestElementsConfigsAllYieldsAnErrorOnce checks that a page that fails ends All with its error,
// once, after the configs of the pages before it.
func TestElementsConfigsAllYieldsAnErrorOnce(t *testing.T) {
	const body = `{"error_code":"FORBIDDEN","title":"Forbidden","message":"no"}`
	api := mockpermit.NewAPI(t)
	api.Handle(listElementsConfigsRoute, pageOf(t, elementsConfigsOf(0, 30), `,"total_count":60`),
		mockpermit.Reply{Status: http.StatusForbidden, Body: body})
	opts := &ListOptions{PerPage: 30}
	items, errs := collect(t, resourceClient(t, api).ElementsConfigs.All(t.Context(), opts))
	if len(items) != 30 || len(errs) != 1 || !errors.Is(errs[0], ErrForbidden) {
		t.Errorf("All yielded %d configs and the errors %v, want 30 and one error that matches "+
			"ErrForbidden", len(items), errs)
	}
	if n := len(api.Requests()); n != 2 {
		t.Errorf("All sent %d requests, want 2", n)
	}
}

// TestElementsConfigsAllGetsTheScopeInEachLoop checks that All, without WithScope, looks up the
// scope in each loop over the iterator, before its first page, and not when it is called: a
// lookup that fails ends that loop with its error, and the next loop looks the scope up again.
func TestElementsConfigsAllGetsTheScopeInEachLoop(t *testing.T) {
	const body = `{"error_code":"FORBIDDEN","title":"Forbidden","message":"no"}`
	api := mockpermit.NewAPI(t)
	api.Handle(scopeRoute, mockpermit.Reply{Status: http.StatusForbidden, Body: body},
		scopeReply(t, ""))
	api.Handle(listElementsConfigsRoute,
		pageOf(t, elementsConfigsOf(0, 1), `,"total_count":1,"page_count":1`))
	seq := projectClient(t, api).ElementsConfigs.All(t.Context(), nil)
	if items, errs := collect(t, seq); len(items) != 0 || len(errs) != 1 ||
		!errors.Is(errs[0], ErrForbidden) {
		t.Errorf("the first loop yielded %d configs and the errors %v, want one error that "+
			"matches ErrForbidden", len(items), errs)
	}
	if items, errs := collect(t, seq); len(items) != 1 || errs != nil {
		t.Errorf("the second loop yielded %d configs and the errors %v, want 1", len(items), errs)
	}
	var paths []string
	for _, r := range api.Requests() {
		paths = append(paths, r.RawPath)
	}
	want := []string{
		"/v2/api-key/scope", "/v2/api-key/scope",
		"/v2/elements/" + scopeProjectID + "/" + scopeEnvironmentID + "/config",
	}
	if diff := cmp.Diff(want, paths); diff != "" {
		t.Errorf("the requests differ (-want +got):\n%s", diff)
	}
}

// TestElementsConfigsListReturnsAPage checks the page that List returns: the configs of the reply
// in its order, the page and the per_page that it asked for, page 1 and no query for nil options,
// and the counts that the reply reports, nil for a count that it leaves out and for a reply that
// is a JSON array. A page with configs and a page without them both have a list that is not nil,
// empty for the second.
func TestElementsConfigsListReturnsAPage(t *testing.T) {
	empty := []models.ElementsConfigRead{}
	for _, tc := range []struct {
		name  string
		opts  *ListOptions
		reply mockpermit.Reply
		query string
		want  *Page[models.ElementsConfigRead]
	}{
		{
			name:  "nil options",
			reply: pageOf(t, elementsConfigsOf(0, 2), `,"total_count":2,"page_count":2`),
			want: &Page[models.ElementsConfigRead]{
				Data: elementsConfigsOf(0, 2), Page: 1, TotalCount: new(2), PageCount: new(2),
			},
		},
		{
			name:  "a page without page_count",
			opts:  &ListOptions{PerPage: 1},
			reply: pageOf(t, elementsConfigsOf(0, 1), `,"total_count":3`),
			query: "per_page=1",
			want: &Page[models.ElementsConfigRead]{
				Data: elementsConfigsOf(0, 1), Page: 1, PerPage: 1, TotalCount: new(3),
			},
		},
		{
			name:  "a JSON array",
			opts:  &ListOptions{Page: 2, PerPage: 2},
			reply: elementsConfigArray(0, 2),
			query: "page=2&per_page=2",
			want: &Page[models.ElementsConfigRead]{
				Data: elementsConfigsOf(0, 2), Page: 2, PerPage: 2,
			},
		},
		{
			name:  "an empty JSON array",
			reply: elementsConfigArray(0, 0),
			want:  &Page[models.ElementsConfigRead]{Data: empty, Page: 1},
		},
		{
			name:  "no configs",
			opts:  &ListOptions{},
			reply: mockpermit.Reply{Body: elementsConfigEmptyPage},
			want: &Page[models.ElementsConfigRead]{
				Data: empty, Page: 1, TotalCount: new(0), PageCount: new(0),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(listElementsConfigsRoute, tc.reply)
			got, err := resourceClient(t, api).ElementsConfigs.List(t.Context(), tc.opts)
			if err != nil {
				t.Fatalf("List returned %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" || got.Data == nil {
				t.Errorf("List returned a page that differs (-want +got), or nil Data:\n%s", diff)
			}
			if requests := api.Requests(); len(requests) != 1 ||
				requests[0].RawPath != elementsConfigsRaw || requests[0].RawQuery != tc.query {
				t.Errorf("List sent %+v, want one request to %s?%s", requests,
					elementsConfigsRaw, tc.query)
			}
		})
	}
}

// TestInvalidElementsConfigListOptions checks that a Page or a PerPage less than zero is an error
// that matches ErrInvalidConfig from List and from All, which yields it once, and that neither
// sends a request.
func TestInvalidElementsConfigListOptions(t *testing.T) {
	for _, opts := range []ListOptions{{Page: -1}, {PerPage: -1}} {
		api := mockpermit.NewAPI(t)
		c := resourceClient(t, api)
		_, listErr := c.ElementsConfigs.List(t.Context(), &opts)
		_, allErrs := collect(t, c.ElementsConfigs.All(t.Context(), &opts))
		if !errors.Is(listErr, ErrInvalidConfig) || len(allErrs) != 1 ||
			!errors.Is(allErrs[0], ErrInvalidConfig) {
			t.Errorf("%+v: List returned %v and All yielded %v, want one error each that matches "+
				"ErrInvalidConfig", opts, listErr, allErrs)
		}
		api.AssertUntouched()
	}
}

// TestElementsConfigsUseTheScope checks that the calls of the configs act on the environment of
// the client's scope. Without WithScope, the client looks up the scope of its API key once, and
// each call fills the route with the project and the environment of an environment-level key. A
// scope without an environment, that of a project-level or an organization-level key, is an
// error that matches ErrInvalidConfig and names the operation, and no call sends a request but
// the lookup, which the API fails for any route that the test did not register.
func TestElementsConfigsUseTheScope(t *testing.T) {
	const prefix = "/v2/elements/" + scopeProjectID + "/" + scopeEnvironmentID + "/"
	t.Run("an environment-level key", func(t *testing.T) {
		api := mockpermit.NewAPI(t)
		api.Handle(scopeRoute, scopeReply(t, ""))
		for _, m := range elementsConfigCalls() {
			api.Handle(m.route, m.reply)
		}
		c := projectClient(t, api)
		for _, m := range elementsConfigCalls() {
			if err := m.call(t.Context(), c, "config-1"); err != nil {
				t.Errorf("the call of %s returned %v", m.op, err)
			}
		}
		requests := api.Requests()
		if len(requests) != len(elementsConfigCalls())+1 ||
			requests[0].RawPath != "/v2/api-key/scope" {
			t.Fatalf("the calls sent %+v, want the lookup of the scope and one request for each "+
				"of the %d calls", requests, len(elementsConfigCalls()))
		}
		for _, r := range requests[1:] {
			if !strings.HasPrefix(r.RawPath, prefix) {
				t.Errorf("a call sent its request to %s, want a path under %s", r.RawPath, prefix)
			}
		}
	})
	for _, suffix := range []string{".project", ".organization"} {
		t.Run("the scope of the fixture"+suffix, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(scopeRoute, scopeReply(t, suffix))
			c := projectClient(t, api)
			for _, m := range elementsConfigCalls() {
				err := m.call(t.Context(), c, "config-1")
				if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), m.op) {
					t.Errorf("the call of %s returned %v, want an error that matches "+
						"ErrInvalidConfig and names %s", m.op, err, m.op)
				}
			}
			if _, errs := collect(t, c.ElementsConfigs.All(t.Context(), nil)); len(errs) != 1 ||
				!errors.Is(errs[0], ErrInvalidConfig) {
				t.Errorf("All yielded %v, want one error that matches ErrInvalidConfig", errs)
			}
			if n := len(api.Requests()); n != 1 {
				t.Errorf("the calls sent %d requests, want only the lookup of the scope", n)
			}
		})
	}
}

// TestElementsConfigKeysInThePath checks that each method that acts on one config sends the key or
// the ID it is given as one segment of the path, escaped, after the project and the environment of
// the scope: Get and Update under /config, and Delete without it, as the route of the spec has it.
// The key is escaped where it holds a space, a | and a ;, or a letter outside ASCII, and sent as it
// is for the shape of a UUID, a leading dot and dots inside it. A key that is empty, . or .., or
// holds a character that no escaping keeps in one segment, such as a / or a %, would change the
// route, so it is an error that matches ErrInvalidConfig and names the placeholder, and no request.
func TestElementsConfigKeysInThePath(t *testing.T) {
	for key, segment := range map[string]string{
		"a b|c;d":        "a%20b%7Cc%3Bd",
		"é":              "%C3%A9",
		fixtures.UUIDKey: fixtures.UUIDKey,
		".hidden":        ".hidden",
		"v2..x":          "v2..x",
		"config":         "config",
	} {
		for _, m := range elementsConfigKeyCalls {
			api := mockpermit.NewAPI(t)
			api.Handle(m.route, m.reply)
			if err := m.call(t.Context(), resourceClient(t, api), key); err != nil {
				t.Errorf("%s(%q) returned %v", m.name, key, err)
			}
			want := elementsConfigsRaw + "/" + segment
			if m.op == opDeleteElementsConfig {
				want = elementsConfigDeleteRawBase + "/" + segment
			}
			if requests := api.Requests(); len(requests) != 1 || requests[0].RawPath != want {
				t.Errorf("%s(%q) sent %+v, want one request to %s", m.name, key, requests, want)
			}
		}
	}
	for _, key := range []string{"", ".", "..", "a/b", "50%", "a b?c#d"} {
		for _, m := range elementsConfigKeyCalls {
			api := mockpermit.NewAPI(t)
			err := m.call(t.Context(), resourceClient(t, api), key)
			if !errors.Is(err, ErrInvalidConfig) ||
				!strings.Contains(err.Error(), "{elements_config_id}") {
				t.Errorf("%s(%q) returned %v, want an error that matches ErrInvalidConfig and "+
					"names {elements_config_id}", m.name, key, err)
			}
			api.AssertUntouched()
		}
	}
}

// TestDeleteElementsConfigThatIsGone checks that Delete returns nil for a 404, with or without a
// body, as the config that the path names is gone already, after one request to the route of the
// delete; and an *Error with the status for any other error status, such as 403, 409 or 422.
func TestDeleteElementsConfigThatIsGone(t *testing.T) {
	for _, body := range []string{
		`{"error_code":"NOT_FOUND","title":"Not Found","message":"the config does not exist"}`,
		"",
	} {
		api := mockpermit.NewAPI(t)
		api.Handle(deleteElementsConfigRoute,
			mockpermit.Reply{Status: http.StatusNotFound, Body: body})
		if err := resourceClient(t, api).ElementsConfigs.Delete(t.Context(), "gone"); err != nil {
			t.Errorf("Delete of a config that the API answers with 404 and the body %q returned "+
				"%v, want nil", body, err)
		}
		requests := api.Requests()
		if want := elementsConfigDeleteRawBase + "/gone"; len(requests) != 1 ||
			requests[0].RawPath != want {
			t.Errorf("Delete sent %+v, want one request to %s", requests, want)
		}
	}
	for _, status := range []int{
		http.StatusForbidden, http.StatusConflict, http.StatusUnprocessableEntity,
	} {
		api := mockpermit.NewAPI(t)
		api.Handle(deleteElementsConfigRoute,
			mockpermit.Reply{Status: status, Body: `{"detail":"no"}`})
		err := resourceClient(t, api).ElementsConfigs.Delete(t.Context(), "config-1")
		if e := mustError(t, err); e.StatusCode != status || e.Op != opDeleteElementsConfig ||
			e.Detail != "no" || errors.Is(err, ErrNotFound) {
			t.Errorf("Delete of a reply with status %d returned %v, want the *Error of %s with "+
				"the status and the detail", status, err, opDeleteElementsConfig)
		}
	}
}

// TestNotFoundOfOtherElementsConfigCalls checks that a 404 to every call but Delete is an *Error
// that matches ErrNotFound, with or without a body: List, Create, Get and Update delete nothing,
// so none takes a 404 for a config that is gone.
func TestNotFoundOfOtherElementsConfigCalls(t *testing.T) {
	for _, m := range elementsConfigCalls() {
		if m.op == opDeleteElementsConfig {
			continue
		}
		for _, body := range []string{`{"detail":"Not Found"}`, ""} {
			api := mockpermit.NewAPI(t)
			api.Handle(m.route, mockpermit.Reply{Status: http.StatusNotFound, Body: body})
			err := m.call(t.Context(), resourceClient(t, api), "gone")
			if e := mustError(t, err); !errors.Is(err, ErrNotFound) ||
				e.StatusCode != http.StatusNotFound || e.Op != m.op {
				t.Errorf("%s that the API answers with 404 and the body %q returned %v, want an "+
					"*Error of %s that matches ErrNotFound", m.name, body, err, m.op)
			}
		}
	}
}

// TestElementsConfigBodies checks the bodies of Create and Update byte for byte against the
// golden files in testdata/golden: a create and an update with every field, whose values keep
// <, > and & as they are, and whose webhook sends the credential of its bearer token; a create
// with the required fields only, and the zero create, which send {} for nil settings and for nil
// roles of the levels and leave out the email notifications and the webhook; a webhook without a
// bearer token, which leaves it out; the zero update, which sends only {} for the roles of the
// levels, as the spec requires them; and an update with empty settings and email notifications of
// false, which sends both.
func TestElementsConfigBodies(t *testing.T) {
	every := models.ElementsConfigCreate{
		Key: "user-management", Name: "<Users> & " + fixtures.LineSeparator + "co",
		ElementsType: models.ElementsTypeUserManagement,
		Settings: map[string]any{
			"primary_color": "#3366ff", "max_users": 50, "show_header": true,
		},
		EmailNotifications: true,
		RolesToLevels: map[models.ElementsPermissionLevel][]string{
			models.ElementsPermissionLevel1:      {"admin", fixtures.UUIDKey},
			models.ElementsPermissionLevel2:      {"viewer"},
			models.ElementsPermissionLevelHidden: {},
		},
		Webhook: &models.WebhookCreateWithElements{
			URL:         "https://hooks.example.com/elements?a=<b>&c",
			BearerToken: models.NewSecret(elementsHookValue),
		},
	}
	required := models.ElementsConfigCreate{
		Key: "audit-log", Name: "Audit log", ElementsType: models.ElementsTypeAuditLog,
	}
	noToken := required
	noToken.Webhook = &models.WebhookCreateWithElements{URL: "https://hooks.example.com/e"}
	everyUpdate := models.ElementsConfigUpdate{
		Name: every.Name, ElementsType: models.ElementsTypeApprovalFlow,
		Settings: every.Settings, EmailNotifications: new(true),
		RolesToLevels: map[models.ElementsPermissionLevel][]string{
			models.ElementsPermissionLevel3: {"editor"},
		},
		Webhook: &models.WebhookUpdate{
			URL: "https://hooks.example.com/v2", BearerToken: models.NewSecret(elementsHookValue),
		},
	}
	falseAndEmpty := models.ElementsConfigUpdate{
		Settings: map[string]any{}, EmailNotifications: new(false),
	}
	create := func(config models.ElementsConfigCreate) func(context.Context, *Client) error {
		return func(ctx context.Context, c *Client) error {
			_, err := c.ElementsConfigs.Create(ctx, config)
			return err
		}
	}
	update := func(u models.ElementsConfigUpdate) func(context.Context, *Client) error {
		return func(ctx context.Context, c *Client) error {
			_, err := c.ElementsConfigs.Update(ctx, "user-management", u)
			return err
		}
	}
	for _, tc := range []struct {
		golden string
		route  string
		call   func(context.Context, *Client) error
	}{
		{"create_elements_config.every-field.golden", createElementsConfigRoute, create(every)},
		{"create_elements_config.required.golden", createElementsConfigRoute, create(required)},
		{
			"create_elements_config.zero.golden", createElementsConfigRoute,
			create(models.ElementsConfigCreate{}),
		},
		{
			"create_elements_config.webhook-without-token.golden", createElementsConfigRoute,
			create(noToken),
		},
		{
			"update_elements_config.every-field.golden", updateElementsConfigRoute,
			update(everyUpdate),
		},
		{
			"update_elements_config.zero.golden", updateElementsConfigRoute,
			update(models.ElementsConfigUpdate{}),
		},
		{
			"update_elements_config.false-and-empty.golden", updateElementsConfigRoute,
			update(falseAndEmpty),
		},
	} {
		t.Run(tc.golden, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(tc.route, mockpermit.Reply{Body: elementsConfigReadBody})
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
}

// TestElementsConfigModelsHideTheToken checks that the models of a create and an update encode
// and print the marker in place of the bearer token of their webhook, so that an application
// that logs or encodes them shows no credential, while the calls send it.
func TestElementsConfigModelsHideTheToken(t *testing.T) {
	create := models.ElementsConfigCreate{Webhook: &models.WebhookCreateWithElements{
		URL: "https://hooks.example.com/e", BearerToken: models.NewSecret(elementsHookValue),
	}}
	update := models.ElementsConfigUpdate{Webhook: &models.WebhookUpdate{
		URL: "https://hooks.example.com/e", BearerToken: models.NewSecret(elementsHookValue),
	}}
	scanner := canary.NewScanner(elementsHookValue)
	for _, v := range []any{create, update, *create.Webhook, *update.Webhook} {
		encoded, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("json.Marshal(%T) returned %v", v, err)
		}
		out := fmt.Sprintf("%v %+v %#v %s", v, v, v, encoded)
		_, _ = scanner.Write([]byte(out))
		if !strings.Contains(string(encoded), redact.Marker) {
			t.Errorf("json.Marshal(%T) = %s, want the marker in place of the bearer token", v,
				encoded)
		}
	}
	scanner.Check(t)
}

// TestElementsConfigTokensJoinTheClientSet checks that the bearer token of a webhook that Create
// or Update sends joins the client's Set when it has at least 8 bytes, and not when it has fewer,
// so that the error of the call itself and of a later call, and the client's Debug lines, hold
// the marker in its place wherever the reply echoes it: in the input of a 422, in a message and
// in a detail; and that the token of 7 bytes keeps the diagnostics that hold it.
func TestElementsConfigTokensJoinTheClientSet(t *testing.T) {
	echoes := map[string]func(value string) string{
		"the input of the webhook": func(value string) string {
			return `{"detail":[{"loc":["body","webhook"],"msg":"value is not valid",` +
				`"type":"value_error","input":{"url":"u","bearer_token":"` + value + `"}}]}`
		},
		"a message": func(value string) string {
			return `{"error_code":"VALIDATION_ERROR","title":"Unprocessable",` +
				`"message":"the token ` + value + ` is not valid"}`
		},
		"a detail": func(value string) string {
			return `{"detail":"the token ` + value + ` is not valid"}`
		},
	}
	calls := map[string]struct {
		route string
		call  func(ctx context.Context, c *Client, token string) error
	}{
		"Create": {createElementsConfigRoute, func(ctx context.Context, c *Client,
			token string,
		) error {
			config := elementsConfigFields
			config.Webhook = &models.WebhookCreateWithElements{
				URL: "https://hooks.example.com/e", BearerToken: models.NewSecret(token),
			}
			_, err := c.ElementsConfigs.Create(ctx, config)
			return err
		}},
		"Update": {updateElementsConfigRoute, func(ctx context.Context, c *Client,
			token string,
		) error {
			_, err := c.ElementsConfigs.Update(ctx, "k", models.ElementsConfigUpdate{
				Webhook: &models.WebhookUpdate{
					URL: "https://hooks.example.com/e", BearerToken: models.NewSecret(token),
				},
			})
			return err
		}},
	}
	for echoName, echo := range echoes {
		for callName, m := range calls {
			t.Run(echoName+"/"+callName, func(t *testing.T) {
				logger, logged := debugLog()
				api := mockpermit.NewAPI(t)
				reply := mockpermit.Reply{
					Status: http.StatusUnprocessableEntity, Body: echo(elementsHookValue),
				}
				api.Handle(m.route, reply)
				api.Handle(getElementsConfigRoute, reply)
				c := resourceClient(t, api, WithLogger(logger))
				err := m.call(t.Context(), c, elementsHookValue)
				_, later := c.ElementsConfigs.Get(t.Context(), "k")
				scanner := canary.NewScanner(elementsHookValue)
				for _, err := range []error{err, later} {
					e := mustError(t, err)
					if e.StatusCode != http.StatusUnprocessableEntity ||
						!bytes.Contains(e.Body, []byte(redact.Marker)) {
						t.Errorf("the call returned %+v, want the 422 with the marker in its "+
							"body", err)
					}
					_, _ = fmt.Fprintf(scanner, "%v %+v %#v %s %s %s", err, err, e, e.Body,
						e.Detail, e.Title)
				}
				_, _ = scanner.Write(logged())
				scanner.Check(t)
				if !c.secrets.Contains(elementsHookValue) {
					t.Errorf("the token that %s sent did not join the client's Set", callName)
				}
			})
		}
	}
	t.Run("a token of 7 bytes", func(t *testing.T) {
		const short = "token-7"
		api := mockpermit.NewAPI(t)
		api.Handle(updateElementsConfigRoute, mockpermit.Reply{
			Status: http.StatusBadRequest, Body: `{"detail":"the token ` + short + ` is bad"}`,
		})
		c := resourceClient(t, api)
		err := calls["Update"].call(t.Context(), c, short)
		if got, want := mustError(t, err).Detail, "the token "+short+" is bad"; got != want {
			t.Errorf("Detail = %q, want %q", got, want)
		}
		if c.secrets.Contains(short) {
			t.Errorf("the client's Set holds the token of 7 bytes %s", short)
		}
	})
}

// TestElementsConfigWebhookSendsOtherTokens checks that each of two updates sends the credential
// of the bearer token of its own webhook, and that both join the client's Set.
func TestElementsConfigWebhookSendsOtherTokens(t *testing.T) {
	api := mockpermit.NewAPI(t)
	api.Handle(updateElementsConfigRoute, mockpermit.Reply{Body: elementsConfigReadBody},
		mockpermit.Reply{Body: elementsConfigReadBody})
	c := resourceClient(t, api)
	for _, token := range []string{elementsHookValue, elementsOtherHookValue} {
		if _, err := c.ElementsConfigs.Update(t.Context(), "k", models.ElementsConfigUpdate{
			Webhook: &models.WebhookUpdate{
				URL: "https://hooks.example.com/e", BearerToken: models.NewSecret(token),
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	requests := api.Requests()
	if len(requests) != 2 {
		t.Fatalf("the calls sent %d requests, want 2", len(requests))
	}
	for i, token := range []string{elementsHookValue, elementsOtherHookValue} {
		requests[i].ExpectJSON(t, `{"roles_to_levels":{},"webhook":`+
			`{"url":"https://hooks.example.com/e","bearer_token":"`+token+`"}}`)
		if !c.secrets.Contains(token) {
			t.Errorf("the token %s did not join the client's Set", token)
		}
	}
}

// TestElementsConfigRetries checks when a call of the configs sends its request again: Create,
// which the API may have acted on, after a 429 only, so a 503 ends it after one request; the
// other calls, which do the same when sent twice, after a 503 too.
func TestElementsConfigRetries(t *testing.T) {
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
	for _, m := range elementsConfigCalls() {
		call := func(c *Client) error { return m.call(t.Context(), c, "config-1") }
		if m.op == opCreateElementsConfig {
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

// TestMalformedElementsConfigReplies checks that a reply in 200-299 that is not a config, or for
// the list neither a JSON array of configs nor the paginated object of them, such as an object
// without data, is an *Error that names the model, and nothing else.
func TestMalformedElementsConfigReplies(t *testing.T) {
	const prefix = "permit: "
	objects := []struct {
		route, model string
		call         func(c *Client) (any, error)
	}{
		{
			getElementsConfigRoute, "get_elements_config: GET " + elementsConfigPath +
				": status 200: the reply is not a valid models.ElementsConfigRead",
			func(c *Client) (any, error) { return c.ElementsConfigs.Get(t.Context(), "k") },
		},
		{
			createElementsConfigRoute, "create_elements_config: POST " + elementsConfigsPath +
				": status 200: the reply is not a valid models.ElementsConfigRead",
			func(c *Client) (any, error) {
				return c.ElementsConfigs.Create(t.Context(), elementsConfigFields)
			},
		},
		{
			updateElementsConfigRoute, "update_elements_config: PATCH " + elementsConfigPath +
				": status 200: the reply is not a valid models.ElementsConfigRead",
			func(c *Client) (any, error) {
				return c.ElementsConfigs.Update(t.Context(), "k", models.ElementsConfigUpdate{})
			},
		},
	}
	for _, o := range objects {
		for _, body := range []string{
			``, `null`, `[]`, `"c"`, `{"key":1}`, `{"roles_to_levels":{"LEVEL_1":[1]}}`, `{} {}`,
		} {
			api := mockpermit.NewAPI(t)
			api.Handle(o.route, mockpermit.Reply{Body: body})
			got, err := o.call(resourceClient(t, api))
			if e := mustError(t, err); !isNilResult(got) || e.Error() != prefix+o.model {
				t.Errorf("%s of the reply %q returned %+v and\n%v\nwant nothing and\n%s",
					o.route, body, got, err, prefix+o.model)
			}
		}
	}
	model := "list_elements_configs: GET " + elementsConfigsPath +
		": status 200: the reply is not a valid list of models.ElementsConfigRead"
	for _, body := range []string{
		``, `null`, `"c"`, `[{"key":1}]`, `{"total_count":0}`,
		`{"data":null,"total_count":0}`, `{"data":[{"key":1}],"total_count":1}`,
		`{"data":[],"total_count":"0"}`,
	} {
		api := mockpermit.NewAPI(t)
		api.Handle(listElementsConfigsRoute, mockpermit.Reply{Body: body})
		got, err := resourceClient(t, api).ElementsConfigs.List(t.Context(), nil)
		if e := mustError(t, err); got != nil || e.Error() != prefix+model {
			t.Errorf("List of the reply %q returned %+v and\n%v\nwant no page and\n%s", body, got,
				err, prefix+model)
		}
	}
}

// TestElementsConfigsAfterClose checks that each method returns ErrClosed after Close, and sends
// nothing, also without WithScope, whose lookup it does not send either.
func TestElementsConfigsAfterClose(t *testing.T) {
	api := mockpermit.NewAPI(t)
	c := projectClient(t, api)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	var errs []error
	for _, m := range elementsConfigCalls() {
		errs = append(errs, m.call(t.Context(), c, "config-1"))
	}
	_, allErrs := collect(t, c.ElementsConfigs.All(t.Context(), nil))
	if len(allErrs) != 1 {
		t.Errorf("All after Close yielded %v, want ErrClosed once", allErrs)
	}
	for i, err := range append(errs, allErrs...) {
		if !errors.Is(err, ErrClosed) {
			t.Errorf("call %d after Close returned %v, want ErrClosed", i, err)
		}
	}
	api.AssertUntouched()
}

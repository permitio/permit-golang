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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/redact"
	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the calls of an ElementsSession, as mockpermit.Server.HandleAs takes them, the
// path of the config of sessionUser with the scope p and e, and the token of its login, which no
// pattern of redact finds, so that only the Set of a call replaces it.
const (
	sessionConfigPath     = "/v2/elements/{proj_id}/{env_id}/config/{elements_config_id}"
	sessionRequestsPath   = sessionConfigPath + "/access_requests"
	sessionRequestPath    = sessionRequestsPath + "/{access_request_id}"
	sessionApprovalsPath  = sessionConfigPath + "/operation_approval"
	sessionApprovalPath   = sessionApprovalsPath + "/{operation_approval_id}"
	sessionConfigRaw      = "/v2/elements/p/e/config/approvals"
	sessionToken          = "elements-login-token-01"
	sessionEmptyPage      = `{"data":[],"total_count":0,"page_count":0}`
	sessionApprovalReadID = "00000000-0000-4000-8000-000000000911"
	sessionReadBody       = `{"id":"` + sessionApprovalReadID + `","status":"pending"}`
)

// sessionUser is the ElementsSession of the tests: a login with sessionToken, through the config
// approvals.
var sessionUser = ElementsSession{
	ElementsConfigKey: "approvals", Token: models.NewSecret(sessionToken),
}

// sessionTestCall is a call of a method of ElementsService that acts as a login, with the ID of
// its operation, its route, the placeholder of the ID that it takes, or empty, and a reply of the
// API to it. A list sends the request of its first page; All returns the first error it yields.
type sessionTestCall struct {
	name, op, route, placeholder string
	reply                        mockpermit.Reply
	call                         func(ctx context.Context, c *Client, s ElementsSession,
		id string) error
}

// sessionCalls returns a call of each method of ElementsService that acts as a login.
func sessionCalls() []sessionTestCall {
	page := mockpermit.Reply{Body: sessionEmptyPage}
	read := mockpermit.Reply{Body: sessionReadBody}
	const request, approval = "{access_request_id}", "{operation_approval_id}"
	return []sessionTestCall{
		{
			name: "ListAccessRequests", op: opListSessionAccessRequests,
			route: "GET " + sessionRequestsPath, reply: page,
			call: func(ctx context.Context, c *Client, s ElementsSession, _ string) error {
				_, err := c.Elements.ListAccessRequests(ctx, s, nil)
				return err
			},
		},
		{
			name: "AllAccessRequests", op: opListSessionAccessRequests,
			route: "GET " + sessionRequestsPath, reply: page,
			call: func(ctx context.Context, c *Client, s ElementsSession, _ string) error {
				return firstError(c.Elements.AllAccessRequests(ctx, s, nil))
			},
		},
		{
			name: "CreateAccessRequest", op: opCreateSessionAccessRequest,
			route: "POST " + sessionRequestsPath, reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, _ string) error {
				_, err := c.Elements.CreateAccessRequest(ctx, s, models.AccessRequestUserCreate{
					Details: models.AccessRequestCreateDetails{Tenant: "acme", Role: "editor"},
				})
				return err
			},
		},
		{
			name: "GetAccessRequest", op: opGetSessionAccessRequest, placeholder: request,
			route: "GET " + sessionRequestPath, reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.GetAccessRequest(ctx, s, id)
				return err
			},
		},
		{
			name: "ApproveAccessRequest", op: opApproveSessionAccessRequest, placeholder: request,
			route: "PUT " + sessionRequestPath + "/approve", reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.ApproveAccessRequest(ctx, s, id,
					models.AccessRequestReview{})
				return err
			},
		},
		{
			name: "DenyAccessRequest", op: opDenySessionAccessRequest, placeholder: request,
			route: "PUT " + sessionRequestPath + "/deny", reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.DenyAccessRequest(ctx, s, id,
					models.AccessRequestReviewDeny{})
				return err
			},
		},
		{
			name: "CancelAccessRequest", op: opCancelSessionAccessRequest, placeholder: request,
			route: "PUT " + sessionRequestPath + "/cancel", reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.CancelAccessRequest(ctx, s, id)
				return err
			},
		},
		{
			name: "UpdateAccessRequestReviewer", op: opUpdateSessionAccessRequestReviewer,
			placeholder: request, route: "PATCH " + sessionRequestPath + "/reviewer",
			reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.UpdateAccessRequestReviewer(ctx, s, id,
					models.AccessRequestReview{Role: "viewer"})
				return err
			},
		},
		{
			name: "ListOperationApprovals", op: opListOperationApprovals,
			route: "GET " + sessionApprovalsPath, reply: page,
			call: func(ctx context.Context, c *Client, s ElementsSession, _ string) error {
				_, err := c.Elements.ListOperationApprovals(ctx, s, nil)
				return err
			},
		},
		{
			name: "AllOperationApprovals", op: opListOperationApprovals,
			route: "GET " + sessionApprovalsPath, reply: page,
			call: func(ctx context.Context, c *Client, s ElementsSession, _ string) error {
				return firstError(c.Elements.AllOperationApprovals(ctx, s, nil))
			},
		},
		{
			name: "CreateOperationApproval", op: opCreateOperationApproval,
			route: "POST " + sessionApprovalsPath, reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, _ string) error {
				_, err := c.Elements.CreateOperationApproval(ctx, s,
					models.OperationApprovalUserCreate{
						Details: models.OperationApprovalCreateDetails{
							Tenant: "acme", Resource: "deployment",
						},
					})
				return err
			},
		},
		{
			name: "GetOperationApproval", op: opGetOperationApproval, placeholder: approval,
			route: "GET " + sessionApprovalPath, reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.GetOperationApproval(ctx, s, id)
				return err
			},
		},
		{
			name: "ApproveOperationApproval", op: opApproveOperationApproval,
			placeholder: approval, route: "PUT " + sessionApprovalPath + "/approve", reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.ApproveOperationApproval(ctx, s, id,
					models.OperationApprovalReview{})
				return err
			},
		},
		{
			name: "DenyOperationApproval", op: opDenyOperationApproval, placeholder: approval,
			route: "PUT " + sessionApprovalPath + "/deny", reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.DenyOperationApproval(ctx, s, id,
					models.OperationApprovalReview{})
				return err
			},
		},
		{
			name: "CancelOperationApproval", op: opCancelOperationApproval, placeholder: approval,
			route: "PUT " + sessionApprovalPath + "/cancel", reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.CancelOperationApproval(ctx, s, id)
				return err
			},
		},
		{
			name: "UpdateOperationApprovalReviewer", op: opUpdateOperationApprovalReviewer,
			placeholder: approval, route: "PATCH " + sessionApprovalPath + "/reviewer",
			reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.UpdateOperationApprovalReviewer(ctx, s, id,
					models.OperationApprovalReview{ReviewerComment: "soon"})
				return err
			},
		},
	}
}

// TestElementsSessionCallsSendTheToken checks that each call sends one request along its route,
// under the config of the session in the scope, that carries the token of the session in
// Authorization in place of the API key, which the route of HandleAs refuses; and that the
// error statuses of the API are *Errors of the call's operation that match their sentinels.
func TestElementsSessionCallsSendTheToken(t *testing.T) {
	for _, m := range sessionCalls() {
		api := mockpermit.NewAPI(t)
		api.HandleAs(sessionToken, m.route, m.reply)
		if err := m.call(t.Context(), resourceClient(t, api), sessionUser, "r1"); err != nil {
			t.Errorf("%s returned %v", m.name, err)
		}
		requests := api.Requests()
		if len(requests) != 1 || !strings.HasPrefix(requests[0].RawPath, sessionConfigRaw+"/") {
			t.Errorf("%s sent %+v, want one request under %s", m.name, requests,
				sessionConfigRaw)
		}
	}
	for status, sentinel := range map[int]error{
		http.StatusUnauthorized: ErrUnauthorized,
		http.StatusForbidden:    ErrForbidden,
		http.StatusNotFound:     ErrNotFound,
	} {
		for _, m := range sessionCalls() {
			api := mockpermit.NewAPI(t)
			api.HandleAs(sessionToken, m.route,
				mockpermit.Reply{Status: status, Body: `{"detail":"no"}`})
			err := m.call(t.Context(), resourceClient(t, api), sessionUser, "r1")
			_, path, _ := strings.Cut(m.route, " ")
			if e := mustError(t, err); !errors.Is(err, sentinel) || e.StatusCode != status ||
				e.Op != m.op || e.Route != path || e.Detail != "no" {
				t.Errorf("%s that the API answers with %d returned %#v, want the *Error of %s "+
					"that matches %v", m.name, status, e, m.op, sentinel)
			}
		}
	}
}

// TestElementsSessionTokens checks the tokens that a call sends: one of 12 characters or more,
// each printable ASCII other than a space, from ! to ~, which the request carries as it is; and
// that a token that is empty, of 11 characters, or holds a space, a tab, a control character,
// DEL or a letter outside ASCII is an error that matches ErrInvalidConfig, with the message of
// its rule, which names the operation and not the token, and no request at all, not even the
// lookup of the scope.
func TestElementsSessionTokens(t *testing.T) {
	for _, token := range []string{
		"!!!!!!!!!!!!", "~~~~~~~~~~~~", `a"quoted\one`, "eyJhbGciOi.eyJzdWIi.c2lnbmF0dXJl",
	} {
		session := ElementsSession{ElementsConfigKey: "approvals", Token: models.NewSecret(token)}
		for _, m := range sessionCalls() {
			api := mockpermit.NewAPI(t)
			api.HandleAs(token, m.route, m.reply)
			if err := m.call(t.Context(), resourceClient(t, api), session, "r1"); err != nil {
				t.Errorf("%s with the token %q returned %v", m.name, token, err)
			}
		}
	}
	for _, token := range []string{
		"", "elements-11", "elements login", "elements\ttoken", "elements-token\x00",
		"elements-token\x7f", "elements-tokén", "elements-token\n",
	} {
		session := ElementsSession{ElementsConfigKey: "a/b", Token: models.NewSecret(token)}
		for _, m := range sessionCalls() {
			api := mockpermit.NewAPI(t)
			err := m.call(t.Context(), projectClient(t, api), session, "a/b")
			want := (&configError{
				setting: m.op + ": ElementsSession.Token", rule: validate.ElementsTokenInvalid,
			}).Error()
			if !errors.Is(err, ErrInvalidConfig) || err.Error() != want {
				t.Errorf("%s with the token %q returned %v, want %s", m.name, token, err, want)
			}
			if token != "" && strings.Contains(fmt.Sprintf("%v %+v %#v", err, err, err), token) {
				t.Errorf("%s with the token %q returned an error that holds it", m.name, token)
			}
			api.AssertUntouched()
		}
	}
}

// TestElementsSessionKeysInThePath checks that each call sends the config of its session, and
// the ID that it takes, each as one segment of the path, after the project and the environment
// of the scope: a key with |, @, +, -, . and _, a UUID, and dots inside it, each as it is, but
// the |, which the path escapes.
func TestElementsSessionKeysInThePath(t *testing.T) {
	for _, key := range []string{"a|b", "alice+dev@example.com", ".hidden", "v2..x", "a_b-c"} {
		segment := strings.ReplaceAll(key, "|", "%7C")
		for _, m := range sessionCalls() {
			api := mockpermit.NewAPI(t)
			api.HandleAs(sessionToken, m.route, m.reply, m.reply)
			c := resourceClient(t, api)
			session := ElementsSession{ElementsConfigKey: key, Token: sessionUser.Token}
			configErr := m.call(t.Context(), c, session, "r1")
			idErr := m.call(t.Context(), c, sessionUser, key)
			requests := api.Requests()
			if configErr != nil || idErr != nil || len(requests) != 2 {
				t.Fatalf("%s with %q returned %v and %v and sent %d requests, want 2", m.name,
					key, configErr, idErr, len(requests))
			}
			if want := "/v2/elements/p/e/config/" + segment + "/"; !strings.HasPrefix(
				requests[0].RawPath, want) {
				t.Errorf("%s with the config %q sent %s, want a path under %s", m.name, key,
					requests[0].RawPath, want)
			}
			if m.placeholder == "" {
				continue
			}
			if want := "/" + segment; !strings.HasSuffix(requests[1].RawPath, want) &&
				!strings.Contains(requests[1].RawPath, want+"/") {
				t.Errorf("%s(%q) sent %s, want the ID as a segment", m.name, key,
					requests[1].RawPath)
			}
		}
	}
}

// TestElementsSessionKeysWithOtherCharacters checks that a key of the config, or an ID, with a
// character other than an ASCII letter, a digit or one of | @ + - . and _ is an error that
// matches ErrInvalidConfig and names the operation and the placeholder, with no request at all;
// that one that is empty, . or .. is an error that matches ErrInvalidConfig and names the
// placeholder, with no request for the operation; and that a token that the session does not
// allow comes first.
func TestElementsSessionKeysWithOtherCharacters(t *testing.T) {
	for _, key := range []string{"a/b", "../bob", "50%", "a b", "a?b", "a#b", "a:b", "é"} {
		for _, m := range sessionCalls() {
			places := map[string]ElementsSession{
				"{elements_config_id}": {ElementsConfigKey: key, Token: sessionUser.Token},
			}
			if m.placeholder != "" {
				places[m.placeholder] = sessionUser
			}
			for placeholder, session := range places {
				api := mockpermit.NewAPI(t)
				err := m.call(t.Context(), projectClient(t, api), session, key)
				if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), m.op) ||
					!strings.Contains(err.Error(), placeholder) {
					t.Errorf("%s with %q in %s returned %v, want an error that matches "+
						"ErrInvalidConfig and names %s and %s", m.name, key, placeholder, err,
						m.op, placeholder)
				}
				api.AssertUntouched()
			}
		}
	}
	for _, key := range []string{"", ".", ".."} {
		for _, m := range sessionCalls() {
			api := mockpermit.NewAPI(t)
			session := ElementsSession{ElementsConfigKey: key, Token: sessionUser.Token}
			err := m.call(t.Context(), resourceClient(t, api), session, "r1")
			if !errors.Is(err, ErrInvalidConfig) ||
				!strings.Contains(err.Error(), "{elements_config_id}") {
				t.Errorf("%s with the config %q returned %v, want an error that matches "+
					"ErrInvalidConfig and names {elements_config_id}", m.name, key, err)
			}
			if m.placeholder != "" {
				err = m.call(t.Context(), resourceClient(t, api), sessionUser, key)
				if !errors.Is(err, ErrInvalidConfig) ||
					!strings.Contains(err.Error(), m.placeholder) {
					t.Errorf("%s(%q) returned %v, want an error that matches "+
						"ErrInvalidConfig and names %s", m.name, key, err, m.placeholder)
				}
			}
			api.AssertUntouched()
		}
	}
}

// TestElementsSessionsUseTheScope checks that the calls act on the environment of the client's
// scope: without WithScope, the client looks up the scope of its API key once, with the API key,
// and each call fills the route with the project and the environment of an environment-level
// key, with the token; and a scope without an environment is an error that matches
// ErrInvalidConfig and names the operation, and no call sends a request but the lookup.
func TestElementsSessionsUseTheScope(t *testing.T) {
	const prefix = "/v2/elements/" + scopeProjectID + "/" + scopeEnvironmentID +
		"/config/approvals/"
	t.Run("an environment-level key", func(t *testing.T) {
		api := mockpermit.NewAPI(t)
		api.Handle(scopeRoute, scopeReply(t, ""))
		replies := map[string][]mockpermit.Reply{}
		for _, m := range sessionCalls() {
			replies[m.route] = append(replies[m.route], m.reply)
		}
		for route, list := range replies {
			api.HandleAs(sessionToken, route, list...)
		}
		c := projectClient(t, api)
		for _, m := range sessionCalls() {
			if err := m.call(t.Context(), c, sessionUser, "r1"); err != nil {
				t.Errorf("%s returned %v", m.name, err)
			}
		}
		requests := api.Requests()
		if len(requests) != len(sessionCalls())+1 ||
			requests[0].RawPath != "/v2/api-key/scope" {
			t.Fatalf("the calls sent %+v, want the lookup of the scope and one request for each "+
				"of the %d calls", requests, len(sessionCalls()))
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
			for _, m := range sessionCalls() {
				err := m.call(t.Context(), c, sessionUser, "r1")
				if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), m.op) {
					t.Errorf("%s returned %v, want an error that matches ErrInvalidConfig and "+
						"names %s", m.name, err, m.op)
				}
			}
			if n := len(api.Requests()); n != 1 {
				t.Errorf("the calls sent %d requests, want only the lookup of the scope", n)
			}
		})
	}
}

// TestElementsSessionListFilters checks the query of each list: none for nil options, page and
// per_page as the options give them, and each filter that is set, as it is given, in its query
// parameter; and that a Page or a PerPage less than zero is an error that matches
// ErrInvalidConfig, with no request.
func TestElementsSessionListFilters(t *testing.T) {
	requests := &ElementsAccessRequestsListOptions{
		ListOptions: ListOptions{Page: 3, PerPage: 5}, Status: models.RequestStatusDenied,
		Tenant: "acme", Role: "editor", Resource: "document", ResourceInstance: "readme",
	}
	approvals := &OperationApprovalsListOptions{
		ListOptions: ListOptions{Page: 3, PerPage: 5}, Status: models.RequestStatusApproved,
		Resource: "deployment", ResourceInstance: "prod",
	}
	tests := []struct {
		name  string
		route string
		call  func(c *Client) error
		query string
	}{
		{"requests, nil", "GET " + sessionRequestsPath, func(c *Client) error {
			_, err := c.Elements.ListAccessRequests(t.Context(), sessionUser, nil)
			return err
		}, ""},
		{"requests, every filter", "GET " + sessionRequestsPath, func(c *Client) error {
			_, err := c.Elements.ListAccessRequests(t.Context(), sessionUser, requests)
			return err
		}, "page=3&per_page=5&resource=document&resource_instance_id=readme&role=editor" +
			"&status=denied&tenant=acme"},
		{"requests, All", "GET " + sessionRequestsPath, func(c *Client) error {
			return firstError(c.Elements.AllAccessRequests(t.Context(), sessionUser,
				&ElementsAccessRequestsListOptions{Tenant: "acme"}))
		}, "page=1&per_page=100&tenant=acme"},
		{"approvals, nil", "GET " + sessionApprovalsPath, func(c *Client) error {
			_, err := c.Elements.ListOperationApprovals(t.Context(), sessionUser, nil)
			return err
		}, ""},
		{"approvals, every filter", "GET " + sessionApprovalsPath, func(c *Client) error {
			_, err := c.Elements.ListOperationApprovals(t.Context(), sessionUser, approvals)
			return err
		}, "page=3&per_page=5&resource=deployment&resource_instance=prod&status=approved"},
		{"approvals, All", "GET " + sessionApprovalsPath, func(c *Client) error {
			return firstError(c.Elements.AllOperationApprovals(t.Context(), sessionUser,
				&OperationApprovalsListOptions{Status: models.RequestStatusPending}))
		}, "page=1&per_page=100&status=pending"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.HandleAs(sessionToken, tc.route, mockpermit.Reply{Body: sessionEmptyPage})
			if err := tc.call(resourceClient(t, api)); err != nil {
				t.Fatalf("the list returned %v", err)
			}
			if diff := cmp.Diff([]string{tc.query}, queries(api)); diff != "" {
				t.Errorf("the queries differ (-want +got):\n%s", diff)
			}
		})
	}
	for _, page := range []ListOptions{{Page: -1}, {PerPage: -1}} {
		api := mockpermit.NewAPI(t)
		c := resourceClient(t, api)
		_, requestsErr := c.Elements.ListAccessRequests(t.Context(), sessionUser,
			&ElementsAccessRequestsListOptions{ListOptions: page})
		_, approvalsErr := c.Elements.ListOperationApprovals(t.Context(), sessionUser,
			&OperationApprovalsListOptions{ListOptions: page})
		allErr := firstError(c.Elements.AllOperationApprovals(t.Context(), sessionUser,
			&OperationApprovalsListOptions{ListOptions: page}))
		for _, err := range []error{requestsErr, approvalsErr, allErr} {
			if !errors.Is(err, ErrInvalidConfig) {
				t.Errorf("%+v: a list returned %v, want an error that matches ErrInvalidConfig",
					page, err)
			}
		}
		api.AssertUntouched()
	}
}

// TestElementsSessionPagesAndAll checks that a list returns the page of the reply, and that All
// reads each page in turn up to the one that the total_count of its reply shows to be the last,
// with the token on each request.
func TestElementsSessionPagesAndAll(t *testing.T) {
	approvals := func(from, to int) []models.OperationApprovalList {
		var items []models.OperationApprovalList
		for i := from; i < to; i++ {
			items = append(items, models.OperationApprovalList{
				OperationApprovalRead: models.OperationApprovalRead{ID: fmt.Sprint("a", i)},
			})
		}
		return items
	}
	api := mockpermit.NewAPI(t)
	api.HandleAs(sessionToken, "GET "+sessionApprovalsPath,
		pageOf(t, approvals(0, 2), `,"total_count":3,"page_count":2`),
		pageOf(t, approvals(0, 2), `,"total_count":3,"page_count":2`),
		pageOf(t, approvals(2, 3), `,"total_count":3,"page_count":2`))
	c := resourceClient(t, api)
	page, err := c.Elements.ListOperationApprovals(t.Context(), sessionUser,
		&OperationApprovalsListOptions{ListOptions: ListOptions{PerPage: 2}})
	want := &Page[models.OperationApprovalList]{
		Data: approvals(0, 2), Page: 1, PerPage: 2, TotalCount: new(3), PageCount: new(2),
	}
	if diff := cmp.Diff(want, page); diff != "" || err != nil {
		t.Errorf("ListOperationApprovals returned %v and a page that differs (-want +got):\n%s",
			err, diff)
	}
	items, errs := collect(t, c.Elements.AllOperationApprovals(t.Context(), sessionUser,
		&OperationApprovalsListOptions{ListOptions: ListOptions{PerPage: 2}}))
	if diff := cmp.Diff(approvals(0, 3), items); diff != "" || errs != nil {
		t.Errorf("AllOperationApprovals yielded %v and items that differ (-want +got):\n%s",
			errs, diff)
	}
	wantQueries := []string{"per_page=2", "page=1&per_page=2", "page=2&per_page=2"}
	if diff := cmp.Diff(wantQueries, queries(api)); diff != "" {
		t.Errorf("the queries differ (-want +got):\n%s", diff)
	}
}

// TestElementsSessionAllReadsPastEmptyPages checks where AllOperationApprovals stops, as the API
// counts in total_count the approvals that it leaves off its pages: it reads on past a page
// without approvals inside the count, and stops after the page whose number times its size
// reaches the count, from the first page or a later one, while a page without approvals and
// without a total_count ends the loop; and that AllAccessRequests stops at the first page without
// requests, whatever its total_count.
func TestElementsSessionAllReadsPastEmptyPages(t *testing.T) {
	approval := func(id string) []models.OperationApprovalList {
		return []models.OperationApprovalList{{
			OperationApprovalRead: models.OperationApprovalRead{ID: id},
		}}
	}
	none := []models.OperationApprovalList{}
	tests := []struct {
		name          string
		page, perPage int
		replies       []mockpermit.Reply
		want          []models.OperationApprovalList
		queries       []string
	}{
		{
			name: "an empty page, an approval and an empty page of 3", perPage: 1,
			replies: []mockpermit.Reply{
				pageOf(t, none, `,"total_count":3`), pageOf(t, approval("a2"), `,"total_count":3`),
				pageOf(t, none, `,"total_count":3`),
			},
			want:    approval("a2"),
			queries: []string{"page=1&per_page=1", "page=2&per_page=1", "page=3&per_page=1"},
		},
		{
			name: "two pages of one approval of 2", perPage: 1,
			replies: []mockpermit.Reply{
				pageOf(t, approval("a1"), `,"total_count":2`),
				pageOf(t, approval("a2"), `,"total_count":2`),
			},
			want:    append(approval("a1"), approval("a2")...),
			queries: []string{"page=1&per_page=1", "page=2&per_page=1"},
		},
		{
			name: "an empty first page without a count", perPage: 1,
			replies: []mockpermit.Reply{pageOf(t, none, ``)},
			queries: []string{"page=1&per_page=1"},
		},
		{
			name: "from page 2 of 3", page: 2, perPage: 1,
			replies: []mockpermit.Reply{
				pageOf(t, approval("a2"), `,"total_count":3`),
				pageOf(t, approval("a3"), `,"total_count":3`),
			},
			want:    append(approval("a2"), approval("a3")...),
			queries: []string{"page=2&per_page=1", "page=3&per_page=1"},
		},
		{
			name: "from page 2 of 3, two to a page", page: 2, perPage: 2,
			replies: []mockpermit.Reply{pageOf(t, approval("a3"), `,"total_count":3`)},
			want:    approval("a3"),
			queries: []string{"page=2&per_page=2"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.HandleAs(sessionToken, "GET "+sessionApprovalsPath, tc.replies...)
			opts := &OperationApprovalsListOptions{
				ListOptions: ListOptions{Page: tc.page, PerPage: tc.perPage},
			}
			items, errs := collect(t, resourceClient(t, api).Elements.AllOperationApprovals(
				t.Context(), sessionUser, opts))
			if diff := cmp.Diff(tc.want, items); diff != "" || errs != nil {
				t.Errorf("AllOperationApprovals yielded %v and items that differ "+
					"(-want +got):\n%s", errs, diff)
			}
			if diff := cmp.Diff(tc.queries, queries(api)); diff != "" {
				t.Errorf("the queries differ (-want +got):\n%s", diff)
			}
		})
	}
	api := mockpermit.NewAPI(t)
	api.HandleAs(sessionToken, "GET "+sessionRequestsPath,
		pageOf(t, []models.AccessRequestList{}, `,"total_count":3`))
	items, errs := collect(t, resourceClient(t, api).Elements.AllAccessRequests(t.Context(),
		sessionUser, &ElementsAccessRequestsListOptions{ListOptions: ListOptions{PerPage: 1}}))
	if len(items) != 0 || errs != nil || len(api.Requests()) != 1 {
		t.Errorf("AllAccessRequests of an empty page of 3 yielded %v and %v in %d requests, "+
			"want nothing in one", items, errs, len(api.Requests()))
	}
}

// TestElementsSessionApproveRole checks that ApproveAccessRequest with a review that names a role
// is an error that matches ErrInvalidConfig with the message of its rule, and sends no request,
// not even the lookup of the scope; that a token that the session does not allow comes first;
// and that after Close it returns ErrClosed.
func TestElementsSessionApproveRole(t *testing.T) {
	api := mockpermit.NewAPI(t)
	c := projectClient(t, api)
	review := models.AccessRequestReview{ReviewerComment: "Welcome", Role: "viewer"}
	_, err := c.Elements.ApproveAccessRequest(t.Context(), sessionUser, "r1", review)
	want := (&configError{
		setting: opApproveSessionAccessRequest + ": AccessRequestReview",
		rule:    validate.AccessRequestApproveRole,
	}).Error()
	if !errors.Is(err, ErrInvalidConfig) || err.Error() != want {
		t.Errorf("ApproveAccessRequest with the role %s returned %v, want %s", review.Role, err,
			want)
	}
	short := ElementsSession{ElementsConfigKey: "approvals", Token: models.NewSecret("short")}
	_, err = c.Elements.ApproveAccessRequest(t.Context(), short, "r1", review)
	want = (&configError{
		setting: opApproveSessionAccessRequest + ": ElementsSession.Token",
		rule:    validate.ElementsTokenInvalid,
	}).Error()
	if !errors.Is(err, ErrInvalidConfig) || err.Error() != want {
		t.Errorf("ApproveAccessRequest with a short token and a role returned %v, want %s", err,
			want)
	}
	if closeErr := c.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	_, err = c.Elements.ApproveAccessRequest(t.Context(), sessionUser, "r1", review)
	if !errors.Is(err, ErrClosed) {
		t.Errorf("ApproveAccessRequest with a role after Close returned %v, want ErrClosed", err)
	}
	api.AssertUntouched()
}

// TestElementsSessionsAfterClose checks that every call after Close returns an error that matches
// ErrClosed and sends no request, even with a session that the call refuses.
func TestElementsSessionsAfterClose(t *testing.T) {
	api := mockpermit.NewAPI(t)
	c := projectClient(t, api)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	bad := ElementsSession{ElementsConfigKey: "a/b", Token: models.NewSecret("short")}
	for _, m := range sessionCalls() {
		if err := m.call(t.Context(), c, sessionUser, "r1"); !errors.Is(err, ErrClosed) {
			t.Errorf("%s after Close returned %v, want ErrClosed", m.name, err)
		}
		if err := m.call(t.Context(), c, bad, "a/b"); !errors.Is(err, ErrClosed) {
			t.Errorf("%s of a bad session after Close returned %v, want ErrClosed", m.name, err)
		}
	}
	api.AssertUntouched()
}

// TestElementsSessionRetries checks that each call but the creates sends its request again after
// a 503, and that a create sends it again after a 429 but not after a 503, with the token on each
// attempt.
func TestElementsSessionRetries(t *testing.T) {
	again := http.Header{"Retry-After": {"0"}}
	limited := mockpermit.Reply{Status: http.StatusTooManyRequests, Header: again, Body: `{}`}
	unavailable := mockpermit.Reply{
		Status: http.StatusServiceUnavailable, Header: again, Body: `{}`,
	}
	for _, m := range sessionCalls() {
		replies := [][]mockpermit.Reply{{unavailable, m.reply}}
		if isCreate(m.op) {
			replies = [][]mockpermit.Reply{{limited, m.reply}, {unavailable}}
		}
		for _, list := range replies {
			api := mockpermit.NewAPI(t)
			api.HandleAs(sessionToken, m.route, list...)
			err := m.call(
				t.Context(),
				resourceClient(t, api, WithRetry(RetryPolicy{MaxRetries: 1})),
				sessionUser,
				"r1",
			)
			if last := list[len(list)-1]; last.Status == 0 && err != nil {
				t.Errorf("%s returned %v, want the result of the second request", m.name, err)
			} else if last.Status != 0 && mustError(t, err).StatusCode != last.Status {
				t.Errorf("%s returned %v, want the error of status %d", m.name, err, last.Status)
			}
			if n := len(api.Requests()); n != len(list) {
				t.Errorf("%s sent %d requests, want %d", m.name, n, len(list))
			}
		}
	}
}

// TestMalformedElementsSessionReplies checks that a reply in 200-299 that is not the model of the
// operation is an *Error that names the model, and nothing else.
func TestMalformedElementsSessionReplies(t *testing.T) {
	for _, m := range sessionCalls() {
		method, path, _ := strings.Cut(m.route, " ")
		op, _ := rest.Default().Op(m.op)
		model := "a valid models." + op.ResponseModel
		if op.MaxPerPage != 0 {
			model = "a valid list of models." + op.ResponseModel
		}
		want := "permit: " + m.op + ": " + method + " " + path + ": status 200: the reply is " +
			"not " + model
		for _, body := range []string{``, `null`, `"c"`, `{"id":1}`, `{} {}`} {
			api := mockpermit.NewAPI(t)
			api.HandleAs(sessionToken, m.route, mockpermit.Reply{Body: body})
			err := m.call(t.Context(), resourceClient(t, api), sessionUser, "r1")
			if e := mustError(t, err); e.Error() != want {
				t.Errorf("%s of the reply %q returned\n%v\nwant\n%s", m.name, body, err, want)
			}
		}
	}
}

// isCreate reports whether op is the create of an access request or an operation approval, which
// a call sends again only after a 429.
func isCreate(op string) bool {
	return op == opCreateSessionAccessRequest || op == opCreateOperationApproval
}

// failingTransport fails each request with err, as a proxy or a dialer that names what it got
// would.
type failingTransport struct {
	err error
}

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, f.err
}

// TestElementsSessionHoldsNoToken checks that the token of a session is in no error, log line or
// printed value: an error reply that echoes it in each field of its body, on the first attempt
// and on a retry, is an *Error whose text, Detail, Body and fields, and the Debug lines of both
// attempts, hold the marker in its place; so is an error of the transport that names it, and a
// token with characters that JSON escapes. The session prints the marker with fmt, encoding/json
// and slog. The client keeps nothing of the token: its Set does not hold it after the calls, and
// a later call with the API key whose error reply echoes it keeps it as it is, as no pattern
// finds it.
func TestElementsSessionHoldsNoToken(t *testing.T) {
	const escaping = `elements"token\login-01`
	tokens := []string{sessionToken, escaping}
	scanner := canary.NewScanner(sessionToken, escaping, mustJSONText(t, escaping))
	logger, logged := debugLog()
	lines := 0
	for _, token := range tokens {
		reply := mockpermit.Reply{
			Status: http.StatusServiceUnavailable, Header: http.Header{"Retry-After": {"0"}},
			Body: fmt.Sprintf(`{"error_code":"E_%[1]s","title":"%[1]s","message":"the `+
				`token %[1]s expired","id":"%[1]s","detail":"%[1]s"}`, mustJSONText(t, token)),
		}
		session := ElementsSession{ElementsConfigKey: "approvals", Token: models.NewSecret(token)}
		for _, m := range sessionCalls() {
			api := mockpermit.NewAPI(t)
			replies := []mockpermit.Reply{reply, reply}
			if isCreate(m.op) {
				replies = replies[:1]
			}
			lines += len(replies)
			api.HandleAs(token, m.route, replies...)
			c := resourceClient(t, api, WithLogger(logger), WithRetry(RetryPolicy{MaxRetries: 1}))
			err := m.call(t.Context(), c, session, "r1")
			e := mustError(t, err)
			if canary.Holds(e, token) || !bytes.Contains(e.Body, []byte(redact.Marker)) {
				t.Errorf("%s returned an *Error that holds the token, or no marker: %#v", m.name, e)
			}
			_, _ = fmt.Fprintf(scanner, "%v %+v %#v %s %s %s %v", err, err, e, e.Body, e.Detail,
				e.Error(), e.Validation)
			if c.secrets.Contains(token) {
				t.Errorf("the token joined the Set of the client of %s", m.name)
			}
		}
		transportErr := fmt.Errorf("the proxy refused the token %s", token)
		failing := resourceClient(t, mockpermit.NewAPI(t), WithLogger(logger),
			WithRetry(RetryPolicy{}),
			WithHTTPClient(&http.Client{Transport: failingTransport{err: transportErr}}))
		_, err := failing.Elements.GetOperationApproval(t.Context(), session, "r1")
		lines++
		if e := mustError(t, err); !errors.Is(err, transportErr) ||
			!strings.Contains(e.Error(), redact.Marker) {
			t.Errorf("the error of the transport is %v, want one that wraps its cause and "+
				"holds the marker", err)
		}
		_, _ = fmt.Fprintf(scanner, "%v %+v", err, err)
		for _, value := range []any{session, &session, []ElementsSession{session}} {
			_, _ = fmt.Fprintf(scanner, "%v %+v %#v %s\n", value, value, value, value)
			encoded, jsonErr := json.Marshal(value)
			if jsonErr != nil {
				t.Fatal(jsonErr)
			}
			_, _ = scanner.Write(encoded)
			for _, newHandler := range []func(io.Writer) slog.Handler{
				func(w io.Writer) slog.Handler { return slog.NewTextHandler(w, nil) },
				func(w io.Writer) slog.Handler { return slog.NewJSONHandler(w, nil) },
			} {
				slog.New(newHandler(scanner)).Info("the login", "session", value)
			}
		}
	}
	log := logged()
	if bytes.Count(log, []byte("\n")) != lines || !bytes.Contains(log, []byte(redact.Marker)) {
		t.Errorf("the Debug log has other than %d lines, one for each attempt, or no marker:\n%s",
			lines, log)
	}
	_, _ = scanner.Write(log)
	scanner.Check(t)

	control := mockpermit.NewAPI(t)
	control.HandleAs(sessionToken, "GET "+sessionRequestPath, mockpermit.Reply{
		Body: sessionReadBody,
	})
	control.Handle(getAccessRequestRoute, mockpermit.Reply{
		Status: http.StatusBadRequest, Body: `{"detail":"the token ` + sessionToken + `"}`,
	})
	c := resourceClient(t, control)
	if _, err := c.Elements.GetAccessRequest(t.Context(), sessionUser, "r1"); err != nil {
		t.Fatalf("GetAccessRequest returned %v", err)
	}
	_, err := c.AccessRequests.Get(t.Context(), accessRequestUser, accessRequestTestID)
	if e := mustError(t, err); !strings.Contains(e.Detail, sessionToken) {
		t.Errorf("a call with the API key after a call with the token returned the Detail %q, "+
			"want the token as it is, as the client keeps nothing of it", e.Detail)
	}
}

// mustJSONText returns s as a JSON string holds it, without the quotes.
func mustJSONText(t *testing.T, s string) string {
	t.Helper()
	quoted, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Trim(string(quoted), `"`)
}

// TestElementsTokenIsTheTokenOfTheLoginFixture checks that mockpermit.ElementsToken, the token
// that the Examples send, is the element_bearer_token of the reply fixture of the login, so that
// an Example can log in and then act as the login.
func TestElementsTokenIsTheTokenOfTheLoginFixture(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "replies", "elements_login_as.200.json"))
	if err != nil {
		t.Fatal(err)
	}
	var login struct {
		Token string `json:"element_bearer_token"`
	}
	if err := json.Unmarshal(body, &login); err != nil {
		t.Fatal(err)
	}
	if login.Token != mockpermit.ElementsToken || !validElementsToken(login.Token) {
		t.Errorf("the fixture holds the token %q, want mockpermit.ElementsToken %q, a token "+
			"that a session allows", login.Token, mockpermit.ElementsToken)
	}
}

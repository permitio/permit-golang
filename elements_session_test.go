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
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/redact"
	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the calls of an ElementsSession, as mockpermit.Server.HandleAs takes them, the
// token of the login of sessionUser, which no pattern of redact finds, so that only the Set of a
// call replaces it, and replies of the API.
const (
	sessionConfigPath     = "/v2/elements/{proj_id}/{env_id}/config/{elements_config_id}"
	sessionRequestsPath   = sessionConfigPath + "/access_requests"
	sessionRequestPath    = sessionRequestsPath + "/{access_request_id}"
	sessionApprovalsPath  = sessionConfigPath + "/operation_approval"
	sessionApprovalPath   = sessionApprovalsPath + "/{operation_approval_id}"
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
// its operation, its route and a reply of the API to it. A list sends the request of its first
// page; All returns the first error it yields.
type sessionTestCall struct {
	name, op, route string
	reply           mockpermit.Reply
	call            func(ctx context.Context, c *Client, s ElementsSession, id string) error
}

// sessionCalls returns a call of each method of ElementsService that acts as a login.
func sessionCalls() []sessionTestCall {
	page := mockpermit.Reply{Body: sessionEmptyPage}
	read := mockpermit.Reply{Body: sessionReadBody}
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
			name: "GetAccessRequest", op: opGetSessionAccessRequest,
			route: "GET " + sessionRequestPath, reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.GetAccessRequest(ctx, s, id)
				return err
			},
		},
		{
			name: "ApproveAccessRequest", op: opApproveSessionAccessRequest,
			route: "PUT " + sessionRequestPath + "/approve", reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.ApproveAccessRequest(ctx, s, id,
					models.AccessRequestReview{})
				return err
			},
		},
		{
			name: "DenyAccessRequest", op: opDenySessionAccessRequest,
			route: "PUT " + sessionRequestPath + "/deny", reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.DenyAccessRequest(ctx, s, id,
					models.AccessRequestReviewDeny{})
				return err
			},
		},
		{
			name: "CancelAccessRequest", op: opCancelSessionAccessRequest,
			route: "PUT " + sessionRequestPath + "/cancel", reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.CancelAccessRequest(ctx, s, id)
				return err
			},
		},
		{
			name: "UpdateAccessRequestReviewer", op: opUpdateSessionAccessRequestReviewer,
			route: "PATCH " + sessionRequestPath + "/reviewer",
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
			name: "GetOperationApproval", op: opGetOperationApproval,
			route: "GET " + sessionApprovalPath, reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.GetOperationApproval(ctx, s, id)
				return err
			},
		},
		{
			name: "ApproveOperationApproval", op: opApproveOperationApproval,
			route: "PUT " + sessionApprovalPath + "/approve", reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.ApproveOperationApproval(ctx, s, id,
					models.OperationApprovalReview{})
				return err
			},
		},
		{
			name: "DenyOperationApproval", op: opDenyOperationApproval,
			route: "PUT " + sessionApprovalPath + "/deny", reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.DenyOperationApproval(ctx, s, id,
					models.OperationApprovalReview{})
				return err
			},
		},
		{
			name: "CancelOperationApproval", op: opCancelOperationApproval,
			route: "PUT " + sessionApprovalPath + "/cancel", reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.CancelOperationApproval(ctx, s, id)
				return err
			},
		},
		{
			name: "UpdateOperationApprovalReviewer", op: opUpdateOperationApprovalReviewer,
			route: "PATCH " + sessionApprovalPath + "/reviewer",
			reply: read,
			call: func(ctx context.Context, c *Client, s ElementsSession, id string) error {
				_, err := c.Elements.UpdateOperationApprovalReviewer(ctx, s, id,
					models.OperationApprovalReview{ReviewerComment: "soon"})
				return err
			},
		},
	}
}

// TestElementsSessionTokens checks the tokens that a call sends: one of 12 characters or more,
// each printable ASCII other than a space, from ! to ~, which the request carries as it is. It
// checks that each call returns an error that matches ErrInvalidConfig, with the message of its
// rule, which names the operation and not the token, for a token that is empty, of 11 characters,
// or holds a space, a tab, a control character, DEL or a letter outside ASCII, also when the keys
// of the call are wrong too; and then for a key with a character that a session does not allow. It
// sends no request at all, not even the lookup of the scope.
func TestElementsSessionTokens(t *testing.T) {
	for _, token := range []string{
		"!!!!!!!!!!!!", "~~~~~~~~~~~~", `a"quoted\one`, "eyJhbGciOi.eyJzdWIi.c2lnbmF0dXJl",
	} {
		api := mockpermit.NewAPI(t)
		api.HandleAs(token, "GET "+sessionRequestPath, mockpermit.Reply{Body: sessionReadBody})
		session := ElementsSession{ElementsConfigKey: "approvals", Token: models.NewSecret(token)}
		_, err := resourceClient(t, api).Elements.GetAccessRequest(t.Context(), session, "r1")
		if err != nil {
			t.Errorf("GetAccessRequest with the token %q returned %v", token, err)
		}
	}
	api := mockpermit.NewAPI(t)
	c := projectClient(t, api)
	for _, m := range sessionCalls() {
		for _, token := range []string{
			"", "elements-11", "elements login", "elements\ttoken", "elements-token\x00",
			"elements-token\x7f", "elements-tokén", "elements-token\n",
		} {
			session := ElementsSession{ElementsConfigKey: "a/b", Token: models.NewSecret(token)}
			err := m.call(t.Context(), c, session, "a/b")
			want := (&configError{
				setting: m.op + ": ElementsSession.Token", rule: validate.ElementsTokenInvalid,
			}).Error()
			if !errors.Is(err, ErrInvalidConfig) || err.Error() != want {
				t.Errorf("%s with the token %q returned %v, want %s", m.name, token, err, want)
			}
			if token != "" && strings.Contains(fmt.Sprintf("%v %+v %#v", err, err, err), token) {
				t.Errorf("%s with the token %q returned an error that holds it", m.name, token)
			}
		}
		session := ElementsSession{ElementsConfigKey: "a:b", Token: sessionUser.Token}
		err := m.call(t.Context(), c, session, "r1")
		want := (&configError{
			setting: m.op + ": {elements_config_id}", rule: validate.PathSegmentCharacters,
		}).Error()
		if !errors.Is(err, ErrInvalidConfig) || err.Error() != want {
			t.Errorf("%s with the config a:b returned %v, want %s", m.name, err, want)
		}
	}
	api.AssertUntouched()
}

// TestElementsSessionAllReadsPastEmptyPages checks where AllOperationApprovals stops, as the API
// counts in total_count the approvals that it leaves off its pages: it reads on past a page
// without approvals inside the count, and stops after the page whose number times its size
// reaches the count, from the first page or a later one, while a page without approvals and
// without a total_count ends the loop; and that AllAccessRequests stops at the first page without
// requests, whatever its total_count.
func TestElementsSessionAllReadsPastEmptyPages(t *testing.T) {
	approval := func(ids ...string) []models.OperationApprovalList {
		var items []models.OperationApprovalList
		for _, id := range ids {
			items = append(items, models.OperationApprovalList{
				OperationApprovalRead: models.OperationApprovalRead{ID: id},
			})
		}
		return items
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
			name: "an empty first page without a count", perPage: 1,
			replies: []mockpermit.Reply{pageOf(t, none, ``)},
			queries: []string{"page=1&per_page=1"},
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

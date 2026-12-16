package permit

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the access requests that the tests answer, as mockpermit.Server.Handle takes them.
const (
	accessRequestsPath = "/v2/facts/{proj_id}/{env_id}/access_requests/" +
		"{elements_config_id}/user/{user_id}/tenant/{tenant_id}"
	accessRequestPath          = accessRequestsPath + "/{access_request_id}"
	createAccessRequestRoute   = "POST " + accessRequestsPath
	getAccessRequestRoute      = "GET " + accessRequestPath
	approveAccessRequestRoute  = "PUT " + accessRequestPath + "/approve"
	denyAccessRequestRoute     = "PUT " + accessRequestPath + "/deny"
	reviewerAccessRequestRoute = "PATCH " + accessRequestPath + "/reviewer"
)

// accessRequestTestID is the ID of the access request of the tests.
const accessRequestTestID = "00000000-0000-4000-8000-000000000811"

// accessRequestUser is the ElementsUser of the tests: alice, in the tenant acme, through the
// config approvals.
var accessRequestUser = ElementsUser{
	ElementsConfigKey: "approvals", UserKey: "alice", TenantKey: "acme",
}

// TestAccessRequestKeyBytes checks, for each byte, whether a value of an ElementsUser may hold it:
// only an ASCII letter, a digit and | @ + - . and _ may be in one.
func TestAccessRequestKeyBytes(t *testing.T) {
	const allowed = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789|@+-._"
	for b := range 256 {
		want := strings.IndexByte(allowed, byte(b)) >= 0
		if got := accessRequestKeyByte(byte(b)); got != want {
			t.Errorf("accessRequestKeyByte(%q) = %t, want %t", byte(b), got, want)
		}
	}
}

// TestAccessRequestKeysWithOtherCharacters checks that each method refuses a value of the
// ElementsUser, and an ID of an access request, that holds another byte than those of
// TestAccessRequestKeyBytes, anywhere in it: it could name another user, tenant or config. The
// call returns an error that matches ErrInvalidConfig and names the operation and the
// placeholder, and sends no request, not even the lookup of the scope; and after Close, it
// returns ErrClosed instead.
func TestAccessRequestKeysWithOtherCharacters(t *testing.T) {
	type call func(s *AccessRequestsService, user ElementsUser, id string) error
	// The calls that name one access request, and those that name only the user, by operation.
	idCalls := map[string]call{
		opGetAccessRequest: func(s *AccessRequestsService, user ElementsUser, id string) error {
			_, err := s.Get(t.Context(), user, id)
			return err
		},
		opApproveAccessRequest: func(s *AccessRequestsService, user ElementsUser, id string) error {
			_, err := s.Approve(t.Context(), user, id, models.AccessRequestReview{})
			return err
		},
		opDenyAccessRequest: func(s *AccessRequestsService, user ElementsUser, id string) error {
			_, err := s.Deny(t.Context(), user, id, models.AccessRequestReviewDeny{})
			return err
		},
		opCancelAccessRequest: func(s *AccessRequestsService, user ElementsUser, id string) error {
			_, err := s.Cancel(t.Context(), user, id)
			return err
		},
		opUpdateAccessRequestReviewer: func(s *AccessRequestsService, user ElementsUser,
			id string,
		) error {
			_, err := s.UpdateReviewer(t.Context(), user, id, models.AccessRequestReview{})
			return err
		},
	}
	userCalls := map[string]call{
		opCreateAccessRequest: func(s *AccessRequestsService, user ElementsUser, _ string) error {
			_, err := s.Create(t.Context(), user, models.AccessRequestUserCreate{})
			return err
		},
		opListAccessRequests: func(s *AccessRequestsService, user ElementsUser, _ string) error {
			_, err := s.List(t.Context(), user, nil)
			_, errs := collect(t, s.All(t.Context(), user, nil))
			if len(errs) != 1 || err == nil || errs[0].Error() != err.Error() {
				t.Errorf("as %+v, All yielded the errors %v, want that of List once: %v", user,
					errs, err)
			}
			return err
		},
	}
	everyCall := maps.Clone(idCalls)
	maps.Copy(everyCall, userCalls)
	for _, key := range []string{"../bob", "bob/"} {
		for _, p := range []struct {
			placeholder string
			user        ElementsUser
			id          string
			calls       map[string]call
		}{
			{
				"{elements_config_id}",
				ElementsUser{ElementsConfigKey: key, UserKey: "alice", TenantKey: "acme"},
				"r1", everyCall,
			},
			{
				"{user_id}",
				ElementsUser{ElementsConfigKey: "approvals", UserKey: key, TenantKey: "acme"},
				"r1", everyCall,
			},
			{
				"{tenant_id}",
				ElementsUser{ElementsConfigKey: "approvals", UserKey: "alice", TenantKey: key},
				"r1", everyCall,
			},
			{"{access_request_id}", accessRequestUser, key, idCalls},
		} {
			api := mockpermit.NewAPI(t)
			c := projectClient(t, api)
			for op, call := range p.calls {
				want := (&configError{
					setting: op + ": " + p.placeholder, rule: validate.PathSegmentCharacters,
				}).Error()
				err := call(c.AccessRequests, p.user, p.id)
				if !errors.Is(err, ErrInvalidConfig) || err.Error() != want {
					t.Errorf("%s with %q in %s returned %v, want %s", op, key, p.placeholder, err,
						want)
				}
			}
			if err := c.Close(); err != nil {
				t.Fatal(err)
			}
			for op, call := range p.calls {
				if err := call(c.AccessRequests, p.user, p.id); !errors.Is(err, ErrClosed) {
					t.Errorf("%s with %q in %s after Close returned %v, want ErrClosed", op, key,
						p.placeholder, err)
				}
			}
			api.AssertUntouched()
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
// role, as it refuses a role, and the zero review, which sends {}.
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
	create := func(r models.AccessRequestUserCreate) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.AccessRequests.Create(t.Context(), accessRequestUser, r)
			return err
		}
	}
	approve := func(r models.AccessRequestReview) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.AccessRequests.Approve(t.Context(), accessRequestUser,
				accessRequestTestID, r)
			return err
		}
	}
	deny := func(r models.AccessRequestReviewDeny) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.AccessRequests.Deny(t.Context(), accessRequestUser, accessRequestTestID, r)
			return err
		}
	}
	reviewer := func(r models.AccessRequestReview) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.AccessRequests.UpdateReviewer(t.Context(), accessRequestUser,
				accessRequestTestID, r)
			return err
		}
	}
	checkBodies(t, `{}`, []bodyCase{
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
	})
}

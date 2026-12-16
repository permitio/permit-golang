//go:build e2e

package e2e

import (
	"context"
	"errors"
	"iter"
	"maps"
	"slices"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework/seed"
)

// accessRequestKeys are the keys of the objects of a scenario of the access requests, each of
// which starts with the run's prefix: a tenant, the role of the reviewers, the role of the
// members, two roles that a user may ask for, the user who asks, the user who reviews, and the
// config of Permit Elements of approval_flow.
type accessRequestKeys struct {
	tenant, reviewers, members, auditor, billing, requester, reviewer, config string
}

// accessRequests is what the two scenarios of the access requests share. The calls of each name
// the user who makes them with a C: the permit.ElementsUser of a call with an API key, or the
// permit.ElementsSession of a login of the user.
type accessRequests[C any] struct {
	s *suite
	c *permit.Client
	k accessRequestKeys

	asRequester, asReviewer C

	// requesterID is the ID of the requester.
	requesterID string

	create func(context.Context, C, models.AccessRequestUserCreate) (
		*models.AccessRequestRead, error)
	get     func(context.Context, C, string) (*models.AccessRequestRead, error)
	approve func(context.Context, C, string, models.AccessRequestReview) (
		*models.AccessRequestApproved, error)
	deny func(context.Context, C, string, models.AccessRequestReviewDeny) (
		*models.AccessRequestDenied, error)
	cancel func(context.Context, C, string) (*models.AccessRequestCanceled, error)
	update func(context.Context, C, string, models.AccessRequestReview) (
		*models.AccessRequestRead, error)
}

// accessRequestLifecycle checks the calls of the access requests, which are in early access, with
// the environment-level API key of the scratch environment, and no WithScope. Both the requester
// and the reviewer have the role of reviewers, so that the reviewer may review and the requester
// may cancel. As the requester, it files a request for auditor; as the reviewer, it lists the
// pending requests, which hold that one alone, and approves it, as approval says. It files two
// requests for billing, which the reviewer denies and the requester cancels; List with the role
// billing lists those two, and All lists the three requests with their statuses. Last, the
// reviewer moves a request to another role, as move says: the API refuses UpdateReviewer with 403
// for now, so the scenario takes ErrForbidden, and logs it.
func accessRequestLifecycle(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		c := s.client(t, s.env.APIKey())
		ctx := s.ctx(t)
		k := s.accessRequestKeys("sdk-ar-")
		requesterID := s.seedAccessRequests(t, c, k, k.reviewers)
		as := func(user string) permit.ElementsUser {
			return permit.ElementsUser{
				ElementsConfigKey: k.config, UserKey: user, TenantKey: k.tenant,
			}
		}
		r := accessRequests[permit.ElementsUser]{
			s: s, c: c, k: k, requesterID: requesterID,
			asRequester: as(k.requester), asReviewer: as(k.reviewer),
			create: c.AccessRequests.Create, get: c.AccessRequests.Get,
			approve: c.AccessRequests.Approve, deny: c.AccessRequests.Deny,
			cancel: c.AccessRequests.Cancel, update: c.AccessRequests.UpdateReviewer,
		}
		filed := r.file(ctx, t, k.auditor)
		pending, err := c.AccessRequests.List(ctx, r.asReviewer,
			&permit.AccessRequestsListOptions{Status: models.RequestStatusPending})
		checkPending(t, pending, err, filed.ID)
		r.approval(ctx, t, filed)
		denied, canceled := r.denyAndCancel(ctx, t)
		page, err := c.AccessRequests.List(ctx, r.asReviewer,
			&permit.AccessRequestsListOptions{Role: k.billing})
		if err != nil {
			t.Fatalf("List of the access requests for %s: %v", k.billing, err)
		}
		billed := sortedKeys(page.Data, func(r models.AccessRequestList) string { return r.ID })
		if want := slices.Sorted(slices.Values([]string{denied, canceled})); !slices.Equal(billed,
			want) {
			t.Errorf("List with the role %s listed %v, want %v", k.billing, billed, want)
		}
		checkStatuses(t, c.AccessRequests.All(ctx, r.asReviewer, nil),
			map[string]models.RequestStatus{
				filed.ID: models.RequestStatusApproved, denied: models.RequestStatusDenied,
				canceled: models.RequestStatusCanceled,
			})
		if err := r.move(ctx, t); errors.Is(err, permit.ErrForbidden) {
			t.Logf("the API refused UpdateReviewer: %v", err)
		} else if err != nil {
			t.Errorf("UpdateReviewer: %v", err)
		}
	}
}

// elementsSessionAccessRequests checks the calls of the access requests of a login of Permit
// Elements, which are in early access: each sends the bearer token of a login of LoginAs, which
// the environment-level API key of the scratch environment asks for. The requester has the role
// of members, and the reviewer the role of reviewers. As the requester, it files a request for
// auditor; as the reviewer, it lists the pending requests for auditor in the tenant, which hold
// that one alone, while the requester lists the requester's own, and approves it, as approval
// says. It files two requests for billing, which the reviewer denies and the requester cancels;
// All with the role billing lists those two with their statuses. Last, the reviewer moves a
// request to another role, as move says.
func elementsSessionAccessRequests(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		c := s.client(t, s.env.APIKey())
		ctx := s.ctx(t)
		k := s.accessRequestKeys("sdk-sar-")
		requesterID := s.seedAccessRequests(t, c, k, k.members)
		r := accessRequests[permit.ElementsSession]{
			s: s, c: c, k: k, requesterID: requesterID,
			asRequester: s.loginSession(ctx, t, c, k.requester, k.tenant, k.config),
			asReviewer:  s.loginSession(ctx, t, c, k.reviewer, k.tenant, k.config),
			create:      c.Elements.CreateAccessRequest, get: c.Elements.GetAccessRequest,
			approve: c.Elements.ApproveAccessRequest, deny: c.Elements.DenyAccessRequest,
			cancel: c.Elements.CancelAccessRequest,
			update: c.Elements.UpdateAccessRequestReviewer,
		}
		filed := r.file(ctx, t, k.auditor)
		pending, err := c.Elements.ListAccessRequests(ctx, r.asReviewer,
			&permit.ElementsAccessRequestsListOptions{
				Status: models.RequestStatusPending, Role: k.auditor, Tenant: k.tenant,
			})
		checkPending(t, pending, err, filed.ID)
		own, err := c.Elements.ListAccessRequests(ctx, r.asRequester, nil)
		if err != nil || len(own.Data) == 0 || slices.ContainsFunc(own.Data,
			func(r models.AccessRequestList) bool {
				return r.RequestingUserID != requesterID
			}) {
			t.Errorf("ListAccessRequests as the requester returned %+v, %v; want the requester's "+
				"own requests alone", own, err)
		}
		r.approval(ctx, t, filed)
		denied, canceled := r.denyAndCancel(ctx, t)
		checkStatuses(t, c.Elements.AllAccessRequests(ctx, r.asReviewer,
			&permit.ElementsAccessRequestsListOptions{Role: k.billing, Tenant: k.tenant}),
			map[string]models.RequestStatus{
				denied: models.RequestStatusDenied, canceled: models.RequestStatusCanceled,
			})
		if err := r.move(ctx, t); err != nil {
			t.Errorf("UpdateAccessRequestReviewer: %v", err)
		}
	}
}

// accessRequestKeys returns the keys of a scenario whose keys start with prefix, after the run's
// prefix.
func (s *suite) accessRequestKeys(prefix string) accessRequestKeys {
	key := func(name string) string { return s.cfg.prefix.Key(prefix + name) }
	return accessRequestKeys{
		tenant: key("tenant"), reviewers: key("reviewers"), members: key("members"),
		auditor: key("auditor"), billing: key("billing"), requester: key("requester"),
		reviewer: key("reviewer"), config: key("config"),
	}
}

// seedAccessRequests creates the objects of k: the requester has requesterRole in the tenant, and
// the reviewer the role of reviewers; and a config of Permit Elements of approval_flow, which it
// registers with the ledger before it creates it with c, gives the reviewers LEVEL_1 and the
// other roles LEVEL_3. It returns the ID of the requester.
func (s *suite) seedAccessRequests(t *testing.T, c *permit.Client, k accessRequestKeys,
	requesterRole string,
) string {
	t.Helper()
	keys := slices.Compact([]string{k.reviewers, requesterRole, k.auditor, k.billing})
	roles := make([]seed.Role, len(keys))
	for i, key := range keys {
		roles[i] = seed.Role{Key: key}
	}
	s.seed(t, world{
		roles: roles, tenants: []string{k.tenant}, users: []string{k.requester, k.reviewer},
		assignments: []seed.RoleAssignment{
			{User: k.requester, Role: requesterRole, Tenant: k.tenant},
			{User: k.reviewer, Role: k.reviewers, Tenant: k.tenant},
		},
	})
	ctx := s.ctx(t)
	s.registerElementsConfig(k.config)
	if _, err := c.ElementsConfigs.Create(ctx, models.ElementsConfigCreate{
		Key: k.config, Name: k.config, ElementsType: models.ElementsTypeApprovalFlow,
		Settings: map[string]any{},
		RolesToLevels: map[models.ElementsPermissionLevel][]string{
			models.ElementsPermissionLevel1: keys[:1], models.ElementsPermissionLevel3: keys[1:],
		},
	}); err != nil {
		t.Fatalf("Create of the Elements config %s: %v", k.config, err)
	}
	requester, err := c.Users.Get(ctx, k.requester)
	if err != nil {
		t.Fatalf("Get of the user %s: %v", k.requester, err)
	}
	return requester.ID
}

// file files a request of the requester for role, and returns it: pending, of the requester, and
// with the reason of the create.
func (r accessRequests[C]) file(ctx context.Context, t *testing.T, role string,
) *models.AccessRequestRead {
	t.Helper()
	reason := "SDK e2e: " + role
	filed, err := r.create(ctx, r.asRequester, models.AccessRequestUserCreate{
		Details: models.AccessRequestCreateDetails{Tenant: r.k.tenant, Role: role},
		Reason:  reason,
	})
	if err != nil {
		t.Fatalf("the create of an access request for %s: %v", role, err)
	}
	if filed.ID == "" || filed.Status != models.RequestStatusPending ||
		filed.RequestingUserID != r.requesterID || filed.Reason != reason {
		t.Fatalf("the create returned %+v, want a pending request of the user %s with its reason",
			filed, r.requesterID)
	}
	return filed
}

// approval checks that the reviewer gets filed, a pending request for auditor; that the requester
// may not approve it, which matches ErrForbidden; and that the approval of the reviewer, with a
// comment, assigns auditor to the requester in the tenant, a role assignment that it registers
// with the ledger before the approval.
func (r accessRequests[C]) approval(ctx context.Context, t *testing.T,
	filed *models.AccessRequestRead,
) {
	t.Helper()
	got, err := r.get(ctx, r.asReviewer, filed.ID)
	if err != nil || got.ID != filed.ID || got.Status != models.RequestStatusPending {
		t.Errorf("the get of the request %s returned %+v, %v; want it pending", filed.ID, got, err)
	}
	_, err = r.approve(ctx, r.asRequester, filed.ID, models.AccessRequestReview{})
	if !errors.Is(err, permit.ErrForbidden) {
		t.Errorf("the approval by the requester of the requester's own request returned %v, want "+
			"an error that matches ErrForbidden", err)
	}
	granted := seed.RoleAssignment{User: r.k.requester, Role: r.k.auditor, Tenant: r.k.tenant}
	if err = seed.New(r.s.api, r.s.ledger, r.s.env).RegisterRoleAssignment(granted); err != nil {
		t.Fatalf("setup: %v", err)
	}
	approved, err := r.approve(ctx, r.asReviewer, filed.ID,
		models.AccessRequestReview{ReviewerComment: "Welcome"})
	if err != nil {
		t.Fatalf("the approval of the request %s: %v", filed.ID, err)
	}
	if approved.ID != filed.ID || approved.Status != models.RequestStatusApproved ||
		approved.ReviewerComment != "Welcome" {
		t.Errorf("the approval returned %+v, want the request %s approved with the comment "+
			"Welcome", approved, filed.ID)
	}
	if !hasTenantRole(ctx, t, r.c, r.k.requester, r.k.auditor, r.k.tenant) {
		t.Errorf("after the approval, the user %s does not have the role %s in the tenant %s",
			r.k.requester, r.k.auditor, r.k.tenant)
	}
}

// denyAndCancel files two requests for billing, which the reviewer denies with a comment and the
// requester cancels, checks that neither assigns billing, and returns their IDs.
func (r accessRequests[C]) denyAndCancel(ctx context.Context, t *testing.T) (string, string) {
	t.Helper()
	toDeny := r.file(ctx, t, r.k.billing)
	denied, err := r.deny(ctx, r.asReviewer, toDeny.ID,
		models.AccessRequestReviewDeny{ReviewerComment: "Ask your manager"})
	if err != nil || denied.Status != models.RequestStatusDenied ||
		denied.ReviewerComment != "Ask your manager" {
		t.Errorf("the denial of the request %s returned %+v, %v; want it denied with its comment",
			toDeny.ID, denied, err)
	}
	toCancel := r.file(ctx, t, r.k.billing)
	r.canceled(ctx, t, toCancel.ID)
	if hasTenantRole(ctx, t, r.c, r.k.requester, r.k.billing, r.k.tenant) {
		t.Errorf("after a denial and a cancel, the user %s has the role %s in the tenant %s",
			r.k.requester, r.k.billing, r.k.tenant)
	}
	return toDeny.ID, toCancel.ID
}

// move files a request for billing, which the reviewer moves to auditor with a comment, and which
// the requester then cancels. When the API refuses the move with an error, it checks that the
// request is unchanged, and returns the error.
func (r accessRequests[C]) move(ctx context.Context, t *testing.T) error {
	t.Helper()
	filed := r.file(ctx, t, r.k.billing)
	moved, refused := r.update(ctx, r.asReviewer, filed.ID,
		models.AccessRequestReview{Role: r.k.auditor, ReviewerComment: "Auditor fits"})
	if refused != nil {
		got, err := r.get(ctx, r.asReviewer, filed.ID)
		if err != nil || got.Status != models.RequestStatusPending ||
			got.Details.Role != filed.Details.Role || got.ReviewerComment != "" {
			t.Errorf("after a refused move, the get returned %+v, %v; want the request %+v "+
				"unchanged", got, err, filed)
		}
	} else if moved.Status != models.RequestStatusPending ||
		moved.Details.Role == filed.Details.Role || moved.ReviewerComment != "Auditor fits" {
		t.Errorf("the move returned %+v, want the request pending, for another role than %s, "+
			"with the comment Auditor fits", moved, filed.Details.Role)
	}
	r.canceled(ctx, t, filed.ID)
	return refused
}

// canceled checks that the requester cancels the request whose ID is id.
func (r accessRequests[C]) canceled(ctx context.Context, t *testing.T, id string) {
	t.Helper()
	got, err := r.cancel(ctx, r.asRequester, id)
	if err != nil || got.Status != models.RequestStatusCanceled {
		t.Errorf("the cancel of the request %s returned %+v, %v; want it canceled", id, got, err)
	}
}

// checkPending checks that page, a list of the pending requests that returned err, holds the
// request whose ID is id alone.
func checkPending(t *testing.T, page *permit.Page[models.AccessRequestList], err error, id string) {
	t.Helper()
	if err != nil || len(page.Data) != 1 || page.Data[0].ID != id ||
		page.TotalCount == nil || *page.TotalCount != 1 {
		t.Errorf("the list of the pending requests returned %+v, %v; want the request %s alone",
			page, err, id)
	}
}

// checkStatuses checks that all, an iterator of the access requests, yields the requests of want
// with their statuses, and no other.
func checkStatuses(t *testing.T, all iter.Seq2[models.AccessRequestList, error],
	want map[string]models.RequestStatus,
) {
	t.Helper()
	got := map[string]models.RequestStatus{}
	for request, err := range all {
		if err != nil {
			t.Fatalf("the iterator of the access requests: %v", err)
		}
		got[request.ID] = request.Status
	}
	if !maps.Equal(got, want) {
		t.Errorf("the iterator yielded the requests %v, want %v", got, want)
	}
}

// hasTenantRole reports whether the API lists an assignment of role to user in tenant, and fails
// t when the list returns an error.
func hasTenantRole(ctx context.Context, t *testing.T, c *permit.Client, user, role,
	tenant string,
) bool {
	t.Helper()
	page, err := c.RoleAssignments.List(ctx, &permit.RoleAssignmentsListOptions{
		Users: []string{user}, Roles: []string{role}, Tenants: []string{tenant},
	})
	if err != nil {
		t.Fatalf("List of the role assignments of %s, %s and %s: %v", user, role, tenant, err)
	}
	return len(page.Data) > 0
}

//go:build e2e

package e2e

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework/seed"
)

// accessRequestKeys are the keys of the objects of accessRequestLifecycle, each of which starts
// with the run's prefix: a tenant, the role of the reviewers, two roles that a user may ask for,
// the user who asks, the user who reviews, and the config of Permit Elements of approval_flow.
type accessRequestKeys struct {
	tenant, reviewers, auditor, billing, requester, reviewer, config string
}

// accessRequestLifecycle checks the calls of the access requests, which are in early access, with
// the environment-level API key of the scratch environment, and no WithScope. Its seed is a tenant,
// a role of reviewers, two roles to ask for, auditor and billing, and two users, the requester
// and the reviewer, who each have the role of reviewers in the tenant, so that the reviewer may
// review and the requester may cancel. It creates a config of Permit Elements of approval_flow,
// which it registers with the ledger before it creates it, that gives the reviewers LEVEL_1 and
// the other roles LEVEL_3. As the requester, it files a request for auditor; as the reviewer, it
// lists the pending requests, which hold that one alone, and gets it. The requester may not
// approve the request, which matches ErrForbidden; the reviewer approves it with a comment, which
// assigns auditor to the requester in the tenant, a role assignment that the scenario registers
// with the ledger before the approval. It files two requests for billing, which the reviewer
// denies and the requester cancels; neither assigns billing, and List with the role billing lists
// those two. All lists the three requests with their statuses. Last, it files a request for
// billing, which the reviewer moves to auditor with UpdateReviewer, and which the requester
// cancels: the API refuses UpdateReviewer with 403 for now, so the scenario takes ErrForbidden,
// logs it, and checks that the request did not change.
func accessRequestLifecycle(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		k := accessRequestKeys{
			tenant: s.cfg.prefix.Key("sdk-ar-tenant"), config: s.cfg.prefix.Key("sdk-ar-config"),
			reviewers: s.cfg.prefix.Key("sdk-ar-reviewers"),
			auditor:   s.cfg.prefix.Key("sdk-ar-auditor"),
			billing:   s.cfg.prefix.Key("sdk-ar-billing"),
			requester: s.cfg.prefix.Key("sdk-ar-requester"),
			reviewer:  s.cfg.prefix.Key("sdk-ar-reviewer"),
		}
		s.seed(t, world{
			roles:   []seed.Role{{Key: k.reviewers}, {Key: k.auditor}, {Key: k.billing}},
			tenants: []string{k.tenant}, users: []string{k.requester, k.reviewer},
			assignments: []seed.RoleAssignment{
				{User: k.requester, Role: k.reviewers, Tenant: k.tenant},
				{User: k.reviewer, Role: k.reviewers, Tenant: k.tenant},
			},
		})
		c := s.client(t, s.env.APIKey())
		ctx := s.ctx(t)
		s.registerElementsConfig(k.config)
		if _, err := c.ElementsConfigs.Create(ctx, models.ElementsConfigCreate{
			Key: k.config, Name: k.config, ElementsType: models.ElementsTypeApprovalFlow,
			Settings: map[string]any{},
			RolesToLevels: map[models.ElementsPermissionLevel][]string{
				models.ElementsPermissionLevel1: {k.reviewers},
				models.ElementsPermissionLevel3: {k.auditor, k.billing},
			},
		}); err != nil {
			t.Fatalf("Create of the Elements config %s: %v", k.config, err)
		}
		requester, err := c.Users.Get(ctx, k.requester)
		if err != nil {
			t.Fatalf("Get of the user %s: %v", k.requester, err)
		}
		filed := fileAndApprove(ctx, t, s, c, k, requester.ID)
		denied, canceled := denyAndCancel(ctx, t, c, k)
		listAccessRequests(ctx, t, c, k, map[string]models.RequestStatus{
			filed: models.RequestStatusApproved, denied: models.RequestStatusDenied,
			canceled: models.RequestStatusCanceled,
		})
		reviewAndCancel(ctx, t, c, k)
	}
}

// actingAs returns the ElementsUser of a call of the access requests of k as user.
func (k accessRequestKeys) actingAs(user string) permit.ElementsUser {
	return permit.ElementsUser{ElementsConfigKey: k.config, UserKey: user, TenantKey: k.tenant}
}

// askingFor returns the body of a request of the access requests of k for role.
func (k accessRequestKeys) askingFor(role string) models.AccessRequestUserCreate {
	return models.AccessRequestUserCreate{
		Details: models.AccessRequestCreateDetails{Tenant: k.tenant, Role: role},
		Reason:  "SDK e2e: " + role,
	}
}

// fileAndApprove files a request of the requester of k, whose ID is requesterID, for auditor;
// checks that the reviewer lists it alone among the pending requests and gets it, that the
// requester may not approve it, and that the reviewer's approval assigns auditor to the
// requester; and returns the ID of the request.
func fileAndApprove(ctx context.Context, t *testing.T, s *suite, c *permit.Client,
	k accessRequestKeys, requesterID string,
) string {
	t.Helper()
	asRequester, asReviewer := k.actingAs(k.requester), k.actingAs(k.reviewer)
	filed, err := c.AccessRequests.Create(ctx, asRequester, k.askingFor(k.auditor))
	if err != nil {
		t.Fatalf("Create of an access request for %s: %v", k.auditor, err)
	}
	if filed.ID == "" || filed.Status != models.RequestStatusPending ||
		filed.RequestingUserID != requesterID || filed.Reason != "SDK e2e: "+k.auditor {
		t.Fatalf("Create returned %+v, want a pending request of the user %s with its reason",
			filed, requesterID)
	}
	pending, err := c.AccessRequests.List(ctx, asReviewer, &permit.AccessRequestsListOptions{
		Status: models.RequestStatusPending,
	})
	if err != nil || len(pending.Data) != 1 || pending.Data[0].ID != filed.ID ||
		pending.TotalCount == nil || *pending.TotalCount != 1 {
		t.Errorf("List of the pending requests returned %+v, %v; want the request %s alone",
			pending, err, filed.ID)
	}
	got, err := c.AccessRequests.Get(ctx, asReviewer, filed.ID)
	if err != nil || got.ID != filed.ID || got.Status != models.RequestStatusPending {
		t.Errorf("Get of the request %s returned %+v, %v; want it pending", filed.ID, got, err)
	}
	_, err = c.AccessRequests.Approve(ctx, asRequester, filed.ID, models.AccessRequestReview{})
	if !errors.Is(err, permit.ErrForbidden) {
		t.Errorf("Approve by the requester of the requester's own request returned %v, want an "+
			"error that matches ErrForbidden", err)
	}
	granted := seed.RoleAssignment{User: k.requester, Role: k.auditor, Tenant: k.tenant}
	if err = seed.New(s.api, s.ledger, s.env).RegisterRoleAssignment(granted); err != nil {
		t.Fatalf("setup: %v", err)
	}
	approved, err := c.AccessRequests.Approve(ctx, asReviewer, filed.ID,
		models.AccessRequestReview{ReviewerComment: "Welcome"})
	if err != nil {
		t.Fatalf("Approve of the request %s: %v", filed.ID, err)
	}
	if approved.ID != filed.ID || approved.Status != models.RequestStatusApproved ||
		approved.ReviewerComment != "Welcome" {
		t.Errorf("Approve returned %+v, want the request %s approved with the comment Welcome",
			approved, filed.ID)
	}
	if !hasTenantRole(ctx, t, c, k.requester, k.auditor, k.tenant) {
		t.Errorf("after the approval, the user %s does not have the role %s in the tenant %s",
			k.requester, k.auditor, k.tenant)
	}
	return filed.ID
}

// denyAndCancel files two requests of the requester of k for billing, which the reviewer denies
// and the requester cancels, checks that neither assigns billing and that List with the role
// billing lists those two, the only requests for billing, and returns their IDs.
func denyAndCancel(ctx context.Context, t *testing.T, c *permit.Client, k accessRequestKeys,
) (string, string) {
	t.Helper()
	asRequester, asReviewer := k.actingAs(k.requester), k.actingAs(k.reviewer)
	toDeny, err := c.AccessRequests.Create(ctx, asRequester, k.askingFor(k.billing))
	if err != nil {
		t.Fatalf("Create of an access request for %s: %v", k.billing, err)
	}
	denied, err := c.AccessRequests.Deny(ctx, asReviewer, toDeny.ID,
		models.AccessRequestReviewDeny{ReviewerComment: "Ask your manager"})
	if err != nil || denied.Status != models.RequestStatusDenied ||
		denied.ReviewerComment != "Ask your manager" {
		t.Errorf("Deny of the request %s returned %+v, %v; want it denied with its comment",
			toDeny.ID, denied, err)
	}
	toCancel, err := c.AccessRequests.Create(ctx, asRequester, k.askingFor(k.billing))
	if err != nil {
		t.Fatalf("Create of an access request for %s: %v", k.billing, err)
	}
	canceled, err := c.AccessRequests.Cancel(ctx, asRequester, toCancel.ID)
	if err != nil || canceled.Status != models.RequestStatusCanceled {
		t.Errorf("Cancel of the request %s returned %+v, %v; want it canceled", toCancel.ID,
			canceled, err)
	}
	if hasTenantRole(ctx, t, c, k.requester, k.billing, k.tenant) {
		t.Errorf("after a denial and a cancel, the user %s has the role %s in the tenant %s",
			k.requester, k.billing, k.tenant)
	}
	page, err := c.AccessRequests.List(ctx, asReviewer,
		&permit.AccessRequestsListOptions{Role: k.billing})
	if err != nil {
		t.Fatalf("List of the access requests for %s: %v", k.billing, err)
	}
	var billed []string
	for _, request := range page.Data {
		billed = append(billed, request.ID)
	}
	want := []string{toDeny.ID, toCancel.ID}
	slices.Sort(billed)
	slices.Sort(want)
	if !slices.Equal(billed, want) {
		t.Errorf("List with the role %s listed %v, want %v", k.billing, billed, want)
	}
	return toDeny.ID, toCancel.ID
}

// listAccessRequests checks that All, as the reviewer of k, lists the requests of want with
// their statuses, and no other.
func listAccessRequests(ctx context.Context, t *testing.T, c *permit.Client, k accessRequestKeys,
	want map[string]models.RequestStatus,
) {
	t.Helper()
	got := map[string]models.RequestStatus{}
	for request, err := range c.AccessRequests.All(ctx, k.actingAs(k.reviewer), nil) {
		if err != nil {
			t.Fatalf("All of the access requests: %v", err)
		}
		got[request.ID] = request.Status
	}
	if !maps.Equal(got, want) {
		t.Errorf("All listed the requests %v, want %v", got, want)
	}
}

// reviewAndCancel files a request of the requester of k for billing, which the reviewer moves to
// auditor with a comment with UpdateReviewer, and which the requester then cancels. The API
// refuses UpdateReviewer with 403 for now: on an error that matches ErrForbidden, it logs the
// refusal and checks that the request is unchanged.
func reviewAndCancel(ctx context.Context, t *testing.T, c *permit.Client, k accessRequestKeys) {
	t.Helper()
	asRequester, asReviewer := k.actingAs(k.requester), k.actingAs(k.reviewer)
	filed, err := c.AccessRequests.Create(ctx, asRequester, k.askingFor(k.billing))
	if err != nil {
		t.Fatalf("Create of an access request for %s: %v", k.billing, err)
	}
	updated, err := c.AccessRequests.UpdateReviewer(ctx, asReviewer, filed.ID,
		models.AccessRequestReview{Role: k.auditor, ReviewerComment: "Auditor fits"})
	switch {
	case errors.Is(err, permit.ErrForbidden):
		t.Logf("the API refused UpdateReviewer of the request %s: %v", filed.ID, err)
		got, getErr := c.AccessRequests.Get(ctx, asReviewer, filed.ID)
		if getErr != nil || got.Status != models.RequestStatusPending ||
			got.Details.Role != filed.Details.Role || got.ReviewerComment != "" {
			t.Errorf("after the refused UpdateReviewer, Get returned %+v, %v; want the request "+
				"%+v unchanged", got, getErr, filed)
		}
	case err != nil:
		t.Errorf("UpdateReviewer of the request %s: %v", filed.ID, err)
	case updated.Status != models.RequestStatusPending ||
		updated.Details.Role == filed.Details.Role || updated.ReviewerComment != "Auditor fits":
		t.Errorf("UpdateReviewer returned %+v, want the request pending, for another role than "+
			"%s, with the comment Auditor fits", updated, filed.Details.Role)
	}
	canceled, err := c.AccessRequests.Cancel(ctx, asRequester, filed.ID)
	if err != nil || canceled.Status != models.RequestStatusCanceled {
		t.Errorf("Cancel of the request %s returned %+v, %v; want it canceled", filed.ID,
			canceled, err)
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

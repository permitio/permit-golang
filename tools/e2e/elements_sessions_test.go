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

// loginSession logs user in to tenant with c and returns the ElementsSession of the login on the
// config of Permit Elements whose key is config. The login's credentials join the secrets that
// no Debug log of the run may hold, as scanLogin says. It fails t when the login fails.
func (s *suite) loginSession(ctx context.Context, t *testing.T, c *permit.Client, user, tenant,
	config string,
) permit.ElementsSession {
	t.Helper()
	login, err := c.Elements.LoginAs(ctx, models.UserLoginRequestInput{
		UserID: user, TenantID: tenant,
	})
	if err != nil {
		t.Fatalf("LoginAs of the user %s in the tenant %s: %v", user, tenant, err)
	}
	if login.Error != "" || login.ElementBearerToken.Value() == "" {
		t.Fatalf("LoginAs of the user %s in the tenant %s returned the error %q, want a login "+
			"with a bearer token", user, tenant, login.Error)
	}
	s.scanLogin(t, login)
	return permit.ElementsSession{ElementsConfigKey: config, Token: login.ElementBearerToken}
}

// sessionRequestKeys are the keys of the objects of elementsSessionAccessRequests, each of which
// starts with the run's prefix: a tenant, the role of the reviewers, the role of the members, two
// roles that a user may ask for, the user who asks, the user who reviews, and the config of Permit
// Elements of approval_flow.
type sessionRequestKeys struct {
	tenant, reviewers, members, auditor, billing, requester, reviewer, config string
}

// elementsSessionAccessRequests checks the calls of the access requests of a login of Permit
// Elements, which are in early access: each sends the bearer token of a login of LoginAs, which
// the environment-level API key of the scratch environment asks for. Its seed is a tenant, a role
// of reviewers, a role of members, two roles to ask for, auditor and billing, the requester, who
// has the role of members in the tenant, and the reviewer, who has the role of reviewers. It
// creates a config of Permit Elements of approval_flow, which it registers with the ledger before
// it creates it, that gives the reviewers LEVEL_1 and the other roles LEVEL_3, and logs both users
// in to the tenant. As the requester, it files a request for auditor; as the reviewer, it lists
// the pending requests for auditor in the tenant, which hold that one alone, and gets it; the
// requester lists the requester's own. The requester may not approve the request, which matches
// ErrForbidden; the reviewer approves it with a comment, which assigns auditor to the requester in
// the tenant, a role assignment that the scenario registers with the ledger before the approval.
// It files two requests for billing, which the reviewer denies and the requester cancels; neither
// assigns billing, and All with the role billing lists those two with their statuses. Last, it
// files a request for billing, which the reviewer moves to auditor with a comment with
// UpdateAccessRequestReviewer, and which the requester cancels.
func elementsSessionAccessRequests(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		k := sessionRequestKeys{
			tenant: s.cfg.prefix.Key("sdk-sar-tenant"), config: s.cfg.prefix.Key("sdk-sar-config"),
			reviewers: s.cfg.prefix.Key("sdk-sar-reviewers"),
			members:   s.cfg.prefix.Key("sdk-sar-members"),
			auditor:   s.cfg.prefix.Key("sdk-sar-auditor"),
			billing:   s.cfg.prefix.Key("sdk-sar-billing"),
			requester: s.cfg.prefix.Key("sdk-sar-requester"),
			reviewer:  s.cfg.prefix.Key("sdk-sar-reviewer"),
		}
		s.seed(t, world{
			roles: []seed.Role{
				{Key: k.reviewers}, {Key: k.members}, {Key: k.auditor}, {Key: k.billing},
			},
			tenants: []string{k.tenant}, users: []string{k.requester, k.reviewer},
			assignments: []seed.RoleAssignment{
				{User: k.requester, Role: k.members, Tenant: k.tenant},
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
				models.ElementsPermissionLevel3: {k.members, k.auditor, k.billing},
			},
		}); err != nil {
			t.Fatalf("Create of the Elements config %s: %v", k.config, err)
		}
		requester, err := c.Users.Get(ctx, k.requester)
		if err != nil {
			t.Fatalf("Get of the user %s: %v", k.requester, err)
		}
		asRequester := s.loginSession(ctx, t, c, k.requester, k.tenant, k.config)
		asReviewer := s.loginSession(ctx, t, c, k.reviewer, k.tenant, k.config)
		fileAndApproveAsLogins(ctx, t, s, c, k, requester.ID, asRequester, asReviewer)
		denied, canceled := denyAndCancelAsLogins(ctx, t, c, k, asRequester, asReviewer)
		got := map[string]models.RequestStatus{}
		for request, err := range c.Elements.AllAccessRequests(ctx, asReviewer,
			&permit.ElementsAccessRequestsListOptions{Role: k.billing, Tenant: k.tenant}) {
			if err != nil {
				t.Fatalf("AllAccessRequests of the requests for %s: %v", k.billing, err)
			}
			got[request.ID] = request.Status
		}
		want := map[string]models.RequestStatus{
			denied: models.RequestStatusDenied, canceled: models.RequestStatusCanceled,
		}
		if !maps.Equal(got, want) {
			t.Errorf("AllAccessRequests with the role %s listed %v, want %v", k.billing, got, want)
		}
		if hasTenantRole(ctx, t, c, k.requester, k.billing, k.tenant) {
			t.Errorf("after a denial and a cancel, the user %s has the role %s in the tenant %s",
				k.requester, k.billing, k.tenant)
		}
		moveAndCancelAsLogins(ctx, t, c, k, asRequester, asReviewer)
	}
}

// askingFor returns the body of a request of the access requests of k for role.
func (k sessionRequestKeys) askingFor(role string) models.AccessRequestUserCreate {
	return models.AccessRequestUserCreate{
		Details: models.AccessRequestCreateDetails{Tenant: k.tenant, Role: role},
		Reason:  "SDK e2e: " + role,
	}
}

// fileAndApproveAsLogins files a request of the requester of k, whose ID is requesterID, for
// auditor, as asRequester; checks that asReviewer lists it alone among the pending requests for
// auditor in the tenant and gets it, that asRequester lists only the requester's own requests and
// may not approve it, and that the approval of asReviewer assigns auditor to the requester.
func fileAndApproveAsLogins(ctx context.Context, t *testing.T, s *suite, c *permit.Client,
	k sessionRequestKeys, requesterID string, asRequester, asReviewer permit.ElementsSession,
) {
	t.Helper()
	filed, err := c.Elements.CreateAccessRequest(ctx, asRequester, k.askingFor(k.auditor))
	if err != nil {
		t.Fatalf("CreateAccessRequest for %s: %v", k.auditor, err)
	}
	if filed.ID == "" || filed.Status != models.RequestStatusPending ||
		filed.RequestingUserID != requesterID || filed.Reason != "SDK e2e: "+k.auditor {
		t.Fatalf("CreateAccessRequest returned %+v, want a pending request of the user %s with "+
			"its reason", filed, requesterID)
	}
	pending, err := c.Elements.ListAccessRequests(ctx, asReviewer,
		&permit.ElementsAccessRequestsListOptions{
			Status: models.RequestStatusPending, Role: k.auditor, Tenant: k.tenant,
		})
	if err != nil || len(pending.Data) != 1 || pending.Data[0].ID != filed.ID ||
		pending.TotalCount == nil || *pending.TotalCount != 1 {
		t.Errorf("ListAccessRequests of the pending requests returned %+v, %v; want the request "+
			"%s alone", pending, err, filed.ID)
	}
	own, err := c.Elements.ListAccessRequests(ctx, asRequester, nil)
	if err != nil || len(own.Data) == 0 || slices.ContainsFunc(own.Data,
		func(r models.AccessRequestList) bool { return r.RequestingUserID != requesterID }) {
		t.Errorf("ListAccessRequests as the requester returned %+v, %v; want the requester's own "+
			"requests alone", own, err)
	}
	got, err := c.Elements.GetAccessRequest(ctx, asReviewer, filed.ID)
	if err != nil || got.ID != filed.ID || got.Status != models.RequestStatusPending {
		t.Errorf("GetAccessRequest of %s returned %+v, %v; want it pending", filed.ID, got, err)
	}
	_, err = c.Elements.ApproveAccessRequest(ctx, asRequester, filed.ID,
		models.AccessRequestReview{})
	if !errors.Is(err, permit.ErrForbidden) {
		t.Errorf("ApproveAccessRequest by the requester of the requester's own request returned "+
			"%v, want an error that matches ErrForbidden", err)
	}
	granted := seed.RoleAssignment{User: k.requester, Role: k.auditor, Tenant: k.tenant}
	if err = seed.New(s.api, s.ledger, s.env).RegisterRoleAssignment(granted); err != nil {
		t.Fatalf("setup: %v", err)
	}
	approved, err := c.Elements.ApproveAccessRequest(ctx, asReviewer, filed.ID,
		models.AccessRequestReview{ReviewerComment: "Welcome"})
	if err != nil {
		t.Fatalf("ApproveAccessRequest of %s: %v", filed.ID, err)
	}
	if approved.ID != filed.ID || approved.Status != models.RequestStatusApproved ||
		approved.ReviewerComment != "Welcome" {
		t.Errorf("ApproveAccessRequest returned %+v, want the request %s approved with the "+
			"comment Welcome", approved, filed.ID)
	}
	if !hasTenantRole(ctx, t, c, k.requester, k.auditor, k.tenant) {
		t.Errorf("after the approval, the user %s does not have the role %s in the tenant %s",
			k.requester, k.auditor, k.tenant)
	}
}

// denyAndCancelAsLogins files two requests of the requester of k for billing, as asRequester,
// which asReviewer denies with a comment and asRequester cancels, checks their statuses, and
// returns their IDs.
func denyAndCancelAsLogins(ctx context.Context, t *testing.T, c *permit.Client,
	k sessionRequestKeys, asRequester, asReviewer permit.ElementsSession,
) (string, string) {
	t.Helper()
	toDeny, err := c.Elements.CreateAccessRequest(ctx, asRequester, k.askingFor(k.billing))
	if err != nil {
		t.Fatalf("CreateAccessRequest for %s: %v", k.billing, err)
	}
	denied, err := c.Elements.DenyAccessRequest(ctx, asReviewer, toDeny.ID,
		models.AccessRequestReviewDeny{ReviewerComment: "Ask your manager"})
	if err != nil || denied.Status != models.RequestStatusDenied ||
		denied.ReviewerComment != "Ask your manager" {
		t.Errorf("DenyAccessRequest of %s returned %+v, %v; want it denied with its comment",
			toDeny.ID, denied, err)
	}
	toCancel, err := c.Elements.CreateAccessRequest(ctx, asRequester, k.askingFor(k.billing))
	if err != nil {
		t.Fatalf("CreateAccessRequest for %s: %v", k.billing, err)
	}
	canceled, err := c.Elements.CancelAccessRequest(ctx, asRequester, toCancel.ID)
	if err != nil || canceled.Status != models.RequestStatusCanceled {
		t.Errorf("CancelAccessRequest of %s returned %+v, %v; want it canceled", toCancel.ID,
			canceled, err)
	}
	return toDeny.ID, toCancel.ID
}

// moveAndCancelAsLogins files a request of the requester of k for billing, as asRequester, which
// asReviewer moves to auditor with a comment with UpdateAccessRequestReviewer, and which
// asRequester then cancels.
func moveAndCancelAsLogins(ctx context.Context, t *testing.T, c *permit.Client,
	k sessionRequestKeys, asRequester, asReviewer permit.ElementsSession,
) {
	t.Helper()
	filed, err := c.Elements.CreateAccessRequest(ctx, asRequester, k.askingFor(k.billing))
	if err != nil {
		t.Fatalf("CreateAccessRequest for %s: %v", k.billing, err)
	}
	moved, err := c.Elements.UpdateAccessRequestReviewer(ctx, asReviewer, filed.ID,
		models.AccessRequestReview{Role: k.auditor, ReviewerComment: "Auditor fits"})
	if err != nil || moved.Status != models.RequestStatusPending ||
		moved.Details.Role == filed.Details.Role || moved.ReviewerComment != "Auditor fits" {
		t.Errorf("UpdateAccessRequestReviewer of %s returned %+v, %v; want it pending, for "+
			"another role than %s, with the comment Auditor fits", filed.ID, moved, err,
			filed.Details.Role)
	}
	canceled, err := c.Elements.CancelAccessRequest(ctx, asRequester, filed.ID)
	if err != nil || canceled.Status != models.RequestStatusCanceled {
		t.Errorf("CancelAccessRequest of %s returned %+v, %v; want it canceled", filed.ID,
			canceled, err)
	}
}

// The keys of the roles of a resource that the operation approvals of its instances read, which
// the API gives these keys and no prefix.
const (
	approvalReviewerRole = "_Reviewer_"
	approvalApprovedRole = "_Approved_"
)

// approvalKeys are the keys of the objects of operationApprovalLifecycle, each of which starts
// with the run's prefix: a tenant, a role of members, a resource, the keys of two of its
// instances, the user who asks, the user who reviews, and the config of Permit Elements of
// operation_approval.
type approvalKeys struct {
	tenant, members, resource, readme, other, requester, reviewer, config string
}

// operationApprovalLifecycle checks the calls of the operation approvals, which are in early
// access: each sends the bearer token of a login of LoginAs, which the environment-level API key
// of the scratch environment asks for. Its seed is a resource with the actions operate, review,
// approve and deny, and its roles _Approved_, which grants operate, and _Reviewer_, which grants
// review, approve and deny; a role of members, a tenant, two instances of the resource in it,
// readme and other, and two users, the requester and the reviewer, who each have the role of
// members in the tenant, the reviewer with _Reviewer_ on readme too. It creates a config of
// Permit Elements of operation_approval whose settings name the resource, which it registers with
// the ledger before it creates it, and logs both users in to the tenant. As the requester, it
// files an approval on readme; the reviewer lists it, with the keys of its resource and instance,
// and gets it, and so does the requester, who may not approve it, which matches ErrForbidden; the
// reviewer comments on it with UpdateOperationApprovalReviewer and approves it, which assigns
// _Approved_ on readme to the requester, a role assignment that the scenario registers with the
// ledger before the approval. It files two approvals on readme, which the reviewer denies and the
// requester cancels, and one on other, which the reviewer may not get and does not list, and which
// the requester cancels; All, with one approval on a page, lists the three approvals of readme with
// their statuses, and not the one on other, in the run's own tenant.
func operationApprovalLifecycle(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		k := approvalKeys{
			tenant: s.cfg.prefix.Key("sdk-oa-tenant"), config: s.cfg.prefix.Key("sdk-oa-config"),
			members:   s.cfg.prefix.Key("sdk-oa-members"),
			resource:  s.cfg.prefix.Key("sdk-oa-doc"),
			readme:    s.cfg.prefix.Key("sdk-oa-readme"),
			other:     s.cfg.prefix.Key("sdk-oa-other"),
			requester: s.cfg.prefix.Key("sdk-oa-requester"),
			reviewer:  s.cfg.prefix.Key("sdk-oa-reviewer"),
		}
		s.seed(t, world{
			resources: []seed.Resource{{
				Key: k.resource, Actions: []string{"operate", "review", "approve", "deny"},
			}},
			resourceRoles: []seed.ResourceRole{
				{Resource: k.resource, Key: approvalApprovedRole, Permissions: []string{"operate"}},
				{
					Resource: k.resource, Key: approvalReviewerRole,
					Permissions: []string{"review", "approve", "deny"},
				},
			},
			roles: []seed.Role{{Key: k.members}}, tenants: []string{k.tenant},
			users: []string{k.requester, k.reviewer},
			instances: []seed.Instance{
				{Resource: k.resource, Key: k.readme, Tenant: k.tenant},
				{Resource: k.resource, Key: k.other, Tenant: k.tenant},
			},
			assignments: []seed.RoleAssignment{
				{User: k.requester, Role: k.members, Tenant: k.tenant},
				{User: k.reviewer, Role: k.members, Tenant: k.tenant},
				{
					User: k.reviewer, Role: approvalReviewerRole, Tenant: k.tenant,
					ResourceInstance: k.resource + ":" + k.readme,
				},
			},
		})
		c := s.client(t, s.env.APIKey())
		ctx := s.ctx(t)
		s.registerElementsConfig(k.config)
		if _, err := c.ElementsConfigs.Create(ctx, models.ElementsConfigCreate{
			Key: k.config, Name: k.config, ElementsType: models.ElementsTypeOperationApproval,
			Settings: map[string]any{"resource": k.resource},
			RolesToLevels: map[models.ElementsPermissionLevel][]string{
				models.ElementsPermissionLevel1: {k.members},
			},
		}); err != nil {
			t.Fatalf("Create of the Elements config %s: %v", k.config, err)
		}
		asRequester := s.loginSession(ctx, t, c, k.requester, k.tenant, k.config)
		asReviewer := s.loginSession(ctx, t, c, k.reviewer, k.tenant, k.config)
		approved := fileAndApproveOperation(ctx, t, s, c, k, asRequester, asReviewer)
		want := decideOperations(ctx, t, c, k, asRequester, asReviewer)
		want[approved] = models.RequestStatusApproved
		got := map[string]models.RequestStatus{}
		for a, err := range c.Elements.AllOperationApprovals(ctx, asReviewer,
			&permit.OperationApprovalsListOptions{ListOptions: permit.ListOptions{PerPage: 1}}) {
			if err != nil {
				t.Fatalf("AllOperationApprovals of the tenant %s: %v", k.tenant, err)
			}
			got[a.ID] = a.Status
		}
		if !maps.Equal(got, want) {
			t.Errorf("AllOperationApprovals of the tenant %s, one on a page, listed %v, want the "+
				"approvals of %s, %v", k.tenant, got, k.readme, want)
		}
	}
}

// filing returns the body of an operation approval of k on the instance key of its resource.
func (k approvalKeys) filing(key string) models.OperationApprovalUserCreate {
	return models.OperationApprovalUserCreate{
		Details: models.OperationApprovalCreateDetails{
			Tenant: k.tenant, Resource: k.resource, ResourceInstance: key,
		},
		Reason: "SDK e2e: " + key,
	}
}

// fileAndApproveOperation files an approval on the instance readme of k as asRequester, checks
// that asReviewer lists it with the keys of its resource and instance and gets it, that
// asRequester gets it and may not approve it, and that asReviewer comments on it and approves it,
// which assigns _Approved_ on readme to the requester; and returns the ID of the approval.
func fileAndApproveOperation(ctx context.Context, t *testing.T, s *suite, c *permit.Client,
	k approvalKeys, asRequester, asReviewer permit.ElementsSession,
) string {
	t.Helper()
	filed, err := c.Elements.CreateOperationApproval(ctx, asRequester, k.filing(k.readme))
	if err != nil {
		t.Fatalf("CreateOperationApproval on %s: %v", k.readme, err)
	}
	if filed.ID == "" || filed.Status != models.RequestStatusPending ||
		filed.Details.ResourceInstance == "" || filed.Reason != "SDK e2e: "+k.readme {
		t.Fatalf("CreateOperationApproval returned %+v, want a pending approval with its "+
			"instance and its reason", filed)
	}
	page, err := c.Elements.ListOperationApprovals(ctx, asReviewer,
		&permit.OperationApprovalsListOptions{Status: models.RequestStatusPending})
	if err != nil || len(page.Data) != 1 || page.Data[0].ID != filed.ID ||
		page.Data[0].ResourceKey != k.resource || page.Data[0].ResourceInstanceKey != k.readme {
		t.Errorf("ListOperationApprovals of the pending approvals returned %+v, %v; want the "+
			"approval %s alone, with the keys of %s and %s", page, err, filed.ID, k.resource,
			k.readme)
	}
	for who, session := range map[string]permit.ElementsSession{
		"the reviewer": asReviewer, "the requester": asRequester,
	} {
		got, getErr := c.Elements.GetOperationApproval(ctx, session, filed.ID)
		if getErr != nil || got.ID != filed.ID || got.Status != models.RequestStatusPending {
			t.Errorf("GetOperationApproval of %s as %s returned %+v, %v; want it pending",
				filed.ID, who, got, getErr)
		}
	}
	_, err = c.Elements.ApproveOperationApproval(ctx, asRequester, filed.ID,
		models.OperationApprovalReview{})
	if !errors.Is(err, permit.ErrForbidden) {
		t.Errorf("ApproveOperationApproval by the requester of the requester's own approval "+
			"returned %v, want an error that matches ErrForbidden", err)
	}
	commented, err := c.Elements.UpdateOperationApprovalReviewer(ctx, asReviewer, filed.ID,
		models.OperationApprovalReview{ReviewerComment: "Looking"})
	if err != nil || commented.Status != models.RequestStatusPending ||
		commented.ReviewerComment != "Looking" {
		t.Errorf("UpdateOperationApprovalReviewer of %s returned %+v, %v; want it pending with "+
			"the comment Looking", filed.ID, commented, err)
	}
	instance := k.resource + ":" + k.readme
	granted := seed.RoleAssignment{
		User: k.requester, Role: approvalApprovedRole, Tenant: k.tenant,
		ResourceInstance: instance,
	}
	if err = seed.New(s.api, s.ledger, s.env).RegisterRoleAssignment(granted); err != nil {
		t.Fatalf("setup: %v", err)
	}
	approved, err := c.Elements.ApproveOperationApproval(ctx, asReviewer, filed.ID,
		models.OperationApprovalReview{ReviewerComment: "Go ahead"})
	if err != nil {
		t.Fatalf("ApproveOperationApproval of %s: %v", filed.ID, err)
	}
	if approved.Status != models.RequestStatusApproved || approved.ReviewerComment != "Go ahead" {
		t.Errorf("ApproveOperationApproval returned %+v, want it approved with the comment Go "+
			"ahead", approved)
	}
	assigned, err := c.RoleAssignments.List(ctx, &permit.RoleAssignmentsListOptions{
		Users: []string{k.requester}, Roles: []string{approvalApprovedRole},
		Tenants: []string{k.tenant}, ResourceInstance: instance,
	})
	if err != nil || len(assigned.Data) != 1 {
		t.Errorf("after the approval, the role assignments of %s on %s to %s are %+v, %v; want "+
			"one", approvalApprovedRole, instance, k.requester, assigned, err)
	}
	return filed.ID
}

// decideOperations files two approvals on the instance readme of k as asRequester, which
// asReviewer denies and asRequester cancels, and one on the instance other, which asReviewer may
// not get and does not list, and which asRequester cancels; it returns the statuses of the two
// approvals of readme by their IDs.
func decideOperations(ctx context.Context, t *testing.T, c *permit.Client, k approvalKeys,
	asRequester, asReviewer permit.ElementsSession,
) map[string]models.RequestStatus {
	t.Helper()
	ids := map[string]models.RequestStatus{}
	toDeny, err := c.Elements.CreateOperationApproval(ctx, asRequester, k.filing(k.readme))
	if err != nil {
		t.Fatalf("CreateOperationApproval on %s: %v", k.readme, err)
	}
	denied, err := c.Elements.DenyOperationApproval(ctx, asReviewer, toDeny.ID,
		models.OperationApprovalReview{ReviewerComment: "Not now"})
	if err != nil || denied.Status != models.RequestStatusDenied {
		t.Errorf("DenyOperationApproval of %s returned %+v, %v; want it denied", toDeny.ID,
			denied, err)
	}
	ids[toDeny.ID] = models.RequestStatusDenied
	toCancel, err := c.Elements.CreateOperationApproval(ctx, asRequester, k.filing(k.readme))
	if err != nil {
		t.Fatalf("CreateOperationApproval on %s: %v", k.readme, err)
	}
	ids[toCancel.ID] = models.RequestStatusCanceled
	onOther, err := c.Elements.CreateOperationApproval(ctx, asRequester, k.filing(k.other))
	if err != nil {
		t.Fatalf("CreateOperationApproval on %s: %v", k.other, err)
	}
	_, err = c.Elements.GetOperationApproval(ctx, asReviewer, onOther.ID)
	if !errors.Is(err, permit.ErrForbidden) {
		t.Errorf("GetOperationApproval by the reviewer of an approval on %s returned %v, want an "+
			"error that matches ErrForbidden", k.other, err)
	}
	page, err := c.Elements.ListOperationApprovals(ctx, asReviewer,
		&permit.OperationApprovalsListOptions{Status: models.RequestStatusPending})
	if err != nil || len(page.Data) != 1 || page.Data[0].ID != toCancel.ID ||
		page.TotalCount == nil || *page.TotalCount < len(page.Data) {
		t.Errorf("ListOperationApprovals of the pending approvals returned %+v, %v; want the "+
			"approval %s alone", page, err, toCancel.ID)
	}
	for _, id := range []string{toCancel.ID, onOther.ID} {
		canceled, err := c.Elements.CancelOperationApproval(ctx, asRequester, id)
		if err != nil || canceled.Status != models.RequestStatusCanceled {
			t.Errorf("CancelOperationApproval of %s returned %+v, %v; want it canceled", id,
				canceled, err)
		}
	}
	return ids
}

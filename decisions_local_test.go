package permit

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
)

// localRoute is the route of the role assignments that the PDP container holds, as
// mockpermit.Server.Handle takes it.
const localRoute = "GET /local/role_assignments"

// TestLocalRoleAssignmentsQueries checks that LocalRoleAssignments and each page of each loop over
// LocalRoleAssignmentsAll send every filter of the options, as given, and that the iterator keeps
// the options of its call: a later change to them changes no request.
func TestLocalRoleAssignmentsQueries(t *testing.T) {
	const filters = "&resource=document&resource_instance=document%3A2026-report&role=editor&" +
		"tenant=tenant-a&user=alice"
	api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
	one, none := mockpermit.Reply{Body: `[{"user":"alice"}]`}, mockpermit.Reply{Body: `[]`}
	pdp.Handle(localRoute, none, one, none, one, none)
	c := decisionClient(t, api, pdp)
	opts := &LocalRoleAssignmentsOptions{
		ListOptions: ListOptions{PerPage: 1}, User: "alice", Role: "editor", Tenant: "tenant-a",
		Resource: "document", ResourceInstance: "document:2026-report",
	}
	if _, err := c.LocalRoleAssignments(t.Context(), opts); err != nil {
		t.Fatalf("LocalRoleAssignments returned %v", err)
	}
	seq := c.LocalRoleAssignmentsAll(t.Context(), opts)
	*opts = LocalRoleAssignmentsOptions{ListOptions: ListOptions{Page: 5}, User: "bob"}
	for loop := 1; loop <= 2; loop++ {
		items, errs := collect(t, seq)
		if diff := cmp.Diff([]LocalRoleAssignment{{User: "alice"}}, items); diff != "" ||
			errs != nil {
			t.Errorf("loop %d yielded the errors %v, and role assignments that differ "+
				"(-want +got):\n%s", loop, errs, diff)
		}
	}
	first, second := "page=1&per_page=1"+filters, "page=2&per_page=1"+filters
	want := []string{"per_page=1" + filters, first, second, first, second}
	if diff := cmp.Diff(want, queries(pdp)); diff != "" {
		t.Errorf("the queries differ (-want +got):\n%s", diff)
	}
	api.AssertUntouched()
}

//go:build e2e

package e2e

import (
	"context"
	"slices"
	"testing"
	"time"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework"
)

// auditLogTimeout bounds the wait of auditLogOfACheck for the audit log of its check: the API
// ingests the decisions of a PDP within seconds, and the wait leaves room for a slow ingest.
const auditLogTimeout = 120 * time.Second

// auditLogOfACheck is the scenario of the audit logs: a check of a user of the run, which the PDP
// answers with a decision. Its subtest in_the_audit_logs polls All, filtered by the user's key,
// for the audit log of that check for at most auditLogTimeout, as a decision appears in the audit
// logs only after Permit ingests it; then it polls List with the same filter until a page holds
// that audit log, as a list right after All can still come back empty; and it waits, as await
// says, until Get returns it with the user's key and the action of the check, as the get of an
// audit log can lag behind the list and answer 404 at first.
func auditLogOfACheck(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		c := s.client(t, s.env.APIKey())
		user := permit.User{Key: s.cfg.prefix.Key("audit-user")}
		_, err := c.Check(s.ctx(t), user, "read", permit.Resource{Type: "audit-report"})
		if err != nil {
			t.Fatalf("Check of the user %s returned %v, want a decision", user.Key, err)
		}
		t.Run("in_the_audit_logs", func(t *testing.T) {
			ctx := s.ctx(t)
			filter := &permit.AuditLogsListOptions{Users: []string{user.Key}}
			var logID string
			found := framework.Poll(ctx, auditLogTimeout, s.cfg.syncInterval,
				func(ctx context.Context) (bool, error) {
					for log, err := range c.AuditLogs.All(ctx, filter) {
						if err != nil {
							return false, err
						}
						if log.UserKey == user.Key && log.Action == "read" {
							logID = log.ID
							return true, nil
						}
					}
					return false, nil
				})
			if found != nil {
				t.Fatalf("All of the audit logs of the user %s: %v", user.Key, found)
			}
			listed := framework.Poll(ctx, auditLogTimeout, s.cfg.syncInterval,
				func(ctx context.Context) (bool, error) {
					page, err := c.AuditLogs.List(ctx, filter)
					if err != nil {
						return false, err
					}
					return slices.ContainsFunc(page.Data, func(log models.AuditLogModel) bool {
						return log.ID == logID
					}), nil
				})
			if listed != nil {
				t.Errorf("List of the audit logs of the user %s: %v; want the audit log %s",
					user.Key, listed, logID)
			}
			await(t, s, "Get of the audit log "+logID, [3]string{logID, user.Key, "read"},
				func(ctx context.Context) ([3]string, error) {
					got, err := c.AuditLogs.Get(ctx, logID)
					if err != nil {
						return [3]string{}, err
					}
					return [3]string{got.ID, got.UserKey, got.Action}, nil
				})
		})
	}
}

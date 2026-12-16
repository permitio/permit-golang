package permit

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the audit logs, as mockpermit.Server.Handle takes them.
const (
	listAuditLogsRoute = "GET /v2/pdps/{proj_id}/{env_id}/audit_logs"
	getAuditLogRoute   = "GET /v2/pdps/{proj_id}/{env_id}/audit_logs/{log_id}"
)

// auditLogBody is a reply of the API to a get of an audit log, with the fields that the schema
// requires.
const auditLogBody = `{"id":"l1","timestamp":"2026-10-15T09:30:00Z","org_id":"o",` +
	`"project_id":"p","env_id":"e","raw_data":{"engine":"GENERIC",` +
	`"timestamp":"2026-10-15T09:30:00Z","decision":true}}`

// TestAuditLogRepliesAddNoCredential checks that the audit logs that List and Get return, whose
// input, context and objects hold the application's values, add nothing to the client's Set of
// credentials, not even a value under a credential name such as token or password, so that a
// later error of the client that holds such a value shows it as it is.
func TestAuditLogRepliesAddNoCredential(t *testing.T) {
	const (
		listed = "opaque-listed-value"
		got    = "opaque-detailed-value"
	)
	api := mockpermit.NewAPI(t)
	api.Handle(listAuditLogsRoute, mockpermit.Reply{Body: `{"data":[{"id":"l1",` +
		`"timestamp":"2026-10-15T09:30:00Z","org_id":"o","project_id":"p","env_id":"e",` +
		`"context":{"token":"` + listed + `"}}],"total_count":1,"pagination_count":1}`})
	detailed := strings.Replace(auditLogBody, `"org_id"`,
		`"input":{"user":{"attributes":{"password":"`+got+`"}}},"org_id"`, 1)
	missing := `{"message":"no audit log of ` + listed + ` or ` + got + `"}`
	api.Handle(getAuditLogRoute, mockpermit.Reply{Body: detailed},
		mockpermit.Reply{Status: http.StatusNotFound, Body: missing})
	c := resourceClient(t, api)
	if _, err := c.AuditLogs.List(t.Context(), nil); err != nil {
		t.Fatalf("List returned %v", err)
	}
	if _, err := c.AuditLogs.Get(t.Context(), "l1"); err != nil {
		t.Fatalf("Get returned %v", err)
	}
	for _, value := range []string{listed, got} {
		if c.secrets.Contains(value) {
			t.Errorf("an audit log added %s, a value of the application, to the client's Set",
				value)
		}
	}
	_, err := c.AuditLogs.Get(t.Context(), "l2")
	if e := mustError(t, err); !strings.Contains(e.Detail, listed) ||
		!strings.Contains(e.Detail, got) {
		t.Errorf("the error of a later call has the detail %q, want both values as they are",
			e.Detail)
	}
}

// TestAuditLogNullFields checks what List and Get return for each optional field of an audit log
// for which the reply holds null, as the API sends a field that has no value: a string or a time
// is empty; a decision, an object of the user, the action, the resource or the tenant, and the
// attributes and the roles of an object are nil; the objects of a detailed audit log are the zero
// AuditLogObjectsModel; and a field of JSON holds the JSON null, not nil. A field of JSON that
// the reply leaves out is nil.
func TestAuditLogNullFields(t *testing.T) {
	const (
		required = `"id":"l1","timestamp":"2026-10-15T09:30:00Z","org_id":"o","project_id":"p",` +
			`"env_id":"e"`
		nulls = `,"created_at":null,"query":null,"user_key":null,"user_email":null,` +
			`"user_name":null,"resource_type":null,"tenant":null,"action":null,` +
			`"decision":null,"reason":null,"pdp_config_id":null,"input":null,"result":null,` +
			`"context":null`
		rawData = `{"engine":"GENERIC","timestamp":"2026-10-15T09:30:00Z","decision":true}`
		created = `"created_at":"2026-10-01T08:00:00Z","updated_at":"2026-10-01T08:00:00Z"`
		objects = `,"objects":{"id":null,"created_at":null,"organization_object":null,` +
			`"project_object":null,"environment_object":null,"pdp_config_object":null,` +
			`"user_object":{"id":"u1","key":"alice",` + created + `,"email":null,` +
			`"first_name":null,"last_name":null,"attributes":null,"assigned_roles":null},` +
			`"action_object":null,"resource_type_object":{"id":"r1","key":"document",` +
			created + `,"name":null,"attributes":null},"tenant_object":{"id":"t1",` +
			`"key":"default",` + created + `,"name":null,"attributes":null}}`
	)
	jsonNull := json.RawMessage("null")
	timestamp := models.Time{Time: time.Date(2026, 10, 15, 9, 30, 0, 0, time.UTC)}
	createdAt := models.Time{Time: time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)}
	listed := models.AuditLogModel{
		ID: "l1", Timestamp: timestamp, OrganizationID: "o", ProjectID: "p", EnvironmentID: "e",
	}
	nullListed := listed
	nullListed.Input, nullListed.Result, nullListed.Context, nullListed.RawData = jsonNull,
		jsonNull, jsonNull, jsonNull
	detailed := models.DetailedAuditLogModel{
		ID: "l1", Timestamp: timestamp, OrganizationID: "o", ProjectID: "p", EnvironmentID: "e",
		Input: jsonNull, Result: jsonNull, Context: jsonNull, RawData: json.RawMessage(rawData),
	}
	nullObjects := detailed
	nullObjects.Objects = models.AuditLogObjectsModel{
		OrganizationObject: jsonNull, ProjectObject: jsonNull, EnvironmentObject: jsonNull,
		PDPConfigObject: jsonNull,
		UserObject: &models.UserObj{
			ID: "u1", Key: "alice", CreatedAt: createdAt, UpdatedAt: createdAt,
		},
		ResourceTypeObject: &models.ResourceTypeObj{
			ID: "r1", Key: "document", CreatedAt: createdAt, UpdatedAt: createdAt,
		},
		TenantObject: &models.TenantObj{
			ID: "t1", Key: "default", CreatedAt: createdAt, UpdatedAt: createdAt,
		},
	}
	list := func(c *Client) (any, error) {
		page, err := c.AuditLogs.List(t.Context(), nil)
		if err != nil {
			return nil, err
		}
		return page.Data, nil
	}
	get := func(c *Client) (any, error) {
		return c.AuditLogs.Get(t.Context(), "l1")
	}
	for _, tc := range []struct {
		name  string
		route string
		body  string
		call  func(c *Client) (any, error)
		want  any
	}{
		{
			name: "a listed audit log with null in each optional field", route: listAuditLogsRoute,
			body: `{"data":[{` + required + nulls + `,"raw_data":null}]}`, call: list,
			want: []models.AuditLogModel{nullListed},
		},
		{
			name: "a listed audit log without its optional fields", route: listAuditLogsRoute,
			body: `{"data":[{` + required + `}]}`, call: list,
			want: []models.AuditLogModel{listed},
		},
		{
			name: "a detailed audit log with null objects", route: getAuditLogRoute,
			body: `{` + required + nulls + `,"raw_data":` + rawData + `,"objects":null}`,
			call: get, want: &detailed,
		},
		{
			name: "a detailed audit log with null in the objects", route: getAuditLogRoute,
			body: `{` + required + nulls + `,"raw_data":` + rawData + objects + `}`,
			call: get, want: &nullObjects,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(tc.route, mockpermit.Reply{Body: tc.body})
			got, err := tc.call(resourceClient(t, api))
			if err != nil {
				t.Fatalf("the call returned %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("the call returned an audit log that differs (-want +got):\n%s", diff)
			}
		})
	}
}

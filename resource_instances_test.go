package permit

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/transport"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the resource instances on the API, as mockpermit.Server.Handle takes them.
const (
	createInstanceRoute = "POST /v2/facts/{proj_id}/{env_id}/resource_instances"
	getInstanceRoute    = "GET /v2/facts/{proj_id}/{env_id}/resource_instances/{instance_id}"
	updateInstanceRoute = "PATCH /v2/facts/{proj_id}/{env_id}/resource_instances/{instance_id}"
	deleteInstanceRoute = "DELETE /v2/facts/{proj_id}/{env_id}/resource_instances/{instance_id}"
)

// instanceBody is the body of a reply of the API that holds the instance document:doc-1.
const instanceBody = `{"key":"doc-1","tenant":"tenant-a","resource":"document",` +
	`"id":"00000000-0000-4000-8000-000000000401",` +
	`"organization_id":"00000000-0000-4000-8000-000000000001",` +
	`"project_id":"00000000-0000-4000-8000-000000000002",` +
	`"environment_id":"00000000-0000-4000-8000-000000000003",` +
	`"created_at":"2026-10-14T09:30:00Z","updated_at":"2026-10-14T09:30:00Z",` +
	`"resource_id":"00000000-0000-4000-8000-000000000021",` +
	`"tenant_id":"00000000-0000-4000-8000-000000000037","attributes":{}}`

// TestInstancesThatAreNotSent checks the calls of the resource instances that name another object
// than the caller means: Get of the instance detailed, whose path is the route of the detailed
// list, and Create without a tenant. Each returns an error that matches ErrInvalidConfig and
// names the rule, and sends no request, not even the lookup of the scope, through the API and
// through the PDP container, also through a copy of WaitForSync; and after Close, ErrClosed
// instead.
func TestInstancesThatAreNotSent(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(ctx context.Context, s *ResourceInstancesService) error
		want string
	}{
		{
			name: "Get of detailed",
			call: func(ctx context.Context, s *ResourceInstancesService) error {
				_, err := s.Get(ctx, detailedInstanceID)
				return err
			},
			want: "permit: invalid configuration: get_resource_instance: {instance_id} of " +
				"/v2/facts/{proj_id}/{env_id}/resource_instances/{instance_id}: " +
				validate.PathInstanceIDDetailed.Message,
		},
		{
			name: "Create without a tenant",
			call: func(ctx context.Context, s *ResourceInstancesService) error {
				_, err := s.Create(ctx, models.ResourceInstanceCreate{
					Key: "doc-1", Resource: "document",
				})
				return err
			},
			want: "permit: invalid configuration: create_resource_instance: " +
				"ResourceInstanceCreate: " + validate.ResourceInstanceTenantEmpty.Message,
		},
	} {
		for _, opts := range [][]Option{nil, {WithFactsViaPDP()}} {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			c := decisionClient(t, api, pdp, opts...)
			services := []*ResourceInstancesService{
				c.ResourceInstances, c.ResourceInstances.WaitForSync(time.Second),
			}
			for _, s := range services {
				if err := tc.call(t.Context(), s); !errors.Is(err, ErrInvalidConfig) ||
					err.Error() != tc.want {
					t.Errorf("%s with %d options returned %v, want %q", tc.name, len(opts), err,
						tc.want)
				}
			}
			if err := c.Close(); err != nil {
				t.Fatal(err)
			}
			for _, s := range services {
				if err := tc.call(t.Context(), s); !errors.Is(err, ErrClosed) {
					t.Errorf("%s with %d options after Close returned %v, want ErrClosed",
						tc.name, len(opts), err)
				}
			}
			api.AssertUntouched()
			pdp.AssertUntouched()
		}
	}
}

// TestUpdateAndDeleteDetailed checks that Update and Delete of the instance detailed send it as
// any other instance: no other route has their path.
func TestUpdateAndDeleteDetailed(t *testing.T) {
	api := mockpermit.NewAPI(t)
	api.Handle(updateInstanceRoute, mockpermit.Reply{Body: instanceBody})
	api.Handle(deleteInstanceRoute, mockpermit.Reply{Status: http.StatusNoContent})
	s := resourceClient(t, api).ResourceInstances
	_, err := s.Update(t.Context(), detailedInstanceID, models.ResourceInstanceUpdate{})
	if err != nil {
		t.Errorf("Update(detailed) returned %v", err)
	}
	if err := s.Delete(t.Context(), detailedInstanceID); err != nil {
		t.Errorf("Delete(detailed) returned %v", err)
	}
}

// TestResourceInstanceBodies checks the bodies of Create and Update byte for byte against the
// golden files in testdata/golden: an instance without attributes, which leaves them out; one
// with attributes of each kind of JSON value and text that an encoder may escape; one with the
// empty attributes {}; the zero update, which sends {} and changes nothing; an update that sends
// null for the attributes; and one that sets them to {}, which removes every attribute.
func TestResourceInstanceBodies(t *testing.T) {
	create := func(instance models.ResourceInstanceCreate) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.ResourceInstances.Create(t.Context(), instance)
			return err
		}
	}
	update := func(change models.ResourceInstanceUpdate) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.ResourceInstances.Update(t.Context(), "document:doc-1", change)
			return err
		}
	}
	doc1 := models.ResourceInstanceCreate{Key: "doc-1", Tenant: "tenant-a", Resource: "document"}
	every := doc1
	every.Tenant = "tenant <a> & b"
	every.Attributes = models.Attributes{
		"n": fixtures.TwoPow53Plus1, "list": []any{"a", 1}, "nested": map[string]any{},
		"text": "a" + fixtures.LineSeparator + "b",
	}
	empty := doc1
	empty.Attributes = models.Attributes{}
	checkBodies(t, `{}`, []bodyCase{
		{"create_resource_instance.required.golden", createInstanceRoute, create(doc1)},
		{"create_resource_instance.every-field.golden", createInstanceRoute, create(every)},
		{"create_resource_instance.empty.golden", createInstanceRoute, create(empty)},
		{
			"update_resource_instance.unset.golden", updateInstanceRoute,
			update(models.ResourceInstanceUpdate{}),
		},
		{
			"update_resource_instance.null.golden", updateInstanceRoute,
			update(models.ResourceInstanceUpdate{Attributes: models.Null[models.Attributes]()}),
		},
		{
			"update_resource_instance.empty.golden", updateInstanceRoute,
			update(models.ResourceInstanceUpdate{
				Attributes: models.Some(models.Attributes{}),
			}),
		},
	})
}

// FuzzResourceInstanceDetailedRead checks the reader of a reply that holds an instance with its
// relationship tuples on any body: it returns an instance or an *Error that names
// models.ResourceInstanceDetailedRead, never both and never a panic, and an instance that it
// returns encodes to a body that it reads back as the same instance. go test runs the seeds.
func FuzzResourceInstanceDetailedRead(f *testing.F) {
	for _, body := range []string{
		instanceBody, ``, `null`, `[]`, `{}`, `{"key":1}`, `{} {}`,
		`{"relationships":null,"attributes":null}`, `{"relationships":[]}`,
		`{"relationships":[{"subject":"a:b","relation":"r","object":"c:d"}]}`,
		`{"relationships":[{"subject":1}]}`, `{"created_at":"not a time"}`,
	} {
		f.Add([]byte(body))
	}
	op := defaultOp(f, opListResourceInstancesDetailed)
	f.Fuzz(func(t *testing.T, body []byte) {
		reply := transport.Reply{Status: 200, Body: body}
		instance, err := decodeObject[models.ResourceInstanceDetailedRead](op, reply)
		if (instance == nil) == (err == nil) {
			t.Fatalf("the reply %q returned the instance %+v and the error %v, want one of them",
				body, instance, err)
		}
		if err != nil {
			if !strings.HasSuffix(err.Error(),
				"the reply is not a valid models.ResourceInstanceDetailedRead") {
				t.Fatalf("the reply %q returned %v, want the error that names the model", body,
					err)
			}
			return
		}
		encoded, err := wire.Encode(instance)
		if err != nil {
			t.Fatalf("the instance of the reply %q does not encode: %v", body, err)
		}
		again, err := decodeObject[models.ResourceInstanceDetailedRead](op,
			transport.Reply{Status: 200, Body: encoded})
		if err != nil {
			t.Fatalf("the instance of the reply %q encodes as %s, which does not decode: %v",
				body, encoded, err)
		}
		if diff := cmp.Diff(instance, again); diff != "" {
			t.Fatalf("the instance of the reply %q encodes as %s, which decodes to another "+
				"instance (-first +second):\n%s", body, encoded, diff)
		}
	})
}

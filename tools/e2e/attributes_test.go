//go:build e2e

package e2e

import (
	"context"
	"iter"
	"maps"
	"slices"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
)

// attributeCalls are the calls of the attributes of one resource, or of the users, whose requests
// and replies have the same types.
type attributeCalls struct {
	create func(context.Context, models.ResourceAttributeCreate) (
		*models.ResourceAttributeRead, error)
	get  func(context.Context, string) (*models.ResourceAttributeRead, error)
	list func(context.Context, *permit.ListOptions) (
		*permit.Page[models.ResourceAttributeRead], error)
	all    func(context.Context, *permit.ListOptions) iter.Seq2[models.ResourceAttributeRead, error]
	update func(context.Context, string, models.ResourceAttributeUpdate) (
		*models.ResourceAttributeRead, error)
	remove func(context.Context, string) error
}

// resourceAttributeLifecycle checks the calls of the attributes of a resource with the
// environment-level API key of the scratch environment, whose scope the client looks up, on a
// resource of its own, whose key starts with the run's prefix, with one attribute of each type
// that the SDK knows, as attributeLifecycle says.
func resourceAttributeLifecycle(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		c := s.client(t, s.env.APIKey())
		resource := s.cfg.prefix.Key("sdk-attributes")
		s.createResource(s.ctx(t), t, c, resource, "read")
		types := map[string]models.AttributeType{
			"address":  models.AttributeTypeObject,
			"archived": models.AttributeTypeBool,
			"contacts": models.AttributeTypeObjectArray,
			"due":      models.AttributeTypeTime,
			"owner":    models.AttributeTypeString,
			"pages":    models.AttributeTypeNumber,
			"settings": models.AttributeTypeJSON,
			"tags":     models.AttributeTypeArray,
		}
		for key := range types {
			s.register("schema", "resources", resource, "attributes", key)
		}
		attributeLifecycle(t, s, types, attributeCalls{
			create: func(ctx context.Context, create models.ResourceAttributeCreate) (
				*models.ResourceAttributeRead, error,
			) {
				return c.ResourceAttributes.Create(ctx, resource, create)
			},
			get: func(ctx context.Context, key string) (*models.ResourceAttributeRead, error) {
				return c.ResourceAttributes.Get(ctx, resource, key)
			},
			list: func(ctx context.Context, opts *permit.ListOptions) (
				*permit.Page[models.ResourceAttributeRead], error,
			) {
				return c.ResourceAttributes.List(ctx, resource, opts)
			},
			all: func(ctx context.Context, opts *permit.ListOptions,
			) iter.Seq2[models.ResourceAttributeRead, error] {
				return c.ResourceAttributes.All(ctx, resource, opts)
			},
			update: func(ctx context.Context, key string, update models.ResourceAttributeUpdate) (
				*models.ResourceAttributeRead, error,
			) {
				return c.ResourceAttributes.Update(ctx, resource, key, update)
			},
			remove: func(ctx context.Context, key string) error {
				return c.ResourceAttributes.Delete(ctx, resource, key)
			},
		})
	}
}

// userAttributeLifecycle checks the calls of the attributes of the users with the
// environment-level API key of the scratch environment, whose scope the client looks up, with
// attributes whose keys start with the run's prefix, as the users of the environment have other
// attributes, such as those that are built in: one of each type that v1 could not read, as
// attributeLifecycle says.
func userAttributeLifecycle(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		c := s.client(t, s.env.APIKey())
		types := map[string]models.AttributeType{
			s.cfg.prefix.Key("sdk-user-address"):  models.AttributeTypeObject,
			s.cfg.prefix.Key("sdk-user-contacts"): models.AttributeTypeObjectArray,
		}
		for key := range types {
			s.register("schema", "users", "attributes", key)
		}
		attributeLifecycle(t, s, types, attributeCalls{
			create: c.UserAttributes.Create, get: c.UserAttributes.Get,
			list: c.UserAttributes.List, all: c.UserAttributes.All,
			update: c.UserAttributes.Update, remove: c.UserAttributes.Delete,
		})
	}
}

// attributeLifecycle checks calls with an attribute of each key and type of types, at least two,
// which the caller registered with the ledger. It creates them, lists a first page that holds one
// attribute less than types, so that All, with pages of that size, reads a second page, and holds
// each of types once with its type, whatever other attributes it lists. It gets the first by its
// key and by its ID, changes its description in the subtest update, which keeps its type, and
// deletes it, as deleteTwice says.
func attributeLifecycle(t *testing.T, s *suite, types map[string]models.AttributeType,
	calls attributeCalls,
) {
	t.Helper()
	ctx := s.ctx(t)
	keys := slices.Sorted(maps.Keys(types))
	first := keys[0]
	ids := map[string]string{}
	for _, key := range keys {
		created, err := calls.create(ctx, models.ResourceAttributeCreate{
			Key: key, Type: types[key], Description: "An attribute of the Go SDK's tests",
		})
		if err != nil {
			t.Fatalf("Create of the attribute %s: %v", key, err)
		}
		if created.Key != key || created.Type != types[key] || created.ID == "" ||
			created.EnvironmentID != s.env.ID {
			t.Fatalf("Create returned the attribute %q (ID %q) of the type %q in the environment "+
				"%q, want %s of the type %s in %s", created.Key, created.ID, created.Type,
				created.EnvironmentID, key, types[key], s.env)
		}
		ids[key] = created.ID
	}
	opts := &permit.ListOptions{PerPage: len(keys) - 1}
	page, err := calls.list(ctx, opts)
	if err != nil || len(page.Data) != opts.PerPage {
		t.Fatalf("List of a page of %d attributes returned %+v, %v", opts.PerPage, page, err)
	}
	all, err := allOf(calls.all(ctx, opts))
	if err != nil {
		t.Fatalf("All of the attributes: %v", err)
	}
	for _, a := range slices.Concat(page.Data, all) {
		if want, ours := types[a.Key]; ours && (a.Type != want || !a.Type.Known()) {
			t.Errorf("List or All listed the attribute %s of the type %q (known: %t), want %s",
				a.Key, a.Type, a.Type.Known(), want)
		}
	}
	listed := sortedKeys(all, func(a models.ResourceAttributeRead) string { return a.Key })
	listed = slices.DeleteFunc(listed, func(key string) bool { return types[key] == "" })
	if !slices.Equal(listed, keys) {
		t.Errorf("All listed the attributes %q of the test, want each of %q once", listed, keys)
	}
	for _, ref := range []string{first, ids[first]} {
		got, err := calls.get(ctx, ref)
		if err != nil {
			t.Fatalf("Get of the attribute %s: %v", ref, err)
		}
		if got.ID != ids[first] || got.Key != first || got.Type != types[first] {
			t.Errorf("Get of %s returned the attribute %s (ID %s) of the type %s, want %s (ID %s) "+
				"of the type %s", ref, got.Key, got.ID, got.Type, first, ids[first], types[first])
		}
	}
	t.Run("update", func(t *testing.T) {
		updated, err := calls.update(ctx, first,
			models.ResourceAttributeUpdate{Description: models.Some("Updated")})
		if err != nil {
			t.Fatalf("Update of the attribute %s: %v", first, err)
		}
		if updated.Description != "Updated" || updated.Type != types[first] {
			t.Errorf("Update returned the description %q and the type %q, want Updated and %s",
				updated.Description, updated.Type, types[first])
		}
	})
	s.deleteTwice(ctx, t, "the attribute "+first,
		func(ctx context.Context) error { return calls.remove(ctx, first) },
		func(ctx context.Context) error {
			_, err := calls.get(ctx, ids[first])
			return err
		})
}

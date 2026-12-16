//go:build e2e

package e2e

import (
	"context"
	"errors"
	"iter"
	"net/url"
	"slices"
	"strings"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework"
)

// register registers the teardown of an object of the scratch environment with the suite's
// ledger, before the request that creates it: a delete of the object, and the check that a get of
// it answers 404. The object is at path under the environment's routes of api, schema or facts,
// such as "resources" and the key of a resource, or "resource_instances" and <resource>:<key>.
func (s *suite) register(api string, path ...string) {
	segments := []string{"", "v2", api, url.PathEscape(s.env.ProjectID), url.PathEscape(s.env.ID)}
	for _, segment := range path {
		segments = append(segments, url.PathEscape(segment))
	}
	self := strings.Join(segments, "/")
	s.ledger.Register(strings.Join(path, " "), s.api.Remover(self),
		s.api.Absence(self, framework.AbsenceTimeout))
}

// createResource registers the resource key with the ledger and creates it with c, with actions,
// for a scenario of what the resource holds. It fails t at its setup when the create fails.
func (s *suite) createResource(ctx context.Context, t *testing.T, c *permit.Client, key string,
	actions ...string,
) *models.ResourceRead {
	t.Helper()
	s.register("schema", "resources", key)
	create := models.ResourceCreate{
		Key: key, Name: key, Actions: map[string]models.ActionBlockEditable{},
	}
	for _, action := range actions {
		create.Actions[action] = models.ActionBlockEditable{}
	}
	resource, err := c.Resources.Create(ctx, create)
	if err != nil {
		t.Fatalf("setup: Create of the resource %s: %v", key, err)
	}
	return resource
}

// deleteTwice deletes what, an object of a scenario, with remove, waits until get, a get of it,
// returns an error that matches ErrNotFound, and deletes it again, which returns nil, as the
// object is gone.
func (s *suite) deleteTwice(ctx context.Context, t *testing.T, what string,
	remove, get func(context.Context) error,
) {
	t.Helper()
	if err := remove(ctx); err != nil {
		t.Fatalf("Delete of %s: %v", what, err)
	}
	gone := framework.Poll(ctx, framework.AbsenceTimeout, s.cfg.syncInterval,
		func(ctx context.Context) (bool, error) {
			err := get(ctx)
			if errors.Is(err, permit.ErrNotFound) {
				return true, nil
			}
			return false, err
		})
	if gone != nil {
		t.Fatalf("Get of %s after its delete: %v", what, gone)
	}
	if err := remove(ctx); err != nil {
		t.Errorf("Delete of %s that is gone returned %v, want nil", what, err)
	}
}

// allOf returns the items that seq yields, or its first error.
func allOf[T any](seq iter.Seq2[T, error]) ([]T, error) {
	var items []T
	for item, err := range seq {
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

// sortedKeys returns what key gives of each of items, sorted, as a list of the API has an order
// of its own.
func sortedKeys[T any](items []T, key func(T) string) []string {
	keys := make([]string, len(items))
	for i, item := range items {
		keys[i] = key(item)
	}
	slices.Sort(keys)
	return keys
}

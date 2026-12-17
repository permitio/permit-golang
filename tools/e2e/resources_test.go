//go:build e2e

package e2e

import (
	"context"
	"maps"
	"slices"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
)

// resourceLifecycle checks the calls of the resources with the environment-level API key of the
// scratch environment, whose scope the client looks up, on a resource of its own, whose key starts
// with the run's prefix, so that no run uses it again, and which it registers with the ledger
// before it creates it. It creates the resource with two actions and an attribute, gets it by its
// key and by its ID, finds it in the page that a search for its key lists and with All, replaces
// its definition with another set of actions, changes its name and description, and deletes it, as
// deleteTwice says.
func resourceLifecycle(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		key := s.cfg.prefix.Key("sdk-resource")
		s.register("schema", "resources", key)
		c := s.client(t, s.env.APIKey())
		ctx := s.ctx(t)
		created, err := c.Resources.Create(ctx, models.ResourceCreate{
			Key: key, Name: key, Description: "A resource of the Go SDK's tests",
			Actions: map[string]models.ActionBlockEditable{"read": {}, "write": {Name: "Write"}},
			Attributes: map[string]models.AttributeBlockEditable{
				"owner": {Type: models.AttributeTypeString},
			},
		})
		if err != nil {
			t.Fatalf("Create of the resource %s: %v", key, err)
		}
		if created.Key != key || created.ID == "" || created.EnvironmentID != s.env.ID ||
			created.ProjectID != s.env.ProjectID {
			t.Fatalf("Create returned the resource %q (ID %q) of the project %q and the "+
				"environment %q, want %s in %s", created.Key, created.ID, created.ProjectID,
				created.EnvironmentID, key, s.env)
		}
		checkActions(t, "Create", created, "read", "write")
		for _, ref := range []string{key, created.ID} {
			got, getErr := c.Resources.Get(ctx, ref)
			if getErr != nil {
				t.Fatalf("Get of the resource %s: %v", ref, getErr)
			}
			if got.ID != created.ID || got.Key != key {
				t.Errorf("Get of %s returned the resource %s (ID %s), want %s (ID %s)", ref,
					got.Key, got.ID, key, created.ID)
			}
		}
		isCreated := func(r models.ResourceRead) bool { return r.ID == created.ID }
		page, err := c.Resources.List(ctx, &permit.ResourcesListOptions{Search: key})
		if err != nil || !slices.ContainsFunc(page.Data, isCreated) {
			t.Errorf("List with the search %s returned %+v, %v; want a page with the resource",
				key, page, err)
		}
		all, err := allOf(c.Resources.All(ctx, nil))
		if err != nil || !slices.ContainsFunc(all, isCreated) {
			t.Errorf("All listed %d resources, %v; want the resource %s among them", len(all), err,
				created.ID)
		}
		replaced, err := c.Resources.Replace(ctx, key, models.ResourceReplace{
			Name: key, Actions: map[string]models.ActionBlockEditable{"read": {}, "archive": {}},
		})
		if err != nil {
			t.Fatalf("Replace of the resource %s: %v", key, err)
		}
		checkActions(t, "Replace", replaced, "archive", "read")
		updated, err := c.Resources.Update(ctx, key, models.ResourceUpdate{
			Name: key + "-renamed", Description: models.Some("Updated"),
		})
		if err != nil {
			t.Fatalf("Update of the resource %s: %v", key, err)
		}
		if updated.Name != key+"-renamed" || updated.Description != "Updated" {
			t.Errorf("Update returned the name %q and the description %q, want %s-renamed and "+
				"Updated", updated.Name, updated.Description, key)
		}
		s.deleteTwice(ctx, t, "the resource "+key,
			func(ctx context.Context) error { return c.Resources.Delete(ctx, key) },
			func(ctx context.Context) error {
				_, err := c.Resources.Get(ctx, created.ID)
				return err
			})
	}
}

// checkActions checks that got, the resource that call returned, has the actions whose keys are
// want, in order, and no other.
func checkActions(t *testing.T, call string, got *models.ResourceRead, want ...string) {
	t.Helper()
	if keys := slices.Sorted(maps.Keys(got.Actions)); !slices.Equal(keys, want) {
		t.Errorf("%s returned the resource %s with the actions %q, want %q", call, got.Key, keys,
			want)
	}
}

// resourceActionLifecycle checks the calls of the actions of a resource with the
// environment-level API key of the scratch environment, whose scope the client looks up, on a
// resource of its own, whose key starts with the run's prefix, which it creates with the action
// read. It creates two actions, each registered with the ledger before, with the attribute risk,
// high for approve and low for comment, gets approve by its key and by its ID, and lists the
// actions whose risk is high with List and those whose risk is low with All: each filter keeps its
// one action, and leaves out the other and read, which has no attributes. It changes the name and
// the description of comment, which keeps its attributes, and deletes approve, as deleteTwice
// says.
func resourceActionLifecycle(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		resourceKey := s.cfg.prefix.Key("sdk-actions")
		c := s.client(t, s.env.APIKey())
		ctx := s.ctx(t)
		s.createResource(ctx, t, c, resourceKey, "read")
		risks := map[string]string{"approve": "high", "comment": "low"}
		ids := map[string]string{}
		for _, key := range []string{"approve", "comment"} {
			s.register("schema", "resources", resourceKey, "actions", key)
			action, err := c.ResourceActions.Create(ctx, resourceKey, models.ResourceActionCreate{
				Key: key, Name: key, Description: "An action of the Go SDK's tests",
				Attributes: models.Attributes{"risk": risks[key]},
			})
			if err != nil {
				t.Fatalf("Create of the action %s of %s: %v", key, resourceKey, err)
			}
			if action.Key != key || action.ID == "" || action.Attributes["risk"] != risks[key] ||
				action.EnvironmentID != s.env.ID {
				t.Fatalf("Create returned the action %q (ID %q) of the environment %q with the "+
					"attributes %v, want %s in %s with the risk %s", action.Key, action.ID,
					action.EnvironmentID, action.Attributes, key, s.env, risks[key])
			}
			ids[key] = action.ID
		}
		for _, ref := range []string{"approve", ids["approve"]} {
			got, err := c.ResourceActions.Get(ctx, resourceKey, ref)
			if err != nil {
				t.Fatalf("Get of the action %s of %s: %v", ref, resourceKey, err)
			}
			if got.ID != ids["approve"] || got.Key != "approve" {
				t.Errorf("Get of %s returned the action %s (ID %s), want approve (ID %s)", ref,
					got.Key, got.ID, ids["approve"])
			}
		}
		withRisk := func(risk string) *permit.ResourceActionsListOptions {
			return &permit.ResourceActionsListOptions{
				Attributes: []permit.AttributeFilter{permit.AttributeEquals("risk", risk)},
			}
		}
		actionKey := func(a models.ResourceActionRead) string { return a.Key }
		high, err := c.ResourceActions.List(ctx, resourceKey, withRisk("high"))
		if err != nil {
			t.Fatalf("List of the actions of %s whose risk is high: %v", resourceKey, err)
		}
		if keys := sortedKeys(high.Data, actionKey); !slices.Equal(keys, []string{"approve"}) {
			t.Errorf("List of the actions whose risk is high returned %q, want approve", keys)
		}
		low, err := allOf(c.ResourceActions.All(ctx, resourceKey, withRisk("low")))
		if keys := sortedKeys(low, actionKey); err != nil ||
			!slices.Equal(keys, []string{"comment"}) {
			t.Errorf("All of the actions whose risk is low listed %q, %v; want comment", keys, err)
		}
		change := models.ResourceActionUpdate{
			Name: "Comment renamed", Description: models.Some("Updated"),
		}
		updated, err := c.ResourceActions.Update(ctx, resourceKey, "comment", change)
		if err != nil {
			t.Fatalf("Update of the action comment of %s: %v", resourceKey, err)
		}
		if updated.Name != "Comment renamed" || updated.Description != "Updated" ||
			updated.Attributes["risk"] != "low" {
			t.Errorf("Update returned the name %q, the description %q and the attributes %v, "+
				"want Comment renamed, Updated and the risk low", updated.Name,
				updated.Description, updated.Attributes)
		}
		s.deleteTwice(ctx, t, "the action approve of "+resourceKey,
			func(ctx context.Context) error {
				return c.ResourceActions.Delete(ctx, resourceKey, "approve")
			},
			func(ctx context.Context) error {
				_, err := c.ResourceActions.Get(ctx, resourceKey, ids["approve"])
				return err
			})
	}
}

// resourceActionGroupLifecycle checks the calls of the action groups with the environment-level
// API key of the scratch environment, on a resource of its own, whose key starts with the run's
// prefix, and on its action group editing, each of which it registers with the ledger before it
// creates it. The resource has the actions read and write; the API refuses a group whose key is
// the key of an action of its resource with 409, as the actions and the action groups of a
// resource share the keys of the permissions of its roles. The scenario creates the group with
// read and write, gets it by its key and by its ID, finds it in the page that List returns and
// with All, changes its name and its actions, and deletes it, as deleteTwice says. Then it checks
// that the resource still has its two actions.
func resourceActionGroupLifecycle(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		const group = "editing"
		key := s.cfg.prefix.Key("sdk-action-groups")
		c := s.client(t, s.env.APIKey())
		ctx := s.ctx(t)
		resource := s.createResource(ctx, t, c, key, "read", "write")
		s.register("schema", "resources", key, "action_groups", group)
		created, err := c.ResourceActionGroups.Create(ctx, key, models.ResourceActionGroupCreate{
			Key: group, Name: "Editing", Description: "An action group of the Go SDK's tests",
			Attributes: models.Attributes{"run": key}, Actions: []string{"read", "write"},
		})
		if err != nil {
			t.Fatalf("Create of the action group %s of %s: %v", group, key, err)
		}
		if created.Key != group || created.ID == "" || created.EnvironmentID != s.env.ID ||
			created.Attributes["run"] != key {
			t.Fatalf("Create returned the action group %q (ID %q) of the environment %q with the "+
				"attributes %v, want %s in %s with the attribute run", created.Key, created.ID,
				created.EnvironmentID, created.Attributes, group, s.env.ID)
		}
		checkGroupActions(t, "Create", created, "read", "write")
		for _, ref := range [][2]string{{key, group}, {resource.ID, created.ID}} {
			got, getErr := c.ResourceActionGroups.Get(ctx, ref[0], ref[1])
			if getErr != nil {
				t.Fatalf("Get of the action group %s of %s: %v", ref[1], ref[0], getErr)
			}
			if got.ID != created.ID || got.Key != group {
				t.Errorf("Get of %s of %s returned the action group %s (ID %s), want %s (ID %s)",
					ref[1], ref[0], got.Key, got.ID, group, created.ID)
			}
		}
		isCreated := func(g models.ResourceActionGroupRead) bool { return g.ID == created.ID }
		page, err := c.ResourceActionGroups.List(ctx, key, nil)
		if err != nil || !slices.ContainsFunc(page.Data, isCreated) {
			t.Errorf("List of the action groups of %s returned %+v, %v; want a page with %s", key,
				page, err, group)
		}
		all, err := allOf(c.ResourceActionGroups.All(ctx, key, nil))
		if err != nil || !slices.ContainsFunc(all, isCreated) {
			t.Errorf("All of the action groups of %s yielded %+v, %v; want %s among them", key, all,
				err, created.ID)
		}
		updated, err := c.ResourceActionGroups.Update(ctx, key, group,
			models.ResourceActionGroupUpdate{
				Name: "Renamed editing", Actions: []string{"read"},
			})
		if err != nil {
			t.Fatalf("Update of the action group %s of %s: %v", group, key, err)
		}
		if updated.Name != "Renamed editing" {
			t.Errorf("Update returned the name %q, want Renamed editing", updated.Name)
		}
		checkGroupActions(t, "Update", updated, "read")
		s.deleteTwice(ctx, t, "the action group "+group+" of "+key,
			func(ctx context.Context) error {
				return c.ResourceActionGroups.Delete(ctx, key, group)
			},
			func(ctx context.Context) error {
				_, getErr := c.ResourceActionGroups.Get(ctx, key, created.ID)
				return getErr
			})
		after, err := c.Resources.Get(ctx, key)
		if err != nil {
			t.Fatalf("Get of the resource %s after the delete of its action group: %v", key, err)
		}
		checkActions(t, "Get after the delete of the action group", after, "read", "write")
	}
}

// checkGroupActions checks that got, the action group that call returned, holds the actions
// whose keys are want, in any order, and no other.
func checkGroupActions(t *testing.T, call string, got *models.ResourceActionGroupRead,
	want ...string,
) {
	t.Helper()
	if keys := slices.Sorted(slices.Values(got.Actions)); !slices.Equal(keys, want) {
		t.Errorf("%s returned the action group %s with the actions %q, want %q", call, got.Key,
			keys, want)
	}
}

// resourceRelationLifecycle checks the calls of the relations with the environment-level API key
// of the scratch environment, on two resources of its own, whose keys start with the run's
// prefix: a document, the object, and a folder, the subject. It creates the relation parent from
// the document to the folder, registered with the ledger before, gets it by the keys and by the
// IDs, finds it in the page that List returns, whose total count is the number of relations on the
// page, as the document has fewer relations than a page holds, and with All, which reads to the
// end, and deletes it, as deleteTwice says.
func resourceRelationLifecycle(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		const relation = "parent"
		c := s.client(t, s.env.APIKey())
		ctx := s.ctx(t)
		object := s.createResource(ctx, t, c, s.cfg.prefix.Key("sdk-relations-doc"), "read")
		subject := s.createResource(ctx, t, c, s.cfg.prefix.Key("sdk-relations-folder"), "read")
		s.register("schema", "resources", object.Key, "relations", relation)
		parent, err := c.ResourceRelations.Create(ctx, object.Key, models.RelationCreate{
			Key: relation, Name: "Parent", Description: "A relation of the Go SDK's tests",
			SubjectResource: subject.Key,
		})
		if err != nil {
			t.Fatalf("Create of the relation %s of %s: %v", relation, object.Key, err)
		}
		if parent.Key != relation || parent.ID == "" || parent.EnvironmentID != s.env.ID ||
			(parent.SubjectResource != subject.Key && parent.SubjectResource != subject.ID) {
			t.Fatalf("Create returned the relation %q (ID %q) of the environment %q to %q, want "+
				"%s in %s to %s", parent.Key, parent.ID, parent.EnvironmentID,
				parent.SubjectResource, relation, s.env.ID, subject.Key)
		}
		for _, ref := range [][2]string{{object.Key, relation}, {object.ID, parent.ID}} {
			got, getErr := c.ResourceRelations.Get(ctx, ref[0], ref[1])
			if getErr != nil {
				t.Fatalf("Get of the relation %s of %s: %v", ref[1], ref[0], getErr)
			}
			if got.ID != parent.ID || got.Key != relation {
				t.Errorf("Get of %s of %s returned the relation %s (ID %s), want %s (ID %s)",
					ref[1], ref[0], got.Key, got.ID, relation, parent.ID)
			}
		}
		isParent := func(r models.RelationRead) bool { return r.ID == parent.ID }
		page, err := c.ResourceRelations.List(ctx, object.Key, nil)
		if err != nil || !slices.ContainsFunc(page.Data, isParent) || page.TotalCount == nil ||
			*page.TotalCount != len(page.Data) {
			t.Errorf("List of the relations of %s returned %+v, %v; want a page with %s and its "+
				"total count", object.Key, page, err, parent.ID)
		}
		all, err := allOf(c.ResourceRelations.All(ctx, object.Key, nil))
		if err != nil || !slices.ContainsFunc(all, isParent) {
			t.Errorf("All of the relations of %s yielded %+v, %v; want %s among them", object.Key,
				all, err, parent.ID)
		}
		s.deleteTwice(ctx, t, "the relation "+relation+" of "+object.Key,
			func(ctx context.Context) error {
				return c.ResourceRelations.Delete(ctx, object.Key, relation)
			},
			func(ctx context.Context) error {
				_, err := c.ResourceRelations.Get(ctx, object.Key, parent.ID)
				return err
			})
	}
}

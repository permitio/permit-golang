//go:build e2e

package e2e

import (
	"context"
	"errors"
	"net/url"
	"reflect"
	"slices"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework/seed"
)

// registerElementsConfig registers the teardown of the config of Permit Elements whose key is key
// in the scratch environment with the suite's ledger, before the request that creates it: a
// delete of the config by its key, along the route of the delete, which has no /config segment,
// and the check that a get of it by its key answers 404.
func (s *suite) registerElementsConfig(key string) {
	scope := "/v2/elements/" + url.PathEscape(s.env.ProjectID) + "/" + url.PathEscape(s.env.ID)
	s.ledger.Register("elements config "+key, s.api.Remover(scope+"/"+url.PathEscape(key)),
		s.api.Absence(scope+"/config/"+url.PathEscape(key), framework.AbsenceTimeout))
}

// elementsHookURL is the URL of the webhook of the scenario's config. The API takes a webhook URL
// only when its host resolves to public internet addresses, and example.com, a name reserved for
// documentation, does, and serves no webhook; a name under it, such as hooks.example.com, does
// not resolve. The scenario sends no event to the webhook.
const elementsHookURL = "https://example.com/elements"

// roleKeysAt returns the keys of the roles that config lists at level.
func roleKeysAt(config *models.ElementsConfigRead, level models.ElementsPermissionLevel,
) []string {
	var keys []string
	for _, role := range config.RolesToLevels[level] {
		keys = append(keys, role.Key)
	}
	return keys
}

// elementsConfigLifecycle checks the calls of the configs of Permit Elements, which are in early
// access, with the environment-level API key of the scratch environment, and no WithScope, so
// that the client acts on the environment of its key, on a config of its own, whose key starts
// with the run's prefix, and which it registers with the ledger before it creates it. Its seed is
// a role of the environment. It creates a config of user management that gives the role LEVEL_1,
// with a setting, email notifications and a webhook with a bearer token, gets it by its key and by
// its ID, which list the role at LEVEL_1, lists a page of one config, finds it with All, and
// updates only its name and its roles, moving the role to LEVEL_2; a get of the config then has
// the role at LEVEL_2 only, and the type, the settings, the email notifications and the webhook of
// the create. It reads the roles of the create with gets because the API's reply of a create
// lists no roles; the update's reply lists them. It deletes the config, waits until a get of it
// matches ErrNotFound, and deletes it again, which returns nil. The token joins the secrets that
// no Debug log of the run may hold.
func elementsConfigLifecycle(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		key := s.cfg.prefix.Key("sdk-elements")
		role := s.cfg.prefix.Key("sdk-elements-admin")
		s.seed(t, world{roles: []seed.Role{{Key: role}}})
		token := s.cfg.prefix.Key("elements-hook-token")
		s.secrets = append(s.secrets, token)
		c := s.client(t, s.env.APIKey())
		ctx := s.ctx(t)
		s.registerElementsConfig(key)
		created, err := c.ElementsConfigs.Create(ctx, models.ElementsConfigCreate{
			Key: key, Name: key, ElementsType: models.ElementsTypeUserManagement,
			Settings:           map[string]any{"primary_color": "#3366ff"},
			EmailNotifications: true,
			RolesToLevels: map[models.ElementsPermissionLevel][]string{
				models.ElementsPermissionLevel1: {role},
			},
			Webhook: &models.WebhookCreateWithElements{
				URL: elementsHookURL, BearerToken: models.NewSecret(token),
			},
		})
		if err != nil {
			t.Fatalf("Create of the Elements config %s: %v", key, err)
		}
		if created.Key != key || created.ID == "" || created.EnvironmentID != s.env.ID ||
			created.ElementsType != models.ElementsTypeUserManagement ||
			!created.EmailNotifications || created.Webhook == nil ||
			created.Webhook.URL != elementsHookURL {
			t.Fatalf("Create returned %+v, want the config %s of %s with an ID, email "+
				"notifications and the webhook that it sent", created, key, s.env)
		}
		for _, ref := range []string{key, created.ID} {
			got, getErr := c.ElementsConfigs.Get(ctx, ref)
			if getErr != nil || got.ID != created.ID || got.Key != key ||
				!slices.Contains(roleKeysAt(got, models.ElementsPermissionLevel1), role) {
				t.Errorf("Get of the Elements config %s returned %+v, %v; want %s (ID %s) with "+
					"the role %s at LEVEL_1", ref, got, getErr, key, created.ID, role)
			}
		}
		page, err := c.ElementsConfigs.List(ctx, &permit.ListOptions{PerPage: 1})
		if err != nil || len(page.Data) != 1 {
			t.Errorf("List of a page of one Elements config returned %+v, %v; want one config",
				page, err)
		}
		if !listedElementsConfig(ctx, t, c, created.ID) {
			t.Errorf("All did not list the Elements config %s", created.ID)
		}
		updated, err := c.ElementsConfigs.Update(ctx, key, models.ElementsConfigUpdate{
			Name: key + "-renamed",
			RolesToLevels: map[models.ElementsPermissionLevel][]string{
				models.ElementsPermissionLevel2: {role},
			},
		})
		if err != nil {
			t.Fatalf("Update of the Elements config %s: %v", key, err)
		}
		if updated.Name != key+"-renamed" ||
			!slices.Contains(roleKeysAt(updated, models.ElementsPermissionLevel2), role) ||
			slices.Contains(roleKeysAt(updated, models.ElementsPermissionLevel1), role) {
			t.Errorf("Update returned %+v, want the name %s-renamed and the role %s at LEVEL_2 "+
				"only", updated, key, role)
		}
		moved, err := c.ElementsConfigs.Get(ctx, created.ID)
		if err != nil ||
			!slices.Contains(roleKeysAt(moved, models.ElementsPermissionLevel2), role) ||
			slices.Contains(roleKeysAt(moved, models.ElementsPermissionLevel1), role) {
			t.Errorf("Get of the updated Elements config %s returned %+v, %v; want the role %s "+
				"at LEVEL_2 only", created.ID, moved, err, role)
		}
		checkElementsConfigKept(ctx, t, c, created)
		if err := c.ElementsConfigs.Delete(ctx, key); err != nil {
			t.Fatalf("Delete of the Elements config %s: %v", key, err)
		}
		gone := framework.Poll(ctx, framework.AbsenceTimeout, s.cfg.syncInterval,
			func(ctx context.Context) (bool, error) {
				_, err := c.ElementsConfigs.Get(ctx, created.ID)
				if errors.Is(err, permit.ErrNotFound) {
					return true, nil
				}
				return false, err
			})
		if gone != nil {
			t.Fatalf("Get of the deleted Elements config %s: %v", created.ID, gone)
		}
		if err := c.ElementsConfigs.Delete(ctx, key); err != nil {
			t.Errorf("Delete of the Elements config %s that is gone returned %v, want nil", key,
				err)
		}
	}
}

// checkElementsConfigKept fails t unless a get of created, a config of Permit Elements after an
// update that sent only its name and its roles, has the type, the settings, the email
// notifications and the webhook that created has: its ID, its type and its URL.
func checkElementsConfigKept(ctx context.Context, t *testing.T, c *permit.Client,
	created *models.ElementsConfigRead,
) {
	t.Helper()
	got, err := c.ElementsConfigs.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("Get of the updated Elements config %s: %v", created.ID, err)
	}
	if got.ElementsType != created.ElementsType {
		t.Errorf("after an update without elements_type, the type is %q, want %q",
			got.ElementsType, created.ElementsType)
	}
	if !reflect.DeepEqual(got.Settings, created.Settings) {
		t.Errorf("after an update without settings, the settings are %v, want %v", got.Settings,
			created.Settings)
	}
	if got.EmailNotifications != created.EmailNotifications {
		t.Errorf("after an update without email_notifications, they are %t, want %t",
			got.EmailNotifications, created.EmailNotifications)
	}
	if got.Webhook == nil || got.Webhook.ID != created.Webhook.ID ||
		got.Webhook.Type != created.Webhook.Type || got.Webhook.URL != created.Webhook.URL {
		t.Errorf("after an update without a webhook, the webhook is %+v, want %+v", got.Webhook,
			created.Webhook)
	}
}

// listedElementsConfig reports whether All of c lists the config of Permit Elements whose ID is
// id, and fails t when the iterator yields an error.
func listedElementsConfig(ctx context.Context, t *testing.T, c *permit.Client, id string) bool {
	t.Helper()
	var ids []string
	for config, err := range c.ElementsConfigs.All(ctx, nil) {
		if err != nil {
			t.Fatalf("All of the Elements configs: %v", err)
		}
		ids = append(ids, config.ID)
	}
	return slices.Contains(ids, id)
}

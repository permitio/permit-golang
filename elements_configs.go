package permit

import (
	"context"
	"iter"

	"github.com/permitio/permit-golang/v2/models"
)

// The IDs of the operations of the configs of Permit Elements of an environment.
const (
	opListElementsConfigs  = "list_elements_configs"
	opCreateElementsConfig = "create_elements_config"
	opGetElementsConfig    = "get_elements_config"
	opUpdateElementsConfig = "update_elements_config"
	opDeleteElementsConfig = "delete_elements_config"
)

// ElementsConfigsService lists, reads, creates, changes and deletes the configs of Permit
// Elements of an environment; [Client.ElementsConfigs] holds it. A config sets up one component
// of a user interface that Permit serves for an application to embed, such as the management of
// the users of a tenant: its type, its options, the roles that hold each permission level of the
// component, and the webhook that Permit calls with its events. [ElementsService.LoginAs] logs a
// user in to the components.
//
// Early access: the API's spec marks the routes of the configs as early access (EAP), so the API
// may change them before they are generally available, and a call that the API no longer accepts
// returns the API's error.
//
// A method that acts on one config takes its key or its ID, such as approvals, and sends it as one
// segment of the path, escaped; a key that holds a /, a ?, a #, a %, a backslash or an ASCII
// control character, which no escaping keeps in one segment, is an error that matches
// [ErrInvalidConfig], and the call sends no request. Delete sends it as the spec's route of the
// delete says, without the /config segment of the other routes.
//
// The bearer token of a webhook is a [models.Secret]: Create and Update send its Value, and the
// client adds each such token of at least 8 bytes to the credentials that its errors and its log
// lines replace with the marker, for as long as the client lives, as it does its API key. No
// reply holds the token.
//
// Its calls act on the environment of the client's scope, whose project and environment fill the
// route: those that [WithScope] gives, or else those of the client's API key, which the first call
// that needs them looks up once, as [Client.Scope] says. A scope without an environment, such as
// that of a project-level API key without WithScope, is an error that matches [ErrInvalidConfig],
// and the call sends no request for its operation. Each method is sent with an
// environment-level API key of the environment, or with a key of a wider level and WithScope; the
// API answers a key that may not act on the environment with an error status, which the call
// returns as an [Error], such as one that matches [ErrForbidden].
type ElementsConfigsService struct {
	client *Client
}

// elementsWebhookCreateBody is the webhook of the body of a create of a config: its URL, and the
// credential of its bearer token in place of the marker that the model's token encodes.
type elementsWebhookCreateBody struct {
	URL         string `json:"url"`
	BearerToken string `json:"bearer_token,omitzero"`
}

// elementsWebhookUpdateBody is the webhook of the body of an update of a config, as
// elementsWebhookCreateBody is, with its URL left out when it is empty.
type elementsWebhookUpdateBody struct {
	URL         string `json:"url,omitzero"`
	BearerToken string `json:"bearer_token,omitzero"`
}

// elementsConfigCreateBody is the body of a create of a config: the fields of the model, with
// the webhook as elementsWebhookCreateBody sends it.
type elementsConfigCreateBody struct {
	models.ElementsConfigCreate

	// Webhook is the webhook as the request sends it, or nil to leave it out.
	Webhook *elementsWebhookCreateBody `json:"webhook,omitzero"`
}

// elementsConfigUpdateBody is the body of an update of a config: the fields of the model, with
// the webhook as elementsWebhookUpdateBody sends it.
type elementsConfigUpdateBody struct {
	models.ElementsConfigUpdate

	// Webhook is the webhook as the request sends it, or nil to leave it out.
	Webhook *elementsWebhookUpdateBody `json:"webhook,omitzero"`
}

// call makes the call of r, a request of one config, in the environment of the client's scope,
// and returns the config of its reply.
func (s *ElementsConfigsService) call(ctx context.Context, r request,
) (*models.ElementsConfigRead, error) {
	r, err := s.client.inScope(ctx, r)
	if err != nil {
		return nil, err
	}
	return do[models.ElementsConfigRead](ctx, s.client, r)
}

// List returns one page of the configs of Permit Elements of the environment, in the order of
// the API's reply, with GET /v2/elements/{proj_id}/{env_id}/config. A nil opts, like the zero
// ListOptions, asks for the first page, with the API's default of 30 configs on it; the API gives
// at most 100 on a page. The request's query holds page and per_page when opts sets them, and
// nothing else. The page holds the counts that the reply reports, and none when the reply is a
// JSON array. [ElementsConfigsService.All] reads every page. The route is in early access, as
// [ElementsConfigsService] says.
//
// List is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as [ElementsConfigsService] says. The call changes nothing, so it sends its request
// again after a 500, 502, 503 or 504 reply or a failed connection, as after a 429.
//
// List returns every failure as an error, and never a page with it:
//
//   - a scope without an environment: an error that matches [ErrInvalidConfig], and no request
//     for the list; without WithScope, the lookup of the scope comes first;
//   - a Page or a PerPage less than zero: an error that matches ErrInvalidConfig, and no request
//     for the list;
//   - a reply with an error status, such as 422 for a PerPage above 100: an [Error] with the
//     status and the body of the reply;
//   - a reply in 200-299 that is neither a JSON array of configs nor the paginated JSON object of
//     them: an Error that says so;
//   - a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsConfigsService) List(ctx context.Context, opts *ListOptions,
) (*Page[models.ElementsConfigRead], error) {
	r, err := s.client.inScope(ctx, request{op: opListElementsConfigs, target: apiTarget})
	if err != nil {
		return nil, err
	}
	return listPage[models.ElementsConfigRead](ctx, s.client, r, arrayOrPageShape,
		listOptions(opts))
}

// All returns an iterator over the configs of Permit Elements of the environment, for a range
// loop. It reads the pages in turn, as [ElementsConfigsService.List] reads one, from the page of
// opts.Page on, or the first, each of opts.PerPage configs, or else of 100, the most that the API
// gives on a page. It stops after the first page without configs, or, when the loop started at the
// first page, after the page that the total_count of its reply shows to be the last, and never
// because a page holds fewer configs than it asked for. It yields nothing from a page that holds
// the same items as the page before it, and it stops at the second such page in a row, which is
// how a route that ignores the page number answers. It asks for the next page only when the loop
// wants a config past the last of a page, so a loop that stops early sends no other request. It
// reads opts when it is called: a later change to opts does not change the iterator. Each loop
// over the iterator reads the configs again, from the first page that opts asks for. The pages are
// requests of their own, so a config created or deleted during a loop can move the others from one
// page to the next. The route is in early access, as [ElementsConfigsService] says.
//
// All is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as List is; each loop gets the scope as List does before its first page. Each
// page is a call of its own, with its own timeout and retries. When the scope or a page fails,
// with one of the errors that List returns, the iterator yields its error once, with the zero
// ElementsConfigRead, and stops.
func (s *ElementsConfigsService) All(ctx context.Context, opts *ListOptions,
) iter.Seq2[models.ElementsConfigRead, error] {
	r := request{op: opListElementsConfigs, target: apiTarget}
	return allInScope[models.ElementsConfigRead](ctx, s.client, r, arrayOrPageShape,
		listOptions(opts))
}

// Get returns the config of Permit Elements whose key or ID is elementsConfigKey, with
// GET /v2/elements/{proj_id}/{env_id}/config/{elements_config_id}. The route is in early access,
// as [ElementsConfigsService] says.
//
// Get is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as [ElementsConfigsService] says. The call changes nothing, so it sends its request
// again after a 500, 502, 503 or 504 reply or a failed connection, as after a 429.
//
// Get returns an error, and no config:
//
//   - for a scope without an environment, or an elementsConfigKey that is empty, . or .., or holds
//     a /, a ?, a #, a %, a backslash or an ASCII control character: an error that matches
//     [ErrInvalidConfig], and no request for the config; without WithScope, the lookup of the scope
//     comes first;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     such as one that matches [ErrNotFound] when the environment has no such config;
//   - for a reply in 200-299 that is not a JSON object of a config: an Error that says so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsConfigsService) Get(ctx context.Context, elementsConfigKey string,
) (*models.ElementsConfigRead, error) {
	return s.call(ctx, request{
		op: opGetElementsConfig, target: apiTarget, params: []string{elementsConfigKey},
	})
}

// Create creates a config of Permit Elements in the environment with
// POST /v2/elements/{proj_id}/{env_id}/config, and returns it as the API stores it, with its ID.
// The request holds the key, the name, the type, the settings and the roles of each permission
// level of config, {} for nil Settings and for nil RolesToLevels, and its email notifications and
// its webhook when they are set, as [models.ElementsConfigCreate] says. It sends the credential of
// the webhook's bearer token, not the marker that the model's own JSON holds. The route is in
// early access, as [ElementsConfigsService] says. The API's reply lists no roles: the
// RolesToLevels of the config that Create returns is empty, so read the roles with
// [ElementsConfigsService.Get].
//
// Create is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as [ElementsConfigsService] says. It is sent again only after a 429, which the API
// did not act on: after a 500, 502, 503 or 504 reply or a failed connection, the API may have
// created the config, so Create returns that error, and [ElementsConfigsService.Get] of the key
// tells whether the config exists.
//
// Create returns an error, and no config:
//
//   - for a scope without an environment: an error that matches [ErrInvalidConfig], and no
//     request for the config; without WithScope, the lookup of the scope comes first;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     with the marker in place of the bearer token, such as one that matches [ErrConflict] when
//     the environment has a config with the key already, one that matches [ErrNotFound] for a
//     role that the environment does not have, or one whose Detail names each field that the API
//     rejects for a 422;
//   - for a reply in 200-299 that is not a JSON object of a config: an Error that says so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsConfigsService) Create(ctx context.Context, config models.ElementsConfigCreate,
) (*models.ElementsConfigRead, error) {
	if err := s.client.checkOpen(); err != nil {
		return nil, err
	}
	if config.Settings == nil {
		config.Settings = map[string]any{}
	}
	if config.RolesToLevels == nil {
		config.RolesToLevels = map[models.ElementsPermissionLevel][]string{}
	}
	body := elementsConfigCreateBody{ElementsConfigCreate: config}
	if w := config.Webhook; w != nil {
		body.Webhook = &elementsWebhookCreateBody{
			URL: w.URL, BearerToken: s.client.webhookToken(w.BearerToken),
		}
	}
	return s.call(ctx, request{op: opCreateElementsConfig, target: apiTarget, body: body})
}

// Update changes the config of Permit Elements whose key or ID is elementsConfigKey with
// PATCH /v2/elements/{proj_id}/{env_id}/config/{elements_config_id}, and returns it as the API
// stores it. The request always holds the roles of each permission level of update, {} for nil
// RolesToLevels, as the spec requires them; of the other fields, Update sends only the fields you
// set, as [models.ElementsConfigUpdate] says. The API gives each role that RolesToLevels lists the
// level that it lists it under, and keeps the level of each role that it does not list. The
// RolesToLevels of the config that Update returns may lack a role that had no level before, so
// read the roles with [ElementsConfigsService.Get]. A webhook replaces the URL and the bearer
// token of the config's webhook together, and Update sends the credential of its bearer token, as
// Create does. The route is in early access, as [ElementsConfigsService] says.
//
// Update is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as [ElementsConfigsService] says. Sending the same update twice leaves the config
// as sending it once does, so the call sends its request again after a 500, 502, 503 or 504 reply
// or a failed connection, as after a 429.
//
// Update returns an error, and no config:
//
//   - for a scope without an environment, or an elementsConfigKey that is empty, . or .., or holds
//     a /, a ?, a #, a %, a backslash or an ASCII control character: an error that matches
//     [ErrInvalidConfig], and no request for the config; without WithScope, the lookup of the scope
//     comes first;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     with the marker in place of the bearer token, such as one that matches [ErrNotFound] when
//     the environment has no such config, or one whose Detail names each field that the API
//     rejects for a 422, such as the URL of a webhook that has none;
//   - for a reply in 200-299 that is not a JSON object of a config: an Error that says so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsConfigsService) Update(ctx context.Context, elementsConfigKey string,
	update models.ElementsConfigUpdate,
) (*models.ElementsConfigRead, error) {
	if err := s.client.checkOpen(); err != nil {
		return nil, err
	}
	if update.RolesToLevels == nil {
		update.RolesToLevels = map[models.ElementsPermissionLevel][]string{}
	}
	body := elementsConfigUpdateBody{ElementsConfigUpdate: update}
	if w := update.Webhook; w != nil {
		body.Webhook = &elementsWebhookUpdateBody{
			URL: w.URL, BearerToken: s.client.webhookToken(w.BearerToken),
		}
	}
	return s.call(ctx, request{
		op: opUpdateElementsConfig, target: apiTarget, params: []string{elementsConfigKey},
		body: body,
	})
}

// Delete deletes the config of Permit Elements whose key or ID is elementsConfigKey, with all its
// data, with DELETE /v2/elements/{proj_id}/{env_id}/{elements_config_id}, the route of the spec,
// which has no /config segment. It returns nil when the API answers 404, as the config is gone
// already, such as when an earlier attempt of the call deleted it; so a mistyped key returns nil
// too, and deletes nothing. The route is in early access, as [ElementsConfigsService] says.
//
// Delete is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as [ElementsConfigsService] says. Deleting a config twice leaves it deleted, so the
// call sends its request again after a 500, 502, 503 or 504 reply or a failed connection, as
// after a 429.
//
// Delete returns an error:
//
//   - for a scope without an environment, or an elementsConfigKey that is empty, . or .., or holds
//     a /, a ?, a #, a %, a backslash or an ASCII control character: an error that matches
//     [ErrInvalidConfig], and no request for the config; without WithScope, the lookup of the scope
//     comes first;
//   - for a reply with an error status other than 404: an [Error] with the status and the body
//     of the reply, such as one that matches [ErrForbidden] for a key that may not delete the
//     config;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *ElementsConfigsService) Delete(ctx context.Context, elementsConfigKey string) error {
	r, err := s.client.inScope(ctx, request{
		op: opDeleteElementsConfig, target: apiTarget, params: []string{elementsConfigKey},
	})
	if err != nil {
		return err
	}
	return s.client.doNoValue(ctx, r)
}

// webhookToken returns the credential of token, the bearer token of a webhook that a request of
// a config sends, and adds it to the client's Set, which keeps it when it has at least 8 bytes,
// so that the client's errors and log lines replace it from then on, in the error of the call
// too, whose body may echo it.
func (c *Client) webhookToken(token models.Secret) string {
	value := token.Value()
	if value != "" {
		c.secrets.Add(value)
	}
	return value
}

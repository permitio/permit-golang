package fake

import (
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode"
)

// The operations of the configs of Permit Elements of an environment, which elementsConfig
// answers.
const (
	opListElementsConfigs  = "list_elements_configs"
	opCreateElementsConfig = "create_elements_config"
	opGetElementsConfig    = "get_elements_config"
	opUpdateElementsConfig = "update_elements_config"
	opDeleteElementsConfig = "delete_elements_config"
)

// elementsConfigOps are the operations that elementsConfig answers.
var elementsConfigOps = []string{
	opListElementsConfigs, opCreateElementsConfig, opGetElementsConfig, opUpdateElementsConfig,
	opDeleteElementsConfig,
}

// elementsConfig answers a request of the configs of Permit Elements of an environment to rt,
// whose path has segments, with IDs in place of the keys of the project and the environment,
// whose body holds fields, nil without a body, and whose query is query. The configs of an
// environment are the collection /v2/elements/{proj_id}/{env_id}/config, which the delete names
// too, though its route has no /config segment, and a path names a config by its key or its ID:
//
//   - the list answers the configs of the environment, in the order in which they were created,
//     in the paginated object of the page of the query, as envelope says;
//   - a create adds a config as a POST to a collection adds an object, active, without email
//     notifications when fields leaves them out, with the roles of each level of roles_to_levels,
//     as levels says, and its webhook, as webhookOf says; a role that the environment does not
//     have gets 404, and a webhook URL that webhookURLRefusal refuses 400;
//   - a get answers the config, and a delete deletes it and answers 204; a config that the
//     environment does not have gets 404;
//   - an update sets each field that fields holds and keeps the others, gives each role of its
//     roles_to_levels the level that it lists it under and keeps the level of each other role,
//     and replaces the URL of the webhook, or adds one; a webhook without a URL gets 422, and a
//     URL that webhookURLRefusal refuses 400.
//
// The fake keeps no bearer token of a webhook, which no reply holds. The caller holds f.mu.
func (f *Fake) elementsConfig(rt route, segments []string, fields object, query url.Values,
) (int, any) {
	configs := append(slices.Clone(segments[:5]), "config")
	path := collectionOf(configs)
	if rt.Op == opListElementsConfigs {
		return http.StatusOK, envelope(f.store[path], query)
	}
	if rt.Op == opCreateElementsConfig {
		if fields == nil {
			return f.unsupported(rt)
		}
		return f.createElementsConfig(rt, segments, fields)
	}
	config, ok := find(f.store[path], segments[len(segments)-1])
	if !ok {
		return http.StatusNotFound, errorBody("NOT_FOUND", "no Elements config "+
			segments[len(segments)-1])
	}
	switch {
	case rt.Op == opGetElementsConfig:
		return http.StatusOK, config
	case rt.Op == opDeleteElementsConfig:
		f.store[path] = slices.DeleteFunc(f.store[path], func(o object) bool {
			return o["id"] == config["id"]
		})
		return http.StatusNoContent, nil
	case rt.Op == opUpdateElementsConfig && fields != nil:
		return f.updateElementsConfig(segments, config, fields)
	}
	return f.unsupported(rt)
}

// createElementsConfig answers a create of a config to rt, whose path has segments, with IDs in
// place of keys, and whose body holds fields, as elementsConfig says. The caller holds f.mu.
func (f *Fake) createElementsConfig(rt route, segments []string, fields object) (int, any) {
	if hook, ok := fields["webhook"].(object); ok && text(hook, "url") != "" {
		if why := webhookURLRefusal(text(hook, "url")); why != "" {
			return http.StatusBadRequest, webhookURLError(why)
		}
	}
	roles, missing := f.levels(segments, object{}, fields)
	if missing != "" {
		return http.StatusNotFound, errorBody("NOT_FOUND", "no role "+missing)
	}
	config := maps.Clone(fields)
	config["roles_to_levels"] = roles
	config["is_active"] = true
	if _, ok := config["email_notifications"]; !ok {
		config["email_notifications"] = false
	}
	delete(config, "webhook")
	status, created := f.create(rt, segments, config)
	if hook, ok := fields["webhook"].(object); ok && status == http.StatusOK {
		o, _ := created.(object)
		o["webhook"] = f.webhookOf(segments, nil, hook)
	}
	return status, created
}

// updateElementsConfig answers an update of config, a config of the environment of segments, the
// path of the request, with IDs in place of keys, with fields, the body of the update, as
// elementsConfig says. The caller holds f.mu.
func (f *Fake) updateElementsConfig(segments []string, config, fields object) (int, any) {
	hook, hasHook := fields["webhook"].(object)
	if hasHook && text(hook, "url") == "" {
		return http.StatusUnprocessableEntity, errorBody("VALIDATION_ERROR",
			"body.webhook.url: field required")
	}
	if hasHook {
		if why := webhookURLRefusal(text(hook, "url")); why != "" {
			return http.StatusBadRequest, webhookURLError(why)
		}
	}
	current, _ := config["roles_to_levels"].(object)
	roles, missing := f.levels(segments, current, fields)
	if missing != "" {
		return http.StatusNotFound, errorBody("NOT_FOUND", "no role "+missing)
	}
	for _, name := range []string{"name", "elements_type", "settings", "email_notifications"} {
		if v, ok := fields[name]; ok {
			config[name] = v
		}
	}
	config["roles_to_levels"] = roles
	if hasHook {
		old, _ := config["webhook"].(object)
		config["webhook"] = f.webhookOf(segments, old, hook)
	}
	return http.StatusOK, config
}

// levels returns the roles of each level of a config, current with the roles of the levels of
// roles_to_levels of fields, each role of the environment of segments, by its key or its ID, as
// an object with its ID, its key, its name and the ID of its resource, under the level that
// fields lists it under, and no longer under another level; or the key of the first role that the
// environment does not have.
func (f *Fake) levels(segments []string, current, fields object) (object, string) {
	roles := f.store[collectionOf([]string{"", "v2", "schema", segments[3], segments[4], "roles"})]
	levels := object{}
	for level, held := range current {
		list, _ := held.([]any)
		levels[level] = slices.Clone(list)
	}
	sent, _ := fields["roles_to_levels"].(object)
	for _, level := range slices.Sorted(maps.Keys(sent)) {
		idents, _ := sent[level].([]any)
		for _, value := range idents {
			ident, _ := value.(string)
			role, ok := find(roles, ident)
			if !ok {
				return nil, ident
			}
			for other, held := range levels {
				list, _ := held.([]any)
				levels[other] = slices.DeleteFunc(list, func(r any) bool {
					entry, _ := r.(object)
					return entry["id"] == role["id"]
				})
			}
			entry := object{"id": role["id"], "key": role["key"], "name": role["name"]}
			if resource, ok := role["resource_id"]; ok {
				entry["resource_id"] = resource
			}
			held, _ := levels[level].([]any)
			levels[level] = append(held, entry)
		}
		if _, ok := levels[level]; !ok {
			levels[level] = []any{}
		}
	}
	return levels, ""
}

// webhookOf returns the webhook of a config of the environment of segments, the path of the
// request, with IDs in place of keys, with the URL of hook, the webhook of a request: old, the
// config's webhook, with that URL, or, when old is nil, a new webhook of type elements with an
// ID and the IDs of the organization, the project and the environment. It holds no bearer token.
func (f *Fake) webhookOf(segments []string, old, hook object) object {
	if old != nil {
		old["url"] = hook["url"]
		return old
	}
	return object{
		"type": "elements", "id": f.newID(), "organization_id": f.org,
		"project_id": segments[3], "environment_id": segments[4], "url": hook["url"],
	}
}

// webhookHostMax is the most characters that the API takes in the host of a webhook URL.
const webhookHostMax = 253

// webhookURLRefusal returns why the API refuses raw as the URL of a webhook, or "" when the fake
// takes it. The API takes a URL that uses https, names a host of at most 253 characters by a
// name, not an IP address, and carries no user name or password, and whose host resolves to
// public internet addresses only. The fake resolves no name, so it takes every such host name.
func webhookURLRefusal(raw string) string {
	malformed := strings.ContainsFunc(raw, func(r rune) bool {
		return unicode.IsSpace(r) || !unicode.IsPrint(r)
	})
	u, err := url.Parse(raw)
	switch {
	case malformed || err != nil:
		return "the webhook URL is malformed"
	case u.Scheme != "https":
		return "the webhook URL must use https"
	case u.Hostname() == "" || len(u.Hostname()) > webhookHostMax:
		return "the webhook URL must name a host of at most 253 characters"
	case u.User != nil:
		return "the webhook URL must not carry a user name or password"
	case net.ParseIP(u.Hostname()) != nil:
		return "the webhook URL must name a host, not an IP address"
	}
	return ""
}

// webhookURLError is the body of the API's reply that refuses the URL of a webhook for why.
func webhookURLError(why string) object {
	return errorBody("INVALID_INPUT", why+". Check the webhook URL: it must be https, name a "+
		"host and carry no user name or password.")
}

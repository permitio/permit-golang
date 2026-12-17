package permit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"strconv"
	"strings"

	"github.com/permitio/permit-golang/v2/internal/redact"
	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/transport"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/internal/wire"
)

// The IDs of the operations of the PDP's decisions: one check, and many checks in one request.
const (
	opCheck     = "is_allowed_allowed_post"
	opBulkCheck = "is_allowed_bulk_allowed_bulk_post"
)

// defaultTenant is the tenant that a check sends for a resource without one when no option
// changes it: the key of the default tenant of an environment, which the other SDKs of Permit
// send too.
const defaultTenant = "default"

// WithDefaultTenant sets the default tenant of the client's decisions: the key of the tenant that
// a decision sends for a resource whose Tenant is empty, in place of default, the key of the
// default tenant of an environment. [Client.Check], [Client.BulkCheck], [FilterObjects],
// [Client.AllTenantsCheck] and [Client.AuthorizedUsers] send it for each such resource, and
// [Client.CheckURL] for an empty tenant; a resource with a Tenant keeps its own. The SDK sends the
// key as it is given, and does not check that the environment has a tenant with that key.
//
// An empty tenant is an error that matches [ErrInvalidConfig]: leave the option out to send
// default, or give [WithoutDefaultTenant] to send none. When the client gets WithDefaultTenant and
// WithoutDefaultTenant, the last one wins.
func WithDefaultTenant(tenant string) Option {
	shown := strconv.Quote(redact.ScrubString(nil, tenant))
	return Option{name: "WithDefaultTenant", shown: shown, apply: func(s *settings) error {
		if tenant == "" {
			return &configError{setting: "WithDefaultTenant", rule: validate.DefaultTenantEmpty}
		}
		s.defaultTenant = &tenant
		return nil
	}}
}

// WithoutDefaultTenant makes the client's decisions send a resource whose Tenant is empty without
// a tenant, rather than in the tenant default: [Client.Check], [Client.BulkCheck],
// [FilterObjects], [Client.AllTenantsCheck] and [Client.AuthorizedUsers] then leave the
// tenant out of the body, and the PDP decides the resource as its policy decides one without a
// tenant. The PDPs differ there: with the policy that Permit generates, the PDP container gives
// the user no role of a tenant for such a resource, and the cloud PDP decides it in the tenant
// default, as without the option. [Client.AuthorizedUsers] needs the tenant of the resource: at
// the time of this release, both PDPs answer a request without one with no users, and no error.
// The request of [Client.CheckURL] needs a tenant too, so a call of it with an empty tenant then
// returns an error that matches [ErrInvalidConfig], and sends no request.
func WithoutDefaultTenant() Option {
	return Option{name: "WithoutDefaultTenant", apply: func(s *settings) error {
		s.defaultTenant = new("")
		return nil
	}}
}

// User is the user that a check, [Client.UserPermissions] or [Client.UserTenants] asks about, as
// the PDP gets it. Build it as a struct literal, such as permit.User{Key: "alice"}. The PDP
// decides for the user by its key, and passes the rest to the policy.
type User struct {
	// Key is the key of the user, as Permit knows the user. It must not be empty: a call for a
	// user without a key returns an error that matches [ErrInvalidConfig] and sends no request.
	Key string `json:"key"`

	// FirstName is the first name of the user, or empty to send none. It is sent as first_name,
	// which the PDP container and the cloud PDP both read.
	FirstName string `json:"first_name,omitzero"`

	// LastName is the last name of the user, or empty to send none. It is sent as last_name, which
	// the PDP container and the cloud PDP both read.
	LastName string `json:"last_name,omitzero"`

	// Email is the email address of the user, or empty to send none.
	Email string `json:"email,omitzero"`

	// Attributes are the attributes of the user for the check, such as for the conditions of an
	// attribute-based policy: any JSON values, such as numbers, booleans, null and nested objects
	// and arrays, which reach the PDP as they are. Nil or empty sends none.
	Attributes map[string]any `json:"attributes,omitzero"`
}

// Resource is the resource that a check, or [Client.AuthorizedUsers], asks about, as the PDP gets
// it: a resource type, and for a check of one instance of the type, the instance's key. Build it
// as a struct literal, such as permit.Resource{Type: "document", Key: "2026-report", Tenant:
// "tenant-a"}.
type Resource struct {
	// Type is the key of the resource type, such as document. It must not be empty: a call for a
	// resource without a type returns an error that matches [ErrInvalidConfig] and sends no
	// request.
	Type string `json:"type"`

	// Key is the key of the resource instance, for a check of that instance, which the roles
	// and the relationships of the instance can decide. Empty sends none, and the check is one
	// of the resource type.
	Key string `json:"key,omitzero"`

	// Tenant is the key of the tenant of the resource. Empty sends the client's default tenant:
	// default, the key of the default tenant of an environment, as the other SDKs of Permit do,
	// the tenant of [WithDefaultTenant], or no tenant with [WithoutDefaultTenant].
	// [FilterObjects] returns each value as it was given, a resource without a tenant too.
	Tenant string `json:"tenant,omitzero"`

	// Attributes are the attributes of the resource for the check: any JSON values, which reach
	// the PDP as they are. Nil or empty sends none.
	Attributes map[string]any `json:"attributes,omitzero"`

	// Context is the context of the resource for the check: any JSON values, which reach the PDP
	// as they are. Nil or empty sends none. Only a policy of your own in the PDP container reads
	// it: the policies that Permit generates read the context of the check, and the cloud PDP
	// ignores the context of a resource. Give the context that attribute-based rules read with
	// [WithDecisionContext] or [CheckRequest.Context].
	//
	// The SDK sends the tenant only in Tenant: unlike some other SDKs of Permit, it does not copy
	// it into Context as tenant. The PDPs and the policies that Permit generates read the tenant
	// of a resource from its tenant field and not from its context, so the copy changes no
	// decision. A policy of your own that reads the tenant from the context gets it when you set
	// it in Context.
	Context map[string]any `json:"context,omitzero"`
}

// CheckRequest is one check of [Client.BulkCheck], or the check of a value of [FilterObjects]:
// whether User may do Action on Resource, with the Context of the check. Build it as a struct
// literal.
type CheckRequest struct {
	// User is the user that the check asks about.
	User User `json:"user"`

	// Action is the key of the action, such as read.
	Action string `json:"action"`

	// Resource is the resource that the check asks about.
	Resource Resource `json:"resource"`

	// Context is the context of the check, which the PDP passes to the policy: any JSON values,
	// such as numbers, booleans, null and nested objects and arrays, which reach the PDP as they
	// are, as [WithDecisionContext] gives it to [Client.Check]. Nil or empty sends none, or the
	// context that [WithDecisionContext] gives the call, which a Context that is not empty is
	// merged over, as [Client.BulkCheck] describes.
	Context map[string]any `json:"context,omitzero"`
}

// sent returns r as the body of a request holds it: tenant, the client's default tenant, for a
// resource without a tenant, and each of its maps of attributes or of context that is empty left
// out, as a nil one is, rather than sent as {}. No PDP takes null for one.
func (r CheckRequest) sent(tenant string) CheckRequest {
	r.User.Attributes = nonEmpty(r.User.Attributes)
	r.Resource = r.Resource.sent(tenant)
	r.Context = nonEmpty(r.Context)
	return r
}

// sent returns r as the body of a request holds it: with tenant, the client's default tenant,
// when it has no tenant, which leaves it without one when tenant is empty too, and with each of
// its maps of attributes or of context that is empty left out.
func (r Resource) sent(tenant string) Resource {
	if r.Tenant == "" {
		r.Tenant = tenant
	}
	r.Attributes = nonEmpty(r.Attributes)
	r.Context = nonEmpty(r.Context)
	return r
}

// nonEmpty returns m, or nil when m is empty.
func nonEmpty(m map[string]any) map[string]any {
	if len(m) == 0 {
		return nil
	}
	return m
}

// CheckOption changes a call that asks the PDP for decisions: [Client.Check], [Client.BulkCheck],
// [FilterObjects], [Client.AllTenantsCheck], [Client.CheckURL], [Client.AuthorizedUsers] and
// [Client.UserTenants], and, as a [PermissionsOption], [Client.UserPermissions]. Build one with
// [WithDecisionContext]. The zero CheckOption is not valid: a call that gets one returns an error
// that matches [ErrInvalidConfig] and sends no request.
type CheckOption struct {
	// apply sets what the option changes in s.
	apply func(s *checkSettings)
}

// checkSettings holds what the options of a call that makes checks set.
type checkSettings struct {
	// context is the context of each check of the call, or nil.
	context map[string]any
}

// WithDecisionContext gives the checks of a call the context decisionContext, which the PDP
// passes to the policy beside the user, the action and the resource, such as the time of the
// request: a map of any JSON values, such as numbers, booleans, null and nested objects and
// arrays, which reach the PDP as they are. It gives [Client.AuthorizedUsers],
// [Client.UserPermissions] and [Client.UserTenants] their context too. [Client.BulkCheck] and
// [FilterObjects] send it with the Context of each check merged over it, as BulkCheck describes.
// Nil or an empty map sends none. When a call gets the option more than once, the last one wins.
func WithDecisionContext(decisionContext map[string]any) CheckOption {
	return CheckOption{apply: func(s *checkSettings) { s.context = decisionContext }}
}

// settingsOf returns the settings that opts, the options of a call of method, give, or the error
// of the first that is the zero CheckOption, which names method and the option's position.
func settingsOf(method string, opts []CheckOption) (checkSettings, error) {
	var s checkSettings
	for i, opt := range opts {
		if opt.apply == nil {
			return checkSettings{}, &configError{
				setting: method + ": option " + strconv.Itoa(i+1),
				rule:    validate.DecisionOptionZero,
			}
		}
		opt.apply(&s)
	}
	return s, nil
}

// userError returns the error of user, the argument that setting names, when it has no key, as no
// PDP decides for a user without one; or nil.
func userError(setting string, user User) error {
	if user.Key == "" {
		return &configError{setting: setting, rule: validate.DecisionUserKeyEmpty}
	}
	return nil
}

// resourceError returns the error of resource, the argument that setting names, when it has no
// type, as no PDP decides on a resource without one; or nil.
func resourceError(setting string, resource Resource) error {
	if resource.Type == "" {
		return &configError{setting: setting, rule: validate.DecisionResourceTypeEmpty}
	}
	return nil
}

// Check asks the PDP whether user may do action on resource, such as whether the user alice may
// read the document 2026-report, and returns true when the PDP allows it and false when it denies
// it. A resource with a Key is checked as that instance of its type, and one without as its type;
// a resource without a Tenant is checked in the client's default tenant, default unless
// [WithDefaultTenant] or [WithoutDefaultTenant] changes it. With [WithDecisionContext], the check
// carries a context that the policy reads.
//
// At the time of this release, the cloud PDP does not evaluate attribute-based rules: it denies a
// check that only such a rule allows, without an error. The PDP container evaluates them.
//
// Check sends one request, POST /allowed, to the PDP at the PDP URL, [WithPDPURL]: the PDP
// container and the cloud PDP both serve it. It needs an environment-level API key, the key of
// the environment whose policy the PDP decides on. The PDP's decisions change nothing, so a call
// sends its request again as [WithRetry] describes: after a 429, and after a 500, 502, 503 or 504
// reply or a failed connection too.
//
// Check returns false only for a decision that denies; it returns every failure as an error:
//
//   - a user without a key, a resource without a type, or the zero CheckOption: an error that
//     matches [ErrInvalidConfig], and no request;
//   - a reply with an error status, such as 400, 403 or 422, or 429 after the retries: an
//     [Error] with the status and the body of the reply;
//   - a reply in 200-299 that is not a decision, such as {}, {"allow": null},
//     {"allow": "true"} or {"Allow": true}, which is not a JSON object with one key allow, spelled
//     so, whose value is true or false: an Error that matches [ErrMalformedDecision];
//   - a request that got no reply, such as one whose connection was refused: an Error whose Err
//     wraps the cause, such as a *url.Error.
func (c *Client) Check(ctx context.Context, user User, action string, resource Resource,
	opts ...CheckOption,
) (bool, error) {
	s, err := settingsOf("Check", opts)
	if err != nil {
		return false, err
	}
	if err = userError("Check: user", user); err != nil {
		return false, err
	}
	if err = resourceError("Check: resource", resource); err != nil {
		return false, err
	}
	check := CheckRequest{User: user, Action: action, Resource: resource, Context: s.context}
	op, reply, err := c.exchange(ctx, request{
		op: opCheck, target: pdpTarget, body: check.sent(c.defaultTenant),
	}, true)
	if err != nil {
		return false, err
	}
	return readDecision(op, reply)
}

// BulkCheck asks the PDP for the decision of each of checks, and returns the decisions in the
// order of checks: true where the PDP allows the check, and false where it denies it. Each check
// has its own user, action, resource and context, and the resources may be of different tenants.
//
// With [WithDecisionContext], the checks share a context, and each check sends its own Context
// merged over it: the merged context holds the keys of both; where both hold a key and both
// values are a map[string]any, the two maps are merged in the same way, key by key and at every
// depth; and else the value of the check's Context wins, a nil value too, and a nil
// map[string]any or a map of another type, such as a map[string]string or a models.Attributes,
// which do not merge. A check without a Context sends the shared context. The merge changes
// neither the shared context nor the check, nor any map inside them.
//
// BulkCheck sends one request for all the checks, POST /allowed/bulk, to the PDP at the PDP URL,
// [WithPDPURL], and sends none for no checks: the PDP container and the cloud PDP both serve it.
// It needs an environment-level API key. It sends its request again as [Client.Check] does, and
// returns the errors that Check returns, naming the check, such as checks[2].user, of a user
// without a key or a resource without a type. A reply that does not hold a decision, true or
// false, for each check, in a JSON object whose allow is a list, each under one key allow as
// Check reads it, is an [Error] that matches [ErrMalformedDecision].
func (c *Client) BulkCheck(ctx context.Context, checks []CheckRequest, opts ...CheckOption,
) ([]bool, error) {
	s, err := settingsOf("BulkCheck", opts)
	if err != nil {
		return nil, err
	}
	return c.bulkCheck(ctx, "BulkCheck: checks[", "]", checks, s.context)
}

// FilterObjects returns the values of items whose checks the PDP allows, in their order, each as
// it was given, such as the documents of an application that a user may read. check returns the
// check of a value: the user, the action and the resource, with the resource's key, tenant,
// attributes and context, so that each instance of a type gets its own decision, and the
// context of the check. With [WithDecisionContext], the checks share a context, which each check
// sends with its own Context merged over it, as [Client.BulkCheck] merges them. FilterObjects is
// a function that takes the client c, rather than a method of [Client], as a method of Go cannot
// have type parameters.
//
// FilterObjects calls check once for each value, in order, and then sends one request for all
// the values, POST /allowed/bulk, to the PDP at the PDP URL of c, [WithPDPURL], and sends none
// for no values: the PDP container and the cloud PDP both serve it. It needs an
// environment-level API key. It sends its request again as [Client.Check] does, and returns the
// errors that [Client.BulkCheck] returns, naming the check of the value, such as
// check(items[2]).user, that has a user without a key or a resource without a type. A nil check
// is an error that matches [ErrInvalidConfig], and sends no request.
func FilterObjects[T any](ctx context.Context, c *Client, items []T,
	check func(item T) CheckRequest, opts ...CheckOption,
) ([]T, error) {
	s, err := settingsOf("FilterObjects", opts)
	if err != nil {
		return nil, err
	}
	if check == nil {
		return nil, &configError{setting: "FilterObjects: check", rule: validate.DecisionCheckNil}
	}
	checks := make([]CheckRequest, len(items))
	for i, item := range items {
		checks[i] = check(item)
	}
	allowed, err := c.bulkCheck(ctx, "FilterObjects: check(items[", "])", checks, s.context)
	if err != nil {
		return nil, err
	}
	kept := make([]T, 0, len(items))
	for i, item := range items {
		if allowed[i] {
			kept = append(kept, item)
		}
	}
	return kept, nil
}

// bulkCheck returns the error of the first of checks that has a user without a key or a resource
// without a type, which names the check as its caller gives it, such as BulkCheck:
// checks[2].user or FilterObjects: check(items[2]).user, with the index of the check between
// before and after; or else the decisions of checks, each with its own context merged over
// shared, as decide returns them.
func (c *Client) bulkCheck(ctx context.Context, before, after string, checks []CheckRequest,
	shared map[string]any,
) ([]bool, error) {
	for i, check := range checks {
		at := before + strconv.Itoa(i) + after + "."
		if err := userError(at+"user", check.User); err != nil {
			return nil, err
		}
		if err := resourceError(at+"resource", check.Resource); err != nil {
			return nil, err
		}
	}
	return c.decide(ctx, withSharedContext(checks, shared))
}

// withSharedContext returns checks with the context of each merged over shared, as mergeContext
// merges them: checks itself when shared is empty, and else a copy, so that checks keeps its own
// contexts.
func withSharedContext(checks []CheckRequest, shared map[string]any) []CheckRequest {
	if len(shared) == 0 {
		return checks
	}
	merged := make([]CheckRequest, len(checks))
	for i, check := range checks {
		check.Context = mergeContext(shared, check.Context)
		merged[i] = check
	}
	return merged
}

// mergeContext returns own, the context of a check, merged over shared, the context that the
// checks of a call share, as [Client.BulkCheck] describes: shared when own is empty, own when
// shared is empty, and else a new map. It changes neither map, nor any map inside them.
func mergeContext(shared, own map[string]any) map[string]any {
	if len(own) == 0 {
		return shared
	}
	if len(shared) == 0 {
		return own
	}
	merged := maps.Clone(shared)
	for key, value := range own {
		sharedObject, sharedIsObject := jsonObject(merged[key])
		ownObject, ownIsObject := jsonObject(value)
		if sharedIsObject && ownIsObject {
			merged[key] = mergeContext(sharedObject, ownObject)
		} else {
			merged[key] = value
		}
	}
	return merged
}

// jsonObject returns value as a map[string]any, and false when it is not one or is nil, which JSON
// writes as null rather than as an object.
func jsonObject(value any) (map[string]any, bool) {
	object, ok := value.(map[string]any)
	return object, ok && object != nil
}

// decide sends checks to the PDP in one request, POST /allowed/bulk, and returns the decision of
// each, in order. For no checks, it sends nothing and returns an empty list, or ErrClosed after
// Close, as every call that starts after Close does.
func (c *Client) decide(ctx context.Context, checks []CheckRequest) ([]bool, error) {
	if len(checks) == 0 {
		if err := c.checkOpen(); err != nil {
			return nil, err
		}
		return []bool{}, nil
	}
	body := make([]CheckRequest, len(checks))
	for i, check := range checks {
		body[i] = check.sent(c.defaultTenant)
	}
	op, reply, err := c.exchange(ctx, request{op: opBulkCheck, target: pdpTarget, body: body}, true)
	if err != nil {
		return nil, err
	}
	return readDecisions(op, reply, len(checks))
}

// allowKey is the key of the decision in a reply of the PDP, and in each item of a bulk reply.
const allowKey = "allow"

// allowOf returns the value of the one key allow of data, a JSON object, as fieldOf finds it, and
// false when data is not one JSON object with exactly one key allow.
func allowOf(data []byte) (json.RawMessage, bool) {
	members, ok := membersOf(data)
	if !ok {
		return nil, false
	}
	return fieldOf(members, allowKey)
}

// member is a member of a JSON object of a reply: its key, after its escapes are read, as JSON
// defines it, and its value as the reply spells it.
type member struct {
	key   string
	value json.RawMessage
}

// membersOf returns the members of data, one JSON object, in their order, a key that is there
// twice too, and false when data is not one JSON object.
func membersOf(data []byte) ([]member, bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if open, err := dec.Token(); err != nil || open != json.Delim('{') {
		return nil, false
	}
	var members []member
	for dec.More() {
		token, err := dec.Token()
		var value json.RawMessage
		if err != nil || dec.Decode(&value) != nil {
			return nil, false
		}
		// The token of a key of an object that Token returns without an error is a string.
		key, _ := token.(string)
		members = append(members, member{key: key, value: value})
	}
	// More is false, so the next token is the } that ends the object, or an error.
	if _, err := dec.Token(); err != nil {
		return nil, false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, false
	}
	return members, true
}

// fieldOf returns the value of the one member of members whose key is name, spelled so, and false
// when no member or more than one has the key name. A key that differs from name only in case,
// such as Allow for allow, which encoding/json would read as name, and a second key name, of which
// encoding/json would keep the last, make the object ambiguous, so fieldOf returns false for both.
func fieldOf(members []member, name string) (json.RawMessage, bool) {
	var value json.RawMessage
	found := 0
	for _, m := range members {
		switch {
		case m.key == name:
			value, found = m.value, found+1
		case strings.EqualFold(m.key, name):
			return nil, false
		}
	}
	return value, found == 1
}

// boolOf returns the boolean that value, a JSON value as a reply spells it, is, and false when
// value is not the literal true or false.
func boolOf(value json.RawMessage) (allowed, ok bool) {
	switch string(value) {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return false, false
	}
}

// readDecision returns the decision that reply, the reply in 200-299 to a check of op, holds: the
// value of its one key allow, as allowOf reads it, which must be true or false. Any other reply
// is an Error that matches ErrMalformedDecision. Fields other than allow are ignored.
func readDecision(op rest.Op, reply transport.Reply) (bool, error) {
	allow, ok := allowOf(reply.Body)
	allowed, isBool := boolOf(allow)
	if !ok || !isBool {
		return false, opCall(op).malformedDecision(reply.Status, "the reply is not a JSON "+
			"object with one key allow whose value is true or false")
	}
	return allowed, nil
}

// readDecisions returns the decisions that reply, the reply in 200-299 to n checks of op, holds,
// in order: a JSON object whose one key allow, as allowOf reads it, is a list with a decision for
// each check, each a JSON object whose one key allow is true or false. Any other reply is an
// Error that matches ErrMalformedDecision; an allow that is null holds no decisions, and the Error
// of a reply with no decisions has the hint about a PDP container older than 0.9.0. Fields other
// than allow are ignored.
func readDecisions(op rest.Op, reply transport.Reply, n int) ([]bool, error) {
	failed := opCall(op)
	allow, ok := allowOf(reply.Body)
	var items []json.RawMessage
	if !ok || wire.Decode(allow, &items) != nil {
		return nil, failed.malformedDecision(reply.Status, "the reply is not a JSON object "+
			"with one key allow whose value is a list of decisions, each a JSON object with one "+
			"key allow whose value is true or false")
	}
	if len(items) != n {
		e := failed.malformedDecision(reply.Status, "the number of decisions in the reply, "+
			strconv.Itoa(len(items))+", is not the number of checks, "+strconv.Itoa(n))
		if len(items) == 0 {
			e.Hint = hintNoDecisions
		}
		return nil, e
	}
	allowed := make([]bool, n)
	for i, item := range items {
		value, ok := allowOf(item)
		decision, isBool := boolOf(value)
		if !ok || !isBool {
			return nil, failed.malformedDecision(reply.Status, "decision "+strconv.Itoa(i+1)+
				" of the reply is not a JSON object with one key allow whose value is true or "+
				"false")
		}
		allowed[i] = decision
	}
	return allowed, nil
}

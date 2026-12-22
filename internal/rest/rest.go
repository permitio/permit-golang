// Package rest holds the registry of the operations that the SDK sends to the Permit API and the
// PDP. An [Op] holds what the SDK knows about one operation: the ID that the API's spec gives it,
// its method and route, and the facts that the transport and the checks before a request read,
// such as whether a retry may send it again. One table holds them all, so that no fact is kept
// in a list of its own that could fall out of step with the others.
//
// A permit.Client holds a [*Registry], [Default] in production. The registry of a test client
// also holds test-only operations, whose routes start with [TestPrefix]; Default never holds
// one, so none reaches an application.
package rest

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/permitio/permit-golang/v2/internal/testhook"
	"github.com/permitio/permit-golang/v2/internal/wire"
)

// TestPrefix starts the route of every test-only operation, and of no operation of the SDK.
const TestPrefix = testhook.TestPrefix

// The prefixes of the routes of the facts API: that of the Permit API, and the mount of the PDP
// container that serves the same routes on the environment of its own API key.
const (
	apiFactsPrefix = "/v2/facts/{proj_id}/{env_id}/"
	pdpFactsPrefix = "/facts/"
)

// KeyLevel is the level of the API key that an operation needs, as the SDK documents it. A key of
// a wider level may call most operations too, but the login of Permit Elements needs an
// environment key; and the API also accepts a narrower key on a few operations, as their
// documentation says.
type KeyLevel int

const (
	// The zero KeyLevel is no level, so that an Op that does not set one is not valid.
	_ KeyLevel = iota

	// EnvironmentLevel is a key of the operation's environment, or a wider one.
	EnvironmentLevel

	// ProjectLevel is a key of the operation's project, or of its organization.
	ProjectLevel

	// OrganizationLevel is a key of the organization.
	OrganizationLevel
)

// Op is one operation of the Permit API or the PDP that the SDK sends.
type Op struct {
	// ID is the operationId of the operation in the API's spec, such as get_user, and its op in
	// tools/specs/coverage.yaml.
	ID string

	// Method is the HTTP method, such as GET.
	Method string

	// Route is the path of the operation in the API's spec, a route template such as
	// /v2/facts/{proj_id}/{env_id}/users/{user_id}, which wire.Path fills in.
	Route string

	// Idempotent says that sending the request twice does what sending it once does, so that a
	// retry may send it again after a 500, 502, 503 or 504 reply or a request without a complete
	// reply, and after a 409 to an attempt after the first: the GET and DELETE operations, a PUT or
	// a PATCH that sets the same state again, the PDP's decisions and lists, which change nothing,
	// and the writes that the API accepts again once they are done, such as the assignment of a
	// role.
	Idempotent bool

	// Facts says that the operation is one of the facts API, /v2/facts/{proj_id}/{env_id}/...,
	// that the PDP container also serves under /facts, so that facts can go through it. Its
	// Route starts with /v2/facts/{proj_id}/{env_id}/, after TestPrefix for a test-only
	// operation, and ViaPDP gives the operation as the container serves it.
	Facts bool

	// WaitsForSync says that the PDP container holds its answer until the change reaches its
	// policy, for at most the wait that the request asks for, or its own default without one.
	// Only a Facts operation can wait.
	WaitsForSync bool

	// ContainerOnly says that only the PDP container serves the operation, and the cloud PDP
	// answers 404 with an empty body.
	ContainerOnly bool

	// KeyLevel is the level of the API key that the operation needs.
	KeyLevel KeyLevel

	// DeleteSelf says that the operation is a DELETE whose path names the object it deletes, so
	// that a 404 means that the object is gone already. A removal whose body names what it
	// removes, such as a role assignment, is not one: there, a 404 can mean a mistyped key. Only
	// a call that reads no reply returns nil for the 404, so an operation with a ResponseModel
	// cannot have it.
	DeleteSelf bool

	// NoRetry says that the request is never sent twice, not even after a 429, as a second
	// request would undo or repeat what the first did, such as rotating an API key.
	NoRetry bool

	// RetryConflict says that a 409 reply means that a concurrent request created the object
	// that the request creates or replaces first, and that the API changed nothing, so that a
	// retry may send the request again after a 409 to the first attempt too, which then replaces
	// that object: the PUT of a user. Only an Idempotent operation can have it.
	RetryConflict bool

	// SensitiveBodyFields are the fields of the operation's bodies, other than its
	// ReplyCredentials, that hold a credential; their values are replaced in the bodies of its
	// error replies, and never join the client's redact.Set. redact.Scrub replaces the values of a
	// key that holds a credential word, such as token or webhook_secret, by itself, so a field
	// needs to be listed only when its name holds none, such as the redirect_url of a login of
	// Permit Elements. The registry keeps its own copy; callers must not change it.
	SensitiveBodyFields []string

	// ReplyCredentials are the fields of a reply of the operation in 200-299 that hold a
	// credential of the account that the server issued or keeps, such as the secret of an API
	// key: a models.Secret of its ResponseModel, or a field that the ResponseModel leaves out so
	// that the SDK never reads the credential, such as the client_secret of the list of the PDP
	// configs. Their values, every string inside them at any depth, join the client's
	// redact.Set, which keeps them out of the client's later errors and log lines for the life of
	// the client, and are replaced in the bodies of its error replies, as those of
	// SensitiveBodyFields are. No other value of a reply joins the Set, also one under a key that
	// names a credential, such as the attribute password of a user, so that the Set does not grow
	// with the data that the client reads; an operation whose reply holds the credentials of a
	// user, such as a login of Permit Elements, names none. Only an operation with a
	// ResponseModel names them. The registry keeps its own copy; callers must not change it.
	ReplyCredentials []string

	// MaxPerPage is the largest per_page that a list operation accepts, or 0 for an operation
	// that is not a list.
	MaxPerPage int

	// CountsUnlisted says that the total_count of a reply of the list counts items that the
	// API leaves off its pages after it cut them, such as the operation approvals that the
	// user of a login may not review, so that a page inside the count can hold fewer items
	// than it asked for, or none. Only a list, an operation with a MaxPerPage, can have it.
	CountsUnlisted bool

	// RequestModel is the name of the type of package models that the request body holds, such
	// as UserCreate, or of the root package for an operation of the PDP, such as CheckRequest; []
	// and the name, such as []CheckRequest, when the body is a JSON array of the type; or empty
	// when the request has no body.
	RequestModel string

	// ResponseModel is the name of the type of package models that the reply body holds, such
	// as UserRead, or the items of a list, an operation with a MaxPerPage; [] and the name, such
	// as []ConditionSetRuleRead, when the reply of an operation that is not a list is a JSON
	// array of the type; or empty when the SDK reads no model from the reply, such as an
	// operation of the PDP, whose reply the SDK reads itself.
	ResponseModel string
}

// methods are the HTTP methods that an operation can have.
var methods = []string{
	http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
}

// opID matches an operationId: a letter or an underscore, then letters, digits and underscores.
var opID = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// check returns an error that says what is wrong with op, or nil when op is valid.
func (op Op) check() error {
	if !opID.MatchString(op.ID) {
		return fmt.Errorf("the ID %q is not an operationId, such as get_user", op.ID)
	}
	if !slices.Contains(methods, op.Method) {
		return fmt.Errorf("the method %q is not one of %s", op.Method, strings.Join(methods, ", "))
	}
	if _, err := wire.Placeholders(op.Route); err != nil {
		return err
	}
	if op.KeyLevel < EnvironmentLevel || op.KeyLevel > OrganizationLevel {
		return fmt.Errorf("the key level %d is not EnvironmentLevel, ProjectLevel or "+
			"OrganizationLevel", op.KeyLevel)
	}
	if op.MaxPerPage < 0 {
		return fmt.Errorf("MaxPerPage is %d; give the largest per_page of a list, or 0",
			op.MaxPerPage)
	}
	if op.CountsUnlisted && op.MaxPerPage == 0 {
		return errors.New("CountsUnlisted is set without MaxPerPage; only a list has pages")
	}
	if op.DeleteSelf && op.Method != http.MethodDelete {
		return fmt.Errorf("DeleteSelf is set on a %s; only a DELETE deletes its object", op.Method)
	}
	if op.DeleteSelf && op.ResponseModel != "" {
		return fmt.Errorf("DeleteSelf is set with the ResponseModel %s; only a call that reads no "+
			"reply returns nil for a 404", op.ResponseModel)
	}
	if op.WaitsForSync && !op.Facts {
		return errors.New("WaitsForSync is set without Facts; only a facts operation waits")
	}
	if _, _, ok := factsRoute(op.Route); op.Facts && !ok {
		return fmt.Errorf("the route %s has Facts set and does not start with %s; only a "+
			"route of the facts API goes through the PDP container", op.Route, apiFactsPrefix)
	}
	if op.RetryConflict && !op.Idempotent {
		return errors.New("RetryConflict is set without Idempotent; only a request that does " +
			"the same when sent twice is sent again after a 409")
	}
	if op.NoRetry && op.Idempotent {
		return errors.New("NoRetry and Idempotent are both set; an operation that is never sent " +
			"twice is not retried")
	}
	if len(op.ReplyCredentials) > 0 && op.ResponseModel == "" {
		return fmt.Errorf("ReplyCredentials %q are set without a ResponseModel; only a reply "+
			"that holds a model of the SDK holds a credential that the client keeps",
			op.ReplyCredentials)
	}
	if slices.ContainsFunc(op.ReplyCredentials, isBlankField) {
		return fmt.Errorf("ReplyCredentials %q hold a field that is empty or only - and _; "+
			"name each field of the reply that holds a credential", op.ReplyCredentials)
	}
	return nil
}

// isBlankField reports whether field is empty or holds only '-' and '_', which redact.Set.AddFields
// drops, so that it names no key of a reply.
func isBlankField(field string) bool {
	return strings.Trim(field, "-_") == ""
}

// ViaPDP returns op as the PDP container serves it when op is a Facts operation: its Route under
// /facts in place of /v2/facts/{proj_id}/{env_id}, as the container acts on the environment of
// its own API key, after TestPrefix for a test-only operation, and ContainerOnly set, as the
// cloud PDP does not serve /facts. It returns any other operation as it is.
func (op Op) ViaPDP() Op {
	head, tail, ok := factsRoute(op.Route)
	if !op.Facts || !ok {
		return op
	}
	op.Route = head + pdpFactsPrefix + tail
	op.ContainerOnly = true
	return op
}

// factsRoute splits route at the prefix of the facts API, /v2/facts/{proj_id}/{env_id}/, into
// head, what comes before it, empty or TestPrefix without its slash, and tail, what follows it.
// It returns false when route does not start with the prefix, after TestPrefix for a test-only
// route, or has nothing after it.
func factsRoute(route string) (head, tail string, ok bool) {
	head = strings.TrimSuffix(TestPrefix, "/")
	rest, isTest := strings.CutPrefix(route, head)
	if !isTest {
		head, rest = "", route
	}
	tail, ok = strings.CutPrefix(rest, apiFactsPrefix)
	return head, tail, ok && tail != ""
}

// Registry holds operations by their IDs. It does not change once built, so it is safe for
// concurrent use.
type Registry struct {
	ops map[string]Op
}

// defaultRegistry is the registry that Default returns. Building it panics at package init when
// defaultOps holds an operation that is not valid, naming the operation and why, so that the
// tests of every package that imports this one fail at once.
var defaultRegistry = mustRegistry(defaultOps)

// Default returns the registry of the SDK's operations, which every Client that permit.New builds
// holds. It holds no test-only operation.
func Default() *Registry {
	return defaultRegistry
}

// mustRegistry returns the registry of ops, and panics when newRegistry rejects them.
func mustRegistry(ops []Op) *Registry {
	r, err := newRegistry(ops)
	if err != nil {
		panic(err)
	}
	return r
}

// newRegistry returns a registry of ops, or an error that names the first op that is not valid,
// whose ID another op has too, or whose route starts with TestPrefix.
func newRegistry(ops []Op) (*Registry, error) {
	r := &Registry{ops: make(map[string]Op, len(ops))}
	for _, op := range ops {
		if strings.HasPrefix(op.Route, TestPrefix) {
			return nil, fmt.Errorf("rest: the operation %s: the route %s starts with %s, which "+
				"only a test-only operation may use", op.ID, op.Route, TestPrefix)
		}
		if err := r.add(op); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// WithTestOps returns a new registry that holds the operations of r and ops, the test-only
// operations of a test, and leaves r as it is. It returns an error that names the first op that
// is not valid, whose route does not start with TestPrefix, or whose ID is in r or another op
// has too.
func (r *Registry) WithTestOps(ops ...Op) (*Registry, error) {
	t := &Registry{ops: map[string]Op{}}
	maps.Copy(t.ops, r.ops)
	for _, op := range ops {
		if !strings.HasPrefix(op.Route, TestPrefix) {
			return nil, fmt.Errorf("rest: the test-only operation %s: the route %s does not "+
				"start with %s", op.ID, op.Route, TestPrefix)
		}
		if err := t.add(op); err != nil {
			return nil, err
		}
	}
	return t, nil
}

// add adds op to r, with a copy of its SensitiveBodyFields and of its ReplyCredentials, or returns
// an error when op is not valid or r holds its ID already.
func (r *Registry) add(op Op) error {
	if err := op.check(); err != nil {
		return fmt.Errorf("rest: the operation %q: %w", op.ID, err)
	}
	if _, ok := r.ops[op.ID]; ok {
		return fmt.Errorf("rest: the operation %s is registered already; give each operation "+
			"its own ID", op.ID)
	}
	op.SensitiveBodyFields = slices.Clone(op.SensitiveBodyFields)
	op.ReplyCredentials = slices.Clone(op.ReplyCredentials)
	r.ops[op.ID] = op
	return nil
}

// Op returns the operation with the ID id, and false when r holds none.
func (r *Registry) Op(id string) (Op, bool) {
	op, ok := r.ops[id]
	return op, ok
}

// Ops returns the operations of r, sorted by ID.
func (r *Registry) Ops() []Op {
	ops := slices.Collect(maps.Values(r.ops))
	slices.SortFunc(ops, func(a, b Op) int { return strings.Compare(a.ID, b.ID) })
	return ops
}

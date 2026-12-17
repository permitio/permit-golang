package permit

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/permitio/permit-golang/v2/internal/scope"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// opGetAPIKeyScope is the ID of the operation that returns the scope of the client's API key.
const opGetAPIKeyScope = "get_api_key_scope" //nolint:gosec // G101: an operation ID, no credential

// Scope is the project and the environment that the calls of a [Client] act on, each a key or an
// ID: those that [WithScope] gives, or else those of the client's API key, which [Client.Scope]
// looks up.
type Scope struct {
	// Project is the key or the ID of the project, or empty when the client acts on no project,
	// as with an organization-level API key and without WithScope.
	Project string

	// Environment is the key or the ID of the environment, or empty when the client acts on no
	// environment, as with an organization-level or a project-level API key and without
	// WithScope, or with WithScope and an empty environment.
	Environment string
}

// Scope returns the project and the environment that the client's calls act on. With
// [WithScope], it returns what the option gives and sends no request. Without it, the client
// looks up the scope of its API key with one request, GET /v2/api-key/scope, which Scope or the
// first call that needs the scope sends; the calls that need the scope meanwhile wait for that
// request, and the client keeps the scope for its life. A lookup that fails is not kept, so the
// next call that needs the scope looks it up again. Call Scope after [New] to check the API key
// and its scope at once, rather than with the first call that needs them.
//
// Any API key may call it, an environment-level API key too. The scope of an organization-level
// key has no project and no environment, and that of a project-level key has no environment.
//
// Scope returns the error of a lookup that failed as the API answered it: an [Error] with the
// reply's status, code and body, which matches a sentinel such as [ErrUnauthorized],
// [ErrForbidden] or, after the retries that [WithRetry] allows, [ErrRateLimited]. When ctx ends
// while Scope waits, it returns an Error that matches the error of ctx, such as
// [context.Canceled], at once. The lookup runs on for the other calls that wait for it, bounded by
// the timeout of the client's calls to the API, [WithAPITimeout], and not by the deadline of ctx.
// After [Client.Close], Scope returns an error that matches [ErrClosed].
func (c *Client) Scope(ctx context.Context) (Scope, error) {
	if err := c.checkOpen(); err != nil {
		return Scope{}, err
	}
	s, err := c.scope.Get(ctx)
	if err == nil {
		return Scope(s), nil
	}
	if _, ok := errors.AsType[*Error](err); ok || errors.Is(err, ErrClosed) {
		return Scope{}, err
	}
	// Any other error is that of ctx, which ended while the call waited for the lookup.
	op, _ := c.registry.Op(opGetAPIKeyScope)
	return Scope{}, opCall(op).transportError(err, c.secrets)
}

// WithScope returns a Client whose calls to the Permit API act on another project and
// environment, each by its key or its ID, as [WithScope] gives them to [New], such as
// client.WithScope("my-project", "staging"). It leaves c as it is, so a goroutine may call it
// while others make calls of c. [Client.Scope] of the new Client returns the scope given and
// sends no request. Give an empty environment for a Client that acts on a project only.
//
// The scope does not reach the calls to the PDP, which go to the PDP URL of c as they do from c:
// the decisions, such as [Client.Check], which the PDP decides on the policy of the environment
// of the API key, and, with [WithFactsViaPDP], the calls of the facts API, such as
// [UsersService.Sync], which the PDP container sends on to the environment of its own API key.
// Such a write lands in that environment, not in the scope given, and returns no error. For the
// decisions or the facts of another environment, use a Client from New with the API key of that
// environment and the URL of a PDP that serves it.
//
// The Client it returns shares everything else with c: the API key, the URLs, the other settings
// of New, the *http.Client with the connections that it keeps open, the logger, and the
// credentials that the clients replace in their errors and log lines, as [WithLogger] describes,
// so a credential that a call of one of them returns is replaced in those of the other too.
// WithScope sends no request: it does not check that the API key may act on the scope, and a
// call outside the scope of the key returns the API's error. For an environment that the key is
// not of, the API answers as for one that does not exist, with an error that matches
// [ErrNotFound].
//
// The Client that New built owns the connections. Its [Client.Close] closes them, and ends the
// calls of every Client that WithScope returned from it, or from such a Client, which then fail
// with an error that matches [ErrClosed]. Close of a Client that WithScope returned ends its own
// calls only, and leaves the connections open; it holds nothing else to release, so calling it
// is optional.
//
// WithScope returns an error that matches [ErrInvalidConfig], and no Client, for a scope that
// the option WithScope rejects: an environment without a project, an empty project, and a
// project or an environment that is . or .., or that holds a /, a ?, a #, a %, a backslash or an
// ASCII control character; the error names Client.WithScope. After Close of c, or of the Client
// that New built and that c comes from, it returns an error that matches ErrClosed.
func (c *Client) WithScope(project, environment string) (*Client, error) {
	if err := c.checkOpen(); err != nil {
		return nil, err
	}
	if err := checkScope("Client.WithScope", project, environment); err != nil {
		return nil, err
	}
	owner := c.owner
	if owner == nil {
		owner = c
	}
	d := &Client{
		apiKey:      c.apiKey,
		apiURL:      c.apiURL,
		pdpURL:      c.pdpURL,
		apiTimeout:  c.apiTimeout,
		pdpTimeout:  c.pdpTimeout,
		syncWait:    c.syncWait,
		secrets:     c.secrets,
		httpClient:  c.httpClient,
		owner:       owner,
		sender:      c.sender,
		retry:       c.retry,
		logger:      c.logger,
		registry:    c.registry,
		scope:       scope.Known(scope.Scope{Project: project, Environment: environment}),
		factsViaPDP: c.factsViaPDP,

		defaultTenant: c.defaultTenant,
	}
	d.attachServices()
	return d, nil
}

// lookupScope looks up the scope of the client's API key, for the client's scope.Resolver. It
// returns the error of the request, or ErrClosed when the client is closed, as Close ends the
// lookup.
func (c *Client) lookupScope(ctx context.Context) (scope.Scope, error) {
	read, err := do[models.APIKeyScopeRead](ctx, c,
		request{op: opGetAPIKeyScope, target: apiTarget})
	if err != nil && c.checkOpen() != nil {
		return scope.Scope{}, ErrClosed
	}
	if err != nil {
		return scope.Scope{}, err
	}
	return scope.Scope{Project: read.ProjectID, Environment: read.EnvironmentID}, nil
}

// scopeFor returns the project and the environment that a call of the operation id acts on, for
// the {proj_id} and {env_id} of its route, as the route needs them: both for a route with
// {env_id}; the project, and no environment, for a route with {proj_id} and no {env_id}; and
// none for a route with neither, such as one of the organization, which looks nothing up. The
// KeyLevel of the operation, the narrowest key that may call it, plays no part. It gets the
// scope as Client.Scope does, and returns its errors. When the scope lacks what the route needs,
// it returns an error that matches ErrInvalidConfig and names the operation, the part that is
// missing and WithScope, so that the call sends no request for the operation.
func (c *Client) scopeFor(ctx context.Context, id string) (project, environment string,
	err error,
) {
	op, ok := c.registry.Op(id)
	if !ok {
		return "", "", fmt.Errorf("permit: the operation %s is not in the client's operation "+
			"registry", id)
	}
	placeholders, err := wire.Placeholders(op.Route)
	if err != nil {
		return "", "", fmt.Errorf("permit: %s: %w", op.ID, err)
	}
	needsEnvironment := slices.Contains(placeholders, "env_id")
	if !needsEnvironment && !slices.Contains(placeholders, "proj_id") {
		return "", "", nil
	}
	s, err := c.Scope(ctx)
	if err != nil {
		return "", "", err
	}
	if s.Project == "" {
		return "", "", &configError{setting: op.ID, rule: validate.ScopeProjectMissing}
	}
	if !needsEnvironment {
		return s.Project, "", nil
	}
	if s.Environment == "" {
		return "", "", &configError{setting: op.ID, rule: validate.ScopeEnvironmentMissing}
	}
	return s.Project, s.Environment, nil
}

// inScope returns r, a call of an operation whose route's placeholders start with {proj_id} and
// {env_id}, such as one of the schema of an environment, with the project and the environment of
// the client's scope before its params, which fill the placeholders after them. It gets the scope
// as scopeFor does, and returns its errors, so that the call sends no request for the operation.
func (c *Client) inScope(ctx context.Context, r request) (request, error) {
	project, environment, err := c.scopeFor(ctx, r.op)
	if err != nil {
		return request{}, err
	}
	r.params = append([]string{project, environment}, r.params...)
	return r, nil
}

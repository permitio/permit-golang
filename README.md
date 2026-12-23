# Go SDK for Permit.io

The Go client of [Permit.io](https://www.permit.io): it asks the policy decision point (PDP)
whether a user may do an action on a resource, and manages the policy and its data, such as
users, tenants, roles and resources, through the Permit API.

## Status

This is v2 of the SDK, the module `github.com/permitio/permit-golang/v2`.

If you use v1, the module `github.com/permitio/permit-golang`, stay on v1.4.0 until you move to
v2. It is the last v1 release, and v1 gets no fixes after it. See
[SECURITY.md](SECURITY.md), and [MIGRATION.md](MIGRATION.md) for the move to v2. An AI coding agent
can do most of that move with the skill in
[skills/permit-golang-v2-migration](skills/permit-golang-v2-migration/SKILL.md).

## Quick start

You need Go 1.26 or later, an API key of a Permit environment, and a PDP: by default the client
asks a PDP container at `http://localhost:7766`, as
[The PDP container and the cloud PDP](#the-pdp-container-and-the-cloud-pdp) says.

```sh
go get github.com/permitio/permit-golang/v2
```

This program creates the user alice in the environment of the API key, or updates her when she
exists, asks the PDP whether she may read the document doc-1 in the tenant tenant-a, and closes
the client:

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	// Without WithAPIKey, New reads the key from the environment variable PERMIT_API_KEY.
	client, err := permit.New(permit.WithAPIKey("permit_key_..."))
	if err != nil {
		return err
	}
	defer client.Close()

	synced, err := client.Users.Sync(ctx, models.UserCreate{
		Key:   "alice",
		Email: "alice@example.com",
	})
	if err != nil {
		return err
	}
	fmt.Println("created alice:", synced.Created)

	allowed, err := client.Check(ctx,
		permit.User{Key: "alice"},
		"read",
		permit.Resource{Type: "document", Key: "doc-1", Tenant: "tenant-a"},
	)
	if err != nil {
		return err
	}
	fmt.Println("alice may read doc-1:", allowed)
	return nil
}
```

`Check` returns `false` only when the PDP denies; a failure, such as a PDP that does not answer,
is an error. `client.BulkCheck` asks for many decisions in one request, and
`permit.FilterObjects` returns the values of a slice of your own type that the PDP allows; with
`permit.WithDecisionContext`, their checks share a context, which each check's own context is
merged over. A `Client` is safe for concurrent use: build one and share it.

## Configuration

`permit.New` takes options. A setting that no option gives comes from its environment variable,
when the variable is set and not empty, and else from its default. When options give the same
setting twice, the last one wins.

| Option | Environment variable | Default |
| --- | --- | --- |
| `WithAPIKey(key)` | `PERMIT_API_KEY` | None: `New` fails without a key. |
| `WithAPIURL(url)` | `PERMIT_API_URL` | `https://api.permit.io` |
| `WithPDPURL(url)` | `PERMIT_PDP_URL` | `http://localhost:7766` |
| `WithTimeout(d)` | | 30 seconds for a whole call, its retries included, as [Timeouts](#timeouts) says. |
| `WithAPITimeout(d)` | | The timeout of `WithTimeout`, for the calls to the Permit API and the facts through the PDP container. |
| `WithPDPTimeout(d)` | | The timeout of `WithTimeout`, for the other calls to the PDP, such as `Check`. |
| `WithRetry(policy)` | | Up to 3 retries, as [Retries](#retries) says. |
| `WithHTTPClient(c)` | | An `*http.Client` of the client's own. |
| `WithLogger(logger)` | | None: the client logs nothing. |
| `WithTLSConfig(config)` | | The system's TLS settings, as [Trusted certificates](#trusted-certificates) says. |
| `WithScope(project, environment)` | | The scope of the API key, as [API key levels](#api-key-levels) says. |
| `WithFactsViaPDP()` | | Facts go to the Permit API, as [Facts through the PDP container](#facts-through-the-pdp-container) says. |
| `WithWaitForSync(d, opts...)` | | None: the container waits its own default, as [Facts through the PDP container](#facts-through-the-pdp-container) says. |
| `WithDefaultTenant(tenant)`, `WithoutDefaultTenant()` | | The tenant `default`, as [The default tenant](#the-default-tenant) says. |

A URL uses `http` or `https` and has a host, and has no user name or password, query or fragment.
A path after the host, such as `/permit` in `https://proxy.example.com/permit`, is kept and
starts every route.

`New` sends no request. It returns an error that matches `permit.ErrInvalidConfig`, and no client,
when the configuration breaks a rule, such as a URL without `http://` or `https://`; the error
names the option or the environment variable, and never holds the API key. A client prints its
settings with `[REDACTED]` in place of the key:

```go
package main

import (
	"fmt"
	"log"
	"time"

	"github.com/permitio/permit-golang/v2"
)

func main() {
	client, err := permit.New(
		permit.WithAPIKey("permit_key_..."),
		permit.WithPDPURL("http://localhost:7766"),
		permit.WithTimeout(10*time.Second),
		permit.WithRetry(permit.RetryPolicy{MaxRetries: 5, MaxBackoff: 2 * time.Second}),
	)
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()

	fmt.Println(client)
}
```

## Which URL each call uses

The client sends each call to one of two servers: the Permit API, at the API URL, by default
`https://api.permit.io`, or the PDP, at the PDP URL, by default `http://localhost:7766`. The
decisions, such as `client.Check`, go to the PDP; the services, such as `client.Users`, go to the
API, and the calls of the facts API go to the PDP container instead with `WithFactsViaPDP`. The
documentation of each method on
[pkg.go.dev](https://pkg.go.dev/github.com/permitio/permit-golang/v2) names its route.

<!-- table servers -->

| Call | URL |
| --- | --- |
| `client.AllTenantsCheck` | PDP URL |
| `client.AuthZEN.*` | PDP URL |
| `client.AuthorizedUsers` | PDP URL |
| `client.BulkCheck` | PDP URL |
| `client.Check` | PDP URL |
| `client.CheckURL` | PDP URL |
| `client.LocalRoleAssignments` | PDP URL |
| `client.LocalRoleAssignmentsAll` | PDP URL |
| `client.UserPermissions` | PDP URL |
| `client.UserTenants` | PDP URL |
| `permit.FilterObjects` | PDP URL |
| `client.APIKeys.*` | API URL |
| `client.AccessRequests.*` | API URL |
| `client.AuditLogs.*` | API URL |
| `client.ConditionSetRules.*` | API URL |
| `client.ConditionSets.*` | API URL |
| `client.Elements.*` | API URL |
| `client.ElementsConfigs.*` | API URL |
| `client.Environments.*` | API URL |
| `client.Groups.*` | API URL |
| `client.ImplicitGrants.*` | API URL |
| `client.PDPs.*` | API URL |
| `client.PolicyGuards.*` | API URL |
| `client.Projects.*` | API URL |
| `client.ProxyConfigs.*` | API URL |
| `client.ResourceActionGroups.*` | API URL |
| `client.ResourceActions.*` | API URL |
| `client.ResourceAttributes.*` | API URL |
| `client.ResourceRelations.*` | API URL |
| `client.ResourceRoles.*` | API URL |
| `client.Resources.*` | API URL |
| `client.Roles.*` | API URL |
| `client.Scope` | API URL |
| `client.UserAttributes.*` | API URL |
| `client.UserInvites.*` | API URL |
| `client.RelationshipTuples.*` | API URL, or PDP URL with `WithFactsViaPDP` |
| `client.ResourceInstances.*` | API URL, or PDP URL with `WithFactsViaPDP` |
| `client.RoleAssignments.*` | API URL, or PDP URL with `WithFactsViaPDP` |
| `client.Tenants.*` | API URL, or PDP URL with `WithFactsViaPDP` |
| `client.Users.*` | API URL, or PDP URL with `WithFactsViaPDP` |

<!-- end table -->

## Trusted certificates

The client checks the certificate of each server that it connects to over `https`, the Permit API
and the PDP, against the certificate authorities that the system trusts. To trust another
authority, such as the private authority of a proxy in front of the Permit API or of a PDP that
serves `https`, give `WithTLSConfig` a `*tls.Config` whose `RootCAs` holds it. The configuration
applies to every connection of the client, and `New` keeps a copy of it. The rest of the client's
own `*http.Client` stays as the [configuration](#configuration) describes it: it attempts HTTP/2,
uses the proxy that the environment names, and `client.Close` closes its connections.

```go
package main

import (
	"crypto/tls"
	"crypto/x509"
	"log"
	"os"

	"github.com/permitio/permit-golang/v2"
)

func main() {
	pem, err := os.ReadFile("private-ca.pem")
	if err != nil {
		log.Fatal(err)
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		log.Fatal(err)
	}
	if !roots.AppendCertsFromPEM(pem) {
		log.Fatal("private-ca.pem holds no certificate")
	}
	client, err := permit.New(
		permit.WithAPIKey("permit_key_..."),
		permit.WithPDPURL("https://pdp.example.com:7766"),
		permit.WithTLSConfig(&tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}),
	)
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()
}
```

`New` returns an error that matches `permit.ErrInvalidConfig` for a configuration whose
`InsecureSkipVerify` is true, which would accept the certificate of any server: add the authority
to `RootCAs` instead. It does the same with `WithHTTPClient`, whose `*http.Client` the client uses
as it is: set the TLS configuration on the transport of that `*http.Client` instead. A URL that
uses `http://`, such as the default PDP URL, opens no TLS connection.

## The PDP container and the cloud PDP

The PDP decides with the policy and the facts of one environment, which it syncs from Permit. It
runs in one of two ways:

- The PDP container runs next to your application: the image `permitio/pdp-v2`, which serves on
  port 7000, and reads the API key of its environment from the environment variable
  `PDP_API_KEY` and the URL of the Permit API from `PDP_CONTROL_PLANE`. With the key in
  `PDP_API_KEY`, this runs it on the port of the default PDP URL, `http://localhost:7766`, as the
  end-to-end tests of this repository do:

  ```sh
  docker run --detach --publish 127.0.0.1:7766:7000 --env PDP_API_KEY \
    --env PDP_CONTROL_PLANE=https://api.permit.io permitio/pdp-v2:<version>
  ```

- The cloud PDP is run by Permit: give its URL, `https://cloudpdp.api.permit.io`, to
  `WithPDPURL` or `PERMIT_PDP_URL`.

Both serve the calls that the table above sends to the PDP URL, such as `client.Check` and
`client.BulkCheck`, but for those below, which only the PDP container serves. The cloud PDP
answers each of them with status 404 and an empty body, which the call returns as an error that
matches `permit.ErrContainerPDPOnly`, not `permit.ErrNotFound`:

<!-- table container-only -->

| Call | Route |
| --- | --- |
| `client.AllTenantsCheck` | `POST /allowed/all-tenants` |
| `client.CheckURL` | `POST /allowed_url` |
| `client.LocalRoleAssignments` | `GET /local/role_assignments` |
| `client.LocalRoleAssignmentsAll` | `GET /local/role_assignments` |

<!-- end table -->

With `WithFactsViaPDP`, the calls of the facts API go to the PDP too, and only the PDP container
serves them.

At the time of this release, the cloud PDP does not evaluate attribute-based rules, those of user
sets and resource sets: it denies a check that only such a rule allows, and leaves what only such a
rule grants out of `client.UserPermissions` and `client.AuthorizedUsers`, without an error. Use the
PDP container for a policy with such rules.

## The default tenant

A decision about a `permit.Resource` without a `Tenant` is sent with the client's default
tenant, `default`, the key of the default tenant of an environment, as the other SDKs of Permit
send it. `client.Check`, `client.BulkCheck`, `permit.FilterObjects`, `client.AllTenantsCheck`
and `client.AuthorizedUsers` send it for such a resource, and `client.CheckURL` for an empty
tenant; a resource with a `Tenant` keeps its own.

- `permit.WithDefaultTenant("tenant-a")` sends the tenant `tenant-a` in place of `default`, for
  an application whose users all work in one tenant. An empty tenant is an error that matches
  `permit.ErrInvalidConfig`.
- `permit.WithoutDefaultTenant()` sends such a resource without a tenant, and the PDP decides it
  as its policy decides a resource without a tenant. The PDPs differ there: with the policy that
  Permit generates, the PDP container gives the user no role of a tenant for such a resource, and
  the cloud PDP decides it in the tenant default, as without the option. Give
  `client.AuthorizedUsers` a resource with a `Tenant` then: at the time of this release, both PDPs
  answer it without one with no users, and no error. `client.CheckURL` needs a tenant too: an empty
  one is an error that matches `permit.ErrInvalidConfig`, and sends no request.

The SDK sends the tenant only as the tenant of the resource. Some other SDKs of Permit copy it
into the resource's context too; the PDPs and the policies that Permit generates read the tenant
of a resource and not its context, so this SDK leaves the copy out. A policy of your own in the
PDP container that reads the tenant from the context gets it when you set it in `Resource.Context`.

## The AuthZEN API

`client.AuthZEN` asks the PDP for decisions in the AuthZEN API, the Authorization API 1.0 of the
OpenID AuthZEN working group, for an application that already speaks AuthZEN. It asks the same
policy as `client.Check`. The PDP container and the cloud PDP both serve it, at the PDP URL, and
each call needs an environment-level API key, but for `Metadata` of the cloud PDP, which needs none.

| Method | Route | Returns |
| --- | --- | --- |
| `Evaluation` | `POST /access/v1/evaluation` | the decision of one evaluation |
| `Evaluations` | `POST /access/v1/evaluations` | the decisions of a batch, in order |
| `SearchSubjects`, `SearchSubjectsAll` | `POST /access/v1/search/subject` | the subjects that may do the action on the resource |
| `SearchResources`, `SearchResourcesAll` | `POST /access/v1/search/resource` | the resources on which the subject may do the action |
| `SearchActions`, `SearchActionsAll` | `POST /access/v1/search/action` | the actions that the subject may do on the resource |
| `Metadata` | `GET /.well-known/authzen-configuration` | the URLs of the API that the PDP gives |

The PDP decides for the user whose key is the ID of the subject; the subject's properties
`first_name`, `last_name` and `email` are the user's, and its other properties are the user's
attributes. The ID of a resource is the key of the resource instance, its property `tenant` is
the key of its tenant, and its other properties are its attributes. The SDK sends each request as
it is given: it adds no tenant, and `permit.WithDefaultTenant` does not apply, so give the tenant
in the resource's property `tenant`. A resource without it is decided as
`permit.WithoutDefaultTenant` says, and the two PDPs differ there; a search of subjects finds none
for it in either.

An evaluation of `Evaluations` without a subject, a resource or an action takes that of the
batch. At the time of this release, both PDPs merge the context of an evaluation over that of the
batch, key by key. The batch's `Options` are sent as they are given; AuthZEN defines
`evaluations_semantic`, whose values are the constants of `permit.AuthZENSemantic`. With
`deny_on_first_deny` or `permit_on_first_permit`, a PDP may stop at the first decision that
settles the batch, so the reply may hold fewer decisions than the batch has evaluations. A reply
with fewer decisions ends with the decision that stopped the batch, or the call returns an error
that matches `permit.ErrMalformedDecision`. At the time of this release, the PDP container and the
cloud PDP read no option, and decide every evaluation.

A search returns a page, a `*permit.AuthZENPage`: its results in `Results`, and in `NextToken`
the token of the next page, or the empty string after the last one. The request's `Page`, a
`*permit.AuthZENPageRequest`, asks for a page by the token and the number of results; nil asks for
the first. The `All` methods return an iterator, as the other `All` methods do, which follows the
tokens and stops after a page without one, and yields an error for a token that it sent already.
At the time of this release, the PDP container and the cloud PDP answer each search on one page,
without a next token, and read neither the token nor the number of results of the request.

At the time of this release, a search of subjects in the PDP container finds the users whom a role
allows. It finds a user whom only an attribute-based rule allows only when the request's `Context`
holds the key `enable_abac_authorized_users` with the value `true`. Permit leaves the key off by
default, as it makes the PDP do much more work. The cloud PDP never finds such a user. Both PDPs
find users, whatever the type of the request's subject.

At the time of this release, both PDPs answer the searches of resources and of actions from the
roles of the subject on resource instances. A search of resources returns every instance of the
type on which the subject has a role, whatever the action of the request, so ask `Evaluation` or
`Evaluations` about a result before the application acts on it. A search of actions returns the
permissions that those roles grant, each named `<type>:<action>`, such as `document:read`; the
text after the colon is the action's key. With an ID in its resource, it returns those of the
roles on that instance. Neither search finds what a role of the subject in a tenant grants. For the
PDP container, leave the property `tenant` out of the resource of these two searches: with it, the
container does not find what the cloud PDP finds.

The handlers of the AuthZEN API answer an error with a text body rather than JSON: the
`*permit.Error` holds the text in `Body`, and its `Detail` is empty. A reply that a PDP gives
before the request reaches them has the body of its other routes. A reply in 200-299 that does
not hold what the call reads is an error that matches `permit.ErrMalformedDecision`, as for the
other decisions.

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/permitio/permit-golang/v2"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	client, err := permit.New(permit.WithAPIKey("permit_key_..."))
	if err != nil {
		return err
	}
	defer client.Close()

	report := permit.AuthZENResource{
		Type: "document", ID: "2026-report", Properties: map[string]any{"tenant": "tenant-a"},
	}
	read := permit.AuthZENAction{Name: "read"}
	decision, err := client.AuthZEN.Evaluation(ctx, permit.AuthZENEvaluationRequest{
		Subject: permit.AuthZENSubject{Type: "user", ID: "alice"}, Resource: report, Action: read,
	})
	if err != nil {
		return err
	}
	fmt.Println("alice may read the report:", decision.Decision)

	readers := permit.AuthZENSubjectSearchRequest{
		Subject: permit.AuthZENSearchSubject{Type: "user"}, Resource: report, Action: read,
	}
	for subject, err := range client.AuthZEN.SearchSubjectsAll(ctx, readers) {
		if err != nil {
			return err
		}
		fmt.Println("a reader of the report:", subject.ID)
	}
	return nil
}
```

## Facts through the PDP container

Facts are the data that policies decide on: users, tenants and the users in them, role
assignments, resource instances and relationship tuples. The client writes and reads them through
the Permit API, and a PDP gets each change from Permit after the write returns, so a check right
after a write can miss it.

With `WithFactsViaPDP`, the client sends these calls to the PDP container at the PDP URL, under
`/facts`, and the container sends each on to Permit. A call through the container acts on the
environment of the container's own API key, so it needs no scope. `New` logs a warning when
`WithFactsViaPDP` is given with the URL of the cloud PDP, which does not serve them.

A list filter that takes more than one value, such as `Users`, `Roles` and `Tenants` of
`permit.RoleAssignmentsListOptions` and `Search` of `permit.ResourceInstancesListOptions`, sends
its query parameter once for each value. The PDP container sends every value on to Permit from
its release 0.9.17 on. An older container sends on only the last value, so the list holds what
that value alone keeps, and the call returns no error. With an older container, give such a
filter one value at most, with a call for each value.

The PDP container can hold its answer to a write until the write reaches its policy, so that a
check made after the write returns sees it. The `WaitForSync` method of a facts service, such as
`client.Users.WaitForSync`, returns a copy of the service whose calls ask for that wait, with a
timeout, and with `permit.WithSyncPolicy` what the container does when the timeout passes:
`permit.SyncPolicyFail` answers with an error, and `permit.SyncPolicyIgnore` with the result of
the write. The container waits on these calls only:

<!-- table waits-for-sync -->

| Call | Route |
| --- | --- |
| `client.RelationshipTuples.Create` | `POST /facts/relationship_tuples` |
| `client.ResourceInstances.Create` | `POST /facts/resource_instances` |
| `client.ResourceInstances.Update` | `PATCH /facts/resource_instances/{instance_id}` |
| `client.RoleAssignments.Assign` | `POST /facts/role_assignments` |
| `client.RoleAssignments.Unassign` | `DELETE /facts/role_assignments` |
| `client.Tenants.Create` | `POST /facts/tenants` |
| `client.Users.AssignRole` | `POST /facts/users/{user_id}/roles` |
| `client.Users.Create` | `POST /facts/users` |
| `client.Users.Sync` | `PUT /facts/users/{user_id}` |
| `client.Users.UnassignRole` | `DELETE /facts/users/{user_id}/roles` |
| `client.Users.Update` | `PATCH /facts/users/{user_id}` |

<!-- end table -->

Any other call through a copy that waits, and a wait from a client without `WithFactsViaPDP`,
returns an error that matches `permit.ErrInvalidConfig` and sends no request.

`permit.WithWaitForSync(timeout, opts...)` asks for the wait on each of these calls of the client,
with its timeout and its policy, and leaves every other facts call as it is: such a call carries no
wait and does not fail. Without the option the client sends neither header, and the container waits
its own default, 10 seconds unless its `PDP_LOCAL_FACTS_WAIT_TIMEOUT` sets another;
`WithWaitForSync(0)` makes it not wait. The wait of a `WaitForSync` copy replaces the client's: its
timeout, and its policy when it gives one, as a copy without a policy sends the client's. A timeout
of 0 makes the container answer without waiting for the policy, and a timeout less than zero, sent
as `-1`, sets no limit on the wait: it ends when the write reaches its policy, or when the call's
timeout, `WithAPITimeout`, or the deadline of its context ends the call. Whatever the timeout of
the wait, the container by default gives a facts call 60 seconds, and then answers it with status
502, also when Permit has made the write. `New` returns an error that matches
`permit.ErrInvalidConfig` for `WithWaitForSync` without `WithFactsViaPDP`.

```go
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	client, err := permit.New(
		permit.WithAPIKey("permit_key_..."),
		permit.WithFactsViaPDP(),
	)
	if err != nil {
		return err
	}
	defer client.Close()

	// The container answers once the assignment reaches its policy, or with an error after 10
	// seconds.
	users := client.Users.WaitForSync(10*time.Second,
		permit.WithSyncPolicy(permit.SyncPolicyFail))
	assignment, err := users.AssignRole(ctx, "alice",
		models.UserRoleCreate{Role: "editor", Tenant: "tenant-a"})
	if err != nil {
		return err
	}
	fmt.Println("assigned", assignment.Role, "to", assignment.User)

	allowed, err := client.Check(ctx,
		permit.User{Key: "alice"},
		"edit",
		permit.Resource{Type: "document", Key: "doc-1", Tenant: "tenant-a"},
	)
	if err != nil {
		return err
	}
	fmt.Println("alice may edit doc-1:", allowed)
	return nil
}
```

## API key levels

A Permit API key belongs to an environment, to a project or to the organization. The
documentation of each method names the level of key that it needs: an environment-level,
project-level or organization-level API key. A key of a wider level may make most calls too, but
`ElementsService.LoginAs` needs an environment-level key. A few calls also accept a narrower key,
for the project or the environment of the key: `APIKeysService.GetEnvironmentKey`, and `Get` and
`List` of `ProjectsService` and of `EnvironmentsService`, whose `List` then gives only what the key
may read. Otherwise a key of a narrower level gets the API's error, such as status 403, which
matches `permit.ErrForbidden`; `PolicyGuardsService.ListScopes` and `AllScopes` give it no scopes
and no error instead.

A call that acts on a project or an environment, such as one of `client.Users`, fills in the
project and the environment from the client's scope: those of `WithScope(project, environment)`,
each by its key or its ID, or else those of the API key, which the client looks up with one
request, `GET /v2/api-key/scope`, and keeps. What to give `New` depends on the key:

| API key | The scope of the key | What to give `New` |
| --- | --- | --- |
| Environment-level | Its project and its environment | Nothing. |
| Project-level | Its project | `WithScope(project, environment)` for the calls that act on an environment. |
| Organization-level | None | `WithScope(project, environment)` for the calls that act on a project or an environment; `WithScope(project, "")` for a client that acts on a project only. |

A call whose scope lacks the project or the environment that it acts on sends no request for its
operation, and returns an error that matches `permit.ErrInvalidConfig` and names the operation,
such as this one of `client.Users.List` with a project-level key:

```text
permit: invalid configuration: list_users: the operation acts on an environment, and the client's scope has none; give one with WithScope(project, environment), the option of New or the method of the client
```

To act on another project or environment with the same API key, call
`client.WithScope(project, environment)`. It returns a client for that scope, and leaves `client`
as it is, so other goroutines may go on with their calls of `client`. The two share their
connections, the settings of `New` and the credentials that they replace in their errors and log
lines. `client.WithScope` checks the scope as `WithScope` does, and sends no request: a call
outside the scope of the API key returns the API's error. For an environment that the key is not
of, the API answers as for one that does not exist, with an error that matches
`permit.ErrNotFound`. The scope reaches the calls to the Permit API only. A decision, such as
`client.Check`, and, with `permit.WithFactsViaPDP`, a call of the facts API go to the PDP as they
do from `client`, and act on the environment of the PDP's API key: such a write lands there, not in
the scope given, and returns no error. For the decisions or the facts of another environment,
build a client with `permit.New`, the API key of that environment and the URL of a PDP that serves
it. `client.Close` closes the connections and ends the calls of every client that
`client.WithScope` returned, which then return an error that matches `permit.ErrClosed`; `Close` of
a client that `client.WithScope` returned ends its own calls only.

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/permitio/permit-golang/v2"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	client, err := permit.New(
		permit.WithAPIKey("permit_key_..."),
		permit.WithScope("my-project", "production"),
	)
	if err != nil {
		return err
	}
	defer client.Close()

	staging, err := client.WithScope("my-project", "staging")
	if err != nil {
		return err
	}
	roles, err := staging.Roles.List(ctx, nil)
	if err != nil {
		return err
	}
	fmt.Println("roles in staging:", len(roles.Data))
	return nil
}
```

Without `WithScope`, call `client.Scope` after `New` to look up the scope of the API key, and so
check the key, at once rather than with the first call that needs them. With `WithScope`,
`client.Scope` returns what the option gives and sends no request.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/permitio/permit-golang/v2"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	client, err := permit.New(permit.WithAPIKey("permit_key_..."))
	if err != nil {
		return err
	}
	defer client.Close()

	scope, err := client.Scope(ctx)
	if errors.Is(err, permit.ErrUnauthorized) {
		return fmt.Errorf("the API does not accept the API key: %w", err)
	}
	if err != nil {
		return err
	}
	fmt.Println("project:", scope.Project, "environment:", scope.Environment)
	return nil
}
```

## Timeouts

A call takes at most its timeout, from its start to its result, across every request it sends and
every wait before a retry: 30 seconds by default. `WithTimeout` sets the timeout of every call.
`WithAPITimeout` and `WithPDPTimeout` set it for the calls to one server, in place of
`WithTimeout`, whatever the order of the options:

| Calls | Timeout |
| --- | --- |
| The calls to the Permit API, such as `client.Users.Get`, and the lookup of the scope of the API key | `WithAPITimeout` |
| The facts calls that `WithFactsViaPDP` sends to the PDP container, which sends them on to the API, a wait for sync included | `WithAPITimeout` |
| The other calls to the PDP: the decisions, such as `client.Check`, and `client.LocalRoleAssignments` | `WithPDPTimeout` |

When the context of a call has a deadline, the deadline bounds the call instead of its timeout,
whether it comes sooner or later. A call that runs out of time returns an error that matches
`context.DeadlineExceeded`. A timeout of zero or less is an error that matches
`permit.ErrInvalidConfig`. The client keeps its timeouts to itself: it does not change the
`Timeout` of an `*http.Client` that `WithHTTPClient` gives.

```go
package main

import (
	"fmt"
	"log"
	"time"

	"github.com/permitio/permit-golang/v2"
)

func main() {
	// A decision gets half a second, and any other call 10 seconds.
	client, err := permit.New(
		permit.WithAPIKey("permit_key_..."),
		permit.WithTimeout(10*time.Second),
		permit.WithPDPTimeout(500*time.Millisecond),
	)
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()

	fmt.Println(client)
}
```

## Retries

A call sends its request again after an attempt that failed, up to 3 times by default:

- after status 429 Too Many Requests, to any operation, as the server did not act on the request,
  except an operation whose documentation says that it is sent once, such as rotating an API key;
- after status 500, 502, 503 or 504, or when the request got no complete reply, such as when the
  connection failed, only to an operation that does the same when it is sent twice, such as a
  read, a decision of the PDP or the assignment of a role. Another operation, such as the create of
  a user, is sent again only after a 429, and its documentation says so;
- after status 409 Conflict, only to an operation that does the same when it is sent twice, once
  the call has sent its request again: the API can answer it when an earlier attempt did the work or
  is still at work on it. After a 409 to its first attempt, only `client.Users.Sync` sends its
  request again: the API answers it when a concurrent sync created the user first, and changes
  nothing, and the request sent again replaces that user.

Any other status, such as 400, 401 or 404, ends the call, as do any other 409 and a reply in
200-299. Before a retry, the call waits as the reply's `Retry-After` header asks, in seconds or as a
date. Without the header, it waits a random time from 0 to 200 milliseconds before the first retry,
and from 0 to twice the limit of the previous wait before each later one, up to 5 seconds. The waits
count toward the timeout of the call, as [Timeouts](#timeouts) says, or the deadline of its
context: a call never waits past it, nor for a `Retry-After` of more than 60 seconds, and returns
the error of its last attempt instead.

`WithRetry(permit.RetryPolicy{MaxRetries: 5, MaxBackoff: 2 * time.Second})` sets the number of
retries and the longest wait without a `Retry-After`, and `WithRetry(permit.RetryPolicy{})` sends
each request once.

## Errors

A call that fails returns an error that matches a sentinel error, which `errors.Is` finds through
any wrapping, or an error that is or wraps a `*permit.Error`:

| Sentinel | What failed |
| --- | --- |
| `permit.ErrNotFound` | The object does not exist: status 404. |
| `permit.ErrConflict` | The object exists already, or the request conflicts with another: status 409. |
| `permit.ErrUnauthorized` | The API or the PDP did not accept the API key, or, in a call that acts as a user, such as those of `client.AccessRequests`, the API did not accept that user, or, in a call of `client.Elements` that acts as a login of Permit Elements, the token of the login: status 401. |
| `permit.ErrForbidden` | The API key, or the user that a call acts as, may not do what the request asks: status 403. |
| `permit.ErrRateLimited` | Too many requests: status 429, after the retries. |
| `permit.ErrValidation` | A field of the request is not valid: status 422. The error lists the fields in `Validation`, when the reply lists them. |
| `permit.ErrContainerPDPOnly` | Only the PDP container serves the route, and the PDP that the client calls, such as the cloud PDP, answered 404 with an empty body. |
| `permit.ErrInvalidConfig` | An option or an argument is not one the SDK can use. The call sends no request. |
| `permit.ErrMalformedDecision` | The PDP answered with a reply that is not a valid decision. |
| `permit.ErrClosed` | The call started after `Close`. |

Any other status, such as 400 or 500, matches no sentinel. A `*permit.Error` names the
operation, the method and the route template of the request, and holds the status and what the
API's error body says: the code, title, detail, request ID, support link and additional info, and
in `Validation` each field that failed validation, with its location, message and type. When the
body has no request ID, the error takes the reply's `X-Request-ID` header. The error also holds
the body itself, and the cause of a request that got no reply. Its text never holds the body.

For some failures of the PDP, `Hint` says what to check, and the text of the error ends with it:
a 401 or a 403 of a PDP other than the cloud PDP, which a PDP container started with another API
key answers; and a bulk check that the PDP answers with no decisions, as a PDP container older than
0.9.0 does before its policy has loaded.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/permitio/permit-golang/v2"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	client, err := permit.New(permit.WithAPIKey("permit_key_..."))
	if err != nil {
		return err
	}
	defer client.Close()

	user, err := client.Users.Get(ctx, "alice")
	if errors.Is(err, permit.ErrNotFound) {
		fmt.Println("the environment has no user alice")
		return nil
	}
	if permitErr, ok := errors.AsType[*permit.Error](err); ok {
		return fmt.Errorf("status %d, request %s: %w", permitErr.StatusCode, permitErr.RequestID,
			err)
	}
	if err != nil {
		return err
	}
	fmt.Println("alice has the email", user.Email)
	return nil
}
```

## Lists

A `List` method returns one page, a `*permit.Page`: its items in `Data`, and the total count and
the page count when the reply reports them. Its options pick the page and the number of items on
it, `permit.ListOptions{Page: 2, PerPage: 50}`; without them, it returns the first page with the
API's default number of items. `client.LocalRoleAssignments` asks for 100 items without a
`PerPage`, the most that the PDP container gives on a page, rather than its default of 30.

An `All` method returns an iterator over the items of the list, for a range loop. It reads the
pages in turn from the page of its options, or the first, each with `PerPage` items, or by
default the most that the route gives on a page, and asks for the next page only when the loop
wants an item past the last one, so a loop that stops early sends no other request. It stops
after a page without items, or, when it started at the first page, once it read as many items as
the reply's total count; `client.Elements.AllOperationApprovals` reads on past a page without
items instead, up to the page that the reply's total count shows to be the last, as its
documentation says. It yields nothing from a page that holds the same items as the page before
it, and it stops at the second such page in a row, which is how a route that ignores the page
number answers; a list that gains a page of items between two requests repeats one page, and the
iterator reads on past it. It never stops because a page holds fewer items than it asked for.
The searches of `client.AuthZEN` page by token instead, as [The AuthZEN API](#the-authzen-api)
says. When a request fails, the iterator yields the error once and stops:

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/permitio/permit-golang/v2"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	client, err := permit.New(permit.WithAPIKey("permit_key_..."))
	if err != nil {
		return err
	}
	defer client.Close()

	for tenant, err := range client.Tenants.All(ctx, nil) {
		if err != nil {
			return err
		}
		fmt.Println(tenant.Key, tenant.Name)
	}
	return nil
}
```

## Logging and redaction

By default the client logs nothing. `WithLogger` gives it a `*slog.Logger`, and the logger's
handler keeps the lines at its level:

- at `slog.LevelDebug`, one line for each attempt of a request, with its route template, status,
  attempt number, duration and error, and never a header or a body;
- at `slog.LevelWarn`, a warning from `New` when the API URL uses `http://` to a host that is not
  loopback, and when `WithFactsViaPDP` is given with the URL of the cloud PDP.

```go
package main

import (
	"log"
	"log/slog"
	"os"

	"github.com/permitio/permit-golang/v2"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}))
	client, err := permit.New(
		permit.WithAPIKey("permit_key_..."),
		permit.WithLogger(logger.With("component", "permit")),
	)
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()
}
```

The client keeps credentials out of its log lines and its errors. It replaces each with
`[REDACTED]`: its API key, when the key has at least 16 bytes; the token of a login of Permit
Elements that a call of `client.Elements` sends in place of the API key, in the errors and the log
lines of that call; the credentials of at least 8 bytes
that its calls send in the secret of a proxy config or in the bearer token of the webhook of an
Elements config, or return in the secret of an API key, in the secret of a proxy config or in the
configurations of the PDPs of an environment's statistics or of `client.PDPs.List`; every Permit
API key; and the value of an `Authorization` header. `client.PDPs.List` and `client.PDPs.All`
never return the credentials of the PDPs that their replies hold: `models.PDPConfig` has no
field for them, and `client.Environments.Stats` returns them, each in a `models.Secret`. The
client keeps no other value that its calls return, such as the credentials of an Elements login,
which are the user's, or the attributes of your users and resources, even one named `password`
or `token`, so the credentials that it keeps do not grow with the data that it reads. In an
error, it also replaces the values of the JSON fields of a reply that name a credential, such as
`secret`, `token`, `password` or `api_key`, and keeps at most 8 KiB of the body and 1 KiB of each
other text of the reply. A client and an option print `[REDACTED]` in place of the API key, with
every verb of `fmt` and with `log/slog`. The attributes that your application gives the logger,
such as with `logger.With`, are its own, and the client leaves them as they are.

## Early access

These services call routes that the Permit API marks as early access (EAP). The API may change
those routes before they are generally available, and a call that the API no longer accepts
returns the API's error. The documentation of each of these services and of its methods says
that it is in early access.

- `client.AccessRequests`: the access requests of an environment, which a user of a tenant
  files, lists, reviews and cancels through an Elements config, with the client's API key.
- `client.Elements`, all but `LoginAs`: the access requests and the operation approvals that the
  user of a login of Permit Elements files, lists, reviews and cancels through an Elements
  config, with the token of the login in place of the API key, which a `permit.ElementsSession`
  holds; and the `Content` of the reply of `LoginAs`, the body that the login route of an
  application returns to Permit Elements for a login of a bearer token or of a header.
- `client.ElementsConfigs`: the configs of the Permit Elements components of an environment,
  which set up each component, the roles that hold its permission levels, and its webhook.
- `client.PolicyGuards`: the policy guard scopes of the organization, the projects that each
  scope guards, and its rules, which set a permission in every environment of those projects and
  lock it there.
- The lists of one group in `client.Groups`: `ListUsers`, `ListRoles`, `ListChildren` and
  `ListParents`, and their `All` forms. The rest of the service is generally available.

## Support policy

- v2 supports the two newest major releases of Go, now Go 1.26 and Go 1.27. The `go` line of
  `go.mod`, `go 1.26.0`, is the oldest Go that it builds with, and CI tests Go 1.26.0 and the
  newest patches of Go 1.26 and Go 1.27. The `go` line moves to a newer Go only in a minor
  release of v2, whose entry in [CHANGELOG.md](CHANGELOG.md) says so in a compatibility note.
- v2 follows semantic versioning. Fixes are released in a new 2.x version: update to the latest
  2.x release to get them.
- v1, the module `github.com/permitio/permit-golang`, gets no fixes after v1.4.0, its last
  release, security fixes included. [SECURITY.md](SECURITY.md) says how to report a
  vulnerability.

## Deprecations

None so far. A deprecated identifier says so in its documentation, in a paragraph that starts
with `Deprecated:` and names what to use instead, and is listed here.

## Verify a release

The release workflow signs two attestations of the module zip of each v2 version, the zip that
`go get` downloads from the module proxy: its build provenance, which names the workflow, the tag
and the commit that it is from, and its CycloneDX SBOM. Download the zip from the proxy and check
both with the [GitHub CLI](https://cli.github.com), signed in with `gh auth login`. Set `version`
to the version you use, and for v2.0.0, which was signed before it was tagged, set `ref` to
`refs/heads/master`:

```sh
version=v2.0.1
ref=refs/tags/$version
curl -fO "https://proxy.golang.org/github.com/permitio/permit-golang/v2/@v/$version.zip"
gh attestation verify "$version.zip" --repo permitio/permit-golang \
  --signer-workflow permitio/permit-golang/.github/workflows/release.yml \
  --source-ref "$ref"
gh attestation verify "$version.zip" --repo permitio/permit-golang \
  --signer-workflow permitio/permit-golang/.github/workflows/release.yml \
  --source-ref "$ref" --predicate-type https://cyclonedx.org/bom
```

The first checks the build provenance, the second the SBOM; each exits with a status other than
0 when the zip has no such attestation. To print the SBOM, add
`--format json --jq '.[0].verificationResult.statement.predicate'` to the second.

## More documentation

- The API reference on [pkg.go.dev](https://pkg.go.dev/github.com/permitio/permit-golang/v2):
  each method's documentation says what it sends, the API key it needs, how it retries and the
  errors it returns.
- [MIGRATION.md](MIGRATION.md): each change from v1, and what to use instead.
- [CHANGELOG.md](CHANGELOG.md): what each release changes.
- [SECURITY.md](SECURITY.md): the supported versions, and how to report a vulnerability.
- [CONTRIBUTING.md](CONTRIBUTING.md): how to build, test and change the SDK.

## License

MIT. See [LICENSE](LICENSE).

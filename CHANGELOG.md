# Changelog

## v2.0.2 (unreleased)

- `Users.AssignRole`, `RoleAssignments.Assign` and `BulkAssign`, `Groups.AssignUser` and
  `AssignRole`, and `RelationshipTuples.Create` and `BulkCreate` send their request again after a
  500, 502, 503 or 504 reply or a failed connection, as after a 429: the API accepts each a second
  time. The report of `BulkAssign` is that of the last attempt, so `AssignmentsCreated` does not
  count roles that an earlier attempt assigned.
- An operation that does the same when it is sent twice is sent again after a reply with status 409
  too, once the call has sent its request again: the API can answer it when an earlier attempt did
  the work or is still at work on it. When the last of several attempts gets a 409, the error
  matches `ErrConflict`, though an earlier attempt may have done the work. A 409 to the first
  attempt ends the call, as before, but for `Users.Sync`.
- `permit.AttributeEquals` sends a float64 other than 0 between -1e-6 and 1e-6 in digits, such as
  `0.0000001` for 1e-7, and a negative zero as `0`. Before, it sent them as `1e-7` and `-0`, and the
  filter matched no number. Its documentation says how to filter by a number that was saved as
  `10.0`.

## v2.0.1 (2026-12-17)

- The documentation of `GroupsService.AssignGroup` says which way the roles go: the members of the
  group in `groupInstanceKey` get the roles of the group in the `models.GroupAssignment`, and not
  the other way round. The example of `GroupsService.AssignRole` shows it.
- The hint of a 501 of the cloud PDP, `Error.Hint`, no longer says that the cloud PDP does not
  decide on ReBAC policies: it does, and only ABAC policies need the PDP container.
- The documentation of `ResourceActionGroupsService.Update` no longer asks for the `Actions` of the
  group in each update: the API keeps the actions that an update leaves out.
- The documentation says where the API's limits of the bulk calls are listed, that `Tenants.Delete`
  and `Tenants.BulkDelete` delete the related data of a tenant, and when `Tenants.RemoveUser`
  deletes the user from the environment.
- The documentation of every service is checked against what the API and the PDP do, and says it
  where it was wrong, left out or not confirmed. The SDK itself does not change. The corrections to
  know of:
  - `Resources.Update` and `Resources.Replace` delete each action, attribute, role and relation that
    a map of the request does not name, with what depends on it; a nil map leaves them as they are.
  - The cloud PDP evaluates no attribute-based rules: it denies what only such a rule allows, and
    leaves it out of a list, with no error.
  - `Users.Get` and the lists of users do not return the roles on resource instances:
    `RoleAssignments.List` does.
  - The lists of API keys hold no secrets, and the methods that act on one key also take a key with
    admin access to its project or its environment.
  - `Groups.ListUsers`, `ListRoles`, `ListChildren` and `ListParents` call routes that the API marks
    as early access.
  - The PDP container gives a facts call 60 seconds by default, whatever the timeout of
    `WithWaitForSync`.
- The release workflow signs the zip that the module proxy serves, after the version is tagged.
  The GitHub release no longer holds a module zip and an SBOM:
  [Verify a release](README.md#verify-a-release) says how to check the zip of the proxy.

## v2.0.0 (2026-12-17)

v2 is the module `github.com/permitio/permit-golang/v2`, with a new client: the packages, the
identifiers and some requests change. [MIGRATION.md](MIGRATION.md) lists each part of the API of
v1.3.0 and what takes its place in v2, in three buckets: compatibility, API and wire behaviour. It
starts with [the changes to check first](MIGRATION.md#check-these-first), such as
`permit.WithTimeout`, which bounds a whole call, and lists
[the calls that could never work in v1](MIGRATION.md#calls-that-could-never-work-in-v1). To stay
on v1 until you move, pin the latest v1 release (v1.3.x, then v1.4.x), as
[MIGRATION.md](MIGRATION.md#staying-on-v1) says.

### Compatibility

- The module path ends in `/v2`: import `github.com/permitio/permit-golang/v2`, the package
  `permit`, and `github.com/permitio/permit-golang/v2/models` in place of the packages under
  `pkg/`. v1 stays on the Go module proxy, and an application can require v1 and v2 at once and
  move one package at a time.
- The go directive of the module is `go 1.26.0`: v2 builds with Go 1.26.0 or later.
- The module has no package main: v1's example server in `main.go` is not in v2.

### Client

- `permit.New(opts ...permit.Option)` builds a `*permit.Client` from the options `WithAPIKey`,
  `WithAPIURL`, `WithPDPURL`, `WithHTTPClient`, `WithTimeout`, `WithAPITimeout`,
  `WithPDPTimeout`, `WithRetry`, `WithLogger`, `WithTLSConfig`, `WithScope`, `WithFactsViaPDP`,
  `WithWaitForSync`, `WithDefaultTenant` and `WithoutDefaultTenant`, and returns an error when
  the configuration is not one the SDK can use.
- A setting that no option gives comes from the environment variables `PERMIT_API_KEY`,
  `PERMIT_API_URL` and `PERMIT_PDP_URL`, and else from its default: `https://api.permit.io` for
  the API, `http://localhost:7766` for the PDP and 30 seconds for the timeout. A variable that is
  set to the empty string counts as unset. There is no default API key.
- `New` sends no request. It returns an error that matches `ErrInvalidConfig`, and names the
  option or the variable, when there is no API key; when an option gives an empty key or URL, a
  nil `*http.Client`, a timeout of zero or less, a `MaxRetries` or `MaxBackoff` of less than
  zero, or an empty default tenant; when a URL does not use `http` or `https` (in any case), has
  no host, or has a user name or a password, a query or a fragment; for `WithWaitForSync` without
  `WithFactsViaPDP`, with the rule `config.wait-for-sync.facts-via-api`, or with a `SyncOption`
  that is not valid; and for the zero `Option`. A path after the host of a URL is kept, and one
  slash at its end is removed.
- `WithTimeout` sets the longest that a call may take, across all the requests it sends. When the
  context of a call has a deadline, the deadline bounds the call instead. A call that runs out of
  time returns an error that matches `context.DeadlineExceeded`.
- `WithAPITimeout` sets the timeout of the calls to the Permit API, and of the facts calls that
  `WithFactsViaPDP` sends to the PDP container, which sends them on to the API; `WithPDPTimeout`
  sets the timeout of the other calls to the PDP, such as `Check`. Each replaces the timeout of
  `WithTimeout` for its calls, whatever the order of the options. A client prints both, as
  `APITimeout` and `PDPTimeout`.
- Each client has an `*http.Client` of its own, whose transport is a copy of
  `http.DefaultTransport`: it uses the proxy that the environment names and the default TLS
  settings, or those of `WithTLSConfig`, and keeps up to 64 idle connections to each host.
  `WithHTTPClient` sends the requests through the `*http.Client` given, and changes none of its
  fields.
- `Client.Close` closes the idle connections of the client's own `*http.Client`, and not those of
  one that `WithHTTPClient` gave. It returns nil, also when called again, and a call that starts
  after it fails with an error that matches `ErrClosed` and sends no request. `Close` cuts short
  neither the attempt of a call in flight nor the wait before its next attempt: the attempt runs
  to its end and the call returns its result or its error, and a wait runs to its end before the
  call returns the error of its last attempt, with no other attempt. A client that is garbage
  collected without `Close` has the idle connections of its own `*http.Client` closed too.
- `WithTLSConfig(config)` sets the TLS configuration of the client's own `*http.Client`, such as
  `RootCAs` that hold a private certificate authority, for every connection over `https`, to the
  Permit API and to the PDP. `New` keeps a copy of it, and the rest of that `*http.Client` stays
  as it is: `Close` closes its connections. `New` returns an error that matches
  `ErrInvalidConfig` for a nil configuration, one whose `InsecureSkipVerify` is true, the option
  with `WithHTTPClient`, and the option when `http.DefaultTransport` is not an `*http.Transport`.
- A `Client` and an `Option` print with `[REDACTED]` in place of the API key: `fmt` with every
  verb, `String`, `GoString` and the `LogValue` that `log/slog` calls.
- `WithScope(project, environment)` sets the project and the environment that the client's calls
  act on, by key or by ID, and the client then sends no request for the scope of its API key.
  `New` returns an error that matches `ErrInvalidConfig` for an environment without a project, an
  empty project, and a project or an environment that is `.` or `..`, or that holds a `/`, a `?`, a
  `#`, a `%`, a backslash or an ASCII control character.
- `Client.Scope(ctx)` returns the `permit.Scope`, the project and the environment, that the
  client's calls act on: those that `WithScope` gave, or else those of the API key, which the
  client looks up once with `GET /v2/api-key/scope`. The calls that need the scope while the
  lookup runs wait for it, and the client keeps the scope of the first lookup that succeeds; a
  lookup that fails is not kept, so the next call looks it up again. A failed lookup returns the
  `*permit.Error` of the reply, such as one that matches `ErrUnauthorized`, or after the retries
  `ErrRateLimited`. A call whose context ends while it waits for the lookup returns an error that
  matches the context's error at once, and the lookup goes on for the other calls; `Close` ends
  the lookup.
- A call that acts on an environment needs a project and an environment in the scope, and one
  that acts on a project needs a project. When the scope lacks one, the call returns an error
  that matches `ErrInvalidConfig`, names its operation and `WithScope`, and sends no request for
  the operation; without `WithScope`, the client may first look up the scope of its API key. A
  call that acts on the organization needs no scope, and sends no lookup.
- `Client.WithScope(project, environment)` returns a client whose calls act on another project
  and environment, and leaves the client it is called on as it is. The two share the connections,
  the settings of `New`, the logger and the credentials that they replace in their errors and log
  lines. It sends no request, and returns an error that matches `ErrInvalidConfig` for a scope
  that `WithScope` rejects. `Close` of the client that `New` built closes the connections and ends
  the calls of every client that `WithScope` returned from it; `Close` of such a client ends its
  own calls only.

### Facts

- `WithFactsViaPDP()` sends the calls of the facts API, those of users, tenants and the users in
  them, role assignments, resource instances and relationship tuples, one at a time and in bulk,
  to the PDP container at the PDP URL under `/facts/...`, instead of to the Permit API under
  `/v2/facts/{proj_id}/{env_id}/...`. These calls fill in no project and no environment, as the
  container acts on the environment of its own API key, and send no request for the scope of the
  client's API key. The calls of set rules, user invites, proxy configs, the schema and projects
  go to the API with or without the option. v1's `WithProxyFactsViaPDP(true)` did not change
  where facts requests went: v1.2.8 and later sent every one to the API.
- A 404 with an empty body to a facts call through the PDP, which is how the cloud PDP answers
  every route under `/facts/`, is an error that matches `ErrContainerPDPOnly`, not `ErrNotFound`,
  and names the route under `/facts/`, also for a delete, which otherwise returns nil for a 404.
- The package documentation lists the 11 routes on which the PDP container can hold its answer
  until a write reaches its policy, and says that it answers every other facts call without
  waiting. A test checks the list against the container's spec.
- `WithWaitForSync(timeout, opts...)` makes every write of the client on these routes ask the PDP
  container to wait for sync, with `X-Wait-Timeout` and, when `permit.WithSyncPolicy` gives one,
  `X-Timeout-Policy`; the other facts calls carry neither, and do not fail. The copy that the
  `WaitForSync` method of a service returns replaces it: its timeout, and its policy when it gives
  one, as a copy without a policy sends the client's. It needs `WithFactsViaPDP`.
- A timeout of a wait for sync less than zero, from `WaitForSync` or `WithWaitForSync`, is sent as
  `X-Wait-Timeout: -1`, which makes the PDP container wait without a limit, until the call's
  timeout, `WithAPITimeout`, ends it.
- A list filter that takes more than one value, `Users`, `Roles` and `Tenants` of
  `permit.RoleAssignmentsListOptions` and `Search` of `permit.ResourceInstancesListOptions`, needs
  a PDP container of 0.9.17 or later with `WithFactsViaPDP`: an older container sends on only the
  last value of a repeated query parameter, so the list holds what that value alone keeps, with
  no error. The documentation of `WithFactsViaPDP` and of the filters says so.

### Decisions

- `Client.Check(ctx, user, action, resource, opts...)` asks the PDP for one decision with
  `POST /allowed`. `Client.BulkCheck(ctx, checks, opts...)` asks for the decisions of many
  checks, of any users, actions, resources and tenants, with one `POST /allowed/bulk` request,
  and returns them in the order of the checks. `permit.FilterObjects(ctx, client, items, check,
  opts...)` is a generic function: it calls `check` for the `CheckRequest` of each value of
  `items`, a slice of any type of yours, and returns the values that the PDP allows, each as it
  was given, with one `POST /allowed/bulk` request. A nil `check` is an error that matches
  `ErrInvalidConfig`. With `WithDecisionContext`, the checks of `BulkCheck` and `FilterObjects`
  share a context, and each check sends its own context merged over it: the keys of both, the
  check's value where both hold a key, and two objects merged key by key at every depth. The PDP
  container and the cloud PDP both serve these routes. A call without checks or values sends no
  request.
- `permit.User`, `permit.Resource` and `permit.CheckRequest` are built as struct literals. A
  resource has a `Key`, which makes the check one of that instance, and no ID, and each check
  sends the key, the tenant, the attributes and the context of its resource as given; a resource
  without a tenant is sent with the client's default tenant. `WithDecisionContext(map[string]any)`
  gives the checks of a call their context, with values of any JSON type. A nil or empty map of
  attributes or of context is left out of the body, never sent as `null`.
- The default tenant is `default` unless an option changes it: `WithDefaultTenant(tenant)` sends
  the key of another tenant for each resource without one, and `WithoutDefaultTenant()` sends such
  a resource without a tenant. Both apply to `Check`, `BulkCheck`, `FilterObjects`,
  `AllTenantsCheck` and `AuthorizedUsers`, and the first to `CheckURL`. A check sends the tenant
  only as the tenant of its resource, never in the resource's context.
- A call returns a decision only when the PDP's reply holds one: a reply in 200-299 that is not a
  JSON object with one key `allow` whose value is a boolean, such as `{}`, `{"allow": null}` or
  `{"Allow": true}`, or that does not hold such a decision for each check, is an error that
  matches `ErrMalformedDecision`. A reply with an error status, such as 400, 421, 422 or 429
  after the retries, is a `*permit.Error` with the status and the body. A user without a key, a
  resource without a type and the zero `CheckOption` are errors that match `ErrInvalidConfig`,
  and send no request.
- A decision changes nothing, so a call sends its request again after a 500, 502, 503 or 504
  reply or a failed connection, as after a 429.
- Decisions go to the PDP only: v1's `WithOpaUrl`, which sent them to OPA, has no counterpart.
- `Client.UserPermissions(ctx, user, opts...)` takes the place of v1's `GetUserPermissions` and
  `GetUserPermissionsWithOptions`, with one `POST /user-permissions` request. It returns a
  `map[string]permit.ObjectPermissions` under the keys that the PDP gives: `__tenant:<tenant>`
  for the roles and the permissions of the user in a tenant, and `<type>:<key>` for those on a
  resource instance. `WithTenants`, `WithResources` and `WithResourceTypes` take their keys as
  arguments and return a `PermissionsOption`, which only `UserPermissions` takes, and
  `WithDecisionContext` gives the call its context: v1's `GetUserPermissions` sent no context,
  resources or resource types, and `GetUserPermissionsWithOptions` sent the same fields as v2. A
  filter without keys is an error that matches `ErrInvalidConfig`, where v1 left an empty list out
  of the body and so asked about every tenant, resource or resource type.
- `Client.AuthorizedUsers(ctx, action, resource, opts...)` is new: it returns the users that the
  PDP allows to do an action on a resource instance or a resource type, each with the role
  assignments that allow it, with one `POST /authorized_users` request, and takes its context
  from `WithDecisionContext`. A resource without a tenant is sent with the client's default
  tenant, as in a check.
- The PDP container and the cloud PDP both serve these two routes. A reply in 200-299 that is not
  a list of the expected shape, such as `null`, the permissions inside another object, or a reply
  of authorized users without `users`, is an error that matches `ErrMalformedDecision`, never an
  empty result; v1 returned a nil map and no error for `null`. Both calls change nothing, so they
  are sent again after a 500, 502, 503 or 504 reply or a failed connection, as a check is.
- `Client.AllTenantsCheck(ctx, user, action, resource, opts...)` takes the place of v1's
  `AllTenantsCheck`, with one `POST /allowed/all-tenants` request: it returns the tenants in which
  the PDP allows the check, as a `[]permit.TenantDetails`, and takes its context from
  `WithDecisionContext`; v1's `permit.Client.AllTenantsCheck` sent no context. It sends the check
  as `Check` does. A later version of the PDP may drop the route: `UserPermissions` returns the
  permissions of a user in each tenant.
- `Client.UserTenants(ctx, user, opts...)` is new: it returns the tenants of a user as a
  `[]permit.TenantDetails`, with one `POST /user-tenants` request, and takes its context from
  `WithDecisionContext`. The PDP lists the tenants in which the user has a role, so a user who is a
  member of a tenant without a role in it is not listed.
- `Client.CheckURL(ctx, user, method, url, tenant, opts...)` is new: it asks the PDP, with one
  `POST /allowed_url` request, whether a user may send a request with an HTTP method to a URL in a
  tenant, by the mapping rules that map URLs to resources and actions, and returns the decision
  as a `bool`. It takes its context from `WithDecisionContext`. An empty tenant is sent as the
  client's default tenant, and an empty URL, or an empty tenant after `WithoutDefaultTenant`, is
  an error that matches `ErrInvalidConfig`, with no request.
- Only the PDP container serves the routes of `AllTenantsCheck` and `CheckURL`; the cloud PDP
  serves that of `UserTenants` too. The cloud PDP answers each of the two with 404 and an empty
  body, which the call returns, after that one request, as an error that matches
  `ErrContainerPDPOnly`, not `ErrNotFound`, and names the route; a 404 with a body stays an error
  that matches `ErrNotFound`. A reply in 200-299 that is not of the expected shape, such as a
  decision of a tenant whose `allow` is not a boolean, a list of tenants that is `null`, or a
  decision of a URL without `allow`, is an error that matches `ErrMalformedDecision`. The three
  calls change nothing, so they are sent again after a 500, 502, 503 or 504 reply or a failed
  connection, as a check is.
- `Client.LocalRoleAssignments(ctx, opts)` is new: it returns one page of the role assignments
  that the PDP container holds, as a `*permit.Page[permit.LocalRoleAssignment]`, with one
  `GET /local/role_assignments` request, and `Client.LocalRoleAssignmentsAll(ctx, opts)` reads
  every page. `permit.LocalRoleAssignmentsOptions` embeds `ListOptions` and filters by `User`,
  `Role`, `Tenant`, `Resource` (a resource type) and `ResourceInstance`; an empty filter is not
  sent. Without a `PerPage`, `LocalRoleAssignments` asks for 100 role assignments on a page, the
  most that the PDP gives, rather than the PDP's default of 30, and `LocalRoleAssignmentsAll`
  asks for 100 too. A role in a tenant has a nil `ResourceInstance`. Only
  the PDP container serves the route: the cloud PDP's 404 with an empty body is an error that
  matches `ErrContainerPDPOnly` and names the route. A reply in 200-299 that is not a JSON array,
  or that holds an item with a field of another type, is an error, never an empty page; an item
  that leaves a field out decodes with it empty. The list changes nothing, so it is sent again
  after a 500, 502, 503 or 504 reply or a failed connection, as a check is.

### AuthZEN

- `client.AuthZEN`, a `*permit.AuthZENService`, is new: it asks the PDP for decisions in the
  AuthZEN API, the Authorization API 1.0 of the OpenID AuthZEN working group. `Evaluation` sends
  one evaluation of a subject, a resource and an action with `POST /access/v1/evaluation`, and
  `Evaluations` a batch with `POST /access/v1/evaluations`, whose evaluations take the subject,
  the resource and the action of the batch when they have none; it returns the decisions in
  order. `SearchSubjects`, `SearchResources` and `SearchActions` return one page of the subjects,
  the resources or the actions that the policy allows, as a `*permit.AuthZENPage`, and
  `SearchSubjectsAll`, `SearchResourcesAll` and `SearchActionsAll` read every page, following the
  next token of each. The page of a request is sent as `page.next_token` and `page.size`, the
  names of the PDP's schema. `Metadata` reads `GET /.well-known/authzen-configuration`. The PDP
  container and the cloud PDP both serve each route, with an environment-level API key.
- The SDK sends each request as it is given: it adds no tenant, and `WithDefaultTenant` does not
  apply. A subject without an ID, a resource without a type, an action without a name and a batch
  without evaluations are errors that match `ErrInvalidConfig`, and send no request. A reply in
  200-299 that does not hold the decisions, the results or the metadata, such as a decision whose
  value is not a boolean, a batch with another number of decisions, or a result without its type,
  is an error that matches `ErrMalformedDecision`; a batch with the semantic `deny_on_first_deny`
  or `permit_on_first_permit` may hold fewer decisions, from one, when its last decision is the
  one that stops the batch. An error reply's text body is in the `Body` of the `*permit.Error`.
  The calls change nothing, so they are sent again after a 500, 502, 503 or 504 reply or a failed
  connection, as a check is.
- At the time of this release, on the PDP container and the cloud PDP: each search answers on one
  page; `Evaluations` gets a decision for each evaluation, whatever its `Options`;
  `SearchResources` returns every instance of the type on which the subject has a role, whatever
  the action; `SearchActions` names each action `<type>:<action>`; and neither of the two finds
  what a role in a tenant grants. The README's section on the AuthZEN API says what to do about
  each.

### Projects

- The `Projects` field of the client, a `*permit.ProjectsService`, lists, reads, creates,
  changes and deletes the projects of the organization of the API key: `List` returns a page
  as a `*permit.Page[models.ProjectRead]` and `All` reads every page, 100 projects at a time;
  `Get` reads one project by its key or its ID, in place of v1's `Get`, `GetById` and `GetByKey`;
  `Create` takes a `models.ProjectCreate`, `Update` a `models.ProjectUpdate`, and both return the
  project as a `*models.ProjectRead`; `Delete` deletes a project with its environments.
- The calls need no scope: they send no request for the scope of the API key, and read none of
  `WithScope`, so they work with an organization-level API key, whose scope has no project and no
  environment. `List`, `All` and `Create` need an organization-level key; `Get`, `Update` and
  `Delete` need a project-level key of the project, or higher. The API also accepts a
  project-level key for `List`, and an environment-level key of one of the project's environments
  for `Get`.
- `models.ProjectCreate.InitialEnvironments` is new: nil lets the API create its default
  environments, Development and Production, and an empty slice that is not nil sends an empty
  list.
  Each environment is a `models.EnvironmentCreate`, with its settings and the configuration of
  its JSON Web Key Sets, `models.JwksConfig`.
- `models.ProjectUpdate.Description`, `Settings` and `ActivePolicyRepoID` are `models.Optional`
  fields, so an update can send null for each with `models.Null`: null clears the description,
  stores null for the settings, and switches the project from its policy repository back to
  Permit's policy. `Name` is left out when it is empty, and the project keeps it.
- A key of a project is sent as one segment of the path, escaped; an empty key, `.` or `..` is
  an error that matches `ErrInvalidConfig`, and no request is sent. `Delete` returns nil when the
  API answers 404, as the project is gone already. `Create` is sent again after a 429 only; the
  other calls are sent again after a 500, 502, 503 or 504 reply or a failed connection too.

### Environments

- The `Environments` field of the client, a `*permit.EnvironmentsService`, lists, reads, creates,
  changes, copies and deletes the environments of a project and reads their statistics; each method
  takes the key or the ID of the project after the context, in place of the project of v1's context:
  `List` returns a page as a `*permit.Page[models.EnvironmentReadWithEmailConfig]` and `All` reads
  every page, 100 environments at a time; `Get` reads one environment by its key or its ID, in place
  of v1's `Get`, `GetById` and `GetByKey`, as a `*models.EnvironmentReadWithEmailConfig`; `Create`
  takes a `models.EnvironmentCreate`, `Update` a `models.EnvironmentUpdate`, and both return the
  environment as a `*models.EnvironmentRead`; `Delete` deletes an environment with its data.
- The calls need no scope: they send no request for the scope of the API key, and read none of
  `WithScope`. Each is sent with a project-level API key of the project, or an
  organization-level key.
- `models.EnvironmentRead` has the fields of the reply that v1 dropped: `Settings`, `JWKS`,
  `JWKSUnpinned` and `AVPPolicyStoreID`; `models.EnvironmentReadWithEmailConfig` embeds it and
  adds `EmailConfiguration`, the ID of the environment's email configuration, empty when the reply
  holds null.
- A create and an update send the settings of an environment and the configuration of its JSON
  Web Key Sets, which v1 could not send. In `models.EnvironmentUpdate`, `Description`,
  `CustomBranchName`, `JWKS` and `Settings` are `models.Optional` fields: unset leaves the field
  out, `models.Null` sends null and `models.Some` sends the value; `Name` is left out when empty.
- `models.JwksConfig.Audience` and `Issuer` are each a
  `models.Optional[models.StringOrList]` (see Models): unset leaves the field out, and an update
  keeps the stored one, `models.Null` sends null, which clears it, and `models.Some` of
  `models.OneString` or `models.StringList` sends the value. A reply whose audience or issuer is
  neither null, a string nor a list of strings is an error that names the model.
- `models.JwksConfig.UserKeyClaim` is the claim of a token whose value is the key of the Permit
  user, which the login of Permit Elements and the approval of a user invite read; the API reads
  `sub` when the configuration has none. It is a `models.Optional[string]`: unset leaves it out,
  and an update keeps the stored claim, `models.Null` sends null, which clears it, and
  `models.Some` sends the claim.
- The keys of a project and of an environment are each sent as one segment of the path, escaped;
  an empty key, `.` or `..` is an error that matches `ErrInvalidConfig`, and no request is sent.
  `Delete` returns nil when the API answers 404, as the environment is gone already. `Create`,
  `Copy` and `CopyAsync` are sent again after a 429 only; the other calls are sent again after a
  500, 502, 503 or 504 reply or a failed connection too.
- `Stats` returns an environment with its statistics and the configurations of its PDPs, as a
  `*models.EnvironmentStats`, which v1 read only through its generated client. The client secret
  of a PDP, `models.PDPConfigRead.ClientSecret`, and its `OPALServerAccessToken` are each a
  `models.Secret` (see API keys), and the client replaces them in its later errors and log lines.
  `models.EnvironmentStatistics` leaves out the members of the organization that the reply lists.
- `Copy` copies an environment into a new or an existing one, as a `models.EnvironmentCopy` says,
  and returns the environment that it copied into; v1 copied only through its generated client.
  `CopyAsync` submits the same copy to run in the background and returns its task, a
  `*models.TaskResultEnvironmentRead`, after one request: it does not poll the task. `CopyResult`
  reads the task by its ID, once. Each takes an optional wait, `permit.TaskOptions.Wait`, sent in
  seconds in the query parameter `wait`, for which the API holds its answer until the copy ends; a
  `Wait` less than zero is an error that matches `ErrInvalidConfig`, with the rule
  `task.wait.negative`. A copy needs a project-level API key, or an organization-level one.
- `models.EnvironmentCopy.DeleteTargetOnlyConditionSets`, in a copy into an existing environment,
  deletes the condition sets of the target, with their rules, whose key the source does not have
  and that the scope of the copy selects; false, the default, deletes none.
- `models.EnvironmentCopyConflictStrategy` and `models.TaskStatus` are open enums, and the error
  that ended a task is a `models.ErrorDetails`, whose code is the open enum `models.ErrorCode`,
  with a constant for each code of the API's spec, such as `models.ErrorCodeKeyScope` and
  `models.ErrorCodePolicyGuardProtected`.

### API keys

- The `APIKeys` field of the client, a `*permit.APIKeysService`, reads the API key of an
  environment and manages the API keys of the organization: `GetEnvironmentKey` reads the key
  of an environment by the key or the ID of its project and its own; `List` returns a page as a
  `*permit.Page[models.APIKeyRead]`, with the counts of the reply, and `All` reads every page,
  100 keys at a time, both filtered by `permit.APIKeysListOptions`, by the level of the key and
  by its project; `Get` reads one key by its ID; `Create` takes a `models.APIKeyCreate`;
  `Delete` deletes a key; and `RotateSecret` is new: it gives a key a new secret.
- `GetEnvironmentKey` needs a project-level API key, and the API also accepts the environment-level
  key of that environment; the other calls need an organization-level key. None needs a scope: they
  send no request for the scope of the API key, and read none of `WithScope`.
- The secret of a key is a `models.Secret`, which prints `[REDACTED]` in place of the credential
  with `fmt` and every verb, `String`, `GoString`, the `LogValue` that `log/slog` calls and
  `MarshalJSON`, so a printed, logged or encoded `models.APIKeyRead` holds no credential; its
  `Value` method returns the credential, `Equal` compares two credentials in a time that does not
  depend on their content, and `models.NewSecret` makes one. Its `UnmarshalJSON` reads a JSON string, and null as the empty
  `models.Secret`; any other value is an error that does not hold the value. The client adds each
  secret that its calls return to the credentials that it keeps out of its errors and its log
  lines, as it does its own API key.
- `RotateSecret` is sent once: never again. After a 500, 502, 503 or 504 reply or a failed
  connection, the API may have rotated the secret, and a second rotation would replace the secret
  that the first returned; after a 429, which the API did not act on, the call also returns the
  error, and leaves the retry to the caller. `Create` is sent again after a 429 only; the other
  calls are sent again after a 500, 502, 503 or 504 reply or a failed connection too. `Delete`
  returns nil when the API answers 404, as the key is gone already. An ID or a key is sent as one
  segment of the path, escaped; an empty one, `.` or `..` is an error that matches
  `ErrInvalidConfig`, and no request is sent. So is the ID `scope` for `Get`, `Delete` and
  `RotateSecret`, as it names the route of the scope of the API key, not a key.
- `models.APIKeyOwnerType`, `models.MemberAccessObj` and `models.MemberAccessLevel` are open enums;
  `models.APIKeyOwnerType` knows `nats_pdp_config`. `models.APIKeyRead.Env` is the environment of
  the key, a `*models.EnvironmentRead`; `models.APIKeyRead` leaves out the member who created the
  key.

### Resources

- The `Resources` field of the client, a `*permit.ResourcesService`, lists, reads, creates,
  replaces, changes and deletes the resources of the environment of the client's scope: `List`
  returns a page as a `*permit.Page[models.ResourceRead]` and `All` reads every page, 100
  resources at a time; `Get` reads one resource by its key or its ID, in place of v1's `Get`,
  `GetById` and `GetByKey`; `Create` takes a `models.ResourceCreate`, `Replace` a
  `models.ResourceReplace` and `Update` a `models.ResourceUpdate`, and each returns the resource
  as a `*models.ResourceRead`; `Delete` deletes a resource with its data.
- `Replace` is new: it sends the whole definition of a resource with PUT, whose actions are the
  whole set of actions of the resource. The API's documentation says that it creates the
  resource when the environment has none with the key, and that the actions that the definition
  leaves out or renames lose their role and permission assignments.
- v1's `Search` is the `Search` of `permit.ResourcesListOptions`, which `List` and `All` send in
  the query parameter `search`.
- The calls act on the environment of the client's scope, from `WithScope` or from the scope of
  the API key, which the client looks up once; a scope without an environment is an error that
  matches `ErrInvalidConfig`, and no request for the call is sent. Each call is sent with an
  environment-level API key, or with a key of a wider level and `WithScope`.
- `models.ResourceRead` has the fields of the reply that v1 dropped: `TypeAttributes`, `Roles`,
  each a `models.ResourceRoleRead`, `Relations`, each a `models.RelationBlockRead`, and
  `ActionGroups`. A create, a replace and an update can send `TypeAttributes`, `Roles`, each a
  `models.RoleBlockEditable`, and `Relations`, which v1 could not send. The blocks of a resource,
  such as `models.ActionBlockRead` and `models.ActionBlockEditable`, and the derived roles of a
  role, `models.DerivedRoleBlockRead`, `models.DerivedRoleBlockEdit`, their rules and
  `models.DerivationSettings`, are new types.
- In `models.ResourceUpdate` and `models.ResourceReplace`, `Description` is a
  `models.Optional[string]` and `TypeAttributes` a `models.Optional[models.Attributes]`, so an
  update and a replace can send null for them, which clears them. In an update, `Actions`,
  `Attributes`, `Roles` and `Relations` are each sent as given, as a whole: nil leaves the map
  out, an empty map that is not nil sends `{}`, and the SDK never sends null for it. A create and
  a replace always send their actions, `{}` for an empty map and null for a nil one.
- `Description` of `models.ActionBlockEditable`, `models.AttributeBlockEditable` and
  `models.RoleBlockEditable`, `Attributes` of an action and of a role, and `GrantedTo` of a role are
  `models.Optional` fields, so an update and a replace of a resource can send null for them in an
  action, an attribute or a role of the resource, which clears them.
- A key of a resource is sent as one segment of the path, escaped; an empty key, `.` or `..` is
  an error that matches `ErrInvalidConfig`, and no request for the call is sent. `Delete`
  returns nil when the API answers 404, as the resource is gone already. `Create` is sent again
  after a 429 only; the other calls are sent again after a 500, 502, 503 or 504 reply or a
  failed connection too.

### Tenants

- The `Tenants` field of the client, a `*permit.TenantsService`, lists, reads, creates, changes
  and deletes the tenants of an environment, and lists, adds and removes the users in a tenant:
  `List` returns a page as a `*permit.Page[models.TenantRead]`, with the counts of a paginated
  reply, and `All` reads every page, 100 tenants at a time; `Get` reads one tenant by its key or
  its ID, in place of v1's `Get`, `GetById` and `GetByKey`; `Create` takes a
  `models.TenantCreate`, `Update` a `models.TenantUpdate`, and both return the tenant as a
  `*models.TenantRead`; `Delete` deletes a tenant. A reply with an error status to `List` is an
  error, also a 500; before v1.3.0, v1's `List` and `ListByAttributes` returned no error for a
  failed request, so a 500 looked like an empty list.
- `ListUsers` returns a page of the users in a tenant as a `*permit.Page[models.UserRead]`, with
  the counts of the reply, in place of v1's `ListTenantUsers`, which returned the reply's data
  alone, and `AllUsers` reads every page, 100 users at a time; `permit.TenantUsersListOptions`
  filters the list with `Search` and `Role`. `AddUser` sends a `models.UserCreate` to
  `POST /v2/facts/{proj_id}/{env_id}/tenants/{tenant_id}/users`, which v1 could not send, and
  returns the user as a `*models.UserRead`: the API's documentation describes it as the create of
  a user and its add to the tenant, without a role when the user has no `RoleAssignments`.
  `RemoveUser` removes a user from a tenant, which only v1's generated client could do, with
  `DeleteTenantUser`; the API deletes the user from the environment too.
- `BulkCreate` takes a `[]models.TenantCreate` and `BulkDelete` the keys or IDs of tenants, which
  v1 could not send: each sends them all, in order, in one request to
  `/v2/facts/{proj_id}/{env_id}/bulk/tenants`, as a JSON object that holds them in `operations`
  or `idents`, an empty array for nil, and returns only an error, as the reply has no fields. A
  404 to `BulkDelete`, whose body names the tenants, is an error that matches `ErrNotFound`.
- The calls are calls of the facts API: they act on the environment of the client's scope, or,
  with `WithFactsViaPDP`, go to the PDP container under `/facts/tenants` and
  `/facts/bulk/tenants`. Each is sent with an environment-level API key, or higher.
- `permit.TenantsListOptions` filters a list by the attributes of the tenants, in place of v1's
  `ListByAttributes`: each `permit.AttributeFilter`, which `permit.AttributeEquals(name, value)`
  builds from a string, a bool, an int, an int64 or a float64, is sent as the query parameter
  `attr_<name>`, which the API's spec does not list. A filter without a name, a float64 that is
  NaN or an infinity, and a filter whose name an earlier filter has are errors that match
  `ErrInvalidConfig`, with the rules `list.attribute-filter.name-empty`,
  `list.attribute-filter.not-finite` and `list.attribute-filter.repeated`, and no request is
  sent.
- `models.TenantUpdate.Description` and `Attributes` are `models.Optional` fields: unset leaves
  the field out, `models.Null` sends null and `models.Some` sends the value; attributes replace the
  tenant's attributes as a whole, and an empty map sends `{}`, which removes them all. The
  `Attributes` of a `models.TenantRead` are nil when the reply holds null, as after an update
  that sent null, and an empty map that is not nil for `{}`.
- `TenantsService.WaitForSync(timeout, opts...)` returns a copy of the service whose `Create` the
  PDP container holds until the new tenant reaches its policy, for at most `timeout`, sent in
  `X-Wait-Timeout` as decimal seconds, such as `0.5`; `permit.WithSyncPolicy` sends
  `permit.SyncPolicyFail` or `permit.SyncPolicyIgnore` in `X-Timeout-Policy`. The copy shares no
  state with the service it came from. Only `Create` waits: any other call through the copy, a
  call from a client without `WithFactsViaPDP` and a `permit.SyncOption` that is not valid, in any
  place among the options, are errors that match `ErrInvalidConfig`, the last with the rule
  `wait-for-sync.policy.unknown`, and no request is sent.
- A key of a tenant, or of a user in it, is sent as one segment of the path, escaped; an empty
  key, `.` or `..` is an error that matches `ErrInvalidConfig`, and no request for the tenant is
  sent. `Delete` returns nil when the API answers 404, as the tenant is gone already, and
  `RemoveUser` when the user is not in the tenant. `Create`, `AddUser` and `BulkCreate` are sent
  again after a 429 only; the other calls are sent again after a 500, 502, 503 or 504 reply or a
  failed connection too.

### Resource actions

- The `ResourceActions` field of the client, a `*permit.ResourceActionsService`, lists, reads,
  creates, changes and deletes the actions of a resource of the environment of the client's
  scope. Each method takes the key or the ID of the resource first: `List` returns a page as a
  `*permit.Page[models.ResourceActionRead]` and `All` reads every page, 100 actions at a time;
  `Get` reads one action by its key or its ID, in place of v1's `Get`, `GetById` and
  `GetByKey`; `Create` takes a `models.ResourceActionCreate` and `Update` a
  `models.ResourceActionUpdate`, and each returns the action as a `*models.ResourceActionRead`;
  `Delete` deletes an action.
- v1's `ListByAttributes` is the `Attributes` of `permit.ResourceActionsListOptions`, which `List`
  and `All` send in the query parameters `attr_<name>`. Each is a `permit.AttributeFilter`, which
  `permit.AttributeEquals(name, value)` builds, as for the tenants. A filter without a name, a
  float64 that is NaN or an infinity, and a filter whose name an earlier filter has are errors
  that match `ErrInvalidConfig`, and no request is sent.
- Every call returns the SDK's errors, a `*permit.Error` for a reply with an error status, where
  v1's `List`, `Get`, `Create`, `Update` and `Delete` returned the error of the generated client.
- In `models.ResourceActionUpdate`, `Description` is a `models.Optional[string]` and `Attributes`
  a `models.Optional[models.Attributes]`, so an update can send null for them, which clears them.
- The keys of the resource and of the action are sent as segments of the path, escaped; an empty
  key, `.` or `..` is an error that matches `ErrInvalidConfig`, and no request for the call is
  sent. `Delete` returns nil when the API answers 404, as the action is gone already. `Create` is
  sent again after a 429 only; the other calls are sent again after a 500, 502, 503 or 504 reply
  or a failed connection too.

### Resource action groups

- The `ResourceActionGroups` field of the client, a `*permit.ResourceActionGroupsService`, lists,
  reads, creates, changes and deletes the action groups of a resource of the environment of the
  client's scope; each method takes the key or the ID of the resource first. `List` returns a
  page as a `*permit.Page[models.ResourceActionGroupRead]` and `All` reads every page, 100 action
  groups at a time; `Get` reads one action group by its key or its ID, in place of v1's `Get`,
  `GetById` and `GetByKey`; `Create` takes a `models.ResourceActionGroupCreate` and `Update` a
  `models.ResourceActionGroupUpdate`, and both return the action group as a
  `*models.ResourceActionGroupRead`; `Delete` deletes an action group.
- `Delete` sends
  `DELETE /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/action_groups/{action_group_id}`,
  the route of the action group. Up to v1.2.8, v1's `Delete` sent the route of the action of the
  resource whose key was the group's key, so it deleted that action, or failed and left the group
  in place.
- `Update` is new: v1 had no update of an action group. In `models.ResourceActionGroupUpdate`,
  `Description` and `Attributes` are `models.Optional` fields: unset leaves the field out,
  `models.Null` sends null, which clears it, and `models.Some` sends the value; `Name` is left
  out when empty, and `Actions` when nil, and an empty slice of `Actions` that is not nil sends
  `[]`. Set `Actions` in each update to the keys of the actions that the group keeps: an update
  that leaves them out may remove them all.
- The list sends no attribute filter: v1's `ListByAttributes` never sent its filter, and listed
  every action group of the resource. Filter the action groups that `List` or `All` return by
  their `Attributes` instead.
- The calls act on the environment of the client's scope, from `WithScope` or from the scope of
  the API key, which the client looks up once; a scope without an environment is an error that
  matches `ErrInvalidConfig`, and no request for the call is sent. Each call is sent with an
  environment-level API key, or with a key of a wider level and `WithScope`.
- A key of a resource or of an action group is sent as one segment of the path, escaped; an
  empty key, `.` or `..` is an error that matches `ErrInvalidConfig`, and no request for the call
  is sent. `Delete` returns nil when the API answers 404, as the action group is gone already.
  `Create` is sent again after a 429 only; the other calls are sent again after a 500, 502, 503 or
  504 reply or a failed connection too.

### Resource attributes

- The `ResourceAttributes` field of the client, a `*permit.ResourceAttributesService`, lists,
  reads, creates, changes and deletes the attributes of a resource of the environment of the
  client's scope. Each method takes the key or the ID of the resource first: `List` returns a page
  as a `*permit.Page[models.ResourceAttributeRead]` and `All` reads every page, 100 attributes at
  a time; `Get` reads one attribute by its key or its ID, in place of v1's `Get`, `GetById` and
  `GetByKey`; `Create` takes a `models.ResourceAttributeCreate` and `Update` a
  `models.ResourceAttributeUpdate`, and each returns the attribute as a
  `*models.ResourceAttributeRead`; `Delete` deletes an attribute.
- `List`, `All`, `Get`, `Create` and `Update` read an attribute of every type. v1's `List`, `Get`,
  `Create` and `Update` failed for an attribute of the type `object` or `object_array`, `Create`
  and `Update` after the API had created or changed it; the open enum `models.AttributeType` has
  constants for both, and keeps a type that the API adds later as it is, with `Known` reporting
  false for it.
- `models.ResourceAttributeRead` has `BuiltIn`, the `built_in` of the reply, which v1 dropped.
- Every call returns the SDK's errors, a `*permit.Error` for a reply with an error status, where
  v1's `List`, `Get`, `Create`, `Update` and `Delete` returned the error of the generated client.
- In `models.ResourceAttributeUpdate`, `Description` is a `models.Optional[string]`, so an update
  can send null for it, which clears it.
- The keys of the resource and of the attribute are sent as segments of the path, escaped; an
  empty key, `.` or `..` is an error that matches `ErrInvalidConfig`, and no request for the call
  is sent. `Delete` sends no query, and returns nil when the API answers 404, as the attribute is
  gone already. `Create` is sent again after a 429 only; the other calls are sent again after a
  500, 502, 503 or 504 reply or a failed connection too.

### Resource relations

- The `ResourceRelations` field of the client, a `*permit.ResourceRelationsService`, lists,
  reads, creates and deletes the relations of a resource of the environment of the client's
  scope; each method takes the key or the ID of the resource that has the relation first. `List`
  returns a page as a `*permit.Page[models.RelationRead]`, with the `TotalCount` and the
  `PageCount` of the API's reply, which v1's `List` dropped, and `All` reads every page, 100
  relations at a time; `Get` reads one relation by its key or its ID; `Create` takes a
  `models.RelationCreate` and returns the relation as a `*models.RelationRead`; `Delete` deletes a
  relation. The API has no update of a relation.
- `List` takes the resource first and a `*permit.ListOptions` next, where v1's `List` took the
  page and the number of relations before the resource.
- The calls act on the environment of the client's scope, from `WithScope` or from the scope of
  the API key, which the client looks up once; a scope without an environment is an error that
  matches `ErrInvalidConfig`, and no request for the call is sent. Each call is sent with an
  environment-level API key, or with a key of a wider level and `WithScope`.
- A key of a resource or of a relation is sent as one segment of the path, escaped; an empty
  key, `.` or `..` is an error that matches `ErrInvalidConfig`, and no request for the call is
  sent. `Delete` returns nil when the API answers 404, as the relation is gone already. `Create`
  is sent again after a 429 only; the other calls are sent again after a 500, 502, 503 or 504
  reply or a failed connection too.

### Roles

- The `Roles` field of the client, a `*permit.RolesService`, lists, reads, creates, changes and
  deletes the roles of the environment of the client's scope: `List` returns a page as a
  `*permit.Page[models.RoleRead]` and `All` reads every page, 100 roles at a time; `Get` reads one
  role by its key or its ID, in place of v1's `Get`, `GetById` and `GetByKey`; `Create` takes a
  `models.RoleCreate` and `Update` a `models.RoleUpdate`, and each returns the role as a
  `*models.RoleRead`; `Delete` deletes a role.
- The attributes of a role are a `models.Attributes`, whose values may be of any JSON type, in
  place of v1's `map[string]string`: v1 failed on a reply with a role whose attribute was a
  number, a boolean or an object.
- v1's `ListByAttributes` is the `Attributes` of `permit.RolesListOptions`, which `List` and `All`
  send in the query parameters `attr_<name>`, each a `permit.AttributeFilter`, as for the tenants.
- `AssignPermissions` and `RemovePermissions` return the role after the change, where v1 returned
  only an error; a nil slice of permissions sends `[]`.
- In `models.RoleUpdate`, `Permissions` and `Extends` are plain slices, each sent as a whole: nil
  leaves the list out, and the role keeps it; an empty slice sends `[]`, which clears it; and a
  list replaces it. `Description`, `Attributes` and `GrantedTo` are `models.Optional` fields, so
  an update can send null for them, which clears them; v1 could not send null for a description
  or attributes.
- v1's `AddParentRole` and `RemoveParentRole` are removed: they sent a route that the API does
  not serve, so each call failed with an error and changed no role. A role's parents are the roles
  that it extends: set them with the `Extends` of `Update`.
- `Ancestors` and `Descendants` are new: each returns the roles that the API lists as the
  ancestors or the descendants of a role, as a `[]models.RoleRead`, whether the reply holds them
  as a JSON array or as a paginated object, and an empty slice, not nil, when it holds none.
- `BulkReplace` is new: it creates or replaces many roles with one request,
  `PUT /v2/schema/{proj_id}/{env_id}/bulk/roles`, each a `models.RoleCreateBulk`, and returns the
  reply's lists of the roles that it created and of those that it replaced, as a
  `*models.RoleCreateBulkOperationResult`.
- A key of a role is sent as one segment of the path, escaped; an empty key, `.` or `..` is an
  error that matches `ErrInvalidConfig`, and no request for the call is sent. `Delete` returns
  nil when the API answers 404, as the role is gone already; a 404 to `RemovePermissions` is an
  error that matches `ErrNotFound`. `Create` is sent again after a 429 only; the other calls are
  sent again after a 500, 502, 503 or 504 reply or a failed connection too.

### Resource roles

- The `ResourceRoles` field of the client, a `*permit.ResourceRolesService`, lists, reads,
  creates, changes and deletes the roles of a resource of the environment of the client's scope,
  each method taking the key or the ID of the resource first: `List` returns a page as a
  `*permit.Page[models.ResourceRoleRead]` and `All` reads every page, 100 roles at a time; `Get`
  reads one role by its key or its ID; `Create` takes a `models.ResourceRoleCreate` and `Update` a
  `models.ResourceRoleUpdate`, and each returns the role as a `*models.ResourceRoleRead`; `Delete`
  deletes a role.
- `models.ResourceRoleRead` has the attributes of a role, a `models.Attributes` whose values may
  be of any JSON type, and the key of its resource, which v1's model dropped;
  `models.ResourceRoleCreate` and `models.ResourceRoleUpdate` have the attributes and `GrantedTo`,
  which v1's did not have.
- In `models.ResourceRoleUpdate`, `Permissions` and `Extends` are plain slices, each sent as a
  whole: nil leaves the list out of the request; an empty slice sends `[]`, which clears it; and a
  list replaces it. `Description`, `Attributes` and `GrantedTo` are `models.Optional` fields, so
  an update can send null for them.
- `AssignPermissions` and `RemovePermissions` take the permissions as a `[]string`, in place of
  v1's request models, and return the role after the change; a nil slice sends `[]`. Each
  permission is the bare key of an action of the resource, such as `read`, as the API adds the
  resource: it answers `document:read` with 404 to `AssignPermissions`, and removes nothing for it
  with `RemovePermissions`.
- `Ancestors` and `Descendants` take the place of v1's `GetAncestors` and `GetDescendants`: each
  returns the roles that the API lists as the ancestors or the descendants of a role of a
  resource, as a `[]models.ResourceRoleRead`, whether the reply holds them as a JSON array or as a
  paginated object, and an empty slice, not nil, when it holds none.
- v1's `AddParent` and `RemoveParent` are removed: they sent a route that the API does not serve,
  so each call failed with an error and changed no role. A role's parents are the roles of its
  resource that it extends: set them with the `Extends` of `Update`.
- A key of a resource or of a role is sent as one segment of the path, escaped; an empty key, `.`
  or `..` is an error that matches `ErrInvalidConfig`, and no request for the call is sent.
  `Delete` returns nil when the API answers 404, as the role is gone already; a 404 to
  `RemovePermissions` is an error that matches `ErrNotFound`. `Create` is sent again after a 429
  only; the other calls are sent again after a 500, 502, 503 or 504 reply or a failed connection
  too.

### Implicit grants

- The `ImplicitGrants` field of the client, a `*permit.ImplicitGrantsService`, creates and
  deletes the implicit grants of a role of a resource of the environment of the client's scope,
  its role derivations, and sets their conditions: `Create` takes a `models.DerivedRoleRuleCreate`
  and returns the rule as a `*models.DerivedRoleRuleRead`; `Delete` takes a
  `models.DerivedRoleRuleDelete`; `UpdateConditions` takes a `models.DerivationSettings` and
  returns the conditions as the API stores them. A `models.DerivationSettings`, there and in the
  `When` of a rule, always sends `no_direct_roles_on_object`, `false` too, as v1's constructor of
  the settings did: the PUT of the conditions replaces them.
- Each method takes the key or the ID of the resource first and then that of the role, as the
  route names them. v1's `Delete(ctx, roleId, resourceId, ...)` named its parameters the other way
  round and sent its first argument as the resource; `Delete` takes `resourceKey` first, as
  `Create` does: a v1 call that passed the resource first works unchanged, and one that passed the
  role first, as v1's names said, must swap its two arguments.
- A key of a resource or of a role is sent as one segment of the path, escaped; an empty key, `.`
  or `..` is an error that matches `ErrInvalidConfig`, and no request for the call is sent. A 404
  to `Delete` is an error that matches `ErrNotFound`, as its body names the rule to delete.
  `Create` is sent again after a 429 only; `Delete` and `UpdateConditions` are sent again after a
  500, 502, 503 or 504 reply or a failed connection too.

### User attributes

- The `UserAttributes` field of the client, a `*permit.UserAttributesService`, lists, reads,
  creates, changes and deletes the attributes of the users of the environment of the client's
  scope: the schema of what a user may hold, not the values of a user. v1 sent these routes only
  through its generated client. `List` returns a page as a
  `*permit.Page[models.ResourceAttributeRead]` and `All` reads every page, 100 attributes at a
  time; `Get` reads one attribute by its key or its ID; `Create` takes a
  `models.ResourceAttributeCreate` and `Update` a `models.ResourceAttributeUpdate`, and each
  returns the attribute as a `*models.ResourceAttributeRead`, the models of the attributes of a
  resource, as the API takes and returns them; `Delete` deletes an attribute.
- No call sends `resource_id`, which the API's documentation lists on each route, so the calls
  act on the attributes of the users alone; `ResourceAttributes` acts on those of another
  resource. `List`, `All`, `Get`, `Create` and `Update` read an attribute of every type, `object`
  and `object_array` included, and keep a type that the API adds later as it is.
- The calls act on the environment of the client's scope, from `WithScope` or from the scope of
  the API key, which the client looks up once; a scope without an environment is an error that
  matches `ErrInvalidConfig`, and no request for the call is sent. Each call is sent with an
  environment-level API key, or with a key of a wider level and `WithScope`.
- The key of an attribute is sent as one segment of the path, escaped; an empty key, `.` or `..`
  is an error that matches `ErrInvalidConfig`, and no request for the call is sent. `Delete`
  sends no query, and returns nil when the API answers 404, as the attribute is gone already.
  `Create` is sent again after a 429 only; the other calls are sent again after a 500, 502, 503
  or 504 reply or a failed connection too.

### Condition sets

- The `ConditionSets` field of the client, a `*permit.ConditionSetsService`, lists, reads,
  creates, changes and deletes the condition sets of the environment of the client's scope, its
  user sets and resource sets: `List` returns a page as a `*permit.Page[models.ConditionSetRead]`
  and `All` reads every page, 100 sets at a time; `Get` reads one set by its key or its ID, in
  place of v1's `Get`, `GetById` and `GetByKey`; `Create` takes a `models.ConditionSetCreate` and
  `Update` a `models.ConditionSetUpdate`, and each returns the set as a
  `*models.ConditionSetRead`; `Delete` deletes a set.
- In `models.ConditionSetUpdate`, `Description` and `ParentID` are `models.Optional[string]`
  fields, so an update can send null for them, which clears the description or leaves the set
  without a parent.
- `List` and `All` read the list whether the API answers it as a JSON array or as the paginated
  object, as v1.3.0 does. A reply in 200-299 whose body is empty, `null`, or an object without a
  `data` array is an error that names the model, where v1.3.0 returned an empty list. The `Type`
  and the `Search` of `permit.ConditionSetsListOptions`, which v1 did not send, are sent in the
  query only when they are set.
- `Ancestors` and `Descendants`, which v1 sent only through its generated client, are new: each
  returns a page of the sets that the API lists as the ancestors or the descendants of a set, as
  a `*permit.Page[models.ConditionSetRead]`, and `AncestorsAll` and `DescendantsAll` read them.
  The API reads no page on these routes: page 2 and page 50 hold the same sets as page 1, so the
  iterators yield the sets of the first page once, send two more requests, and stop.
- `models.ConditionSetType` is an open enum, with `ConditionSetTypeUserSet` and
  `ConditionSetTypeResourceSet`: a set of a type that the API adds later is read, where v1 failed
  on it. The conditions of a set are a `models.Attributes`, whose numbers keep every digit.
- `models.ConditionSetRead.RenderIssue` says why the API cannot generate the policy of the set,
  as a `*models.ConditionSetRenderIssueRead` with a code, the open enum `models.RenderIssueCode`,
  a message and the time the API first found it, or is nil when the API knows of no issue.
- A user set takes no resource: `Create` refuses a user set with a `ResourceID` before any
  request, with an error that matches `ErrInvalidConfig`. Only a resource set has a resource.
- A key of a set is sent as one segment of the path, escaped; an empty key, `.` or `..` is an
  error that matches `ErrInvalidConfig`, and no request for the call is sent. `Delete` returns nil
  when the API answers 404, as the set is gone already. `Create` is sent again after a 429 only;
  the other calls are sent again after a 500, 502, 503 or 504 reply or a failed connection too.

### Condition set rules

- The `ConditionSetRules` field of the client, a `*permit.ConditionSetRulesService`, lists,
  creates and deletes the condition set rules of the environment of the client's scope, each of
  which grants the users of a user set a permission on the resources of a resource set, in place
  of v1's `ConditionSets.ListSetPermissions`, `AssignSetPermissions` and `UnassignSetPermissions`:
  `List` returns a page as a `*permit.Page[models.ConditionSetRuleRead]` and `All` reads every
  page, 100 rules at a time; `Create` takes a `models.ConditionSetRuleCreate` and returns the
  rules of the API's reply as a `[]models.ConditionSetRuleRead`; `Delete` takes a
  `models.ConditionSetRuleRemove`.
- The `UserSet`, `Permission` and `ResourceSet` of `permit.ConditionSetRulesListOptions` are sent
  in the query only when they are set, where v1.3.0 sent `user_set=`, `permission=` and
  `resource_set=` on every call, and `All` reads past the first page, where v1.3.0 read only the
  API's first page of 30 rules.
- The routes of the rules start with `/v2/facts/`, but only the API serves them: a client with
  `WithFactsViaPDP` sends them to the API, and no call waits for sync. A 404 to `Delete`, whose
  body names the rule, is an error that matches `ErrNotFound`, never nil; the API answers 404 to
  the delete of a rule that the environment does not hold. The API answers 409 to a second create
  of the same rule, an error that matches `ErrConflict`, so `Create` is sent again after a 429
  only; the other calls are sent again after a 500, 502, 503 or 504 reply or a failed connection
  too.

### Users

- The `Users` field of the client, a `*permit.UsersService`, lists, reads, creates, syncs,
  changes and deletes the users of an environment, and assigns and unassigns their roles: `List`
  returns a page as a `*permit.Page[models.UserRead]`, with the counts of the reply, and `All`
  reads every page, 100 users at a time; `permit.UsersListOptions` filters the list with `Search`
  and `Role`; `Get` reads one user by its key or its ID, in place of v1's `Get`, `GetById` and
  `GetByKey`; `Create` takes a `models.UserCreate` and `Update` a `models.UserUpdate`; `Delete`
  deletes a user.
- `AssignRole` takes a `models.UserRoleCreate`, a role in a tenant or on a resource instance, in
  place of v1's `AssignRole` and `AssignResourceRole`, and returns a `*models.RoleAssignmentRead`;
  an empty tenant is left out of the request, where v1 sent it empty. `UnassignRole` takes a
  `models.UserRoleRemove`, in place of v1's `UnassignRole` and `UnassignResourceRole`, and returns
  only an error, where v1 returned a `*models.UserRead`: nil for a reply in 200-299, a 204 without
  a body or a 200 with the role assignment, and an error that matches `ErrNotFound` for a 404, as
  its body, not its path, names the role to remove.
- `Sync`, in place of v1's `SyncUser`, sends the user in one request,
  `PUT /v2/facts/{proj_id}/{env_id}/users/{user_id}`, which creates the user or updates it, where
  v1's `SyncUser` read the user and then sent a `PATCH` of the fields that were set, or a `POST`.
  The API keeps each of `Email`, `FirstName`, `LastName` and `Attributes` that the
  `models.UserCreate` leaves out, as v1's `SyncUser` did. The request also sends the
  `RoleAssignments` of the `models.UserCreate`: a sync with them adds their roles to the roles
  that the user has already, and a sync without them keeps the user's roles. It returns a
  `*permit.UserSyncResult`, with the user as the API stores it and `Created`, true for a reply of
  201 and false for a 200. Two syncs of a new user at once can both find no user: the API creates
  the user for one and answers the other with 409 without a change, so `Sync` sends its request
  again after a 409, which replaces the user. The client's own `SyncUser` is gone: call
  `client.Users.Sync`.
- `models.UserCreate.RoleAssignments` assigns roles with a create or a sync, each a
  `models.UserRoleCreate` in a tenant or on a resource instance. `models.UserRead` adds
  `CreatedAt`, `UpdatedAt` and `AssociatedTenants`, the tenants in which the user has a role, and
  leaves out `Roles`, which the API's spec marks deprecated. Each field of `models.UserUpdate` is
  a `models.Optional`: unset leaves the field out, `models.Null` sends null and `models.Some`
  sends the value; attributes replace the user's attributes as a whole.
- `BulkCreate` and `BulkReplace` take a `[]models.UserCreate` and `BulkDelete` the keys or IDs of
  users, which v1 could not send: each sends them all, in order, in one request to
  `/v2/facts/{proj_id}/{env_id}/bulk/users`, as a JSON object that holds them in `operations` or
  `idents`, an empty array for nil, and returns only an error, reading no body from a reply in
  200-299, as the reply has no fields. A 404 to `BulkDelete`, whose body names the users, is an
  error that matches `ErrNotFound`.
- The calls are calls of the facts API: they act on the environment of the client's scope, or,
  with `WithFactsViaPDP`, go to the PDP container under `/facts/users` and `/facts/bulk/users`.
  Each is sent with an environment-level API key, or higher.
  `UsersService.WaitForSync(timeout, opts...)` returns a copy whose `Create`, `Sync`, `Update`,
  `AssignRole` and `UnassignRole` the PDP container holds until the change reaches its policy;
  any other call through the copy, and a call from a client without `WithFactsViaPDP`, is an
  error that matches `ErrInvalidConfig`, and no request is sent.
- A key of a user is sent as one segment of the path, escaped; an empty key, `.` or `..` is an
  error that matches `ErrInvalidConfig`, and no request for the user is sent. `Delete` returns
  nil when the API answers 404, as the user is gone already. A reply in 200-299 that is not a
  user, or not a role assignment to `AssignRole`, an empty body too, is an error that names the
  model. `Create`, `AssignRole` and `BulkCreate` are sent again after a 429 only; the other calls
  are sent again after a 500, 502, 503 or 504 reply or a failed connection too.

### Role assignments

- The `RoleAssignments` field of the client, a `*permit.RoleAssignmentsService`, lists, assigns
  and unassigns the roles that the users of an environment have in its tenants and on its
  resource instances, in place of v1's `RoleAssignments`: `List` returns a page as a
  `*permit.Page[models.RoleAssignmentRead]`, and `All` reads every page, 1000 role assignments at
  a time, the most that the route gives; `ListDetailed` and `AllDetailed` do the same with
  `models.RoleAssignmentDetailedRead`, whose user, role, tenant and resource instance are objects.
  A page without role assignments has an empty `Data`, not nil.
- `permit.RoleAssignmentsListOptions` filters the lists with `Users`, `Roles` and `Tenants`, each
  a list of keys sent in its query parameter once for each key, `Resource`, the key or ID of a
  resource, whose instances' role assignments the lists keep, and `ResourceInstance`; a filter
  that is not set is not sent. `Users.GetAssignedRoles` of v1 is a `List` with `Users` and
  `Tenants`. A `Resource` or a `ResourceInstance` that the environment does not have is an error
  that matches `ErrNotFound`, as the API answers it with a 404.
- `ListDetailed` reads `GET /v2/facts/{proj_id}/{env_id}/role_assignments/detailed`, where v1
  sent the deprecated query parameter `detailed=true` to the list; no call sends `detailed`,
  `include_total_count` or `return_deleted`.
- `Assign` takes a `models.RoleAssignmentCreate` and returns the `*models.RoleAssignmentRead`; an
  empty tenant is left out of the request, where v1's model sent it empty. `Unassign` takes a
  `models.RoleAssignmentRemove` and returns only an error: nil for a reply in 200-299, and an
  error that matches `ErrNotFound` for a 404, as its body, not its path, names the role to
  remove. v1 had both only in its generated client.
- `BulkAssign` takes a `[]models.RoleAssignmentCreate` and a
  `*permit.RoleAssignmentsBulkAssignOptions`, and returns the `*models.BulkRoleAssignmentReport`
  of the reply; `BulkUnassign` takes a `[]models.RoleAssignmentRemove`, whose tenant each item
  holds, and returns the `*models.BulkRoleUnAssignmentReport`. Each sends its role assignments as
  a JSON array in one request to `/v2/facts/{proj_id}/{env_id}/role_assignments/bulk`, in place of
  v1's `Roles.BulkAssignRole` and `Roles.BulkUnAssignRole`; an empty tenant is left out of an
  assignment, and nil is sent as `[]`, where v1 sent `null`. The `MissingUserPolicy` of the
  options sends the query parameter `missing_user_policy`, which v1 never sent, only when it is
  set; `models.MissingUserPolicy` is an open enum, with `MissingUserPolicyFail`,
  `MissingUserPolicyIgnore` and `MissingUserPolicyCreate`, and a value that the SDK does not know
  is sent as it is. A 404 to either is an error that matches `ErrNotFound`.
- The calls are calls of the facts API: they act on the environment of the client's scope, or,
  with `WithFactsViaPDP`, go to the PDP container under `/facts/role_assignments`. Each is sent
  with an environment-level API key, or higher. `RoleAssignmentsService.WaitForSync(timeout,
  opts...)` returns a copy whose `Assign` and `Unassign` the PDP container holds until the change
  reaches its policy; a list or a bulk call through the copy, and a call from a client without
  `WithFactsViaPDP`, is an error that matches `ErrInvalidConfig`, and no request is sent.
- `Assign` and `BulkAssign` are sent again after a 429 only; the other calls are sent again after
  a 500, 502, 503 or 504 reply or a failed connection too. A reply in 200-299 to `Assign` that is
  not a role assignment, to a bulk call that is not its report, or to a list that is not a list of
  role assignments, an empty body too, is an error that names the model.

### Resource instances

- The `ResourceInstances` field of the client, a `*permit.ResourceInstancesService`, lists,
  reads, creates, changes and deletes the resource instances of an environment: `List` returns a
  page as a `*permit.Page[models.ResourceInstanceRead]`, with the counts of a paginated reply, and
  `All` reads every page, 100 instances at a time; `Get` reads one instance, named as
  `<resource>:<key>`, such as `document:doc-1`, or by its ID; `Create` takes a
  `models.ResourceInstanceCreate` and `Update` a `models.ResourceInstanceUpdate`; `Delete` deletes
  an instance.
- `ListDetailed` and `AllDetailed` send `GET /v2/facts/{proj_id}/{env_id}/resource_instances/detailed`
  and return each instance as a `models.ResourceInstanceDetailedRead`, with its `Relationships`, the
  relationship tuples of the instance. v1's `ListDetailed` sent the list with `detailed=true`, a
  parameter that the API's spec marks deprecated, and read the reply into a model without the
  relationships, so it never returned them.
- `permit.ResourceInstancesListOptions` filters the lists with `Tenant`, `Resource` and `Search`.
  `Search` is the API's text search, a list of texts, each sent in a `search` parameter of its
  own: it matches a key that holds the text, not only the key equal to it. v1's `keyFilter` went
  out in the same parameter; the API's spec has no filter of one key.
- `Create` refuses an instance without a `Tenant`, with an error that matches `ErrInvalidConfig`
  and the rule `resource-instance.tenant.empty`, and sends no request; v1 sent the instance
  without a tenant. `Update` sends the attributes alone, as `models.ResourceInstanceUpdate` holds
  nothing else: unset leaves them out, `models.Some` of a map replaces them as a whole, `{}` too,
  which removes every attribute, and `models.Null` sends null.
- `BulkReplace` takes a `[]models.ResourceInstanceCreate`, which the API's documentation says it
  creates or replaces, and `BulkDelete` the instances as `<resource>:<key>`, not their IDs, which
  the API answers with 422; v1 could send neither: each sends them all, in order, in one request to
  `/v2/facts/{proj_id}/{env_id}/bulk/resource_instances`, as a JSON object that holds them in
  `operations` or `idents`, an empty array for nil, and returns only an error, as the reply has
  no fields. `BulkReplace` refuses an instance without a `Tenant`, as `Create` does, with an
  error that matches `ErrInvalidConfig`, names the instance's index and has the rule
  `resource-instance.tenant.empty`, and sends no request. A 404 to `BulkDelete`, whose body names
  the instances, is an error that matches `ErrNotFound`.
- The calls are calls of the facts API: they act on the environment of the client's scope, or,
  with `WithFactsViaPDP`, go to the PDP container under `/facts/resource_instances` and
  `/facts/bulk/resource_instances`. Each is sent with an environment-level API key, or higher.
  `ResourceInstancesService.WaitForSync(timeout, opts...)` returns a copy whose `Create` and
  `Update` the PDP container holds until the change reaches its policy; any other call through
  the copy, and a call from a client without `WithFactsViaPDP`, is an error that matches
  `ErrInvalidConfig`, and no request is sent.
- An instance is sent as one segment of the path, escaped, with its `:` as it is; an empty one,
  `.` or `..` is an error that matches `ErrInvalidConfig`, and no request for the instance is
  sent, and so is `Get` of the instance `detailed`, with the rule `path.instance-id.detailed`, as
  that path is the route of the detailed list. `Delete` returns nil when the API answers 404, as
  the instance is gone already. A reply in 200-299 that is not an instance, an empty body too, is
  an error that names the model. `Create` is sent again after a 429 only; the other calls are
  sent again after a 500, 502, 503 or 504 reply or a failed connection too.

### Relationship tuples

- The `RelationshipTuples` field of the client, a `*permit.RelationshipTuplesService`, lists,
  creates and deletes the relationship tuples of an environment, in place of v1's
  `RelationshipTuples`: `List` returns a page as a `*permit.Page[models.RelationshipTupleRead]`,
  and `All` reads every page, 100 relationship tuples at a time, the most that the route gives;
  `ListDetailed` and `AllDetailed` do the same with `models.RelationshipTupleDetailedRead`. A page
  without relationship tuples has an empty `Data`, not nil.
- `permit.RelationshipTuplesListOptions` filters the lists with `Tenant`, `Subject`, `Relation`,
  `Object`, `SubjectType` and `ObjectType`, each sent in its query parameter only when it is set;
  v1 had no filter of the subject's or the object's resource.
- `ListDetailed` reads `GET /v2/facts/{proj_id}/{env_id}/relationship_tuples/detailed`, where v1
  sent the deprecated query parameter `detailed=true` to the list; no call sends `detailed` or
  `include_total_count`.
- `Create` takes a `models.RelationshipTupleCreate` and returns the
  `*models.RelationshipTupleRead`; an empty tenant is left out of the request. `Delete` takes a
  `models.RelationshipTupleDelete` and returns only an error: nil for a reply in 200-299, also
  for the 204 that the API answers when the relationship tuple does not exist, and an error that
  matches `ErrNotFound` for a 404, as its body, not its path, names the relationship tuple to
  delete.
- `BulkCreate` takes a `[]models.RelationshipTupleCreate` and `BulkDelete` a
  `[]models.RelationshipTupleDelete`, in place of the `models.RelationshipTupleCreateBulkOperation`
  and the `models.RelationshipTupleDeleteBulkOperation` that v1's took, and each sends them in
  one request to `/v2/facts/{proj_id}/{env_id}/relationship_tuples/bulk`, in the `operations` or
  the `idents` of that body; nil is sent as `[]`, where v1 sent `null`. Each returns only an
  error, nil for any reply in 200-299, whose body it does not read, as the API's spec gives the
  reply no field; v1 returned nil for an empty body, and an error for any other body that was
  neither a JSON object nor `null`, or that came without a JSON `Content-Type`. A 404 to either
  is an error that matches `ErrNotFound`.
- The calls are calls of the facts API: they act on the environment of the client's scope, or,
  with `WithFactsViaPDP`, go to the PDP container under `/facts/relationship_tuples`. Each is sent
  with an environment-level API key, or higher. `RelationshipTuplesService.WaitForSync(timeout,
  opts...)` returns a copy whose `Create` the PDP container holds until the new relationship tuple
  reaches its policy; any other call through the copy, a bulk call too, and a call from a client
  without `WithFactsViaPDP`, is an error that matches `ErrInvalidConfig`, and no request is sent.
- `Create` and `BulkCreate` are sent again after a 429 only; the other calls are sent again after
  a 500, 502, 503 or 504 reply or a failed connection too. A reply in 200-299 to `Create` that is
  not a relationship tuple, or to a list that is not a list of relationship tuples, an empty body
  too, is an error that names the model.

### Proxy configs

- The `ProxyConfigs` field of the client, a `*permit.ProxyConfigsService`, lists, reads,
  creates, changes and deletes the proxy configs of the environment of the client's scope, in
  place of v1's `ProxyConfigs`: `List` returns a page as a `*permit.Page[models.ProxyConfigRead]`
  and `All` reads every page, 100 configs at a time; `Get` takes the key or the ID of a config, in
  place of v1's `Get`, `GetByKey` and `GetById`; `Create` takes a `models.ProxyConfigCreate`, and
  `Update` a `models.ProxyConfigUpdate`, each as a struct literal; `Delete` returns nil when the
  API answers 404, as the config is gone already.
- The secret of a proxy config is a `models.ProxySecret`, a union of three branches, one of which
  is set, as the config's `models.AuthMechanism` names it: `Basic`, a credential of the form
  `user:password`, and `Bearer`, a token, each a `*models.Secret`, and `Headers`, a
  `map[string]models.Secret` of the headers that the Permit proxy adds to a request. Create and
  Update send a secret of headers as a JSON object, which v1 could not send, and the two others
  as a string. A reply's secret is read as its form and the config's auth mechanism say: a JSON
  object as `Headers`, which v1 could not read, and a string as `Basic` when the auth mechanism
  is `Basic`, and as `Bearer` otherwise.
- The branch of the secret decides the auth mechanism: Create and Update always send one, the
  `AuthMechanism` of the call, or, when it is empty, the mechanism of the branch that the secret
  sets. Each of these is an error that matches `ErrInvalidConfig`, and no request is sent: a
  secret that sets no branch, or more than one; a branch whose credential is empty, such as a
  `Bearer` of the empty string, `Headers` without a header, or a header whose value is empty; and
  an `AuthMechanism` of the SDK's constants that names another branch than the one that the
  secret sets. An auth mechanism that the SDK does not know is sent as it is.
- A `models.ProxySecret` prints `[REDACTED]` in place of each credential with `fmt` and every
  verb, `String`, `GoString` and `MarshalJSON`, so a printed, logged or encoded config holds no
  credential, while the request of a create or an update holds the credentials themselves. A
  `models.ProxySecret` that sets no branch encodes as `null`, as it decodes from `null`. The
  client adds each credential of at least 8 bytes that a call sends or returns to the
  credentials that it keeps out of its errors and its log lines, as it does its own API key, the
  value of each header of a secret of headers too, also where the body of an error reply echoes
  it. It replaces each of them wherever it appears in a later error or log line of the client,
  so a secret of headers should hold only credentials: the value of a header that is not one,
  such as a region, is replaced in those too, also inside a request ID or a path.
- An update always sends the secret, as the API answers an update without it with a 422. Create
  and Update are sent again after a 429 only: the API adds the mapping rules of an update to
  those that it stores, and removes one only when its `ShouldDelete` is set, so a second request
  could add or remove a rule again. The other calls are sent again after a 500, 502, 503 or 504
  reply or a failed connection too.
- The routes of the proxy configs start with `/v2/facts/`, but only the API serves them: a client
  with `WithFactsViaPDP` sends them to the API, and no call waits for sync. A key is sent as one
  segment of the path, escaped; an empty key, `.` or `..` is an error that matches
  `ErrInvalidConfig`, and no request is sent.
- `models.MappingRule` and `models.MappingRuleUpdate`, which adds `ShouldDelete`, map a URL and
  an HTTP method to a resource and an action, which `Client.CheckURL` decides on.
  `models.AuthMechanism`, `models.Methods` and `models.URLType` are open enums.

### Groups

- The `Groups` field of the client, a `*permit.GroupsService`, lists, reads, creates and deletes
  the groups of the environment of the client's scope, and assigns, lists and removes the users of
  a group, which v1 could not do: `Create` takes a `models.GroupCreate` and returns a
  `*models.GroupRead`; `Get` reads one group by its instance key; `List` returns a page as a
  `*permit.Page[models.GroupReadSchema]` and `All` reads every page, 100 groups at a time;
  `AssignUser` and `RemoveUser` take the key or the ID of a user and a `models.GroupAssignUser`,
  which names the tenant of the membership; `ListUsers` returns a page as a
  `*permit.Page[models.GroupUserReadSchema]` and `AllUsers` reads every page; `Delete` deletes a
  group.
- `List` and `Get` send `GET /v2/schema/{proj_id}/{env_id}/groups/direct` and
  `/groups/direct/{group_instance_key}`; the SDK never sends the GET of `/groups` or of
  `/groups/{group_instance_key}`, which the API's spec marks deprecated. The `Tenant`, `Resource`
  and `Search` of `permit.GroupsListOptions` are sent in the query only when they are set.
- The calls act on the environment of the client's scope, from `WithScope` or from the scope of
  the API key, which the client looks up once, and each is sent with an environment-level API key,
  or with a key of a wider level and `WithScope`.
- An instance key of a group and a key of a user are sent as they are given, each as one segment
  of the path, escaped, a key in the shape of a UUID too; an empty key, `.` or `..` is an error that
  matches `ErrInvalidConfig`, and no request for the call is sent. `Delete` returns nil when the API
  answers 404, as the group is gone already; a 404 to `RemoveUser`, whose body names the tenant of
  the membership, is an error that matches `ErrNotFound`. `Create`, `AssignUser`, `AssignRole` and
  `AssignGroup` are sent again after a 429 only; the other calls are sent again after a 500, 502,
  503 or 504 reply or a failed connection too.
- `AssignRole` and `RemoveRole` of `GroupsService` assign a role on a resource instance to a group
  and remove it, with a `models.GroupAddRole`, which names the role, its resource, the resource
  instance and the tenant. The API's documentation says that the assignment creates a "derivation
  from the member role to this role", so the role applies to the members of the group through the
  environment's ReBAC model; what a decision of the PDP then allows a member is not confirmed yet.
  `ListRoles` returns a page of the roles of a group, a `*permit.Page[models.GroupRoleReadSchema]`,
  and `AllRoles` reads every page.
- `AssignGroup` and `RemoveGroup` assign a group to a group and remove it, with a
  `models.GroupAssignment`, which names the other group by the plain key of its instance, such as
  `backend`; the API answers `group:backend` with 404. `ListChildren` and `ListParents` return a
  page of the child or the parent groups of a group as a `*permit.Page[models.GroupReadSchema]`,
  and `AllChildren` and `AllParents` read every page. A 404 to `RemoveRole` or `RemoveGroup`, whose
  bodies name what they remove, is an error that matches `ErrNotFound`.

### PDPs

- The `PDPs` field of the client, a `*permit.PDPsService`, asks the PDPs of the environment of
  the client's scope to read their data again, which v1 could not: `Refresh` every PDP of the
  environment, with `POST /v2/pdps/{proj_id}/{env_id}/configs/refresh`, and `RefreshPDP` one by
  its ID, with `POST /v2/pdps/{proj_id}/{env_id}/configs/{pdp_id}/refresh`. Each takes a
  `models.PDPDataRefreshRequest`, whose zero value sends `{}`, and returns the
  `*models.PDPDataRefreshResponse`, the ID of the update and the IDs of the PDPs that it asks.
  `ShardID` is an `*int`, so a pointer to 0 sends the shard 0; the API's documentation says that
  only a refresh of one PDP takes it.
- Each refresh is sent with an environment-level API key, or higher, and again after a 500, 502,
  503 or 504 reply or a failed connection, as after a 429, as a second refresh asks the PDPs to
  read the same data again. The ID of a PDP is sent as one segment of the path, escaped; an empty
  ID, `.` or `..` is an error that matches `ErrInvalidConfig`, and no request is sent.
- `List` returns a page of the configurations of the PDPs of the environment of the client's scope,
  with `GET /v2/pdps/{proj_id}/{env_id}/configs`, as a `*permit.Page[models.PDPConfig]`, and `All`
  reads every page, 100 configurations at a time; v1 read the list only through its generated
  client. Each is sent with an environment-level API key, or higher, and again after a 500, 502, 503
  or 504 reply or a failed connection, as after a 429. The reply can hold the PDP's API key and
  its token for the OPAL server, which `models.PDPConfig` has no field for, so the SDK never reads
  them from the list: no page or configuration holds them, and printing, logging or encoding one
  cannot show them. Those that the reply holds join the client's set of credentials all the same, so
  that a later error or log line of the client that echoes them holds the marker.
  `EnvironmentsService.Stats` returns those of its own reply, each in a `models.Secret`.

### Audit logs

- The `AuditLogs` field of the client, a `*permit.AuditLogsService`, lists and reads the audit
  logs of the environment of the client's scope, the decisions that its PDPs made, which v1 could
  not: `List` returns a page as a `*permit.Page[models.AuditLogModel]`, with the counts of the
  reply, and `All` reads every page, 100 audit logs at a time, the most that the route gives;
  `Get` takes the ID of an audit log and returns the `*models.DetailedAuditLogModel`, with the
  decision log of the engine of the PDP and the objects that the decision names.
- `permit.AuditLogsListOptions` filters the lists with `PDPID`, `Users`, `Decision`, `Resources`,
  `Tenant`, `Action`, `TimestampFrom`, `TimestampTo`, `SortBy` and `Query`, each sent in its query
  parameter only when it is set: `Users` and `Resources` as the parameter repeated for each value,
  in order, `Decision`, a `*bool`, as `false` too, and the timestamps, each an `*int64`, as `0`
  too. `models.AuditLogQueryType` and `models.AuditLogSortKey` are open enums; without `Query`,
  the API lists the audit logs of the checks alone, and `models.AuditLogQueryTypeNone` lists
  those of every query.
- The input, the result and the context of a decision, and its decision log, are
  `json.RawMessage`, the JSON of the reply as it is: the JSON `null` when the reply holds null,
  and nil when the field is absent. The values of an audit log, such as the attributes of a user
  under a name such as token, do not join the credentials that the client keeps out of its errors
  and log lines.
- Each call is sent with an environment-level API key, or higher, and again after a 500, 502,
  503 or 504 reply or a failed connection, as after a 429. The ID of an audit log is sent as one
  segment of the path, escaped; an empty ID, `.` or `..` is an error that matches
  `ErrInvalidConfig`, and no request is sent.

### Policy guards (early access)

- The `PolicyGuards` field of the client, a `*permit.PolicyGuardsService`, calls the policy
  guards of the organization, which v1 could not: `CreateScope` takes a
  `models.PolicyGuardScopeCreate` and returns a `*models.PolicyGuardScopeRead`; `GetScope` reads
  one scope by its key or its ID; `ListScopes` returns a page as a
  `*permit.Page[models.PolicyGuardScopeRead]`, and `AllScopes` reads every page, 100 scopes at a
  time unless `PerPage` asks for another number; `DeleteScope` returns nil when the API answers
  404, as the scope is gone already. `AssociateProject` and `DisassociateProject` take a
  `models.PolicyGuardScopeAssociate`, which names a project for the scope to guard or to stop
  guarding. `CreateRule` takes a `models.PolicyGuardRuleCreate`, `DeleteRule` a
  `models.PolicyGuardRuleItem`, and `ListRules` and `AllRules` read the
  `models.PolicyGuardRuleRead` of a scope.
- The API marks these routes as early access (EAP), and may change them before they are
  generally available; the README's Early access section lists the services that call such
  routes.
- `AssociateProject` and `CreateRule` return the `*models.TaskResultPolicyGuardScopeRead` of the
  task that applies the rules of the scope in the background. `permit.TaskOptions` sends its
  `Wait`, in seconds, for the API to wait for the task, as for `CopyResult`; a `Wait` less than
  zero is an error that matches `ErrInvalidConfig`, with the rule `task.wait.negative`, and no
  request is sent. Both are sent again only after a 429, as is `CreateScope`; the other calls
  also after a 500, 502, 503 or 504 reply or a failed connection.
- Each call is sent with an organization-level API key and needs no scope of the client. With a
  key of a narrower level, `ListScopes` and `AllScopes` return no scopes and no error, and each
  other call returns an error. The key of a scope is sent as one segment of the path, escaped; an
  empty key, `.` or `..` is an error that matches `ErrInvalidConfig`, and no request is sent.
  `DisassociateProject` and `DeleteRule` name what they remove in the body, so they return a 404
  as an error that matches `ErrNotFound`.

### User invites

- The `UserInvites` field of the client, a `*permit.UserInvitesService`, lists, reads, creates,
  changes, approves and deletes the user invites of the environment of the client's scope, which
  v1 could not do: `Create` takes a `models.ElementsUserInviteCreate` and returns a
  `*models.ElementsUserInviteRead`; `Get` reads one invite by its ID; `Update` takes a
  `models.ElementsUserInviteUpdate`; `List` returns a page as a
  `*permit.Page[models.ElementsUserInviteRead]`, with the counts of the reply, and `All` reads
  every page, 100 invites at a time unless `PerPage` asks for another number; `Approve` takes a
  `models.ElementsUserInviteApprove` and returns the `*models.UserRead` of the API's reply;
  `Delete` returns nil when the API answers 404, as the invite is gone already.
  `models.UserInviteStatus` is an open enum.
- The spec requires each field of a create, of an update and of an approval, so the request
  holds each, also when it is empty, but a key, a first name, a last name or a resource instance
  that is unset: an update that sets each of them sends the whole invite, and `Approve` sends
  `{}` for nil `Attributes`.
  The `Role`, `Tenant` and `Search` of `permit.UserInvitesListOptions` are sent in the query only
  when they are set.
- `ResourceInstanceID` of `models.ElementsUserInviteCreate` and of
  `models.ElementsUserInviteUpdate` is a `models.Optional[string]`: `models.Some(id)` sends the
  ID, and `models.Null[string]()` sends null for an invite without a resource instance, one whose
  target is a tenant, which the API takes on a create and on an update, and answers without an
  ID. `Key`, `FirstName` and `LastName` of both are each a `models.Optional[string]` too:
  `models.Null[string]()` sends null for an invite without a key, which Permit Elements approves
  with a token whose verified email is the invite's, or without a name; the API refuses an empty
  key. On both `Create` and `Update`, unset leaves each of the four fields out, though the spec
  requires it, so set it with `models.Some` or `models.Null`.
  `models.ElementsUserInviteRead.ResourceInstanceID` is empty when the reply holds no ID, and its
  `Key`, `FirstName` and `LastName` are empty when the reply holds null for them.
- The routes of the user invites start with `/v2/facts/`, but a client with `WithFactsViaPDP`
  sends them to the API too, and no call waits for sync. Each call is sent with an
  environment-level API key, or with a key of a wider level and `WithScope`. `Create` and
  `Approve` are sent again after a 429 only; the other calls are sent again after a 500, 502, 503
  or 504 reply or a failed connection too. The ID of an invite is sent as one segment of the
  path, escaped; an empty ID, `.` or `..` is an error that matches `ErrInvalidConfig`, and no
  request is sent.

### Elements

- The `Elements` field of the client, a `*permit.ElementsService`, logs in to Permit Elements as
  a user of the application in a tenant: `LoginAs` takes a `models.UserLoginRequestInput`, whose
  `UserID` and `TenantID` are both sent also when empty, sends
  `POST /v2/auth/elements_login_as`, a route that the published spec of the API does not list,
  and returns the `*models.EmbeddedLoginRequestOutput`.
- `LoginAs` sends no lookup of the scope of the API key and reads none of `WithScope`, as the
  route names no project and no environment; v1 looked the scope up first when the client had no
  context, and returned an error without the login when the context had no project and no
  environment. It is sent with an environment-level API key, to the API also with
  `WithFactsViaPDP`, and again after a 429 only.
- The `Token`, the `RedirectURL` and the `ElementBearerToken` of the reply are each a
  `models.Secret`, which prints a marker in place of the credential, and `encoding/json` writes
  the marker for each too: code that sends the login to a browser as JSON builds that JSON from
  the `Value` of each field. `ElementBearerToken` is new: v1's model dropped it. A reply whose
  `Error` and `ErrorCode` say that the login failed is returned with no error: the API answers a
  key of a wider level than the environment, and an environment-level key with read access only,
  with such a 200, whose `ErrorCode` is 403.
- The client keeps no login's credentials: they are the user's, not the client's, so the set of
  credentials that the client keeps out of its errors and log lines, such as its API key, does not
  grow with logins. An error reply of `LoginAs` has the three replaced in its body. A credential's
  `Value` that the application passes to another call as plain data, such as the value of an
  attribute, is not replaced in that call's errors and log lines.
- `EmbeddedLoginRequestOutput.Content`, in early access, returns the body that the login route of
  an application returns to Permit Elements for a login of a bearer token or of a header, as the
  other Permit SDKs return it: the JSON object `{"url": ...}` with the `RedirectURL`, as
  `encoding/json` writes it, in a `models.Secret`.

### Elements configs (early access)

- The `ElementsConfigs` field of the client, a `*permit.ElementsConfigsService`, lists, reads,
  creates, changes and deletes the configs of Permit Elements of the environment of the client's
  scope, which v1 sent only through its generated client. The API's spec marks their routes as
  early access (EAP), so the API may change them before they are generally available. `Create`
  takes a `models.ElementsConfigCreate` and returns a `*models.ElementsConfigRead`; `Get` reads
  one config by its key or its ID; `Update` takes a `models.ElementsConfigUpdate`; `List`
  returns a page as a `*permit.Page[models.ElementsConfigRead]`, with the counts of the reply
  when it reports them, and `All` reads every page, 100 configs at a time unless `PerPage` asks
  for another number; `Delete` returns nil when the API answers 404, as the config is gone
  already. `models.ElementsType`, `models.ElementsPermissionLevel` and `models.WebhookType` are
  open enums.
- `Create` sends `{}` for nil `Settings` and for nil `RolesToLevels`, which the spec requires, and
  leaves out `EmailNotifications` when it is false and `Webhook` when it is nil. `Update` always
  sends `RolesToLevels`, `{}` for nil, and only the other fields that it sets; a nil
  `EmailNotifications` leaves it out, and `new(false)` sends false. The API gives each role that
  `RolesToLevels` lists the level that it lists it under, and keeps the level of the others.
- The `BearerToken` of `models.WebhookCreateWithElements` and of `models.WebhookUpdate` is a
  `models.Secret`: `Create` and `Update` send its `Value`, and the client keeps each such token
  of at least 8 bytes out of its errors and log lines for the life of the client. No reply holds
  the token.
- Each call is sent with an environment-level API key, or with a key of a wider level and
  `WithScope`. `Create` is sent again after a 429 only; the other calls are sent again after a
  500, 502, 503 or 504 reply or a failed connection too. The key or the ID of a config is sent as
  one segment of the path, escaped, and `Delete` sends it along the route of the spec, which has
  no `/config` segment; an empty key, `.` or `..` is an error that matches `ErrInvalidConfig`,
  and no request is sent. The runtime of a config, which needs the session of a user who logged
  in to Elements, is not in v2.

### Access requests (early access)

- The `AccessRequests` field of the client, a `*permit.AccessRequestsService`, files, lists,
  reads, reviews and cancels the access requests of the environment of the client's scope, as a
  user of a tenant through a config of Permit Elements, which v1 could not do. The API's spec
  marks their routes as early access (EAP), so the API may change them before they are generally
  available. Each method takes a `permit.ElementsUser`, the keys or the IDs of the config, of the
  user that the call acts as and of the user's tenant. `Create` takes a
  `models.AccessRequestUserCreate` and returns a `*models.AccessRequestRead`; `Get` reads one
  request by its ID; `List` returns a page as a `*permit.Page[models.AccessRequestList]`, with
  the counts of the reply, and `All` reads every page, 100 requests at a time unless `PerPage`
  asks for another number; `Approve`, `Deny` and `Cancel` return the request with its new
  status, and `UpdateReviewer` the request with the role and the comment of the reviewer. At the
  time of this release the API refuses `UpdateReviewer` with 403. `models.RequestStatus` and
  `models.RequestType` are open enums.
- The `Status`, `Role`, `Resource` and `ResourceInstance` of `permit.AccessRequestsListOptions`
  are sent in the query only when they are set, the last as `resource_instance_id`.
- The API answers as the Elements component of the config would for the user: 401 when the
  environment has no such user or tenant, or the user has no role in the tenant, a 401 that is
  about the user of the path, not the API key; 403 when the permission level of the user's roles
  does not allow the call, such as a review of the user's own request; and 404 when the
  environment has no such config. An approval assigns the role of the request to the user who
  filed it, and reads only the comment of the review: a `models.AccessRequestReview` that sets
  `Role` is an error that matches `ErrInvalidConfig`, with the rule
  `access-request.approve.role`, and no request is sent.
- The routes start with `/v2/facts/`, but a client with `WithFactsViaPDP` sends them to the API
  too, and no call waits for sync. Each call is sent with an environment-level API key, or with a
  key of a wider level and `WithScope`. `Create` is sent again after a 429 only; the other calls
  are sent again after a 500, 502, 503 or 504 reply or a failed connection too. Each key and ID is
  sent as one segment of the path, escaped. A key or an ID with a character other than an ASCII
  letter, a digit or one of `| @ + - . _`, which could make the request name another object, is
  an error that matches `ErrInvalidConfig`, with the rule `path.segment.characters`; an empty
  value, `.` or `..` is one too, and no request is sent. The calls of the access requests that a
  user who logged in to Elements makes with the token of the login are those of
  `client.Elements`, as the next section says.

### Elements logins (early access)

- `client.Elements` acts as the user of a login of Permit Elements on the access requests and
  the operation approvals of a config of Permit Elements, as the components of the config do and
  as the `elements` calls of the Python SDK do, which v1 could not do: `ListAccessRequests`,
  `AllAccessRequests`, `GetAccessRequest`, `CreateAccessRequest`, `ApproveAccessRequest`,
  `DenyAccessRequest`, `CancelAccessRequest` and `UpdateAccessRequestReviewer` along
  `/v2/elements/{proj_id}/{env_id}/config/{elements_config_id}/access_requests`, and the same
  eight calls of the operation approvals, such as `ListOperationApprovals` and
  `ApproveOperationApproval`, along `.../operation_approval`. The API's spec marks these routes
  as early access (EAP), so the API may change them before they are generally available.
- Each call takes a `permit.ElementsSession`: the key or the ID of the config, and the `Token`
  of the login, a `models.Secret`, such as the `ElementBearerToken` of the reply of `LoginAs`.
  The call sends the token in `Authorization` in place of the API key, and the API decides what
  the call may do from the roles of the login's user, as the component of the config would. A
  token that is empty, shorter than 12 characters, or holds a character other than printable
  ASCII without a space is an error that matches `ErrInvalidConfig`, with the rule
  `elements.token.invalid`, and no request is sent.
- The client keeps nothing of the token: the call's errors and Debug lines have the marker in its
  place, through a set of credentials of that call alone, and the token never joins the
  credentials that the client keeps, so a later call does not replace it. An `ElementsSession`
  prints the marker in place of the token with `fmt`, `log/slog` and `encoding/json`.
- The calls take and return the models of the access requests, and new models of the operation
  approvals: `models.OperationApprovalUserCreate` with its `models.OperationApprovalCreateDetails`,
  `models.OperationApprovalReview`, and the replies `models.OperationApprovalRead`,
  `models.OperationApprovalList`, `models.OperationApprovalApproved`,
  `models.OperationApprovalDenied` and `models.OperationApprovalCanceled`, with the
  `models.OperationApprovalDetails` of the operation. `permit.ElementsAccessRequestsListOptions`
  and `permit.OperationApprovalsListOptions` filter the lists, and each filter is sent in the
  query only when it is set. `ApproveAccessRequest` with a review that sets `Role` is an error
  that matches `ErrInvalidConfig`, with the rule `access-request.approve.role`, as an approval
  assigns the role of the request.
- The client fills the project and the environment from its scope, with an environment-level API
  key, or with a key of a wider level and `WithScope`; the lookup of the scope, when the client
  needs it, is sent with the API key. Each create is sent again after a 429 only; the other calls
  are sent again after a 500, 502, 503 or 504 reply or a failed connection too. The key of the
  config and each ID is sent as one segment of the path, escaped, with the rules of
  `client.AccessRequests` for its characters.
- `AllOperationApprovals` reads on past a page without approvals, up to the page that the
  `total_count` of the reply shows to be the last: at the time of this release, the API leaves the
  approvals that the user may not review out of a page after it counted them and cut the pages.

### Errors

- A call whose request fails returns a `*permit.Error`, or an error that wraps one. It names the
  operation, the HTTP method and the route template of the request, and holds the status, the
  API's error code, title, detail, request ID, support link and additional info, the body of a
  reply whose status is not in 200-299, cut to 8 KiB, and the cause of a request that got no
  reply. Its text never includes the body. When the body has no request ID, the error takes the
  reply's `X-Request-ID` header.
- A reply with status 422 gives an error whose `Validation` lists each field that failed
  validation as a `permit.ValidationError`: its location, message and type.
- For some failures of the PDP, `Hint` says what to check, and the text of the error ends with it:
  a 401 or a 403 of a PDP other than the cloud PDP, which a PDP container started with another API
  key answers; a 501 of the cloud PDP, which does not decide on ABAC or ReBAC policies; and a bulk
  check that the PDP answers with no decisions, as a PDP container older than 0.9.0 does before its
  policy has loaded.
- Check what failed with `errors.Is` and the sentinels `ErrNotFound` (404), `ErrConflict` (409),
  `ErrUnauthorized` (401), `ErrForbidden` (403), `ErrValidation` (422) and `ErrRateLimited` (429),
  and `ErrContainerPDPOnly`, `ErrInvalidConfig`, `ErrMalformedDecision` and `ErrClosed`. Read the
  fields with `errors.AsType[*permit.Error]` or `errors.As`.
- The cause of a request that got no reply stays wrapped, so `errors.Is(err,
  context.DeadlineExceeded)` reports a deadline.
- An error has its credentials replaced with a marker when the SDK creates it: the client's API
  key and the credentials that its calls send in the secret of a proxy config, or return in the
  secret of an API key, in the secret of a proxy config or in the configurations of the PDPs of
  an environment's statistics or of the list of its PDP configs, which each client keeps to
  itself, Permit API keys, Authorization header values, and the values of JSON fields that name a
  credential, such as `token` or `password`. A reply in 200-299 that the SDK cannot decode gives
  an error that names the model and keeps nothing of the body.
- The client keeps no other value that its calls return: not the credentials of an Elements
  login, and not the data that it reads, such as the attributes of users and resources, even
  one named `password` or `token`, so the credentials that it keeps do not grow with the data
  that it reads. A later error that holds such a value outside a JSON field that names a
  credential, such as in its message, shows it as it is.
- A client replaces its API key in its errors, its log lines and the URLs that `Client.String`
  shows only when the key has at least 16 bytes, as v1.3.0 did, and a credential that its calls
  send or return only when it has at least 8 bytes, so that a short value, such as a header value
  `2`, is not replaced inside a request ID, a route or a status code. Permit API keys and the
  values of JSON fields that name a credential are replaced whatever their length, and a
  `models.Secret` prints `[REDACTED]` whatever its length.

### Logging

- `WithLogger(*slog.Logger)` sets the logger that the client writes to. By default the client
  logs nothing, and so it does with a nil `*slog.Logger` or one whose handler is nil, such as the
  zero `slog.Logger`. The module does not require zap: an application that logs with zap gives
  the client a logger whose handler is zapslog's, as the documentation of `WithLogger` shows.
- Every line has a fixed message that starts with `permit: `. At Debug, the client writes one
  line for each attempt of a request, with the attributes `route` (the route template),
  `status`, `attempt`, `duration` and `error`, and never a header or a body. At Warn, `New`
  writes each warning about the configuration once: when the API URL uses `http://` to a host
  that is not loopback (localhost, 127.0.0.0/8 or ::1), and when `WithFactsViaPDP` sends facts to
  the cloud PDP, `cloudpdp.api.permit.io`, which does not serve them. A PDP URL over `http://`
  gets no warning.
- Each line has the client's credentials replaced with a marker before the handler gets it: in
  the message, in the keys and string values of attributes, in groups at any depth, in what a
  `slog.LogValuer` returns, and in errors, which reach the handler as their text only.

### Requests and replies

- Every request, to the API and to the PDP, carries `Authorization: Bearer <API key>`,
  `User-Agent: permit-golang/<version> (<Go version>)`, such as
  `permit-golang/2.0.0 (go1.27.1)`, `X-Permit-SDK-Language: go`,
  `X-Permit-SDK-Version: <version>` and `Accept: application/json`, and a request with a body
  `Content-Type: application/json`.
- The client closes the body of every reply. Before it does, it reads and discards up to 1 MiB of
  what it did not read, so that the next request goes over the same connection instead of a new
  one.
- A reply in 200-299 whose body is empty, or is not what the call expects (a JSON object, or a
  list as a JSON array or as the paginated object), is an error that names the model, or the kind
  of list for a list of the PDP, never an empty result without an error.
- Deleting an object by a path that names it, such as a user by its key, returns nil when the API
  answers 404, as the object is gone already. A removal whose body names what it removes, such as
  a role assignment, returns an error that matches `ErrNotFound` for a 404, which can mean a
  mistyped key.
- A 404 with an empty body from a route that only the PDP container serves, as the cloud PDP
  answers it, is an error that matches `ErrContainerPDPOnly`, not `ErrNotFound`, and names the
  route.
- Request bodies are JSON that `encoding/json` writes, with `<`, `>` and `&` sent as they are
  rather than escaped as `\u003c`, `\u003e` and `\u0026`.
- A number in a query keeps every digit: a `float64` is the shortest text that reads back as the
  same value, as `encoding/json` writes it, such as `0.30000000000000004`, and an integer is its
  decimal digits, such as `9007199254740993`.
- A list in a query repeats its key, such as `user=a&user=b`. A filter that is not set is left
  out, and the query parameters that the API marks deprecated, `detailed`, `include_total_count`
  and `return_deleted`, are never sent.
- Each path parameter is escaped on its own, such as `a%20b` for the key `a b`. An empty path
  parameter, or one that is `.` or `..`, fails with an error that matches `ErrInvalidConfig`
  before any request is sent. So does one that holds a `/`, a `?`, a `#`, a `%`, a backslash or an
  ASCII control character, with the rule `path.segment.unsendable`, as no escaping keeps it in one
  segment through every server on the way. Pass a key or an ID as the API returns it, not
  percent-encoded.
- A list reply is read by its first byte, as a JSON array or as the paginated object that holds
  the array in `data`, so both shapes give the same items, and a reply of another shape is an
  error rather than an empty list.
- A number in a reply that a model holds in an `any`, such as an attribute value, is read as a
  `json.Number` with every digit of its text, such as `9007199254740993`, rather than as a
  `float64`, which rounds integers beyond 2^53. Read it with its `Int64`, `Float64` or `String`
  method.

### Lists

- A `List` method returns one page as a `*permit.Page[T]`: its items in `Data`, the `Page` and
  `PerPage` that the call asked for, and `TotalCount` and `PageCount` when the reply reports
  them, else nil. `permit.ListOptions{Page, PerPage}` picks the page; 0 asks for the first page,
  and for the API's default number of items on it. A `Page` or `PerPage` less than zero is an
  error that matches `ErrInvalidConfig`, and no request is sent.
- An `All` method reads every page and returns an `iter.Seq2[T, error]` of the items, for a
  `range` loop. It asks for the largest page that the route accepts, unless `PerPage` is set,
  and starts at `Page`. It reads until a page has no items, or, when it started at the first
  page, until the `total_count` of a reply is reached, and never stops because a page holds fewer
  items than it asked for; `AllOperationApprovals` reads on past a page without items, as its
  entry under Elements logins says. It yields nothing from a page that holds the same items as the
  page before it, and it stops at the second such page in a row, which is how a route that ignores
  the page number answers, rather than reading such a route forever; a list that gains a page of
  items between two requests repeats one page, and the loop reads on past it. A request that fails
  ends the loop with its error, yielded once. A loop that stops early sends no other request. Each
  page is a call of its own, with its own timeout and retries.
- `Page.PageCount` holds the `page_count` of the reply as the API sends it; the SDK does not use
  it to tell where a list ends.
- The client sends `per_page` as given, with no limit of its own, also above the route's limit,
  which differs from route to route.

### Models

- `models.Optional[T]` is the type of a field of an update model that the API accepts null for,
  and of the key, the names and the resource instance of `models.ElementsUserInviteCreate` and
  the audience, the issuer and the claim of the user key of `models.JwksConfig`, which the API
  accepts null for too. Its zero value leaves the field out of the body, `models.Null[T]()` sends
  null and `models.Some(v)` sends `v`, also when `v` is `""`, `0` or `false`. `Get`, `IsNull` and
  `IsZero` tell the three states apart, and `Equal` reports whether two are in the same state with
  equal values, which go-cmp uses to compare models that hold an `Optional`. A field of this type
  is tagged `omitzero`; encoding an unset `Optional` without it fails rather than sending null,
  and so does `Some` of a value that encodes as null, such as a nil slice.
- Enums are open: `models.AttributeType` is a string type with a constant for each value the SDK
  knows, such as `models.AttributeTypeString`, and a `Known` method. A value that the API adds
  later decodes as it is, and `Known` reports false for it.
- `models.Attributes` is a `map[string]any` that keeps each number as a `json.Number`, also in
  nested objects and arrays and under a plain `json.Unmarshal`. A plain `Attributes` field of an
  update model leaves the field out when it is nil, and sends `{}` for an empty map;
  `models.EnvironmentUpdate.Settings` is a `models.Optional[models.Attributes]` instead.
- `models.Time` embeds `time.Time` and reads an RFC 3339 timestamp with or without a zone; one
  without a zone is in UTC.
- `models.StringOrList` is the type of a property that is a string or a list of strings, held
  in a `models.Optional` where the API accepts null: `models.OneString` sends a JSON string and
  `models.StringList` a JSON array, a value read from a reply keeps the form that the reply gave
  it, and `Values` returns its strings in either form.
- `models.APIKeyScopeRead` is the scope of an API key: the IDs of its organization, project and
  environment.

### Retries

- A call sends its request again after a reply with status 429, to any operation except one whose
  documentation says that it is sent once, after the wait that the reply's `Retry-After` header
  asks for, in seconds or as an HTTP-date.
- A call sends its request again after a reply with status 500, 502, 503 or 504, or a request
  that got no complete reply, only to an operation that does the same when it is sent twice, such
  as a GET, a PUT or a DELETE. A POST that creates an object is not sent again after these
  replies; only a 429 makes the client send it again.
- `Users.Sync` sends its request again after a reply with status 409 too: the API answers it when
  a concurrent sync created the user first, and changes nothing.
- Without a `Retry-After` header, the wait before a retry is random: up to 200 milliseconds
  before the first, and up to twice as long before each later one, up to 5 seconds.
- `WithRetry(permit.RetryPolicy{MaxRetries: n, MaxBackoff: d})` sets the most retries of a call,
  3 by default, and the longest wait without a `Retry-After` header, 5 seconds by default (and
  for a `MaxBackoff` of 0). A `MaxRetries` of 0 sends each request once.
- The timeout of a call covers every attempt and every wait between them. A call never waits past
  its deadline, nor for a `Retry-After` of more than 60 seconds: it returns the error of its last
  attempt at once, which matches `ErrRateLimited` for a 429. A call whose context ends while it
  waits returns an error that matches the context's error.
- Each attempt has its own Debug line, with its number, from 1, in `attempt`.

### Not in v2

- v2 has no generated client: the operations that only v1's `pkg/openapi` sent are methods of the
  services above when v2 covers them, and the others are not in v2, each for the reason that its
  entry of MIGRATION.md gives:
  - the login routes of the dashboard and the CLI ([M-auth-1](MIGRATION.md#M-auth-1));
  - the organizations, their members and their invites
    ([M-organizations-1](MIGRATION.md#M-organizations-1));
  - the permission levels of Elements in an environment, and the data routes behind the
    Elements components ([M-elements-3](MIGRATION.md#M-elements-3),
    [M-elements-4](MIGRATION.md#M-elements-4));
  - the routes that serve the PDPs: the values that a PDP runs with, the rotation of its API key,
    the data that it reads and the decision logs that it sends
    ([M-pdps-2](MIGRATION.md#M-pdps-2), [M-pdps-3](MIGRATION.md#M-pdps-3));
  - the policy repositories of a project ([M-policy-repos-1](MIGRATION.md#M-policy-repos-1)), the
    setup instructions of the dashboard ([M-instructions-1](MIGRATION.md#M-instructions-1)), the
    routes under `/v2/stress/` ([M-stress-1](MIGRATION.md#M-stress-1)) and the possible parents
    of a condition set ([M-condition-sets-8](MIGRATION.md#M-condition-sets-8)).
- The `Nullable` types of v1's `pkg/models` are not in v2: a field of an update model that can send
  null is a `models.Optional` ([M-models-2](MIGRATION.md#M-models-2)). The appendix of
  MIGRATION.md maps each type of v1's `pkg/models` to the v2 type or the entry that takes its
  place.
- v2 declares no interface for its client or its services, and has no method that sends a request
  that you build, as [Kept on purpose](MIGRATION.md#kept-on-purpose) in MIGRATION.md says.

## v1.3.0 (2026-10-13)

### API keys and proxy config secrets in logs from v1.2.8 and earlier

If your application printed the SDK configuration or a client, or logged the SDK's errors or its
log output, with v1.2.8 or earlier, those logs may contain your Permit API key. Rotate the API key
and delete those logs. If you read proxy configs whose secret is a set of headers, and logged
`PermitError.ResponseBody` or debug output, those logs may also contain the header values: rotate
those secrets too.

### Behaviour changes

- Checks send a resource key for resources that have an ID and no key, so the PDP checks the
  resource instance instead of only its type:
  - `Check`, `BulkCheck` and `AllTenantsCheck`: a resource built with `WithID` and no `WithKey`
    sends its ID as `key`, the field the PDP reads.
  - `FilterObjects`: an `*enforcement.Resource` built with `WithKey` sends its key, which was
    dropped before, and any other object, including your own `ResourceI` types, sends `GetID()`
    as `key`.

  Before, the PDP received no key for these resources, so it checked the resource type, and every
  object of that type got the same decision. Decisions can now change for resources that have
  instance-level roles or relationships in Permit. Check the calls that pass resources built with
  `WithID`, and the objects you pass to `FilterObjects`: the IDs they send must be the resource
  instance keys you use in Permit. To keep a type-level check, leave both the ID and the key empty.
- `Check`, `BulkCheck`, `FilterObjects`, `AllTenantsCheck`, `GetUserPermissions` and
  `GetUserPermissionsWithOptions` return a `PermitError` with `ErrorCode` `UnexpectedError` and the
  status when the PDP answers with a status the SDK did not handle, such as 400, 421 or 429.
  Before, `Check` returned `false` with a nil error, so a failure looked like a deny, and
  `AllTenantsCheck` returned no tenants. `errors.HttpErrorHandle(nil, response)` now returns this
  error, instead of nil, for a status outside 200-299 that it does not map to another code.
  A rate-limited check (429) now returns an error instead of `false`: handle the error, for
  example by retrying with a backoff, instead of treating it as a deny.
- A JSON document in `PermitError.ResponseBody` that has a key naming a credential (see Fixes), or
  a credential written with JSON escapes, is now stored encoded again: compact, with the keys of
  each object sorted. Other bodies keep their bytes, apart from the values replaced in them.
- `Check`, `BulkCheck`, `FilterObjects`, `AllTenantsCheck`, `GetUserPermissions` and
  `GetUserPermissionsWithOptions` log the PDP response body of a failed request only at Debug
  level, with credentials replaced as in `PermitError.ResponseBody`. Before, they logged the whole
  body at Error level, and all but `Check` used it as the log message. The Error level line now
  has a fixed message, the error and the status code (`status_code`), without the body.

### Dependencies

- The module no longer requires `golang.org/x/net` or `golang.org/x/oauth2`, so its `go.mod` also
  drops `google.golang.org/appengine`, `github.com/golang/protobuf` and
  `google.golang.org/protobuf`. Applications that use the SDK no longer inherit these modules from
  it, including the old minimum versions of x/net and x/oauth2, which have published advisories.

### Releases

- Releases no longer attach prebuilt archives of the example server in `main.go`; a module
  version is published by its git tag. A manual workflow checks that the module proxy.golang.org
  serves for a version matches its tag.

### CI

- Pull requests, and pushes to `master` and release branches, run gofmt, `go vet`, the unit tests
  with the race detector on Go 1.19 and Go 1.27, and govulncheck, without Permit credentials, and
  fail when `go.mod` or `go.sum` is not tidy. The tests that need live Permit credentials now build
  only with the `integration` build tag.
- A separate workflow runs the integration tests against Permit for pushes to `master` and release
  branches and for pull requests from branches of this repository. It runs them with a PDP
  container pinned by digest, and deletes what each run created.
- The GoReleaser and pre-commit workflows and `.pre-commit-config.yaml` are removed.

### Fixes

- `WaitForSync` no longer changes the client it is called on. It wrote `X-Wait-Timeout` and
  `X-Timeout-Policy` into headers shared by every API (`Users`, `Tenants`, ...) of the same
  client, so later requests that were not meant to wait carried them, and calling it while other
  requests were in flight could crash the process with a fatal concurrent map access error. The
  headers now go only on the requests of the client that `WaitForSync` returns, and `WaitForSync`
  no longer shares headers with other requests.
- `WaitForSync` and `NewFactsClientConfig` send the timeout in seconds without truncating it:
  1.5s is sent as `1.5` instead of `1`, and a timeout under one second is no longer sent as `0`.
- `ConditionSets.List` could never work before: the API answers with a JSON array, the SDK read
  only the paginated form, and the result was always empty. It now reads both forms.
- `RoleAssignments.List` returns an empty list instead of a nil pointer when there are no role
  assignments. `ResourceRoles.GetAncestors` and `ResourceRoles.GetDescendants` do the same when
  the response holds no roles.
- `ConditionSets.List`, `RoleAssignments.List`, `RoleAssignments.ListDetailed`,
  `Users.GetAssignedRoles`, `ResourceRoles.GetAncestors` and `ResourceRoles.GetDescendants` return
  an empty list instead of panicking when a successful response has an empty body.
- An API URL too short to hold a host, such as the empty string in `NewPermitConfig("", ...)`, no
  longer makes `NewPermit` panic; requests made with it return an error. `NewFactsClientConfig`
  handles a short PDP URL the same way.
- A nil logger no longer makes the SDK panic the first time it logs an error. `NewPermitConfig`
  with a nil logger, a builder chain used without `Build()`, a `PermitConfig` literal and
  `WithLogger(nil)` now all give a client that uses a no-op logger.
- `ResourceActionGroups.Delete` could never work before: it sent the request to the resource
  action route, so it deleted the action whose key matched the group's key, or failed when there
  was no such action. It now deletes the action group.
- Concurrent first calls on a client whose context is not set no longer each send a
  `GET /v2/api-key/scope` request and write the client's context at the same time. One call sends
  the request; calls that start while it is in flight wait for it, or until their own context
  ends, instead of sending their own, and share its result. The next call after a failed request
  sends a new one.
- When the API key scope request fails, the error is still a `PermitError` with `ErrorCode`
  `ContextError`, and it now keeps the cause: the text includes the status and the underlying
  error, `StatusCode` and `ResponseBody` come from the scope response, and `errors.Is`,
  `errors.As` and `errors.Unwrap` reach the underlying error, such as `context.Canceled` or a
  connection error. Before, the status, body and cause were dropped, and every failure other than
  401 and 403 had the same text. Because the text now includes the cause, match on `ErrorCode`
  (`ContextError`) or on the message constants, such as `errors.UnauthorizedMessage`, not on the
  full text. `PermitError` has a new `Unwrap` method, and `errors.NewPermitContextErrorWithCause`
  is new.
- Errors from `BulkCheck`, `FilterObjects`, `AllTenantsCheck`, `GetUserPermissions` and
  `GetUserPermissionsWithOptions` include the PDP response body in `ResponseBody`; it was empty.
- `AllTenantsCheck` returns only the tenants where the PDP allowed the action. Before, it also
  returned tenants whose decision was `"allow": false`.
- Printing the SDK configuration or a client with `fmt` (the `%v`, `%+v`, `%#v`, `%s`, `%q`,
  `%x`, `%X` and `%d` verbs, with any flags and width) no longer shows the API key:
  - `PermitConfig` holds the API key behind a pointer, so a `PermitConfig`, the config builder, a
    `permit.Client`, its `Api` and the APIs in it such as `Users`, and an enforcer print an
    address in place of the key. Their other fields print as before. Two `PermitConfig` values
    from separate `NewPermitConfig` calls with the same arguments are no longer equal with `==`,
    because the key is compared by its pointer; copies of one config are still equal.
  - `openapi.Configuration`, such as the ones that `api.NewClientConfig` and
    `api.NewFactsClientConfig` return, and `openapi.APIClient` print `[REDACTED]` in place of the
    values of credential headers such as `Authorization`. They have new `Format` methods, and
    `openapi.Configuration` also has new `String`, `GoString` and `MarshalJSON` methods, so
    `encoding/json` and loggers that encode it as JSON show `[REDACTED]` for those headers too. A
    pointer to either type now prints without the leading `&`. A struct that embeds either type
    prints as that value alone, and one that embeds `openapi.Configuration` also encodes to JSON
    as it alone. If you set `Debug` on an `openapi.Configuration`, the generated client still
    logs each request with its headers; the SDK never sets it.
- The text and `ResponseBody` of a `PermitError` made from an API or PDP response have the API
  key the request was sent with, and any value that starts with `permit_key_`, replaced with
  `[REDACTED]`, also where a JSON body writes them with escapes. In a JSON `ResponseBody`, the
  strings and numbers under keys named `secret`, `token`, `api_key`, `apikey`, `password`,
  `passwd`, `pwd`, `authorization`, `secret_key`, `private_key`, `access_key`, `credential`,
  `credentials` or `cookie`, or ending in one of them such as `access_token`, `X-API-Key`,
  `aws_secret_access_key` or `Set-Cookie` (ignoring case, `-` and `_`), are replaced with
  `[REDACTED]` at any depth, and the rest of the body is kept. This includes the body kept when
  `ProxyConfigs` cannot read a proxy config whose secret is a set of headers. An API key shorter
  than 16 characters is not replaced, and a body nested more than 1000 levels deep is replaced
  with `[REDACTED]` as a whole. `ResourceActions`, `ResourceActionGroups` and
  `ResourceAttributes` still return the generated client's error type unchanged, as in v1.2.8;
  the SDK's own log line for those errors has the API key and `permit_key_` values replaced.
- `Tenants.List` and `Tenants.ListByAttributes` return the error when the request fails. Before,
  they logged it and returned a nil error, so a 401 or 500 response or a connection failure looked
  like an empty list, and a 200 response whose body they could not read gave no tenants or a
  partly read list. Now they return a nil list with the error: a `PermitError` with the status
  code when a response arrived, or else the error from sending the request, such as a connection
  failure or a cancelled context.
- The context error that a method returns when the client has no project or environment, such as
  with an organization API key and no `SetContext` call, names the call that sets them,
  `client.Api.SetContext(ctx, project, environment)`, and what to pass to it. Before, it named
  `PermitClient.SetPermitContext()`, which does not exist. The `ErrorCode` is still
  `ContextError`: match on `ErrorCode`, not on the text.
- When `SetContext` fails, its Error log line names the project and environment it could not set;
  the message was empty. With a project API key and no project, the logged error also asks for an
  environment.
- The list methods' log line for a page or page size out of range gives the page size limit as
  `100` and names what the method lists. Before, it gave `d`, and some methods named the wrong
  objects.

### Documentation

- The README examples compile. The `SyncUser` example checks the error before it reads the user,
  and the `Check` example prints the error and passes a resource type to `ResourceBuilder`. New
  README sections say which methods use the API URL and which use the PDP URL, with their
  defaults, and when to call `SetContext` for each API key level.
- The usage examples in the `pkg/api` doc comments call the method they document, with arguments
  of the right types, and the examples this release changes render as code in godoc. godoc now
  shows the `Environments.Update` doc comment. The doc comments of the `ResourceActionGroups`
  methods, of `ListByAttributes` on `Tenants`, `Roles` and `ResourceActions`, and of
  `ProxyConfigs.GetByKey` name their own method and object. `ProxyConfigs.List` says it lists the
  proxy configs of the context's environment, the `Projects` methods give the API key level each
  one needs, and `SetContext` has a doc comment.

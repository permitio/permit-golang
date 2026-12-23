# Migrating from v1 to v2

v2 of the Go SDK for Permit.io is the module `github.com/permitio/permit-golang/v2`. It replaces
v1, the module `github.com/permitio/permit-golang`, with a new client: the packages, the
identifiers and some requests change. This guide lists each part of the API of v1.3.0, which the
last v1 release, v1.4.0, has too, and what takes its place in v2.

## Staying on v1

Until you move to v2, stay on the last v1 release, v1.4.0. It behaves as v1.3.0 does, and marks
each part of v1 as deprecated, with what to use in v2.

```sh
go get github.com/permitio/permit-golang@v1.4.0
```

v1 gets no fixes after v1.4.0, security fixes included. See [SECURITY.md](SECURITY.md).

If your application printed the SDK's configuration or a client, or logged the SDK's errors or
its log output, with v1.2.8 or earlier, those logs may hold your Permit API key: rotate the API
key and delete those logs. If it read proxy configs whose credential is a set of headers, and
logged `PermitError.ResponseBody` or the debug output, rotate the values of those headers too. The
first section of the [release notes of v1.3.0](CHANGELOG.md#v130-2026-10-13) says the same.

## Migrating with an AI coding agent

The skill in [skills/permit-golang-v2-migration](skills/permit-golang-v2-migration/SKILL.md) has a
scanner that lists each use of v1 in a Go module with the entries of this guide that replace it, and
tells an agent how to edit each use and check the result.

## How to read this guide

Each change is an entry with an ID, such as M-module-1, that stays the same in every later
version of this guide, so a link to an entry keeps working. An entry names what changes in v1 on
its `v1:` lines and what to use in v2 on its `v2:` line. A `v1:` line in backquotes names a v1
identifier, such as `api.Users.Create`, or a group of them, such as `api.Users.*`. When v2 has no
counterpart, the `v2:` line says why: not exposed in v2, alone or with one of the reasons account
administration, dashboard or CLI helper, Elements back-end, operator route, deprecated upstream
or EAP.

The entries are in three buckets:

- Compatibility: what you build with, such as the module path and the Go version.
- API: what you call, such as packages, types, functions and methods.
- Wire behaviour: what the SDK sends and receives for the same call, such as routes, headers and
  retries.

An entry marked "Bug fix: could never work before" changes a v1 feature that could never work as
documented. Code that used it did not get what it asked for, so check what it relied on.
[Calls that could never work in v1](#calls-that-could-never-work-in-v1) lists them, with those
that v1.3.0 fixed and v1's OPA mode, which v2 drops. The [appendix](#appendix-v1-models-types)
maps each type of v1's `pkg/models` to the v2 type or the entry that takes its place.

## Check these first

The compiler reports none of these changes:

- A request is sent again after a 429, and after a 500, 502, 503 or 504 reply or a failed
  connection when sending it twice does what sending it once does ([M-wire-5](#M-wire-5)).
- `permit.WithTimeout` bounds a whole call, 30 seconds by default, where v1's default of 5
  seconds bounded each request ([M-client-8](#M-client-8)).
- `permit.New` reads `PERMIT_API_KEY`, `PERMIT_API_URL` and `PERMIT_PDP_URL` when no option gives
  them ([M-client-1](#M-client-1)).
- A delete by a key or an ID, such as `UsersService.Delete`, returns nil when the object is gone,
  where v1 returned an error ([M-users-7](#M-users-7)).
- A number in an attribute is a `json.Number`, not a `float64` ([M-models-1](#M-models-1)).
- The client logs nothing without `permit.WithLogger` ([M-logging-1](#M-logging-1)).

## Calls that could never work in v1

These v1 calls never did what their documentation said, in every v1 release, up to v1.2.8, or from
v1.2.8 on. Code that used one of them did not get what it asked for, so check what it relied on:

- Up to v1.2.8, `ResourceActionGroups.Delete` deleted the action whose key was the key of the
  group, or failed, and left the group in place; v1.3.0 deletes the group
  ([M-action-groups-6](#M-action-groups-6)).
- `ResourceActionGroups.ListByAttributes` never sent its filter, and listed every action group
  ([M-action-groups-4](#M-action-groups-4)).
- From v1.2.8 on, `WithProxyFactsViaPDP(true)` did not send the facts to the PDP container: each
  facts request went to the Permit API ([M-facts-2](#M-facts-2)).
- `Roles.AddParentRole`, `Roles.RemoveParentRole`, `ResourceRoles.AddParent` and
  `ResourceRoles.RemoveParent` sent a route that the API does not serve, so each call failed with
  an error and changed no role ([M-roles-10](#M-roles-10),
  [M-resource-roles-9](#M-resource-roles-9)).
- Up to v1.2.8, `FilterObjects` sent no key for its resources, and `Check`, `BulkCheck` and
  `AllTenantsCheck` none for a resource built with `WithID` and without `WithKey`, so the PDP
  decided for the type of the resource, not for the instance; v1.3.0 sends the key, or the ID in
  its place ([M-checks-8](#M-checks-8)).
- With `WithOpaUrl`, `BulkCheck` and `FilterObjects` sent their checks to OPA in an input that
  Permit's bulk policy does not read, and failed for each call with a check
  ([M-checks-13](#M-checks-13)).
- Up to v1.2.8, `WaitForSync` sent its timeout in whole seconds, so a timeout under one second
  was sent as 0; v1.3.0 sends decimal seconds ([M-facts-7](#M-facts-7)).
- `ResourceInstances.ListDetailed` never returned the relationships that it asked for
  ([M-resource-instances-3](#M-resource-instances-3)).
- Up to v1.2.8, `AllTenantsCheck` also returned the tenants in which the PDP denied the check;
  v1.3.0 returns only those in which it allows it ([M-checks-23](#M-checks-23)).
- Up to v1.2.8, `ConditionSets.List` always returned an empty list, as it did not read the JSON
  array that the API answers with; v1.3.0 reads it ([M-condition-sets-3](#M-condition-sets-3)).

## Compatibility

<a id="M-module-1"></a>
### M-module-1: The module path ends in /v2

- v1: the module `github.com/permitio/permit-golang`
- v2: the module `github.com/permitio/permit-golang/v2`

Go treats a new major version of a module as a module of its own, whose path ends in the major
version. Change the import paths from `github.com/permitio/permit-golang/pkg/...` to v2's
packages: `github.com/permitio/permit-golang/v2` (package `permit`) and
`github.com/permitio/permit-golang/v2/models`. The API entries below say what each v1 identifier
becomes.

<a id="M-module-2"></a>
### M-module-2: v2 needs Go 1.26 or later

- v1: the go directive `go 1.19` of v1's go.mod
- v2: the go directive `go 1.26.0` of v2's go.mod

v2 builds with Go 1.26.0 or later. With an older Go, `go get` of v2 fails, or switches to a newer
toolchain when `GOTOOLCHAIN` allows it.

<a id="M-module-3"></a>
### M-module-3: v2 has no package main

- v1: the example server in `main.go`, package main at the root of the module
- v2: no package main; the module holds library packages only

v1's module root held an example server: tools that load every package of the module built it,
and `go install` could install it. v2 has no command to build or install.

<a id="M-module-4"></a>
### M-module-4: v1 stays on the Go module proxy

- v1: every v1 version on the Go module proxy, proxy.golang.org
- v2: a module of its own beside v1, on the same proxy

The Go module proxy keeps every published version, so a build that requires a v1 version keeps
working after v2 is released. v1 and v2 are separate modules: an application can require both and
move one package at a time.

<a id="M-client-1"></a>
### M-client-1: New reads the configuration from the environment

- v1: a configuration given in code only
- v2: the environment variables `PERMIT_API_KEY`, `PERMIT_API_URL` and `PERMIT_PDP_URL`

`permit.New` reads the API key from `PERMIT_API_KEY`, the API URL from `PERMIT_API_URL` and the
PDP URL from `PERMIT_PDP_URL` when no option gives them. An option wins over its variable, and a
variable that is set to the empty string counts as unset. A process that sets these variables for
another program gives them to the SDK too: to keep a setting from coming from the environment,
pass its option. The SDK for Node.js reads the same variables, but takes an empty one as its
value.

<a id="M-client-2"></a>
### M-client-2: New checks the configuration before it returns

- v1: no check of the configuration when the client is built
- v2: `permit.ErrInvalidConfig` from `permit.New`

`permit.New` returns an error that matches `permit.ErrInvalidConfig`, and no client, when there is
no API key; when an option gives an empty key or URL, a nil `*http.Client` or a timeout of zero or
less; and when a URL does not start with `http://` or `https://`, has no host, or has a user name
or a password, a query or a fragment. The error names the option or the environment variable, and
`permit.New` sends no request. A path after the host of a URL, such as `/permit` in
`https://proxy.example.com/permit`, starts every route, and one slash at the end of a URL is
removed.

## API

<a id="M-client-3"></a>
### M-client-3: New and options replace the configuration builder

- v1: `config.NewConfigBuilder`
- v1: `config.PermitBuilder`
- v1: `config.NewPermitConfig`
- v1: `config.PermitConfig`
- v1: `config.IPermitConfig`
- v1: `config.PermitConfig.Build`
- v1: `permit.NewPermit`
- v1: `permit.New`
- v2: `permit.New`

Pass options to `permit.New`, which returns the client and an error, instead of building a
`config.PermitConfig` and passing it to `permit.NewPermit`:

```go
client, err := permit.New(
	permit.WithAPIKey(apiKey),
	permit.WithPDPURL("http://localhost:7766"),
)
if err != nil {
	return err
}
defer client.Close()
```

The client keeps its configuration to itself, so v2 has no getters such as `GetApiUrl`: printing
the client shows its settings, with a marker in place of the API key. The entries below map the
methods of the builder to options.

<a id="M-client-4"></a>
### M-client-4: WithApiUrl becomes WithAPIURL

- v1: `config.PermitConfig.WithApiUrl`
- v1: `config.PermitConfig.GetApiUrl`
- v1: `config.DefaultApiUrl`
- v2: `permit.WithAPIURL`

The default API URL stays `https://api.permit.io`. Without the option, `permit.New` reads
`PERMIT_API_URL`, as [M-client-1](#M-client-1) says. An empty URL is an error: leave the option
out to use the variable or the default.

<a id="M-client-5"></a>
### M-client-5: WithPdpUrl becomes WithPDPURL

- v1: `config.PermitConfig.WithPdpUrl`
- v1: `config.PermitConfig.GetPdpUrl`
- v1: `config.DefaultPdpUrl`
- v2: `permit.WithPDPURL`

The default PDP URL stays `http://localhost:7766`, a PDP container next to the application.
Without the option, `permit.New` reads `PERMIT_PDP_URL`. An empty URL is an error, as it is for
`permit.WithAPIURL`.

<a id="M-client-6"></a>
### M-client-6: The API key is an option

- v1: `config.PermitConfig.GetToken`
- v2: `permit.WithAPIKey`

Give the API key with `permit.WithAPIKey`, or set `PERMIT_API_KEY`, instead of passing it to
`config.NewConfigBuilder` or `config.NewPermitConfig`. v2 has no getter for the key, and the
client prints a marker in its place.

<a id="M-client-7"></a>
### M-client-7: WithHTTPClient takes the http.Client as it is

- v1: `config.PermitConfig.WithHTTPClient`
- v1: `config.PermitConfig.GetHTTPClient`
- v2: `permit.WithHTTPClient`

The client sends its requests through the `*http.Client` you pass, and changes none of its fields,
such as `Timeout`; `Client.Close` leaves its connections open. Without the option, each client has
an `*http.Client` of its own, with a copy of `http.DefaultTransport` that keeps up to 64 idle
connections to each host, and `Client.Close` closes them.

If you passed an `*http.Client` only to trust a private certificate authority, give the client's
own `*http.Client` a TLS configuration with `permit.WithTLSConfig` instead, as the
[README](README.md#trusted-certificates) shows. `permit.New` returns an error for the two options
together, and for a configuration whose `InsecureSkipVerify` is true.

<a id="M-client-8"></a>
### M-client-8: WithTimeout bounds a whole call

- v1: `config.PermitConfig.WithTimeout`
- v1: `config.DefaultTimeout`
- v2: `permit.WithTimeout`

`permit.WithTimeout` sets the longest that a call may take, across all the requests it sends. v1's
default was 5 seconds for each request; v2's is 30 seconds for the whole call.
`permit.WithAPITimeout` and `permit.WithPDPTimeout` set the timeout of the calls to the Permit API
and of those to the PDP in its place, whatever the order of the options; the facts calls that
`permit.WithFactsViaPDP` sends to the PDP container take the timeout of the API. When the context
of a call has a deadline, the deadline bounds the call instead. The client keeps its timeouts to
itself, and does not set the `Timeout` of the `*http.Client` that `permit.WithHTTPClient` gives. A
timeout of zero or less is an error.

<a id="M-client-9"></a>
### M-client-9: permit.Client is the one client

- v1: `permit.Client`
- v1: `api.PermitApiClient`
- v1: `api.NewPermitApiClient`
- v2: `permit.Client`

v2 has one client type, `permit.Client`, which `permit.New` builds. v1's `api.PermitApiClient`, the
`Api` field of v1's client, has no type of its own in v2. Call `Close` when you are done with a
client: it closes the idle connections of the client's own `*http.Client`, and a call that starts
after it returns an error that matches `permit.ErrClosed`. A client that is garbage collected
without `Close` has those connections closed too.

<a id="M-client-10"></a>
### M-client-10: The client has no interface

- v1: `permit.PermitInterface`
- v1: `api.IPermitBaseApi`
- v2: not exposed in v2

v2 declares no interface for its client. To replace it in your tests, declare an interface in
your own code with the methods you call; the SDK's types that have those methods then implement
it.

<a id="M-client-11"></a>
### M-client-11: NewClientConfig has no counterpart

- v1: `api.NewClientConfig`
- v2: not exposed in v2

`api.NewClientConfig` built the configuration of v1's generated API client. v2 has no generated
client: `permit.New` builds what the client needs from its options.

<a id="M-scope-1"></a>
### M-scope-1: SetContext and WithContext become WithScope

- v1: `api.PermitApiClient.SetContext`
- v1: `config.PermitConfig.WithContext`
- v1: `config.NewPermitContext`
- v1: `config.PermitContext`
- v1: `config.PermitContext.SetPermitContext`
- v1: `config.PermitContextInterface`
- v2: `permit.WithScope`, or `permit.Client.WithScope` for another scope of a built client

Give the project and the environment that the client's calls act on to `permit.New` with
`permit.WithScope`, each by its key or its ID, instead of calling `SetContext` on the client or
passing a `config.PermitContext` to the configuration:

```go
client, err := permit.New(
	permit.WithAPIKey(apiKey),
	permit.WithScope("my-project", "production"),
)
```

`permit.New` checks the scope and returns an error that matches `permit.ErrInvalidConfig` for an
environment without a project, an empty project, and a project or an environment that is `.` or
`..`, or that holds a `/`, a `?`, a `#`, a `%`, a backslash or an ASCII control character
([M-wire-6](#M-wire-6)); v1's `SetContext` returned no error. An empty environment gives a client
that acts on a project only. Without `permit.WithScope`, the client acts on the scope of its API
key, as [M-scope-2](#M-scope-2) says.

The scope of a client is fixed for its life. Where v1's `SetContext` changed the scope of the
client for every goroutine that used it, call `Client.WithScope(project, environment)`: it returns
a client for that scope, which shares the connections and the settings of the client it is called
on, and leaves that client as it is. It checks the scope as `permit.WithScope` does. The scope
reaches the calls to the Permit API only: a decision, and with `permit.WithFactsViaPDP` a call of
the facts API, acts on the environment of the PDP's API key, as it does from the client that
`Client.WithScope` is called on. `Client.Close` of the client that `permit.New` built closes the
connections, and ends the calls of every client that `Client.WithScope` returned from it.

<a id="M-scope-2"></a>
### M-scope-2: GetContext becomes Client.Scope

- v1: `config.PermitConfig.GetContext`
- v1: `config.PermitContext.GetContext`
- v1: `config.PermitContext.GetProject`
- v1: `config.PermitContext.GetEnvironment`
- v1: `config.PermitContextFactory`
- v2: `permit.Client.Scope`

`Client.Scope(ctx)` returns the project and the environment that the client's calls act on, as a
`permit.Scope`: those that `permit.WithScope` gave, or else those of the client's API key, which
the client looks up once, as [M-scope-4](#M-scope-4) says. Call it after `permit.New` to check
the API key at once. A lookup that fails returns the `*permit.Error` of the reply, with its
status, code and body, which matches a sentinel such as `permit.ErrUnauthorized`,
`permit.ErrForbidden` or `permit.ErrRateLimited`, rather than v1's error with the code
`ContextError`.

A call that acts on an environment needs a project and an environment in the scope, and a call
that acts on a project needs a project. When the scope lacks one, as the scope of an
organization-level or a project-level API key does without `permit.WithScope`, the call returns
an error that matches `permit.ErrInvalidConfig`, names the operation and `WithScope`, and sends
no request for the operation; only the lookup of the scope that [M-scope-4](#M-scope-4)
describes may come first. A call that acts on the organization, such as one that lists its
projects, needs no scope.

<a id="M-scope-3"></a>
### M-scope-3: The level of an API key has no type

- v1: `config.APIKeyLevel`
- v1: `config.NoneAPIKeyLevel`
- v1: `config.OrganizationAPIKeyLevel`
- v1: `config.ProjectAPIKeyLevel`
- v1: `config.EnvironmentAPIKeyLevel`
- v1: `config.GetApiKeyLevel`
- v2: not exposed in v2

Tell the level of the API key from the scope that `Client.Scope` returns for a client without
`permit.WithScope`: no project for an organization-level key, a project and no environment for a
project-level key, and both for an environment-level key.

<a id="M-facts-1"></a>
### M-facts-1: WithProxyFactsViaPDP becomes WithFactsViaPDP

- v1: `config.PermitConfig.WithProxyFactsViaPDP`
- v1: `config.PermitConfig.GetProxyFactsViaPDP`
- v2: `permit.WithFactsViaPDP`

Pass `permit.WithFactsViaPDP()`, which takes no argument, to `permit.New` instead of calling
`WithProxyFactsViaPDP(true)` on the configuration, and leave it out instead of
`WithProxyFactsViaPDP(false)`, the default. v2 has no getter: the client keeps its configuration
to itself, as [M-client-3](#M-client-3) says. With the option, the calls of the facts API go to
the PDP container, as [M-facts-2](#M-facts-2) says.

<a id="M-facts-3"></a>
### M-facts-3: WaitForSyncOptions becomes SyncOption

- v1: `api.WaitForSyncOptions`
- v2: `permit.SyncOption`

Pass `permit.WithSyncPolicy(policy)` to the `WaitForSync` method of a service, such as
`client.Tenants.WaitForSync(10*time.Second, permit.WithSyncPolicy(permit.SyncPolicyFail))`, in
place of `api.WaitForSyncOptions{Policy: policy}`. Without the option, the call sends the policy
of `permit.WithWaitForSync`, as v1 sent the policy of the configuration, and without one there, no
`X-Timeout-Policy`, so the PDP container decides. A policy other than `permit.SyncPolicyFail` and `permit.SyncPolicyIgnore`, and the
zero `permit.SyncOption`, in any place among the options, are errors that match
`permit.ErrInvalidConfig` when a call is made through the copy, and no request is sent.

<a id="M-facts-4"></a>
### M-facts-4: FactsSyncTimeoutPolicy becomes SyncPolicy

- v1: `config.FactsSyncTimeoutPolicy`
- v1: `config.FactsSyncTimeoutPolicyFail`
- v1: `config.FactsSyncTimeoutPolicyIgnore`
- v2: `permit.SyncPolicy`

Use `permit.SyncPolicyFail` and `permit.SyncPolicyIgnore`, of the type `permit.SyncPolicy`, in
place of `config.FactsSyncTimeoutPolicyFail` and `config.FactsSyncTimeoutPolicyIgnore`; they send
the same values, `fail` and `ignore`.

<a id="M-facts-5"></a>
### M-facts-5: WithFactsSyncTimeout becomes WithWaitForSync

- v1: `config.DefaultFactsSyncTimeout`
- v1: `config.PermitConfig.WithFactsSyncTimeout`
- v1: `config.PermitConfig.GetFactsSyncTimeout`
- v1: `config.PermitConfig.GetFactsSyncTimeoutPolicy`
- v2: `permit.WithWaitForSync`

v1 kept a timeout and a policy of the wait for sync in its configuration, a timeout of 10 seconds
in one that `config.NewConfigBuilder` built, which `WaitForSync` used when it got no timeout or no
policy. Pass `permit.WithWaitForSync(timeout, opts...)` to `permit.New`, with
`permit.WithFactsViaPDP()`, such as `permit.WithWaitForSync(10*time.Second)` for the timeout of
v1's builder: each write of the facts API that the PDP container waits on then asks it to wait, and
the other facts calls carry no wait. Without the option the client sends neither header, and the
container waits its own default, 10 seconds unless its `PDP_LOCAL_FACTS_WAIT_TIMEOUT` sets another;
`permit.WithWaitForSync(0)` makes it not wait. The copy that the `WaitForSync` method of a service
returns replaces the wait of `permit.WithWaitForSync`: its timeout and, when it gives one, its
policy. A timeout less than zero sets no limit on the wait: it ends when the write reaches the
policy, or when the call's timeout, `permit.WithAPITimeout`, ends the call. Whatever the timeout of
the wait, the container by default gives a facts call 60 seconds, and then answers it with status
502, also when Permit has made the write. `permit.WithWaitForSync` without
`permit.WithFactsViaPDP`, and a `permit.SyncOption` that is not valid, are errors that match
`permit.ErrInvalidConfig` from `permit.New`. v2 has no getter and no constant: the client keeps its
configuration to itself, as [M-client-3](#M-client-3) says.

<a id="M-facts-6"></a>
### M-facts-6: The base type of the facts APIs has no counterpart

- v1: `api.IPermitBaseFactsApi`
- v1: `api.PermitBaseFactsApi`
- v1: `api.PermitBaseFactsApi.WaitForSync`
- v1: `api.NewPermitBaseFactsApi`
- v1: `api.NewFactsClientConfig`
- v2: not exposed in v2

v1's facts APIs, such as `api.Tenants`, embedded `api.PermitBaseFactsApi`, whose `WaitForSync`
returned the base type. In v2, each service of the facts API has a `WaitForSync` method of its
own that returns a copy of that service, such as `permit.TenantsService.WaitForSync`.
`api.NewFactsClientConfig` built a configuration of the generated client for the PDP URL, which
v1 did not use; pass `permit.WithFactsViaPDP()` to `permit.New` to send the facts to the PDP
container.

<a id="M-logging-1"></a>
### M-logging-1: WithLogger takes a *slog.Logger

- v1: `config.PermitConfig.WithLogger`
- v1: `config.PermitConfig.GetLogger`
- v2: `permit.WithLogger`

`permit.WithLogger` takes a `*slog.Logger` of the standard library's `log/slog` instead of a
`*zap.Logger`, and v2's module does not require zap. Without the option, the client logs nothing,
and so it does with a nil `*slog.Logger` or the zero `slog.Logger`; v1's builder logged to a zap
production logger on standard error when it was given no logger. The client keeps its logger to
itself, so v2 has no getter.

An application that logs with zap gives the client a `*slog.Logger` whose handler is zapslog's,
the package `go.uber.org/zap/exp/zapslog` of the module `go.uber.org/zap/exp` (v0.3.0, which needs
zap v1.26.0 or later):

```go
client, err := permit.New(
	permit.WithAPIKey(apiKey),
	permit.WithLogger(slog.New(zapslog.NewHandler(zapLogger.Core()))),
)
```

zapslog adds a stack trace to each record at Error level and above by default; its option
`zapslog.AddStacktraceAt` changes the level.

<a id="M-logging-2"></a>
### M-logging-2: The handler's level replaces WithDebug

- v1: `config.PermitConfig.WithDebug`
- v1: `config.PermitConfig.GetDebug`
- v1: `config.DefaultDebugMode`
- v2: `permit.WithLogger`, with a handler at `slog.LevelDebug`

v2 has no debug switch. The client writes its Debug lines to the logger of `permit.WithLogger`,
and the logger's handler keeps them when its level is `slog.LevelDebug` or lower. There is no dump
of a request or a reply: a Debug line names the route template, the status, the attempt, the
duration and the error of a request, never its headers or its body.

<a id="M-logging-3"></a>
### M-logging-3: The client writes one Debug line for each attempt of a request

- v1: the lines that methods wrote, such as `user created` and `User does not exist, creating it...`
- v2: a Debug line for each attempt of a request, and Warn lines about the configuration

v1's methods wrote lines of their own, such as a Debug line after a create and an Info line when
`SyncUser` created a user. In v2, the client writes one Debug line for each attempt of a request,
whatever the method, with the attributes `route`, the route template, `status`, `attempt`,
`duration` and `error`. Warn lines are warnings about the configuration, which `permit.New` writes
once, such as for an API URL that uses `http://` to a host that is not loopback. Every line has a
fixed message that starts with `permit: `, and the client replaces its credentials in each line
before the handler gets it, as it does in its errors: its API key, the credential of a proxy config
that its calls send or return, the bearer token of the webhook of an Elements config that its calls
send, the key that a read of an API key returns, and the credentials in the configurations of the
PDPs of an environment's statistics or of the list of its PDP configs. The values that its calls
return as data, such as an attribute of a user named `password`, are not among them.

<a id="M-errors-1"></a>
### M-errors-1: PermitError becomes *permit.Error

- v1: `errors.PermitError`
- v1: `errors.PermitError.Unwrap`
- v2: `permit.Error`

A call whose request fails returns a `*permit.Error`, or an error that wraps one. It is a
pointer: read it with `errors.AsType[*permit.Error](err)`, or with `errors.As` and a
`*permit.Error` target, instead of a `PermitError` value.

- `StatusCode` keeps its name.
- `ResponseBody`, a string, becomes `Body`, a `[]byte` that holds the body of a reply whose
  status is not in 200-299, cut to 8 KiB, with credentials replaced.
- `ErrorCode` and `ErrorType` give way to `Code`, the error code of the API's error body, and to
  the sentinels of the entries below.
- New fields name the request: `Op`, the ID of the operation, `Method` and `Route`, the route
  template. Others say what the reply said: `Title`, `Detail`, `Validation`
  ([M-errors-8](#M-errors-8)), `RequestID`, the id of the API's error body or else the reply's
  `X-Request-ID` header, `SupportLink` and `AdditionalInfo`. `Hint` says what to check for some
  failures of the PDP, such as a 401 of a PDP container started with another API key. `Err` is
  the cause, which `Unwrap` returns.

The text of the error has the operation, the method, the route, the status, the code, the detail
and the hint, and never the body.

<a id="M-errors-2"></a>
### M-errors-2: Check for a missing object with ErrNotFound

- v1: `errors.NotFound`
- v2: `permit.ErrNotFound`

`errors.Is(err, permit.ErrNotFound)` reports a reply with status 404, unless the error wraps
`permit.ErrContainerPDPOnly`: a route that only the PDP container serves is not a missing object.
Use it instead of comparing `ErrorCode` with `NotFound`.

<a id="M-errors-3"></a>
### M-errors-3: Check for a conflict with ErrConflict

- v1: `errors.Conflict`
- v1: `errors.DuplicateEntity`
- v2: `permit.ErrConflict`

`errors.Is(err, permit.ErrConflict)` reports a reply with status 409, such as the reply to a
create of an object that exists already.

<a id="M-errors-4"></a>
### M-errors-4: Check for a rejected API key with ErrUnauthorized

- v1: `errors.Unauthorized`
- v2: `permit.ErrUnauthorized`

`errors.Is(err, permit.ErrUnauthorized)` reports a reply with status 401.

<a id="M-errors-5"></a>
### M-errors-5: Check for a forbidden request with ErrForbidden

- v1: `errors.ForbiddenAccess`
- v2: `permit.ErrForbidden`

`errors.Is(err, permit.ErrForbidden)` reports a reply with status 403.

<a id="M-errors-6"></a>
### M-errors-6: A request without a reply keeps its cause

- v1: `errors.ConnectionError`
- v2: `permit.Error.Err`

A request that gets no reply, such as one whose connection fails or whose context ends, returns a
`*permit.Error` whose `StatusCode` is 0 and whose `Err` wraps the cause. `errors.Is(err,
context.DeadlineExceeded)` and `errors.Is(err, context.Canceled)` report the end of the context,
and `errors.As` finds a `*url.Error` or a `*net.OpError`.

<a id="M-errors-7"></a>
### M-errors-7: Error codes are the API's

- v1: `errors.ErrorCode`
- v1: `errors.UnexpectedError`
- v1: `errors.EmptyDecisionLogs`
- v1: `errors.MissingRequestAttribute`
- v1: `errors.InvalidPermissionFormat`
- v1: `errors.MissingPermissions`
- v1: `errors.UnsupportedAttributeType`
- v1: `errors.MissingResourceAttribute`
- v1: `errors.InvalidPolicyRepoStatus`
- v1: `errors.MismatchAttributesTypes`
- v2: `permit.Error.Code`

`Code` is a string: the `error_code` of the API's error body as the API spells it, such as
`MISSING_PERMISSIONS` for v1's `MissingPermissions`, or empty when the body has none. For a status
that has no sentinel, such as 400 or 500, which v1 reported as `UnexpectedError`, read
`StatusCode`. A reply with status 429 matches `permit.ErrRateLimited`.

<a id="M-errors-8"></a>
### M-errors-8: A validation error matches ErrValidation and lists its fields

- v1: `errors.UnprocessableEntityError`
- v1: `models.HTTPValidationError`
- v1: `models.ValidationError`
- v1: `models.LocationInner`
- v2: `permit.Error.Validation`

A request that the API or the PDP rejects with status 422 returns a `*permit.Error` that matches
`permit.ErrValidation`: check it with `errors.Is` instead of comparing `ErrorCode` with
`UnprocessableEntityError`. Its `Validation` lists each field that the reply names as a
`permit.ValidationError`, in place of the `models.ValidationError` items of v1's
`models.HTTPValidationError`: `Loc`, the location of the field, such as `["body", "email"]`, as
strings in place of `models.LocationInner` items, with the index of a list item as its text, such
as `"0"`; `Msg`, why it failed; and `Type`, the kind of failure, such as `value_error.missing`.
`Detail` lists the first 10 fields on one line, each with its message, such as
`body.email: value is not a valid email address`, and then how many more failed.

<a id="M-errors-9"></a>
### M-errors-9: Options and arguments that cannot work match ErrInvalidConfig

- v1: `errors.PaginationError`
- v1: `errors.ContextError`
- v2: `permit.ErrInvalidConfig`

An option of the client or an argument of a call that the SDK cannot use fails before any request
is sent, with an error that matches `permit.ErrInvalidConfig`.

<a id="M-errors-10"></a>
### M-errors-10: Errors have no type

- v1: `errors.ErrorType`
- v1: `errors.*_ERROR`
- v1: `errors.TeapotError`
- v2: not exposed in v2

v2 does not sort errors into types. A `*permit.Error` whose `StatusCode` is not 0 holds a reply of
the API or the PDP, and one whose `StatusCode` is 0 holds a request that got no reply. A call that
sends nothing, because an option or an argument is not valid or the client is closed, returns an
error that matches the sentinel `permit.ErrInvalidConfig` or `permit.ErrClosed`, without a status.
v1 never returned `TeapotError`.

<a id="M-errors-11"></a>
### M-errors-11: Error messages are not constants

- v1: `errors.*Message`
- v2: not exposed in v2

The text of a `*permit.Error` is written from its fields, with the API's detail. Do not match the
text: use `errors.Is` with the sentinels, or read `StatusCode` and `Code`.

<a id="M-errors-12"></a>
### M-errors-12: Only the SDK creates its errors

- v1: `errors.NewPermit*`
- v1: `errors.HttpErrorHandle`
- v2: not exposed in v2

A test that needs an error of the SDK builds a `*permit.Error` literal, such as
`&permit.Error{StatusCode: 404}`, which matches `permit.ErrNotFound`.

<a id="M-models-1"></a>
### M-models-1: Numbers in attributes are json.Number

- v1: attribute values and other values of type `interface{}` decoded with each number as a `float64`
- v2: `models.Attributes`, whose numbers decode as `json.Number`

v1 decoded each number in an attribute map, and in every other value of type `interface{}` in a
reply, as a `float64`, which cannot hold every integer beyond 2^53: 9007199254740993 became
9007199254740992. v2 keeps each such number as a `json.Number`, the number's text with every
digit, in `models.Attributes`, in their nested objects and arrays, and in every other value of
type `any` that a reply holds. Replace a type assertion to `float64`, such as `v.(float64)`, with
one to `json.Number`, and read the number with its `Int64`, `Float64` or `String` method. A
`json.Number` encodes as its text, so a number read from a reply is sent back unchanged.

v2's `models.Attributes` is a whole attribute map. v1's `models.Attributes` was one value of such
a map, a bool, an int32 or a string, in the `map[string]models.Attributes` of `models.UserData`.
In v2, put the value itself, such as `true`, `30` or `"gold"`, in a `models.Attributes`.

<a id="M-models-2"></a>
### M-models-2: The Nullable types become models.Optional

- v1: `models.Nullable*`
- v2: `models.Optional`

v1's `pkg/models` had a type `NullableX` for each of its models and for `bool`, `int`, `int32`,
`int64`, `float32`, `float64`, `string` and `time.Time`, such as `models.NullableUserRead`, which
held a pointer to a value and whether it was set. No field of a v1 model and no method of v1 took
or returned one. v2 has no such types: a field of an update model that the API accepts null for,
and a field of `models.ElementsUserInviteCreate` that the API accepts null for, such as its
`Key`, is a `models.Optional[T]`, whose zero value leaves the field out of the request, while
`models.Null[T]()` sends null and `models.Some(v)` sends `v`.

<a id="M-models-3"></a>
### M-models-3: MappedNullable and the ToMap methods have no counterpart

- v1: `models.MappedNullable`
- v2: not exposed in v2

`models.MappedNullable` was the interface of the v1 models that had a `ToMap` method, which the
generated client of `pkg/openapi` used to write a model into a query or a header. v2's models have
no `ToMap` method: encode a model with `encoding/json`, as the client does for the body of a
request.

<a id="M-models-4"></a>
### M-models-4: The models that no call of v1 used are not in v2

- v1: `models.ConditionSetData`
- v1: `models.DerivedRole`
- v1: `models.DerivedRoleRule`
- v1: `models.PdpValues`
- v1: `models.PermitBackendSchemasSchemaOpalDataDerivationSettings`
- v1: `models.RelationshipTupleObj`
- v1: `models.RoleBlock`
- v2: not exposed in v2

v1's `pkg/models` had these types, but no method of v1 and no operation of its generated client
sent or returned one, or a model that holds one. v2 has none of them.

<a id="M-lists-1"></a>
### M-lists-1: List methods take ListOptions and return a page

- v1: `api.DefaultPerPageLimit`
- v2: `permit.ListOptions`

v1's list methods took the page and the number of items on it as two int arguments, failed when
that number was above `api.DefaultPerPageLimit` (100) on every route, and returned a slice of the
items. v2's List methods take a `permit.ListOptions{Page, PerPage}` and return a
`*permit.Page[T]`: the items in `Data`, and `TotalCount` and `PageCount` when the reply reports
them. The client sends `PerPage` as given, without a limit of its own, as the largest page
differs from route to route; above a route's limit, the API may reject the request or give fewer
items on a page. An `All` method reads every page and returns an `iter.Seq2[T, error]` of the
items, so a loop over the pages is no longer needed.

<a id="M-lists-2"></a>
### M-lists-2: The models of a page of a list become permit.Page

- v1: `models.PaginatedResultAPIKeyRead`
- v1: `models.PaginatedResultConditionSetRead`
- v1: `models.PaginatedResultRelationRead`
- v1: `models.PaginatedResultUserRead`
- v1: `models.ResponseListConditionSetsV2SchemaProjIdEnvIdConditionSetsGet`
- v1: `models.ResponseListRoleAssignmentsV2FactsProjIdEnvIdRoleAssignmentsGet`
- v2: `permit.Page`

v1's generated client read a page of a list into a model for each kind of item, such as
`models.PaginatedResultUserRead`, with `Data`, `TotalCount` and `PageCount`, and a list that the
API answers as a JSON array or as a page into a model that held either form, such as
`models.ResponseListRoleAssignmentsV2FactsProjIdEnvIdRoleAssignmentsGet`. v2 has one generic type,
`permit.Page[T]`, which each `List` method returns, with the items in `Data`, as
[M-lists-1](#M-lists-1) says, and it reads a list in either form.

<a id="M-checks-1"></a>
### M-checks-1: Check takes a context.Context and returns every failure as an error

- v1: `permit.Client.Check`
- v1: `enforcement.PermitEnforcer.Check`
- v2: `permit.Client.Check`

`Client.Check` takes a `context.Context` first, then a `permit.User`, the action as a string, a
`permit.Resource` and options. `permit.WithDecisionContext` gives the check its context, a
`map[string]any` whose values of any JSON type, such as numbers, booleans and nested objects, reach
the PDP as they are; v1's `permit.Client.Check` took no context, and the enforcer's took a
`map[string]string`:

```go
allowed, err := client.Check(ctx,
	permit.User{Key: "alice"},
	"read",
	permit.Resource{Type: "document", Key: "2026-report", Tenant: "tenant-a"},
	permit.WithDecisionContext(map[string]any{"business_hours": true}),
)
```

`Check` returns `true` when the PDP allows, `false` when it denies, and an error for every
failure:

- a user without a key or a resource without a type: an error that matches
  `permit.ErrInvalidConfig`, and no request;
- a reply with an error status, such as 400, 403 or 422, or 429 after the retries: a
  `*permit.Error` with the status and the body;
- a reply in 200-299 that is not a JSON object with one key `allow` whose value is `true` or
  `false`, such as `{}` or `{"allow": null}`: a `*permit.Error` that matches
  `permit.ErrMalformedDecision`. v1 returned `false` and no error for `{}` and `{"allow": null}`.

A decision changes nothing, so a check is sent again after a 500, 502, 503 or 504 reply or a failed
connection too, as [M-wire-5](#M-wire-5) says.

<a id="M-checks-2"></a>
### M-checks-2: BulkCheck takes a slice of CheckRequest

- v1: `permit.Client.BulkCheck`
- v1: `enforcement.PermitEnforcer.BulkCheck`
- v1: `enforcement.NewBulkCheckRequest`
- v1: `enforcement.NewBulkCheckRequestParameterized`
- v2: `permit.Client.BulkCheck`

`Client.BulkCheck(ctx, checks, opts...)` takes a `[]permit.CheckRequest`, which you build as a
slice literal, and returns the decisions in the order of the checks, with the errors of
[M-checks-1](#M-checks-1). A reply that does not hold a decision for each check is an error that
matches `permit.ErrMalformedDecision`. A call without checks sends no request and returns an empty
slice. It sends one request for all the checks, as [M-checks-14](#M-checks-14) says. With
`permit.WithDecisionContext`, the checks share a context, and each check sends its own `Context`
merged over it: the keys of both, the check's value where both hold a key, and two objects merged
key by key at every depth.

<a id="M-checks-3"></a>
### M-checks-3: FilterObjects filters values of your own type

- v1: `permit.Client.FilterObjects`
- v1: `enforcement.PermitEnforcer.FilterObjects`
- v1: `enforcement.ResourceI`
- v2: `permit.FilterObjects`

`permit.FilterObjects(ctx, client, items, check, opts...)` is a generic function rather than a
method, as a method of Go cannot have type parameters. It takes a slice of values of any type of
yours, calls `check` for the `permit.CheckRequest` of each value, its user, action and resource,
and returns the values that the PDP allows, each as it was given, in their order:

```go
docs, err := permit.FilterObjects(ctx, client, documents,
	func(d Document) permit.CheckRequest {
		return permit.CheckRequest{
			User:     permit.User{Key: "alice"},
			Action:   "read",
			Resource: permit.Resource{Type: "document", Key: d.ID, Tenant: d.Tenant},
		}
	})
```

The context of the checks moves from a parameter to `permit.WithDecisionContext`, which each
check's own `Context` is merged over, as [M-checks-2](#M-checks-2) says. v2 has no `ResourceI`
interface: the check of each value names a `permit.Resource`, whose key, tenant, attributes and
context reach the PDP, so that each instance of a type gets its own decision. A nil `check` is an
error that matches `permit.ErrInvalidConfig`, and an error of a check names the check of the
value, such as `FilterObjects: check(items[2]).user`.

<a id="M-checks-4"></a>
### M-checks-4: The decisions move from the enforcer to the client

- v1: `enforcement.NewPermitEnforcerClient`
- v1: `enforcement.PermitEnforcer`
- v1: `enforcement.PermitBaseEnforcer`
- v2: `permit.Client`

Call the decision methods on the `permit.Client` that `permit.New` builds. v2 has no enforcer of
its own: the client sends the decisions to the PDP at its PDP URL, `permit.WithPDPURL`, with its
API key, its timeout and its retries.

<a id="M-checks-5"></a>
### M-checks-5: User is a struct literal

- v1: `enforcement.User`
- v1: `enforcement.UserBuilder`
- v1: `enforcement.User.Build`
- v1: `enforcement.User.WithAttributes`
- v1: `enforcement.User.WithEmail`
- v1: `enforcement.User.WithFirstName`
- v1: `enforcement.User.WithLastName`
- v2: `permit.User`

Build a user as a struct literal, such as `permit.User{Key: "alice", Email: "alice@example.com"}`,
instead of with `UserBuilder` and its methods. The fields keep their names, and a check sends them
as v1 did. A user without a key is an error that matches `permit.ErrInvalidConfig`.

<a id="M-checks-6"></a>
### M-checks-6: A user of a check has no roles

- v1: `enforcement.User.WithRoles`
- v1: `enforcement.AssignedRole`
- v2: not exposed in v2

v1 sent the roles of a user in a check, in `roles`, as objects with the fields `Role` and
`Tenant`. The PDP's user has no roles: it decides with the roles that are assigned to the user in
Permit. Assign roles with role assignments.

<a id="M-checks-7"></a>
### M-checks-7: Resource is a struct literal

- v1: `enforcement.Resource`
- v1: `enforcement.ResourceBuilder`
- v1: `enforcement.Resource.Build`
- v1: `enforcement.Resource.WithAttributes`
- v1: `enforcement.Resource.WithContext`
- v1: `enforcement.Resource.WithKey`
- v1: `enforcement.Resource.WithTenant`
- v1: `enforcement.Resource.GetAttributes`
- v1: `enforcement.Resource.GetContext`
- v1: `enforcement.Resource.GetTenant`
- v1: `enforcement.Resource.GetType`
- v2: `permit.Resource`

Build a resource as a struct literal, such as
`permit.Resource{Type: "document", Key: "2026-report", Tenant: "tenant-a"}`, instead of with
`ResourceBuilder` and its methods, and read its fields instead of the getters. `Context` holds
values of any JSON type, rather than strings. A resource without a type is an error that matches
`permit.ErrInvalidConfig`. A check of a resource whose `Tenant` is empty sends the client's
default tenant, `default` unless an option changes it, as [M-checks-26](#M-checks-26) says;
`permit.FilterObjects` returns each value as it was given.

<a id="M-checks-8"></a>
### M-checks-8: A resource has a key and no ID

- v1: `enforcement.Resource.WithID`
- v1: `enforcement.Resource.GetID`
- v2: `permit.Resource.Key`

Give the key of a resource instance in `Key`, which the PDP reads to check that instance. v1 sent
the value of `WithID` in `id`, and from v1.3.0 in `key` too when the resource had no key; v2 has no
ID and sends no `id`. Up to v1.2.8, the PDP got no key for a resource built with `WithID` and
without `WithKey`, and `FilterObjects` sent no key for any of its resources, so the PDP decided
for the type of the resource, and each instance of the type got the same decision.

<a id="M-checks-9"></a>
### M-checks-9: CheckRequest is a struct literal

- v1: `enforcement.CheckRequest`
- v1: `enforcement.NewCheckRequest`
- v1: `enforcement.Action`
- v2: `permit.CheckRequest`

Build a check of `Client.BulkCheck` as a struct literal of `User`, `Action`, `Resource` and
`Context`. The action is a string, and `Context` holds values of any JSON type, rather than
strings.

<a id="M-checks-10"></a>
### M-checks-10: A decision is a bool

- v1: `enforcement.CheckResponse`
- v1: `enforcement.AllowKey`
- v2: not exposed in v2

`Client.Check` returns the decision as a `bool`, and `Client.BulkCheck` as a `[]bool`: the SDK
reads `allow` of the PDP's reply itself, and returns an error when it is not `true` or `false`.

<a id="M-checks-11"></a>
### M-checks-11: MapToJson has no counterpart

- v1: `enforcement.MapToJson`
- v2: not exposed in v2

Write a map as JSON with `encoding/json`. The SDK writes the maps of a check to the PDP itself.

<a id="M-checks-12"></a>
### M-checks-12: DefaultTimeout becomes the default of WithTimeout

- v1: `enforcement.DefaultTimeout`
- v2: `permit.WithTimeout`

v1's `DefaultTimeout`, 30, set no timeout of its own. A call of v2, a decision too, takes at most
the timeout of `permit.WithTimeout`, 30 seconds by default; `permit.WithPDPTimeout` sets the
timeout of the decisions, and of the other calls to the PDP, in its place.

<a id="M-checks-13"></a>
### M-checks-13: Decisions go to the PDP only

- v1: `config.PermitConfig.WithOpaUrl`
- v1: `config.PermitConfig.GetOpaUrl`
- v1: `config.DefaultOpaUrl`
- v2: not exposed in v2

v2 sends every decision to the PDP at the PDP URL, `permit.WithPDPURL`. v1's `WithOpaUrl` sent the
checks to OPA at its `/v1/data/` routes instead, in the shape of OPA's input. Run a PDP container,
which serves the decisions of your policy, and give its URL to `permit.WithPDPURL`.

With `WithOpaUrl`, v1's `BulkCheck` and `FilterObjects` could never return decisions: they sent
their checks to OPA's `permit/bulk` package as a list in `input`, which is not the input that
Permit's bulk policy reads, so OPA returned no decisions, and each call with a check failed with
an error.

<a id="M-checks-15"></a>
### M-checks-15: GetUserPermissions becomes UserPermissions

- v1: `permit.Client.GetUserPermissions`
- v1: `permit.Client.GetUserPermissionsWithOptions`
- v1: `enforcement.PermitEnforcer.GetUserPermissions`
- v1: `enforcement.PermitEnforcer.GetUserPermissionsWithOptions`
- v2: `permit.Client.UserPermissions`

`Client.UserPermissions` takes a `context.Context` first, then a `permit.User` and options, and
takes the place of both of v1's methods. Give the tenants that v1's `GetUserPermissions` took after
the user to `permit.WithTenants`, as [M-checks-16](#M-checks-16) says:

```go
permissions, err := client.UserPermissions(ctx,
	permit.User{Key: "alice"},
	permit.WithTenants("tenant-a"),
	permit.WithDecisionContext(map[string]any{"business_hours": true}),
)
```

It returns a `map[string]permit.ObjectPermissions` under the keys that the PDP gives:
`__tenant:<tenant>` for the roles and the permissions of the user in a tenant, and `<type>:<key>`
for those on a resource instance. It returns an error for every failure:

- a user without a key, a nil option or a filter without keys: an error that matches
  `permit.ErrInvalidConfig`, and no request;
- a reply with an error status, such as 403 or 422, or 429 after the retries: a `*permit.Error`
  with the status and the body;
- a reply in 200-299 that is not a JSON object whose every entry is a JSON object with a list
  `permissions`, such as `null` or the entries inside another object, or that holds a key twice:
  a `*permit.Error` that matches `permit.ErrMalformedDecision`. v1 returned a nil map and no
  error for `null`, and an entry with no permissions under the key `permissions` for
  `{"permissions": {...}}`.

The call changes nothing, so it is sent again after a 500, 502, 503 or 504 reply or a failed
connection too, as [M-wire-5](#M-wire-5) says.

<a id="M-checks-16"></a>
### M-checks-16: The filters of UserPermissions take their keys as arguments

- v1: `enforcement.WithTenants`
- v1: `enforcement.WithResources`
- v1: `enforcement.WithResourceTypes`
- v1: `enforcement.UserPermissionsOption`
- v2: `permit.PermissionsOption`

`permit.WithTenants`, `permit.WithResources` and `permit.WithResourceTypes` take their keys as
arguments, such as `permit.WithTenants("tenant-a", "tenant-b")`, rather than as a slice; pass a
slice with `...`, such as `permit.WithTenants(tenants...)`. Each returns a
`permit.PermissionsOption`, which only `Client.UserPermissions` takes, so a filter given to another
method does not compile. A filter without keys, such as `permit.WithTenants()`, is an error that
matches `permit.ErrInvalidConfig`: v1 left an empty list out of the body, which asked for the
permissions in every tenant, resource or resource type. Leave the option out to ask about all of
them.

<a id="M-checks-17"></a>
### M-checks-17: WithContext becomes WithDecisionContext

- v1: `enforcement.WithContext`
- v2: `permit.WithDecisionContext`

Give `Client.UserPermissions` its context with `permit.WithDecisionContext`, the option that gives
the checks their context, as a `map[string]any`. A nil or empty map sends none, as v1's did.

<a id="M-checks-18"></a>
### M-checks-18: The permissions of a user are a map of ObjectPermissions

- v1: `enforcement.UserPermissions`
- v1: `enforcement.TenantUserPermissions`
- v2: `permit.ObjectPermissions`

v2 has no named map type: `Client.UserPermissions` returns a `map[string]permit.ObjectPermissions`.
`ObjectPermissions` has the fields of v1's `TenantUserPermissions`: `Tenant`, `Resource`,
`Permissions` and `Roles`. Its `Tenant` is a `*permit.TenantDetails`, nil when the reply holds no
tenant, rather than a struct, and its `Permissions` are never nil.

<a id="M-checks-19"></a>
### M-checks-19: TenantDetails moves to package permit

- v1: `enforcement.TenantDetails`
- v2: `permit.TenantDetails`

`permit.TenantDetails` has the fields of v1's, `Key` and `Attributes`. A number in `Attributes` is a
`json.Number`, as [M-models-1](#M-models-1) says.

<a id="M-checks-20"></a>
### M-checks-20: ResourceDetails moves to package permit

- v1: `enforcement.ResourceDetails`
- v2: `permit.ResourceDetails`

`permit.ResourceDetails` has the fields of v1's, `Type`, `Key` and `Attributes`. A number in
`Attributes` is a `json.Number`, as [M-models-1](#M-models-1) says.

<a id="M-checks-21"></a>
### M-checks-21: GetUserPermissionsRequest becomes UserPermissionsRequest

- v1: `enforcement.GetUserPermissionsRequest`
- v1: `enforcement.NewGetUserPermissionsRequest`
- v2: `permit.UserPermissionsRequest`

`permit.UserPermissionsRequest` is the body that `Client.UserPermissions` sends, which the method
builds from its user and its options; no method takes it. Call `Client.UserPermissions` with
options instead of building a request.

<a id="M-checks-23"></a>
### M-checks-23: AllTenantsCheck takes a context.Context and options

- v1: `permit.Client.AllTenantsCheck`
- v1: `enforcement.PermitEnforcer.AllTenantsCheck`
- v2: `permit.Client.AllTenantsCheck`

`Client.AllTenantsCheck` takes a `context.Context` first, then a `permit.User`, the action as a
string, a `permit.Resource` and options, as `Client.Check` does, and returns the tenants in which
the PDP allows the check as a `[]permit.TenantDetails`. `permit.WithDecisionContext` gives the
check its context, a `map[string]any`; v1's `permit.Client.AllTenantsCheck` took no context, and
the enforcer's took a `map[string]string`:

```go
tenants, err := client.AllTenantsCheck(ctx,
	permit.User{Key: "alice"},
	"read",
	permit.Resource{Type: "document"},
	permit.WithDecisionContext(map[string]any{"business_hours": true}),
)
```

It returns an error for every failure, and never tenants with it:

- a user without a key or a resource without a type: an error that matches
  `permit.ErrInvalidConfig`, and no request;
- a 404 with an empty body, which is how the cloud PDP answers the route, as only the PDP
  container serves it: an error that matches `permit.ErrContainerPDPOnly`, not
  `permit.ErrNotFound`, after one request. Give `permit.WithPDPURL` the URL of a PDP container;
- a reply with another error status, such as 422, or 429 after the retries: a `*permit.Error` with
  the status and the body;
- a reply in 200-299 that is not a JSON object with a list `allowed_tenants` of decisions, each
  with an `allow` that is `true` or `false` and a `tenant` with a `key`: a `*permit.Error` that
  matches `permit.ErrMalformedDecision`. v1 read a decision without `allow`, or with `allow`
  null, as a denial, and a reply without `allowed_tenants` as no tenants.

Up to v1.2.8, v1's `AllTenantsCheck` also returned the tenants whose decision was
`"allow": false`. v1.3.0 returns only the tenants in which the PDP allows the check, as v2 does.

`Client.UserPermissions`, which the PDP container and the cloud PDP both serve, returns the
permissions of a user in each tenant, under the key `__tenant:<tenant>`.

<a id="M-checks-24"></a>
### M-checks-24: AllTenantsCheckResponse has no counterpart

- v1: `enforcement.AllTenantsCheckResponse`
- v2: not exposed in v2

`Client.AllTenantsCheck` returns the tenants that the PDP allows as a `[]permit.TenantDetails`: the
SDK reads the decision of each tenant of the PDP's reply itself, and returns an error when one is
not `true` or `false`.

<a id="M-checks-26"></a>
### M-checks-26: DefaultTenant becomes WithDefaultTenant

- v1: `enforcement.DefaultTenant`
- v2: `permit.WithDefaultTenant`

v1's `DefaultTenant` was the constant `default`: `Resource.Build` set it as the tenant of a
resource without one, and `FilterObjects` built each of its resources so, while a resource built
as a struct literal, without `Build`, was sent without a tenant. Nothing could change it. v2
sends the tenant `default` for each resource without a tenant, in each decision, and a client
option changes it: `permit.WithDefaultTenant("tenant-a")` sends the tenant `tenant-a` instead,
and `permit.WithoutDefaultTenant()` sends no tenant, as a v1 struct literal did. They are the
counterparts of `multi_tenancy.default_tenant` and `multi_tenancy.use_default_tenant_if_empty` in
Permit's Python SDK. Unlike that SDK, v2 does not copy the tenant into the context of the
resource, as [The default tenant](README.md#the-default-tenant) says.

<a id="M-projects-1"></a>
### M-projects-1: Projects becomes Client.Projects

- v1: `api.Projects`
- v1: `api.NewProjectsApi`
- v2: `permit.ProjectsService`

Call the methods of the projects on the `Projects` field of the client, `client.Projects`, in
place of `client.Api.Projects`; `permit.New` builds it, so nothing takes the place of
`api.NewProjectsApi`. Each method takes a `context.Context` first, and needs no scope: it sends
no request for the scope of the API key and reads none of `permit.WithScope`, so a client with an
organization-level API key, whose scope has no project and no environment, calls them without
`WithScope`.

The project models keep their names and change their fields: `models.ProjectRead` has `ID`,
`OrganizationID`, `URNNamespace` and `ActivePolicyRepoID` in place of `Id`, `OrganizationId`,
`UrnNamespace` and `ActivePolicyRepoId`; its optional fields are plain strings, empty when the
reply has none, in place of pointers; `CreatedAt` and `UpdatedAt` are `models.Time`, which embeds
`time.Time`; and `Settings` is `models.Attributes`, whose numbers are `json.Number`, as
[M-models-1](#M-models-1) says.

<a id="M-projects-2"></a>
### M-projects-2: GetById and GetByKey become Get

- v1: `api.Projects.Get`
- v1: `api.Projects.GetById`
- v1: `api.Projects.GetByKey`
- v2: `permit.ProjectsService.Get`

`ProjectsService.Get(ctx, projectKey)` takes the key or the ID of the project, as all three v1
methods sent the same request: pass `id.String()` for a `uuid.UUID`. A key is sent escaped, as one
segment of the path, and an empty key, `.` or `..`, or a key that holds a `/` or a `%`
([M-wire-6](#M-wire-6)), is an error that matches `permit.ErrInvalidConfig`, with no request. A
project that the organization does not have is a `*permit.Error` that matches `permit.ErrNotFound`.

<a id="M-projects-3"></a>
### M-projects-3: Projects.List returns a page, and All reads every page

- v1: `api.Projects.List`
- v2: `permit.ProjectsService.List`

`ProjectsService.List(ctx, opts)` takes a `*permit.ListOptions`, nil for the first page with the
API's default of 30 projects, in place of the page and the number of projects as two ints, and
returns a `*permit.Page[models.ProjectRead]`, as [M-lists-1](#M-lists-1) says. v1 failed for
more than 100 projects on a page before any request; v2 sends the number as given, and the API
answers above 100 with an error. `ProjectsService.All(ctx, opts)` returns an
`iter.Seq2[models.ProjectRead, error]` that reads every page, 100 projects at a time:

```go
for project, err := range client.Projects.All(ctx, nil) {
	if err != nil {
		return err
	}
	fmt.Println(project.Key)
}
```

<a id="M-projects-4"></a>
### M-projects-4: Projects.Create takes models.ProjectCreate with its initial environments

- v1: `api.Projects.Create`
- v2: `permit.ProjectsService.Create`

Build the project as a struct literal, such as
`models.ProjectCreate{Key: "my-project", Name: "My project"}`, in place of
`models.NewProjectCreate`; an optional field that is empty is left out of the request, in place
of a nil pointer. `InitialEnvironments` is new: nil lets the API create its two default
environments, Development and Production, as v1 always did, and an empty slice that is not nil
sends an empty list, for a project whose environments you create yourself. Each initial
environment is a `models.EnvironmentCreate`, whose `Description` and `CustomBranchName` are plain
strings, left out when empty, in place of v1's pointers; `JWKS` and `Settings` are new. A key
that another project of the organization has is a `*permit.Error` that matches
`permit.ErrConflict`. Create is sent again only after a 429, as [M-wire-5](#M-wire-5) says, as
the API may have created the project when a request got no complete reply.

<a id="M-projects-5"></a>
### M-projects-5: Projects.Update takes models.ProjectUpdate, which can send null

- v1: `api.Projects.Update`
- v2: `permit.ProjectsService.Update`

Build the change as a struct literal of `models.ProjectUpdate`, in place of
`models.NewProjectUpdate` and its setters. The request holds only the fields that are set, and
the project keeps the others. `Description`, `Settings` and `ActivePolicyRepoID` are each a
`models.Optional`: unset leaves the field out, and the project keeps its value; `models.Null`
sends null, which v1 could not send; and `models.Some` sends the value. Null clears the
description, stores null for the settings, and switches the project from its policy repository
back to Permit's policy. `Some` of the settings replaces them as a whole, an empty map as `{}`.
`Name` is a plain string, left out when empty.

<a id="M-projects-6"></a>
### M-projects-6: Projects.Delete of a project that is gone returns nil

- v1: `api.Projects.Delete`
- v2: `permit.ProjectsService.Delete`

`ProjectsService.Delete(ctx, projectKey)` returns nil when the API answers 404, as the project
is gone already, such as when a retry follows a delete that succeeded; v1 returned an error with
the code `NotFound`. A mistyped key returns nil too, so check the key before a delete that must
remove something. Any other error status is a `*permit.Error` with the status and the body.

<a id="M-environments-1"></a>
### M-environments-1: Environments becomes Client.Environments, whose methods take the project

- v1: `api.Environments`
- v1: `api.NewEnvironmentsApi`
- v2: `permit.EnvironmentsService`

Call the methods of the environments on the `Environments` field of the client,
`client.Environments`, in place of `client.Api.Environments`; `permit.New` builds it, so nothing
takes the place of `api.NewEnvironmentsApi`. Each method takes a `context.Context` first, then
the key or the ID of the project, which v1 read from the project of the client's context: pass
the project that v1's context named. The methods need no scope: they send no request for the
scope of the API key and read none of `permit.WithScope`, so one client acts on the environments
of any project that its API key may reach.

`models.EnvironmentRead`, which `Create` and `Update` return, has `ID`, `OrganizationID` and
`ProjectID` in place of `Id`, `OrganizationId` and `ProjectId`; its optional fields are plain
strings, empty when the reply has none, in place of pointers; `CreatedAt` and `UpdatedAt` are
`models.Time`, which embeds `time.Time`; and it has the fields of the reply that v1 dropped:
`Settings`, a `models.Attributes` whose numbers are `json.Number`, as [M-models-1](#M-models-1)
says, `JWKS`, a `*models.JwksConfig`, `JWKSUnpinned` and `AVPPolicyStoreID`.

<a id="M-environments-2"></a>
### M-environments-2: GetById and GetByKey become Get, which returns the email configuration

- v1: `api.Environments.Get`
- v1: `api.Environments.GetById`
- v1: `api.Environments.GetByKey`
- v2: `permit.EnvironmentsService.Get`

`EnvironmentsService.Get(ctx, projectKey, environmentKey)` takes the key or the ID of the
environment, as all three v1 methods sent the same request: pass `id.String()` for a
`uuid.UUID`. It returns a `*models.EnvironmentReadWithEmailConfig`, the model that the API
returns, in place of a `*models.EnvironmentRead`, which dropped fields of the reply: it embeds
`models.EnvironmentRead`, whose fields it promotes, so `environment.Key` reads as before, and
`environment.EnvironmentRead` is the value that code which takes a `models.EnvironmentRead`
needs; `EmailConfiguration` is the ID of the environment's email configuration. A key is sent
escaped, as one segment of the path, and an empty key, `.` or `..`, or a key that holds a `/` or a
`%` ([M-wire-6](#M-wire-6)), is an error that matches `permit.ErrInvalidConfig`, with no request. An
environment that the project does not have is a `*permit.Error` that matches `permit.ErrNotFound`.

<a id="M-environments-3"></a>
### M-environments-3: Environments.List returns a page, and All reads every page

- v1: `api.Environments.List`
- v2: `permit.EnvironmentsService.List`

`EnvironmentsService.List(ctx, projectKey, opts)` takes a `*permit.ListOptions`, nil for the
first page with the API's default of 30 environments, in place of the page and the number of
environments as two ints, and returns a
`*permit.Page[models.EnvironmentReadWithEmailConfig]`, as [M-lists-1](#M-lists-1) says, whose
items are the model of [M-environments-2](#M-environments-2). v1 failed for more than 100
environments on a page before any request; v2 sends the number as given, and the API answers
above 100 with an error. `EnvironmentsService.All(ctx, projectKey, opts)` returns an
`iter.Seq2[models.EnvironmentReadWithEmailConfig, error]` that reads every page, 100
environments at a time:

```go
for environment, err := range client.Environments.All(ctx, "my-project", nil) {
	if err != nil {
		return err
	}
	fmt.Println(environment.Key)
}
```

<a id="M-environments-4"></a>
### M-environments-4: Environments.Create takes the project, and sends settings and JWKS

- v1: `api.Environments.Create`
- v2: `permit.EnvironmentsService.Create`

`EnvironmentsService.Create(ctx, projectKey, environment)` creates the environment in the
project that it names, and sends the settings and the configuration of the JSON Web Key Sets of
the `models.EnvironmentCreate` when they are set, which v1 could not send; see
[M-environments-7](#M-environments-7). A key that another environment of the project has is a
`*permit.Error` that matches `permit.ErrConflict`. Create is sent again only after a 429, as
[M-wire-5](#M-wire-5) says, as the API may have created the environment when a request got no
complete reply.

<a id="M-environments-5"></a>
### M-environments-5: Environments.Update takes the project, and can send null

- v1: `api.Environments.Update`
- v2: `permit.EnvironmentsService.Update`

`EnvironmentsService.Update(ctx, projectKey, environmentKey, update)` takes a
`models.EnvironmentUpdate`, whose request holds only the fields that are set, and the
environment keeps the others; see [M-environments-8](#M-environments-8). It returns the
environment as a `*models.EnvironmentRead`. An update is sent again after a 500, 502, 503 or 504
reply or a failed connection, as sending it twice sets the same fields.

<a id="M-environments-6"></a>
### M-environments-6: Environments.Delete of an environment that is gone returns nil

- v1: `api.Environments.Delete`
- v2: `permit.EnvironmentsService.Delete`

`EnvironmentsService.Delete(ctx, projectKey, environmentKey)` returns nil when the API answers
404, as the environment is gone already, such as when a retry follows a delete that succeeded;
v1 returned an error with the code `NotFound`. A mistyped key returns nil too, so check the key
before a delete that must remove something. Any other error status is a `*permit.Error` with the
status and the body.

<a id="M-environments-7"></a>
### M-environments-7: models.EnvironmentCreate has plain strings, settings and JWKS

- v1: `models.EnvironmentCreate` of pkg/models, with pointer fields and a constructor
- v2: `models.EnvironmentCreate`

Build the environment as a struct literal, such as
`models.EnvironmentCreate{Key: "staging", Name: "Staging"}`, in place of
`models.NewEnvironmentCreate`. `Description` and `CustomBranchName` are plain strings, left out of
the request when empty, in place of v1's `*string`. `Settings`, a `models.Attributes`, and
`JWKS`, a `*models.JwksConfig`, are new, each left out when nil; an empty `Settings` that is not
nil sends `{}`. The `Audience` and the `Issuer` of a `models.JwksConfig` are each a
`models.Optional[models.StringOrList]`: `models.Some(models.OneString("app"))` sends a JSON
string, and `models.Some(models.StringList("app", "admin"))` a JSON array, and one read from a
reply keeps the form that the reply gave it; `models.Null` sends null, which clears it in an
update, and unset leaves it out, so an update keeps the stored one. Its `UserKeyClaim`, the claim
of a token whose value is the key of the Permit user, is a `models.Optional[string]` that does
the same.

<a id="M-environments-8"></a>
### M-environments-8: models.EnvironmentUpdate has Optional fields, settings and JWKS

- v1: `models.EnvironmentUpdate` of pkg/models, with pointer fields and setters
- v2: `models.EnvironmentUpdate`

Build the change as a struct literal of `models.EnvironmentUpdate`, in place of
`models.NewEnvironmentUpdate` and its setters. `Name` is a plain string, left out when empty, and
the environment keeps its name. `Description` and `CustomBranchName`, which were `*string`, are
`models.Optional[string]`, and `JWKS` and `Settings` are new, a
`models.Optional[models.JwksConfig]` and a `models.Optional[models.Attributes]`: unset leaves the
field out, and the environment keeps it; `models.Null[T]()` sends null, which v1 could not send;
and `models.Some(value)` sends the value, the settings and the configuration as a whole.

<a id="M-environments-9"></a>
### M-environments-9: StatsEnvironments of the generated client becomes Environments.Stats

- v1: `openapi.EnvironmentsApiService.StatsEnvironments`
- v2: `permit.EnvironmentsService.Stats`

v1 read the statistics of an environment only through the generated client of `pkg/openapi`.
Call `client.Environments.Stats(ctx, projectKey, environmentKey)` instead, with the key or the ID
of the project and of the environment. It returns a `*models.EnvironmentStats`, which embeds
`models.EnvironmentRead`, whose fields it promotes, as
[M-environments-2](#M-environments-2) says of `Get`, with `PDPConfigs` and `Stats`. `Stats` is a
`models.EnvironmentStatistics` in place of v1's `models.Statistics`: its counts are `int`, and it
adds `MAU`, the number of monthly active users. A `models.PDPConfigRead` has `ID`,
`OrganizationID`, `ProjectID` and `EnvironmentID` in place of `Id`, `OrganizationId`,
`ProjectId` and `EnvironmentId`, and the fields of the reply that v1 dropped. Its credentials
print as a marker, also with `%+v` and in a log, and their `Value` method returns them; the
client also replaces them in its later errors and log lines.

<a id="M-environments-10"></a>
### M-environments-10: CopyEnvironment of the generated client becomes Environments.Copy

- v1: `openapi.EnvironmentsApiService.CopyEnvironment`
- v2: `permit.EnvironmentsService.Copy`

v1 copied an environment only through the generated client of `pkg/openapi`. Call
`client.Environments.Copy(ctx, projectKey, environmentKey, environmentCopy)` instead: it copies
the environment that the keys name into the target of a `models.EnvironmentCopy`, and returns the
environment that it copied into as a `*models.EnvironmentRead`. Build the copy as a struct
literal:

- `TargetEnv` is a `models.EnvironmentCopyTarget` in place of v1's `models.TargetEnv`: `Existing`,
  a plain string left out when empty, names an existing environment, and `New`, a
  `*models.EnvironmentCreate` in place of v1's `*models.New`, creates one, with its settings and
  the configuration of its JSON Web Key Sets.
- `ConflictStrategy` is a `models.EnvironmentCopyConflictStrategy`, an open enum, in place of a
  `*string`: `models.EnvironmentCopyConflictStrategyFail` or
  `models.EnvironmentCopyConflictStrategyOverwrite`, left out when empty.
- `Scope` is a `models.EnvironmentCopyScope`, left out when it is the zero value, in place of
  v1's `*models.Scope`. Each of its filters, `Resources`, `Roles`, `UserSets`, `ResourceSets` and
  the new `CustomPolicies`, is a `models.EnvironmentCopyScopeFilters` in place of v1's
  `*models.Resources`, `*models.UserSets` and `*models.ResourceSets`, and the `*models.Roles` of
  v1's `Scope`, which held resource roles and not a filter, as
  [M-environments-11](#M-environments-11) says. A nil
  `Include` or `Exclude` is left out, and an empty list that is not nil sends `[]`.
- `DeleteTargetOnlyConditionSets` is new: v1 could not send it. False, its zero value, is left
  out, and the copy deletes no condition set of the target.

`Copy` is sent again only after a 429, as [M-wire-5](#M-wire-5) says, as the API may have copied
the environment when a request got no complete reply. It needs a project-level API key, or an
organization-level one. `EnvironmentsService.CopyAsync` and `EnvironmentsService.CopyResult`,
which v1 did not have, submit a copy that runs in the background and read its task.

<a id="M-environments-11"></a>
### M-environments-11: The models of an environment copy are renamed

- v1: `models.TargetEnv`
- v1: `models.New`
- v1: `models.Jwks`
- v1: `models.Scope`
- v1: `models.Resources`
- v1: `models.UserSets`
- v1: `models.ResourceSets`
- v1: `models.CopyEnvironmentScopeRoles`
- v2: `models.EnvironmentCopy`

v1's `models.EnvironmentCopy` took its target as a `models.TargetEnv` and its scope as a
`*models.Scope`. In v2's `models.EnvironmentCopy`, as [M-environments-10](#M-environments-10)
says:

- `TargetEnv` is a `models.EnvironmentCopyTarget`, whose `New`, a `*models.New` in v1, is a
  `*models.EnvironmentCreate`. The keys of v1's `models.Jwks` go in the `JWKS` of its `JWKS`, a
  `*models.JwksConfig` that holds a `*models.JwksObj`.
- `Scope` is a `models.EnvironmentCopyScope`, whose filters are each a
  `models.EnvironmentCopyScopeFilters`. v1's `*models.Scope` held its `Resources`, `UserSets` and
  `ResourceSets` in a `*models.Resources`, a `*models.UserSets` and a `*models.ResourceSets`, with
  the same `Include` and `Exclude`, and its `Roles` in a `*models.Roles`, which held resource
  roles and not a filter, as [M-resource-roles-12](#M-resource-roles-12) says.
  `models.CopyEnvironmentScopeRoles` was the roles filter of v1's `models.EnvironmentCopyScope`,
  which no request sent.

<a id="M-environments-12"></a>
### M-environments-12: models.Statistics becomes models.EnvironmentStatistics

- v1: `models.Statistics`
- v2: `models.EnvironmentStatistics`

The `Stats` of the `models.EnvironmentStats` that `EnvironmentsService.Stats` returns is a
`models.EnvironmentStatistics` in place of v1's `models.Statistics`: its counts are `int` in place
of `int32`, and `MAU`, the number of monthly active users, is new, as
[M-environments-9](#M-environments-9) says.

<a id="M-apikeys-1"></a>
### M-apikeys-1: GetEnvironmentApiKey becomes Client.APIKeys.GetEnvironmentKey

- v1: `openapi.APIKeysApiService.GetEnvironmentApiKey`
- v2: `permit.APIKeysService.GetEnvironmentKey`

Call the methods of the API keys on the `APIKeys` field of the client, `client.APIKeys`, in place
of the generated `APIKeysApiService` of `pkg/openapi` and its request builders: each method takes
a `context.Context` first, then its parameters, and sends its request without `Execute`.
`APIKeysService.GetEnvironmentKey(ctx, projectKey, environmentKey)` takes the key or the ID of the
project and of the environment, each sent escaped as one segment of the path, and needs no scope:
it sends no request for the scope of the API key and reads none of `permit.WithScope`.

The calls return a `*models.APIKeyRead`, whose fields change: `ID`, `OrganizationID`, `ProjectID`
and `EnvironmentID` in place of `Id`, `OrganizationId`, `ProjectId` and `EnvironmentId`; its
optional fields are plain values, empty when the reply has none, in place of pointers; `CreatedAt`
and `LastUsedAt` are `models.Time`, which embeds `time.Time`; `Name`, `Env`, a
`*models.EnvironmentRead`, and `Project` are new; and `CreatedByMember` is not in the v2 model. The
credential of the key, a `*string` in v1, is a type that prints a marker in its place with `fmt`,
`log/slog` and `encoding/json`: call its `Value` method to read it. The client keeps each credential
that its calls return out of its errors and its log lines, as it does its own API key.

<a id="M-apikeys-2"></a>
### M-apikeys-2: ListApiKeys returns a page, and All reads every page

- v1: `openapi.APIKeysApiService.ListApiKeys`
- v2: `permit.APIKeysService.List`

`APIKeysService.List(ctx, opts)` takes a `*permit.APIKeysListOptions`, nil for the first page
with the API's default of 30 keys, in place of the `Page` and `PerPage` setters of the request,
and returns a `*permit.Page[models.APIKeyRead]` with the counts of the reply, in place of a
`*models.PaginatedResultAPIKeyRead`, as [M-lists-1](#M-lists-1) says. The options embed
`permit.ListOptions`, and filter by the level of the key, `ObjectType`, and by the ID of its
project, `Project`, neither of which v1 could send. `APIKeysService.All(ctx, opts)` returns an
`iter.Seq2[models.APIKeyRead, error]` that reads every page, 100 keys at a time. The keys of a list
hold no credential: `APIKeysService.Get` returns that of one key.

<a id="M-apikeys-3"></a>
### M-apikeys-3: GetApiKey becomes Get

- v1: `openapi.APIKeysApiService.GetApiKey`
- v2: `permit.APIKeysService.Get`

`APIKeysService.Get(ctx, apiKeyID)` takes the ID of the key, sent escaped as one segment of the
path; an empty ID, `.` or `..` is an error that matches `permit.ErrInvalidConfig`, with no
request, and so is the ID `scope`, which names the route of the scope of the API key, not a key.
A key that the organization does not have is a `*permit.Error` that matches
`permit.ErrNotFound`.

<a id="M-apikeys-4"></a>
### M-apikeys-4: CreateApiKey takes models.APIKeyCreate as a value

- v1: `openapi.APIKeysApiService.CreateApiKey`
- v2: `permit.APIKeysService.Create`

Build the key as a struct literal, such as
`models.APIKeyCreate{OrganizationID: orgID, ObjectType: models.MemberAccessObjOrg}`, in place
of `models.NewAPIKeyCreate` and its setters; an optional field that is empty is left out of the
request, in place of a nil pointer, and the API gives it its default. Without an `ObjectType`, the
API makes an environment-level key, which needs a `ProjectID` and an `EnvironmentID`; a
project-level key needs a `ProjectID`. `ObjectType`, `AccessLevel`
and `OwnerType` are open enums with a constant for each value, such as `models.MemberAccessObjEnv`,
`models.MemberAccessLevelRead` and `models.APIKeyOwnerTypeMember`, and `models.APIKeyOwnerType`
has the value `nats_pdp_config`, which v1 did not know. Create is sent again only after a 429, as
[M-wire-5](#M-wire-5) says, as the API may have created the key when a request got no complete
reply.

<a id="M-apikeys-5"></a>
### M-apikeys-5: DeleteApiKey of a key that is gone returns nil

- v1: `openapi.APIKeysApiService.DeleteApiKey`
- v2: `permit.APIKeysService.Delete`

`APIKeysService.Delete(ctx, apiKeyID)` returns nil when the API answers 404, as the key is gone
already, such as when a retry follows a delete that succeeded; v1 returned an error. A mistyped
ID returns nil too, so check the ID before a delete that must remove something. Any other error
status is a `*permit.Error` with the status and the body.

<a id="M-resources-1"></a>
### M-resources-1: Resources becomes Client.Resources, which acts on the environment of the scope

- v1: `api.Resources`
- v1: `api.NewResourcesApi`
- v2: `permit.ResourcesService`

Call the methods of the resources on the `Resources` field of the client, `client.Resources`, in
place of `client.Api.Resources`; `permit.New` builds it, so nothing takes the place of
`api.NewResourcesApi`. Each method takes a `context.Context` first, and acts on the environment
of the client's scope, as v1's methods acted on the environment of the client's context:
`permit.WithScope`, or else the scope of the API key, which the client looks up once, as
[M-scope-2](#M-scope-2) says. A scope without an environment, such as that of a project-level API
key without `permit.WithScope`, is an error that matches `permit.ErrInvalidConfig`, with no
request for the call.

The resource models keep their names and change their fields: `models.ResourceRead` has `ID`,
`OrganizationID`, `ProjectID`, `EnvironmentID` and `URN` in place of `Id`, `OrganizationId`,
`ProjectId`, `EnvironmentId` and `Urn`; its optional fields are plain values, empty or nil when
the reply has none, in place of pointers; `CreatedAt` and `UpdatedAt` are `models.Time`, which
embeds `time.Time`; and it has the fields of the reply that v1 dropped: `TypeAttributes`, a
`models.Attributes` whose numbers are `json.Number`, as [M-models-1](#M-models-1) says, `Roles`,
`Relations` and `ActionGroups`. Build `models.ResourceCreate`, `models.ResourceReplace` and
`models.ResourceUpdate` as struct literals, in place of their constructors and setters: an
optional field that is its zero value is left out of the request, in place of a nil pointer, and
`TypeAttributes`, `Roles` and `Relations`, which v1 could not send, are new.

<a id="M-resources-2"></a>
### M-resources-2: GetById and GetByKey become Get

- v1: `api.Resources.Get`
- v1: `api.Resources.GetById`
- v1: `api.Resources.GetByKey`
- v2: `permit.ResourcesService.Get`

`ResourcesService.Get(ctx, resourceKey)` takes the key or the ID of the resource, as all three v1
methods sent the same request: pass `id.String()` for a `uuid.UUID`. A key is sent escaped, as one
segment of the path, and an empty key, `.` or `..`, or a key that holds a `/` or a `%`
([M-wire-6](#M-wire-6)), is an error that matches `permit.ErrInvalidConfig`, with no request for the
resource. A resource that the environment does not have is a `*permit.Error` that matches
`permit.ErrNotFound`.

<a id="M-resources-3"></a>
### M-resources-3: Resources.List returns a page, and All reads every page

- v1: `api.Resources.List`
- v2: `permit.ResourcesService.List`

`ResourcesService.List(ctx, opts)` takes a `*permit.ResourcesListOptions`, nil for the first page
with the API's default of 30 resources, in place of the page and the number of resources as two
ints, and returns a `*permit.Page[models.ResourceRead]`, as [M-lists-1](#M-lists-1) says. The
options embed `permit.ListOptions`. v1 failed for more than 100 resources on a page before any
request; v2 sends the number as given, and the API answers above 100 with an error.
`ResourcesService.All(ctx, opts)` returns an `iter.Seq2[models.ResourceRead, error]` that reads
every page, 100 resources at a time:

```go
for resource, err := range client.Resources.All(ctx, nil) {
	if err != nil {
		return err
	}
	fmt.Println(resource.Key)
}
```

<a id="M-resources-4"></a>
### M-resources-4: Resources.Search becomes the Search option of List

- v1: `api.Resources.Search`
- v2: `permit.ResourcesListOptions`

v2 has no `Search` method: give the text to `Search` of `permit.ResourcesListOptions`, which
`ResourcesService.List` and `ResourcesService.All` send in the query parameter `search`, as v1's
`Search` did, such as
`client.Resources.List(ctx, &permit.ResourcesListOptions{Search: "document"})` in place of
`client.Api.Resources.Search(ctx, 1, 30, "document")`. An empty `Search` lists every resource.

<a id="M-resources-5"></a>
### M-resources-5: Resources.Create takes models.ResourceCreate with roles and relations

- v1: `api.Resources.Create`
- v2: `permit.ResourcesService.Create`

`ResourcesService.Create(ctx, resource)` sends the `models.ResourceCreate` as
[M-resources-1](#M-resources-1) says: its key, its name and its actions always, an empty map of
actions as `{}`, and each other field that is set, the roles, the relations and the type
attributes of the resource among them. A key that another resource of the environment has is a
`*permit.Error` that matches `permit.ErrConflict`. Create is sent again only after a 429, as
[M-wire-5](#M-wire-5) says, as the API may have created the resource when a request got no
complete reply.

<a id="M-resources-6"></a>
### M-resources-6: ReplaceResource becomes Resources.Replace

- v1: `openapi.ResourcesApiService.ReplaceResource`
- v2: `permit.ResourcesService.Replace`

`ResourcesService.Replace(ctx, resourceKey, resource)` sends the whole definition of the
resource, a `models.ResourceReplace`, with PUT, in place of the generated `ReplaceResource` of
`pkg/openapi` and its request builder. The API replaces the definition of the resource, or creates
the resource when the environment has none with the key, and deletes each action that the
definition does not name, with the permissions and the condition set rules that grant it. A
replace is sent again after a 500, 502, 503 or 504 reply or a failed connection, as sending the
same definition twice leaves the resource with it.

A replace does not clear a field that the definition leaves out: the API keeps the description, the
type attributes, the attributes, the roles and the relations that the resource has. `Attributes`,
`Roles` and `Relations` that are not nil are each the whole set, as in an update
([M-resources-7](#M-resources-7)). The URN is the exception: the API replaces one that is left out
with a URN that it generates, so send the URN of the resource to keep it. `Description` is a
`models.Optional[string]` and `TypeAttributes` a `models.Optional[models.Attributes]`: `models.Null`
sends null, which clears the field, and `models.Some` sends the value. A key that the environment
does not have creates the resource, so check the key before a replace that must not create one.

<a id="M-resources-7"></a>
### M-resources-7: Resources.Update takes models.ResourceUpdate, which can send a null description

- v1: `api.Resources.Update`
- v2: `permit.ResourcesService.Update`

Build the change as a struct literal of `models.ResourceUpdate`, in place of
`models.NewResourceUpdate` and its setters. The request holds only the fields that are set.
`Description` is a `models.Optional[string]` and `TypeAttributes` a
`models.Optional[models.Attributes]`: unset leaves the field out, `models.Null` sends null, which
clears it and which v1 could not send, and `models.Some` sends the value. `Actions`, `Attributes`,
`Roles` and `Relations` are each sent as given, and replace the whole set that the resource has:
nil leaves the map out, and the resource keeps its own; the API deletes each action, attribute,
role or relation that a map with some entries does not name, with what depends on it; and an empty
map that is not nil sends `{}`, which deletes them all. The SDK never sends null for it. An update
is sent again after a 500, 502, 503 or 504 reply or a failed connection, as sending it twice sets
the same fields.

The entries of `Actions`, `Attributes` and `Roles` have `models.Optional` fields too, in a create
and a replace as in an update: the `Description` of each, the `Attributes` of a
`models.ActionBlockEditable` and of a `models.RoleBlockEditable`, and the `GrantedTo` of a
`models.RoleBlockEditable`. `models.Some("...")` takes the place of v1's pointer to a string. Unset
leaves the field out, so that an action, an attribute or a role that the resource has already keeps
it, and `models.Null` sends null, which clears it and which v1 could not send. This clears the
description of `read` and keeps the action `write` as it is:

```go
_, err := client.Resources.Update(ctx, "document", models.ResourceUpdate{
	Actions: map[string]models.ActionBlockEditable{
		"read":  {Description: models.Null[string]()},
		"write": {},
	},
})
```

<a id="M-resources-8"></a>
### M-resources-8: Resources.Delete of a resource that is gone returns nil

- v1: `api.Resources.Delete`
- v2: `permit.ResourcesService.Delete`

`ResourcesService.Delete(ctx, resourceKey)` returns nil when the API answers 404, as the resource
is gone already, such as when a retry follows a delete that succeeded; v1 returned an error with
the code `NotFound`. A mistyped key returns nil too, so check the key before a delete that must
remove something. Any other error status is a `*permit.Error` with the status and the body.

<a id="M-tenants-1"></a>
### M-tenants-1: Tenants becomes Client.Tenants

- v1: `api.Tenants`
- v1: `api.NewTenantsApi`
- v2: `permit.TenantsService`

Call the methods of the tenants on the `Tenants` field of the client, `client.Tenants`, in place
of `client.Api.Tenants`; `permit.New` builds it, so nothing takes the place of
`api.NewTenantsApi`. Each method takes a `context.Context` first. The calls act on the
environment of the client's scope, as v1's acted on the environment of its context: the project
and the environment of `permit.WithScope`, or else those of the API key, as
[M-scope-2](#M-scope-2) says. With `permit.WithFactsViaPDP()`, they go to the PDP container, as
[M-facts-2](#M-facts-2) says. An environment-level API key may call each of them.

`models.TenantRead` has `ID`, `OrganizationID`, `ProjectID` and `EnvironmentID` in place of `Id`,
`OrganizationId`, `ProjectId` and `EnvironmentId`; `Description` is a plain string, empty when
the reply has none, in place of a pointer; `CreatedAt`, `UpdatedAt` and `LastActionAt` are
`models.Time`, which embeds `time.Time`; and `Attributes` is a `models.Attributes`, whose numbers
are `json.Number`, as [M-models-1](#M-models-1) says. `Attributes` is nil when the reply holds
null, as it does after an update that set them to null, and an empty map that is not nil when it
holds `{}`.

`TenantsService.BulkCreate` and `TenantsService.BulkDelete` are new: v1 had no bulk operation of
the tenants, neither in `api.Tenants` nor in its generated client. Each sends all its tenants, or
their keys, in one request to `/v2/facts/{proj_id}/{env_id}/bulk/tenants`, does not wait for sync,
and returns only an error.

<a id="M-tenants-2"></a>
### M-tenants-2: GetById and GetByKey become Get

- v1: `api.Tenants.Get`
- v1: `api.Tenants.GetById`
- v1: `api.Tenants.GetByKey`
- v2: `permit.TenantsService.Get`

`TenantsService.Get(ctx, tenantKey)` takes the key or the ID of the tenant, as all three v1
methods sent the same request: pass `id.String()` for a `uuid.UUID`. A key is sent escaped, as one
segment of the path, and an empty key, `.` or `..`, or a key that holds a `/` or a `%`
([M-wire-6](#M-wire-6)), is an error that matches `permit.ErrInvalidConfig`, with no request for the
tenant. A tenant that the environment does not have is a `*permit.Error` that matches
`permit.ErrNotFound`.

<a id="M-tenants-3"></a>
### M-tenants-3: List and ListByAttributes become List with TenantsListOptions

- v1: `api.Tenants.List`
- v1: `api.Tenants.ListByAttributes`
- v2: `permit.TenantsService.List`

`TenantsService.List(ctx, opts)` takes a `*permit.TenantsListOptions`, nil for the first page of
every tenant with the API's default of 30 tenants, in place of the page and the number of tenants
as two ints, and returns a `*permit.Page[models.TenantRead]`, as [M-lists-1](#M-lists-1) says. v1
failed for more than 100 tenants on a page before any request; v2 sends the number as given, and
the API answers above 100 with an error. A request that fails is an error, also a 500; before
v1.3.0, `List` and `ListByAttributes` returned no error for it, so it looked like an empty list.

The `Attributes` of the options take the place of `ListByAttributes`: each
`permit.AttributeFilter`, which `permit.AttributeEquals(name, value)` builds, keeps the tenants
whose attribute `name` equals the value, and is sent as the query parameter `attr_<name>`, as v1
sent each entry of its map. The value is a string, a bool, an int, an int64 or a float64, in
place of any value that v1 printed with `%v`; a float64 is sent in digits, without an exponent,
such as `1000000` where v1 sent `1e+06`, and NaN or an infinity is an error that matches
`permit.ErrInvalidConfig`, as are a filter without a name and a filter whose name an earlier
filter has, which v1's map could not hold.
`TenantsService.All(ctx, opts)` returns an `iter.Seq2[models.TenantRead, error]` that reads every
page, 100 tenants at a time:

```go
opts := &permit.TenantsListOptions{
	Attributes: []permit.AttributeFilter{permit.AttributeEquals("tier", "gold")},
}
for tenant, err := range client.Tenants.All(ctx, opts) {
	if err != nil {
		return err
	}
	fmt.Println(tenant.Key)
}
```

<a id="M-tenants-4"></a>
### M-tenants-4: Tenants.Create takes models.TenantCreate

- v1: `api.Tenants.Create`
- v2: `permit.TenantsService.Create`

Build the tenant as a struct literal, such as
`models.TenantCreate{Key: "tenant-a", Name: "Tenant A"}`, in place of `models.NewTenantCreate`.
`Description` is a plain string, left out of the request when empty, in place of a `*string`,
and `Attributes`, a `models.Attributes`, is left out when nil; an empty map that is not nil sends
`{}`. A key that another tenant of the environment has is a `*permit.Error` that matches
`permit.ErrConflict`. Create is sent again only after a 429, as [M-wire-5](#M-wire-5) says, as
the API may have created the tenant when a request got no complete reply.

<a id="M-tenants-5"></a>
### M-tenants-5: Tenants.Update takes models.TenantUpdate, which can send null

- v1: `api.Tenants.Update`
- v2: `permit.TenantsService.Update`

Build the change as a struct literal of `models.TenantUpdate`, in place of
`models.NewTenantUpdate` and its setters. The request holds only the fields that are set, and the
tenant keeps the others. `Name` is a plain string, left out when empty. `Description` and
`Attributes` are a `models.Optional[string]` and a `models.Optional[models.Attributes]`: unset
leaves the field out; `models.Null[T]()` sends null, which v1 could not send, and removes the
description, or stores the attributes as null; and `models.Some(value)` sends the value. The
attributes that an update sends replace the tenant's attributes as a whole: `models.Some` of an
empty map sends `{}`, which removes every attribute.

<a id="M-tenants-6"></a>
### M-tenants-6: Tenants.Delete of a tenant that is gone returns nil

- v1: `api.Tenants.Delete`
- v2: `permit.TenantsService.Delete`

`TenantsService.Delete(ctx, tenantKey)` returns nil when the API answers 404, as the tenant is
gone already, such as when a retry follows a delete that succeeded; v1 returned an error with the
code `NotFound`. A mistyped key returns nil too, so check the key before a delete that must remove
something. Any other error status is a `*permit.Error` with the status and the body.

<a id="M-tenants-7"></a>
### M-tenants-7: Tenants.WaitForSync takes a time.Duration and waits on creates only

- v1: `api.Tenants.WaitForSync`
- v2: `permit.TenantsService.WaitForSync`

`TenantsService.WaitForSync(timeout, opts...)` takes the timeout as a `time.Duration`, in place
of a `*time.Duration` whose nil meant the timeout of the configuration, and options, in place of
`api.WaitForSyncOptions`, as [M-facts-3](#M-facts-3) says. It returns a copy of the service whose
calls carry the wait; the service that it is called on keeps none.

The PDP container waits for sync on the create of a tenant only. A call through the copy of any
other method, such as `Update` or `Delete`, is an error that matches `permit.ErrInvalidConfig`,
and no request is sent; v1 sent the headers of the wait with every call through its copy. A
client without `permit.WithFactsViaPDP()` gets the same error for every call through the copy,
as only the PDP container waits; v1 logged a warning and made the calls without the wait.

<a id="M-tenants-8"></a>
### M-tenants-8: ListTenantUsers becomes ListUsers, and AllUsers reads every page

- v1: `api.Tenants.ListTenantUsers`
- v2: `permit.TenantsService.ListUsers`

`TenantsService.ListUsers(ctx, tenantKey, opts)` takes a `*permit.TenantUsersListOptions`, nil for
the first page of every user in the tenant with the API's default of 30 users, in place of the
page and the number of users as two ints, and returns a `*permit.Page[models.UserRead]` with the
counts of the reply, in place of a `[]models.UserRead` of the reply's data alone, as
[M-lists-1](#M-lists-1) says. v1 failed for a page below 1, and for a number of users below 1 or
above 100, before any request; v2 sends a number that is not 0 as given, and the API answers above
100 with an error. The options also filter the list: `Search` and `Role` are sent in the query
parameters `search` and `role`, which v1's `ListTenantUsers` did not send.
`TenantsService.AllUsers(ctx, tenantKey, opts)` returns an `iter.Seq2[models.UserRead, error]`
that reads every page, 100 users at a time. `models.UserRead` changes as [M-users-1](#M-users-1)
says.

<a id="M-tenants-9"></a>
### M-tenants-9: DeleteTenantUser of the generated client becomes RemoveUser, which returns nil for a 404

- v1: `openapi.TenantsApiService.DeleteTenantUser`
- v2: `permit.TenantsService.RemoveUser`

v1's `pkg/api` had no method that removes a user from a tenant: only the generated client of
`pkg/openapi` had one, `TenantsApiService.DeleteTenantUser`, which took the project and the
environment as arguments and sent
`DELETE /v2/facts/{proj_id}/{env_id}/tenants/{tenant_id}/users/{user_id}`.
`TenantsService.RemoveUser(ctx, tenantKey, userKey)` sends the same request in the environment of
the client's scope, or, with `permit.WithFactsViaPDP()`, to the PDP container,
`DELETE /facts/tenants/{tenant_id}/users/{user_id}`, which answers it without waiting for sync.
The API deletes a user who then has no role and no membership in any tenant from the environment
too: a get of that user answers 404. RemoveUser returns nil when the API answers 404, as the
user is not in the tenant, such as when a retry follows a removal that succeeded; a mistyped key
returns nil too. Any other error status is a `*permit.Error` with the status and the body. It is
sent again after a 500, 502, 503 or 504 reply or a failed connection, as after a 429, as removing
a user twice leaves it removed.

<a id="M-tenants-10"></a>
### M-tenants-10: AddUser adds a user to a tenant without a role, which v1 could not do

- v1: no method of `pkg/api` and no operation of the generated client of `pkg/openapi` sent `POST /v2/facts/{proj_id}/{env_id}/tenants/{tenant_id}/users`
- v2: `permit.TenantsService.AddUser`

`TenantsService.AddUser(ctx, tenantKey, user)` sends a `models.UserCreate`, as
`UsersService.Create` does, to `POST /v2/facts/{proj_id}/{env_id}/tenants/{tenant_id}/users`,
which the API's documentation describes as the create of a user and its add to the tenant, and
returns the user as a `*models.UserRead`. A user without `RoleAssignments` is added to the tenant
without a role; the API's documentation says that it applies each role assignment as a create of
a user does, in the tenant that it names. The API's documentation lists 409 for causes such as a
user that exists already, a `*permit.Error` that matches `permit.ErrConflict`. AddUser is sent
again only after a 429, as [M-wire-5](#M-wire-5) says, as the API may have created the user when a
request got no complete reply. The PDP container answers it without waiting for sync, so a call
through the copy that `TenantsService.WaitForSync` returns is an error that matches
`permit.ErrInvalidConfig`, and no request is sent.

<a id="M-resource-actions-1"></a>
### M-resource-actions-1: ResourceActions becomes Client.ResourceActions, which acts on the environment of the scope

- v1: `api.ResourceActions`
- v1: `api.NewResourceActionsApi`
- v2: `permit.ResourceActionsService`

Call the methods of the actions of a resource on the `ResourceActions` field of the client,
`client.ResourceActions`, in place of `client.Api.ResourceActions`; `permit.New` builds it, so
nothing takes the place of `api.NewResourceActionsApi`. Each method takes a `context.Context`
first and the key or the ID of the resource next, and acts on the environment of the client's
scope, as v1's methods acted on the environment of the client's context: `permit.WithScope`, or
else the scope of the API key, which the client looks up once, as [M-scope-2](#M-scope-2) says.
A scope without an environment, such as that of a project-level API key without
`permit.WithScope`, is an error that matches `permit.ErrInvalidConfig`, with no request for the
call.

v1's `List`, `Get`, `Create`, `Update` and `Delete` returned the error of the generated client of
`pkg/openapi` as it was, not an `errors.PermitError`. Every v2 method returns a
`*permit.Error`, or an error that wraps one, as [M-errors-1](#M-errors-1) says, so
`errors.Is(err, permit.ErrNotFound)` and the other sentinels work for each of them.

The action models keep their names and change their fields: `models.ResourceActionRead` has
`ID`, `OrganizationID`, `ProjectID`, `EnvironmentID` and `ResourceID` in place of `Id`,
`OrganizationId`, `ProjectId`, `EnvironmentId` and `ResourceId`; its description is a plain
string, empty when the reply has none, in place of a pointer; `CreatedAt` and `UpdatedAt` are
`models.Time`, which embeds `time.Time`; its `Attributes` are a `models.Attributes` whose
numbers are `json.Number`, as [M-models-1](#M-models-1) says; and it has the fields of the reply
that v1 dropped: `V1CompatPath`, `V1CompatIsBuiltIn` and `V1CompatName`. Build
`models.ResourceActionCreate` and `models.ResourceActionUpdate` as struct literals, in place of
their constructors and setters.

<a id="M-resource-actions-2"></a>
### M-resource-actions-2: GetById and GetByKey become Get

- v1: `api.ResourceActions.Get`
- v1: `api.ResourceActions.GetById`
- v1: `api.ResourceActions.GetByKey`
- v2: `permit.ResourceActionsService.Get`

`ResourceActionsService.Get(ctx, resourceKey, actionKey)` takes the key or the ID of the resource
and of the action, as all three v1 methods sent the same request: pass `id.String()` for a
`uuid.UUID`. A key is sent escaped, as one segment of the path, and an empty key, `.` or `..`, or a
key that holds a `/` or a `%` ([M-wire-6](#M-wire-6)), is an error that matches
`permit.ErrInvalidConfig`, with no request for the action. An action that the resource does not have
is a `*permit.Error` that matches `permit.ErrNotFound`.

<a id="M-resource-actions-3"></a>
### M-resource-actions-3: ResourceActions.List returns a page, and All reads every page

- v1: `api.ResourceActions.List`
- v2: `permit.ResourceActionsService.List`

`ResourceActionsService.List(ctx, resourceKey, opts)` takes a
`*permit.ResourceActionsListOptions`, nil for the first page with the API's default of 30
actions, in place of the page and the number of actions as two ints, and returns a
`*permit.Page[models.ResourceActionRead]`, as [M-lists-1](#M-lists-1) says. The options embed
`permit.ListOptions`. v1 failed for more than 100 actions on a page before any request; v2 sends
the number as given, and the API answers above 100 with an error.
`ResourceActionsService.All(ctx, resourceKey, opts)` returns an
`iter.Seq2[models.ResourceActionRead, error]` that reads every page, 100 actions at a time.

<a id="M-resource-actions-4"></a>
### M-resource-actions-4: ListByAttributes becomes the Attributes option of List

- v1: `api.ResourceActions.ListByAttributes`
- v2: `permit.ResourceActionsListOptions`

v2 has no `ListByAttributes` method: give the filters to `Attributes` of
`permit.ResourceActionsListOptions`, which `ResourceActionsService.List` and
`ResourceActionsService.All` send in the query parameters `attr_<name>`, as v1 did. In place of
a `map[string]interface{}`, `Attributes` is a `[]permit.AttributeFilter`, each of which
`permit.AttributeEquals(name, value)` builds, as [M-tenants-3](#M-tenants-3) says, such as
`client.ResourceActions.List(ctx, "document", &permit.ResourceActionsListOptions{Attributes: []permit.AttributeFilter{permit.AttributeEquals("risk", "low")}})`
in place of
`client.Api.ResourceActions.ListByAttributes(ctx, "document", 1, 30, map[string]interface{}{"risk": "low"})`.

The value is a string, a bool, an int, an int64 or a float64. A string is sent as it is, a bool
as `true` or `false`, and an integer as its decimal digits. A float64 is sent in digits, without
an exponent, such as `1000000` or `0.0000001`, where v1 wrote fmt's `%v` form, such as `1e+06` or
`1e-07`; NaN and the infinities are errors that match `permit.ErrInvalidConfig`, with no
request. A value of any other type, such as a map or a slice, which v1 sent as text, does not
compile. Two filters of the same name, which a map could not hold, and a filter without a name
are errors that match `permit.ErrInvalidConfig`, with no request.

<a id="M-resource-actions-5"></a>
### M-resource-actions-5: ResourceActions.Create takes models.ResourceActionCreate as a struct literal

- v1: `api.ResourceActions.Create`
- v2: `permit.ResourceActionsService.Create`

`ResourceActionsService.Create(ctx, resourceKey, action)` sends the `models.ResourceActionCreate`
as [M-resource-actions-1](#M-resource-actions-1) says: its key and its name always, and its
description and its attributes when they are set, an empty map of attributes as `{}`. A key that
another action of the resource has is a `*permit.Error` that matches `permit.ErrConflict`. Create
is sent again only after a 429, as [M-wire-5](#M-wire-5) says, as the API may have created the
action when a request got no complete reply.

<a id="M-resource-actions-6"></a>
### M-resource-actions-6: ResourceActions.Update takes models.ResourceActionUpdate, which can send null

- v1: `api.ResourceActions.Update`
- v2: `permit.ResourceActionsService.Update`

Build the change as a struct literal of `models.ResourceActionUpdate`, in place of
`models.NewResourceActionUpdate` and its setters. The request holds only the fields that are set.
`Description` is a `models.Optional[string]` and `Attributes` a
`models.Optional[models.Attributes]`: unset leaves the field out, `models.Null` sends null, which
clears it and which v1 could not send, and `models.Some` sends the value, the attributes as a
whole. An update is sent again after a 500, 502, 503 or 504 reply or a failed connection, as
sending it twice sets the same fields.

<a id="M-resource-actions-7"></a>
### M-resource-actions-7: ResourceActions.Delete of an action that is gone returns nil

- v1: `api.ResourceActions.Delete`
- v2: `permit.ResourceActionsService.Delete`

`ResourceActionsService.Delete(ctx, resourceKey, actionKey)` returns nil when the API answers
404, as the action is gone already, such as when a retry follows a delete that succeeded; v1
returned the error of the generated client. A mistyped key of the action or of the resource
returns nil too, so check the keys before a delete that must remove something. Any other error
status is a `*permit.Error` with the status and the body.

<a id="M-action-groups-1"></a>
### M-action-groups-1: ResourceActionGroups becomes Client.ResourceActionGroups, with Update

- v1: `api.ResourceActionGroups`
- v1: `api.NewResourceActionGroupsApi`
- v2: `permit.ResourceActionGroupsService`

Call the methods of the action groups on the `ResourceActionGroups` field of the client,
`client.ResourceActionGroups`, in place of `client.Api.ResourceActionGroups`; `permit.New` builds
it, so nothing takes the place of `api.NewResourceActionGroupsApi`. Each method takes a
`context.Context` first, then the key or the ID of the resource, and acts on the environment of
the client's scope, as v1's methods acted on the environment of the client's context:
`permit.WithScope`, or else the scope of the API key, which the client looks up once, as
[M-scope-2](#M-scope-2) says. A scope without an environment, such as that of a project-level API
key without `permit.WithScope`, is an error that matches `permit.ErrInvalidConfig`, with no
request for the call.

`models.ResourceActionGroupRead` has `ID`, `OrganizationID`, `ProjectID`, `EnvironmentID` and
`ResourceID` in place of `Id`, `OrganizationId`, `ProjectId`, `EnvironmentId` and `ResourceId`;
`Description` is a plain string, empty when the reply has none, in place of a pointer;
`Attributes` is a `models.Attributes`, whose numbers are `json.Number`, as
[M-models-1](#M-models-1) says; and `CreatedAt` and `UpdatedAt` are `models.Time`, which embeds
`time.Time`.

`ResourceActionGroupsService.Update(ctx, resourceKey, actionGroupKey, update)` is new: v1 had no
update of an action group. It takes a `models.ResourceActionGroupUpdate`, whose request holds
only the fields that are set. Its `Description` is a `models.Optional[string]` and its `Attributes`
are a `models.Optional[models.Attributes]`: unset leaves the field out, `models.Null` sends null,
which clears it, and `models.Some` sends the value. Its `Actions` are a `[]string`: nil leaves them
out, and the group keeps its actions; an empty slice that is not nil sends `[]`, a group without
actions.

<a id="M-action-groups-2"></a>
### M-action-groups-2: GetById and GetByKey become Get

- v1: `api.ResourceActionGroups.Get`
- v1: `api.ResourceActionGroups.GetById`
- v1: `api.ResourceActionGroups.GetByKey`
- v2: `permit.ResourceActionGroupsService.Get`

`ResourceActionGroupsService.Get(ctx, resourceKey, actionGroupKey)` takes the key or the ID of the
resource and of the action group, as all three v1 methods sent the same request: pass
`id.String()` for a `uuid.UUID`. A key is sent escaped, as one segment of the path, and an empty
key, `.` or `..`, or a key that holds a `/` or a `%` ([M-wire-6](#M-wire-6)), is an error that
matches `permit.ErrInvalidConfig`, with no request. An action group that the resource does not have
is a `*permit.Error` that matches `permit.ErrNotFound`.

<a id="M-action-groups-3"></a>
### M-action-groups-3: ResourceActionGroups.List returns a page, and All reads every page

- v1: `api.ResourceActionGroups.List`
- v2: `permit.ResourceActionGroupsService.List`

`ResourceActionGroupsService.List(ctx, resourceKey, opts)` takes a `*permit.ListOptions`, nil for
the first page with the API's default of 30 action groups, in place of the page and the number of
action groups as two ints, and returns a `*permit.Page[models.ResourceActionGroupRead]`, as
[M-lists-1](#M-lists-1) says. v1 failed for more than 100 action groups on a page before any
request; v2 sends the number as given, and the API answers above 100 with an error.
`ResourceActionGroupsService.All(ctx, resourceKey, opts)` returns an
`iter.Seq2[models.ResourceActionGroupRead, error]` that reads every page, 100 action groups at a
time:

```go
for group, err := range client.ResourceActionGroups.All(ctx, "document", nil) {
	if err != nil {
		return err
	}
	fmt.Println(group.Key, group.Actions)
}
```

<a id="M-action-groups-4"></a>
### M-action-groups-4: ResourceActionGroups.ListByAttributes becomes List, without a filter

- v1: `api.ResourceActionGroups.ListByAttributes`
- v2: `permit.ResourceActionGroupsService.List`
- Bug fix: could never work before

v1's `ListByAttributes` never sent its filter: it listed every action group of the resource,
whatever the map it was given held. v2 has no attribute filter for the action groups: call
`ResourceActionGroupsService.List` or `ResourceActionGroupsService.All`, and keep the action
groups whose `Attributes` match. Code that called `ListByAttributes` got every action group, so
check what it did with those that did not match its filter.

<a id="M-action-groups-5"></a>
### M-action-groups-5: ResourceActionGroups.Create takes models.ResourceActionGroupCreate

- v1: `api.ResourceActionGroups.Create`
- v2: `permit.ResourceActionGroupsService.Create`

Build the action group as a struct literal, such as
`models.ResourceActionGroupCreate{Key: "editing", Name: "Editing", Actions: []string{"read", "write"}}`,
in place of `models.NewResourceActionGroupCreate`. `Description` is a plain string, left out of
the request when empty, in place of a `*string`; `Attributes`, a `models.Attributes`, and
`Actions` are left out when nil, and an empty map or slice that is not nil sends `{}` or `[]`. A
key that another action group of the resource has is a `*permit.Error` that matches
`permit.ErrConflict`. Create is sent again only after a 429, as [M-wire-5](#M-wire-5) says, as
the API may have created the action group when a request got no complete reply.

<a id="M-action-groups-6"></a>
### M-action-groups-6: ResourceActionGroups.Delete deletes the action group, and returns nil when it is gone

- v1: `api.ResourceActionGroups.Delete`
- v2: `permit.ResourceActionGroupsService.Delete`

Up to v1.2.8, v1's `Delete` sent
`DELETE /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/actions/{action_id}`, the route
that deletes an action of the resource: it deleted the action whose key was the group's key, or
failed with 404 and left the action group in place. v1.3.0 sends the route of the action group,
as v2 does: `DELETE /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/action_groups/{action_group_id}`.
If code called `Delete` with v1.2.8 or earlier, check that its resources still have their
actions.

`ResourceActionGroupsService.Delete(ctx, resourceKey, actionGroupKey)` returns nil when the API
answers 404, as the action group is gone already, such as when a retry follows a delete that
succeeded; v1 returned an error. A mistyped key returns nil too, so check the key before a delete
that must remove something. Any other error status is a `*permit.Error` with the status and the
body.

<a id="M-resource-attributes-1"></a>
### M-resource-attributes-1: ResourceAttributes becomes Client.ResourceAttributes, which acts on the environment of the scope

- v1: `api.ResourceAttributes`
- v1: `api.NewResourceAttributesApi`
- v2: `permit.ResourceAttributesService`

Call the methods of the attributes of a resource on the `ResourceAttributes` field of the client,
`client.ResourceAttributes`, in place of `client.Api.ResourceAttributes`; `permit.New` builds it,
so nothing takes the place of `api.NewResourceAttributesApi`. Each method takes a
`context.Context` first and the key or the ID of the resource next, and acts on the environment
of the client's scope, as v1's methods acted on the environment of the client's context:
`permit.WithScope`, or else the scope of the API key, which the client looks up once, as
[M-scope-2](#M-scope-2) says. A scope without an environment, such as that of a project-level API
key without `permit.WithScope`, is an error that matches `permit.ErrInvalidConfig`, with no
request for the call.

v1's `List`, `Get`, `Create`, `Update` and `Delete` returned the error of the generated client of
`pkg/openapi` as it was, not an `errors.PermitError`. Every v2 method returns a
`*permit.Error`, or an error that wraps one, as [M-errors-1](#M-errors-1) says, so
`errors.Is(err, permit.ErrNotFound)` and the other sentinels work for each of them.

The attribute models keep their names and change their fields: `models.ResourceAttributeRead` has
`ID`, `ResourceID`, `OrganizationID`, `ProjectID` and `EnvironmentID` in place of `Id`,
`ResourceId`, `OrganizationId`, `ProjectId` and `EnvironmentId`; its description is a plain
string, empty when the reply has none, in place of a pointer; `CreatedAt` and `UpdatedAt` are
`models.Time`, which embeds `time.Time`; and it has `BuiltIn`, the `built_in` of the reply, which
v1 dropped. `Type` is a `models.AttributeType`, an open enum with a constant for each type, such
as `models.AttributeTypeString` in place of v1's `models.STRING`, and `models.AttributeTypeObject`
and `models.AttributeTypeObjectArray`, which v1 did not have. Build
`models.ResourceAttributeCreate` and `models.ResourceAttributeUpdate` as struct literals, in place
of their constructors and setters.

<a id="M-resource-attributes-2"></a>
### M-resource-attributes-2: GetById and GetByKey become Get, which reads every attribute type

- v1: `api.ResourceAttributes.Get`
- v1: `api.ResourceAttributes.GetById`
- v1: `api.ResourceAttributes.GetByKey`
- v2: `permit.ResourceAttributesService.Get`

`ResourceAttributesService.Get(ctx, resourceKey, attributeKey)` takes the key or the ID of the
resource and of the attribute, as all three v1 methods sent the same request: pass `id.String()`
for a `uuid.UUID`. A key is sent escaped, as one segment of the path, and an empty key, `.` or `..`,
or a key that holds a `/` or a `%` ([M-wire-6](#M-wire-6)), is an error that matches
`permit.ErrInvalidConfig`, with no request for the attribute. An attribute that the resource does
not have is a `*permit.Error` that matches `permit.ErrNotFound`.

v1's three methods failed for an attribute of the type `object` or `object_array`, with the error
`object is not a valid AttributeType`, as v1's `models.AttributeType` rejected every type that it
did not list. v2 reads an attribute of every type: `models.AttributeType` keeps a type that this
version of the SDK does not know, such as one that the API adds later, as it is, and its `Known`
method reports false for it.

<a id="M-resource-attributes-3"></a>
### M-resource-attributes-3: ResourceAttributes.List returns a page of every attribute type, and All reads every page

- v1: `api.ResourceAttributes.List`
- v2: `permit.ResourceAttributesService.List`

`ResourceAttributesService.List(ctx, resourceKey, opts)` takes a `*permit.ListOptions`, nil for
the first page with the API's default of 30 attributes, in place of the page and the number of
attributes as two ints, and returns a `*permit.Page[models.ResourceAttributeRead]`, as
[M-lists-1](#M-lists-1) says. v1 failed for more than 100 attributes on a page before any
request; v2 sends the number as given, and the API answers above 100 with an error.
`ResourceAttributesService.All(ctx, resourceKey, opts)` returns an
`iter.Seq2[models.ResourceAttributeRead, error]` that reads every page, 100 attributes at a time.

v1's `List` failed for the whole page when one attribute of the resource had the type `object` or
`object_array`, as [M-resource-attributes-2](#M-resource-attributes-2) says of `Get`. v2 reads
every attribute of the page, of any type, also one that the API adds later.

<a id="M-resource-attributes-4"></a>
### M-resource-attributes-4: ResourceAttributes.Create takes models.ResourceAttributeCreate as a struct literal

- v1: `api.ResourceAttributes.Create`
- v2: `permit.ResourceAttributesService.Create`

`ResourceAttributesService.Create(ctx, resourceKey, attribute)` sends the
`models.ResourceAttributeCreate` as [M-resource-attributes-1](#M-resource-attributes-1) says: its
key and its type always, and its description when it is not empty, in place of
`models.NewResourceAttributeCreate(key, type)` and `SetDescription`. A key that another attribute
of the resource has is a `*permit.Error` that matches `permit.ErrConflict`. Create is sent again
only after a 429, as [M-wire-5](#M-wire-5) says, as the API may have created the attribute when
a request got no complete reply.

v1's `Create` returned an error for an attribute of the type `object` or `object_array`, such as
`object is not a valid AttributeType`, although the API had created the attribute: v1 could not
read the reply. v2 reads the reply, and returns the attribute of any type.

<a id="M-resource-attributes-5"></a>
### M-resource-attributes-5: ResourceAttributes.Update takes models.ResourceAttributeUpdate, which can send null

- v1: `api.ResourceAttributes.Update`
- v2: `permit.ResourceAttributesService.Update`

Build the change as a struct literal of `models.ResourceAttributeUpdate`, in place of
`models.NewResourceAttributeUpdate` and its setters. The request holds only the fields that are
set: `Type` when it is not empty, and `Description`, a `models.Optional[string]`, when it is set:
`models.Null` sends null, which clears the description and which v1 could not send, and
`models.Some` sends the value. An update is sent again after a 500, 502, 503 or 504 reply or a
failed connection, as sending it twice sets the same fields.

v1's `Update` returned an error for an attribute of the type `object` or `object_array`, such as
`object is not a valid AttributeType`, although the API had changed the attribute: v1 could not
read the reply. v2 reads the reply, and returns the attribute of any type.

<a id="M-resource-attributes-6"></a>
### M-resource-attributes-6: ResourceAttributes.Delete of an attribute that is gone returns nil

- v1: `api.ResourceAttributes.Delete`
- v2: `permit.ResourceAttributesService.Delete`

`ResourceAttributesService.Delete(ctx, resourceKey, attributeKey)` returns nil when the API
answers 404, as the attribute is gone already, such as when a retry follows a delete that
succeeded; v1 returned the error of the generated client. A mistyped key of the attribute or of
the resource returns nil too, so check the keys before a delete that must remove something. Any
other error status is a `*permit.Error` with the status and the body.

<a id="M-resource-relations-1"></a>
### M-resource-relations-1: ResourceRelations becomes Client.ResourceRelations, which acts on the environment of the scope

- v1: `api.ResourceRelations`
- v1: `api.NewResourceRelationsApi`
- v2: `permit.ResourceRelationsService`

Call the methods of the relations of a resource on the `ResourceRelations` field of the client,
`client.ResourceRelations`, in place of `client.Api.ResourceRelations`; `permit.New` builds it,
so nothing takes the place of `api.NewResourceRelationsApi`. Each method takes a
`context.Context` first, then the key or the ID of the resource that has the relation, the
object, and acts on the environment of the client's scope, as v1's methods acted on the
environment of the client's context: `permit.WithScope`, or else the scope of the API key, which
the client looks up once, as [M-scope-2](#M-scope-2) says. A scope without an environment, such
as that of a project-level API key without `permit.WithScope`, is an error that matches
`permit.ErrInvalidConfig`, with no request for the call.

v1's methods returned an `errors.PermitError` for an error status of the API, and the error of
the generated client of `pkg/openapi` as it was for a request without a reply. Every v2 method
returns a `*permit.Error`, or an error that wraps one, as [M-errors-1](#M-errors-1) says, so
`errors.Is(err, permit.ErrNotFound)` and the other sentinels work for each of them.

The relation models keep their names and change their fields: `models.RelationRead` has `ID`,
`OrganizationID`, `ProjectID`, `EnvironmentID`, `ObjectResourceID` and `SubjectResourceID` in
place of `Id`, `OrganizationId`, `ProjectId`, `EnvironmentId`, `ObjectResourceId` and
`SubjectResourceId`; its description is a plain string, empty when the reply has none, in place
of a pointer; and `CreatedAt` and `UpdatedAt` are `models.Time`, which embeds `time.Time`. Build
`models.RelationCreate` as a struct literal, in place of `models.NewRelationCreate` and its
setters.

<a id="M-resource-relations-2"></a>
### M-resource-relations-2: ResourceRelations.List takes the resource first, and returns a page with its counts

- v1: `api.ResourceRelations.List`
- v2: `permit.ResourceRelationsService.List`

v1's `List(ctx, page, perPage, resourceId)` took the page and the number of relations before the
resource, and returned a `*[]models.RelationRead`, the items alone, without the `total_count` and
the `page_count` of the API's reply. `ResourceRelationsService.List(ctx, resourceKey, opts)`
takes the resource first and a `*permit.ListOptions` next, nil for the first page with the API's
default of 30 relations, and returns a `*permit.Page[models.RelationRead]` with the counts of the
reply in `TotalCount` and `PageCount`, as [M-lists-1](#M-lists-1) says. v2 reads 0 as the first
page or the API's default number, returns an error that matches `permit.ErrInvalidConfig` for a
number below 0, with no request for the list, and sends any number above 0 as given; the API
answers above 100 with an error. `ResourceRelationsService.All(ctx, resourceKey, opts)` returns
an `iter.Seq2[models.RelationRead, error]` that reads every page, 100 relations at a time, until
a page has no relations or, when it started at the first page, the `total_count` of a reply is
reached:

```go
for relation, err := range client.ResourceRelations.All(ctx, "document", nil) {
	if err != nil {
		return err
	}
	fmt.Println(relation.Key, relation.SubjectResource)
}
```

<a id="M-resource-relations-3"></a>
### M-resource-relations-3: ResourceRelations.Get reads a relation by its key or its ID

- v1: `api.ResourceRelations.Get`
- v2: `permit.ResourceRelationsService.Get`

`ResourceRelationsService.Get(ctx, resourceKey, relationKey)` takes the key or the ID of the
resource and of the relation, as v1's `Get` did: pass `id.String()` for a `uuid.UUID`. A key is sent
escaped, as one segment of the path, and an empty key, `.` or `..`, or a key that holds a `/` or a
`%` ([M-wire-6](#M-wire-6)), is an error that matches `permit.ErrInvalidConfig`, with no request for
the relation. A relation that the resource does not have is a `*permit.Error` that matches
`permit.ErrNotFound`.

<a id="M-resource-relations-4"></a>
### M-resource-relations-4: ResourceRelations.Create takes models.RelationCreate as a struct literal

- v1: `api.ResourceRelations.Create`
- v2: `permit.ResourceRelationsService.Create`

`ResourceRelationsService.Create(ctx, resourceKey, relation)` sends the `models.RelationCreate`
as [M-resource-relations-1](#M-resource-relations-1) says: its key, its name and its
`SubjectResource`, the key or the ID of the related resource, always, and its description, a
plain string in place of a `*string`, when it is not empty. A key that another relation of the
resource has is a `*permit.Error` that matches `permit.ErrConflict`. Create is sent again only
after a 429, as [M-wire-5](#M-wire-5) says, as the API may have created the relation when a
request got no complete reply.

<a id="M-resource-relations-5"></a>
### M-resource-relations-5: ResourceRelations.Delete of a relation that is gone returns nil

- v1: `api.ResourceRelations.Delete`
- v2: `permit.ResourceRelationsService.Delete`

`ResourceRelationsService.Delete(ctx, resourceKey, relationKey)` returns nil when the API answers
404, as the relation is gone already, such as when a retry follows a delete that succeeded; v1
returned an error with the code `NotFound`. A mistyped key of the relation or of the resource
returns nil too, so check the keys before a delete that must remove something. Any other error
status is a `*permit.Error` with the status and the body.

<a id="M-roles-1"></a>
### M-roles-1: Roles becomes Client.Roles, which acts on the environment of the scope

- v1: `api.Roles`
- v1: `api.NewRolesApi`
- v2: `permit.RolesService`

Call the methods of the roles on the `Roles` field of the client, `client.Roles`, in place of
`client.Api.Roles`; `permit.New` builds it, so nothing takes the place of `api.NewRolesApi`. Each
method takes a `context.Context` first, and acts on the environment of the client's scope, as
v1's methods acted on the environment of the client's context: `permit.WithScope`, or else the
scope of the API key, which the client looks up once, as [M-scope-2](#M-scope-2) says. A scope
without an environment, such as that of a project-level API key without `permit.WithScope`, is an
error that matches `permit.ErrInvalidConfig`, with no request for the call. Every method returns a
`*permit.Error`, or an error that wraps one, as [M-errors-1](#M-errors-1) says. v1's
`BulkAssignRole` and `BulkUnAssignRole` assign and remove the roles of users; they move with the
role assignments, as [M-role-assignments-9](#M-role-assignments-9) and
[M-role-assignments-10](#M-role-assignments-10) say.

The role models keep their names and change their fields: `models.RoleRead` has `ID`,
`OrganizationID`, `ProjectID` and `EnvironmentID` in place of `Id`, `OrganizationId`, `ProjectId`
and `EnvironmentId`; its description is a plain string, empty when the reply has none, in place
of a pointer; `CreatedAt` and `UpdatedAt` are `models.Time`, which embeds `time.Time`; and it has
`GrantedTo` and the v1compat fields of the reply, which v1 dropped. `Attributes` is a
`models.Attributes`, a map of any JSON value whose numbers are `json.Number`, as
[M-models-1](#M-models-1) says, in place of a `map[string]string`: v1 failed to read a reply
with a role whose attribute was a number, a boolean or an object, also after the API had created
or changed the role. Build `models.RoleCreate` and `models.RoleUpdate` as struct literals, in
place of their constructors and setters.

<a id="M-roles-2"></a>
### M-roles-2: RoleRead of package api becomes models.RoleRead

- v1: `api.RoleRead`
- v2: `models.RoleRead`

v1's `api.RoleRead` embedded `models.RoleRead`, and no method returned it. Use `models.RoleRead`,
which every method of `permit.RolesService` that returns a role returns, as
[M-roles-1](#M-roles-1) says.

<a id="M-roles-3"></a>
### M-roles-3: GetById and GetByKey become Get

- v1: `api.Roles.Get`
- v1: `api.Roles.GetById`
- v1: `api.Roles.GetByKey`
- v2: `permit.RolesService.Get`

`RolesService.Get(ctx, roleKey)` takes the key or the ID of the role, as all three v1 methods
sent the same request: pass `id.String()` for a `uuid.UUID`. A key is sent escaped, as one segment
of the path, and an empty key, `.` or `..`, or a key that holds a `/` or a `%`
([M-wire-6](#M-wire-6)), is an error that matches `permit.ErrInvalidConfig`, with no request for the
role. A role that the environment does not have is a `*permit.Error` that matches
`permit.ErrNotFound`.

<a id="M-roles-4"></a>
### M-roles-4: List and ListByAttributes become List with RolesListOptions

- v1: `api.Roles.List`
- v1: `api.Roles.ListByAttributes`
- v2: `permit.RolesService.List`

`RolesService.List(ctx, opts)` takes a `*permit.RolesListOptions`, nil for the first page of
every role with the API's default of 30 roles, in place of the page and the number of roles as
two ints, and returns a `*permit.Page[models.RoleRead]`, as [M-lists-1](#M-lists-1) says. v1
failed for more than 100 roles on a page before any request; v2 sends the number as given, and
the API answers above 100 with an error. `RolesService.All(ctx, opts)` returns an
`iter.Seq2[models.RoleRead, error]` that reads every page, 100 roles at a time.

The `Attributes` of the options take the place of `ListByAttributes`: each
`permit.AttributeFilter`, which `permit.AttributeEquals(name, value)` builds, keeps the roles
whose attribute `name` equals the value, and is sent as the query parameter `attr_<name>`, as v1
sent each entry of its map, with the rules of [M-tenants-3](#M-tenants-3), such as
`client.Roles.List(ctx, &permit.RolesListOptions{Attributes: []permit.AttributeFilter{permit.AttributeEquals("tier", "gold")}})`
in place of
`client.Api.Roles.ListByAttributes(ctx, 1, 30, map[string]interface{}{"tier": "gold"})`.

<a id="M-roles-5"></a>
### M-roles-5: Roles.Create takes models.RoleCreate as a struct literal

- v1: `api.Roles.Create`
- v2: `permit.RolesService.Create`

`RolesService.Create(ctx, role)` sends the `models.RoleCreate`: its key and its name always, and
its other fields when they are set, an empty slice of permissions or of the roles that it
extends as `[]` and an empty map of attributes as `{}`. Its attributes take values of any JSON
type, as [M-roles-1](#M-roles-1) says, and `GrantedTo`, which v1 did not have, says how users get
the role through their roles on related resources. A key that another role of the environment has
is a `*permit.Error` that matches `permit.ErrConflict`. Create is sent again only after a 429, as
[M-wire-5](#M-wire-5) says, as the API may have created the role when a request got no complete
reply.

<a id="M-roles-6"></a>
### M-roles-6: Roles.Update takes models.RoleUpdate, which can send null

- v1: `api.Roles.Update`
- v2: `permit.RolesService.Update`

Build the change as a struct literal of `models.RoleUpdate`, in place of `models.NewRoleUpdate`
and its setters. The request holds only the fields that are set. `Permissions` and `Extends` are
plain slices, each sent as a whole in place of the role's list: nil leaves the list out, and the
role keeps it; an empty slice that is not nil sends `[]`, which clears it; and a list replaces
it. `Description` is a `models.Optional[string]`, `Attributes` a
`models.Optional[models.Attributes]` and `GrantedTo` a
`models.Optional[models.DerivedRoleBlockEdit]`: unset leaves the field out, `models.Null` sends
null, which clears it, and `models.Some` sends the value. v1 could not send null for the
description or the attributes, and had no `GrantedTo`. An update is sent again after a 500, 502,
503 or 504 reply or a failed connection, as sending it twice sets the same fields.

<a id="M-roles-7"></a>
### M-roles-7: Roles.Delete of a role that is gone returns nil

- v1: `api.Roles.Delete`
- v2: `permit.RolesService.Delete`

`RolesService.Delete(ctx, roleKey)` returns nil when the API answers 404, as the role is gone
already, such as when a retry follows a delete that succeeded; v1 returned an error. A mistyped
key returns nil too, so check the key before a delete that must remove something. Any other error
status is a `*permit.Error` with the status and the body.

<a id="M-roles-8"></a>
### M-roles-8: AssignPermissions returns the role

- v1: `api.Roles.AssignPermissions`
- v2: `permit.RolesService.AssignPermissions`

`RolesService.AssignPermissions(ctx, roleKey, permissions)` takes the same arguments as v1's, and
returns the role as the API stores it after the grant, a `*models.RoleRead`, with the error, in
place of the error alone. A nil slice sends `[]`, as an empty one does. A 404 is a
`*permit.Error` that matches `permit.ErrNotFound`, such as when the environment has no such role or
no such permission. It is sent again after a 500, 502, 503 or 504 reply or a failed connection, as
the API skips a permission that the role has already.

<a id="M-roles-9"></a>
### M-roles-9: RemovePermissions returns the role

- v1: `api.Roles.RemovePermissions`
- v2: `permit.RolesService.RemovePermissions`

`RolesService.RemovePermissions(ctx, roleKey, permissions)` takes the same arguments as v1's, and
returns the role as the API stores it after the removal, a `*models.RoleRead`, with the error, in
place of the error alone. A nil slice sends `[]`, as an empty one does. A 404 is a
`*permit.Error` that matches `permit.ErrNotFound`, such as when the environment has no such role,
and not a removal that happened already, as the body names what to remove. It is sent again after
a 500, 502, 503 or 504 reply or a failed connection, as the API skips a permission that the role
does not have.

<a id="M-roles-10"></a>
### M-roles-10: AddParentRole and RemoveParentRole become Update with Extends

- v1: `api.Roles.AddParentRole`
- v1: `api.Roles.RemoveParentRole`
- v1: `openapi.RolesApiService.AddParentRole`
- v1: `openapi.RolesApiService.RemoveParentRole`
- v2: replaced by `permit.RolesService.Update`
- Bug fix: could never work before

v1's parent methods sent `PUT` and `DELETE` to `/v2/schema/{proj_id}/{env_id}/roles/{role_id}/parents/{parent_role_id}`,
a route that the API does not serve, so each call failed with an error and changed no role. A
role's parents are the roles that it extends: read the role with `RolesService.Get`, and send its
`Extends` with the parent added or removed in `models.RoleUpdate.Extends` with
`RolesService.Update`, as the update replaces the whole list:

```go
role, err := client.Roles.Get(ctx, "editor")
if err != nil {
	return err
}
extends := append(slices.Clone(role.Extends), "viewer")
_, err = client.Roles.Update(ctx, "editor", models.RoleUpdate{Extends: extends})
```

<a id="M-resource-roles-1"></a>
### M-resource-roles-1: ResourceRoles becomes Client.ResourceRoles, which acts on the environment of the scope

- v1: `api.ResourceRoles`
- v1: `api.NewResourceRolesApi`
- v2: `permit.ResourceRolesService`

Call the methods of the roles of a resource on the `ResourceRoles` field of the client,
`client.ResourceRoles`, in place of `client.Api.ResourceRoles`; `permit.New` builds it, so
nothing takes the place of `api.NewResourceRolesApi`. Each method takes a `context.Context`
first, then the key or the ID of the resource, then that of the role when it acts on one, and
acts on the environment of the client's scope, as v1's methods acted on the environment of the
client's context: `permit.WithScope`, or else the scope of the API key, which the client looks up
once, as [M-scope-2](#M-scope-2) says. A scope without an environment, such as that of a
project-level API key without `permit.WithScope`, is an error that matches
`permit.ErrInvalidConfig`, with no request for the call. Every method returns a `*permit.Error`,
or an error that wraps one, as [M-errors-1](#M-errors-1) says.

The models keep their names and change their fields: `models.ResourceRoleRead` has `ID`,
`OrganizationID`, `ProjectID`, `EnvironmentID` and `ResourceID` in place of `Id`,
`OrganizationId`, `ProjectId`, `EnvironmentId` and `ResourceId`; its description is a plain
string, empty when the reply has none, in place of a pointer; `CreatedAt` and `UpdatedAt` are
`models.Time`, which embeds `time.Time`; and it has `Attributes`, a `models.Attributes` of any
JSON value whose numbers are `json.Number`, as [M-models-1](#M-models-1) says, and `Resource`,
the key of the resource, which v1's model dropped. Build `models.ResourceRoleCreate` and
`models.ResourceRoleUpdate` as struct literals, in place of their constructors and setters; each
has `Attributes` and `GrantedTo`, which v1's did not have.

<a id="M-resource-roles-2"></a>
### M-resource-roles-2: ResourceRoles.List takes the resource first, and returns a page

- v1: `api.ResourceRoles.List`
- v2: `permit.ResourceRolesService.List`

v1's `List(ctx, page, perPage, resourceId)` took the page and the number of roles before the
resource, and returned a `*[]models.ResourceRoleRead`. `ResourceRolesService.List(ctx,
resourceKey, opts)` takes the resource first and a `*permit.ListOptions` next, nil for the first
page with the API's default of 30 roles, and returns a `*permit.Page[models.ResourceRoleRead]`,
as [M-lists-1](#M-lists-1) says. v1 failed for more than 100 roles on a page before any request;
v2 sends the number as given, and the API answers above 100 with an error.
`ResourceRolesService.All(ctx, resourceKey, opts)` returns an
`iter.Seq2[models.ResourceRoleRead, error]` that reads every page, 100 roles at a time.

<a id="M-resource-roles-3"></a>
### M-resource-roles-3: ResourceRoles.Get reads a role by its key or its ID

- v1: `api.ResourceRoles.Get`
- v2: `permit.ResourceRolesService.Get`

`ResourceRolesService.Get(ctx, resourceKey, roleKey)` takes the key or the ID of the resource and
of the role, as v1's `Get` did: pass `id.String()` for a `uuid.UUID`. A key is sent escaped, as one
segment of the path, and an empty key, `.` or `..`, or a key that holds a `/` or a `%`
([M-wire-6](#M-wire-6)), is an error that matches `permit.ErrInvalidConfig`, with no request for the
role. A role that the resource does not have is a `*permit.Error` that matches `permit.ErrNotFound`.

<a id="M-resource-roles-4"></a>
### M-resource-roles-4: ResourceRoles.Create takes models.ResourceRoleCreate as a struct literal

- v1: `api.ResourceRoles.Create`
- v2: `permit.ResourceRolesService.Create`

`ResourceRolesService.Create(ctx, resourceKey, role)` sends the `models.ResourceRoleCreate`: its
key and its name always, and its other fields when they are set, an empty slice of permissions or
of the roles that it extends as `[]` and an empty map of attributes as `{}`. A key that another
role of the resource has is a `*permit.Error` that matches `permit.ErrConflict`. Create is sent
again only after a 429, as [M-wire-5](#M-wire-5) says, as the API may have created the role when
a request got no complete reply.

<a id="M-resource-roles-5"></a>
### M-resource-roles-5: ResourceRoles.Update takes models.ResourceRoleUpdate, which can send null

- v1: `api.ResourceRoles.Update`
- v2: `permit.ResourceRolesService.Update`

The request holds only the fields of the `models.ResourceRoleUpdate` that are set. `Permissions`
and `Extends` are plain slices, each sent as a whole in place of the role's list: nil leaves the
list out of the request, and the role keeps it; an empty slice that is not nil sends `[]`, which
clears it; and a list replaces it. `Description` is a `models.Optional[string]`, `Attributes` a
`models.Optional[models.Attributes]` and `GrantedTo` a
`models.Optional[models.DerivedRoleBlockEdit]`: unset leaves the field out, `models.Null` sends
null, which clears it, and `models.Some` sends the value. An update is sent again after a 500,
502, 503 or 504 reply or a failed connection, as sending it twice sets the same fields.

<a id="M-resource-roles-6"></a>
### M-resource-roles-6: ResourceRoles.Delete of a role that is gone returns nil

- v1: `api.ResourceRoles.Delete`
- v2: `permit.ResourceRolesService.Delete`

`ResourceRolesService.Delete(ctx, resourceKey, roleKey)` returns nil when the API answers 404, as
the role is gone already, such as when a retry follows a delete that succeeded; v1 returned an
error. A mistyped key of the role or of the resource returns nil too, so check the keys before a
delete that must remove something. Any other error status is a `*permit.Error` with the status
and the body.

<a id="M-resource-roles-7"></a>
### M-resource-roles-7: ResourceRoles.AssignPermissions takes the permissions as a slice

- v1: `api.ResourceRoles.AssignPermissions`
- v2: `permit.ResourceRolesService.AssignPermissions`

`ResourceRolesService.AssignPermissions(ctx, resourceKey, roleKey, permissions)` takes the
permissions as a `[]string`, in place of a `models.AddRolePermissions`, and returns the role as
the API stores it after the grant. Each permission is the bare key of an action of the resource,
such as `read`: the API adds the resource, so `document:read` is a 404. A nil slice sends `[]`, as
an empty one does. A 404 is a `*permit.Error` that matches `permit.ErrNotFound`. It is sent again
after a 500, 502, 503 or 504 reply or a failed connection, as the API skips a permission that the
role has already.

<a id="M-resource-roles-8"></a>
### M-resource-roles-8: ResourceRoles.RemovePermissions takes the permissions as a slice

- v1: `api.ResourceRoles.RemovePermissions`
- v2: `permit.ResourceRolesService.RemovePermissions`

`ResourceRolesService.RemovePermissions(ctx, resourceKey, roleKey, permissions)` takes the
permissions as a `[]string`, in place of a `models.RemoveRolePermissions`, and returns the role as
the API stores it after the removal. Each permission is the bare key of an action of the
resource, such as `read`: the API adds the resource, so `document:read` removes nothing, with a
reply of 200. A nil slice sends `[]`, as an empty one does. A 404 is a `*permit.Error` that
matches `permit.ErrNotFound`, and not a removal that happened already, as the body names what to
remove. It is sent again after a 500, 502, 503 or 504 reply or a failed connection, as the API
skips a permission that the role does not have.

<a id="M-resource-roles-9"></a>
### M-resource-roles-9: AddParent and RemoveParent become Update with Extends

- v1: `api.ResourceRoles.AddParent`
- v1: `api.ResourceRoles.RemoveParent`
- v1: `openapi.ResourceRolesApiService.AddParentResourceRole`
- v1: `openapi.ResourceRolesApiService.RemoveParentResourceRole`
- v2: replaced by `permit.ResourceRolesService.Update`
- Bug fix: could never work before

v1's parent methods sent `PUT` and `DELETE` to
`/v2/schema/{proj_id}/{env_id}/resources/{resource_id}/roles/{role_id}/parents/{parent_role_id}`,
a route that the API does not serve, so each call failed with an error and changed no role. A
role's parents are the roles of its resource that it extends: read the role with
`ResourceRolesService.Get`, and send its `Extends` with the parent added or removed in
`models.ResourceRoleUpdate.Extends` with `ResourceRolesService.Update`, as the update replaces the
whole list:

```go
role, err := client.ResourceRoles.Get(ctx, "document", "editor")
if err != nil {
	return err
}
extends := append(slices.Clone(role.Extends), "viewer")
_, err = client.ResourceRoles.Update(ctx, "document", "editor",
	models.ResourceRoleUpdate{Extends: extends})
```

<a id="M-resource-roles-10"></a>
### M-resource-roles-10: ResourceRoles.GetAncestors becomes Ancestors, which returns a slice

- v1: `api.ResourceRoles.GetAncestors`
- v2: `permit.ResourceRolesService.Ancestors`

`ResourceRolesService.Ancestors(ctx, resourceKey, roleKey)` takes the key or the ID of the
resource and of the role, as v1's `GetAncestors` did, and returns the roles that the API lists as
the ancestors of the role as a `[]models.ResourceRoleRead`, in place of a pointer to a slice. It
reads a reply that holds the roles as a JSON array or as a paginated object, as v1.3.0 does, and
returns an empty slice, not nil, for a reply whose roles are empty, null or left out.
`models.ResourceRoleList` holds `Roles` as a `[]models.ResourceRoleRead`, in place of v1's
`models.Roles`, which held either the array or the page. A reply in 200-299 with an empty body is
an error, where v1.3.0 returned an empty list. A 404 is a `*permit.Error` that matches
`permit.ErrNotFound`. It is sent again after a 500, 502, 503 or 504 reply or a failed connection,
as it changes nothing.

<a id="M-resource-roles-11"></a>
### M-resource-roles-11: ResourceRoles.GetDescendants becomes Descendants, which returns a slice

- v1: `api.ResourceRoles.GetDescendants`
- v2: `permit.ResourceRolesService.Descendants`

`ResourceRolesService.Descendants(ctx, resourceKey, roleKey)` takes the key or the ID of the
resource and of the role, as v1's `GetDescendants` did, and returns the roles that the API lists
as the descendants of the role as a `[]models.ResourceRoleRead`, in place of a pointer to a
slice. It reads a reply that holds the roles as a JSON array or as a paginated object, as v1.3.0
does, and returns an empty slice, not nil, for a reply whose roles are empty, null or left out. A
reply in 200-299 with an empty body is an error, where v1.3.0 returned an empty list. A 404 is a
`*permit.Error` that matches `permit.ErrNotFound`. It is sent again after a 500, 502, 503 or 504
reply or a failed connection, as it changes nothing.

<a id="M-resource-roles-12"></a>
### M-resource-roles-12: models.Roles becomes the Roles of models.ResourceRoleList

- v1: `models.Roles`
- v1: `models.PaginatedResultResourceRoleRead`
- v2: `models.ResourceRoleList`

v1's `models.Roles` held the roles of a resource either as a `[]models.ResourceRoleRead` or as a
`models.PaginatedResultResourceRoleRead`, the two forms of a reply that lists the ancestors or the
descendants of a role. v2's `models.ResourceRoleList` holds them in `Roles`, a
`[]models.ResourceRoleRead`, read from either form, and `ResourceRolesService.Ancestors` and
`ResourceRolesService.Descendants` return that slice, as
[M-resource-roles-10](#M-resource-roles-10) says. The `Roles` of the scope of an environment
copy, a `*models.Roles` in v1, is a `models.EnvironmentCopyScopeFilters` in v2, as
[M-environments-10](#M-environments-10) says.

<a id="M-implicit-grants-1"></a>
### M-implicit-grants-1: ImplicitGrants becomes Client.ImplicitGrants, which acts on the environment of the scope

- v1: `api.ImplicitGrants`
- v1: `api.NewImplicitGrantsApi`
- v2: `permit.ImplicitGrantsService`

Call the methods of the implicit grants of a role of a resource, its role derivations, on the
`ImplicitGrants` field of the client, `client.ImplicitGrants`, in place of
`client.Api.ImplicitGrants`; `permit.New` builds it, so nothing takes the place of
`api.NewImplicitGrantsApi`. Each method takes a `context.Context` first, then the key or the ID of
the resource, then that of the role that the grant gives, in the order in which the route names
them, and acts on the environment of the client's scope, as v1's methods acted on the
environment of the client's context: `permit.WithScope`, or else the scope of the API key, which
the client looks up once, as [M-scope-2](#M-scope-2) says. A scope without an environment, such
as that of a project-level API key without `permit.WithScope`, is an error that matches
`permit.ErrInvalidConfig`, with no request for the call. A key is sent escaped, as one segment of
the path, and an empty key, `.` or `..`, or a key that holds a `/` or a `%` ([M-wire-6](#M-wire-6)),
is an error that matches `permit.ErrInvalidConfig`, with no request. Every method returns a
`*permit.Error`, or an error that wraps one, as [M-errors-1](#M-errors-1) says.

`models.DerivedRoleRuleCreate`, `models.DerivedRoleRuleDelete` and `models.DerivedRoleRuleRead`
keep their names: build the first two as struct literals, in place of their constructors and
setters. `models.DerivedRoleRuleRead` has `RoleID`, `ResourceID` and `RelationID` in place of
`RoleId`, `ResourceId` and `RelationId`. `models.DerivationSettings` takes the place of
`models.PermitBackendSchemasSchemaDerivedRoleRuleDerivationSettings`, in the `When` of each rule
too, and its `NoDirectRolesOnObject` is a `bool` in place of a `*bool`. v1's constructors of the
rules set `When` to settings whose `no_direct_roles_on_object` is false; v2's zero `When` is nil,
which leaves `when` out of the request, and the API's documentation gives the same default.

<a id="M-implicit-grants-2"></a>
### M-implicit-grants-2: ImplicitGrants.Create takes the rule as a struct literal

- v1: `api.ImplicitGrants.Create`
- v2: `permit.ImplicitGrantsService.Create`

`ImplicitGrantsService.Create(ctx, resourceKey, roleKey, rule)` takes the resource and the role
in the order of v1's `Create(ctx, resourceId, roleId, ...)`, and a `models.DerivedRoleRuleCreate`
by value, and returns the rule as a `*models.DerivedRoleRuleRead`. Create is sent again only
after a 429, as [M-wire-5](#M-wire-5) says, as the API may have created the grant when a request
got no complete reply.

<a id="M-implicit-grants-3"></a>
### M-implicit-grants-3: ImplicitGrants.Delete takes the resource first, as Create does

- v1: `api.ImplicitGrants.Delete`
- v2: `permit.ImplicitGrantsService.Delete`

v1's `Delete(ctx, roleId, resourceId, rule)` named its parameters the other way round from its
route: it sent its first argument as the resource of the route and its second as the role. A
call that passed the resource first, as `Create` takes it, worked; a call that passed the role
first, as the names said, sent the keys swapped and got a 404.
`ImplicitGrantsService.Delete(ctx, resourceKey, roleKey, rule)` takes the resource first, as its
route and `Create` do: keep the arguments of a call that passed the resource first, and swap
those of a call that passed the role first. It takes a `models.DerivedRoleRuleDelete` by value.
A 404 is a `*permit.Error` that matches `permit.ErrNotFound`, and not a delete that happened
already, as the body names the rule to delete. It is sent again after a 500, 502, 503 or 504
reply or a failed connection, as deleting a rule twice leaves it deleted.

<a id="M-implicit-grants-4"></a>
### M-implicit-grants-4: ImplicitGrants.UpdateConditions takes models.DerivationSettings

- v1: `api.ImplicitGrants.UpdateConditions`
- v2: `permit.ImplicitGrantsService.UpdateConditions`

`ImplicitGrantsService.UpdateConditions(ctx, resourceKey, roleKey, settings)` takes the resource
and the role in the order of v1's `UpdateConditions`, and a `models.DerivationSettings` by value
in place of a `models.PermitBackendSchemasSchemaDerivedRoleRuleDerivationSettings`, and returns
the conditions as a `*models.DerivationSettings`. It always sends `no_direct_roles_on_object`:
`{"no_direct_roles_on_object":true}` for a `NoDirectRolesOnObject` that is true, and
`{"no_direct_roles_on_object":false}` for false, as v1's constructor of the settings did, since
the PUT replaces the conditions. It is sent again after a 500, 502, 503 or 504 reply or a failed
connection, as sending the same conditions twice sets the same conditions.

<a id="M-implicit-grants-5"></a>
### M-implicit-grants-5: The derivation settings become models.DerivationSettings

- v1: `models.PermitBackendSchemasSchemaDerivedRoleRuleDerivationSettings`
- v2: `models.DerivationSettings`

`models.DerivationSettings` takes the place of
`models.PermitBackendSchemasSchemaDerivedRoleRuleDerivationSettings`, the conditions of the
implicit grants of a role, in the `When` of each rule and in
`ImplicitGrantsService.UpdateConditions`. Its `NoDirectRolesOnObject` is a `bool` in place of a
`*bool`, as [M-implicit-grants-1](#M-implicit-grants-1) says.

<a id="M-user-attributes-1"></a>
### M-user-attributes-1: ListUserAttributes of the generated client becomes Client.UserAttributes.List

- v1: `openapi.UserAttributesApiService.ListUserAttributes`
- v2: `permit.UserAttributesService.List`

v1 had no method of its own for the attributes of the users, the schema of what a user may hold:
it sent their routes only through the generated `UserAttributesApiService` of `pkg/openapi`. Call
the methods of the attributes of the users on the `UserAttributes` field of the client,
`client.UserAttributes`, in place of that service and its request builders: each method takes a
`context.Context` first, then its parameters, and sends its request without `Execute`. Each acts
on the environment of the client's scope, in place of the project and the environment that each
generated call took: `permit.WithScope`, or else the scope of the API key, which the client looks
up once, as [M-scope-2](#M-scope-2) says. A scope without an environment, such as that of a
project-level API key without `permit.WithScope`, is an error that matches
`permit.ErrInvalidConfig`, with no request for the call.

The `ResourceId` setters of the request builders are not carried over: no v2 method sends
`resource_id`, so each acts on the attributes of the users alone. Call
`permit.ResourceAttributesService` for the attributes of another resource. The methods take and
return the models of the generated calls, `models.ResourceAttributeCreate`,
`models.ResourceAttributeUpdate` and `models.ResourceAttributeRead`, with the fields that
[M-resource-attributes-1](#M-resource-attributes-1) describes. Every method returns a
`*permit.Error`, or an error that wraps one, as [M-errors-1](#M-errors-1) says, in place of the
generated client's error and its `*http.Response`.

`UserAttributesService.List(ctx, opts)` takes a `*permit.ListOptions`, nil for the first page
with the API's default of 30 attributes, in place of the `Page` and `PerPage` setters, and
returns a `*permit.Page[models.ResourceAttributeRead]` in place of a
`[]models.ResourceAttributeRead`, as [M-lists-1](#M-lists-1) says.
`UserAttributesService.All(ctx, opts)` returns an `iter.Seq2[models.ResourceAttributeRead, error]`
that reads every page, 100 attributes at a time. v1's `ListUserAttributes` failed for the whole
page when one attribute had the type `object` or `object_array`, as
[M-resource-attributes-2](#M-resource-attributes-2) says of the attributes of a resource; v2
reads every attribute of the page, of any type, also one that the API adds later.

<a id="M-user-attributes-2"></a>
### M-user-attributes-2: GetUserAttribute becomes UserAttributes.Get, which reads every attribute type

- v1: `openapi.UserAttributesApiService.GetUserAttribute`
- v2: `permit.UserAttributesService.Get`

`UserAttributesService.Get(ctx, attributeKey)` takes the key or the ID of the attribute, in place
of the project, the environment and the attribute of `GetUserAttribute`: pass `id.String()` for a
`uuid.UUID`. A key is sent escaped, as one segment of the path, and an empty key, `.` or `..`, or a
key that holds a `/` or a `%` ([M-wire-6](#M-wire-6)), is an error that matches
`permit.ErrInvalidConfig`, with no request for the attribute. An attribute that the users do not
have is a `*permit.Error` that matches `permit.ErrNotFound`. v2 reads an attribute of every type,
where v1 failed for the type `object` or `object_array`.

<a id="M-user-attributes-3"></a>
### M-user-attributes-3: CreateUserAttribute becomes UserAttributes.Create, which takes the attribute as a value

- v1: `openapi.UserAttributesApiService.CreateUserAttribute`
- v2: `permit.UserAttributesService.Create`

`UserAttributesService.Create(ctx, attribute)` takes the `models.ResourceAttributeCreate` as a
struct literal, in place of the `ResourceAttributeCreate` setter of the request builder, and
sends its key and its type always, and its description when it is not empty. A key that another
attribute of the users has is a `*permit.Error` that matches `permit.ErrConflict`. Create is sent
again only after a 429, as [M-wire-5](#M-wire-5) says, as the API may have created the attribute
when a request got no complete reply. v1's `CreateUserAttribute` returned an error for an
attribute of the type `object` or `object_array` although the API had created it, as it could not
read the reply; v2 reads the reply, and returns the attribute of any type.

<a id="M-user-attributes-4"></a>
### M-user-attributes-4: UpdateUserAttribute becomes UserAttributes.Update, which can send null

- v1: `openapi.UserAttributesApiService.UpdateUserAttribute`
- v2: `permit.UserAttributesService.Update`

`UserAttributesService.Update(ctx, attributeKey, update)` takes the key or the ID of the attribute
and a `models.ResourceAttributeUpdate` as a struct literal, in place of the
`ResourceAttributeUpdate` setter of the request builder. The request holds only the fields that
are set, as [M-resource-attributes-5](#M-resource-attributes-5) says: `models.Null` sends null
for the description, which v1 could not send. An update is sent again after a 500, 502, 503 or
504 reply or a failed connection, as sending it twice sets the same fields. v2 reads the reply
for an attribute of any type, where v1 failed for the type `object` or `object_array`.

<a id="M-user-attributes-5"></a>
### M-user-attributes-5: DeleteUserAttribute of an attribute that is gone returns nil

- v1: `openapi.UserAttributesApiService.DeleteUserAttribute`
- v2: `permit.UserAttributesService.Delete`

`UserAttributesService.Delete(ctx, attributeKey)` sends no query: the `Page` and `PerPage`
setters of v1's request builder, which the API's documentation lists for the route, are not
carried over, as the request names one attribute in its path, and neither is `ResourceId`. It
returns nil when the API answers 404, as the attribute is gone already, such as when a retry
follows a delete that succeeded; v1 returned the error of the generated client. A mistyped key
returns nil too, so check the key before a delete that must remove something. Any other error
status is a `*permit.Error` with the status and the body.

<a id="M-condition-sets-1"></a>
### M-condition-sets-1: ConditionSets becomes Client.ConditionSets, which acts on the environment of the scope

- v1: `api.ConditionSets`
- v1: `api.NewConditionSetsApi`
- v2: `permit.ConditionSetsService`

Call the methods of the condition sets on the `ConditionSets` field of the client,
`client.ConditionSets`, in place of `client.Api.ConditionSets`; `permit.New` builds it, so
nothing takes the place of `api.NewConditionSetsApi`. Each method takes a `context.Context`
first, and acts on the environment of the client's scope, as v1's methods acted on the
environment of the client's context: `permit.WithScope`, or else the scope of the API key, which
the client looks up once, as [M-scope-2](#M-scope-2) says. A scope without an environment, such
as that of a project-level API key without `permit.WithScope`, is an error that matches
`permit.ErrInvalidConfig`, with no request for the call. Every method returns a `*permit.Error`,
or an error that wraps one, as [M-errors-1](#M-errors-1) says. v1's `AssignSetPermissions`,
`UnassignSetPermissions` and `ListSetPermissions` act on the rules that grant the users of a user
set a permission on a resource set; they move to `permit.ConditionSetRulesService`, as
[M-condition-set-rules-1](#M-condition-set-rules-1) says.

The condition set models keep their names and change their fields: `models.ConditionSetRead` has
`ID`, `OrganizationID`, `ProjectID`, `EnvironmentID`, `ResourceID` and `ParentID` in place of
`Id`, `OrganizationId`, `ProjectId`, `EnvironmentId`, `ResourceId` and `ParentId`, each a plain
string, empty when the reply has none, in place of a pointer or of v1's `models.ResourceId` and
`models.ParentId`; its type, autogenerated flag and description are plain values in place of
pointers; and `CreatedAt` and `UpdatedAt` are `models.Time`, which embeds `time.Time`.
`Conditions` is a `models.Attributes`, a map of any JSON value whose numbers are `json.Number`,
as [M-models-1](#M-models-1) says, in place of a `map[string]interface{}` whose numbers were
`float64`. `models.ConditionSetType` is an open enum with the constants
`models.ConditionSetTypeUserSet` and `models.ConditionSetTypeResourceSet`, in place of
`models.USERSET` and `models.RESOURCESET`: v1 failed to read a reply with a set of a type that it
did not know, and v2 reads it, and its `Known` method reports false for it. Build
`models.ConditionSetCreate` and `models.ConditionSetUpdate` as struct literals, in place of their
constructors and setters.

<a id="M-condition-sets-2"></a>
### M-condition-sets-2: GetById and GetByKey become Get

- v1: `api.ConditionSets.Get`
- v1: `api.ConditionSets.GetById`
- v1: `api.ConditionSets.GetByKey`
- v2: `permit.ConditionSetsService.Get`

`ConditionSetsService.Get(ctx, conditionSetKey)` takes the key or the ID of the set, as all three
v1 methods sent the same request: pass `id.String()` for a `uuid.UUID`. A key is sent escaped, as
one segment of the path, and an empty key, `.` or `..`, or a key that holds a `/` or a `%`
([M-wire-6](#M-wire-6)), is an error that matches `permit.ErrInvalidConfig`, with no request for the
set. A set that the environment does not have is a `*permit.Error` that matches
`permit.ErrNotFound`.

<a id="M-condition-sets-3"></a>
### M-condition-sets-3: ConditionSets.List returns a page with filters, and All reads every page

- v1: `api.ConditionSets.List`
- v2: `permit.ConditionSetsService.List`

`ConditionSetsService.List(ctx, opts)` takes a `*permit.ConditionSetsListOptions`, nil for the first
page of the sets with the API's default of 30 sets, in place of the page and the number of sets as
two ints, and returns a `*permit.Page[models.ConditionSetRead]`, as [M-lists-1](#M-lists-1) says.
The API leaves the autogenerated sets out of the list, as it did for v1. v1 failed for more than 100
sets on a page before any request; v2 sends the number as given, and the API answers above 100 with
an error. The `Type` and the `Search` of the options, which v1 did not send, are sent in the query
parameters `type` and `search` only when they are set. `ConditionSetsService.All(ctx, opts)` returns
an `iter.Seq2[models.ConditionSetRead, error]` that reads every page, 100 sets at a time.

The API answers the list with a JSON array of sets or with the paginated object, and List reads
both, as v1.3.0 does; the page holds the counts of the paginated object. v1.2.8 and earlier read
only the paginated object, so their `List` returned an empty list for a JSON array. v1.3.0 returned
an empty list for a reply in 200-299 whose body was empty or `null`; v2 returns a `*permit.Error`
that names the model for such a body, and for an object without a `data` array, and never an empty
page for it.

<a id="M-condition-sets-4"></a>
### M-condition-sets-4: ConditionSets.Create takes models.ConditionSetCreate as a struct literal

- v1: `api.ConditionSets.Create`
- v2: `permit.ConditionSetsService.Create`

`ConditionSetsService.Create(ctx, set)` sends the `models.ConditionSetCreate`: its key and its name
always, and its other fields when they are set, empty conditions as `{}`. The API requires the
conditions: it answers a create without them with 400. v1's constructor set the type to `userset`
and the autogenerated flag to false, and v1 sent both; v2 leaves an empty type and a false flag out,
and the API gives them the same defaults. A user set takes no resource, so Create refuses a user set
with one before any request, where v1 sent its `resource_id`: v2 returns an error that matches
`permit.ErrInvalidConfig`, with no request, for a set whose type is empty or
`models.ConditionSetTypeUserSet` and whose `ResourceID` is not empty; give a resource set the type
`models.ConditionSetTypeResourceSet`. A key or a name that another set of the environment has is a
`*permit.Error` that matches `permit.ErrConflict`. Create is sent again only after a 429, as
[M-wire-5](#M-wire-5) says, as the API may have created the set when a request got no complete
reply.

<a id="M-condition-sets-5"></a>
### M-condition-sets-5: ConditionSets.Update takes models.ConditionSetUpdate, which can send null

- v1: `api.ConditionSets.Update`
- v2: `permit.ConditionSetsService.Update`

Build the change as a struct literal of `models.ConditionSetUpdate`, in place of
`models.NewConditionSetUpdate` and its setters. The request holds only the fields that are set,
and the set keeps the others. `Description` and `ParentID` are each a `models.Optional[string]`:
unset leaves the field out, `models.Null[string]()` sends null, which v1 could not send and which
clears the description or leaves the set without a parent, and `models.Some("...")` sends the
value, also an empty description, as v1's `SetDescription("")` did. An empty name is left out, and
so are nil conditions, while an empty map that is not nil sends `{}`, in place of the set's
conditions. Do not empty the conditions of a user set to take access away: the API can refuse it,
and when it takes it, the users who matched keep their access, so give the set a condition that they
do not match instead. An update is sent again after a 500, 502, 503 or 504 reply or a failed
connection, as sending it twice sets the same fields.

<a id="M-condition-sets-6"></a>
### M-condition-sets-6: ConditionSets.Delete of a set that is gone returns nil

- v1: `api.ConditionSets.Delete`
- v2: `permit.ConditionSetsService.Delete`

`ConditionSetsService.Delete(ctx, conditionSetKey)` returns nil when the API answers 404, as the
set is gone already, such as when a retry follows a delete that succeeded; v1 returned an error. A
mistyped key returns nil too, so check the key before a delete that must remove something. Any
other error status is a `*permit.Error` with the status and the body.

<a id="M-condition-sets-7"></a>
### M-condition-sets-7: The ancestors and the descendants of the generated client become Ancestors and Descendants

- v1: `openapi.ConditionSetsApiService.GetConditionSetAncestors`
- v1: `openapi.ConditionSetsApiService.GetConditionSetDescendants`
- v2: `permit.ConditionSetsService.Ancestors`

v1 had no method of its own for the ancestors or the descendants of a condition set: it sent
their routes only through the generated `ConditionSetsApiService` of `pkg/openapi`.
`ConditionSetsService.Ancestors(ctx, conditionSetKey, opts)` and
`ConditionSetsService.Descendants(ctx, conditionSetKey, opts)` take the key or the ID of the set
and a `*permit.ListOptions`, in place of the project, the environment and the set of the
generated calls and their `Page` and `PerPage` setters, and each returns a
`*permit.Page[models.ConditionSetRead]` in place of a `[]models.ConditionSetRead`, as
[M-lists-1](#M-lists-1) says. `ConditionSetsService.AncestorsAll` and
`ConditionSetsService.DescendantsAll` return an `iter.Seq2[models.ConditionSetRead, error]` that
yields each set once: the API does not page these routes, and each reply holds every ancestor or
every descendant, whatever the page. Each acts on the environment of the client's scope, as
[M-condition-sets-1](#M-condition-sets-1) says, and returns a `*permit.Error` in place of the
generated client's error and its `*http.Response`.

<a id="M-condition-sets-8"></a>
### M-condition-sets-8: GetConditionSetPossibleParents of the generated client has no counterpart

- v1: `openapi.ConditionSetsApiService.GetConditionSetPossibleParents`
- v2: not exposed in v2

v1's generated client sent `GET /v2/schema/{proj_id}/{env_id}/condition_sets/{condition_set_id}/possible_parents`,
a route that the API's documentation does not list, and no method of v1's `api` package called
it. v2 has no counterpart. The parent of a set is the `ParentID` of its
`models.ConditionSetCreate` or `models.ConditionSetUpdate`, the ID of another set of the
environment, which `ConditionSetsService.All` lists.

<a id="M-condition-sets-9"></a>
### M-condition-sets-9: models.ResourceId and models.ParentId become strings

- v1: `models.ResourceId`
- v1: `models.ParentId`
- v2: `models.ConditionSetRead.ResourceID`, `models.ConditionSetRead.ParentID` and the same strings of the other condition set models

v1's `models.ConditionSetCreate` and `models.ConditionSetRead` held the resource of a resource set
in a `*models.ResourceId`, and they and `models.ConditionSetUpdate` held the parent of a set in a
`*models.ParentId`, each a wrapper of a `*string`. v2's models hold them as the plain strings
`ResourceID` and `ParentID`, empty when the set has none, as
[M-condition-sets-1](#M-condition-sets-1) says, but for the `ParentID` of an update, which is a
`models.Optional[string]`, as [M-condition-sets-5](#M-condition-sets-5) says.

<a id="M-condition-set-rules-1"></a>
### M-condition-set-rules-1: AssignSetPermissions becomes ConditionSetRules.Create

- v1: `api.ConditionSets.AssignSetPermissions`
- v2: `permit.ConditionSetRulesService.Create`

The methods of v1's `ConditionSets` that act on the condition set rules, the rules that grant the
users of a user set a permission on the resources of a resource set, move to the
`ConditionSetRules` field of the client, `client.ConditionSetRules`, in place of
`client.Api.ConditionSets`. Each takes a `context.Context` first, acts on the environment of the
client's scope, as [M-condition-sets-1](#M-condition-sets-1) says, and returns a `*permit.Error`,
or an error that wraps one, as [M-errors-1](#M-errors-1) says. Their routes start with
`/v2/facts/`, but v2 sends them to the API only: a client with `permit.WithFactsViaPDP` sends them
to the API too, as v1 did with `WithProxyFactsViaPDP(true)`, and none waits for sync.

`ConditionSetRulesService.Create(ctx, rule)` takes a `models.ConditionSetRuleCreate` as a struct
literal, in place of the key of the user set, the permission and the key of the resource set as
three strings, and returns the rules of the API's reply as a `[]models.ConditionSetRuleRead`, as
v1 did. The request holds the user set, the permission and the resource set always; v1 also sent
`is_role` and `is_resource` as false, and v2 leaves each out while it is false, and the API gives
them the same default. Set `IsRole` to name a role in `UserSet`, or `IsResource` to name a
resource in `ResourceSet`, whose set the API created. The API answers a second create of the same
rule with 409, a `*permit.Error` that matches `permit.ErrConflict`, though its documentation says
that it skips a permission that the user set has on the resource set already. Create is sent again
only after a 429, as [M-wire-5](#M-wire-5) says, as the API may have created the rule when a
request got no complete reply.

The rule models keep their names and change their fields: `models.ConditionSetRuleRead` has
`ID`, `OrganizationID`, `ProjectID` and `EnvironmentID` in place of `Id`, `OrganizationId`,
`ProjectId` and `EnvironmentId`, and `CreatedAt` and `UpdatedAt` are `models.Time`, which embeds
`time.Time`. `models.ConditionSetRuleCreate` and `models.ConditionSetRuleRemove` have `IsRole` and
`IsResource` as plain booleans in place of pointers; build them as struct literals, in place of
their constructors and setters.

<a id="M-condition-set-rules-2"></a>
### M-condition-set-rules-2: UnassignSetPermissions becomes ConditionSetRules.Delete, and a 404 stays an error

- v1: `api.ConditionSets.UnassignSetPermissions`
- v2: `permit.ConditionSetRulesService.Delete`

`ConditionSetRulesService.Delete(ctx, rule)` takes a `models.ConditionSetRuleRemove` as a struct
literal, in place of the key of the user set, the permission and the key of the resource set as
three strings, and sends it as the body of the `DELETE`, with `is_role` and `is_resource` left out
while they are false, where v1 sent them as false. The body, not the path, names the rule, so a
404 can mean a mistyped key: Delete returns it as a `*permit.Error` that matches
`permit.ErrNotFound`, as v1 returned an error, unlike `ConditionSetsService.Delete`, which returns
nil for a set that is gone ([M-condition-sets-6](#M-condition-sets-6)). The API answers 404 to the
delete of a rule that the environment does not hold, though its documentation says that it skips a
permission that the user set does not have on the resource set. Deleting a rule twice leaves it
deleted, so Delete is sent again after a 500, 502, 503 or 504 reply or a failed connection, as well
as after a 429; when an attempt that got no complete reply deleted the rule, the next attempt can
get a 404, which Delete returns.

<a id="M-condition-set-rules-3"></a>
### M-condition-set-rules-3: ListSetPermissions becomes ConditionSetRules.List, which sends only the filters that are set, and All reads every page

- v1: `api.ConditionSets.ListSetPermissions`
- v2: `permit.ConditionSetRulesService.List`

v1.3.0's `ListSetPermissions` sends `user_set=`, `permission=` and `resource_set=` in the query of
every call, also for an argument that is empty, and reads only the first page of the reply, which
holds at most the API's default of 30 rules: a list of more than 30 rules is cut short there.
`ConditionSetRulesService.List(ctx, opts)` takes a `*permit.ConditionSetRulesListOptions`, nil for
the first page of every rule, in place of the three strings, and sends its `UserSet`, `Permission`
and `ResourceSet` in the query parameters `user_set`, `permission` and `resource_set` only when
they are set. It returns a `*permit.Page[models.ConditionSetRuleRead]` in place of a
`[]models.ConditionSetRuleRead`, as [M-lists-1](#M-lists-1) says, and
`ConditionSetRulesService.All(ctx, opts)` returns an `iter.Seq2[models.ConditionSetRuleRead,
error]` that reads every page, 100 rules at a time. A reply in 200-299 that is not a JSON array of
rules is a `*permit.Error` that names the model, never an empty list.

<a id="M-users-1"></a>
### M-users-1: Users becomes Client.Users

- v1: `api.Users`
- v1: `api.NewUsersApi`
- v2: `permit.UsersService`

Call the methods of the users on the `Users` field of the client, `client.Users`, in place of
`client.Api.Users`; `permit.New` builds it, so nothing takes the place of `api.NewUsersApi`. Each
method takes a `context.Context` first. The calls act on the environment of the client's scope,
as v1's acted on the environment of its context: the project and the environment of
`permit.WithScope`, or else those of the API key, as [M-scope-2](#M-scope-2) says. With
`permit.WithFactsViaPDP()`, they go to the PDP container, as [M-facts-2](#M-facts-2) says. An
environment-level API key may call each of them.

`models.UserRead` has `ID`, `OrganizationID`, `ProjectID` and `EnvironmentID` in place of `Id`,
`OrganizationId`, `ProjectId` and `EnvironmentId`; `Email`, `FirstName` and `LastName` are plain
strings, empty when the reply has none, in place of pointers; and `Attributes` is a
`models.Attributes`, whose numbers are `json.Number`, as [M-models-1](#M-models-1) says. It adds
`CreatedAt` and `UpdatedAt`, as `models.Time`, and `AssociatedTenants`, each tenant that the user
is a member of, with the keys of its roles in the tenant and its status there. It has no `Roles`,
which the API's spec marks deprecated: read the roles of the user in each tenant from
`AssociatedTenants`, and those on resource instances with `RoleAssignmentsService.List`.

`UsersService.BulkCreate`, `UsersService.BulkReplace` and `UsersService.BulkDelete` are new: v1
had no bulk operation of the users, neither in `api.Users` nor in its generated client. Each sends
all its users, or their keys, in one request to `/v2/facts/{proj_id}/{env_id}/bulk/users`, does
not wait for sync, and returns only an error.

<a id="M-users-2"></a>
### M-users-2: GetById and GetByKey become Get

- v1: `api.Users.Get`
- v1: `api.Users.GetById`
- v1: `api.Users.GetByKey`
- v2: `permit.UsersService.Get`

`UsersService.Get(ctx, userKey)` takes the key or the ID of the user, as all three v1 methods
sent the same request: pass `id.String()` for a `uuid.UUID`. A key is sent escaped, as one segment
of the path, such as `idp%7Calice` for `idp|alice`, and an empty key, `.` or `..`, or a key that
holds a `/` or a `%` ([M-wire-6](#M-wire-6)), is an error that matches `permit.ErrInvalidConfig`,
with no request for the user. A user that the environment does not have is a `*permit.Error` that
matches `permit.ErrNotFound`.

<a id="M-users-3"></a>
### M-users-3: List takes UsersListOptions, and All reads every page

- v1: `api.Users.List`
- v2: `permit.UsersService.List`

`UsersService.List(ctx, opts)` takes a `*permit.UsersListOptions`, nil for the first page of every
user with the API's default of 30 users, in place of the page and the number of users as two
ints, and returns a `*permit.Page[models.UserRead]` with the counts of the reply, as
[M-lists-1](#M-lists-1) says. v1 failed for a page below 1, and for a number of users below 1 or
above 100, before any request; v2 sends a number that is not 0 as given, and the API answers above
100 with an error. The options also filter the list: `Search` keeps the users that the API's text
search for it matches, and `Role` the users that have the role in a tenant, sent in the query
parameters `search` and `role`; v1 could not send them. `UsersService.All(ctx, opts)` returns an
`iter.Seq2[models.UserRead, error]` that reads every page, 100 users at a time.

<a id="M-users-4"></a>
### M-users-4: Users.Create takes models.UserCreate, which can assign roles

- v1: `api.Users.Create`
- v2: `permit.UsersService.Create`

Build the user as a struct literal, such as `models.UserCreate{Key: "alice", Email:
"alice@example.com"}`, in place of `models.NewUserCreate` and its setters. `Email`, `FirstName`
and `LastName` are plain strings, left out of the request when empty, in place of pointers, and
`Attributes`, a `models.Attributes`, is left out when nil; an empty map that is not nil sends
`{}`. `RoleAssignments`, which v1's `models.UserCreate` did not have, assigns roles with the
create: each `models.UserRoleCreate` names a role and a tenant, or a role of a resource and an
instance as `<resource>:<key>`. A key that another user of the environment has is a
`*permit.Error` that matches `permit.ErrConflict`. Create is sent again only after a 429, as
[M-wire-5](#M-wire-5) says, as the API may have created the user when a request got no complete
reply.

<a id="M-users-5"></a>
### M-users-5: SyncUser becomes Sync, which keeps the fields left out

- v1: `api.Users.SyncUser`
- v1: `permit.Client.SyncUser`
- v1: `openapi.UsersApiService.ReplaceUser`
- v2: `permit.UsersService.Sync`

The API keeps each of `Email`, `FirstName`, `LastName` and `Attributes` that the
`models.UserCreate` leaves out, such as an empty `FirstName` or nil `Attributes`, as v1's
`SyncUser` did: only a null clears a field, which a `models.UserCreate` never sends. To clear a
field, use `UsersService.Update` with `models.Null`.

The request also sends the `RoleAssignments` of the `models.UserCreate`, as a create does, and
none when it has none. A sync with them adds their roles to the roles that the user has already,
and a sync without them keeps the user's roles.

`UsersService.Sync(ctx, user)` sends the user to `PUT /v2/facts/{proj_id}/{env_id}/users/{user_id}`,
with the user's key in the path, as v1's generated client did with `ReplaceUser`, and the API
creates the user when the environment has none with the key, or updates it. It returns a
`*permit.UserSyncResult`, in place of a `*models.UserRead`: its `User` is the user as the API
stores it, and `Created` is true when the API created it, a reply of 201, and false when it
updated it. `client.Users.Sync` takes the place of `client.SyncUser` too, as v2's client has no
shortcut for it. It is sent again after a 500, 502, 503 or 504 reply or a failed connection, as
sending the same user twice stores the same user, and after a 409, which the API answers, without
a change, when a concurrent sync created the user first; [M-users-9](#M-users-9) says what v2
sends.

<a id="M-users-6"></a>
### M-users-6: Users.Update takes models.UserUpdate, which can send null

- v1: `api.Users.Update`
- v2: `permit.UsersService.Update`

Build the change as a struct literal of `models.UserUpdate`, in place of `models.NewUserUpdate`
and its setters. The request holds only the fields that are set, and the user keeps the others.
Each field is a `models.Optional`: unset leaves the field out; `models.Null[T]()` sends null,
which v1 could not send, and removes the email or a name, or stores the attributes as null; and
`models.Some(value)` sends the value. The attributes that an update sends replace the user's
attributes as a whole: `models.Some` of an empty map sends `{}`, which removes every attribute.

<a id="M-users-7"></a>
### M-users-7: Users.Delete of a user that is gone returns nil

- v1: `api.Users.Delete`
- v2: `permit.UsersService.Delete`

`UsersService.Delete(ctx, userKey)` returns nil when the API answers 404, as the user is gone
already, such as when a retry follows a delete that succeeded; v1 returned an error with the code
`NotFound`. A mistyped key returns nil too, so check the key before a delete that must remove
something. Any other error status is a `*permit.Error` with the status and the body.

<a id="M-users-8"></a>
### M-users-8: Users.WaitForSync takes a time.Duration and waits on creates, syncs, updates and role changes

- v1: `api.Users.WaitForSync`
- v2: `permit.UsersService.WaitForSync`

`UsersService.WaitForSync(timeout, opts...)` takes the timeout as a `time.Duration`, in place of
a `*time.Duration` whose nil meant the timeout of the configuration, and options, in place of
`api.WaitForSyncOptions`, as [M-facts-3](#M-facts-3) says. It returns a copy of the service whose
calls carry the wait; the service that it is called on keeps none.

Only `Create`, `Sync`, `Update`, `AssignRole` and `UnassignRole` wait for sync: of the routes that
`UsersService` calls, the PDP container waits on `POST /facts/users`, on `PUT` and
`PATCH /facts/users/{user_id}` and on `POST` and `DELETE /facts/users/{user_id}/roles`, and
answers the reads and the delete of a user without waiting. A call through the copy of any other
method, such as `Get` or `Delete`, is an error that matches `permit.ErrInvalidConfig`, and no
request is sent; v1 sent the headers of the wait with every call through its copy. A client
without `permit.WithFactsViaPDP()` gets the same error for every call through the copy, as only
the PDP container waits; v1 logged a warning and made the calls without the wait.

<a id="M-users-10"></a>
### M-users-10: AssignRole and AssignResourceRole become AssignRole, which takes models.UserRoleCreate

- v1: `api.Users.AssignRole`
- v1: `api.Users.AssignResourceRole`
- v2: `permit.UsersService.AssignRole`

`UsersService.AssignRole(ctx, userKey, role)` takes the role as a `models.UserRoleCreate`, in
place of the keys of the role and the tenant, and of the resource instance for
`AssignResourceRole`, as strings: `models.UserRoleCreate{Role: "editor", Tenant: "tenant-a"}` for
a role in a tenant, and `ResourceInstance` set too, such as `document:doc-1`, for a role on a
resource instance. v1's `AssignRole` and `AssignResourceRole` sent the tenant in every request,
also when it was empty, and `AssignResourceRole` sent the resource instance even when it was
empty; v2 sends the role always, and leaves the tenant and the resource instance out when they
are empty. It returns a `*models.RoleAssignmentRead`, as v1's methods did. It is sent again after a
500, 502, 503 or 504 reply or a failed connection, as after a 429, as the API accepts the assignment
of a role that the user has already. When the last of several attempts gets a 409, the error matches
`permit.ErrConflict`, though an earlier attempt may have assigned the role. With
`permit.WithFactsViaPDP()`, it goes to the PDP container, `POST /facts/users/{user_id}/roles`, which
can wait for sync, as [M-users-8](#M-users-8) says.

`models.RoleAssignmentRead` has `ID`, `ResourceInstanceID`, `UserID`, `RoleID`, `TenantID`,
`OrganizationID`, `ProjectID` and `EnvironmentID` in place of `Id`, `ResourceInstanceId`, `UserId`,
`RoleId`, `TenantId`, `OrganizationId`, `ProjectId` and `EnvironmentId`; `ResourceInstance` and
`ResourceInstanceID` are plain strings, empty when the reply has none, in place of pointers;
`Tenant` is a plain string, as in v1; and `CreatedAt` is a `models.Time`, which embeds `time.Time`.

<a id="M-users-11"></a>
### M-users-11: UnassignRole and UnassignResourceRole become UnassignRole, which returns only an error

- v1: `api.Users.UnassignRole`
- v1: `api.Users.UnassignResourceRole`
- v2: `permit.UsersService.UnassignRole`

`UsersService.UnassignRole(ctx, userKey, role)` takes the role as a `models.UserRoleRemove`, in
place of the keys of the role and the tenant, and of the resource instance for
`UnassignResourceRole`, as strings. The request holds the role and the tenant always, as v1's did,
and the resource instance when it is set, where v1's `UnassignResourceRole` sent it even when it was
empty. It returns only an error, nil for a reply in 200-299. v1's `UnassignRole` and
`UnassignResourceRole` returned a `*models.UserRead`, which they read from the body of the reply:
the API's spec lists a 204 without a body, unless the request sends the deprecated query parameter
`return_deleted`, which neither v1 nor v2 sends, so v1 returned a nil `*models.UserRead` with a nil
error. A 404, such as for a role that the user does not have, is a `*permit.Error` that matches
`permit.ErrNotFound`, never nil, as the body names the role to remove and a 404 can mean a mistyped
key; `UsersService.Delete`, whose path names the user, returns nil for a 404 instead, as
[M-users-7](#M-users-7) says. It is sent again after a 500, 502, 503 or 504 reply or a failed
connection, as after a 429, as removing a role twice leaves it removed; when an attempt that got no
complete reply removed the role, the next attempt can get a 404, which `UnassignRole` returns. With
`permit.WithFactsViaPDP()`, it goes to the PDP container, `DELETE /facts/users/{user_id}/roles`,
which can wait for sync, as [M-users-8](#M-users-8) says.

<a id="M-users-12"></a>
### M-users-12: models.UserRole has no counterpart

- v1: `models.UserRole`
- v2: not exposed in v2: deprecated upstream

v1's `models.UserRead` held the roles of a user in `Roles`, each a `models.UserRole` with a role
and a tenant. The API's spec marks that field deprecated, and v2's `models.UserRead` does not have
it, as [M-users-1](#M-users-1) says: read the roles of the user in each tenant from
`AssociatedTenants`, or list them with `RoleAssignmentsService.List`.

<a id="M-role-assignments-1"></a>
### M-role-assignments-1: RoleAssignments becomes Client.RoleAssignments, which assigns and unassigns roles too

- v1: `api.RoleAssignments`
- v1: `api.NewRoleAssignmentsApi`
- v2: `permit.RoleAssignmentsService`

Call the methods of the role assignments on the `RoleAssignments` field of the client,
`client.RoleAssignments`, in place of `client.Api.RoleAssignments`; `permit.New` builds it, so
nothing takes the place of `api.NewRoleAssignmentsApi`. Each method takes a `context.Context`
first. The calls act on the environment of the client's scope, as v1's acted on the environment of
its context: the project and the environment of `permit.WithScope`, or else those of the API key,
as [M-scope-2](#M-scope-2) says. With `permit.WithFactsViaPDP()`, they go to the PDP container, as
[M-facts-2](#M-facts-2) says. An environment-level API key may call each of them. Besides the
lists, the service assigns and unassigns roles, which v1 did only through its generated client, as
[M-role-assignments-5](#M-role-assignments-5) and [M-role-assignments-6](#M-role-assignments-6)
say. [M-users-10](#M-users-10) says how `models.RoleAssignmentRead` changes.

<a id="M-role-assignments-2"></a>
### M-role-assignments-2: RoleAssignments.List takes RoleAssignmentsListOptions, and All reads every page

- v1: `api.RoleAssignments.List`
- v2: `permit.RoleAssignmentsService.List`

`RoleAssignmentsService.List(ctx, opts)` takes a `*permit.RoleAssignmentsListOptions`, nil for the
first page of every role assignment with the API's default of 30, in place of the page, the number
of role assignments and the keys of a user, a role and a tenant, and returns a
`*permit.Page[models.RoleAssignmentRead]`, in place of a `*[]models.RoleAssignmentRead`, as
[M-lists-1](#M-lists-1) says. `Users`, `Roles` and `Tenants` each take a list of keys, sent in the
query parameters `user`, `role` and `tenant` once for each key, where v1 sent one key of each.
`Resource` and `ResourceInstance`, which v1 could not send, keep the role assignments on the
instances of one resource, by its key or ID, such as `document`, and on one resource instance, such
as `document:doc-1`; with both, both apply. A filter that is not set is not sent, as v1 left out an
empty key. A list without a filter of the tenant, of the resource or of the resource instance holds
the role assignments of every tenant, those in a tenant and those on a resource instance, and a key
of `Roles` matches a role of the environment and a role of a resource that has the key. v1 failed
for a page below 1, and for a number of role assignments below 1 or above 100, before any request;
v2 sends a number that is not 0 as given, and the API accepts up to 1000. A page without role
assignments has an empty `Data`, not nil, as v1.3.0 returned an empty list; a reply in 200-299 with
an empty body is an error, where v1.3.0 returned an empty list.
`RoleAssignmentsService.All(ctx, opts)` returns an `iter.Seq2[models.RoleAssignmentRead, error]`
that reads every page, 1000 role assignments at a time.

<a id="M-role-assignments-3"></a>
### M-role-assignments-3: RoleAssignments.ListDetailed reads the detailed list, and AllDetailed reads every page

- v1: `api.RoleAssignments.ListDetailed`
- v2: `permit.RoleAssignmentsService.ListDetailed`

`RoleAssignmentsService.ListDetailed(ctx, opts)` takes the options of `List` and returns a
`*permit.Page[models.RoleAssignmentDetailedRead]`, with the counts of the reply, in place of a
`*[]models.RoleAssignmentDetailedRead`. It reads the route of the detailed list, as
[M-role-assignments-8](#M-role-assignments-8) says. `RoleAssignmentsService.AllDetailed(ctx,
opts)` reads every page, 1000 role assignments at a time. `models.RoleAssignmentDetailedRead` has
`ID`, `OrganizationID`, `ProjectID` and `EnvironmentID` in place of `Id`, `OrganizationId`,
`ProjectId` and `EnvironmentId`, and its `CreatedAt` is a `models.Time`, which embeds `time.Time`.
Its `User`, a `models.RoleAssignmentUser`, has `ID` in place of `Id`, and `Email`, `FirstName` and
`LastName` as plain strings, empty when the reply has none, in place of pointers; its `Role`, a
`models.RoleAssignmentRole`, adds the `Name` and the `Permissions` of the role; its `Tenant`, a
`models.RoleAssignmentTenant`, and its `ResourceInstance`, a
`*models.RoleAssignmentResourceInstance`, nil for a role in a tenant, have `ID` in place of `Id`.
Their attributes are `models.Attributes`, whose numbers are `json.Number`, as
[M-models-1](#M-models-1) says.

<a id="M-role-assignments-4"></a>
### M-role-assignments-4: RoleAssignments.WaitForSync takes a time.Duration and waits on assignments and unassignments

- v1: `api.RoleAssignments.WaitForSync`
- v2: `permit.RoleAssignmentsService.WaitForSync`

`RoleAssignmentsService.WaitForSync(timeout, opts...)` takes the timeout as a `time.Duration`, in
place of a `*time.Duration` whose nil meant the timeout of the configuration, and options, in place
of `api.WaitForSyncOptions`, as [M-facts-3](#M-facts-3) says. It returns a copy of the service
whose calls carry the wait; the service that it is called on keeps none. Only `Assign` and
`Unassign` wait for sync: the PDP container waits on `POST` and `DELETE /facts/role_assignments`,
and answers the lists and the bulk calls without waiting. v1's copy had only the lists, and sent
the headers of the wait with them; in v2, a list or a bulk call through the copy is an error that
matches `permit.ErrInvalidConfig`, and no request is sent. A client without
`permit.WithFactsViaPDP()` gets the same error for every call through the copy, as only the PDP
container waits; v1 logged a warning and made the calls without the wait.

<a id="M-role-assignments-5"></a>
### M-role-assignments-5: AssignRole of the generated client becomes RoleAssignments.Assign, which leaves out an empty tenant

- v1: `openapi.RoleAssignmentsApiService.AssignRole`
- v2: `permit.RoleAssignmentsService.Assign`

`RoleAssignmentsService.Assign(ctx, assignment)` sends
`POST /v2/facts/{proj_id}/{env_id}/role_assignments`, as the generated client did, and returns the
`*models.RoleAssignmentRead`. Build the assignment as a struct literal of
`models.RoleAssignmentCreate`, in place of `models.NewRoleAssignmentCreate` and its setters, such as
`models.RoleAssignmentCreate{User: "alice", Role: "editor", Tenant: "tenant-a"}`, and set
`ResourceInstance`, such as `document:doc-1`, for a role on a resource instance. v1's model sent the
tenant in every request, also when it was empty; v2 leaves an empty `Tenant` out, and
`ResourceInstance` is a plain string, left out when empty, in place of a pointer. A 409, which the
API's spec lists for an assignment, matches `permit.ErrConflict`. It is sent again after a 500, 502,
503 or 504 reply or a failed connection, as after a 429, as the API accepts the assignment of a role
that the user has already. When the last of several attempts gets a 409, the error matches
`permit.ErrConflict`, though an earlier attempt may have assigned the role. With
`permit.WithFactsViaPDP()`, it goes to the PDP container, `POST /facts/role_assignments`, which can
wait for sync, as [M-role-assignments-4](#M-role-assignments-4) says.

<a id="M-role-assignments-6"></a>
### M-role-assignments-6: UnassignRole of the generated client becomes RoleAssignments.Unassign, and a 404 stays an error

- v1: `openapi.RoleAssignmentsApiService.UnassignRole`
- v2: `permit.RoleAssignmentsService.Unassign`

`RoleAssignmentsService.Unassign(ctx, assignment)` sends
`DELETE /v2/facts/{proj_id}/{env_id}/role_assignments` with the role assignment in the body, as the
generated client did, and returns only an error, nil for a reply in 200-299. Build the body as a
struct literal of `models.RoleAssignmentRemove`, whose user, role and tenant every request holds,
and whose `ResourceInstance` is a plain string, left out when empty, in place of a pointer. It never
sends the deprecated query parameter `return_deleted`. A 404, such as for a role that the user does
not have, is a `*permit.Error` that matches `permit.ErrNotFound`, never nil, as the body names the
role assignment to remove and a 404 can mean a mistyped key. It is sent again after a 500, 502, 503
or 504 reply or a failed connection, as after a 429, as removing a role twice leaves it removed.
With `permit.WithFactsViaPDP()`, it goes to the PDP container, `DELETE /facts/role_assignments`,
which can wait for sync, as [M-role-assignments-4](#M-role-assignments-4) says.

<a id="M-role-assignments-7"></a>
### M-role-assignments-7: Users.GetAssignedRoles becomes RoleAssignments.List with the user and the tenant

- v1: `api.Users.GetAssignedRoles`
- v2: `permit.RoleAssignmentsService.List`

`client.RoleAssignments.List(ctx, &permit.RoleAssignmentsListOptions{Users: []string{userKey},
Tenants: []string{tenantKey}})` lists the role assignments of the user in the tenant, in place of
`Users.GetAssignedRoles(ctx, userKey, tenantKey, page, perPage)`. Set the page in `ListOptions`,
and read the role assignments from the `Data` of the page, in place of the
`[]models.RoleAssignmentRead` that v1 returned. v1 sent the tenant also when its key was empty, as
`tenant=`; leave `Tenants` nil to list the user's role assignments in every tenant. v1 failed for a
page below 1, and for a number of role assignments below 1 or above 100, before any request, as
[M-role-assignments-2](#M-role-assignments-2) says; `RoleAssignmentsService.All` reads every page.

<a id="M-role-assignments-9"></a>
### M-role-assignments-9: Roles.BulkAssignRole becomes RoleAssignments.BulkAssign, which leaves out an empty tenant

- v1: `api.Roles.BulkAssignRole`
- v2: `permit.RoleAssignmentsService.BulkAssign`

`client.RoleAssignments.BulkAssign(ctx, assignments, opts)` takes the
`[]models.RoleAssignmentCreate` that `client.Api.Roles.BulkAssignRole(ctx, assignments)` took, and
a `*permit.RoleAssignmentsBulkAssignOptions`, nil for none. It sends
`POST /v2/facts/{proj_id}/{env_id}/role_assignments/bulk` with the role assignments as a JSON
array, in order, as v1 did, and returns the `*models.BulkRoleAssignmentReport` of the reply, whose
`AssignmentsCreated` is an `int`, 0 when the reply has none, in place of a `*int32`. Build each
role assignment as a struct literal of `models.RoleAssignmentCreate`, as
[M-role-assignments-5](#M-role-assignments-5) says: v1's model sent the tenant of each, also when
it was empty, and v2 leaves an empty `Tenant` out. v1 sent `null` for a nil slice and `[]` for an
empty one; v2 sends `[]` for both. The `MissingUserPolicy` of the options, a
`models.MissingUserPolicy` such as `models.MissingUserPolicyCreate`, sends the query parameter
`missing_user_policy`, which v1 never sent; when it is empty, the parameter is left out, and the
API's spec gives `fail` as its default. `models.MissingUserPolicy` is an open enum, with
`models.MissingUserPolicyFail`, `models.MissingUserPolicyIgnore` and
`models.MissingUserPolicyCreate`; a value that the SDK does not know is sent as it is. A 409
matches `permit.ErrConflict`, and a 404 `permit.ErrNotFound`. It is sent again after a 500, 502, 503
or 504 reply or a failed connection, as after a 429, as the API accepts the assignment of a role
that a user has already; the report is that of the last attempt, which does not count the roles that
an earlier one assigned. v1 sent it to the Permit API also with `WithProxyFactsViaPDP(true)`; with
`permit.WithFactsViaPDP()`, v2 sends it to the PDP container, `POST /facts/role_assignments/bulk`,
which answers without waiting for sync, so a call through a copy of
`RoleAssignmentsService.WaitForSync` is an error that matches `permit.ErrInvalidConfig`, as
[M-role-assignments-4](#M-role-assignments-4) says.

<a id="M-role-assignments-10"></a>
### M-role-assignments-10: Roles.BulkUnAssignRole becomes RoleAssignments.BulkUnassign

- v1: `api.Roles.BulkUnAssignRole`
- v2: `permit.RoleAssignmentsService.BulkUnassign`

`client.RoleAssignments.BulkUnassign(ctx, unassignments)` takes the
`[]models.RoleAssignmentRemove` that `client.Api.Roles.BulkUnAssignRole(ctx, unassignments)` took.
It sends `DELETE /v2/facts/{proj_id}/{env_id}/role_assignments/bulk` with the role assignments as
a JSON array of the remove model, in order, as v1 did, and returns the
`*models.BulkRoleUnAssignmentReport` of the reply, whose `AssignmentsRemoved` is an `int`, 0 when
the reply has none, in place of a `*int32`. Each role assignment holds its user, its role and its
tenant, also when they are empty, and its `ResourceInstance` is a plain string, left out when
empty, in place of a pointer, as [M-role-assignments-6](#M-role-assignments-6) says. v1 sent
`null` for a nil slice and `[]` for an empty one; v2 sends `[]` for both. The API accepts a role
that the user does not have, also for a mistyped key of a user, a role or a tenant, and does not
count it in `AssignmentsRemoved`. A 404, such as for a resource instance that does not exist, is a
`*permit.Error` that matches `permit.ErrNotFound`, never a report. It is sent again after a 500,
502, 503 or 504 reply or a failed connection, as after a 429, as removing roles twice leaves them
removed. v1 sent it to the Permit API also with `WithProxyFactsViaPDP(true)`; with
`permit.WithFactsViaPDP()`, v2 sends it to the PDP container,
`DELETE /facts/role_assignments/bulk`, which answers without waiting for sync, as `BulkAssign`
does.

<a id="M-resource-instances-1"></a>
### M-resource-instances-1: ResourceInstances becomes Client.ResourceInstances

- v1: `api.ResourceInstances`
- v1: `api.NewResourceInstancesApi`
- v2: `permit.ResourceInstancesService`

Call the methods of the resource instances on the `ResourceInstances` field of the client,
`client.ResourceInstances`, in place of `client.Api.ResourceInstances`; `permit.New` builds it, so
nothing takes the place of `api.NewResourceInstancesApi`. Each method takes a `context.Context`
first. The calls act on the environment of the client's scope, as v1's acted on the environment
of its context: the project and the environment of `permit.WithScope`, or else those of the API
key, as [M-scope-2](#M-scope-2) says. With `permit.WithFactsViaPDP()`, they go to the PDP
container, as [M-facts-2](#M-facts-2) says. An environment-level API key may call each of them.

`models.ResourceInstanceRead` has `ID`, `OrganizationID`, `ProjectID`, `EnvironmentID`,
`ResourceID` and `TenantID` in place of `Id`, `OrganizationId`, `ProjectId`, `EnvironmentId`,
`ResourceId` and `TenantId`; `Tenant` and `TenantID` are plain strings in place of pointers;
`CreatedAt` and `UpdatedAt` are `models.Time`, which embeds `time.Time`; and `Attributes` is a
`models.Attributes`, whose numbers are `json.Number`, as [M-models-1](#M-models-1) says. It adds
`Relationships`, the relationship tuples of the instance when the reply holds them, each a
`models.RelationshipTupleBlockRead` with its subject, relation and object.

`ResourceInstancesService.BulkReplace` and `ResourceInstancesService.BulkDelete` are new: v1 had
no bulk operation of the resource instances, neither in `api.ResourceInstances` nor in its
generated client. Each sends all its instances, or their identifiers, in one request to
`/v2/facts/{proj_id}/{env_id}/bulk/resource_instances`, does not wait for sync, and returns only
an error.

<a id="M-resource-instances-2"></a>
### M-resource-instances-2: List takes ResourceInstancesListOptions, whose key filter is Search, and All reads every page

- v1: `api.ResourceInstances.List`
- v2: `permit.ResourceInstancesService.List`

`ResourceInstancesService.List(ctx, opts)` takes a `*permit.ResourceInstancesListOptions`, nil for
the first page of every instance with the API's default of 30 instances, in place of the page,
the number of instances and three filters as positional arguments, and returns a
`*permit.Page[models.ResourceInstanceRead]` with the counts of a paginated reply, as
[M-lists-1](#M-lists-1) says. v1 failed for a page below 1, and for a number of instances below 1
or above 100, before any request; v2 sends a number that is not 0 as given, and the API answers
above 100 with an error. `Tenant` and `Resource` take the place of `tenantFilter` and
`resourceFilter`, sent in `tenant` and `resource` as v1 sent them. v1's `keyFilter` went out in
`search`, the API's text search, which matches a key that holds the text, not only the key equal
to it: v2 names the filter for what it does, `Search`, a list of texts, each sent in a `search`
parameter of its own, and has no filter of one key, as the API's spec has no such parameter.
`ResourceInstancesService.All(ctx, opts)` returns an
`iter.Seq2[models.ResourceInstanceRead, error]` that reads every page, 100 instances at a time.

<a id="M-resource-instances-3"></a>
### M-resource-instances-3: ListDetailed returns the relationships of each instance

- v1: `api.ResourceInstances.ListDetailed`
- v2: `permit.ResourceInstancesService.ListDetailed`
- Bug fix: could never work before

v1's `ListDetailed` sent the list of the instances with `detailed=true`, a query parameter that the
API's spec marks deprecated, and read the reply as a `[]models.ResourceInstanceRead`, which has no
field for the relationships: it never returned the details that it asked for. v2's
`ResourceInstancesService.ListDetailed(ctx, opts)` sends
`GET /v2/facts/{proj_id}/{env_id}/resource_instances/detailed`, as
[M-resource-instances-9](#M-resource-instances-9) says, and returns a
`*permit.Page[models.ResourceInstanceDetailedRead]`, whose instances hold their `Relationships`.
It takes the same `*permit.ResourceInstancesListOptions` as `List`, but its `Search` matches only
the whole key or the ID of an instance, where that of `List`, and of v1's `ListDetailed`, also
matches a key that holds the text. `ResourceInstancesService.AllDetailed(ctx, opts)` reads every
page. Code that called `ListDetailed` got the instances without their relationships, so check what
it did without them.

<a id="M-resource-instances-4"></a>
### M-resource-instances-4: ResourceInstances.Get takes the instance as resource:key or its ID

- v1: `api.ResourceInstances.Get`
- v2: `permit.ResourceInstancesService.Get`

`ResourceInstancesService.Get(ctx, instance)` sends the instance as v1's `Get` did, as one
segment of the path: as `<resource>:<key>`, such as `document:doc-1`, or its ID, not the `Key` of
the instance alone. It is sent escaped, and an empty instance, `.` or `..`, or one that holds a `/`
or a `%` ([M-wire-6](#M-wire-6)), is an error that matches `permit.ErrInvalidConfig`, with no
request for the instance. So is the instance `detailed`, which names the route of the detailed list,
not an instance; v1 sent the request to that route. An instance that the environment does not have
is a `*permit.Error` that matches `permit.ErrNotFound`.

<a id="M-resource-instances-5"></a>
### M-resource-instances-5: ResourceInstances.Create takes models.ResourceInstanceCreate, which needs a tenant

- v1: `api.ResourceInstances.Create`
- v2: `permit.ResourceInstancesService.Create`

Build the instance as a struct literal, such as `models.ResourceInstanceCreate{Key: "doc-1",
Tenant: "tenant-a", Resource: "document"}`, in place of `models.NewResourceInstanceCreate` and its
setters. `Tenant` is a plain string, in place of a `*string`, and Create refuses an instance
without one: an empty `Tenant` is an error that matches `permit.ErrInvalidConfig`, and no request
is sent, where v1 sent the instance without a tenant. `Attributes`, a `models.Attributes`, is left
out of the request when nil, and an empty map that is not nil sends `{}`. Create is sent again
only after a 429, as [M-wire-5](#M-wire-5) says, as the API may have created the instance when a
request got no complete reply.

<a id="M-resource-instances-6"></a>
### M-resource-instances-6: ResourceInstances.Update takes models.ResourceInstanceUpdate, which can send null

- v1: `api.ResourceInstances.Update`
- v2: `permit.ResourceInstancesService.Update`

Build the change as a struct literal of `models.ResourceInstanceUpdate`, in place of
`models.NewResourceInstanceUpdate` and its setters. Its one field, `Attributes`, is a
`models.Optional`: unset leaves the attributes out, so the instance keeps them; `models.Some(value)`
sends the map, which replaces the instance's attributes as a whole; and `models.Null[T]()` sends
null. v1 could not send null, as it left a nil map out of the request; v2's `models.Null` sends
null, and `models.Some` of an empty map sends `{}`, which removes every attribute, as an empty map
did in v1. It is sent again after a 500, 502, 503 or 504 reply or a failed connection, as sending
the same attributes twice sets the same attributes.

<a id="M-resource-instances-7"></a>
### M-resource-instances-7: ResourceInstances.Delete of an instance that is gone returns nil

- v1: `api.ResourceInstances.Delete`
- v2: `permit.ResourceInstancesService.Delete`

`ResourceInstancesService.Delete(ctx, instance)` returns nil when the API answers 404, as the
instance is gone already, such as when a retry follows a delete that succeeded; v1 returned an
error with the code `NotFound`. A mistyped instance returns nil too, so check it before a delete
that must remove something. Any other error status is a `*permit.Error` with the status and the
body.

<a id="M-resource-instances-8"></a>
### M-resource-instances-8: ResourceInstances.WaitForSync takes a time.Duration and waits on creates and updates

- v1: `api.ResourceInstances.WaitForSync`
- v2: `permit.ResourceInstancesService.WaitForSync`

`ResourceInstancesService.WaitForSync(timeout, opts...)` takes the timeout as a `time.Duration`, in
place of a `*time.Duration` whose nil meant the timeout of the configuration, and options, in place
of `api.WaitForSyncOptions`, as [M-facts-3](#M-facts-3) says. It returns a copy of the service
whose calls carry the wait; the service that it is called on keeps none.

Only `Create` and `Update` wait for sync: of the routes that `ResourceInstancesService` calls, the
PDP container waits on `POST /facts/resource_instances` and on
`PATCH /facts/resource_instances/{instance_id}`, and answers the lists, the get and the delete
without waiting. A call through the copy of any other method, such as `Get` or `Delete`, is an
error that matches `permit.ErrInvalidConfig`, and no request is sent; v1 sent the headers of the
wait with every call through its copy. A client without `permit.WithFactsViaPDP()` gets the same
error for every call through the copy, as only the PDP container waits; v1 logged a warning and
made the calls without the wait.

<a id="M-relationship-tuples-1"></a>
### M-relationship-tuples-1: RelationshipTuples becomes Client.RelationshipTuples

- v1: `api.RelationshipTuples`
- v1: `api.NewRelationshipTuplesApi`
- v2: `permit.RelationshipTuplesService`

Call the methods of the relationship tuples on the `RelationshipTuples` field of the client,
`client.RelationshipTuples`, in place of `client.Api.RelationshipTuples`; `permit.New` builds it,
so nothing takes the place of `api.NewRelationshipTuplesApi`. Each method takes a
`context.Context` first. The calls act on the environment of the client's scope, as v1's acted on
the environment of its context: the project and the environment of `permit.WithScope`, or else
those of the API key, as [M-scope-2](#M-scope-2) says. With `permit.WithFactsViaPDP()`, they go to
the PDP container, as [M-facts-2](#M-facts-2) says. An environment-level API key may call each of
them, as v1's could. `models.RelationshipTupleRead` has `ID`, `SubjectID`, `RelationID`,
`ObjectID`, `TenantID`, `OrganizationID`, `ProjectID` and `EnvironmentID` in place of `Id`,
`SubjectId`, `RelationId`, `ObjectId`, `TenantId`, `OrganizationId`, `ProjectId` and
`EnvironmentId`, and its `CreatedAt` and `UpdatedAt` are `models.Time`, which embeds `time.Time`.
`ObjectID` is empty when the reply has none, as the API's spec no longer requires it. Its
`SubjectDetails`, `RelationDetails`, `ObjectDetails` and `TenantDetails` keep their types,
`*models.ResourceInstanceBlockRead`, `*models.StrippedRelationBlockRead` and
`*models.TenantBlockRead`, whose `Description` is a plain string, empty when the reply has none,
in place of a pointer, and whose attributes are `models.Attributes`, as [M-models-1](#M-models-1)
says.

<a id="M-relationship-tuples-2"></a>
### M-relationship-tuples-2: RelationshipTuples.List takes RelationshipTuplesListOptions, and All reads every page

- v1: `api.RelationshipTuples.List`
- v2: `permit.RelationshipTuplesService.List`

`RelationshipTuplesService.List(ctx, opts)` takes a `*permit.RelationshipTuplesListOptions`, nil
for the first page of every relationship tuple with the API's default of 30, in place of the
page, the number of relationship tuples and the keys of a tenant, a subject, a relation and an
object, and returns a `*permit.Page[models.RelationshipTupleRead]`, in place of a
`*[]models.RelationshipTupleRead`, as [M-lists-1](#M-lists-1) says. `Tenant`, `Subject`,
`Relation` and `Object` are sent in the query parameters of the same names, and `SubjectType` and
`ObjectType`, which v1 could not send, keep the relationship tuples whose subject or object is an
instance of a resource. A filter that is empty is not sent, as v1 left out an empty key. v1 failed
for a page below 1, and for a number of relationship tuples below 1 or above 100, before any
request; v2 sends a number that is not 0 as given, and the API accepts up to 100. v1 read the
reply as a JSON array only; v2 reads the paginated JSON object too, whose counts the page holds. A
page without relationship tuples has an empty `Data`, not nil. `RelationshipTuplesService.All(ctx,
opts)` returns an `iter.Seq2[models.RelationshipTupleRead, error]` that reads every page, 100
relationship tuples at a time.

<a id="M-relationship-tuples-3"></a>
### M-relationship-tuples-3: RelationshipTuples.ListDetailed reads the detailed list, and AllDetailed reads every page

- v1: `api.RelationshipTuples.ListDetailed`
- v2: `permit.RelationshipTuplesService.ListDetailed`

`RelationshipTuplesService.ListDetailed(ctx, opts)` takes the options of `List` and returns a
`*permit.Page[models.RelationshipTupleDetailedRead]`, with the counts of the reply, in place of a
`*[]models.RelationshipTupleRead`. `models.RelationshipTupleDetailedRead` is a type of its own
whose fields are those of `models.RelationshipTupleRead`, so a conversion,
`models.RelationshipTupleRead(tuple)`, gives the type that v1 returned. It reads the route of the
detailed list, as [M-relationship-tuples-7](#M-relationship-tuples-7) says.
`RelationshipTuplesService.AllDetailed(ctx, opts)` reads every page, 100 relationship tuples at a
time.

<a id="M-relationship-tuples-4"></a>
### M-relationship-tuples-4: RelationshipTuples.WaitForSync takes a time.Duration and waits on creates only

- v1: `api.RelationshipTuples.WaitForSync`
- v2: `permit.RelationshipTuplesService.WaitForSync`

`RelationshipTuplesService.WaitForSync(timeout, opts...)` takes the timeout as a `time.Duration`,
in place of a `*time.Duration` whose nil meant the timeout of the configuration, and options, in
place of `api.WaitForSyncOptions`, as [M-facts-3](#M-facts-3) says. It returns a copy of the
service whose calls carry the wait; the service that it is called on keeps none. Only `Create`
waits for sync: the PDP container waits on `POST /facts/relationship_tuples`, and answers the
delete, the lists and the bulk calls without waiting. v1's copy sent the headers of the wait with
each of its calls; in v2, any other call through the copy is an error that matches
`permit.ErrInvalidConfig`, and no request is sent. A client without `permit.WithFactsViaPDP()` gets
the same error for every call through the copy, as only the PDP container waits; v1 logged a
warning and made the calls without the wait.

<a id="M-relationship-tuples-5"></a>
### M-relationship-tuples-5: RelationshipTuples.Create takes models.RelationshipTupleCreate as a struct literal

- v1: `api.RelationshipTuples.Create`
- v2: `permit.RelationshipTuplesService.Create`

`RelationshipTuplesService.Create(ctx, tuple)` sends
`POST /v2/facts/{proj_id}/{env_id}/relationship_tuples`, as v1 did, and returns the
`*models.RelationshipTupleRead`. Build the tuple as a struct literal of
`models.RelationshipTupleCreate`, in place of `models.NewRelationshipTupleCreate` and its setters,
such as `models.RelationshipTupleCreate{Subject: "folder:f1", Relation: "parent", Object:
"document:doc-1", Tenant: "tenant-a"}`. Its `Tenant` is a plain string, left out when empty, in
place of a pointer. It is sent again after a 500, 502, 503 or 504 reply or a failed connection, as
after a 429, as the API accepts the create of a relationship tuple that exists already. When the
last of several attempts gets a 409, the error matches `permit.ErrConflict`, though an earlier
attempt may have created the relationship tuple. With `permit.WithFactsViaPDP()`, it goes to the PDP
container, `POST /facts/relationship_tuples`, which can wait for sync, as
[M-relationship-tuples-4](#M-relationship-tuples-4) says.

<a id="M-relationship-tuples-6"></a>
### M-relationship-tuples-6: RelationshipTuples.Delete takes models.RelationshipTupleDelete, and a 404 stays an error

- v1: `api.RelationshipTuples.Delete`
- v2: `permit.RelationshipTuplesService.Delete`

`RelationshipTuplesService.Delete(ctx, tuple)` sends
`DELETE /v2/facts/{proj_id}/{env_id}/relationship_tuples` with the relationship tuple in the
body, as v1 did, and returns only an error, nil for a reply in 200-299. Build the body as a struct
literal of `models.RelationshipTupleDelete`, whose subject, relation and object every request
holds. The API answers 204 when the relationship tuple does not exist, so `Delete` returns nil
for it. A 404, for a subject, an object or a relation that does not exist, is a `*permit.Error`
that matches `permit.ErrNotFound`, never nil. It is sent again after a 500, 502, 503 or 504 reply
or a failed connection, as after a 429, as deleting a relationship tuple twice leaves it deleted.
v1 sent it to the Permit API also with `WithProxyFactsViaPDP(true)`; with
`permit.WithFactsViaPDP()`, v2 sends it to the PDP container, `DELETE /facts/relationship_tuples`,
which answers without waiting for sync, so a call through a copy of
`RelationshipTuplesService.WaitForSync` is an error that matches `permit.ErrInvalidConfig`, as
[M-relationship-tuples-4](#M-relationship-tuples-4) says.

<a id="M-relationship-tuples-8"></a>
### M-relationship-tuples-8: RelationshipTuples.BulkCreate takes a slice of models.RelationshipTupleCreate

- v1: `api.RelationshipTuples.BulkCreate`
- v2: `permit.RelationshipTuplesService.BulkCreate`

`client.RelationshipTuples.BulkCreate(ctx, tuples)` takes the `[]models.RelationshipTupleCreate`
that the `Operations` of v1's `models.RelationshipTupleCreateBulkOperation` held, in place of the
`models.RelationshipTupleCreateBulkOperation` that
`client.Api.RelationshipTuples.BulkCreate(ctx, operation)` took, and sends
`POST /v2/facts/{proj_id}/{env_id}/relationship_tuples/bulk` with them in `operations`, in order,
as v1 did. Build each tuple as a struct literal of `models.RelationshipTupleCreate`, whose
`Tenant` is left out when empty, as [M-relationship-tuples-5](#M-relationship-tuples-5) says. v1
sent `null` for nil `Operations` and `[]` for an empty slice; v2 sends `[]` for both. It returns
only an error, as v1 did, and nil for every reply in 200-299, whose body v2 does not read, as the
API's spec gives the reply no field. v1 returned nil for an empty body, and an error for any other
body that was neither a JSON object nor `null`, such as a JSON array, or that came without a JSON
`Content-Type`. A 400, which the API's documentation says rejects the whole request and creates
none of the tuples, is a `*permit.Error` with the status and the body of the reply, and a 404
matches `permit.ErrNotFound`. It is sent again after a 500, 502, 503 or 504 reply or a failed
connection, as after a 429, as the API accepts the create of relationship tuples that exist already.
v1 sent it to the Permit API also with `WithProxyFactsViaPDP(true)`; with
`permit.WithFactsViaPDP()`, v2 sends it to the PDP container,
`POST /facts/relationship_tuples/bulk`, which answers without waiting for sync, so a call through a
copy of `RelationshipTuplesService.WaitForSync` is an error that matches `permit.ErrInvalidConfig`,
as [M-relationship-tuples-4](#M-relationship-tuples-4) says.

<a id="M-relationship-tuples-9"></a>
### M-relationship-tuples-9: RelationshipTuples.BulkDelete takes a slice of models.RelationshipTupleDelete

- v1: `api.RelationshipTuples.BulkDelete`
- v2: `permit.RelationshipTuplesService.BulkDelete`

`client.RelationshipTuples.BulkDelete(ctx, tuples)` takes the `[]models.RelationshipTupleDelete`
that the `Idents` of v1's `models.RelationshipTupleDeleteBulkOperation` held, in place of the
`models.RelationshipTupleDeleteBulkOperation` that
`client.Api.RelationshipTuples.BulkDelete(ctx, operation)` took, and sends
`DELETE /v2/facts/{proj_id}/{env_id}/relationship_tuples/bulk` with them in `idents`, in order, as
v1 did; each holds its subject, its relation and its object, also when they are empty. v1 sent
`null` for nil `Idents` and `[]` for an empty slice; v2 sends `[]` for both. It returns only an
error, as v1 did, and nil for every reply in 200-299, whose body v2 does not read; v1 read that
body as it read the reply to `BulkCreate`, as
[M-relationship-tuples-8](#M-relationship-tuples-8) says. A 404 is a `*permit.Error` that matches
`permit.ErrNotFound`, never nil, as the body names the relationship tuples to delete and a 404 can
mean a mistyped key. It is sent again after a 500, 502, 503 or 504 reply or a failed connection,
as after a 429, as deleting relationship tuples twice leaves them deleted. v1 sent it to the
Permit API also with `WithProxyFactsViaPDP(true)`; with `permit.WithFactsViaPDP()`, v2 sends it to
the PDP container, `DELETE /facts/relationship_tuples/bulk`, which answers without waiting for
sync, as `BulkCreate` does.

<a id="M-proxy-configs-1"></a>
### M-proxy-configs-1: ProxyConfigs becomes Client.ProxyConfigs, which acts on the environment of the scope

- v1: `api.ProxyConfigs`
- v1: `api.NewProxyConfigsApi`
- v2: `permit.ProxyConfigsService`

Call the methods of the proxy configs on the `ProxyConfigs` field of the client,
`client.ProxyConfigs`, in place of `client.Api.ProxyConfigs`; `permit.New` builds it, so nothing
takes the place of `api.NewProxyConfigsApi`. Each method takes a `context.Context` first, then the
key or the ID of the config where it acts on one, and acts on the environment of the client's
scope, as v1's methods acted on the environment of the client's context: `permit.WithScope`, or
else the scope of the API key, which the client looks up once, as [M-scope-2](#M-scope-2) says. A
scope without an environment, such as that of a project-level API key without `permit.WithScope`,
is an error that matches `permit.ErrInvalidConfig`, with no request for the call. A key is sent
escaped, as one segment of the path, and an empty key, `.` or `..`, or a key that holds a `/` or a
`%` ([M-wire-6](#M-wire-6)), is an error that matches `permit.ErrInvalidConfig`, with no request.
Every method returns a `*permit.Error`, or an error that wraps one, as [M-errors-1](#M-errors-1)
says. The routes start with `/v2/facts/`, but only the API serves them: a client with
`permit.WithFactsViaPDP` sends them to the API too, and none waits for sync.

`models.ProxyConfigCreate`, `models.ProxyConfigUpdate`, `models.ProxyConfigRead`,
`models.MappingRule`, `models.AuthMechanism` and `models.Methods` keep their names: build them as
struct literals, in place of their constructors and setters. `models.ProxyConfigRead` has `ID`,
`OrganizationID`, `ProjectID` and `EnvironmentID` in place of `Id`, `OrganizationId`, `ProjectId`
and `EnvironmentId`, and `CreatedAt` and `UpdatedAt` are `models.Time`, which embeds `time.Time`.
`AuthMechanism` is a `models.AuthMechanism` in place of a pointer, empty to send the mechanism of
the credential that is set, as [M-proxy-configs-4](#M-proxy-configs-4) says, with the constants
`models.AuthMechanismBearer`, `models.AuthMechanismBasic` and `models.AuthMechanismHeaders` in
place of `BEARER`, `BASIC` and `HEADERS`.

The credential of a config, a `string` in v1, and a pointer to one in an update, is a union of
three fields, one of which is set, as the auth mechanism of the config names it: `Basic` for a
`user:password` credential and `Bearer` for a token, each a pointer to a type that prints a
marker in place of the credential with `fmt`, `log/slog` and `encoding/json`, and `Headers`, a map
of such values by the name of each header. The
[Proxy configs section of the CHANGELOG](CHANGELOG.md#proxy-configs) names the types. Read a
credential with the `Value` method of its value. The client keeps each credential of at least 8
bytes that its calls send or return out of its errors and its log lines, as it does its own API
key of at least 16 bytes, the value of each header too, wherever it appears, so a set of headers
should hold only credentials.

In `models.MappingRule`, `URL`, `HTTPMethod` and `URLType` take the place of `Url`, `HttpMethod`
and `UrlType`; `URLType`, `Headers` and `Action` are values in place of pointers, and `Priority`
is an `*int` in place of an `*int32`. Nil `Headers` or `Priority`, or an empty `URLType` or
`Action`, leaves it out of a request; an empty map of headers that is not nil sends `{}`.
`models.UrlMatchType` and its constant `URLMatchTypeRegex` become `models.URLType` and
`models.URLTypeRegex`, and the constants of `models.Methods` are `models.MethodsGet` to
`models.MethodsOptions` in place of `GET` to `OPTIONS`. An update takes its rules as
`models.MappingRuleUpdate`, which v1 did not have: it adds or changes a rule, and removes one
only when its `ShouldDelete` is set.

<a id="M-proxy-configs-2"></a>
### M-proxy-configs-2: List returns a page, and All reads every page

- v1: `api.ProxyConfigs.List`
- v2: `permit.ProxyConfigsService.List`

v1's `List(ctx, page, perPage)` failed for a `perPage` above 100 and returned the configs of one
page as a `[]models.ProxyConfigRead`. `ProxyConfigsService.List(ctx, opts)` takes a
`*permit.ListOptions`, nil for the first page with the API's default of 30 configs, and returns a
`*permit.Page[models.ProxyConfigRead]`, as [M-lists-1](#M-lists-1) says.
`ProxyConfigsService.All(ctx, opts)` returns an `iter.Seq2[models.ProxyConfigRead, error]` that
reads every page, 100 configs at a time. v1 failed for the whole page when one config held a
credential of headers; v2 reads every config of the page, of each auth mechanism.

<a id="M-proxy-configs-3"></a>
### M-proxy-configs-3: Get, GetByKey and GetById become Get, which reads a config of each auth mechanism

- v1: `api.ProxyConfigs.Get`
- v1: `api.ProxyConfigs.GetByKey`
- v1: `api.ProxyConfigs.GetById`
- v2: `permit.ProxyConfigsService.Get`

`ProxyConfigsService.Get(ctx, proxyConfigKey)` takes the key or the ID of the config, in place of
the three methods of v1: pass `id.String()` for the `uuid.UUID` of `GetById`. v1 could not read a
config whose credential is a set of headers, as v1.3.0's documentation says; v2 reads it into
`Headers`, and a credential that is a string into `Basic` when the auth mechanism of the config is
`Basic`, and into `Bearer` otherwise. A config that the environment does not have is a
`*permit.Error` that matches `permit.ErrNotFound`.

<a id="M-proxy-configs-4"></a>
### M-proxy-configs-4: Create sends a credential of headers as an object, with the mechanism of its field

- v1: `api.ProxyConfigs.Create`
- v2: `permit.ProxyConfigsService.Create`

`ProxyConfigsService.Create(ctx, config)` takes the `models.ProxyConfigCreate` as a struct literal,
in place of a value that `models.NewProxyConfigCreate` built. v1 sent the credential as a string,
so a config whose auth mechanism is `Headers` could not be sent with its headers; v2 sends the
headers as a JSON object, and a `Basic` or a `Bearer` credential as a string. The request always
holds the auth mechanism: `AuthMechanism`, or, when it is empty, the mechanism of the field of
the credential that is set, where v1's `models.NewProxyConfigCreate` set `BASIC` whatever the
credential. Each of these is an error that matches `permit.ErrInvalidConfig`, with no request at
all: a credential that sets none of the three fields, or more than one; a field that is empty or
has an empty value, such as a map of headers without a header; and an `AuthMechanism` of the
constants of `models.AuthMechanism` that names another field than the one that is set. A key that
another config of the environment has is a `*permit.Error` that matches `permit.ErrConflict`.
Create is sent again only after a 429, as [M-wire-5](#M-wire-5) says, as the API may have created
the config when a request got no complete reply.

<a id="M-proxy-configs-5"></a>
### M-proxy-configs-5: Update always sends the credential, and is sent again after a 429 only

- v1: `api.ProxyConfigs.Update`
- v2: `permit.ProxyConfigsService.Update`

`ProxyConfigsService.Update(ctx, proxyConfigKey, update)` takes the key or the ID of the config
and a `models.ProxyConfigUpdate` as a struct literal, in place of a value that
`models.NewProxyConfigUpdate` built and its setters. v2 always sends the credential, in the form
of its field, with the auth mechanism, as Create does, where v1 sent each only when it was set:
set it also in an update that changes only the name or the mapping rules. A credential or an
`AuthMechanism` that Create rejects is an error that matches `permit.ErrInvalidConfig` for an
update too, with no request at all; the name and the mapping rules are sent only when they are
set. A mapping rule of an update takes the place of the stored rule with the same URL and HTTP
method, or is added when there is none, and removes that rule when its `ShouldDelete` is set. An
update is sent again only after a 429, as [M-wire-5](#M-wire-5) says, as the API may have changed
the config when a request got no complete reply.

<a id="M-proxy-configs-6"></a>
### M-proxy-configs-6: Delete of a config that is gone returns nil

- v1: `api.ProxyConfigs.Delete`
- v2: `permit.ProxyConfigsService.Delete`

`ProxyConfigsService.Delete(ctx, proxyConfigKey)` returns nil when the API answers 404, as the
config is gone already, such as when a retry follows a delete that succeeded; v1 returned the
error. A mistyped key returns nil too, so check the key before a delete that must remove
something. Any other error status is a `*permit.Error` with the status and the body. It is sent
again after a 500, 502, 503 or 504 reply or a failed connection, as deleting a config twice
leaves it deleted.

<a id="M-proxy-configs-7"></a>
### M-proxy-configs-7: models.UrlMatchType becomes models.URLType

- v1: `models.UrlMatchType`
- v2: `models.URLType`

The `URLType` of a `models.MappingRule` is a `models.URLType` in place of v1's
`*models.UrlMatchType`, and its constant `models.URLTypeRegex` takes the place of
`URLMatchTypeRegex`, as [M-proxy-configs-1](#M-proxy-configs-1) says.

<a id="M-groups-1"></a>
### M-groups-1: Client.Groups is new: v1 had no call of the groups

- v1: no call of the groups, neither in `pkg/api` nor in the generated client of `pkg/openapi`
- v2: `permit.GroupsService`

v1.3.0 had no method for the groups of an environment, and its generated client had no service for
their routes either. v2's `Groups` field of the client, `client.Groups`, lists, reads, creates and
deletes the groups of the environment of the client's scope, and assigns, lists and removes the
users of a group. Each method takes a `context.Context` first, then the instance key of the group,
`groupInstanceKey`, where it acts on one, which it sends as it is, as one segment of the path,
escaped: a key in the shape of a UUID is sent as it is too. `Create` takes a `models.GroupCreate`
and returns a `*models.GroupRead`; `Get` returns a `*models.GroupReadSchema`; `List` takes a
`*permit.GroupsListOptions` and returns a `*permit.Page[models.GroupReadSchema]`, and `All` reads
every page; `AssignUser` and `RemoveUser` take the key or the ID of a user and a
`models.GroupAssignUser`, whose `Tenant` the API requires and does not use: the membership is in
the tenant of the group; `ListUsers` returns a `*permit.Page[models.GroupUserReadSchema]`, and
`AllUsers` reads every page. `Delete` returns nil when the API answers 404, as the group is gone
already; `RemoveUser` returns an error that matches `permit.ErrNotFound` for a 404, which means
that the group or the user does not exist. The SDK lists and reads the groups under
`/groups/direct`, and never sends the GET of `/groups` or of `/groups/{group_instance_key}`, which
the API's spec marks deprecated. The spec marks the list of the users of a group as early access
(EAP), so the API may change it before it is generally available.

<a id="M-groups-2"></a>
### M-groups-2: The roles and the nesting of groups are new: v1 had no call of them

- v1: no call of the roles or of the nesting of groups, neither in `pkg/api` nor in the generated
  client of `pkg/openapi`
- v2: `permit.GroupsService`

v1.3.0 could neither assign a role to a group nor assign a group to another group. v2's
`client.Groups` does both. `AssignRole` and `RemoveRole` take the instance key of the group and a
`models.GroupAddRole`, which names the role, its resource, the resource instance and the tenant,
each required, although the API acts in the tenant of the group, whatever the `Tenant` says. The
API's documentation says that the assignment creates a "derivation from the member role to this
role", so the role applies to the members of the group through the environment's ReBAC model.
`ListRoles` returns a `*permit.Page[models.GroupRoleReadSchema]`, and `AllRoles` reads every page.
`AssignGroup` and `RemoveGroup` take the instance key of the group and a `models.GroupAssignment`,
which names the other group by the plain key of its instance, such as `staff`; the API answers
`group:staff` with 404. The members of the first group get the roles of the other, and not the other way round.
`ListChildren` and `ListParents` each return a `*permit.Page[models.GroupReadSchema]`,
and `AllChildren` and `AllParents` read every page. The API's spec marks the lists of the roles,
the children and the parents of a group as early access (EAP), as that of its users. `RemoveRole`
and `RemoveGroup`, whose bodies name what they remove, return an error that matches
`permit.ErrNotFound` for a 404.

<a id="M-pdps-1"></a>
### M-pdps-1: ListPdpConfigs of the generated client becomes PDPs.List

- v1: `openapi.PolicyDecisionPointsApiService.ListPdpConfigs`
- v2: `permit.PDPsService.List`

v1 listed the configurations of the PDPs of an environment only through the generated client of
`pkg/openapi`. Call `client.PDPs.List(ctx, opts)` instead, which lists those of the environment
of the client's scope, as [M-scope-1](#M-scope-1) says, with an environment-level API key, or
`client.PDPs.All(ctx, opts)`, which reads every page. `List` returns a
`*permit.Page[models.PDPConfig]` in place of v1's list of `models.PDPConfigRead`: a
`models.PDPConfig` has `ID`, `OrganizationID`, `ProjectID` and `EnvironmentID` in place of `Id`,
`OrganizationId`, `ProjectId` and `EnvironmentId`, and the fields of the reply that v1 dropped,
but no field for the PDP's API key, which v1 returned: v2 never reads it from the list, and the
client replaces it in its later errors and log lines. `permit.EnvironmentsService.Stats` returns
the key, in the `PDPConfigs` of the statistics of the environment, as
[M-environments-9](#M-environments-9) says.

<a id="M-pdps-2"></a>
### M-pdps-2: The routes of whoever runs a PDP are not in v2

- v1: `openapi.PolicyDecisionPointsApiService.GetAuthenticatingPdpConfigValues`
- v1: `openapi.PolicyDecisionPointsApiService.GetAuthenticatingPdpConfigValuesLegacy`
- v1: `openapi.PolicyDecisionPointsApiService.GetPdpConfigValues`
- v1: `openapi.PolicyDecisionPointsApiService.RotatePdpApiKey`
- v1: `models.RemoteConfig`
- v1: `models.OPALClient`
- v1: `models.Pdp`
- v1: `models.PDPContext`
- v1: `models.PDPStateUpdate`
- v1: `models.PDPState`
- v2: not exposed in v2: operator route

These operations of the generated client of `pkg/openapi` read the values that a PDP runs with,
and rotate the API key of a PDP: a PDP, or whoever runs it, calls them, not an application. v2
has no generated client and does not send them. Their models are not in v2 either: the
`models.RemoteConfig` that the reads return, with its `models.OPALClient`, `models.Pdp` and
`models.PDPContext`, and the `models.PDPStateUpdate`, with its `models.PDPState`, that a PDP sends
with `POST /v2/pdps/me/config`. `permit.PDPsService`, which v1 did not have, asks the PDPs of an
environment to read their data again: `PDPsService.Refresh` every PDP of the environment, and
`PDPsService.RefreshPDP` one by its ID.

<a id="M-pdps-3"></a>
### M-pdps-3: The data that a PDP reads and the decision logs that it sends are not in v2

- v1: `openapi.OPALDataApiService.*`
- v1: `openapi.PolicyApiService.*`
- v1: `openapi.DecisionLogsIngressApiService.InsertOpaDecisionLogs`
- v1: `models.DataSourceConfig`
- v1: `models.DataSourceEntry`
- v1: `models.FullData`
- v1: `models.RoleData`
- v1: `models.UserData`
- v2: not exposed in v2: operator route

These operations of the generated client of `pkg/openapi` serve the PDPs: they give a PDP the data
of an environment, under `/v2/internal/opal_data/`, and the sources of that data, at
`/v2/opal/data/config` and `/opal/data/config`, and take the decision logs that a PDP sends, at
`POST /v2/decision-logs/ingress`. An application does not call them, and no method of v1's
`pkg/api` did. The models that only they send or return, such as `models.FullData` and
`models.DataSourceConfig`, are not in v2 either. `PDPsService.Refresh` asks the PDPs of an
environment to read their data again, and `client.AuditLogs` reads their decisions, as
[M-audit-logs-1](#M-audit-logs-1) says.

<a id="M-audit-logs-1"></a>
### M-audit-logs-1: ListPdpDecisionLogs of the generated client becomes AuditLogs.List

- v1: `openapi.DecisionLogsApiService.ListPdpDecisionLogs`
- v2: `permit.AuditLogsService.List`

v1 read the decisions of a PDP only through the generated client of `pkg/openapi`, on a route
that the API's spec no longer lists. v2 reads the decisions of the PDPs of an environment from
its audit logs: `client.AuditLogs.List(ctx, opts)` returns a page of `models.AuditLogModel`, and
the `PDPID` of `permit.AuditLogsListOptions` keeps those of one PDP; `AuditLogsService.All` reads
every page, and `AuditLogsService.Get` reads one audit log with the objects that its decision
names. Each acts on the environment of the client's scope, as [M-scope-2](#M-scope-2) says. A
filter that is set is sent, `false` and `0` too: `Decision` is a `*bool`, and `TimestampFrom`
and `TimestampTo` are each an `*int64`.

<a id="M-audit-logs-2"></a>
### M-audit-logs-2: The decision logs of a PDP become audit logs

- v1: `models.OPADecisionLog`
- v1: `models.Labels`
- v1: `models.PaginatedResultOPADecisionLog`
- v2: `models.AuditLogModel`

v1's `ListPdpDecisionLogs` returned a `models.PaginatedResultOPADecisionLog` of
`models.OPADecisionLog` items, each with its `models.Labels`. `AuditLogsService.List` returns a
`*permit.Page[models.AuditLogModel]` in their place, as [M-audit-logs-1](#M-audit-logs-1) says.
An audit log has the user, the action, the resource type, the tenant and the decision; the
`Input`, the `Result` and the `Context` of the decision as `json.RawMessage`; and the
`PDPConfigID` of the PDP that made it.

<a id="M-policy-guards-1"></a>
### M-policy-guards-1: Client.PolicyGuards is new: v1 had no call of the policy guards

- v1: no call of the policy guards, neither in `pkg/api` nor in the generated client of
  `pkg/openapi`
- v2: `permit.PolicyGuardsService`

v1.3.0 had no method for the policy guards of an organization, and its generated client had no
service or model for their routes either. v2's `PolicyGuards` field of the client,
`client.PolicyGuards`, lists, reads, creates and deletes the policy guard scopes of the
organization, associates projects with them and removes them, and lists, creates and deletes the
rules of a scope. The API marks these routes as early access (EAP), and may change them before
they are generally available. Each method takes a `context.Context` first, then the key or the ID
of the scope, `policyGuardScopeKey`, where it acts on one, which it sends as it is, as one segment
of the path, escaped. `CreateScope` takes a `models.PolicyGuardScopeCreate` and returns a
`*models.PolicyGuardScopeRead`; `GetScope` returns one; `ListScopes` returns a
`*permit.Page[models.PolicyGuardScopeRead]`, and `AllScopes` reads every page; `DeleteScope`
returns nil when the API answers 404, as the scope is gone already. `AssociateProject` and
`DisassociateProject` take a `models.PolicyGuardScopeAssociate`; `CreateRule` takes a
`models.PolicyGuardRuleCreate`; `AssociateProject` and `CreateRule` return the
`*models.TaskResultPolicyGuardScopeRead` of the task that applies the rules of the scope, and take
a `*permit.TaskOptions`, whose `Wait` asks the API to wait for the task. `ListRules` returns a
`*permit.Page[models.PolicyGuardRuleRead]`, and `AllRules` reads every page; `DeleteRule` takes a
`models.PolicyGuardRuleItem`. Each call needs an organization-level API key, and no scope of the
client.

<a id="M-access-requests-1"></a>
### M-access-requests-1: Client.AccessRequests is new: v1 had no call of the access requests

- v1: no call of the access requests, neither in `pkg/api` nor in the generated client of
  `pkg/openapi`
- v2: `permit.AccessRequestsService`

v1.3.0 had no method for the access requests of an environment, and its generated client had no
service or model for their routes either. v2's `AccessRequests` field of the client,
`client.AccessRequests`, files, lists, reads, approves, denies and cancels the access requests of
the environment of the client's scope, and asks to change the role of a pending one as its
reviewer, which the API refuses with 403 at the time of this release. The API marks these routes
as early access (EAP), and may change them before they are generally available. Each method
takes a `context.Context` first, then a `permit.ElementsUser`, which names the config of Permit
Elements that the requests are filed through, the user that the call acts as, and the user's
tenant, each by its key or its ID, and then the ID of the request, where it acts on one.
`Create` takes a `models.AccessRequestUserCreate` and returns a
`*models.AccessRequestRead`; `Get` returns one; `List` returns a
`*permit.Page[models.AccessRequestList]`, and `All` reads every page; `Approve` and
`UpdateReviewer` take a `models.AccessRequestReview`, and `Deny` a `models.AccessRequestReviewDeny`.
Each call acts on the environment of the client's scope, with an environment-level API key, or
with a key of a wider level and `permit.WithScope`. The calls that the user of a login of Permit
Elements makes with the token of the login are those of `client.Elements`, as
[M-elements-5](#M-elements-5) says.

<a id="M-authzen-1"></a>
### M-authzen-1: Client.AuthZEN is new: v1 had no call of the AuthZEN API

- v1: no call of the AuthZEN API, neither in `pkg/api` nor in the generated client of
  `pkg/openapi`
- v2: `permit.AuthZENService`

v1.3.0 had no method for the AuthZEN API of the PDP, the Authorization API 1.0 of the OpenID
AuthZEN working group, and its generated client had no service or model for its routes either.
v2's `AuthZEN` field of the client, `client.AuthZEN`, asks the PDP at the PDP URL for the
decision of one evaluation, `Evaluation`, and of a batch, `Evaluations`; searches the subjects,
the resources and the actions that the policy allows, one page at a time with `SearchSubjects`,
`SearchResources` and `SearchActions`, or every page with `SearchSubjectsAll`,
`SearchResourcesAll` and `SearchActionsAll`; and reads the metadata of the API, `Metadata`. Each
method takes a `context.Context` first, then its request, such as a
`permit.AuthZENEvaluationRequest`, and needs an environment-level API key, but for `Metadata` of
the cloud PDP, which needs none. The PDP container and the cloud PDP both serve each route. The
SDK sends each request as it is given, without the client's default tenant: the tenant of a
resource is its property `tenant`. What the two PDPs answer to the searches at the time of this
release is in the README's section on the AuthZEN API.

<a id="M-user-invites-1"></a>
### M-user-invites-1: Client.UserInvites is new: v1 had no call of the user invites

- v1: no call of the user invites, neither in `pkg/api` nor in the generated client of
  `pkg/openapi`
- v2: `permit.UserInvitesService`

v1.3.0 had no method for the user invites of an environment, and its generated client had no
service or model for their routes either. v2's `UserInvites` field of the client,
`client.UserInvites`, lists, reads, creates, changes, approves and deletes the user invites of the
environment of the client's scope. Each method takes a `context.Context` first, then the ID of the
invite, `userInviteID`, where it acts on one, which it sends as it is, as one segment of the path,
escaped. `Create` takes a `models.ElementsUserInviteCreate` and returns a
`*models.ElementsUserInviteRead`; `Get` returns one; `Update` takes a
`models.ElementsUserInviteUpdate` and sends each of its fields, as the spec requires each, but a
`Key`, a `FirstName`, a `LastName` or a `ResourceInstanceID` that is unset. `ResourceInstanceID`,
of a create and of an update, is a `models.Optional[string]`: `models.Some(id)` sends the ID, and
`models.Null[string]()` sends null for an invite without a resource instance, which the API
takes, and answers without an ID; a `models.ElementsUserInviteRead` holds an empty
`ResourceInstanceID` then. `Key`, `FirstName` and `LastName`, of a create and of an update, are
each a `models.Optional[string]` too: `models.Some(v)` sends the value, and
`models.Null[string]()` sends null for an invite without a key or a name, whose
`models.ElementsUserInviteRead` holds the field empty; the API refuses an empty key. An invite
without a key is approved in Permit Elements with a token whose verified email is the invite's.
On both `Create` and `Update`, unset leaves each of the four fields out, though the spec requires
it, so set it with `models.Some` or `models.Null`. `List` takes a
`*permit.UserInvitesListOptions` and returns a `*permit.Page[models.ElementsUserInviteRead]`,
and `All` reads every page; `Approve` takes a `models.ElementsUserInviteApprove` and returns the
`*models.UserRead` of the API's reply. `Delete`
returns nil when the API answers 404, as the invite is gone already. The routes start with
`/v2/facts/`, but a client with `WithFactsViaPDP` sends them to the API too, and never to the PDP.

<a id="M-elements-1"></a>
### M-elements-1: Elements.LoginAs becomes Client.Elements.LoginAs, without a lookup of the scope

- v1: `api.Elements`
- v1: `api.Elements.LoginAs`
- v1: `api.NewElementsApi`
- v1: `openapi.AuthenticationApiService.ElementsLoginAs`
- v2: `permit.ElementsService.LoginAs`

Call `client.Elements.LoginAs(ctx, login)` in place of `client.Api.Elements.LoginAs(ctx, login)`;
`permit.New` builds the service, so nothing takes the place of `api.NewElementsApi`, nor of the
generated `AuthenticationApiService.ElementsLoginAs` of `pkg/openapi`. Build the login as a struct
literal, such as `models.UserLoginRequestInput{UserID: "alice", TenantID: "tenant-a"}`, in place
of `models.NewUserLoginRequestInput`; `UserID` and `TenantID` take the place of `UserId` and
`TenantId`, and both are sent also when empty.

v1's `LoginAs` first looked up the scope of the API key, with `GET /v2/api-key/scope`, when the
client had no context, and then returned an error without sending the login when the context had
neither a project nor an environment, as for an organization-level API key without `SetContext`,
although the route names no project and no environment. v2 sends only the login,
`POST /v2/auth/elements_login_as`, reads none of `permit.WithScope`, and sends it to the API with
`permit.WithFactsViaPDP` too. It is sent with an environment-level API key: the API answers a key
of a wider level, or an environment-level key with read access only, with a 200 whose `Error` is
`Forbidden access` and whose `ErrorCode` is 403, which `LoginAs` returns with no error. It is sent
again only after a 429, as [M-wire-5](#M-wire-5) says, as the API may have logged the user in when
a request got no complete reply.

The reply is a `*models.EmbeddedLoginRequestOutput`. Its `Token`, `RedirectURL` and
`ElementBearerToken` are each a type that prints a marker in its place with `fmt`, `log/slog` and
`encoding/json`: call its `Value` method to read it, such as `login.RedirectURL.Value()` for the
URL to send the user's browser to. `ElementBearerToken` is new, as v1's model did not have it and
dropped it from the reply; `RedirectURL` takes the place of `RedirectUrl`. `Error` and `Extra` are
plain strings, and `ErrorCode` an `int`, each empty or 0 when the reply has none, in place of
pointers. The client keeps no login's token, bearer token or redirect URL: they are the user's
credentials, not the client's, so the set of credentials that the client keeps out of its errors
and log lines, such as its own API key, does not grow with logins. An error reply of `LoginAs`
has the three replaced in its body. A credential's `Value` that the application passes to another
call as plain data, such as the value of an attribute, is not replaced in that call's errors and
log lines.

`Content` of the reply, in early access, returns the body that the login route of an application
returns to Permit Elements for a login of a bearer token or of a header, the JSON object
`{"url": ...}` with the redirect URL, as the other Permit SDKs return it. The calls that act as
the user of the login, with its `ElementBearerToken`, are new, as [M-elements-5](#M-elements-5)
says.

<a id="M-elements-2"></a>
### M-elements-2: The Elements configs become Client.ElementsConfigs, in early access

- v1: `openapi.ElementsConfigsApiService.CreateElementsConfig`
- v1: `openapi.ElementsConfigsApiService.DeleteElementsConfig`
- v1: `openapi.ElementsConfigsApiService.GetElementsConfig`
- v1: `openapi.ElementsConfigsApiService.ListElementsConfigs`
- v1: `openapi.ElementsConfigsApiService.UpdateElementsConfig`
- v1: `models.PaginatedResultElementsConfigRead`
- v1: `models.Settings`
- v1: `models.WebhookCreate`
- v2: `permit.ElementsConfigsService`

These operations of the generated client of `pkg/openapi` create, list, read, change and delete
the configs of Permit Elements, the components of a user interface that an application embeds;
no method of v1's `pkg/api` called them. v2 sends them with `client.ElementsConfigs`. The API's
spec marks their routes as early access (EAP), so the API may change them before they are
generally available. `List` returns one page as a `*permit.Page[models.ElementsConfigRead]`, in
place of `models.PaginatedResultElementsConfigRead`, and `All` reads every page; `Get`, `Update`
and `Delete` take the key or the ID of a config, and `Delete` returns nil when the API answers
404. Each call acts on the environment of the client's scope, with an environment-level API key,
or with a key of a wider level and `permit.WithScope`.

The models of v1 of the same names, such as `models.ElementsConfigCreate`, are in v2's `models`
too, and hold values in place of pointers. The settings of a config are a `map[string]any` in
place of `models.Settings`, and the roles of each permission level a map keyed by
`models.ElementsPermissionLevel`. `models.WebhookCreateWithElements` takes the place of
`models.WebhookCreate`, and the bearer token of a webhook is a type that prints a marker in its
place with `fmt`, `log/slog` and `encoding/json`: `Create` and `Update` send its `Value`, and the
client keeps it out of its errors and log lines. `Create` sends `{}` for nil settings and for nil
roles, and `Update` always sends the roles, `{}` for nil, as the spec requires them. The runtime
of a config, which v1 did not call, needs the session of a user who logged in to Elements, and is
not in v2.

<a id="M-elements-3"></a>
### M-elements-3: The Elements permission levels of an environment are not in v2

- v1: `openapi.ElementsConfigsApiService.GetEnvConfig`
- v1: `openapi.ElementsConfigsApiService.UpdateElementsEnv`
- v1: `models.ElementsEnvRead`
- v1: `models.ElementsEnvUpdate`
- v2: not exposed in v2: dashboard or CLI helper

These operations of the generated client of `pkg/openapi` read and change which roles of an
environment hold each permission level of Permit Elements, with `GET` and
`PATCH /v2/elements/{proj_id}/{env_id}`, a route that the API's spec does not list; no method of
v1's `pkg/api` called them. Set the permission levels in the dashboard.

<a id="M-elements-4"></a>
### M-elements-4: The Elements data routes of the generated client are not in v2

- v1: `openapi.ElementsDataApiService.*`
- v1: `models.ElementsRoleRead`
- v1: `models.ElementsUserCreate`
- v1: `models.ElementsUserRoleCreate`
- v1: `models.ElementsUserRoleRemove`
- v2: not exposed in v2: Elements back-end

These operations of the generated client of `pkg/openapi` list the users and the roles that an
Elements component shows, create and delete its users, assign and remove their roles, and set a
config active, under `/v2/elements/{proj_id}/{env_id}/config/{elements_config_id}/data/`; no
method of v1's `pkg/api` called them. They are the back end of the components, which call them
with the session of a user who logged in to Elements, and an API key cannot call them. Manage the
users and their roles with `client.Users` and `client.RoleAssignments`, and log a user in to
Elements with `client.Elements.LoginAs`, as [M-elements-1](#M-elements-1) says.

<a id="M-elements-5"></a>
### M-elements-5: The calls of a login of Permit Elements are new: v1 had none

- v1: no call of the access requests or of the operation approvals of a login of Permit
  Elements, neither in `pkg/api` nor in the generated client of `pkg/openapi`
- v2: `permit.ElementsSession`

v1.3.0 had no method that acts as the user of a login of Permit Elements, and its generated client
had no service or model for the routes of the access requests and of the operation approvals
under `/v2/elements/{proj_id}/{env_id}/config/{elements_config_id}/` either. v2's
`client.Elements` lists, reads, files, approves, denies and cancels them, and comments on a
pending one as its reviewer, as the components of Permit Elements and the `elements` calls of the
Python SDK do: `ListAccessRequests`, `GetAccessRequest`, `CreateAccessRequest`,
`ApproveAccessRequest`, `DenyAccessRequest`, `CancelAccessRequest`,
`UpdateAccessRequestReviewer`, and the same calls of the operation approvals, such as
`ListOperationApprovals`, with `AllAccessRequests` and `AllOperationApprovals` to read every page.
The API marks these routes as early access (EAP), and may change them before they are generally
available. Each method takes a `context.Context` first, then a `permit.ElementsSession`, which
names the config and holds the token of the login, such as the `ElementBearerToken` of the reply
of `client.Elements.LoginAs`, and then the ID of the request, where it acts on one. The call sends
the token in place of the API key, and the client keeps nothing of it: the call's errors and log
lines show a marker in its place. Each call acts on the environment of the client's scope, with an
environment-level API key, or with a key of a wider level and `permit.WithScope`.

<a id="M-auth-1"></a>
### M-auth-1: The login routes of the generated client are not in v2

- v1: `openapi.AuthenticationApiService.DevLogin`
- v1: `openapi.AuthenticationApiService.Login`
- v1: `openapi.AuthenticationApiService.LoginElements`
- v1: `openapi.AuthenticationApiService.LogoutGet`
- v1: `openapi.AuthenticationApiService.LogoutPost`
- v1: `openapi.AuthenticationApiService.Me`
- v1: `openapi.AuthenticationApiService.SwitchOrganization`
- v1: `models.Actor`
- v1: `models.AuthnMe*`
- v1: `models.DevLogin`
- v1: `models.InviteAttemptResult`
- v1: `models.LoginResult`
- v2: not exposed in v2: dashboard or CLI helper

These operations of the generated client of `pkg/openapi` log a person in to Permit and out of it,
switch the organization of the session and read who made the request, under `/v2/auth/`, for the
dashboard and the CLI; the API's spec does not list their routes, and no method of v1's `pkg/api`
called them. v2 calls the API with its API key, without a session. The models that only they send
or return, such as `models.LoginResult` and `models.AuthnMeRead`, are not in v2 either.
`Client.Scope` returns the project and the environment of the API key, and
`client.Elements.LoginAs` logs a user of your application in to Permit Elements, as
[M-elements-1](#M-elements-1) says.

<a id="M-organizations-1"></a>
### M-organizations-1: The organizations, their members and their invites are not in v2

- v1: `openapi.OrganizationsApiService.*`
- v1: `openapi.MembersApiService.*`
- v1: `models.Organization*`
- v1: `models.OrgMember*`
- v1: `models.IdentityRead`
- v1: `models.OnboardingStep`
- v1: `models.InviteCreate`
- v1: `models.InviteRead`
- v1: `models.InviteStatus`
- v1: `models.MultiInviteResult`
- v1: `models.FailedInvite`
- v2: not exposed in v2: account administration

These operations of the generated client of `pkg/openapi` create, list, read, change and delete
the organizations of Permit, list, read, change and remove their members, and invite people to an
organization; no method of v1's `pkg/api` called them. v2 leaves the administration of an account
to the dashboard and the CLI. `client.Projects` manages the projects of the organization of the API
key, and `client.APIKeys` its API keys. `client.UserInvites` invites the users of your application
to an environment, not members to an organization.

<a id="M-policy-repos-1"></a>
### M-policy-repos-1: The policy repositories of a project are not in v2

- v1: `openapi.PolicyGitRepositoriesApiService.*`
- v1: `models.PolicyRepoCreate`
- v1: `models.PolicyRepoRead`
- v1: `models.PolicyRepoStatus`
- v1: `models.SSHAuthData`
- v2: not exposed in v2: dashboard or CLI helper

These operations of the generated client of `pkg/openapi` connect a Git repository of policies to
a project, activate and disable it, and list, read and delete the repositories of the project,
under `/v2/projects/{proj_id}/repos`; no method of v1's `pkg/api` called them. A policy repository
is part of the setup of a project, which the dashboard, the CLI and Terraform do.

<a id="M-instructions-1"></a>
### M-instructions-1: The setup instructions of the generated client are not in v2

- v1: `openapi.InstructionsApiService.ListLanguageInstructions`
- v1: `models.LanguageInstructions`
- v1: `models.ProgrammingLanguage`
- v2: not exposed in v2: dashboard or CLI helper

`ListLanguageInstructions` of the generated client of `pkg/openapi` read the instructions to set
up an SDK of each programming language in an environment, for the dashboard, from
`GET /v2/{proj_id}/{env_id}/get_instructions`, a route that the API's spec does not list; no method
of v1's `pkg/api` called it.

<a id="M-stress-1"></a>
### M-stress-1: The stress routes of the generated client are not in v2

- v1: `openapi.DefaultApiService.*`
- v2: not exposed in v2

These operations of the generated client of `pkg/openapi`, such as `Dummy` and `DummyDb`, send
requests to routes under `/v2/stress/`, which the API's spec does not list; no method of v1's
`pkg/api` called them, and v2 has no counterpart.

## Wire behaviour

For the same call, v2 can send other requests than v1 did: it sends a request again after a 429,
and after a failure when that is safe ([M-wire-5](#M-wire-5)); names the SDK in the headers of
each request ([M-wire-4](#M-wire-4)); sends the facts to the PDP container under `/facts/` with
`permit.WithFactsViaPDP` ([M-facts-2](#M-facts-2)); sends the timeout of a wait for sync in
decimal seconds ([M-facts-7](#M-facts-7)); and reads each detailed list from its own route, in
place of the deprecated query parameter `detailed`
([M-role-assignments-8](#M-role-assignments-8), [M-resource-instances-9](#M-resource-instances-9),
[M-relationship-tuples-7](#M-relationship-tuples-7)). Check a proxy, a firewall rule, a log
filter or a test that matches the requests of v1.

<a id="M-wire-1"></a>
### M-wire-1: Request bodies keep `<`, `>` and `&` as they are

- v1: request bodies with `<`, `>` and `&` escaped as `\u003c`, `\u003e` and `\u0026`
- v2: request bodies with `<`, `>` and `&` as they are

v1 wrote request bodies with the escapes that `encoding/json` adds for HTML. v2 sends these
characters as they are. A JSON reader, such as the API, reads the same string either way: only
the bytes of the body differ, as a proxy or a test that compares them sees.

<a id="M-wire-2"></a>
### M-wire-2: Numbers in an attribute filter are written in digits

- v1: attribute filter values written with fmt's `%v`, such as `1.23456789125e+08` for 123456789.125
- v2: numbers written in digits, without an exponent, such as `123456789.125`

v1 wrote the values of attribute filters with fmt's `%v`, which writes a large or small `float64`
in e notation, such as `9.007199254740992e+15` for 2^53. v2 writes the shortest decimal that reads
back as the same `float64`, without an exponent, such as `9007199254740992`,
`0.30000000000000004` or `0.0000001`, and an integer as its decimal digits, such as
`9007199254740993`. The API compares the text of a number, and keeps the zeros at the end of its
fraction: for a number that was saved as `10.0`, as Python writes a float, pass the string, such as
`permit.AttributeEquals("seats", "10.0")`.

<a id="M-wire-3"></a>
### M-wire-3: An empty path parameter fails before the request

- v1: an empty key or ID sent as an empty segment of the path, such as
  `GET /v2/facts/{proj_id}/{env_id}/users/` for the get of a user
- v2: an error that matches `permit.ErrInvalidConfig`, and no request

The key or the ID of an object goes into the path of a request. v1 sent an empty one as an empty
segment, so the request reached another route or none, and the API answered for that route, such
as with 404. A get of the user with an empty key sent `GET /v2/facts/{proj_id}/{env_id}/users/`,
which the API answers with a redirect to `GET /v2/facts/{proj_id}/{env_id}/users`, the list of the
users, and v1 followed it. v2 fails the call with an error that matches `permit.ErrInvalidConfig`,
and sends nothing, when a path parameter is empty, and when it is `.` or `..`, which a server or a
proxy on the way may resolve as a step in the path.

<a id="M-wire-4"></a>
### M-wire-4: Requests name the SDK in their headers

- v1: the User-Agent `OpenAPI-Generator/1.0.0/go` on requests to the API and on facts requests sent through the PDP, and Go's default `Go-http-client/1.1` (`Go-http-client/2.0` over HTTP/2) on decision requests to the PDP
- v2: the User-Agent `permit-golang/<version> (<Go version>)`, with `X-Permit-SDK-Language: go` and `X-Permit-SDK-Version: <version>`, on every request

v2 sends the same headers to the API and to the PDP: a User-Agent that names the SDK, its version
and the version of Go that built the application, such as `permit-golang/2.0.0 (go1.27.1)`, and
the SDK's language and version in `X-Permit-SDK-Language` and `X-Permit-SDK-Version`, so the PDP
can tell the Go SDK's requests apart. A proxy, a firewall rule or a log filter that matches v1's
User-Agent must match the new one. Every request also carries `Accept: application/json`, and a
request with a body `Content-Type: application/json`.

<a id="M-wire-5"></a>
### M-wire-5: A request is sent again after a 429, and after a failure when it is safe to repeat

- v1: each request sent once, so a 429, a 5xx reply or a failed connection was the result of the call
- v2: a request sent again after a 429, and after a 500, 502, 503 or 504 reply or a failed connection when sending it twice does what sending it once does; `permit.WithRetry` sets how many times

v1 sent each request once. v2 sends a request again, up to 3 times by default:

- after a reply with status 429, to any operation except one whose documentation says that it is
  sent once, as the server did not act on the request. It waits for what the reply's
  `Retry-After` header asks, in seconds or as an HTTP-date; a `Retry-After` of more than 60
  seconds, or one that would pass the call's deadline, ends the call at once with the 429, which
  matches `permit.ErrRateLimited`;
- after a reply with status 500, 502, 503 or 504, or a request that got no complete reply, only
  to an operation that does the same when it is sent twice, such as a GET, a DELETE or the
  assignment of a role. Another operation, such as the create of a user, is not sent again after
  these replies; only a 429 makes the client send it again;
- after a reply with status 409, only to an operation that does the same when it is sent twice,
  once the call has sent its request again: the API can answer it when an earlier attempt did the
  work or is still at work on it. After a 409 to its first attempt, only `Users.Sync` sends its
  request again: the API answers it when a concurrent sync created the user first, without a change.

Without a `Retry-After` header, the wait before a retry is random: up to 200 milliseconds before
the first, and up to twice as long before each later one, up to 5 seconds. The timeout of a call,
`permit.WithTimeout`, covers every attempt and every wait, and a call never waits past it: it
returns the error of its last attempt at once instead. A server, a proxy or a log that counts
requests sees each attempt, and the client writes a Debug line for each. To send each request
once, as v1 did, pass `permit.WithRetry(permit.RetryPolicy{})`.

<a id="M-wire-6"></a>
### M-wire-6: A path parameter that no escaping keeps in one segment fails before the request

- v1: a key or an ID that holds a `/`, a `?`, a `#`, a `%`, a backslash or an ASCII control character sent escaped in the path, such as `GET /v2/facts/{proj_id}/{env_id}/users/a%2Fb` for the get of the user `a/b`
- v2: an error that matches `permit.ErrInvalidConfig`, with the rule `path.segment.unsendable`, and no request

v1 escaped each key or ID in the path of a request, such as `a%2Fb` for `a/b`, but no escaping
keeps such a value in one segment through every server on the way, so the request may not name
the object that the call meant. v2 fails the call with an error that matches
`permit.ErrInvalidConfig`, and sends nothing, when a path parameter holds a `/`, a `?`, a `#`, a
`%`, a backslash or an ASCII control character, U+0000 to U+001F or U+007F. Pass a key or an ID
as the API returns it, not percent-encoded: v2 escapes the other characters, such as a space or
an `é`, and sends `:`, `@` and `+` as they are.

<a id="M-scope-4"></a>
### M-scope-4: The scope of the API key is looked up only for a call that needs it

- v1: one `GET /v2/api-key/scope` request before the first API call of a client, whatever it acts on, and one from each `SetContext`
- v2: one `GET /v2/api-key/scope` request for each client, before the first call that acts on a project or an environment, or from `Client.Scope`; none with `permit.WithScope`

v1 looked up the scope of the API key before the first call of a client, whatever the call acted
on, and again in each `SetContext`, which checked the scope it was given against it. v2 looks it
up only for a call that acts on a project or an environment, or for `Client.Scope`, and never
when `permit.WithScope` gives the scope. The calls that need the scope while the lookup runs wait
for it, and the client keeps the scope of the first lookup that succeeds for its life; a lookup
that fails is not kept, so the next call that needs the scope sends it again. The lookup follows
`permit.WithRetry` and `permit.WithTimeout`. A call whose context ends while it waits for the
lookup returns at once, and the lookup goes on for the other calls that wait for it.

<a id="M-facts-2"></a>
### M-facts-2: Facts go to the PDP container with WithFactsViaPDP

- v1: facts requests sent to the same place with or without `WithProxyFactsViaPDP(true)`: from v1.2.8 on, to the Permit API at `/v2/facts/{proj_id}/{env_id}/...`
- v2: facts requests sent to the PDP container at `/facts/...` with `permit.WithFactsViaPDP()`, and to the Permit API without it
- Bug fix: could never work before

In v1, `WithProxyFactsViaPDP(true)` did not change where the facts requests went: from v1.2.8 on,
each went to the Permit API, so the PDP container never saw them, and v1.2.7 and earlier sent
them to the PDP URL with or without the option. With `permit.WithFactsViaPDP()`, v2 sends the
calls of users, tenants and the users in them, role assignments, resource instances and
relationship tuples, one at a time and in bulk, to the PDP URL under `/facts/`, without the
project and the environment: the container acts on the environment of its own API key, and the
client sends no request for the scope of its API key for these calls. The calls of set rules,
user invites and proxy configs, which the facts API also serves, go to the Permit API as before.

Only the PDP container serves `/facts/`. The cloud PDP answers each of these calls with 404 and an
empty body, which the call returns as an error that matches `permit.ErrContainerPDPOnly`, and
`permit.New` logs a warning when the option is given with the URL of the cloud PDP.

<a id="M-facts-7"></a>
### M-facts-7: WaitForSync sends its timeout in decimal seconds

- v1: the header `X-Wait-Timeout` in whole seconds up to v1.2.8, such as `0` for 500 milliseconds, and in decimal seconds from v1.3.0
- v2: the header `X-Wait-Timeout` in decimal seconds, such as `0.5` for 500 milliseconds

A call through the copy that the `WaitForSync` method of a service returns sends its timeout to
the PDP container in `X-Wait-Timeout`, in seconds. v1.2.8 and earlier cut the timeout to whole
seconds, so a timeout under one second was sent as `0`, and 1.5 seconds as `1`. v1.3.0 sends
decimal seconds, and so does v2, with every digit of the `time.Duration`, such as `0.5`, `1.5` or
`10`. v2 sends a timeout less than zero as `-1`, which sets no limit on the wait, though the
container limits the call, as [M-facts-5](#M-facts-5) says; v1 sent it as a negative number of
seconds, such as `-1.5`, which the container reads the same way. `permit.WithWaitForSync` sends its
timeout in the same form.

<a id="M-checks-14"></a>
### M-checks-14: BulkCheck sends one request for all its checks

- v1: one `POST /allowed/bulk` request for each tenant of the checks, one after another
- v2: one `POST /allowed/bulk` request for all the checks, in their order

v1 sent the checks of `BulkCheck` in a request for each tenant of their resources. v2 sends all
the checks in one request, whatever their tenants, in the order of the slice, and the PDP answers
each in that order; `FilterObjects` does the same with the checks of its values. A proxy or a log
that counts requests sees one request for a call.

<a id="M-checks-22"></a>
### M-checks-22: UserPermissions sends the context and each filter it is given

- v1: a `POST /user-permissions` request with the user and the tenants only from `GetUserPermissions`, and with an empty filter or an empty context left out of the body
- v2: a `POST /user-permissions` request with the user, each filter and the context that the call is given; no request for a filter without keys

v1's `GetUserPermissions` sent no context, resources or resource types, so a policy that reads the
context saw none; `GetUserPermissionsWithOptions` sent them, so for its callers only the rule for a
filter without keys changes. v2 sends the context of `permit.WithDecisionContext`, with values of
any JSON type, and the keys of `permit.WithTenants`, `permit.WithResources` and
`permit.WithResourceTypes`, in `context`, `tenants`, `resources` and `resource_types`. It sends no
request for a filter without keys, which v1 left out of the body, as [M-checks-16](#M-checks-16)
says.

<a id="M-checks-25"></a>
### M-checks-25: AllTenantsCheck sends the context it is given

- v1: a `POST /allowed/all-tenants` request without a context from `permit.Client.AllTenantsCheck`, and with a context of strings from `enforcement.PermitEnforcer.AllTenantsCheck`
- v2: a `POST /allowed/all-tenants` request with the context of `permit.WithDecisionContext`, with values of any JSON type

v1's `permit.Client.AllTenantsCheck` sent no context, so a policy that reads the context saw none.
v2 sends the context of `permit.WithDecisionContext` in `context`, with values of any JSON type,
such as numbers, booleans and nested objects, and leaves out a nil or empty one, as a check does.
The rest of the body is that of `Client.Check`: a resource without a tenant is sent with the
client's default tenant, as [M-checks-26](#M-checks-26) says.

<a id="M-users-9"></a>
### M-users-9: Sync sends one PUT in place of a read and a PATCH or a POST

- v1: a `GET` of the user, then a `PATCH` of the fields that were set, or a `POST` of a new user when the error of the read said NotFound
- v2: one `PUT /v2/facts/{proj_id}/{env_id}/users/{user_id}` of the fields that are set

v1's `SyncUser` read the user first, and told a user that does not exist from any other error by the
text of the error. When the user existed, it sent a `PATCH` of the email and the names that were not
empty, and of the attributes when they were not nil, an empty map as `{}`, so the user kept the
fields that were left out; when it did not, it sent a `POST`, which failed with 409 when another
call created the user between the read and the create. v2's `Sync` sends one `PUT` of the user,
which creates or updates it in one request: it reads nothing first, and two syncs of the same new
user at once each send their own `PUT`, with no read between. When both `PUT`s find no user, the
API creates the user for one and answers the other with 409 without a change; that `Sync` sends
its `PUT` again, which updates the user that the other created. The API keeps the email, the names
and the attributes that the user leaves out, as [M-users-5](#M-users-5) says. With
`permit.WithFactsViaPDP()`, the `PUT` goes to the PDP container, `PUT /facts/users/{user_id}`, which
can wait for sync, as [M-users-8](#M-users-8) says.

<a id="M-role-assignments-8"></a>
### M-role-assignments-8: ListDetailed reads the detailed list in place of the deprecated parameter detailed

- v1: a `GET /v2/facts/{proj_id}/{env_id}/role_assignments` request with the query parameter `detailed=true`
- v2: a `GET /v2/facts/{proj_id}/{env_id}/role_assignments/detailed` request, without `detailed`

v1's `ListDetailed` asked the list of the role assignments for the details with `detailed=true`, a
query parameter that the API's spec marks deprecated. v2's `ListDetailed` and `AllDetailed` send
the route of the detailed list, whose reply is the paginated object, so the page holds its counts.
No call of the role assignments sends `detailed`, `include_total_count` or `return_deleted`. With
`permit.WithFactsViaPDP()`, the request goes to the PDP container,
`GET /facts/role_assignments/detailed`, which sends it on to the API without waiting.

<a id="M-resource-instances-9"></a>
### M-resource-instances-9: ListDetailed sends the detailed route, without detailed=true

- v1: a `GET /v2/facts/{proj_id}/{env_id}/resource_instances` request with `detailed=true` from `ListDetailed`
- v2: a `GET /v2/facts/{proj_id}/{env_id}/resource_instances/detailed` request, and no `detailed` parameter from any call

v1's `ListDetailed` sent the route of the list with the query parameter `detailed=true`, which the
API's spec marks deprecated. v2's `ListDetailed` and `AllDetailed` send the route of the detailed
list, whose reply holds the relationships of each instance, as
[M-resource-instances-3](#M-resource-instances-3) says, and no call sends `detailed`. With
`permit.WithFactsViaPDP()`, the request goes to the PDP container,
`GET /facts/resource_instances/detailed`, which sends it on to the API.

<a id="M-relationship-tuples-7"></a>
### M-relationship-tuples-7: ListDetailed reads the detailed list in place of the deprecated parameter detailed

- v1: a `GET /v2/facts/{proj_id}/{env_id}/relationship_tuples` request with the query parameter `detailed=true`
- v2: a `GET /v2/facts/{proj_id}/{env_id}/relationship_tuples/detailed` request, without `detailed`

v1's `ListDetailed` asked the list of the relationship tuples for the details with
`detailed=true`, a query parameter that the API's spec marks deprecated. v2's `ListDetailed` and
`AllDetailed` send the route of the detailed list, whose reply is the paginated object, so the
page holds its counts. No call of the relationship tuples sends `detailed` or
`include_total_count`. With `permit.WithFactsViaPDP()`, the request goes to the PDP container,
`GET /facts/relationship_tuples/detailed`, which sends it on to the API without waiting.

## Kept on purpose

v2 makes these choices on purpose, although a new major version could have made others:

- The name of the package: v2's root package is `permit`, as v1's `pkg/permit` was, so code that
  refers to `permit.` keeps its qualifier.
- No interfaces: v2 declares no interface for its client or its services, as
  [M-client-10](#M-client-10) says. To replace them in your tests, declare an interface in your
  own code with the methods that you call.
- No raw requests: v2 has no method that sends a request that you build, such as a `Do` method of
  the client. Each call of the API or the PDP that v2 covers is a method with typed arguments; for
  a route that it does not cover, send the request with `net/http`.
- `Client.AllTenantsCheck`, although only the PDP container serves its route: with the cloud PDP,
  it returns an error that matches `permit.ErrContainerPDPOnly` after one request, as
  [M-checks-23](#M-checks-23) says.
- The proxy configs of v1, as `client.ProxyConfigs`, whose credentials print a marker in their
  place, as [M-proxy-configs-1](#M-proxy-configs-1) says.
- Identifiers as they are given: v2 sends a key or an ID as one segment of the path, escaped, and
  does not check its form, such as whether it is a UUID, so a method that takes the key of an
  object takes its ID too. An empty one, `.` and `..` fail before any request, as
  [M-wire-3](#M-wire-3) says, and so does one with a character that no escaping keeps in one
  segment, as [M-wire-6](#M-wire-6) says.
- The attribute filters of the tenants, the roles and the actions of a resource:
  `permit.TenantsListOptions`, `permit.RolesListOptions` and `permit.ResourceActionsListOptions`
  send each as the query parameter `attr_<name>`, as v1's `ListByAttributes` did, although the
  API's spec does not list these parameters: the API applies them. The action groups have no
  attribute filter, as v1 never sent theirs ([M-action-groups-4](#M-action-groups-4)).
- The default PDP URL, `http://localhost:7766`, a PDP container next to the application, as
  [M-client-5](#M-client-5) says.

## Appendix: v1 models types

Each type of v1's `pkg/models` and the v2 type or entry that replaces it.

<!-- apisurface:models:begin -->
<!-- apisurface -mode migration -write writes this table; do not edit it. -->

| v1 | v2 |
| --- | --- |
| `models.APIKeyCreate` | `models.APIKeyCreate` |
| `models.APIKeyOwnerType` | `models.APIKeyOwnerType` |
| `models.APIKeyRead` | `models.APIKeyRead` |
| `models.APIKeyScopeRead` | `models.APIKeyScopeRead` |
| `models.ActionBlockEditable` | `models.ActionBlockEditable` |
| `models.ActionBlockRead` | `models.ActionBlockRead` |
| `models.Actor` | not exposed in v2: dashboard or CLI helper ([M-auth-1](#M-auth-1)) |
| `models.AddRolePermissions` | `models.AddRolePermissions` |
| `models.AttributeBlockEditable` | `models.AttributeBlockEditable` |
| `models.AttributeBlockRead` | `models.AttributeBlockRead` |
| `models.AttributeType` | `models.AttributeType` |
| `models.Attributes` | `models.Attributes` |
| `models.AuthMechanism` | `models.AuthMechanism` |
| `models.AuthnMeAPIKeyRead` | not exposed in v2: dashboard or CLI helper ([M-auth-1](#M-auth-1)) |
| `models.AuthnMeMemberRead` | not exposed in v2: dashboard or CLI helper ([M-auth-1](#M-auth-1)) |
| `models.AuthnMeRead` | not exposed in v2: dashboard or CLI helper ([M-auth-1](#M-auth-1)) |
| `models.AuthnMeUserRead` | not exposed in v2: dashboard or CLI helper ([M-auth-1](#M-auth-1)) |
| `models.BulkRoleAssignmentReport` | `models.BulkRoleAssignmentReport` |
| `models.BulkRoleUnAssignmentReport` | `models.BulkRoleUnAssignmentReport` |
| `models.ConditionSetCreate` | `models.ConditionSetCreate` |
| `models.ConditionSetData` | not exposed in v2 ([M-models-4](#M-models-4)) |
| `models.ConditionSetRead` | `models.ConditionSetRead` |
| `models.ConditionSetRuleCreate` | `models.ConditionSetRuleCreate` |
| `models.ConditionSetRuleRead` | `models.ConditionSetRuleRead` |
| `models.ConditionSetRuleRemove` | `models.ConditionSetRuleRemove` |
| `models.ConditionSetType` | `models.ConditionSetType` |
| `models.ConditionSetUpdate` | `models.ConditionSetUpdate` |
| `models.CopyEnvironmentScopeRoles` | `models.EnvironmentCopy` ([M-environments-11](#M-environments-11)) |
| `models.DataSourceConfig` | not exposed in v2: operator route ([M-pdps-3](#M-pdps-3)) |
| `models.DataSourceEntry` | not exposed in v2: operator route ([M-pdps-3](#M-pdps-3)) |
| `models.DerivedRole` | not exposed in v2 ([M-models-4](#M-models-4)) |
| `models.DerivedRoleBlockEdit` | `models.DerivedRoleBlockEdit` |
| `models.DerivedRoleBlockRead` | `models.DerivedRoleBlockRead` |
| `models.DerivedRoleRule` | not exposed in v2 ([M-models-4](#M-models-4)) |
| `models.DerivedRoleRuleCreate` | `models.DerivedRoleRuleCreate` |
| `models.DerivedRoleRuleDelete` | `models.DerivedRoleRuleDelete` |
| `models.DerivedRoleRuleRead` | `models.DerivedRoleRuleRead` |
| `models.DevLogin` | not exposed in v2: dashboard or CLI helper ([M-auth-1](#M-auth-1)) |
| `models.ElementsConfigCreate` | `models.ElementsConfigCreate` |
| `models.ElementsConfigRead` | `models.ElementsConfigRead` |
| `models.ElementsConfigUpdate` | `models.ElementsConfigUpdate` |
| `models.ElementsEnvRead` | not exposed in v2: dashboard or CLI helper ([M-elements-3](#M-elements-3)) |
| `models.ElementsEnvUpdate` | not exposed in v2: dashboard or CLI helper ([M-elements-3](#M-elements-3)) |
| `models.ElementsPermissionLevel` | `models.ElementsPermissionLevel` |
| `models.ElementsRoleRead` | not exposed in v2: Elements back-end ([M-elements-4](#M-elements-4)) |
| `models.ElementsType` | `models.ElementsType` |
| `models.ElementsUserCreate` | not exposed in v2: Elements back-end ([M-elements-4](#M-elements-4)) |
| `models.ElementsUserRoleCreate` | not exposed in v2: Elements back-end ([M-elements-4](#M-elements-4)) |
| `models.ElementsUserRoleRemove` | not exposed in v2: Elements back-end ([M-elements-4](#M-elements-4)) |
| `models.EmbeddedLoginRequestOutput` | `models.EmbeddedLoginRequestOutput` |
| `models.EnvironmentCopy` | `models.EnvironmentCopy` |
| `models.EnvironmentCopyScope` | `models.EnvironmentCopyScope` |
| `models.EnvironmentCopyScopeFilters` | `models.EnvironmentCopyScopeFilters` |
| `models.EnvironmentCopyTarget` | `models.EnvironmentCopyTarget` |
| `models.EnvironmentCreate` | `models.EnvironmentCreate` ([M-environments-7](#M-environments-7)) |
| `models.EnvironmentRead` | `models.EnvironmentRead` |
| `models.EnvironmentStats` | `models.EnvironmentStats` |
| `models.EnvironmentUpdate` | `models.EnvironmentUpdate` ([M-environments-8](#M-environments-8)) |
| `models.FailedInvite` | not exposed in v2: account administration ([M-organizations-1](#M-organizations-1)) |
| `models.FullData` | not exposed in v2: operator route ([M-pdps-3](#M-pdps-3)) |
| `models.HTTPValidationError` | `permit.Error.Validation` ([M-errors-8](#M-errors-8)) |
| `models.IdentityRead` | not exposed in v2: account administration ([M-organizations-1](#M-organizations-1)) |
| `models.InviteAttemptResult` | not exposed in v2: dashboard or CLI helper ([M-auth-1](#M-auth-1)) |
| `models.InviteCreate` | not exposed in v2: account administration ([M-organizations-1](#M-organizations-1)) |
| `models.InviteRead` | not exposed in v2: account administration ([M-organizations-1](#M-organizations-1)) |
| `models.InviteStatus` | not exposed in v2: account administration ([M-organizations-1](#M-organizations-1)) |
| `models.Jwks` | `models.EnvironmentCopy` ([M-environments-11](#M-environments-11)) |
| `models.Labels` | `models.AuditLogModel` ([M-audit-logs-2](#M-audit-logs-2)) |
| `models.LanguageInstructions` | not exposed in v2: dashboard or CLI helper ([M-instructions-1](#M-instructions-1)) |
| `models.LocationInner` | `permit.Error.Validation` ([M-errors-8](#M-errors-8)) |
| `models.LoginResult` | not exposed in v2: dashboard or CLI helper ([M-auth-1](#M-auth-1)) |
| `models.MappedNullable` | not exposed in v2 ([M-models-3](#M-models-3)) |
| `models.MappingRule` | `models.MappingRule` |
| `models.MemberAccessLevel` | `models.MemberAccessLevel` |
| `models.MemberAccessObj` | `models.MemberAccessObj` |
| `models.Methods` | `models.Methods` |
| `models.MultiInviteResult` | not exposed in v2: account administration ([M-organizations-1](#M-organizations-1)) |
| `models.New` | `models.EnvironmentCopy` ([M-environments-11](#M-environments-11)) |
| `models.NullableAPIKeyCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableAPIKeyOwnerType` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableAPIKeyRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableAPIKeyScopeRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableActionBlockEditable` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableActionBlockRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableActor` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableAddRolePermissions` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableAttributeBlockEditable` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableAttributeBlockRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableAttributeType` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableAttributes` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableAuthMechanism` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableAuthnMeAPIKeyRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableAuthnMeMemberRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableAuthnMeRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableAuthnMeUserRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableBool` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableBulkRoleAssignmentReport` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableBulkRoleUnAssignmentReport` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableConditionSetCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableConditionSetData` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableConditionSetRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableConditionSetRuleCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableConditionSetRuleRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableConditionSetRuleRemove` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableConditionSetType` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableConditionSetUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableCopyEnvironmentScopeRoles` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableDataSourceConfig` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableDataSourceEntry` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableDerivedRole` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableDerivedRoleBlockEdit` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableDerivedRoleBlockRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableDerivedRoleRule` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableDerivedRoleRuleCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableDerivedRoleRuleDelete` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableDerivedRoleRuleRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableDevLogin` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableElementsConfigCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableElementsConfigRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableElementsConfigUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableElementsEnvRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableElementsEnvUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableElementsPermissionLevel` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableElementsRoleRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableElementsType` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableElementsUserCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableElementsUserRoleCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableElementsUserRoleRemove` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableEmbeddedLoginRequestOutput` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableEnvironmentCopy` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableEnvironmentCopyScope` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableEnvironmentCopyScopeFilters` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableEnvironmentCopyTarget` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableEnvironmentCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableEnvironmentRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableEnvironmentStats` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableEnvironmentUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableFailedInvite` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableFloat32` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableFloat64` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableFullData` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableHTTPValidationError` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableIdentityRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableInt` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableInt32` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableInt64` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableInviteAttemptResult` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableInviteCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableInviteRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableInviteStatus` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableJwks` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableLabels` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableLanguageInstructions` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableLocationInner` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableLoginResult` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableMappingRule` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableMemberAccessLevel` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableMemberAccessObj` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableMethods` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableMultiInviteResult` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableNew` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableOPADecisionLog` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableOPALClient` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableOnboardingStep` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableOrgMemberRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableOrgMemberUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableOrganizationCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableOrganizationRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableOrganizationReadWithAPIKey` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableOrganizationUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePDPConfigRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePDPContext` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePDPState` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePDPStateUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePaginatedResultAPIKeyRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePaginatedResultConditionSetRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePaginatedResultElementsConfigRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePaginatedResultOPADecisionLog` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePaginatedResultRelationRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePaginatedResultResourceRoleRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePaginatedResultUserRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableParentId` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePdp` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePdpValues` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePermissionLevelRoleRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePermitBackendSchemasSchemaDerivedRoleRuleDerivationSettings` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePermitBackendSchemasSchemaOpalDataDerivationSettings` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePolicyRepoCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePolicyRepoRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullablePolicyRepoStatus` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableProgrammingLanguage` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableProjectCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableProjectRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableProjectUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableProxyConfigCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableProxyConfigRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableProxyConfigUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRelationBlockRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRelationCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRelationRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRelationshipTupleBlockRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRelationshipTupleCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRelationshipTupleCreateBulkOperation` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRelationshipTupleDelete` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRelationshipTupleDeleteBulkOperation` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRelationshipTupleObj` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRelationshipTupleRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRemoteConfig` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRemoveRolePermissions` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceActionCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceActionGroupCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceActionGroupRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceActionRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceActionUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceAttributeCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceAttributeRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceAttributeUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceId` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceInstanceBlockRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceInstanceCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceInstanceRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceInstanceUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceReplace` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceRoleCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceRoleList` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceRoleRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceRoleUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceSets` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResourceUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResources` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResponseListConditionSetsV2SchemaProjIdEnvIdConditionSetsGet` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableResponseListRoleAssignmentsV2FactsProjIdEnvIdRoleAssignmentsGet` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRoleAssignmentCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRoleAssignmentDetailedRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRoleAssignmentRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRoleAssignmentRemove` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRoleAssignmentResourceInstance` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRoleAssignmentRole` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRoleAssignmentTenant` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRoleAssignmentUser` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRoleBlock` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRoleCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRoleData` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRoleRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRoleUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableRoles` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableSSHAuthData` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableScope` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableSettings` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableStatistics` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableString` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableStrippedRelationBlockRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableTargetEnv` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableTenantBlockRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableTenantCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableTenantRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableTenantUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableTime` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableUserCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableUserData` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableUserLoginRequestInput` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableUserRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableUserRole` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableUserRoleCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableUserRoleRemove` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableUserSets` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableUserUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableValidationError` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableWebhookCreate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableWebhookRead` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.NullableWebhookUpdate` | `models.Optional` ([M-models-2](#M-models-2)) |
| `models.OPADecisionLog` | `models.AuditLogModel` ([M-audit-logs-2](#M-audit-logs-2)) |
| `models.OPALClient` | not exposed in v2: operator route ([M-pdps-2](#M-pdps-2)) |
| `models.OnboardingStep` | not exposed in v2: account administration ([M-organizations-1](#M-organizations-1)) |
| `models.OrgMemberRead` | not exposed in v2: account administration ([M-organizations-1](#M-organizations-1)) |
| `models.OrgMemberUpdate` | not exposed in v2: account administration ([M-organizations-1](#M-organizations-1)) |
| `models.OrganizationCreate` | not exposed in v2: account administration ([M-organizations-1](#M-organizations-1)) |
| `models.OrganizationRead` | not exposed in v2: account administration ([M-organizations-1](#M-organizations-1)) |
| `models.OrganizationReadWithAPIKey` | not exposed in v2: account administration ([M-organizations-1](#M-organizations-1)) |
| `models.OrganizationUpdate` | not exposed in v2: account administration ([M-organizations-1](#M-organizations-1)) |
| `models.PDPConfigRead` | `models.PDPConfigRead` |
| `models.PDPContext` | not exposed in v2: operator route ([M-pdps-2](#M-pdps-2)) |
| `models.PDPState` | not exposed in v2: operator route ([M-pdps-2](#M-pdps-2)) |
| `models.PDPStateUpdate` | not exposed in v2: operator route ([M-pdps-2](#M-pdps-2)) |
| `models.PaginatedResultAPIKeyRead` | `permit.Page` ([M-lists-2](#M-lists-2)) |
| `models.PaginatedResultConditionSetRead` | `permit.Page` ([M-lists-2](#M-lists-2)) |
| `models.PaginatedResultElementsConfigRead` | `permit.ElementsConfigsService` ([M-elements-2](#M-elements-2)) |
| `models.PaginatedResultOPADecisionLog` | `models.AuditLogModel` ([M-audit-logs-2](#M-audit-logs-2)) |
| `models.PaginatedResultRelationRead` | `permit.Page` ([M-lists-2](#M-lists-2)) |
| `models.PaginatedResultResourceRoleRead` | `models.ResourceRoleList` ([M-resource-roles-12](#M-resource-roles-12)) |
| `models.PaginatedResultUserRead` | `permit.Page` ([M-lists-2](#M-lists-2)) |
| `models.ParentId` | `models.ConditionSetRead.ResourceID`, `models.ConditionSetRead.ParentID` and the same strings of the other condition set models ([M-condition-sets-9](#M-condition-sets-9)) |
| `models.Pdp` | not exposed in v2: operator route ([M-pdps-2](#M-pdps-2)) |
| `models.PdpValues` | not exposed in v2 ([M-models-4](#M-models-4)) |
| `models.PermissionLevelRoleRead` | `models.PermissionLevelRoleRead` |
| `models.PermitBackendSchemasSchemaDerivedRoleRuleDerivationSettings` | `models.DerivationSettings` ([M-implicit-grants-5](#M-implicit-grants-5)) |
| `models.PermitBackendSchemasSchemaOpalDataDerivationSettings` | not exposed in v2 ([M-models-4](#M-models-4)) |
| `models.PolicyRepoCreate` | not exposed in v2: dashboard or CLI helper ([M-policy-repos-1](#M-policy-repos-1)) |
| `models.PolicyRepoRead` | not exposed in v2: dashboard or CLI helper ([M-policy-repos-1](#M-policy-repos-1)) |
| `models.PolicyRepoStatus` | not exposed in v2: dashboard or CLI helper ([M-policy-repos-1](#M-policy-repos-1)) |
| `models.ProgrammingLanguage` | not exposed in v2: dashboard or CLI helper ([M-instructions-1](#M-instructions-1)) |
| `models.ProjectCreate` | `models.ProjectCreate` |
| `models.ProjectRead` | `models.ProjectRead` |
| `models.ProjectUpdate` | `models.ProjectUpdate` |
| `models.ProxyConfigCreate` | `models.ProxyConfigCreate` |
| `models.ProxyConfigRead` | `models.ProxyConfigRead` |
| `models.ProxyConfigUpdate` | `models.ProxyConfigUpdate` |
| `models.RelationBlockRead` | `models.RelationBlockRead` |
| `models.RelationCreate` | `models.RelationCreate` |
| `models.RelationRead` | `models.RelationRead` |
| `models.RelationshipTupleBlockRead` | `models.RelationshipTupleBlockRead` |
| `models.RelationshipTupleCreate` | `models.RelationshipTupleCreate` |
| `models.RelationshipTupleCreateBulkOperation` | `models.RelationshipTupleCreateBulkOperation` |
| `models.RelationshipTupleDelete` | `models.RelationshipTupleDelete` |
| `models.RelationshipTupleDeleteBulkOperation` | `models.RelationshipTupleDeleteBulkOperation` |
| `models.RelationshipTupleObj` | not exposed in v2 ([M-models-4](#M-models-4)) |
| `models.RelationshipTupleRead` | `models.RelationshipTupleRead` |
| `models.RemoteConfig` | not exposed in v2: operator route ([M-pdps-2](#M-pdps-2)) |
| `models.RemoveRolePermissions` | `models.RemoveRolePermissions` |
| `models.ResourceActionCreate` | `models.ResourceActionCreate` |
| `models.ResourceActionGroupCreate` | `models.ResourceActionGroupCreate` |
| `models.ResourceActionGroupRead` | `models.ResourceActionGroupRead` |
| `models.ResourceActionRead` | `models.ResourceActionRead` |
| `models.ResourceActionUpdate` | `models.ResourceActionUpdate` |
| `models.ResourceAttributeCreate` | `models.ResourceAttributeCreate` |
| `models.ResourceAttributeRead` | `models.ResourceAttributeRead` |
| `models.ResourceAttributeUpdate` | `models.ResourceAttributeUpdate` |
| `models.ResourceCreate` | `models.ResourceCreate` |
| `models.ResourceId` | `models.ConditionSetRead.ResourceID`, `models.ConditionSetRead.ParentID` and the same strings of the other condition set models ([M-condition-sets-9](#M-condition-sets-9)) |
| `models.ResourceInstanceBlockRead` | `models.ResourceInstanceBlockRead` |
| `models.ResourceInstanceCreate` | `models.ResourceInstanceCreate` |
| `models.ResourceInstanceRead` | `models.ResourceInstanceRead` |
| `models.ResourceInstanceUpdate` | `models.ResourceInstanceUpdate` |
| `models.ResourceRead` | `models.ResourceRead` |
| `models.ResourceReplace` | `models.ResourceReplace` |
| `models.ResourceRoleCreate` | `models.ResourceRoleCreate` |
| `models.ResourceRoleList` | `models.ResourceRoleList` |
| `models.ResourceRoleRead` | `models.ResourceRoleRead` |
| `models.ResourceRoleUpdate` | `models.ResourceRoleUpdate` |
| `models.ResourceSets` | `models.EnvironmentCopy` ([M-environments-11](#M-environments-11)) |
| `models.ResourceUpdate` | `models.ResourceUpdate` |
| `models.Resources` | `models.EnvironmentCopy` ([M-environments-11](#M-environments-11)) |
| `models.ResponseListConditionSetsV2SchemaProjIdEnvIdConditionSetsGet` | `permit.Page` ([M-lists-2](#M-lists-2)) |
| `models.ResponseListRoleAssignmentsV2FactsProjIdEnvIdRoleAssignmentsGet` | `permit.Page` ([M-lists-2](#M-lists-2)) |
| `models.RoleAssignmentCreate` | `models.RoleAssignmentCreate` |
| `models.RoleAssignmentDetailedRead` | `models.RoleAssignmentDetailedRead` |
| `models.RoleAssignmentRead` | `models.RoleAssignmentRead` |
| `models.RoleAssignmentRemove` | `models.RoleAssignmentRemove` |
| `models.RoleAssignmentResourceInstance` | `models.RoleAssignmentResourceInstance` |
| `models.RoleAssignmentRole` | `models.RoleAssignmentRole` |
| `models.RoleAssignmentTenant` | `models.RoleAssignmentTenant` |
| `models.RoleAssignmentUser` | `models.RoleAssignmentUser` |
| `models.RoleBlock` | not exposed in v2 ([M-models-4](#M-models-4)) |
| `models.RoleCreate` | `models.RoleCreate` |
| `models.RoleData` | not exposed in v2: operator route ([M-pdps-3](#M-pdps-3)) |
| `models.RoleRead` | `models.RoleRead` |
| `models.RoleUpdate` | `models.RoleUpdate` |
| `models.Roles` | `models.ResourceRoleList` ([M-resource-roles-12](#M-resource-roles-12)) |
| `models.SSHAuthData` | not exposed in v2: dashboard or CLI helper ([M-policy-repos-1](#M-policy-repos-1)) |
| `models.Scope` | `models.EnvironmentCopy` ([M-environments-11](#M-environments-11)) |
| `models.Settings` | `permit.ElementsConfigsService` ([M-elements-2](#M-elements-2)) |
| `models.Statistics` | `models.EnvironmentStatistics` ([M-environments-12](#M-environments-12)) |
| `models.StrippedRelationBlockRead` | `models.StrippedRelationBlockRead` |
| `models.TargetEnv` | `models.EnvironmentCopy` ([M-environments-11](#M-environments-11)) |
| `models.TenantBlockRead` | `models.TenantBlockRead` |
| `models.TenantCreate` | `models.TenantCreate` |
| `models.TenantRead` | `models.TenantRead` |
| `models.TenantUpdate` | `models.TenantUpdate` |
| `models.UrlMatchType` | `models.URLType` ([M-proxy-configs-7](#M-proxy-configs-7)) |
| `models.UserCreate` | `models.UserCreate` |
| `models.UserData` | not exposed in v2: operator route ([M-pdps-3](#M-pdps-3)) |
| `models.UserLoginRequestInput` | `models.UserLoginRequestInput` |
| `models.UserRead` | `models.UserRead` |
| `models.UserRole` | not exposed in v2: deprecated upstream ([M-users-12](#M-users-12)) |
| `models.UserRoleCreate` | `models.UserRoleCreate` |
| `models.UserRoleRemove` | `models.UserRoleRemove` |
| `models.UserSets` | `models.EnvironmentCopy` ([M-environments-11](#M-environments-11)) |
| `models.UserUpdate` | `models.UserUpdate` |
| `models.ValidationError` | `permit.Error.Validation` ([M-errors-8](#M-errors-8)) |
| `models.WebhookCreate` | `permit.ElementsConfigsService` ([M-elements-2](#M-elements-2)) |
| `models.WebhookRead` | `models.WebhookRead` |
| `models.WebhookUpdate` | `models.WebhookUpdate` |

<!-- apisurface:models:end -->

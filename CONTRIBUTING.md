# Contributing

Thanks for helping with the Go SDK for Permit.io. Everyone who takes part follows the
[Code of Conduct](CODE_OF_CONDUCT.md).

Do not open a public issue or pull request for a vulnerability. Report it privately as
[SECURITY.md](SECURITY.md) describes.

Changes go to v2 of the SDK, the module `github.com/permitio/permit-golang/v2`, on the `master`
branch. v1, the module `github.com/permitio/permit-golang`, receives no fixes after v1.4.0, its last
release.

This guide says what to do and how to run each check. What a check does inside is in its own
documentation: `go -C tools doc ./cmd/<name>` for a command of `tools/cmd`, and the comment at the
top of a script or a workflow. Each command and script exits 0 when its check passes, 1 when it
found a problem and 2 when it could not check.

## Setup

You need git and Go 1.26.0 or newer. `go.mod` sets the minimum Go version and a `toolchain` line:
with the default `GOTOOLCHAIN=auto`, the go command downloads that toolchain when your Go is older.

Install [prek](https://prek.j178.dev), at the version that `tools/binaries.lock` pins, and the git
hooks. Run `prek install` in your main clone: a git worktree runs the hooks that the main clone
installed. In the clone:

```sh
.github/scripts/fetch-tool.sh prek
bin/prek install            # runs the hooks on each commit and checks each commit message
```

## Checks

### For every change

Run these from the repository root before you open a pull request:

```sh
go vet ./...
go build ./...
go test -race -count=1 -shuffle=on ./...
GOTOOLCHAIN=go1.26.0 go test -race -count=1 -shuffle=on ./...  # the minimum Go version
go mod tidy -diff           # prints nothing when go.mod and go.sum are tidy
bin/prek run --all-files    # every hook on every file
```

The first run of the hooks downloads and builds them. A hook that rewrites a file fails the run:
check its change and run the hooks again. To lint without prek, run
`.github/scripts/golangci-all.sh`, and to fix the formatting that it reports,
`bin/golangci-lint fmt`.

`tools/` is a Go module of its own, with the programs that check the SDK; when you change it, run
the go commands with `go -C tools`, as [tools/README.md](tools/README.md) says.

`go test` passes a run in which tests skip or do not run, so CI checks its output with checkgotest,
as `.github/scripts/test-leg.sh` shows. To check the output of one module, build the
[tools](#for-what-you-change) and run:

```sh
go test -count=1 -json ./... | bin/checkgotest
```

A test may skip only with an entry in `.github/allowed-skips.txt`, with its ticket, its last day and
what must happen before it can run again.

### Files that a test writes

After a change to what these files hold, write them again and review their diff with the rest of
your change:

```sh
# The exported API: testdata/api-surface.txt.
go test -run TestSurfaceSnapshot -update .
# The rules of internal/validate: testdata/validation-rules.txt.
go test -run TestValidationRules -update .
# The defaults, routes, page sizes, retries and sentinel errors: testdata/behaviour.txt.
go test -run TestBehaviour -update .
# The operations and the wire cases: testdata/operation-map.json and the tables of README.md.
go test -run '^Test(OperationMap|ReadmeTables)$' -update .
```

### For what you change

Build the tools first, as `go run` reports every failure as exit 1:

```sh
go -C tools build -o ../bin/ ./cmd/... \
  golang.org/x/exp/cmd/apidiff golang.org/x/exp/cmd/gorelease
```

| When you change | Run | See |
| --- | --- | --- |
| The exported API, what a call does, or `MIGRATION.md` | `bin/apisurface -mode pr -base origin/master -apidiff bin/apidiff` | [Public surface and migration](#public-surface-and-migration) |
| Doc comments, Examples or `README.md` | `go test -run TestDoc .` and `go test -run TestReadme .` | [API reference](#api-reference) |
| A model or a reply fixture | `go -C tools test -count=1 ./drift` | [Model drift](#model-drift) |
| Which operations the SDK sends | `bin/apicoverage` | [API coverage](#api-coverage) |
| A file that applications download | Commit, then `bin/zipcheck`, which reads committed files only | [The module zip](#the-module-zip) |
| `go.mod` | `.github/scripts/vuln.sh` and `go -C consumer test -count=1 ./...` | [Dependency updates](#dependency-updates) |
| A workflow or a script in `.github` | `bin/cicheck` and, after `.github/scripts/fetch-tool.sh gitleaks`, `go -C tools test ./scripts` | [CI](#ci) |
| A TypeScript file in `.github/scripts` | The commands of the `slack-lint` and `slack-scripts` jobs | [Slack messages](#slack-messages) |
| The decision calls | The benchmarks, before and after | [Benchmarks](#benchmarks) |

## Tests

| Kind | What it checks | When it runs |
| --- | --- | --- |
| Unit and wire tests | The code, and each request and reply of each public method, against local servers | Every pull request and push to `master` |
| End-to-end dry run | The end-to-end scenarios and the upgrade test, against fakes of the Permit API and the PDP | Every pull request and push to `master` |
| Mutation tests | That a test fails when the lines that you changed change again | Every pull request; the whole repository weekly |
| End-to-end tests | The same scenarios and the upgrade test, against Permit | A pull request from a branch of this repository, a push to `master` and a release |
| Local full stack | Also the methods that the end-to-end tests cannot call | A maintainer runs it before a release |

### Tests run offline

The tests that `go test ./...` runs need no API key, Docker or network: a test that makes requests
points every URL of its client at a local `net/http/httptest` server. To check that no request
leaves your machine, run them as CI does, with a proxy address that refuses connections, which Go
does not use for local servers:

```sh
HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9 go test -count=1 ./...
```

### Wire tests

Wire tests check what each public method sends and how it handles the reply, against the strict
fakes of the Permit API and the PDP in `internal/testkit/mockpermit`.

Every public method, a method of `Client` or of a type whose name ends in `Service`, needs a wire
case: a `wireCase` (`wirecases_test.go`) that the `<area>Cases` function of its
`<area>_wire_test.go` returns, with the request, the reply, the result, and an error reply with its
error. List a method that sends no request in `testdata/no-wire.txt` instead, with the reason.

`go doc ./internal/testkit/<name>` describes `mockpermit` and the other helpers: `fixtures`,
`canary`, `leak`, `concurrent` and `faketb`. Only tests may import them and go-cmp.

The fuzz tests run their seeds with the other tests. To search for new inputs, run one, such as
`go test -run '^$' -fuzz '^FuzzError$' -fuzztime 1m .`, and add each input that fails to its
`testdata/fuzz` with the fix.

### End-to-end tests

The scenarios of `tools/e2e` build with the tag `e2e`. The dry run proves that their calls and their
test data reach the API and the PDP, not how the PDP decides:

```sh
HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9 \
  go -C tools test -race -count=1 -p 2 -timeout 5m -tags e2e ./e2e -args -e2e.dryrun
```

Each public method is in exactly one state: a scenario calls it, or `pending.txt`, `local-only.txt`
or `advisory.txt` of `tools/e2e` lists it, as their headers say. To cover a method:

1. Add a scenario to `cloudScenarios` (`tools/e2e/suite_test.go`), or extend one, that calls the
   method with the context of `suite.ctx` and lists it in its `methods`, and remove its line from
   `pending.txt` in the same commit.
2. Create what the scenario needs with the seed builder, `tools/e2e/framework/seed`, not with the
   SDK, under keys of its own, as the scenarios of a run share one environment. A live PDP gets the
   data after a while, so first `await` a decision that only this data allows.
3. Add the subtest to `tools/e2e/required.txt` or `tools/e2e/required-cloudpdp.txt`, as
   `TestRequiredScenarios` says.

Against Permit, CI runs the scenarios in its live tests: on a pull request, on a push to `master`,
in a release and in a run by hand, which works from any branch. `CI` fails when the job with the
pinned PDP, `e2e`, does not succeed. A pull request from a fork, or a run that Dependabot started,
gets no secrets: there CI runs only the dry run, and `CI` fails and says what to do, so that
nothing merges without the live tests. For a fork, a maintainer cherry-picks the commits onto a
branch of this repository and opens a pull request from it. For Dependabot, a maintainer reviews
the update and pushes a commit to its branch, such as an empty one.

To run the scenarios against Permit yourself, you need Docker and a project-level API key, which can
create environments:

```sh
export PERMIT_E2E_PROJECT_KEY=... PERMIT_E2E_API_URL=https://api.permit.io
export GITHUB_RUN_ID=<a number of your own> GITHUB_RUN_ATTEMPT=1 GITHUB_ENV="$(mktemp)"
.github/scripts/e2e-env.sh create local
set -a && . "$GITHUB_ENV" && set +a
PDP_IMAGE=permitio/pdp-v2:<tag> .github/scripts/pdp-up.sh up
go -C tools test -count=1 -tags e2e ./e2e -args -e2e.leg local
.github/scripts/pdp-up.sh down
go -C tools run ./cmd/scratchenvs delete -leg local
```

`PERMIT_E2E_API_URL` can also name a local stack, at an address that the PDP container reaches too,
such as `host.docker.internal`.

### The upgrade test

`tools/upgrade` is a module of its own whose test writes objects of every kind with the v1 release
that its `go.mod` pins, and checks that v2 reads every field back. Without `-upgrade.dryrun`, it
runs in the environment that `e2e-env.sh create` made, as above:

```sh
HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9 \
  go -C tools/upgrade test -race -count=1 -p 2 -timeout 5m ./... -args -upgrade.dryrun
```

### Mutation tests

Mutation tests change the code a little at a time and check that a test fails. Run them only through
mutationgate, with these limits, and never run gremlins or another mutation tool directly: a changed
program can use memory or run without end, and nothing else bounds it. Lower `-memory-mib` when a
memory watchdog on your machine would stop a process first.

```sh
.github/scripts/fetch-tool.sh gremlins
export HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9
bin/mutationgate -gremlins bin/gremlins -workers 2 -memory-mib 4096 -cap 3m \
  -timeout-coefficient 5 -skip '^(TestLive|TestRepository)' -base origin/master \
  . tools tools/upgrade skills/permit-golang-v2-migration
```

This tests the lines that your branch changed; `-all` and a directory, in place of `-base` and the
directories, test a whole package. A pull request fails when the tests detect fewer than 90% of the
changes. Name a test that reads the repository's history or a file outside its module
`TestRepository...`, and one that needs Permit `TestLive...`: `-skip` leaves both out. The tests run
in a read-only copy of the repository's files, so a test that writes to its package's directory
fails there, and mutationgate then says so instead of testing the changes. Write to `t.TempDir()`. A
test that builds or reads the source of its own package gets it without the change, so it can't
detect one.

### Benchmarks

`decisions_bench_test.go` measures what the client adds to a decision call, without a network. CI
only checks that each benchmark runs, since the times of two machines don't compare. When you change
the decision calls, compare your branch with `master` on one machine:

```sh
go -C tools build -o ../bin/benchreport ./cmd/benchreport
git switch master
go test -run '^$' -bench . -count 6 . | tee bin/old.txt
git switch -
go test -run '^$' -bench . -count 6 . | tee bin/new.txt
bin/benchreport bin/old.txt bin/new.txt
```

benchreport exits 1 on a regression, a median more than 20% higher. `ns/op` also varies with other
work on the machine, so run both sides again before you look for a cause; `allocs/op` hardly varies
within one Go version. A new benchmark calls `b.ReportAllocs()`.

## Changing the SDK

### Rules of the code

- **Style.** Follow `.editorconfig`: lines of at most 100 characters, but in Markdown. Every
  exported identifier has a doc comment.
- **Requirements.** Every requirement of the root `go.mod` reaches each application that imports the
  SDK, so a test of `consumer/` fails when you add one. Tools belong in `tools/go.mod`.
- **Operations.** Each operation that the SDK sends is a `rest.Op` in `internal/rest/ops.go`, which
  holds every fact that the transport reads; `go doc ./internal/rest Op` describes the fields. A
  test that needs another operation builds its client with `newTestClient` (`export_test.go`).
- **The wire.** Only `internal/wire` writes bodies, paths and queries, and reads replies.
- **Errors.** Only the constructors of `errors.go` make an `Error`, and they replace the credentials
  in it. A new sentinel goes in the `var` block of `errors.go`, with a text that starts with
  `permit: `, and in `sentinels` (`errors_test.go`); one that stands for a status also needs a case
  in `Error.Is`.
- **Credentials.** A model holds a credential in a `models.Secret`. Name one that a reply returns in
  the `ReplyCredentials` of its operation, and add one that a request sends to the client's
  `redact.Set` before the request, as `proxySecretBody` (`proxy_configs.go`) does. Leave one that
  the SDK has no use for out of the model, and list it in `left_out_credentials` of
  `tools/drift/model-map.yaml`.
- **Logging.** Only `internal/logging` logs. To log something new, add a method to `logging.Logger`
  with a constant message that starts with `permit: `, and list its attributes in the documentation
  of `WithLogger`. Debug says what a request did, never a header or a body; Warn is for the
  configuration only, once, from `New`.
- **Options.** Only `options.go` reads the environment. The doc comment of a new `With` function
  gives its default and what it rejects. Give each check a rule in `internal/validate`, and add the
  option to `optionEffects` and each input that it rejects to `TestInvalidConfiguration`
  (`options_test.go`).

Describe a change that applications can see in `CHANGELOG.md`, and a change from v1 in
`MIGRATION.md` too.

### Adding or changing an API method

The models are written by hand; there is no code generator to run. The files of the projects show
every step: `projects.go`, `models/projects.go`, `projects_wire_test.go`, `projects_test.go`,
`example_projects_test.go` and `tools/e2e/projects_test.go`. Those of the resources show a service
that acts on the environment of the client's scope, and those of the tenants one of the facts API.

1. Find the operation in the spec snapshots, `tools/specs/*.json`, and its row in
   `tools/specs/coverage.yaml`.
2. Write or extend the model in `models/`, its row in `tools/drift/model-map.yaml`, and for a new
   type its value in `modelTypes` (`tools/drift/types_test.go`); see [Model drift](#model-drift).
   Give each field the type that says what the API does with it:
   - `models.Optional[T]`, tagged `omitzero`, only for a field of an update that the API accepts
     null for; a plain map, tagged `omitzero`, for a nested map that it rejects null for;
   - an open enum, as in `models/enum.go`, which reads a value that the SDK does not know; add it to
     `TestOpenEnums`;
   - `models.Attributes` for a map of JSON values, `models.Time` for a timestamp,
     `models.StringOrList` for a string or a list of strings, and `models.Secret` for a credential.
3. Add the `rest.Op` to `defaultOps` in `internal/rest/ops.go`. Set `Idempotent` when sending it
   twice does what sending it once does, also for a POST, such as the assignment of a role,
   `NoRetry` when it must never be sent twice, such as rotating an API key, and neither when the
   API creates another object or answers a 409 the second time: it is then sent again after a 429
   only.
4. Write the method on the service of what it acts on, `<Area>Service` in `<area>.go`, a field of
   `Client` that `New` sets. It takes a `context.Context`, then the keys of the route in the route's
   order, then the body as a value of its model:
   - `do` sends a call whose reply holds an object, and `doNoValue` one whose reply it does not
     read;
   - a List method takes a `*ListOptions`, or an options struct that embeds `ListOptions` when the
     route has filters, copies it, and returns the page of `listPage`; its All method returns the
     iterator of `all`;
   - `c.scopeFor` and `c.inScope` (`scope.go`) give the project and the environment of the client's
     scope, and `allInScope` does so for an All method;
   - a service of the facts API holds a `facts` (`facts.go`), which sends its calls to the API or
     the PDP container, and has a `WaitForSync` method. On a closed client, its methods return
     `ErrClosed` before they check their options.
5. Document the errors that the method returns, how its request is sent again, and the phrases that
   `docRules` (`doc_test.go`) asks for. A new service type and a new decision method need an Example
   with an output comment, whose routes `TestMain` (`main_test.go`) registers.
6. Add its wire case to `<area>_wire_test.go`, with the method's usual error, such as a 404 for a
   Get or a 409 for a Create, and the API's reply as
   `testdata/replies/<operationId>.<status>[.<variant>].json`, kept small, as applications download
   it. The tests of `wireshared_test.go` and `facts_cases_test.go` then check, without a new test,
   its keys, pages, options, retries, scope and waits for sync, a 404, a reply that does not hold
   the model, and a call after `Close`. Add the cases function of a new file to `wireCaseLists`, an
   All method to `listForms`, a new service with a `WaitForSync` method to `waitForSync` and
   `checkWaitOfACopy`, and an operation that differs on purpose to a table such as
   `resendExceptions`.

   Write in `<area>_test.go` only what is left:
   - the bodies that the wire case does not send, with `checkGoldenBodies`: each state of an
     `Optional`, which is unset, null, empty or a value;
   - what only this method does, such as a rule for its arguments.
7. Write the [generated files](#files-that-a-test-writes) again, mark the operation's row of
   `tools/specs/coverage.yaml` covered, and run the [API coverage](#api-coverage) report.
8. Cover the method in an [end-to-end scenario](#end-to-end-tests), or list it in
   `tools/e2e/pending.txt`, or in `tools/e2e/local-only.txt` when the end-to-end tests cannot call
   it.
9. Add its entries to `CHANGELOG.md` and `MIGRATION.md`; see
   [Public surface and migration](#public-surface-and-migration).

### Model drift

The drift tests compare the models, the operations and the reply fixtures with the spec snapshots,
so that no field is missing or made up. The header of `tools/drift/model-map.yaml` says how to write
a model's row, and `go -C tools doc ./drift` what the tests check. The specs do not say which fields
take null: to find a field's `null_policy`, send the API a request that sets the field to null.

When the spec is wrong and the SDK follows the API, or the SDK leaves something out on purpose,
accept the finding in `tools/drift/allow.yaml`, under the key that the failing test prints. Fix a
finding without a key in the SDK; no entry accepts it.

### API coverage

`tools/specs/coverage.yaml` holds the SDK's decision for every operation of the specs, and its
header describes a row. apicoverage checks the decisions against the requests that the tests send.
The record must not exist, so delete that of an earlier run first:

```sh
PERMIT_API_COVERAGE_RECORD="$PWD/bin/api-coverage.jsonl" go test -count=1 .
bin/apicoverage bin/api-coverage.jsonl
```

Add a row for an operation that a spec adds: `planned` when the SDK is to send it; `excluded` when
an application has no use for it, with a reason of the file's list; or `deferred`, with a reason and
when to decide again. Change it to `covered` in the commit that adds the method.

### Public surface and migration

apisurface checks that `MIGRATION.md` covers every part of v1's API,
`tools/migration/v1-surface.txt`, and that a breaking change of v2 is labelled as one.
`go -C tools doc ./cmd/apisurface` gives the format of an entry. `bin/apisurface -mode migration`
checks the guide alone, and with `-write` writes its appendix again.

- Give a new entry the next number of its area. An ID is never removed, renumbered or reused, so
  that links to it keep working.
- The guide is public, so an entry never describes a weakness of the API.

These are breaking changes: an incompatible change of the exported API, a new validation rule, a
model's field that turns required, an operation that a method no longer sends, another default or
route, a smaller page by default, and a status after which a call no longer sends its request again
or that no longer matches its sentinel error. When you intend one, describe it in `CHANGELOG.md`,
add the `breaking` label to the pull request, and run the `api-surface` job again.

apisurface does not see every change of behaviour, such as another request body or a reply that a
method reads another way: `go -C tools doc ./cmd/apisurface` lists what it leaves to the review.
When such a change breaks an application, add the label yourself.

### API reference

The API reference is the documentation on
[pkg.go.dev](https://pkg.go.dev/github.com/permitio/permit-golang/v2). golangci-lint fails on an
exported type, function or method without a doc comment. `doc_test.go` fails on a struct field or
an interface method without one, on a deprecation, on a doc link such as `[Client.Users]` that does
not resolve, and on a service type or a decision method without an Example. Link a package outside
the module and the standard library with a URL.

`readme_test.go` type-checks each Go block of `README.md` and `MIGRATION.md`, and fails on a whole
program that drops an error. It also checks the tables, the Go versions and the error that
`README.md` quotes.

### Spec snapshots

`tools/specs` holds snapshots of the API specs that the SDK is checked against. Every Monday, the
`spec-drift` job compares them with the published specs and posts a difference to Slack, with the
day, 7 days on, by which a code owner fixes it. On a pull request, `spec-drift-pr` only adds a
notice of a difference. Either job fails when a check did not complete. Write a snapshot with
specsnap, never by hand, and commit it with `lock.json`:

```sh
bin/specsnap -refresh control-plane
bin/specsnap -refresh pdp-cloud
# openapi.json is what GET /openapi.json of a running container of the image answers.
bin/specsnap -refresh pdp-container -from openapi.json \
  -image permitio/pdp-v2:<tag>@sha256:<digest>
```

- Then run the drift tests and the API coverage report, and fix the models and the decisions.
- After a change of the container's image, check `pdp-container.extra.json`, the routes that the PDP
  serves without listing them, against the [PDP repository](https://github.com/permitio/PDP) at that
  tag.
- When specsnap says "fix no longer needed", remove the patch from `controlPlanePatches` in
  `tools/cmd/specsnap/prefix.go`.

### The module zip

zipcheck builds the zip that the Go module proxy serves for a commit. It may hold Go files,
`testdata`, `go.mod`, `go.sum`, `LICENSE`, and the documents and configuration files at the root
that zipcheck lists. Only a `go.mod` of its own keeps a directory out, as in `.github`, `tools/`,
`consumer/` and `skills/`.

The limits are in `tools/cmd/zipcheck/limits.go`. Raise one only when the growth is wanted, in the
change that needs it. A file over 256 KiB needs an exception, with its own cap and the reason. For
the zip, write the compressed size that `bin/zipcheck` prints without `-version`, the day, the
headroom, and what grew and why.

`consumer/` uses the SDK as an application does. To add code that must not compile, write
`consumer/mustfail/<name>.go.txt`, whose first line is `// want: ` and a part of the compiler's
message.

## Commits and pull requests

- Keep each pull request to one change.
- Write the commit subject in the imperative mood, in at most 72 characters, for example
  `Return an error for an empty user key`. Maintainers start the subject with an internal ticket ID,
  `PER-<id>: `; outside contributors leave it out.
- Commit messages must not contain `#N` or `GH-N` references, closing keywords such as `Fixes` or
  `Closes`, `@handles` or e-mail addresses. Link the issue in the pull request description instead.
  An e-mail address may appear only inside `<...>` on a trailer at the end of the message, such as
  `Co-authored-by: Name <email>`.
- The commit-msg hook checks these rules, and CI checks every commit of a pull request. To check
  your branch, run
  `.github/scripts/commits-check.sh "$(git merge-base origin/master HEAD)" "$(git rev-parse HEAD)"`.
- A pull request lands on `master` as one squash commit. Give a pull request of more than one commit
  the title that its squash commit should have.
- CI runs on a pull request from a fork after a maintainer approves the run.
- Maintainers close an issue when the release that contains its change ships.

## CI

`.github/workflows/ci.yml` runs every check, once per push to a pull request, and the comment above
each job says what it does. Its last job, `CI`, is the one check that a merge needs. It fails
unless every job that the run selects succeeded, and only warns about an advisory one, such as
`e2e-latest`. A maintainer can start a run by hand, which does what a push to `master` does.

The quick checks run first: `prek` and `slack-lint` check formatting and linting, and `secrets`
scans the new commits. Every other job waits for the three. When one of them fails, no other job
starts and `CI` fails, so run the hooks before you push.

The ruleset requires the check by its name, `CI`. After a rename, every pull request would wait for
a check that nothing reports, so change the ruleset first; cicheck fails on the rename.

The jobs that take hours, or need a published release or a secret that no pull request gets, run in
`.github/workflows/scheduled.yml`: twice a week in the mode `security` and once a week in the mode
`weekly`. A maintainer can start either by hand, which posts to Slack:

```sh
gh workflow run scheduled.yml --ref master -f mode=security
```

For each of them, `PULL_REQUEST_CHECKS` in that file names the job of `ci.yml` that checks the same
on a pull request, does a dry run of it or runs its tests:

| In `scheduled.yml` | What a pull request runs |
| --- | --- |
| `prek-upstream`, `security-scan`, `spec-drift` | `prek`, `security-scan-pr`, `spec-drift-pr` |
| `mutation-weekly` | `mutation`, on the changed lines |
| `tag-watchdog` | `test`: the tests of releasecheck and of `watchdog-read.sh` |
| The jobs that post to Slack | `slack-scripts`: each message, and the step that posts it |

Of the other workflows, `release-dryrun` covers `release.yml`, and `test` runs the tests of the
scripts and programs of `gitleaks-history.yml` and `scratch-env-sweep.yml`.

When you add a job:

1. Add a job that a pull request runs to `ci.yml`, to the `needs` of `CI` there, and raise
   `EXPECTED_JOBS`. Add one that runs on a schedule to `scheduled.yml`, and to `PULL_REQUEST_CHECKS`
   there.
2. Copy the `needs:` and the `if:` of a job of the same kind. Most jobs of `ci.yml` have no `if:`,
   as they run in every run; add one that has to the list of its kind beside `EXPECTED_JOBS`: pull
   requests only, or end-to-end. Give the job a `name:` that says in plain words what it checks.
3. Start each `run:` that does more than call a script with the lines that stop workflow commands,
   as the other jobs do. Move longer logic to a script in `.github/scripts`, with a test in
   `tools/scripts`.
4. Read the key of the CI project, `PERMITIO_SDK_CI_PROJECT_API_KEY`, only in an end-to-end job or
   the sweep of scratch environments, in the `env:` of the step that needs it, and no other secret
   in that job.
5. Run `bin/cicheck`, which checks these rules and the hardening of the workflows.

When you add or remove a git hook, change `EXPECTED_HOOKS` in `ci.yml` and `scheduled.yml`.

### Vulnerability scan

The `vuln` job runs `.github/scripts/vuln.sh`, which needs `jq` and the network. It scans the SDK,
as committed and with the newest version of every dependency, and `tools/`, with govulncheck and
Trivy. Fix a finding by raising the version that `go.mod` requires. To accept one of govulncheck's
that the SDK is not exposed to, add a line to `.github/vulnscan-accept.txt`, with the reason and the
last day it applies. Called code and Trivy's findings cannot be accepted.

### Secret scan and dependency review

The `secrets` job scans the new commits with gitleaks. Tests, examples and docs use fake keys that
start with `permit_key_FAKE`. When it reports a key, revoke the key first, then remove it from your
branch's history. To scan your branch:

```sh
.github/scripts/fetch-tool.sh gitleaks
.github/scripts/gitleaks-range.sh origin/master HEAD
```

The `dependency-review` job fails on a pull request that adds a dependency with a known
vulnerability of high or critical severity. The `gitleaks-history` workflow sends a redacted report
of the whole history to code scanning twice a week. When it fails, read its log, and check the
history with the security scan below.

### Security scan

Twice a week, the `security-scan` job of `scheduled.yml` scans `master`, the latest release, the
Dependabot alerts and the whole history, with gitleaks and TruffleHog, and `security-notify` posts
what it found to the security channel. On a pull request, `security-scan-pr` runs the same scan
without its secrets: it does not read the Dependabot alerts, and as it cannot tell which findings
in the history are accepted, it gives their count in one line of the log and the job summary,
without a warning; `security-scan` compares them. The `secrets` job fails on a secret in the pull
request's own commits. A scan that did not complete, or a secret that TruffleHog verified, fails
both scan jobs. The log of this public repository only counts the secrets; where each one is goes
to Slack alone. To see it yourself, run the scan on a clone with the full history:

```sh
GITHUB_REPOSITORY=permitio/permit-golang LOCATIONS_FILE=bin/locations.txt \
  .github/scripts/security-scan.sh --trufflehog skip
```

With `run` instead of `skip`, as in CI, TruffleHog also tries each secret that it finds against its
service.

To accept a finding in the history, revoke its secret first. Then list the digests in a file outside
the clone, keep only the lines of the findings to accept, set the secret from the file, and delete
the file:

```sh
digests="$(mktemp -d)/digests.txt"
.github/scripts/security-scan.sh --history-digests "$digests"
gh secret set GITLEAKS_HISTORY_ACCEPT_SHA256 --env security-scan -R permitio/permit-golang \
  < "$digests"
```

### Slack messages

The scripts `.github/scripts/*-slack.ts` word and post the messages of the jobs, and the header of
`slack.ts` lists them. After you change one, run the commands of the jobs `slack-lint` and
`slack-scripts`, which no git hook runs, in `.github/scripts`, with the Node version of
`engines.node` in `tools/slack-scripts/package.json`:

```sh
packages=../../tools/slack-scripts
./fetch-tool.sh pnpm
(cd "$packages" && ../../bin/pnpm install --frozen-lockfile)
"$packages/node_modules/.bin/tsc" -p .
"$packages/node_modules/.bin/oxfmt" --check ./*.ts
"$packages/node_modules/.bin/oxlint" --deny-warnings ./*.ts
node --test ./*.test.ts
```

`oxfmt` without `--check` fixes the format. The tests render and check each message in every case.
To look at the messages, run `node .github/scripts/slack-previews.ts`: it writes the previews to
`.github/scripts/slack-previews`, which git ignores, and prints a link to each in Slack's Block Kit
Builder. Never commit the previews: cicheck fails on them.

The packages are in `tools/slack-scripts`, not beside the scripts, because GitHub refuses a pull
request of Dependabot that changes a file in `.github`, unless it updates an action; cicheck fails
on such an entry in `.github/dependabot.yml`. `.github/scripts/package.json` names no package: it
only tells Node and `tsc` that the scripts are ES modules.

When a script's post does not succeed, the last step of its job posts that the run failed, in bash.
Keep that bash the same in every workflow: cicheck compares the copies.

### Leftover scratch environments

Each end-to-end job deletes its scratch environment, `gosdk-ci-<run>-<attempt>-<leg>`, in its last
step. `.github/workflows/scratch-env-sweep.yml` looks once a day for those that stayed behind and
posts them to Slack; the job summary names them. What to do:

- **Found, none deleted:** the sweep only lists until an admin turns deletes on, as below. In the
  run that the key names, the warning of the delete step says why the environment stayed.
- **Could not all be deleted:** the job summary says what the API answered. Run the workflow again,
  or delete the environments by hand in the CI project.
- **Did not complete:** there is no result, which is not a clean one. Read the log and run the
  workflow again.

Other repositories share the CI project, so an admin turns deletes on only once a summary names only
this repository's environments, and turns them off by deleting the variable:

```sh
gh variable set SCRATCH_ENV_SWEEP --body delete -R permitio/permit-golang
gh variable delete SCRATCH_ENV_SWEEP -R permitio/permit-golang
```

## Dependency updates

Dependabot opens pull requests into `master` every Monday, as `.github/dependabot.yml` says. A new
version must be at least 7 days old, and a new major version of a Go module 14 days; a security
update waits for nothing.

`CI` fails on Dependabot's own run, which gets no key for the [live tests](#end-to-end-tests).
Review the update, then push a commit to its branch: the run of your push has the key.

On a pull request that changes the requirements of the root or of `tools/`, run
`go -C consumer mod tidy` and `go -C tools/upgrade mod tidy` and push their changes, as both modules
record these requirements too. Until then their tidy hooks fail. Do not merge an update that raises
the `go` line of `go.mod`: it is the minimum Go version, as `GO_FLOOR` in `ci.yml` is, and changes
only on purpose.

These versions move by hand, to a release that is at least 7 days old. The security message reports
newer releases of the first three:

- the `toolchain` line of `go.mod`, and `GO_126` and `GO_127` in `ci.yml`, with the Go versions that
  `README.md` names;
- the release binaries in `tools/binaries.lock`, as
  [tools/README.md](tools/README.md#release-binaries) says;
- `engines.node` in `tools/slack-scripts/package.json`, together with `@types/node`; run
  `../../bin/pnpm install` there to update the lock. `packageManager` there names the pnpm of
  `tools/binaries.lock`: move both together;
- the PDP images of the end-to-end tests in `ci.yml`, by tag and by the digest that
  `docker buildx imagetools inspect permitio/pdp-v2:<tag>` prints. `PDP_IMAGE_CANDIDATE_TAG` is the
  release that `PDP_IMAGE_PINNED_TAG` moves to next; after the move, both name the same release
  until there is a newer one. Moving the pinned image needs the [snapshot](#spec-snapshots) of its
  spec;
- the v1 release that `tools/upgrade/go.mod` pins, to each new v1 release, without the 7 days;
- `ZAP_VERSION` and `ZAP_EXP_VERSION` in `ci.yml`, with which the example of `WithLogger` builds.

`bin/prek update` moves the git hooks. A new Go module needs a `gomod` entry in
`.github/dependabot.yml` and a tidy hook in `.pre-commit-config.yaml`; cicheck fails without them.

## Releases

A release of v2 is a version `v2.<minor>.<patch>` that follows the support policy of
[README.md](README.md#support-policy). A release candidate, `v2.<minor>.<patch>-rc.<n>`, comes first
when the release needs trying out. An admin publishes a GitHub release, which starts the release
workflow, `.github/workflows/release.yml`: it checks, signs and announces the version.

Before a release, in a pull request:

- `Version`, in `version.go`, is the version without its `v`, also for its release candidates.
- The version's heading in `CHANGELOG.md` no longer says `(unreleased)`; a release candidate may
  keep it. A release that raises the `go` line of `go.mod` is a minor release, and its entry says so
  in a compatibility note.
- `tools/e2e/pending.txt` holds no entry.
- `.github/accepted-tags.txt` holds the tag of the last release; see
  [Tags created by hand](#tags-created-by-hand).
- The version follows from the changes since the last release:
  `bin/apisurface -mode release -version v2.1.0 -gorelease bin/gorelease` passes. It compares only
  the exported API, so check the version against the changes of behaviour in `CHANGELOG.md`
  yourself.

The `release-dryrun` job checks the tree on every pull request. To run it yourself, commit, build
the [tools](#for-what-you-change) and run
`.github/scripts/release-dryrun.sh "$(git rev-parse HEAD)"`.

### Publishing a release

Publishing the release creates its tag, and a Go version is public as soon as its tag exists:
anyone can download it before a job of the release workflow has run. So publish a release only once
`CI` of the push to `master` passed on its commit. The approval in step 3 signs and announces the
version, it does not hold it back, and a version that fails is
[withdrawn](#withdrawing-a-version).

1. Check `CI` of the commit to release, a commit of `master` whose `Version` is the new one:

   ```sh
   gh run list --workflow ci.yml --branch master --event push --commit "$sha"
   ```

2. As an admin, publish a GitHub release with the new tag on that commit, on the releases page or
   with the command below. Its notes are the version's section of `CHANGELOG.md`. For a release
   candidate, add `--prerelease`.

   ```sh
   gh release create v2.1.0 --target "$sha" --title v2.1.0 --notes-file notes.md
   ```

3. Approve the `publish` job in the `release` environment once the checks passed. A member of the
   team that `.github/CODEOWNERS` names approves it, the one who published the release included. The
   job downloads the version from the module proxy, so that the proxy and pkg.go.dev list it, checks
   that it is the zip built from the tag's commit, and signs its build provenance and SBOM. It waits
   about 35 minutes for the version: when someone asked for it before its tag existed, the proxy
   answers for up to 30 minutes that there is no such version.
4. Read the result in Slack. When a job failed for a reason that is not in the version, such as a
   check that could not reach a service, or a version that the module proxy does not serve yet, run
   the failed jobs of the same run again. Otherwise
   [withdraw the version](#withdrawing-a-version).

The run keeps the vulnerability report and the SBOM as its artifact `release-vulnerabilities` for 90
days. Anyone can check a published version, as [Verify a release](README.md#verify-a-release) says.

### Tags created by hand

A tag ruleset lets only admins create a version tag, and an admin creates one by publishing a GitHub
release. The tag watchdog, `.github/workflows/tag-watchdog.yml`, checks every version tag twice a
week and on each push of a tag, and reports to the security channel a v1 or v2 tag that has no
published GitHub release, or whose commit did not pass `CI` of a push to its branch, and a v2 tag
that is not on `master`. Then:

1. When the tag only lacks its release, publish a GitHub release for it. For a v2 tag this starts
   the release workflow.
2. When that cannot be done, or the version must not be used, [withdraw it](#withdrawing-a-version),
   and add the tag to `.github/accepted-tags.txt` with its commit and the reason, such as
   `retracted in v2.1.1`.

Add each new tag that passes to `.github/accepted-tags.txt` too: the watchdog checks it by its runs
of CI, which GitHub deletes after at most 90 days.

### Withdrawing a version

The module proxy and the checksum database keep the first content of a version, so a tag is never
moved or deleted. To withdraw a version that must not be used, add a `retract` directive with the
reason to `go.mod`, say so in `CHANGELOG.md`, and publish a new patch version, the newest of v2:

```text
retract v2.1.0 // A defect that loses data; use v2.1.1.
```

`go get` then no longer picks the version, and gives the reason to an application that requires it,
whose builds keep working.

## Repository settings

These rules live in the repository's settings on GitHub, not in its files, and only an admin can
change them. Where a setting differs from this list, an admin changes it to match.

### Merging

- Pull requests merge with a squash merge only. The branch of a merged pull request is deleted, and
  auto-merge is off.
- GitHub fills in the subject, ending in ` (#N)`, and the messages of the commits, and CI does not
  check the result. Whoever merges writes it to the rules of
  [Commits and pull requests](#commits-and-pull-requests): the subject without the `(#N)`, and a
  short summary in place of the list, keeping the `Co-authored-by` lines.
  `.github/scripts/check-commit-msg.sh --committed <file>` checks the message in a file.

### Branch rules

One active ruleset protects the default branch, named as `~DEFAULT_BRANCH`, and every branch under
`release/`:

- A change lands only through a pull request. No one can delete the branch or force-push to it, and
  its history stays linear.
- A pull request needs an approving review from a code owner, and every review thread resolved. The
  approval still counts after a later push. A pull request that Copilot opens on its own, not for a
  person, needs one approval more.
- The check `CI`, from GitHub Actions, passes on the pull request's head, which must be up to date
  with its base; see [CI](#ci).
- CodeQL reports no new alert of high or critical security severity, or of the severity error, and
  GitHub's code quality analysis no new finding of the severity error.
- No commit of the pull request introduced a secret scanning alert for a provider's pattern that is
  still open, and secret scanning has scanned its head.
- Copilot reviews each pull request once, when it opens or is marked ready for review. Its review is
  a comment, not an approval.

`.github/CODEOWNERS` makes one team the owner of every file. The team needs write access to the
repository, as GitHub skips a team without it. People get write access through organization teams,
and no outside collaborator has write access or more.

Version tags have a ruleset of their own; see [Tags created by hand](#tags-created-by-hand).
Releases are immutable: once one is published, its tag and its files cannot change.

### Security features and Actions

- Secret scanning is on, with push protection, validity checks and non-provider patterns, and so are
  Dependabot alerts and security updates, CodeQL's default setup for Go and the workflows, and
  private vulnerability reporting.
- A workflow's default `GITHUB_TOKEN` can only read, and GitHub Actions cannot approve a pull
  request. Every workflow sets `permissions: {}` at the top and gives each job what it needs.
- Only actions that GitHub owns may run, each pinned to a full commit SHA; a workflow that uses
  another one does not start. Install another tool from its release with
  `.github/scripts/fetch-tool.sh`, or have an admin allow the action first.
- A pull request from a fork runs workflows only after a maintainer approves the run. This
  applies to every outside contributor.

### Environments and secrets

Create each environment before a job first names it, as GitHub otherwise creates it without any
rule.

| Environment | Deploys from | Holds |
| --- | --- | --- |
| `security-scan` | `master` | The secret `GITLEAKS_HISTORY_ACCEPT_SHA256`; see [Security scan](#security-scan) |
| `release` | Tags `v[0-9]*` | No variable or secret. The team of `.github/CODEOWNERS` approves its job, with no bypass for administrators |

The workflows use three organization secrets. Set none of them in the repository or an
environment, where it would take the place of the organization's:

- `PERMITIO_SDK_CI_PROJECT_API_KEY`, a project-level API key of the CI project that can create, read
  and delete its environments and read their API keys;
- `PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL`, the Slack webhook of the security channel,
  and `PERMITIO_RND_SLACK_WEBHOOK_URL`, that of every other message.

## Public repository rules

This repository is public.

- Never commit secrets: API keys, tokens, `.env` files, private keys or certificates. Tests,
  examples and docs use fake values: API keys that look like `permit_key_FAKE...`, and `example.com`
  for hosts and email addresses.
- Branch names, commit messages, code, comments, tests, workflow and job names and pull request text
  refer to internal work only by ticket ID (`PER-<id>`), and name no internal hostnames, private
  repository names, customers or paths on your machine.

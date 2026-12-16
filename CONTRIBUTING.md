# Contributing

Thanks for helping with the Go SDK for Permit.io. Everyone who takes part follows the
[Code of Conduct](CODE_OF_CONDUCT.md).

## Reporting a vulnerability

Do not open a public issue or pull request for a vulnerability. Report it privately as
[SECURITY.md](SECURITY.md) describes.

## Versions

Changes go to v2 of the SDK, the module `github.com/permitio/permit-golang/v2`, on the `master`
branch.

v1, the module `github.com/permitio/permit-golang`, receives no fixes after v1.4.0, its last
release. v1 changes are not accepted on `master`.

## Setup

You need Go 1.26.0 or newer, and git. `go.mod` sets the minimum Go version (`go 1.26.0`) and a
`toolchain` line: with the default `GOTOOLCHAIN=auto`, the go command downloads and uses that
toolchain when the Go you have installed is older.

## Build and test

Run these from the repository root before you open a pull request:

```sh
gofmt -l .        # prints the Go files that are not formatted; prints nothing when all are
go vet ./...
go build ./...
go test -race -count=1 -shuffle=on ./...
go mod tidy -diff # prints the changes go.mod and go.sum need; prints nothing when they are tidy
```

Run the tests on the minimum Go version too:

```sh
GOTOOLCHAIN=go1.26.0 go test -race -count=1 -shuffle=on ./...
```

Follow `.editorconfig`: UTF-8, LF line endings, a final newline, no trailing whitespace, and lines
of at most 100 characters (Markdown has no limit). Go files use tabs and are formatted with
`bin/golangci-lint fmt` (gofumpt, gci and golines), shell scripts with `shfmt -i 2`. Every exported
identifier has a doc comment.

## Git hooks

The hooks in `.pre-commit-config.yaml` run with [prek](https://prek.j178.dev). Install the
version that `tools/binaries.lock` pins as `bin/prek`, then install the hooks from your main clone
(a git worktree runs the hooks that the main clone installed) and run them once on every file:

```sh
.github/scripts/fetch-tool.sh prek
bin/prek install            # runs the hooks on each commit and checks each commit message
bin/prek run --all-files    # every hook on every file
```

The prek job in [CI](#ci) runs the same hooks. The first run downloads the hooks and builds the
ones written in Go, so it needs the network; later runs work offline. The hooks check:

- formatting and lint with golangci-lint, through `.github/scripts/golangci-all.sh` (below);
- that `go mod tidy -diff` prints nothing, in the root, in `tools/`, in `consumer/`, in
  `tools/upgrade/` and in `skills/permit-golang-v2-migration/`;
- `.editorconfig`, with editorconfig-checker;
- spelling with typos (`_typos.toml`), shell scripts with shellcheck and shfmt, GitHub Actions
  workflows with actionlint and zizmor (`.github/zizmor.yml`);
- staged changes for secrets with gitleaks (`.gitleaks.toml`, which adds a rule for Permit API
  keys: use fake keys that start with `permit_key_FAKE`); CI scans the commits of each pull
  request with the same rules (see
  [Secret scan and dependency review](#secret-scan-and-dependency-review));
- that `.gitignore` still ignores credential files, with `.github/scripts/check-ignore.sh`;
- each commit message, with `.github/scripts/check-commit-msg.sh` (see
  [Commits and pull requests](#commits-and-pull-requests));
- whitespace, line endings, merge conflict markers, large files, private keys, symlinks, and that
  scripts are executable.

A hook that rewrites a file, such as the whitespace and spelling fixers, fails the run; check its
change and run the hooks again. Each script exits 0 when the check passes, 1 when it found a
problem, and 2 when it could not run the check; its header says when.

`.github/scripts/golangci-all.sh` runs the golangci-lint release that `tools/binaries.lock` pins,
which it installs as `bin/golangci-lint` when that is missing or another version, with
`.golangci.yml`: it verifies the configuration, checks the formatting of every Go file and lints
every module that git tracks a `go.mod` for (but `.github`, whose `go.mod` names no Go module),
including the `e2e`-tagged tests. Run it directly to lint without prek, and run
`bin/golangci-lint fmt` to fix the formatting it reports.

To move the hooks to their newest releases that are at least 7 days old, run `bin/prek update`;
`.pre-commit-config.yaml` sets the 7-day cooldown and frozen commit SHAs for it. golangci-lint and
prek are updated in `tools/binaries.lock`, and editorconfig-checker in `tools/go.mod`, as
[tools/README.md](tools/README.md) describes.

A lint or format fix that changes no behaviour and is found after the code it fixes goes in its
own commit, and `testdata/api-surface.txt` (see
[Public surface and wire cases](#public-surface-and-wire-cases)) stays byte-identical in that
commit.

## Tests run offline

The tests that `go test ./...` runs never reach the Permit API, a PDP, Docker or any other network
service, and need no API key. A test that makes HTTP requests serves the replies from
`net/http/httptest` and points every URL of the client it builds at that server.

To check that no request leaves your machine, run the tests with a proxy address that refuses
connections. Go sends requests for loopback addresses directly, so `httptest` servers still work:

```sh
HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9 go test -count=1 ./...
```

## Wire tests

Wire tests check what each public method sends and how it handles the reply, against the fakes of
the Permit API and the PDP in `internal/testkit/mockpermit`. `mockpermit.NewAPI(t)` and
`mockpermit.NewPDP(t)` each start a local server for the test to point the client at, and
`mockpermit.NewPDP(t, mockpermit.Cloud)` fakes the cloud PDP, which answers 404 with an empty body
on the routes that only the PDP container serves. The servers are strict. Each of these fails the
test: an `Authorization` header that is not exactly `Bearer` and `mockpermit.APIKey`, a path with
an empty or dot segment, a route the test did not register or a method it lacks, more requests to
a route than it has replies, and, when the test ends, a reply that no request used.

A test registers each route with its replies, calls the SDK, and checks the requests the server
recorded:

```go
api := mockpermit.NewAPI(t)
api.Handle("POST /v2/facts/{proj_id}/{env_id}/users",
	mockpermit.Reply{Status: http.StatusOK, Body: `{"key": "alice"}`})
// Call the SDK with a client whose API URL is api.URL.
api.Requests()[0].ExpectJSON(t, `{"key": "alice"}`)
```

`ExpectJSON` compares the body as JSON with numbers as written, so a rounded 2^53+1, or a null for
a missing field, fails. `ExpectBytes` compares the body byte for byte with a golden file in
`testdata/`, which holds the body and then one newline. `FailRequests` answers a route with an
error status until its stop function is called, and fails the test when no request reached it.
`AssertUntouched` checks that nothing reached the other server, and `Connections` counts the
connections a client opened.

`internal/testkit` also has `fixtures`, values that JSON encoders and decoders easily change
(2^53+1, the largest int64, -0, 1e300, U+2028 and U+2029, `<>&`, an escaped lone surrogate, a key
shaped like a UUID and a `type:key` identifier); `canary`, fake API keys and a scanner that fails
a test when one shows up in output; `leak`, which fails a test that leaves goroutines running;
`concurrent`, which runs a function on many goroutines at once and reads every result; and
`faketb`, a fake `testing.TB` for the tests of these helpers. Only tests may import
`internal/testkit`, and only tests and `internal/testkit` may import go-cmp; depguard rules in
`.golangci.yml` enforce both.

An Example has no `testing.T`, and pkg.go.dev shows all of its code. A package with Examples starts
the servers in its `TestMain` with `mockpermit.StartExample()`, registers the routes its Examples
use, and puts the servers' URLs in package variables, such as `exampleAPIURL` and
`examplePDPURL`, that the Examples pass to the client. `os.Exit(servers.Run(m))` then runs the
tests and exits 1 when a server found a problem. `internal/testkit/mockpermit/exampletest` shows
how. A package whose `TestMain` also writes the request record, as the root package's does,
runs its tests through both:
`os.Exit(mockpermit.RunRecorded(func() int { return servers.Run(m) }))`; see
[API coverage](#api-coverage).

## API reference

The SDK's API reference is its documentation on
[pkg.go.dev](https://pkg.go.dev/github.com/permitio/permit-golang/v2), which go/doc reads from
the doc comments in the source. Every package has a package comment, and every exported
identifier a doc comment. The tests in `doc_test.go` are the fail-closed form of what pkg.go.dev
needs, run on the `permit` and `models` packages. The linters godoclint and testableexamples cover
part of it: the doc comments of packages and top-level declarations, and Examples without an
output comment. The tests add doc links that resolve, the doc comments of struct fields and of
interface and promoted methods, Examples for the service types and the decision methods, the
phrases of `docRules`, and a count sentinel:

- `TestDocLinks`: every doc link resolves. A doc link is an identifier in square brackets, such as
  `[Client]`, `[Client.Users]`, `[*Client]`, `[models.User]` or `[context.Context]`, or a package,
  such as `[models]`, and pkg.go.dev shows it as a link. Bracketed text that has the shape of a
  doc link but names nothing, such as `[UserService]` for `UsersService`, stays plain text there;
  a qualified link to an identifier that its package does not have, such as `[models.Usr]`, is a
  broken link. Both fail with their file and line. A link names the package itself, an identifier
  of the package, of a package that the package imports (under one name), or of a standard library
  package with a one-element path, such as `[strings.Cut]`; link a package outside the module and
  the standard library with a URL. The test reads every doc comment of the source files, also
  those of unexported declarations, which gopls shows, and the doc comments of the Examples, which
  pkg.go.dev shows above their code; a link there names what the package declares or imports, also
  in the external test package.
- `TestDocComments`: every package has a package comment, and every exported identifier a doc
  comment: constants and variables (the comment of their group, their own or a line comment),
  types, functions, methods, also those that a struct promotes from an unexported type, the
  exported fields and embedded types of structs, and the methods and embedded elements of
  interfaces. Its count sentinel fails when it checked fewer identifiers than
  `testdata/api-surface.txt` lists declarations.
- `TestDocExamples`: every Example of the package has an output comment, since go test compiles
  an Example without one but never runs it. Every service type and every decision method has an
  Example with an output comment in the external test package, `package permit_test`, where it
  uses the SDK the way an application does. A service type is the type of an exported field of
  `Client`, such as `UsersService` for the field `Users *UsersService`, or any exported type
  whose name ends in `Service`. Its Example is `Example<Type>`, or `Example<Type>_<suffix>` with a
  suffix that starts with a lower-case letter; `Example<Type>_<Method>` is the Example of the
  method and does not count for the type. When `Client` is not a struct type, such as an alias,
  the test fails, as it cannot read the fields of `Client`. The decision methods are listed in
  `decisionMethods`, and each has an Example `Example<Type>_<Method>`, or `Example<Function>` for
  a function that takes a `*Client`, such as `FilterObjects`. An Example that calls the API runs
  against the `mockpermit` servers that the package's `TestMain` starts; see
  [Wire tests](#wire-tests).
- `TestDocRules`: `docRules` derives the rules of each public method that a wire case binds to
  an operation from the operations of the [operation registry](#operation-registry) that its
  wire cases send, and the doc comment of the method holds each rule's phrase, ignoring case and
  line breaks: `environment-level API key`, `project-level API key` or
  `organization-level API key`, the widest `KeyLevel` of its operations; `container PDP only`
  when one of them is `ContainerOnly`; `waits for sync` when one of them is `WaitsForSync`;
  `sent again only after a 429` when one of them is neither `Idempotent` nor `NoRetry`, such as
  a create; and `sent once` when one of them is `NoRetry`, such as rotating an API key. A method
  that does not wait must not say `waits for sync`, one whose operations are each `Idempotent` or
  `NoRetry` must not say `sent again only after a 429`, and one without a `NoRetry` operation
  must not say `sent once`.

The fixture modules in `testdata/doccheck` prove the rules: `pass` passes them all, and `links`,
`undocumented`, `examples` and `notstruct` break them. `TestDocRulesFromTheRegistry` and
`TestDocRulesFromTheRegistryThatFail` bind the methods of `pass` to test-only operations.

`readme_test.go` compiles the Go programs of `README.md`. `TestReadmeBlocksCompile` builds each
fenced go block whose opening fence is on the line right after a `<!-- compile -->` line as the
main package of a temporary module that requires the SDK and replaces it with the repository
root, offline. A marked block is a complete program, `package main` with its imports, and a
compile error names its line in the Markdown file. A marker that no go block follows fails, and
so does a run that built fewer or more blocks than there are markers; a built block is one that
go build ran on, whether it compiles or not. A block that compiles fails when it drops a value of
type `error` in one of these forms:

- a blank identifier that an assignment or a `var` declaration gives it to, as in
  `user, _ := client.Users.Get(ctx, "alice")`;
- a call statement whose call returns it, alone or with other results, as in
  `client.Users.Delete(ctx, "bob")` on a line of its own. A `defer` or `go` statement, such as
  `defer client.Close()`, is not a call statement, and a call of `fmt.Print`, `fmt.Printf` or
  `fmt.Println`, which print to standard output, passes, as errcheck lets it pass;
- a range over a function iterator that gives it to the blank identifier or leaves out the
  variable that would hold it, as in `for user := range client.Users.All(ctx, nil)`.

A value of another type is not checked, such as the `*permit.Error` that
`if _, ok := errors.AsType[*permit.Error](err); ok` drops. The test type-checks the block with
the export data that `go list -export` gives for its imports, and names the line and column of
each dropped error. Mark every block that shows a whole program:

````markdown
<!-- compile -->
```go
package main

import (
	"fmt"

	"github.com/permitio/permit-golang/v2"
)

func main() {
	fmt.Println(permit.Version)
}
```
````

`compileFiles` lists the Markdown files that the test reads; the fixtures in `testdata/readme`
prove its rules.

Three tables of `README.md` are generated from the wire cases and the
[operation registry](#operation-registry): `servers`, the URL that each call uses, by the modes
of its wire cases; `container-only`, the calls of an operation that is `ContainerOnly`; and
`waits-for-sync`, the calls of an operation that is `WaitsForSync`, with its route as `Op.ViaPDP`
gives it. Each table is the lines between `<!-- table <name> -->` and the next
`<!-- end table -->`. `TestReadmeTables` fails when a table lacks a row, has a row that the wire
cases and the registry do not give, has a stale row, or differs in any other way from what the
generator writes, such as in the order of its rows; when `README.md` has no table of a name, or
a table that no test writes; and when a table has no rows. After you change an operation or a
wire case, rewrite the tables and review their diff:

```sh
go test -run TestReadmeTables -update .
```

Two more tests tie what `README.md` quotes to its source. `TestReadmeQuotesTheScopeError` fails
unless a line of it is the error that `client.Users.List` returns with a project-level key and no
`WithScope`. `TestReadmeGoVersions` fails unless the Go versions that it names are the `go`
line of `go.mod` and its release, and `GO_FLOOR` and the releases of the `GO_1NN` pins in the
`env` of `.github/workflows/ci.yml`, in the sentences of the quick start and the support policy
that name them. It reads `.github/workflows/ci.yml`, which the module zip leaves out, so it skips
outside the repository; CI requires it, so a skip there fails. Change those sentences together
with the `go` line or the pins.

`llms.txt` is the index of the SDK's documents for language models, as
[llmstxt.org](https://llmstxt.org) describes it. It links the documents and the API reference on
pkg.go.dev rather than holding them, so that the module zip stays small. `TestDocLLMsTxt`, in
`doc_test.go`, fails when:

- `llms.txt` does not start with its title;
- a link names neither a file of the module zip, by its path from the root, nor the API reference
  of a package of the SDK on pkg.go.dev. A file under `tools/`, `consumer/`, `skills/` or another
  directory with a `go.mod` of its own is not in the zip, so a reader of the module's copy of
  `llms.txt` cannot open it;
- it holds a link that the test cannot read. The test reads inline links, `[text](target)`, with
  an optional title after the target, whose text may span lines; a reference definition,
  `[label]: target`, and a `](` outside an inline link fail;
- it does not link `README.md`, `MIGRATION.md`, `CHANGELOG.md`, `SECURITY.md` and the API
  reference of each package of the SDK. Add a package's link when you add a package.

The `docs` job in [CI](#ci) runs these tests, `go vet` on each package outside `internal/`,
whose `tests` analyzer reports an Example whose name names no identifier, and `go doc -all` on
each of them. Run the same checks from the repository root, on the packages that CI selects:

```sh
pkgs=$(go list ./... | grep -Ev '/internal(/|$)')
go vet $pkgs
for pkg in $pkgs; do go doc -all "$pkg" >/dev/null; done
HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9 \
  go test -count=1 -run '^Test(Doc|Readme)' .
```

## Public surface and wire cases

`testdata/api-surface.txt` is a snapshot of the exported API of the `permit` and `models`
packages: one declaration per line, sorted, with parameter names, as `internal/surface` reads it
from the source. `TestSurfaceSnapshot` fails and shows the difference when the source and the
snapshot differ. When you change the API on purpose, rewrite the snapshot and review its diff
with the rest of your change:

```sh
go test -run TestSurfaceSnapshot -update .
```

`TestNoInternalTypesInSignatures` fails when an exported declaration mentions a type of a package
under `internal/`, which applications cannot import.

Every public method, a method of `Client` or of a type whose name ends in `Service`, needs a wire
case: a `wireCase` (`wirecases_test.go`) returned by the `<area>Cases()` function of its
`<area>_wire_test.go` file, which `wireCaseLists` lists. A case names the method, such as
`UsersService.Get`, the operationId of its operation in the API spec, the route as
`mockpermit.Server.Handle` takes it, the modes it runs in, and the call of the method with the
client it is given. It carries the request the method must send, the reply and the result the
method must return for it (`wireNoResult{}` for a method that returns only an error), and an error
reply of the API, with its status and error body, and the error the method must return for it.

`TestWireCases` runs each case in each of its modes against new `mockpermit` servers: `api` sends
the request to the API, `pdp` to the PDP, and `facts-via-pdp` to the PDP container with
`WithFactsViaPDP`, where the runner expects the route, the path and the route of the error under
`/facts`, without `/v2/facts/{proj_id}/{env_id}`. The method must send the case's request to the
server of the mode and nothing to the other server, return the result and the error of the case,
and send no `X-Wait-Timeout` or `X-Timeout-Policy`. Each request of the case, including the one
for the error reply, must carry `User-Agent`, `X-Permit-Sdk-Language`, `X-Permit-Sdk-Version` and
`Accept`, each with the one value that `internal/transport` gives it, and
`Content-Type: application/json` exactly when it has a body; `mockpermit` checks
`Authorization`. When the route fills `{proj_id}` or `{env_id}`, the client has
`WithScope("p", "e")`, so a path such as `/v2/facts/p/e/users` needs no lookup of the scope. The
case of an operation with `Facts` lists `api` and `facts-via-pdp`, and no other case lists
`facts-via-pdp`. The tests below check the cases too:

- the registry rejects a case whose method is neither `<Type>.<Method>` with exported names nor
  the exported name of a function, such as `FilterObjects`, or that has no operationId, a
  malformed route or one with an empty segment, no mode, an unknown or repeated mode, a request
  path that does not start with `/`, no result, an error reply without a status from 400 to 599
  and a body, or no error;
- `TestEveryPublicMethodHasAWireCase` fails when a public method, which includes an exported
  function that takes a `*Client`, has no case, a case names no public method, `Client` or a
  type whose name ends in `Service` embeds a type of another package or `error`, whose methods
  `internal/surface` cannot list (declare the methods on the type instead), such a type is an
  interface, whose methods `internal/surface` lists as members of the interface (declare a struct
  with the methods instead), or the counts do not add up: public methods = methods with a case +
  exempt methods;
- `TestRouteParamOrder` fails unless the placeholders of each case's route name the method's
  parameters in the route's order. A placeholder names the parameter with the same stem:
  `{resource_id}` names `resourceKey` or `resourceID`. `{proj_id}` and `{env_id}` name
  `projectKey` and `environmentKey` when the method takes them, and the client fills them in from
  its scope when it does not.

A public method that sends no request, such as one that returns a copy of its service, needs no
wire case: list it in `testdata/no-wire.txt` as `<Type>.<Method>`, a space and the reason. A line
without a reason, or one that names no public method or a method that has a wire case, fails the
test.

`go test ./...` runs these tests with the others. To run the four gates alone:

```sh
go test -run '^Test(SurfaceSnapshot|NoInternalTypesInSignatures|EveryPublicMethodHasAWireCase|RouteParamOrder)$' .
```

## Public surface and migration

`tools/cmd/apisurface` checks that [MIGRATION.md](MIGRATION.md) covers every part of the v1 API,
and that a breaking change to the v2 API is labelled as one. The `api-surface` job runs it on
every pull request: in migration mode while the base of the pull request names another module
path than the pull request, as the pull request that moves the SDK to v2 does, and in diff mode
otherwise. It exits 0 when the check passes, 1 when it fails and 2 when it did not run, and
`go -C tools doc ./cmd/apisurface` lists every rule. Build it, and the apidiff that `tools/go.mod`
pins, from the repository root:

```sh
go -C tools build -o ../bin/apisurface ./cmd/apisurface
go -C tools build -o ../bin/apidiff golang.org/x/exp/cmd/apidiff
bin/apisurface -mode migration                                 # the migration check
bin/apisurface -mode migration -ids-base origin/master         # and no entry ID removed since
bin/apisurface -mode pr -base origin/master -apidiff bin/apidiff  # what the job runs
```

### The v1 surface

`tools/migration/v1-surface.txt` lists the parts of the v1 API that the migration check counts,
read from `github.com/permitio/permit-golang@v1.3.0`, the release that `MIGRATION.md` tells v1
users to pin:

- a: the 352 exported identifiers of `pkg/api`, `pkg/config`, `pkg/enforcement`, `pkg/errors` and
  `pkg/permit`, such as `api.Users.Create`;
- b: 86 operations of the generated client in `pkg/openapi`, such as
  `openapi.MembersApiService.ListOrganizationMembers`: 56 whose route the API spec has and that
  only the generated client sends, and 30 whose route the spec does not have;
- c: the 384 types of `pkg/models`, such as `models.UserRead`.

apisurface writes the file from the module zip that the Go module proxy serves, after the
checksum database verified it; do not edit it by hand. `TestRepositoryV1Surface` checks its
counts. To write it again, which needs the network:

```sh
bin/apisurface -module github.com/permitio/permit-golang@v1.3.0
```

### Migration entries

Each change from v1 is an entry of `MIGRATION.md`, in the section of its bucket:
`## Compatibility`, `## API` or `## Wire behaviour`. An entry starts with an anchor and a heading
with its ID, followed by its fields as list items:

```markdown
<a id="M-users-1"></a>
### M-users-1: Users.Create moves to UsersService.Create

- v1: `api.Users.Create`
- v2: `permit.UsersService.Create`
- Bug fix: could never work before

What changed, and what to do.
```

- The ID is `M-<area>-<n>`: the area in lower case, such as `users`, and the next number in that
  area. Add it at the end of `tools/migration/ids.txt`, which lists every entry ID. An ID is never
  removed, renumbered or reused, so that a link to an entry keeps working: the check fails when a
  commit removes an ID from `ids.txt`.
- A `v1:` line names what changes in v1. When it starts with a backquote, its first term in
  backquotes is an id of `v1-surface.txt` or a `path.Match` pattern of ids, such as
  `api.Users.*`, and it must match at least one. Otherwise it is prose, such as the module path.
- The one `v2:` line names the v2 declaration that takes its place, in backquotes, optionally
  after `replaced by `, such as `permit.UsersService.Create`; the check fails when v2 does not
  export it. When v2 has nothing in its place, the `v2:` line of an entry that names v1
  identifiers is one of these reasons, exactly:
  - `not exposed in v2`
  - `not exposed in v2: account administration`
  - `not exposed in v2: dashboard or CLI helper`
  - `not exposed in v2: Elements back-end`
  - `not exposed in v2: operator route`
  - `not exposed in v2: deprecated upstream`
  - `not exposed in v2: EAP`

  The vocabulary applies to these removals only. A `v2:` line that is prose, in an entry that is
  not a removal, such as a compatibility or wire behaviour entry, is free text, and so is the
  text after a declaration in backquotes: reviewers check it, and apisurface checks only that it
  holds none of the words of the next item.
- `MIGRATION.md` is public, so an entry must not describe a weakness of the API: the check fails
  on a line of an entry, from its heading to the next anchor or heading, that contains `secret`,
  `exposes` or `vulnerab`, in any case.
- `- Bug fix: could never work before` marks a change to a v1 feature that could never work as
  documented. The section `## Calls that could never work in v1` links each marked entry, as
  `[M-users-1](#M-users-1)`, and no other entry but those that `listedWithoutMark` in
  `tools/cmd/apisurface` lists with a reason: the calls that v1.3.0 fixed, and v1's OPA mode,
  which v2 drops. The section must link each of those too, and none of them may have the mark.
- A link of `MIGRATION.md`, `CHANGELOG.md` or `README.md` to an anchor of one of them, such as
  `#M-users-1` or `MIGRATION.md#check-these-first`, must name the id of an `<a id="...">` tag or
  the anchor that GitHub gives a heading. Only inline links, `[text](target)`, and headings that
  start with `#` are read, so link an anchor inline. Links in fenced code blocks, to other files
  and to URLs are not checked.

### Pending lines

Until the entry for a part of the v1 API exists, a line of `tools/migration/pending.txt` assigns
it to the area of v2 that will write the entry: an id or a pattern, then the area, such as
`api.Users.* users`. Each line of `v1-surface.txt` must be in exactly one entry or one pending
line. When you write an entry, remove what it covers from `pending.txt` in the same commit, and
split a pattern when the entry covers only part of it. A pending line that matches nothing fails.
A models type of v1 needs no entry once v2's `models` package exports a type of the same name:
remove a pending line that names it, while a pattern such as `models.*` may keep matching it
along with types that are still pending. A pending line that matches only such types fails.
Release mode fails while `pending.txt` has a line that is not blank or a comment, since the
release needs every v1 item to have its entry.

The appendix at the end of `MIGRATION.md` maps each models type of v1 to the v2 type or the entry
that replaces it. apisurface writes it, and the check fails when it is out of date: after you
change entries, pending lines or v2's models, run `bin/apisurface -mode migration -write`.

### Breaking changes

Diff mode compares a pull request with its base, once both are v2, and counts as breaking:

- each incompatible change that apidiff reports for the exported API of the module's packages, but
  the ones under `internal/`;
- each new rule ID in `testdata/validation-rules.txt`, since the SDK then rejects input that it
  accepted before. `internal/validate` holds the rules, and `TestValidationRules` fails when the
  file differs from them: after you add or change a rule, run
  `go test -run TestValidationRules -update .`;
- each field that `tools/drift/model-map.yaml` marks `required: true` in a models type that the
  base's map has, where the base's map had the field not required or did not have it; a models
  type that is new in the map breaks nothing; see [Model drift](#model-drift).
  apisurface reads only the map's `models` key: each models type by its v2 name, with `fields`,
  each field with a boolean `required`, such as `models: {User: {fields: {key: {required: true}}}}`.
  It ignores the other keys, and exits 2 when the map lists no models type.

A breaking change fails `api-surface` unless the pull request has the `breaking` label. When the
change is intended, add the label, describe the change in `CHANGELOG.md`, and run the job again:
it reads the labels when it runs. Diff mode also fails when a commit of the pull request removes
an entry ID from `ids.txt`.

Release mode checks the version of a release with gorelease, which `tools/go.mod` also pins,
against the newest earlier tag of the same major version: with `-base=none` for the first one,
allowing incompatible changes after a prerelease, and otherwise failing on an incompatible change
or a version that does not follow from the changes. It also fails while `pending.txt` is not
empty, as [Pending lines](#pending-lines) says. The [release workflow](#releases) runs it:

```sh
go -C tools build -o ../bin/gorelease golang.org/x/exp/cmd/gorelease
bin/apisurface -mode release -version v2.1.0 -gorelease bin/gorelease
```

## Checks

`tools/` is a separate Go module with the programs that check the SDK;
[tools/README.md](tools/README.md) describes them. Run the go commands above in it too, with
`go -C tools`, for example `go -C tools test -race -count=1 -shuffle=on ./...`.

`go test` passes a run in which tests skip or no test runs at all. checkgotest does not: run the
tests with `-json`, offline, as the `test` job of [CI](#ci) does (both modules, the end-to-end
dry run, the dry run of the upgrade test and the tests of the migration skill's scanner), and
check their output together.

```sh
go -C tools build -o ../bin/checkgotest ./cmd/checkgotest
export HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9
go test -race -count=1 -shuffle=on -json ./... >bin/root.json
go -C tools test -race -count=1 -shuffle=on -json ./... >bin/tools.json
go -C tools test -race -count=1 -shuffle=on -json -tags e2e ./e2e -args -e2e.dryrun >bin/e2e.json
go -C tools/upgrade test -race -count=1 -shuffle=on -json ./... -args -upgrade.dryrun \
  >bin/upgrade.json
go -C skills/permit-golang-v2-migration test -race -count=1 -shuffle=on -json ./... >bin/skill.json
bin/checkgotest -require-file .github/required-tests.txt \
  -allow-skips .github/allowed-skips.txt bin/root.json bin/tools.json bin/e2e.json \
  bin/upgrade.json bin/skill.json
```

It exits 0 when every test passed; 1 when a test failed or skipped, or an entry in
`.github/allowed-skips.txt` expired or its test did not skip; and 2 when no test passed, no test
ran in one of the files, a test that `.github/required-tests.txt` lists did not run, or the input
is not `go test -json` output. A test may skip only with an entry in `.github/allowed-skips.txt`
that names its ticket, the last day the skip is allowed and what must happen before the test can
run again.

## Consumer checks and the module zip

These checks look at the SDK as an application gets it.

### The consumer module

`consumer/` is a Go module of its own, `example.com/consumer`, that imports the SDK's packages the
way an application does: its `go.mod` requires the SDK and replaces it with the repository root,
and its path is outside the SDK's. Its tests, in `consumer/main_test.go`, check that:

- `go list -m all` lists exactly the consumer, the SDK and go-cmp. go-cmp is the SDK's one
  requirement; only the SDK's tests use it, and module graph pruning still lists it. Every
  requirement in the root `go.mod`, a tool or a test helper too, reaches the module graph of every
  application that imports the SDK, so the test fails when one is added, until `wantModules`
  lists it on purpose. Tools belong in `tools/go.mod`.
- `go doc` resolves the SDK's packages from the consumer, and their documentation holds
  `wantDeprecated` deprecation notices: paragraphs that start with `Deprecated: `, in the
  documentation of a function, type or method, or in the comment on a struct field or on a spec
  of a grouped const or var declaration. v2.0.0 has none. Change the count only together with a
  deprecation.
- each fixture in `consumer/mustfail/` fails to compile with the message it names. A fixture is
  code that an application must not be able to write, such as an import of a package under
  `internal/`. The test compiles each one as the main package of a temporary module with the
  consumer's `go.mod` and `go.sum`, offline. A fixture that compiles fails the test, and so does a
  file in `consumer/mustfail/` that is not a fixture: the test must compile as many fixtures as
  the directory holds files.

golangci-all.sh lints `consumer/` like every module, with `.golangci.yml`, whose staticcheck
reports the use of a deprecated identifier (SA1019). Run the checks from the repository root; the
tests run offline once every module of the module graph is downloaded:

```sh
go -C consumer mod download all
go -C consumer vet ./...
HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9 go -C consumer test -count=1 ./...
go -C consumer mod tidy -diff
```

To add a must-fail fixture, write `consumer/mustfail/<name>.go.txt`: a first line
`// want: <part of the compiler's message>`, then the rest of a Go file of package `main` that
uses the SDK the way it must not be used. Run the tests, and check that the fixture fails for the
reason you meant. The `.go.txt` extension keeps the go command and the linters from reading the
file.

The consumer job in CI names the tests it requires with `-require` in `.github/workflows/ci.yml`,
not in `.github/required-tests.txt`, so a new test in `consumer/` needs a `-require` line there.

### The module zip

zipcheck (`tools/cmd/zipcheck`) builds the module zip of the commit that `HEAD` names, the way
the Go module proxy builds it for a version tagged on that commit: from the committed files, with
`git archive`, through `golang.org/x/mod/zip`, which leaves out the files of nested modules such as
`tools/` and `consumer/`, and symbolic links. As `go` does, it runs `git archive` with
`export-ignore` and `export-subst` turned off for every file, so `.gitattributes` changes nothing
in the zip: only a `go.mod` of its own keeps a directory out. `.github/go.mod` is there for that
alone: it names no Go module, and keeps the workflows, the CI scripts and their test data out of
what an application downloads. cicheck fails when it holds more than its `module` line, or when a
Go file is under `.github`. It reads committed files only, so commit a change before you check
it. It checks the whole repository from any directory in it. It fails when:

- a file has a name that a module zip cannot hold, such as `testdata/aux.json` (Windows reserves
  `aux`) or a name with `:`; the module proxy cannot serve such a commit;
- a file is not on the allow list: Go source files, files in `testdata` directories, `go.mod`,
  `go.sum`, `LICENSE`, `README.md`, `MIGRATION.md`, `CHANGELOG.md` and `llms.txt` at the root,
  `AGENTS.md`, `CODE_OF_CONDUCT.md`, `CONTRIBUTING.md` and `SECURITY.md`, and the configuration
  files at the root (dotfiles and `_typos.toml`);
- a file is an image or an API specification, or is under `.github/`, `tools/`, `consumer/` or
  `skills/`, which must stay out of the zip: a `go.mod` of their own keeps them out;
- a file outside `testdata` directories is not text: valid UTF-8 without a NUL byte;
- `LICENSE` is missing: pkg.go.dev shows the documentation of a module only when it detects a
  license it allows;
- a file is larger than 256 KiB uncompressed, unless it has an exception, or an exception names a
  file that is not in the zip;
- the zip, compressed, is larger than the budget.

It prints the module's path and version with the zip's `h1:` hash, the one that `go.sum` and the
checksum database record, then its number of files, the zip's size and the budget, and the 10
largest files with their sizes uncompressed and compressed, on every run that builds the zip. It
exits 0 when every rule holds, 1 when one does not, and 2 when it could not check, such as when
`HEAD` has no `go.mod` or the limits are not valid. Run it from the repository root:

```sh
go -C tools build -o ../bin/zipcheck ./cmd/zipcheck
bin/zipcheck
```

The zip is for `v2.0.0` unless `-version` names another version of v2; `-out` writes it to a
file. `-zip` checks a zip that exists instead, such as the one the module proxy serves. The
[release workflow](#releases) uses all three:

```sh
bin/zipcheck -version v2.1.0 -out bin/permit-golang-v2.1.0.zip
bin/zipcheck -zip "$(go env GOMODCACHE)/cache/download/github.com/permitio/permit-golang/v2/@v/v2.1.0.zip"
```

The limits are in `tools/cmd/zipcheck/limits.go`. Raise one only when the growth is wanted, in the
change that needs it, and say why next to it:

- A file that must be larger than 256 KiB, such as a generated snapshot, gets an entry in
  `exceptions` with its path, its own cap in bytes and the reason. An exception needs a cap above
  256 KiB, and fails once its file is gone.
- The budget is the zip's compressed size measured on a given day, `baseline` and `measured`, plus
  `headroom`. To raise it, measure the zip of your change with zipcheck, write its size and the
  day, choose the headroom, and say in `reason` what the zip grew by and why. The budget counts
  the zip as built for `v<N>.0.0`, the size that zipcheck prints without `-version`, so a longer
  version changes no verdict.

`TestRepositoryLicense` in `tools/license_test.go` checks that `LICENSE` is the MIT License word
for word, with the copyright line `Copyright (c) 2023-2026 Permit.io, Ltd.`: pkg.go.dev detects a
license by its text and shows a module's documentation only when it detects a license it allows,
so a changed clause can hide the SDK's documentation.

## CI

`.github/workflows/ci.yml` runs every check. Its last job, `CI`, is the one check the ruleset
requires: it fails unless every job it needs succeeded, or was not selected for the run.

| Job | What it does |
| --- | --- |
| `prek` | Checks the workflows with cicheck, runs every git hook on every file through `.github/scripts/prek-count.sh`, and on a pull request runs the hooks once more as `prek-upstream` does, and checks the message of each of its commits through `.github/scripts/commits-check.sh`. |
| `test` | Runs the tests of both modules, the [end-to-end dry run](#end-to-end-tests), the dry run of the [upgrade test](#the-upgrade-test) and the tests of the scanner of the migration skill in `skills/permit-golang-v2-migration` with the race detector, offline, and checks their output with checkgotest. Five legs: Go 1.26.0, the minimum, on the dependency versions that `go.mod` and `go.sum` pin; and the newest patch of Go 1.26 and of Go 1.27 that is at least 7 days old, on those versions and on the newest version of every dependency. Each leg checks that it runs the Go version it names, and fails when the tests of `tools/scripts` take longer than `SCRIPTS_TEST_SECONDS`, 150 seconds: half the 5-minute `-timeout` that [AGENTS.md](AGENTS.md) gives `go test` in both modules, so that a slowdown shows before the tests time out. Then the benchmarks of the root package run 100 times each, so that each compiles and runs. |
| `crossbuild` | Builds the SDK for linux, darwin and windows on amd64 and arm64. |
| `consumer` | Vets and tests `consumer/`, offline, and checks the test output with checkgotest; see [Consumer checks and the module zip](#consumer-checks-and-the-module-zip). |
| `docs` | Checks the API reference, offline: `go vet` and `go doc -all` on each package outside `internal/`, and the tests of `doc_test.go` and `readme_test.go`, which compile the programs of `README.md`, check its tables and the error and the Go versions that it quotes, and check the links of `llms.txt`, and whose output checkgotest checks; see [API reference](#api-reference). Then builds and runs the zapslog example of `WithLogger`, which needs the module proxy; see [Logging](#logging). |
| `zipcheck` | Builds the module zip of the commit and checks what it holds with zipcheck, offline; see [Consumer checks and the module zip](#consumer-checks-and-the-module-zip). |
| `api-coverage` | Runs the root package's tests offline with the request record on, and checks the record and `tools/specs/coverage.yaml` with apicoverage, which writes its report to the job summary; see [API coverage](#api-coverage). |
| `vuln` | Scans the SDK and `tools/` for known vulnerabilities through `.github/scripts/vuln.sh`; see [Vulnerability scan](#vulnerability-scan). |
| `secrets` | Scans the commits that are new in the run for secrets with gitleaks, through `.github/scripts/gitleaks-range.sh`; see [Secret scan and dependency review](#secret-scan-and-dependency-review). |
| `slack-scripts` | Named Slack Script Tests: checks the types and the format of the Slack scripts in `.github/scripts`, lints them, and runs their tests, which check each message against its preview and run the last step of each job that posts; see [Slack messages](#slack-messages). |
| `mutation` | Pull requests only: mutation tests of the Go lines the pull request changed, in both modules, in `tools/upgrade` and in `skills/permit-golang-v2-migration`, as [Mutation tests](#mutation-tests) describes. Fails when the tests detect fewer than 90% of the mutants that ran. |
| `dependency-review` | Pull requests only: fails when the pull request adds a dependency with a known vulnerability of high or critical severity; see [Secret scan and dependency review](#secret-scan-and-dependency-review). |
| `api-surface` | Pull requests only: checks that `MIGRATION.md` covers the v1 API while the base is v1, and otherwise fails on a breaking change to the API without the `breaking` label; see [Public surface and migration](#public-surface-and-migration). |
| `release-dryrun` | Pull requests only: the checks of a release that need no release, on the pull request's head, through `.github/scripts/release-dryrun.sh`, offline. It never tags, creates a release or reads a secret; see [Checking a release](#checking-a-release). |
| `security-scan-pr` | Pull requests only: the [security scan](#scheduled-scans-and-alerts), TruffleHog included, without its secrets: it does not read the Dependabot alerts, and it says that the history was scanned, not what is in it. It posts nothing. |
| `spec-drift-pr` | Pull requests only: the checks of `spec-drift`, through `.github/scripts/spec-drift-report.sh`. A difference adds a notice and passes; a check that did not complete fails. |
| `prek-upstream` | Weekly: runs every hook with prek's built-in versions of the pre-commit-hooks hooks and with the upstream hooks (`PREK_NO_FAST_PATH=1`), and fails when they report a hook differently. |
| `mutation (weekly)` | Weekly: mutation tests of every Go file of both modules, of `tools/upgrade` and of `skills/permit-golang-v2-migration`, with no threshold; it reports the efficacy in the job summary, uploads what mutationgate printed as the artifact `mutation-report`, and fails only when the run does not complete. |
| `mutation-weekly-notify` | After `mutation (weekly)`, whatever its result: posts each module's efficacy and count of mutants that lived to Slack, or that the tests did not complete and why, with `.github/scripts/mutation-slack.ts`; see [Slack messages](#slack-messages). |
| `security-scan` | Twice a week: the scheduled security scan; see [Scheduled scans and alerts](#scheduled-scans-and-alerts). |
| `tag-watchdog` | Twice a week: calls `.github/workflows/tag-watchdog.yml`, which checks that the release rules published every version tag; see [Tags created by hand](#tags-created-by-hand). |
| `security-notify` | After `security-scan` and `tag-watchdog`, whatever their result: posts their results to Slack with `.github/scripts/security-slack.ts`; see [Scheduled scans and alerts](#scheduled-scans-and-alerts). |
| `spec-drift` | Weekly: compares the published specs and the container PDP's latest image with the snapshots in `tools/specs`, checks the models against the published specs, and uploads what both checks printed as the artifact `spec-drift-report`; it also reports the API coverage against the published specs. See [Spec snapshots](#spec-snapshots) and [Model drift](#model-drift). |
| `spec-drift-notify` | After `spec-drift`, whatever its result: posts its result to Slack with `.github/scripts/spec-drift-slack.ts`; see [Spec snapshots](#spec-snapshots). |
| `bench` | On a push to `master` and weekly: runs the benchmarks of the decision calls, compares them with the previous result on `master`, writes the report to the job summary and uploads it as the artifact `bench-report`. Advisory: it never fails CI. See [Benchmarks](#benchmarks). |
| `bench-notify` | After `bench`, whatever its result: posts a regression, or a report that did not complete, to Slack with `.github/scripts/bench-slack.ts`; a report without a regression posts nothing when `bench` passed. Advisory, as `bench` is: it never fails CI. See [Benchmarks](#benchmarks). |
| `e2e` | On a push to `master`, in the mode `e2e` and in a release: the end-to-end scenarios against Permit in a scratch environment, with the container PDP pinned by digest, then the [upgrade test](#the-upgrade-test) in the same environment. See [Against Permit](#against-permit). |
| `e2e-latest` | When `e2e` runs: the same scenarios with the candidate release of the container PDP, pinned by digest, and its spec compared with the snapshot of the pinned image, where a difference is reported and does not fail the job. Advisory: it never fails CI. See [Against Permit](#against-permit). |
| `e2e-cloudpdp` | When `e2e` runs: the scenarios of the cloud PDP's leg, against the cloud PDP. Advisory: it never fails CI. See [Against Permit](#against-permit). |
| `CI` | Decides the result with `.github/scripts/ci-aggregate.sh`. |
| `notify-gate-failure` | After `CI`, on a push to `master` when `CI` did not pass, the run cancelled included: posts to Slack that `CI` failed, was cancelled or did not run, with `.github/scripts/ci-failure-slack.ts`; see [Slack messages](#slack-messages). A release skips it, and the `notify` job of `release.yml` posts the release's result. `CI` does not need it. |

Which jobs a run selects depends on its mode:

- A pull request into any branch and a push to `master` run the pull request checks: `prek`,
  `test`, `crossbuild`, `consumer`, `docs`, `zipcheck`, `api-coverage`, `vuln`, `secrets` and
  `slack-scripts`. A
  pull request runs `mutation`, `dependency-review`, `api-surface`, `release-dryrun`,
  `security-scan-pr` and `spec-drift-pr` too, and a push to `master` runs `bench`, `bench-notify`, `e2e`, `e2e-latest` and `e2e-cloudpdp`.
- A manual run (`workflow_dispatch`) takes a mode: `pr` runs the pull request checks, `weekly` the
  weekly jobs, `security` the security scan, the tag watchdog and the post of their results, and
  `e2e` the end-to-end jobs.
  The [release workflow](#releases), `.github/workflows/release.yml`, calls CI with the mode
  `release`, which runs the pull request checks and the end-to-end jobs.
- `.github/workflows/e2e-pr.yml`, the pull request lane of the end-to-end tests, calls CI with
  the mode `e2e` on a pull request from a branch of this repository; see
  [Against Permit](#against-permit). That run's `CI` decides the lane, and is not the check the
  ruleset requires; a pull request into `master` needs the lane's deployment to `integration`
  instead.
- Two crons start the periodic modes: `SECURITY_CRON` twice a week and `WEEKLY_CRON` once a week.
  Each cron is listed in `on.schedule` and set once more in the workflow's `env`, as
  `<MODE>_CRON`, which cicheck and ci-aggregate.sh read.
- `.github/workflows/scratch-env-sweep.yml`, outside CI, lists once a day the scratch environments
  that the end-to-end jobs left behind, deletes them once an admin turns that on, and posts what
  it found to Slack; see [Leftover scratch environments](#leftover-scratch-environments).

A pull request does not run every job, as some need a secret, hours or a published release. For each
of them, `PULL_REQUEST_CHECKS` in the step of `CI` names the job that checks the same on a pull
request, does a dry run of it or runs its tests, and cicheck fails when one has no entry:

| Not on a pull request | What a pull request runs |
| --- | --- |
| `prek-upstream`, `security-scan`, `spec-drift` | `prek`, `security-scan-pr`, `spec-drift-pr` |
| `mutation (weekly)` | `mutation`, on the changed lines |
| `tag-watchdog` | `test`: the tests of releasecheck and of `watchdog-read.sh` |
| `bench` | `test`: each benchmark 100 times, and the tests of benchreport |
| `e2e`, `e2e-latest`, `e2e-cloudpdp` | `test`: the dry run. `e2e-pr.yml` runs them against Permit, except on a pull request from a fork or from Dependabot |
| the jobs that post to Slack | `slack-scripts`: each message, and the step that posts it |

Outside `ci.yml`, `release-dryrun` covers `release.yml`, and `test` runs the tests of the scripts and
programs of `gitleaks-history.yml` and `scratch-env-sweep.yml`.

The `CI` job fails when a job it needs failed or was cancelled, or was skipped in a run that
selects it, and passes a job that the run does not select. Four lists in its step change that:
`PULL_REQUEST_JOBS` run on pull requests only, each job in `SCHEDULED_JOBS` (`job:mode`) is
required in its mode only (an advisory one, such as `bench`, may also run on a push to `master`),
`E2E_JOBS` run on a push to `master` and in the modes `e2e` and `release` only, and a job in
`ADVISORY_JOBS` may fail without failing CI. ci-aggregate.sh exits 0
when CI passes, 1 when a job did not succeed, and 2 when it could not decide: the job results
cannot be read, there are not `EXPECTED_JOBS` of them, a list names a job CI does not need, or
the mode, event or cron is unknown.

When you add a job, add it to `CI`'s `needs` and change `EXPECTED_JOBS`; when it runs only on
pull requests, on a cron, as an end-to-end job or as an advisory check, add it to the list for
that, and when no pull request runs it, add it to `PULL_REQUEST_CHECKS`. Give the job the
`if:` of its kind, exactly as `ci.yml` writes it:

- a pull request check, advisory or not:
  `(!inputs.mode && (github.event_name == 'pull_request' || github.event_name == 'push')) || inputs.mode == 'pr' || inputs.mode == 'release'`;
- a job in `PULL_REQUEST_JOBS`: `!inputs.mode && github.event_name == 'pull_request'`;
- a job in `SCHEDULED_JOBS`:
  `(!inputs.mode && github.event.schedule == '<cron>') || inputs.mode == '<mode>'`, with the cron
  its `<MODE>_CRON` declares. A run that another workflow calls sees its caller's schedule, so
  `!inputs.mode` keeps the cron from selecting the job in a run that has a mode;
- a job in `SCHEDULED_JOBS` that runs on a push to `master` too, as `bench` does:
  `(!inputs.mode && (github.event_name == 'push' || github.event.schedule == '<cron>')) || inputs.mode == '<mode>'`.
  Only a job in `ADVISORY_JOBS` may: no pull request runs it before the push, so its failure must
  not fail CI on `master`;
- a job in `E2E_JOBS`:
  `(!inputs.mode && github.event_name == 'push') || inputs.mode == 'e2e' || inputs.mode == 'release'`.
  A job of `ci.yml` in the `integration` environment must be in `E2E_JOBS`, so that no pull
  request of `ci.yml`, which may come from a fork, runs it;
- a job that posts to Slack the result of the job it needs, such as `mutation-weekly-notify`:
  `always() && (<if>)`, where `<if>` is the `if:` of that job, so that it posts in the runs that
  select that job, a cancelled run included. It is in the lists that job is in, and the rule of
  those lists checks `<if>`.

A job that needs `CI` runs after it, so `CI` does not need it; only `notify-gate-failure` does,
and its `if:` is
`always() && !inputs.mode && github.event_name == 'push' && needs.ci.result != 'success'`,
so that it posts after a cancelled run too. The result of each scheduled job is posted, and a
failed scheduled run is red in Actions; `release.yml` posts the failure of a release.

When you add or remove a git hook, change `EXPECTED_HOOKS`.

cicheck checks these rules and the workflows' hardening: every action pinned to a commit SHA with
a version comment, `persist-credentials: false`, `cache: false` and an exact Go version on every
`setup-go`, a pinned runner and a timeout on every job, no `${{` in a `run:`, the key of the
end-to-end jobs read only by them, in the `integration` environment and in the `env:` of a step, and
passed by name to a called workflow, never with `secrets: inherit`, no Slack or webhook secret but
the organization's two, whatever the case of the names, an end-to-end job that sets its leg
as `LEG`, runs the tests of that leg, checks the list of required tests of that leg, deletes its
environment under `if: always()` and, when required, starts a PDP pinned by digest (the rules of
each leg are in [The advisory legs](#the-advisory-legs)), `e2e-pr.yml` as the one workflow
outside CI that runs on pull requests, only for those from a branch of this repository and in the
mode `e2e`, a call of a workflow that grants every permission the called jobs ask for, and the
rest that `go -C tools doc ./cmd/cicheck` lists. Tool output must not be able to issue workflow
commands, so a `run:` that does more than call scripts in `.github/scripts` starts with these
three lines, after any blank and comment lines, with one variable name in all three:

```sh
token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT
```

A line that calls a script counts as a script call only with plain or quoted arguments: a `&`,
`|`, `;`, `<`, `>`, backtick or `$(` after the script's path makes it an ordinary command. A
script that CI calls prints a `::stop-commands::` line with its token in a variable.

cicheck exits 0 when every rule holds, 1 when one does not, and 2 when it could not check. Run it
from the repository root:

```sh
go -C tools build -o ../bin/cicheck ./cmd/cicheck
bin/cicheck              # checks .github/workflows and .github/scripts
bin/cicheck -print-pins  # every pinned action and release binary, with its version
```

The CI scripts run locally too. Each says in its header what it reads and what its exit codes
mean, and the tests in `tools/scripts` run them; those tests need bash, git, jq, diff and od, and
the gitleaks that `.github/scripts/fetch-tool.sh gitleaks` installs as `bin/gitleaks`.

```sh
EXPECTED_HOOKS=28 .github/scripts/prek-count.sh  # the EXPECTED_HOOKS of ci.yml's env
.github/scripts/commits-check.sh "$(git merge-base origin/master HEAD)" "$(git rev-parse HEAD)"
```

## Mutation tests

Mutation tests change the code, one small change (a mutant) at a time, and run its package's
tests on each: a mutant the tests do not detect shows code they do not check. Run them only
through `tools/cmd/mutationgate`, with the limits below, and never run gremlins or another
mutation tool directly: a mutant can allocate memory or run without end, and nothing else bounds
it. mutationgate runs [gremlins](https://gremlins.dev), the version that `tools/binaries.lock`
pins, and:

- bounds every test process to `-cap` (3 minutes), `-memory-mib` (4096 MiB; the kernel enforces
  it on Linux, and mutationgate polls on macOS) and 64 MiB of output, and runs `-workers` (2) at a
  time; before it starts, a probe that allocates without end must be stopped by the memory limit;
- on Unix, kills the process group of each test process when it stops the test process, when the
  test process exits and when it gets a signal that would end it or its output pipe closes, so
  that no process the test starts in that group is left running; a process that leaves the group
  is not covered;
- runs gremlins once per package, so a mutant is tested with its own package's tests, and leaves
  mutants that do not compile out of the count;
- with `-base <ref>`, mutates the lines changed since the merge base with `<ref>`, and with
  `-all` every Go file, of the packages in the directories it is given;
- mutates only the code in function bodies, the only code Go's coverage counts, so a change of
  only comments, blank lines, the package clause, imports or declarations outside function
  bodies, such as a package-level variable's value, passes with nothing to mutate. In a function
  body, coverage does not count a case clause up to its colon, or the rest of a statement after
  the body of a function literal in it (up to the `{` of the statement's own body), either, so
  the gate does not mutate a line that holds only such code;
- with `-max-mutants`, tests at most that many mutants, or the mutants of the sample's first line
  when that line alone holds more: a sample of the changed lines, fixed by the commit `HEAD`
  names, spread over the files first. The report states the share of the mutants, lines and
  files that the sample covers;
- skips the tests that `-skip` matches; and
- exits 0 when the tests detect at least `-threshold` percent (90) of the mutants that ran, 1 when
  they detect fewer, and 2 when the run did not complete: the limits do not hold, gremlins failed,
  or Go lines changed and no mutant on them ran. With `-base`, nothing to mutate passes; with
  `-all`, a module with nothing to mutate is a notice, and a run in which no mutant ran is DID
  NOT RUN.

gremlins tests each mutant in a copy of the package's module, without the rest of the
repository. A test that reads a file outside its module, such as the workflows, fails there for
every mutant, which would then count as detected; mutationgate fails a run in which a package's
tests fail in such a copy. Name such a test `TestRepository...`, so that the `-skip` below leaves
it out. Live tests that need Permit are named `TestLive...` and are left out too.

In such a copy, the `replace` of `tools/go.mod`, which builds the tools module with the SDK in
`../`, points nowhere. So mutationgate writes a module file for each module: its `go.mod` with
every `replace` by a relative directory made absolute. It builds and tests each mutant with it
(`go -modfile`), and runs a package's tests without a mutant in a copy with it too, so a tools
package that imports the SDK, such as `tools/drift`, is tested against the SDK in your work tree,
which no mutant changes.

Install gremlins and build mutationgate from the repository root:

```sh
.github/scripts/fetch-tool.sh gremlins
go -C tools build -o ../bin/mutationgate ./cmd/mutationgate
```

Then run it there, offline, on the changes of your branch, and on a whole package when you check
its tests:

```sh
export HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9
bin/mutationgate -gremlins bin/gremlins -workers 2 -memory-mib 4096 -cap 3m \
  -timeout-coefficient 5 -skip '^(TestLive|TestRepository)' -base origin/master \
  . tools tools/upgrade skills/permit-golang-v2-migration
bin/mutationgate -gremlins bin/gremlins -workers 2 -memory-mib 4096 -cap 3m \
  -timeout-coefficient 5 -skip '^(TestLive|TestRepository)' -all tools/cmd/cicheck  # a package
```

Give a lower `-memory-mib` when a memory watchdog on your machine would stop a process first.
`bin/mutationgate -h` lists the flags, and `go -C tools doc ./cmd/mutationgate` describes the
gate and its exit codes.

In CI, the `mutation` job runs the same command on a pull request with `-max-mutants 400`. Its
range starts at the newest commit of the pull request whose `mutation` check succeeded and that
the head still contains, or at the merge base when there is none, as
`.github/scripts/mutation-range.sh` works it out; so the lines of a run that a newer push
cancelled are tested in the next one. Changed lines in `tools/`, the programs that check the
SDK, are tested like SDK code, and so are those of `tools/upgrade` and of
`skills/permit-golang-v2-migration`, modules of their own that the gate reaches only when they
are named. The gate builds without the tag `e2e`, so it mutates the packages under
`tools/e2e/framework` and `tools/e2e/fake` but not the scenarios of `tools/e2e`, which the
end-to-end dry run and the `e2e` job exercise instead. Maintainers push a pull request's next
commit only after CI passed on the previous one, so that each commit's lines get a run. The
weekly job tests every Go file of both modules, of `tools/upgrade` and of
`skills/permit-golang-v2-migration`, and only reports.

## Benchmarks

`decisions_bench_test.go` holds the benchmarks of the decision calls, the SDK's hot path:
`Client.Check`, `Client.BulkCheck` of 10 and of 100 checks, and `permit.FilterObjects` of 100
resources. Each client sends its requests through an in-memory `http.RoundTripper` that answers
as the PDP does, with no network, and logs at Debug, through the client's redacting handler, to a
handler that writes to `io.Discard`. So `ns/op` and `allocs/op` count what the client adds to a
call: encoding the checks, the retry wrapper, the Debug line of each attempt and decoding the
decisions. A new benchmark calls `b.ReportAllocs()`. Run them from the repository root, offline,
and compare two results with benchreport (`tools/cmd/benchreport`), such as those of `master` and
of your branch on one machine. Building benchreport first creates `bin/`, which holds the results:

```sh
go -C tools build -o ../bin/benchreport ./cmd/benchreport
git switch master
HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9 \
  go test -run '^$' -bench . -count 6 . | tee bin/old.txt
git switch -
HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9 \
  go test -run '^$' -bench . -count 6 . | tee bin/new.txt
bin/benchreport bin/old.txt bin/new.txt
```

The `test` job runs each benchmark 100 times (`-benchtime 100x`), so that each compiles and runs.
The `bench` job runs them with `-count 6` on a push to `master` and weekly, and compares the
output with the previous result through benchreport. Once benchreport accepted the output, the
job keeps it as the artifact `bench-<Go version>`, such as `bench-go1.27.1`; the previous result
is the artifact of the same name of the newest earlier run of this repository's `master` that
has one.

benchreport reads both files with benchstat's parser, `golang.org/x/perf/benchfmt`, and prints a
row for each benchmark and unit: the median of the previous runs, the median of the current runs
and the change. A change marked `over 20%` is a regression, a median more than 20% higher in
`ns/op` or `allocs/op`; a benchmark that the previous result does not have shows
`no previous result`. The last line is the verdict:

- `PASS`: no benchmark regressed;
- `REGRESSION`: each regression, as `<benchmark> <unit> <change> (<previous> -> <current>)`;
- `NO PREVIOUS RESULT`: the previous file does not exist, or has none of the benchmarks;
- `DID NOT RUN`: a file cannot be read, holds no result or a line that is not valid benchmark
  output, or a benchmark without `ns/op` or `allocs/op`.

It exits 0, 1 on a regression and 2 when it did not run. The `bench` job writes the report to its
job summary and uploads it as the artifact `bench-report`, and `bench-notify` posts a regression,
or a report that did not complete, to Slack with `.github/scripts/bench-slack.ts`; a missing
previous result passes, and posts nothing when the job passed. A job that failed after benchreport
passed, as when the upload of the result failed, posts that the report did not complete, since
the next run may have no result to compare with. Both jobs are in `ADVISORY_JOBS`, so neither
fails CI.
`ns/op` varies with the runner that a run gets, so a regression in `ns/op` alone can be noise: run
the job again before you look for a cause. `allocs/op` hardly varies within one Go version; as the
artifact's name holds the version, the first run on a new Go version has no previous result.

## Vulnerability scan

The `vuln` job runs `.github/scripts/vuln.sh`, which scans three trees:

- the floor: the root module with the dependency versions `go.mod` requires, the lowest an
  application can build the SDK with;
- the ceiling: a copy of the root module in which `go get -u -t ./...` and `go mod tidy` moved
  every dependency to its newest version;
- `tools/`: the programs that build and check the SDK, and the ones the `tool` directives of
  `tools/go.mod` pin, such as govulncheck.

Two scanners look at each tree:

- govulncheck, the version `tools/go.mod` pins, through vulnscan (`tools/cmd/vulnscan`). It fails
  on every vulnerability in a module the build uses, whether or not the code calls the vulnerable
  part, unless `.github/vulnscan-accept.txt` accepts it. A vulnerability in the standard library
  never fails: vulnscan reports it with the Go release that fixes it.
- Trivy, the release `tools/binaries.lock` pins, through `.github/scripts/trivy.sh`. It reads
  `go.mod`, so it also sees a module that `go.mod` requires but no package imports. A
  vulnerability of HIGH or CRITICAL severity that has a fixed version fails the floor and the
  ceiling; in `tools/` it is reported only.

A fifth scan, `trivy-sbom`, writes the CycloneDX SBOM of the floor with `trivy.sh sbom` to a
temporary file, as a [release](#releases) writes it, so that a Trivy that cannot write it fails
a pull request before it fails a release.

secreport (`tools/cmd/secreport`) decides the job's result from the scans and writes the job
summary. On a pull request from a branch of this repository, it posts a comment when a scan fails
or does not run, and updates that comment on every later run. When every scan passes and there is
no comment to update, it posts none, so findings that are reported only appear in the job summary
only: vulnerabilities in the standard library, Trivy's findings in `tools/`, and Trivy's findings
below HIGH or without a fixed version.

Each scan exits 0 when it passes, 1 when it finds a vulnerability that fails it, and 2 when it did
not run: a scanner failed, its output was incomplete, govulncheck's module list lacks a module that
the scanned packages use (`go list -deps`), or Trivy listed a different number of packages than
`go.mod` has require directives, not counting the ones a replace directive points at a local
directory. The job fails on 1 and on 2. Run the whole scan from the repository root; it needs `jq`,
and the network to download Trivy, the vulnerability databases and, for the ceiling, the newest
version of each dependency:

```sh
.github/scripts/vuln.sh
```

To accept a vulnerability the SDK is not exposed to, add a line to `.github/vulnscan-accept.txt`
with its ID, its module, the reason and the last day the entry applies; the file's header
describes the format. Called code and the standard library cannot be accepted, an entry fails
after its last day, and an entry whose vulnerability is gone fails until you remove it. Trivy has
no accept list: fix a HIGH or CRITICAL finding by raising the version `go.mod` requires.

Every Go module in the repository outside testdata directories is scanned unless
`.github/vulnscan-trees.txt` lists it with the reason it never ships, as it lists `consumer/`,
`tools/upgrade/` and `.github/`, which holds no Go code; a module that is neither makes the scan
exit 2. Trivy gets every setting on its command line, and cicheck fails on a committed
`trivy.yaml`, `.trivyignore` or `.trivyignore.yaml` anywhere in the repository.

## Secret scan and dependency review

The `secrets` job scans the commits that are new in the run with the gitleaks release that
`tools/binaries.lock` pins, through `.github/scripts/gitleaks-range.sh`. Which commits depends on
the run:

- A pull request: its commits, from its base to its head. A pull request always adds a commit, so
  a range without one fails.
- A push to `master`: the commits it adds. A push that adds none passes with a notice.
- The `pr` mode: the commits that are not on `master`. A run on `master` has none, which passes
  with a notice.
- The `release` mode: the commits since the last release. `--since-last-tag` starts the range at
  the newest tag that matches `v[0-9]*` and comes before the release commit, so a release that is
  tagged already still scans from the release before it. The range always holds the release
  commit, and the scan fails when there is no such tag. The job's checkout fetches the full
  history and the tags.

It fails on any finding, and reports each with its file, line, rule and commit, never the
secret. gitleaks gets the rules of `.gitleaks.toml` from the script, so no configuration file,
ignore file or comment in a commit changes how it is scanned: no `.gitleaks.toml`,
`.gitleaksignore`, `.gitattributes` or `GITLEAKS_` variable is read, a `gitleaks:allow` comment
hides nothing, a file that git takes for binary because it holds a NUL byte is scanned as text,
and what a merge commit adds is scanned too. A change to the scan itself shows in the diff of the
script, `ci.yml` or `tools/binaries.lock`. When you change the rules in `.gitleaks.toml`, change
them in every script that copies them: `gitleaks-range.sh`, `security-scan.sh` and
`gitleaks-history-sarif.sh`; tests check that they match.

The rules extend gitleaks' default rules, and with them its default allowlist of paths, which
applies to every rule, the Permit API key rule too: a secret in a path such as `.gitleaks.toml`,
`go.mod`, `go.sum`, an image, font or executable file, or a module under `vendor/` is not
reported, by the script or by the gitleaks git hook.

The script exits 0 when no secret is found, 1 when one is, and 2 when the scan did not run, such
as in a shallow clone, when base or head is not a commit of the repository, or when the range
holds no commit. With `--if-empty notice`, which CI gives on a push and in the `pr` mode, a range
without a commit passes with a notice. Scan your branch's commits, or those since the last
release, from the repository root:

```sh
.github/scripts/fetch-tool.sh gitleaks
.github/scripts/gitleaks-range.sh origin/master HEAD
.github/scripts/gitleaks-range.sh --since-last-tag HEAD
```

When it reports a key, revoke the key and remove it from your branch's history; tests, examples
and docs use fake keys that start with `permit_key_FAKE`. The scheduled
[security scan](#scheduled-scans-and-alerts) scans the whole history with the same rules and
hardening, except what a merge commit changes itself, which this scan covers when the merge is
pushed.

The `gitleaks-history` workflow (`.github/workflows/gitleaks-history.yml`) runs twice a week, on
the same schedule as the security scan. It writes gitleaks' SARIF report of the whole history
with `.github/scripts/gitleaks-history-sarif.sh`, and uploads it to code scanning under the
category `gitleaks-history`. gitleaks runs with `--redact`, and
`.github/scripts/check-sarif-redacted.sh` fails the run before the upload when a result has a
snippet that is not `REDACTED`, or a string shaped like a Permit API key. When the scheduled scan
does not pass, the workflow's `gitleaks-history-notify` job posts that to the security channel
with `.github/scripts/security-slack.ts`. Code scanning shows each finding's file, line and commit to anyone
who can read the security tab, which on this public repository is everyone; the security scan's
log, job summary, artifact and outputs keep the locations of the findings private. Only the scheduled run uploads: a
manual run checks the report and uploads nothing. The workflow is separate from `ci.yml`, since
GitHub requires each caller of a reusable workflow to grant every permission that the workflow's
jobs ask for, and only the upload needs `security-events: write`.

The `dependency-review` job runs on pull requests only. It compares the dependencies of the pull
request with those of its base in GitHub's dependency graph, and fails when the pull request adds
a dependency with a known vulnerability of high or critical severity; on a failure it also
comments a summary on the pull request. It has no local command; locally, the [vulnerability
scan](#vulnerability-scan) checks the dependencies of both modules.

## Scheduled scans and alerts

These jobs post to Slack, each from `ci.yml` unless the table names another workflow.
The code owners, whom `.github/CODEOWNERS` names for every file, own them and act on what they
post. When `spec-drift` finds drift, the post names the owner and the day, 7 days on, by which a
pull request must fix it, as [Spec snapshots](#spec-snapshots) says.

| Job | When | Channel |
| --- | --- | --- |
| `security-notify` | Mondays and Thursdays (`SECURITY_CRON`), and in a manual run with the mode `security`, after `security-scan` and `tag-watchdog`, unless every part ran and found nothing | `PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL` |
| `security-scan` | When it fails: where each verified secret and new finding in the history is, from inside the job | `PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL` |
| `gitleaks-history-notify` of `gitleaks-history.yml` | Mondays and Thursdays, after its scheduled `gitleaks-history` job, when that job did not pass, the run cancelled included | `PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL` |
| `tag-watchdog-notify` of `tag-watchdog.yml` | A push of a tag `v*`, after its `tag-watchdog` job, when a tag was not published by the release rules or the check did not complete, the run cancelled included; in `ci.yml`, `security-notify` posts the watchdog's result | `PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL` |
| `mutation-weekly-notify` | After `mutation (weekly)`: Mondays, and in the mode `weekly` | `PERMITIO_RND_SLACK_WEBHOOK_URL` |
| `spec-drift-notify` | After `spec-drift`: Mondays, and in the mode `weekly` | `PERMITIO_RND_SLACK_WEBHOOK_URL` |
| `bench-notify` | After `bench`: a push to `master`, Mondays and the mode `weekly`, when the benchmarks regressed or their report did not complete | `PERMITIO_RND_SLACK_WEBHOOK_URL` |
| `notify-gate-failure` | After `CI`, when it did not pass on a push to `master`, such as when `e2e` failed or the run was cancelled; in a release, the `notify` job of `release.yml` posts the release's result instead | `PERMITIO_RND_SLACK_WEBHOOK_URL` |
| `scratch-env-sweep-notify` of `scratch-env-sweep.yml` | Every day at 05:17 UTC (`SWEEP_CRON`), after its `scratch-env-sweep` job, when that job found a leftover scratch environment or did not pass, the run cancelled included; and after every manual run | `PERMITIO_RND_SLACK_WEBHOOK_URL` |

Each of them posts with a Slack script, as [Slack messages](#slack-messages) says. Only the
step that posts gets the webhook, and only the step that reads the alerts gets their token; no
pull request job reads a secret.

### Security scan

`.github/scripts/security-scan.sh` reports each source with a result and a state of its own:

| Source | What it scans |
| --- | --- |
| `master-floor`, `master-ceiling`, `tools` | The three trees of the `vuln` job, one each, with vulnscan (`-only`) and Trivy. |
| `consumer-v2-latest` | A throwaway module that requires the latest release of `github.com/permitio/permit-golang/v2`, as an application resolves it with the default module proxy, and imports its packages; vulnscan (`-consumer`) and Trivy scan it. Before the first v2 release its state is "no release yet", which is not a failure. |
| `dependabot-alerts` | The open Dependabot alerts, read with `DEPENDABOT_ALERTS_TOKEN` once it is set; the job's own token cannot read them. The log, the job summary and the Slack message give their count only; the repository's Security tab lists them. |
| `history-secrets` | gitleaks over the full history of a mirror of every ref, with the rules of `.gitleaks.toml` and the hardening of the [secret scan](#secret-scan-and-dependency-review), except that what a merge commit changes itself is not scanned; the secret scan of each pull request and push covers it. |
| `verified-secrets` | TruffleHog with `--results=verified` over the same mirror, with `--trufflehog run`, as every run in CI passes. Verification tries each candidate against its service. |

Findings are reported and pass. The job fails when a source did not complete, which secreport
reports as DID NOT RUN, and when TruffleHog verified a secret. secreport (`-findings report`)
writes the standard report to the job summary: a headline with the findings by severity, one line
per source, the high and critical findings with their package, advisory link and fix, the
findings without a score ("Unscored"), and every source that did not complete. It says "Clean"
only when every source completed and none found anything. A value that a scanner or GitHub
reports is cut to fit the report, so that no finding is lost. A vulnerability that
`.github/vulnscan-accept.txt` accepts is listed with its fix `accepted until <last day>: <reason>`.

The scan also writes what the Slack message needs, and nothing private, since anyone can read
the run of this public repository:

- `security-summary.json`, the artifact `security-summary`: each tree's exit code and state, and
  the findings lines of vulnscan and Trivy; the entries of `.github/vulnscan-accept.txt`; and the
  day of the scan. `SECURITY_SUMMARY` names the file.
- The job's outputs: the exit codes and counts of the history scan, of TruffleHog and of the
  Dependabot alerts, each only when its source ran.
- Where each verified secret and new finding in the history is, in the file that
  `LOCATIONS_FILE` names, which never leaves the job. When the job fails, its step
  `Post where the secrets are to Slack` posts it to the security channel, and nothing when the
  file is empty. It has no `Post that the run failed`: `security-notify` says in its message
  when that post did not succeed.

`security-notify` then posts one message with `.github/scripts/security-slack.ts`: an alert for a
govulncheck finding that vulnscan fails on, a HIGH or CRITICAL Trivy finding, an accept entry past
its last day or that no tree reports, a verified secret, a tag that the release rules did not
publish, or a part that did not complete; a notice for the other findings, an accept entry that
ends within 30 days, new findings in the history, open Dependabot alerts, and
[newer releases](#newer-releases) to adopt or pins not checked for them; and nothing when every
part ran and found nothing. Its parts are each tree's scans, the history scan, TruffleHog, the
post of where the secrets are, the open Dependabot pull requests, which
`.github/scripts/dependabot-queue.sh` counts with the job's token, the tag watchdog, the open
Dependabot alerts and the newer releases. A missing summary is an alert that says why, never a
clean result.

The history scan prints counts only: `history: N findings, M accepted, K new`. Without
`GITLEAKS_HISTORY_ACCEPT_SHA256`, as on a pull request, nothing says which findings are known, so
a scan that found something prints only that it completed, and the report leaves it out; one that
did not complete still fails. Where a new finding is goes to the file that `LOCATIONS_FILE` names
only. A finding is accepted when the sha256 of its gitleaks fingerprint is in the secret
`GITLEAKS_HISTORY_ACCEPT_SHA256`, one digest per line. The list is a secret, not a file, so the
repository names no commit or file of an accepted finding. Every digest must match a finding, or
the source did not complete: the scan may have missed part of the history. Accept a finding only
once the secret it holds is revoked. TruffleHog's log must count a scan that read something and
verified as many secrets as it printed, or `verified-secrets` did not complete.

To list the digests of the findings, with where each is, run this on your own clone with the full
history. It refuses to run in GitHub Actions, whose log is public, and to write the file inside
the clone, where it could be committed:

```sh
.github/scripts/fetch-tool.sh gitleaks
digests="$(mktemp -d)/digests.txt"
.github/scripts/security-scan.sh --history-digests "$digests"
```

Keep in the file only the lines of the findings to accept, set the secret from it, and trash the
file:

```sh
gh secret set GITLEAKS_HISTORY_ACCEPT_SHA256 --env security-scan -R permitio/permit-golang \
  < "$digests"
trash "$digests"
```

Run the whole scan from the repository root. It needs jq, gh, Go and the network. It posts
nothing; the report, without the private findings, goes to the file that `GITHUB_STEP_SUMMARY`
names, and where each secret is to the file that `LOCATIONS_FILE` names. With `run` instead of
`skip`, TruffleHog also tries what it finds against each service:

```sh
GITHUB_REPOSITORY=permitio/permit-golang DEPENDABOT_ALERTS_TOKEN="$(gh auth token)" \
  GITHUB_STEP_SUMMARY=report.md SECURITY_SUMMARY=summary.json LOCATIONS_FILE=locations.txt \
  .github/scripts/security-scan.sh --trufflehog skip
```

The scan needs these settings, which a maintainer makes before its first run on `master`:

- the organization secrets `PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL` and
  `PERMITIO_RND_SLACK_WEBHOOK_URL`, the incoming webhooks of the security channel and of the
  channel for releases, failures, the weekly mutation report, spec drift, benchmark
  regressions and leftover scratch environments, which the organization shares with this
  repository. The Slack scripts read them by these names;
- the environment `security-scan`, which deploys only from `master`, with two secrets:
  `DEPENDABOT_ALERTS_TOKEN`, a fine-grained token that can read this repository's Dependabot
  alerts and nothing else, and `GITLEAKS_HISTORY_ACCEPT_SHA256`, once the secrets of the findings
  it accepts are revoked. Create the environment before the job first runs, since GitHub
  creates an environment that a job names without any rule. Until the token is set,
  `dependabot-alerts` does not run and the Slack message has no part for it; without the list of
  digests, the Slack message counts every finding as new.

The other settings of the workflows are the `integration` environment and the organization
secret `PERMITIO_SDK_CI_PROJECT_API_KEY` of the end-to-end jobs (see
[Against Permit](#against-permit)), and the `release` environment of a release (see
[Releases](#releases)).

### Newer releases

`security-notify` runs `.github/scripts/newer-releases.sh` before it posts. For each pin it finds
the newest release that is at least 7 days (168 hours) old and newer than the pin:

| Pin | Releases |
| --- | --- |
| The `toolchain` line of `go.mod`, and each Go release that a test leg of `ci.yml` pins (`GO_126`, `GO_127`) | The stable patches of its Go release, from go.dev/dl, with their dates from go.dev/doc/devel/release. `GO_FLOOR`, the minimum, stays. |
| Each entry of `tools/binaries.lock` | The stable releases of its GitHub project. Behind the IP allow list of the project's organization, the public releases are read again without the token. |
| `.nvmrc` | The releases of its Node major, from nodejs.org/dist/index.json. |

Each newer release, and each pin that could not be checked, is a notice in the security message;
the job's log says why a pin was not checked. A pin whose own Go release has no date on go.dev is
not checked, as the page may have changed. Run it from the repository root:

```sh
report=$(mktemp)
NEWER_RELEASES=$report GH_TOKEN="$(gh auth token)" .github/scripts/newer-releases.sh
jq . "$report"
```

### Slack messages

The scripts in `.github/scripts` whose names end in `-slack.ts` word and post Slack messages,
each from a job of `ci.yml` unless the table names another workflow:

| Script | Job that runs it | What it posts |
| --- | --- | --- |
| `ci-failure-slack.ts` | `notify-gate-failure` | That `CI` failed, was cancelled or did not run on a push to `master`. |
| `mutation-slack.ts` | `mutation-weekly-notify` | Each module's efficacy and count of mutants that lived, from the report of `mutation (weekly)`; or that the tests did not complete, and why. |
| `spec-drift-slack.ts` | `spec-drift-notify` | That the specs and the models match; or the drift, with the owner and the day, 7 days on, by which to fix it; or which check did not complete, and why. |
| `bench-slack.ts` | `bench-notify` | Each regression that benchreport lists, from the report of `bench`; or that the report did not complete, and why, as when `bench` failed after it. A report without a regression posts nothing when `bench` passed. |
| `security-slack.ts` | `security-notify`; `security-scan` from inside the job; and `gitleaks-history-notify` of `gitleaks-history.yml` | The security scan's results: an alert, a notice, or nothing when every part ran and found nothing; when `security-scan` fails, where each verified secret and new finding in the history is; and, when the scheduled scan of `gitleaks-history.yml` does not pass, that its report did not reach code scanning. |
| `release-slack.ts` | `notify` of `release.yml` | The release, with its links and whether it is the Latest release or a release candidate, when every job passed; otherwise that it failed, how each job ended, and why `verify` did not pass. |
| `tag-watchdog-slack.ts` | `tag-watchdog-notify` of `tag-watchdog.yml` | On a push of a tag, the tags that the release rules did not publish, or that the check did not complete and why. |
| `scratch-env-sweep-slack.ts` | `scratch-env-sweep-notify` of `scratch-env-sweep.yml` | How many leftover scratch environments the sweep found, deleted and could not delete, from its outputs: a notice when it only listed them, that it deleted them, or an alert when one may still exist or the sweep did not complete, and why; on a manual run, that it found none. A clean scheduled run posts nothing. |

A job that posts the result of another job needs that job, runs whatever its result, and reads
that job's report from an artifact it uploads, or from its outputs. It downloads the artifact
with `continue-on-error`: a job that stopped before it wrote its report leaves none, and the
script says so. Each script reads its inputs from its step's
environment and builds its message with `slack.ts`, which escapes every value from the run, such as
a branch name, so that it can neither ping, link nor format itself, checks the message with
`validatePayload`, and posts it to the webhook that its secret holds, only when that is an
`https://hooks.slack.com/services/` URL. A script exits 0 when it posted, had nothing to post, or
found no webhook on a fork or a pull request, which it says in a notice; 1 when Slack refused the
post, the webhook is not such a URL, or it is not set on `permitio/permit-golang`; and 2 when an
input is missing or invalid, or the message is not valid Block Kit.

The step that runs the script has the id `post`, and resumes workflow commands before it starts
Node, as the script prints notices and errors of its own. The last step of each job that posts,
`Post that the run failed`, posts that the run failed when that step did not succeed, with bash,
jq and curl alone, so that it needs nothing from the checkout. Its bash is the same in every job
that posts; cicheck checks that, and the other rules of these jobs. The one post from inside a job
that does other work, where the secrets are, is a step of cicheck's `inJobPosts`: it runs under
`if: ${{ failure() }}` with the id `locations`, the job exposes its outcome as the output
`locations`, and the job that posts the job's result needs it and reports that outcome.

Node runs the scripts as they are, stripping their types; `.nvmrc` names its version. Only the
type check, the formatter and the linter need packages: TypeScript, the types of Node, oxfmt and
oxlint, at the exact versions of `.github/scripts/package.json` and `pnpm-lock.yaml`.
`pnpm-workspace.yaml` takes only releases at least 7 days old and runs no install scripts, and
corepack runs the pnpm that `package.json` pins, checked against its hash. Run the checks of the
`slack-scripts` job from `.github/scripts`:

```sh
corepack enable pnpm
pnpm install --frozen-lockfile
pnpm exec tsc -p .
pnpm exec oxfmt --check ./*.ts
pnpm exec oxlint --deny-warnings ./*.ts
node --test ./*.test.ts
```

`pnpm exec oxfmt ./*.ts` formats the scripts.

`slack-format.test.ts` checks each message against its preview, one JSON file per message and
case in `.github/scripts/testdata/slack-previews`. After you change a message, run
`node slack-previews.ts`, which writes the previews again and prints a link to each in Slack's
Block Kit Builder, and commit the previews with the change. `run-failed-step.test.ts` runs the
last step of each job that posts, and needs bash, jq and yq (mikefarah v4).

## Spec snapshots

`tools/specs` holds the API specs the SDK is checked against. It is in the `tools/` module, so the
specs never reach the module that applications download.

| File | What it is |
| --- | --- |
| `control-plane.json` | The control plane's spec, from `https://api.permit.io/v2/openapi.json`. |
| `pdp-cloud.json` | The cloud PDP's spec, from `https://cloudpdp.api.permit.io/openapi.json`. |
| `pdp-container.json` | The container PDP's spec, from `GET /openapi.json` of a running `permitio/pdp-v2` container. |
| `lock.json` | Where each of the three came from (the URL, or the image and its digest), the day it was fetched, the sha256 of the spec as fetched and of the snapshot, and its number of operations. |
| `pdp-container.extra.json` | What the container PDP serves without listing it in its `/openapi.json`: the AuthZEN, health and Trino routes, the facts catch-all and the compatibility mount of the facts routes, each with the file and line of the [PDP repository](https://github.com/permitio/PDP) at the image's tag that declares it. |
| `elements-login.json` | The side schema of the login of Permit Elements, `POST /v2/auth/elements_login_as`, which the SDK sends and the control plane's published spec does not list: the operation, its request and reply models and its validation error, in the form of a snapshot, written by hand. The [drift tests](#model-drift) read it as the spec `elements-login`. |
| `v1-routes.json` | The 91 routes of the control plane that v1.2.8 sent and the spec has, each with its operation ID, the line of v1.2.8 that holds the route, and the methods that send it. |
| `v1-route-fixes.yaml` | The routes that v2 changes on purpose, each with the v1 method, the route v1 sent and v2's route, and the reason. |
| `coverage.yaml` | The SDK's decision for every operation of the specs; see [API coverage](#api-coverage). |

[tools/cmd/specsnap](tools/cmd/specsnap) writes and checks the three snapshots. A snapshot is the
spec in canonical form, without its descriptions, summaries, titles and examples, with sorted keys
and an indent of two spaces, so a change in prose alone does not change it. Before it
canonicalizes the control plane's spec, specsnap pre-fixes the construct that is not valid
OpenAPI 3.1, so that a tool that reads the spec accepts the snapshot: the second declaration of
the tag `Bulk Operations`. `go -C tools doc ./cmd/specsnap` describes both.

Each patch checks that its defect is still there. When the API fixes one, `-refresh` and the
weekly check fail with "fix no longer needed": remove the patch from `controlPlanePatches` in
`tools/cmd/specsnap/prefix.go` and its fixture in `testdata/control-plane.json`, then refresh.
A patch that finds its defect in other places fails with "the defect changed": update it.

The tests check the snapshots: `TestCommittedSnapshots` runs `specsnap -verify`, which fails when
a snapshot's sha256 or number of operations is not the one in `lock.json`, or a snapshot is not
in canonical form, and `TestV1Routes`, `TestV1RouteFixes` and `TestContainerExtras` check the
other files against the snapshots. specsnap exits 0 when the check passes, 1 when it fails, and 2
when it did not run, such as on a spec with fewer operations than a complete one has. Build it and
run it from the repository root:

```sh
go -C tools build -o ../bin/specsnap ./cmd/specsnap
bin/specsnap -verify
```

To refresh a snapshot, write it with specsnap, never by hand, and commit it with `lock.json`. The
control plane's and the cloud PDP's specs are fetched from where they are published:

```sh
bin/specsnap -refresh control-plane
bin/specsnap -refresh pdp-cloud
```

The container PDP publishes its spec only from a running container. Save its `/openapi.json` and
give specsnap the file and the image, with its tag and digest:

```sh
bin/specsnap -refresh pdp-container -from openapi.json \
  -image permitio/pdp-v2:<tag>@sha256:<digest>
```

`-check-pdp` compares the spec that a running container serves with the snapshot, and its image,
with `-image`, with the one in `lock.json`; the `e2e` job runs it against the pinned PDP (see
[Against Permit](#against-permit)):

```sh
bin/specsnap -check-pdp http://127.0.0.1:7766 -image permitio/pdp-v2:<tag>@sha256:<digest>
```

When the image changes, check `pdp-container.extra.json` against the PDP repository at the new
tag. When a refresh drops a route that `v1-routes.json` or `v1-route-fixes.yaml` names, their
tests fail.

The `spec-drift` job of `ci.yml` runs every Monday (`WEEKLY_CRON`) and in the mode `weekly`. It
runs `specsnap -check-live`, which fetches the control plane's and the cloud PDP's specs, makes
their snapshots as `-refresh` does, and compares them with the committed ones, and compares the
digest of Docker Hub's `latest` `permitio/pdp-v2` with the image of `pdp-container.json`. It
uploads the live snapshots as the `spec-snapshots` artifact, and `spec-drift-notify` posts the
result to `PERMITIO_RND_SLACK_WEBHOOK_URL` with `.github/scripts/spec-drift-slack.ts`. When
something drifted, the post names the owner, as `.github/CODEOWNERS` does, and the day, 7 days
on, by which a pull request must refresh `tools/specs`; when specsnap exits 2, it says the check
did not complete. The job fails in both cases. A step after the check runs the
[API coverage](#api-coverage) report with `-live`, against the live snapshots, and adds it to
the job summary without changing the job's result, so that an operation the published specs add
shows there before the snapshots are refreshed. Another step runs the [model drift](#model-drift)
tests against the live snapshots: when the models do not match them, the post says so, with the
owner and the day by which a pull request must fix the models or the allowlist, and when a test
prints `DID NOT RUN:`, it says that the check did not run, and why. The job fails in both cases.
To run the check yourself, which needs the network:

```sh
bin/specsnap -check-live -out "$(mktemp -d)"
```

## Model drift

The models in `models/` are written by hand, and the drift tests in [tools/drift](tools/drift)
check them against the spec snapshots in `tools/specs`, so that a model cannot leave out a field
that the spec lists, or name one that it does not, without a test failing. They are tests of the
tools module; to run them alone:

```sh
HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9 \
  go -C tools test -count=1 ./drift
```

They check five things:

- **Models.** `tools/drift/model-map.yaml` maps each type of `models` to its schema, and each
  decision type of the root package that a request to the PDP or its reply holds, such as
  `CheckRequest` or `ObjectPermissions`, to the schema of the PDP container and, under `also`, to
  that of the cloud PDP. A struct has a field for each property of each of its schemas, and no
  other, by their JSON names. The type of each field holds every alternative of its property, and
  is of no JSON kind that the property does not allow: an object schema of `components.schemas` is
  the type whose row maps it, an enum schema the enum type whose row maps it, a string of format
  `date-time` a `models.Time`, a property that is a string or a list of strings a
  `models.StringOrList`, a string that holds a credential may be a `models.Secret`, and an object
  without properties `models.Attributes`, or a map of the type of its values. An enum type has a
  constant for each value of its schema, and no other; an enum type of an inline enum of strings,
  which no schema of `components.schemas` describes, such as `models.URLType` of the `url_type`
  of a mapping rule, is a row of `blocks`, and has a constant for each value of the inline enum,
  and no other. A field of another type that no row under `models` maps, such as a
  `models.ProxySecret`, is a finding that `allow.yaml` accepts with what the type keeps and what
  it drops.
  A count keeps the map complete: each exported type of `models` is a row under `models`, or under
  `blocks` when no schema describes it, such as `Optional`; each row is an exported type of
  `models` or of the root package, and not a name that both export; and `modelTypes` in
  `tools/drift/types_test.go` holds a value of each type under `models`, for the tests to read and
  decode into.
- **Strict round trip.** The tests write the maximal values of each schema of a row in memory:
  every property but those that a row leaves out, and across the values every alternative and
  every value of an enum, at each place in the value and under each alternative above it. Each decodes into the type with a strict decoder,
  which fails on a field that the type does not have, and encodes back unchanged, except that a
  null property whose field is not an `Optional` may come back left out, and a credential that a
  `models.Secret` holds, also in a `models.ProxySecret`, comes back as the marker. With an unknown
  field, and with an unknown value in place of each value of an enum, each still decodes with the
  SDK's decoder.
- **Operations.** The `RequestModel` and `ResponseModel` of each operation of the
  [registry](#operation-registry) map, through their rows, to the schemas of the operation's
  request body and of each of its replies in 200-299 that has a JSON body, in the spec that lists
  the operation's ID and in each other spec that lists its method and route, as the cloud PDP
  lists the routes of the PDP container that it serves. A request holds the model when one of its
  alternatives does, as the SDK chooses what it sends; a reply only when each of its alternatives
  does, as the API chooses. An alternative holds the model when it is the model's schema; for a
  `RequestModel` or a `ResponseModel` of `[]` and a name, a body that is a JSON array, such as the
  `[]CheckRequest` of the request of `POST /allowed/bulk` or the `[]ConditionSetRuleRead` of the
  reply to `POST /v2/facts/{proj_id}/{env_id}/set_rules`, when it is an array of the model
  instead; and in the reply of a list, an operation with a `MaxPerPage`, when it is an array or a
  paginated envelope of it instead. So a Get whose model is smaller than the schema that the API
  returns, such as an environment without its email configuration, fails, and so does an operation
  that sends one model where the spec takes an array, or an array where it takes one. An operation
  without a `RequestModel` fails when the spec gives it a JSON request body, required or not, and
  one without a `ResponseModel` fails for each of its replies in 200-299 with a JSON body, unless
  `allow.yaml` accepts the finding, as it does for an operation that sends no body or reads no
  model of `models` from its reply on purpose. These findings have keys of their own, such as
  `operation bulk_create_users response without model`, so that an entry for one accepts no model
  that the operation names later.
- **Reply fixtures.** Each file in `testdata/replies` is the body of a reply that the wire tests
  serve, named `<operationId>.<status>[.<variant>].json`, such as `get_user.200.json` or
  `list_users.200.page.json`, with a variant of lower-case letters, digits and hyphens. The tests
  validate it against the schema of its operation's reply with that status, and against that of
  the operation of each other spec that lists the same method and route. Keep fixtures small:
  they are in the module zip.
- **Waits for sync.** The PDP container waits for sync on the routes under `/facts` that
  `pdp-container.json` lists. `tools/drift/waits_test.go` fails unless the table of the section
  "Facts and wait-for-sync" of `doc.go` lists exactly these routes; an operation of the registry
  is `WaitsForSync` exactly when the container waits on its route; the routes on which no
  operation waits yet are exactly those whose row of the control plane in `coverage.yaml` is
  planned, and the `pdp` row of each route has the status of that row; and no `pdp` row under
  `/facts` names a route outside the list but the catch-all.

The checks share one walker of the part of JSON Schema that the snapshots use. It checks `$ref`,
`type` (one type or a list), `enum`, `properties`, `required`, `additionalProperties`,
`patternProperties`, `propertyNames`, `items`, `prefixItems`, `anyOf`, `oneOf` and `allOf`, and is
stricter than JSON Schema in one way: an object schema that lists properties and leaves out
`additionalProperties` accepts no other property, so that a fixture cannot hold a field that the
spec does not name. It does not check documentation, defaults, formats and bounds on values, such
as `pattern` and `minimum`, which say nothing of a value's shape. A keyword that it does not know
stops the check that meets it, which reports `DID NOT RUN:` with the keyword's name instead of
skipping it: add the keyword to `keywords` in `tools/drift/schema.go`, with its check when it
constrains the shape of a value.

### Rows of the map

```yaml
models:
  UserRead:
    schema: UserRead        # its schema under components.schemas
    fields:
      key: {required: true, null_policy: n/a}
      email: {required: false, null_policy: n/a}
  AttributeType:
    schema: AttributeType   # an enum has no fields
blocks:
  Time: a timestamp, the schema of a string of format date-time
```

A row whose schema is in another snapshot than `control-plane.json` names it with `spec`:
`pdp-container` or `pdp-cloud`, or `elements-login` for a model of the login of Permit Elements,
whose schemas are in `tools/specs/elements-login.json`. A type that the schemas of two snapshots
describe, as the PDP container and the cloud PDP both describe a check, lists the others under
`also`, one for each snapshot, and the tests compare it with each. A property of a schema that
the type has no field for on purpose goes under `left_out`, with the reason, so that the maximal
values of the round trip of the type, and of each type that holds it, leave it out; another type
that maps to the same schema keeps it in its own round trip. The comparison still finds it, and
`allow.yaml` accepts that finding with its trigger. A property of `left_out` that a field holds,
or that none of the row's schemas has, fails:

```yaml
models:
  CheckRequest:
    spec: pdp-container
    schema: AuthorizationQuery
    also:
      - {spec: pdp-cloud, schema: AllowedQuery}
    left_out:
      sdk: the PDP reads the language of the SDK from the X-Permit-SDK-Language header
```

A property of `left_out` that holds a credential of the account, which the type leaves out so
that the SDK never reads it, as `PDPConfig` leaves out the PDP's `client_secret`, is listed in
`left_out_credentials` too. `TestRepositoryReplyCredentials` then wants it in the
`ReplyCredentials` of every operation whose reply holds the type, so that the credential joins
the client's redaction set though no model keeps it; a property of `left_out_credentials` that is
not in `left_out`, or that is listed twice, fails.

Each field of a struct has a row of its own, by its JSON name, with:

- `required`, as the schema has it. apisurface reads it to find a field that turned required,
  which breaks code that builds the model; see [Breaking changes](#breaking-changes). A required
  field that is not an `Optional` is tagged without `omitzero`, so that a body always holds it, as
  is a field whose row has `always_sent`; any other field is tagged with `omitzero`, and no field
  with `omitempty`.
- `always_sent`, only for a field that is not required and is no `Optional`: the reason why a
  request holds the field even when it is its zero value, such as the `no_direct_roles_on_object`
  of `DerivationSettings`, which a PUT of the conditions of the implicit grants replaces, so that
  false is sent too.
- `null_policy`, what the API does with null for the field in a request: `accepts`, and the field
  is a `models.Optional` tagged `omitzero`; `rejects`; `ignores`, when the API reads null as the
  field left out, as both PDPs do for an optional string of a check, which the spec of the cloud
  PDP types as a string or null, so that the SDK leaves the field out instead and it is no
  `Optional`; or `n/a` for a type that no request holds, such as the model of a reply. A field is an `Optional` exactly when its policy is `accepts`, and no field
  of a type that a `RequestModel` holds, itself or through its fields, has `n/a`.

The specs do not say which fields take null, so decide a policy from the API: send a request that
sets the field to null, and write `accepts` when the API takes it, such as to clear the field, and
`rejects` when it answers with an error.

### The allowlist

When the spec is wrong and the SDK follows the API, `tools/drift/allow.yaml` accepts the finding,
as it does when the spec lists an optional property that the API reads elsewhere and the SDK
leaves out, such as the `sdk` of a check, as the PDP reads the SDK from a header, when a reply
fixture holds a value of an enum that the spec does not list, such as the attribute type
`geo_point` of `list_resource_attributes.200.unknown-type.json`, to check that the SDK reads a
value that the API adds later, when the SDK reads a property whose anyOf lists several forms
into one Go type, such as the `roles` of `RoleList`, with a reason that names what the type keeps
and what it drops, and when an operation sends no JSON request body that the spec gives it, or
reads no model of `models` from a reply that has a JSON body, such as the reply without fields of
a bulk create of users or a decision of the PDP, whose `allow` the SDK reads itself, with a reason
that says why. A failing test prints each finding after its key, such as
`model UserRead field email`, `round trip UserRead#/email` (`#` alone when a value does not decode),
`operation get_user response`, `operation bulk_create_users response without model` or
`reply get_user.200.json#/email`. A finding against a schema of
`also`, or against the operation of another spec with the same route, names the spec after `@`,
such as `model User@pdp-cloud field email` or `reply is_allowed_allowed_post.200.json@pdp-cloud`.
An entry gives the key, the `reason`, why the finding is accepted, such as what the API does that
the spec does not say, or why the SDK reads no model from a reply, and the `trigger`, when the
entry can go, such as when the published spec lists the field:

```yaml
allow:
  - key: model UserRead field email
    reason: the API returns email, which the published spec does not list
    trigger: when the published spec lists email
```

A finding without a key, such as a field without a row in the map, is one that the SDK's own files
must fix, and no entry accepts it. An entry that accepts no finding fails, so that it goes once
the spec is fixed.

### Against the published specs

The `spec-drift` job runs the tests against the live snapshots that `specsnap -check-live -out`
writes, which `-specs` names, and its post says whether the models match them; a snapshot that the
directory does not hold, such as the container PDP's, is read from `tools/specs`. To run them so
yourself, which needs the network:

```sh
dir=$(mktemp -d)
bin/specsnap -check-live -out "$dir"
go -C tools test -count=1 ./drift -args -specs "$dir"
```

## API coverage

Which operations of the Permit API and the PDP the SDK covers is measured from the requests its
tests send, and [tools/cmd/apicoverage](tools/cmd/apicoverage) checks them against the
decisions in `tools/specs/coverage.yaml`.

`coverage.yaml` has a row for each operation of the control plane's spec, `control-plane`, and
for each route of the PDP, `pdp`: those of the container's and the cloud PDP's specs and of
`pdp-container.extra.json`, with one row for a route that more than one of them lists. A row
names the operation (`op`, its operationId), its `route` and its `stage`, the spec's: GA, EAP or
deprecated. Its `status` is one of these:

| Status | Meaning |
| --- | --- |
| `covered` | A public method sends it, and an offline wire test records a request to it. |
| `planned` | The SDK is to send it, and no public method does yet. |
| `excluded` | The SDK does not send it. `reason` is a key of `reasons` at the top of the file, each with a sentence that says why, such as `account-admin` or `operator`. |
| `deferred` | The SDK does not send it yet. `reason` says why, and `trigger` when to decide again. |

A covered or planned row whose route no published spec lists, such as the login-as route of
Permit Elements or the container PDP's facts catch-all, has `sdk_only` with the reason the SDK
sends it. `stage_override` gives the stage the SDK treats an operation as when the spec marks it
in a way the snapshot does not keep, such as "(EAP)" in a summary. `sdk_only_params` lists the
query parameters that the SDK sends to an operation whose spec does not list them. The file's
header describes each key.

To classify an operation that a spec adds, which apicoverage reports as undecided, add its row:
`planned` when the SDK is to send it; `excluded` when an application has no use for it, with a
reason of the vocabulary (add a key to `reasons` only with a public sentence, as a key that no
row gives fails); or `deferred` with a reason and a trigger when the decision waits for
something. When a public method starts to send a planned operation, its wire case records the
request: change the row to `covered` in the same commit, and rewrite the operation map. A
planned row that a request or a wire case reaches fails as stale.

`main_test.go` runs the root package's tests through `mockpermit.RunRecorded`, with
`os.Exit(mockpermit.RunRecorded(m.Run))`. When `PERMIT_API_COVERAGE_RECORD` names a file that
does not exist yet, each request that a `mockpermit` server receives goes there as a line of
JSON (JSONL): the mode, `wire`; the target, `api` or `pdp`; the method, the template of the route
that answered it, the path as the client sent it, the status and the name of the test, but never
the query, the headers or the body. A session trailer with the exit code of the tests and the
number of tests that wrote to the record ends it, so a record without it comes from a run that
did not finish. That count is not the number of tests that ran: a test writes to the record when
it starts a server or calls `mockpermit.RecordTest`. `internal/testhook` writes the format; the
[end-to-end scenarios](#end-to-end-tests) record through it in the modes `dryrun`, run offline,
and `live`, against the Permit cloud: the transport writes each attempt
of a call whose context carries a `testhook.Recorder`, which only a scenario puts there, so a
wire test's request is recorded once, by the `mockpermit` server. Requests to the test-only
routes, under `/__test/`, are never recorded.

A record holds no method names, so `testdata/operation-map.json` maps each public method to the
operations its wire cases send, and under `facts_via_pdp` each method of the facts API to the
routes under `/facts` that its cases send to the PDP container in the mode `facts-via-pdp`, such
as `POST /facts/users`. The container's spec gives those routes operationIds that no wire case
names, so apicoverage names the method on the row of `pdp` that each route reaches: the route's
own row, or the catch-all `ANY /facts/{full_path}`. `TestOperationMap` fails when a wire case
names an operation that the [operation registry](#operation-registry) does not hold, and when
the map is stale; rewrite it and review its diff:

```sh
go test -run TestOperationMap -update .
```

Build apicoverage, record the requests of the root package's tests, and run the report from the
repository root. The record file must not exist, so delete it before you record again:

```sh
go -C tools build -o ../bin/apicoverage ./cmd/apicoverage
PERMIT_API_COVERAGE_RECORD="$PWD/bin/api-coverage.jsonl" go test -count=1 .
bin/apicoverage bin/api-coverage.jsonl
```

apicoverage prints the rows of each section by stage and status, each covered row with the
methods that send it, and every problem, then its verdict. Each covered row also gets an end-to-end
state: `cloud` when a live request reached it, `local` when the record that `-local` names did,
`local-only` when one of its methods is on the list that `-local-only` names,
`tools/e2e/local-only.txt`, `advisory` when one is on the list that `-advisory` names, `dry run`
when only a scenario run offline did, and `none`. `-local` takes the record of a run of the local
full-stack suite (see [Test tiers](#test-tiers)), in the same JSONL format, with every request in
the mode `local`. A dry-run request is no end-to-end evidence, and a report of records without a
live request says so. apicoverage exits 0 when every rule holds; 1 on an undecided GA operation, a
stale or untested row, a stage change, an SDK-only request that no row explains, an unused
`sdk_only` entry, a row whose route the specs no longer list, a route of another shape than the one
v1 sent (the names of parameters do not count) without an entry in `v1-route-fixes.yaml`, a template
that does not fit its path or is the route of another row, a request to a test-only route, or a
reason outside the vocabulary; and 2 when it could not check, such as on a record without its
trailer, from tests that failed, with a path that holds a query, or with fewer requests than covered
rows. `go -C tools doc ./cmd/apicoverage` describes every rule.

The `api-coverage` job of `ci.yml` runs these steps offline on every pull request and push to
`master`, adds the record of `TestCloud`'s [dry run](#end-to-end-tests) and
`-advisory tools/e2e/advisory.txt`, and writes the report to the job summary, where the
end-to-end column is a dry run or advisory:

```sh
go -C tools test -count=1 -tags e2e -run '^TestCloud$' ./e2e -args -e2e.dryrun \
  -e2e.record "$PWD/bin/e2e-dryrun.jsonl"
bin/apicoverage -advisory tools/e2e/advisory.txt bin/api-coverage.jsonl bin/e2e-dryrun.jsonl
```

With `-release`, apicoverage also fails on each planned row, as a release covers every operation
it plans, and on each covered row whose end-to-end state is `dry run` or `none`. The
[release workflow](#releases) runs it with the record of its own `e2e` job, whose requests are
live, and `-local-only tools/e2e/local-only.txt`. A method of the facts API on that list or on
the `-advisory` list also marks each row of `pdp` that it sends through the PDP container, for
most of them the catch-all `ANY /facts/{full_path}`, so that one entry waives the row's live proof.

## End-to-end tests

The end-to-end scenarios in [tools/e2e](tools/e2e) build only with the tag `e2e`. `TestCloud`
runs the scenarios of the cloud lane, the list `cloudScenarios`, in a scratch environment with
the key `gosdk-ci-<run>-<attempt>-<leg>`, which is created for the run and deleted at its end,
then checks that the Debug logs of every client of the run hold none of its API keys, and that
the run's request record holds a request of each scenario that passed. The code
that creates and checks what a scenario needs, in `tools/e2e/framework`, uses plain `net/http`
and not the SDK, so it does not depend on the code under test. It registers the teardown of
each object in a ledger before the request that creates it, treats a 404 to a deletion as
success and checks that the object is gone, polls with a bound on the elapsed time rather than
sleeping, and retries no reply and a 408, 429, 500, 502, 503 or 504 with the reply's
`Retry-After` or a backoff with jitter, apart from the SDK's own retries, up to 10 attempts, whose
waits outlast a minute of 429s. It sends a POST again only after 408 and 429: after another of
those statuses, or no reply, it returns at once, as the API may have acted on it. An environment
that a scenario creates is deleted by its ID, or by its key when no reply gave the ID, and counts
as gone only once a get of its ID and a get of its key both answer 404, within 3 minutes, as the
API may find a deleted environment by its key for a while. The legs of a run
and the runs of CI share the project, and so its rate limits, so the SDK's clients of a run send a
request again up to 15 times, with waits of up to 30 seconds, within a timeout of 2 minutes,
rather than the SDK's defaults. The SDK retries a 5xx or a failed connection the same way when it
may send the operation twice, so the timeout also ends such a call to an API that keeps failing.
Each call of the SDK carries the request recorder of `internal/testhook`.
The seed builder in `tools/e2e/framework/seed` creates the test data that a scenario needs in
plain `net/http` too: resources, roles, resource roles, relations, tenants, users, resource
instances, role assignments and relationship tuples, each registered in a ledger before its
request. A ledger tears its objects down the last registered first, and checks that each is gone
before it removes the next, so the seed may share the ledger of the scratch environment, whose
deletion makes every object in it read as gone; a scenario may also give the builder a ledger of
its own. `TestSeedBuilder` runs every call of the builder offline against the fake in every run,
live runs included, and the fake checks each body against the spec.

The dry run runs every scenario offline against the fake of the Permit API in `tools/e2e/fake`,
which keeps the objects of each collection of the control plane's spec in memory, lists those that
each filter of a query keeps, as a JSON array, or as one page of the paginated object with
`total_count` and `page_count` where the spec gives the reply as that object alone, such as the
relations of a resource, answers with 400, and fails the test, a query parameter that it does not
know for the operation, which it would otherwise ignore, a filter that the SDK sends and that it
does not model, and a repeated value of a filter that takes one, removes with a DELETE whose body
names an object, such as the unassignment of a role, only the object whose identity fields all equal
the body's, so the unassignment of a role in a tenant never removes a role on an instance, and
checks each request body with the walker of `tools/drift`. As the API, it answers with 409 a `PUT` of a user that the
environment does not have while another `PUT` creates that user, and the create of an action group
whose key an action of the resource has; and with 404 a list of the role assignments whose
`resource` or `resource_instance` names an object that the environment does not have. The SDK's
clients of a dry run call a fake PDP beside it,
`Fake.StartPDP`, which answers the decisions and the lists of the PDP that the scenarios send from
the same store: the role assignments of the environment, by user, role, tenant and resource
instance, and the permissions of its roles and resource roles. A role assignment counts only when
its user, tenant, role and instance were created before it, as the Permit API refuses one that names
an object that does not exist, so a seed that leaves an object out, or creates it too late, grants
nothing. It checks each body against the spec of the PDP container,
`tools/specs/pdp-container.json`, as the fake of the Permit API does. As the PDP container, it
sends each request under `/facts` on to the fake of the Permit API, under
`/v2/facts/{proj_id}/{env_id}` of the environment of its API key, which answers it and checks its
body as a request of the API's route, as the container sends it on to the Permit API; as the cloud
PDP, it answers each with 404 and an empty body. A dry run also starts the fake of a PDP container
older than 0.9.17, `fake.LastValueContainerPDP`, which sends a request under `/facts` on with only
the last value of each query parameter that it repeats, as those releases do;
`facts_list_of_two_keys` lists through both fakes, and on a live leg through the leg's container,
which sends on every value, as each leg runs 0.9.17 or later. It is an approximation that
proves that a scenario's calls and its seed reach a PDP, never how the PDP decides: it knows no
attributes, conditions, relations or role derivations, lists tenants without attributes, and filters
the role assignments that it lists by user only. The `test` job runs the dry run on every pull
request; run it from the repository root:

```sh
HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9 \
  go -C tools test -race -count=1 -p 2 -timeout 5m -tags e2e ./e2e -args -e2e.dryrun
```

The test binary prints its verdict last and exits 0 on PASS, 1 on FAIL and 2 on DID NOT RUN: when
the ledger of a run does not reconcile, which means that it may have left objects behind, when the
fake of a dry run still holds, after its teardown, an object that the run created, which the run's
ledger never removes, or when an input of the gate below cannot be read. The verdict names each
such object and the request that created it. An object of an environment that the run deleted goes
with the environment, as in the Permit API, but not one of the scratch environment, which every
scenario of the run shares, so each removes what it creates there. `go test` reports any exit but 0
as 1, so to see the code, build the binary and run it in `tools/e2e`:

```sh
go -C tools test -c -race -tags e2e -o ../bin/e2e.test ./e2e
(cd tools/e2e && ../../bin/e2e.test -e2e.dryrun)
```

Without `-e2e.dryrun`, `TestCloud` runs against the Permit API at `PERMIT_E2E_API_URL`, which
`ci.yml` sets in its `env`, or another such as a local stack, with the project-level key in
`PERMIT_E2E_PROJECT_KEY`, with the run and the attempt in `GITHUB_RUN_ID` and
`GITHUB_RUN_ATTEMPT` and the leg that `-e2e.leg` gives, by default `pinned`, the leg of the
pinned PDP container that the `e2e` job runs, and skips when the key is not set. It runs in the
scratch environment that `.github/scripts/e2e-env.sh create` made for the run in the key's
project, which exports its ID, its project's ID, `PERMIT_E2E_PROJECT_ID`, and its API key, and
deletes it afterwards (see [Against Permit](#against-permit)); the SDK's
clients reach the PDP at `PERMIT_PDP_URL`. `-e2e.record` keeps its request record for
apicoverage. `tools/e2e/required.txt` lists the tests that every run of the scenarios against
the PDP container must run and pass, and `tools/e2e/required-cloudpdp.txt` those of a run of the
leg `cloudpdp`, against the cloud PDP, as [the PDP scenarios](#the-pdp-scenarios) say; each job
of a leg checks its list with checkgotest.

### The PDP scenarios

The scenarios of the PDP are in `tools/e2e/pdp_*_test.go`. Those that need data seed it with the
seed builder, each with keys of its own, as the scenarios of a run share its scratch environment:

| Scenario | What it checks |
| --- | --- |
| `role_on_one_instance` | A resource role on one of two instances: `Check` allows the first and denies the second, and `FilterObjects`, of values of a type of the scenario's own, keeps the value of the first only. |
| `decision_context` | The body of a check with a context, as a `RoundTripper` given with `WithHTTPClient` sees it: numbers keep their digits and booleans their values, and the PDP answers 200 with a decision. Its subtest `abac_allow_and_deny` skips, with an entry in both lists of allowed skips, until an attribute-based rule reaches the PDP. |
| `two_tenants_bulk_check` | Six checks in two tenants in one `BulkCheck`, whose decisions come back in the order of the checks, with a context that the checks share, which each check sends with its own context merged over it. |
| `user_permissions` | `UserPermissions` of a user with a role in two tenants and a resource role on an instance, with the filters of tenants and of resource types and a context. |
| `authorized_users` | `AuthorizedUsers` of an instance: a user with a role in its tenant and one with a resource role on it, each with that role assignment, and not a user with the role in another tenant. Each PDP names the resource role `<type>#<role>`; the PDP container names the role in the tenant by its key, and the cloud PDP `__tenant#<role>`. |
| `user_tenants` | `UserTenants` of a user with a role in two of three tenants, which the PDP container and the cloud PDP both serve. |
| `tenants_and_local_role_assignments` | The routes that only the PDP container serves: `AllTenantsCheck`, also for a resource in a tenant where the user has no role, which changes no result, `LocalRoleAssignments`, which asks for 100 role assignments on a page without a `PerPage`, and `LocalRoleAssignmentsAll`. |
| `authzen` | The AuthZEN API against the PDP container: the metadata gives the URL of each route; an evaluation and a batch decide as checks do; the search of subjects finds the users with a role in the tenant and with a resource role on an instance, that of resources finds the instance for the user of its resource role, and that of actions finds the actions of that resource role, each on its first page and through its iterator. The searches of resources and actions name no tenant, and the names of the actions are compared without a `<type>:` prefix, which the PDP container and the cloud PDP add. |
| `container_only_routes_on_cloud_pdp` | Each route that only the PDP container serves, against the cloud PDP: one request, and an error that matches `ErrContainerPDPOnly`, not `ErrNotFound`, and names the route. `CheckURL` is called too, and stays pending until a scenario checks its decisions. |

A live PDP gets the seed from the Permit API after a while, so a scenario with a seed first
waits, polling for at most 2 minutes, for a decision that only its seed allows, and then makes
its other checks once: a check that the seed denies would pass before the seed arrives too. In a
dry run, the fake PDP reads the seed at once, and the wait is at most 2 seconds. A seed that
cannot be created fails the scenario at its setup, with `setup:`, before it asserts anything.

A leg runs the scenarios of every PDP and those of the PDP that its clients call: the cloud PDP on
the leg `cloudpdp`, the PDP container on every other leg, such as `pinned` and `latest`. A
scenario that a leg does not select does not run, so it never skips. The dry run runs the
scenarios as the legs do, with the same plan: first those of the leg `cloudpdp`, against the fake
of the cloud PDP, which answers each route that only the PDP container serves with 404 and an
empty body, then the scenarios of the PDP container against its fake. So a scenario of every PDP
that sends a route that only the PDP container serves fails the dry run, and
`TestContainerOnlyScenarios` checks that the leg `cloudpdp` runs no scenario that covers a method
of such a route, other than the cloud PDP's own. `.github/required-tests.txt` names the subtest of
every scenario, as the offline test job checks the dry run; `tools/e2e/required.txt`, which the
jobs `e2e` and `e2e-latest` check their live runs against, names those that a run against the PDP
container selects and no other; and `tools/e2e/required-cloudpdp.txt`, which the job
`e2e-cloudpdp` checks its live run against, names those that a run against the cloud PDP selects
and no other. `TestRequiredScenarios` checks all three. The completeness gate counts a method as
cloud from the dry run, which runs every scenario.

Offline, nothing checks these, so the live runs confirm them: the form in which the Permit API
lists role assignments, with `resource_instance` as `<resource>:<key>`, and relationship tuples,
which the seed builder's checks that an object is gone read; and the form of the role assignments
of the PDP container, whose `resource_instance` the scenario does not compare. The fake PDP names
the roles of `AuthorizedUsers` as the live PDPs did, as `authorized_users` says, and the cloud PDP
answered the first live run without the `X-Request-ID` header that its spec requires and that the
SDK does not send.

### The completeness gate

`TestE2ESurfaceComplete` runs the cloud scenarios in a dry run of its own and checks that each
method of `testdata/operation-map.json` is in exactly one end-to-end state, with a count
sentinel: the methods add up to the four states.

| State | Where |
| --- | --- |
| cloud | A cloud scenario lists the method in its `methods`, and its dry run sends each of the method's operations. Two methods may send the same operation, so a request alone makes no method cloud. |
| local-only | `tools/e2e/local-only.txt`: `<Method> <reason> <phase>`, with the reason `org-key`, `account-level-write`, `needs-pdp-id` or `unverified-response`, and the phase of the local harness that proves the method instead. |
| advisory | `tools/e2e/advisory.txt`: `<Method> <ticket> <reason>`, for a scenario that may skip while the ticket is open. The scenario skips in the dry run too, with an entry of `.github/allowed-skips.txt` for its test that names the same ticket; the gate fails an advisory line whose ticket no entry for a test of `tools/e2e` names. The `e2e` job checks its live run against `tools/e2e/allowed-skips.txt`, which needs the same entry: checkgotest fails on an entry whose test did not skip, and `.github/allowed-skips.txt` names tests that the live run does not run, so the live run has a file of its own. |
| pending | `tools/e2e/pending.txt`: `<Method> e2e-pending <area>`, for a method that no scenario calls yet. A [release](#releases) refuses a pending line. |

When a commit adds a public method, it adds a line to `pending.txt`, or a scenario that calls
it. To move a method from pending to cloud, add a scenario to `cloudScenarios`, or extend one,
that calls the method with the context of `suite.ctx` and lists it in its `methods`, and remove
the method's line from `pending.txt` in the same commit: a line of a method that a cloud
scenario covers fails the gate, as a stale local-only line does. A cloud scenario that sends an
operation whose `KeyLevel` is `OrganizationLevel` fails the gate too, while
`tools/e2e/keys.yaml` sets `organization_key: false`, as the cloud lane has no
organization-level key: remove the call from the cloud scenarios and list each method that
sends the operation in `local-only.txt` with the reason `org-key`, or set `organization_key:
true` once the lane has the key.

### Against Permit

The `e2e` job of `ci.yml` runs the scenarios against Permit's production API, with the container
PDP pinned by digest (`PDP_IMAGE_PINNED_TAG` and `PDP_IMAGE_PINNED_DIGEST` in the workflow's
`env`); a push to `master`, a release and a manual run with the mode `e2e` require it. Two
advisory legs, the jobs `e2e-latest` and `e2e-cloudpdp` described [below](#the-advisory-legs),
run with it and never fail CI. `.github/workflows/e2e-pr.yml` runs the same jobs
on a pull request from a branch of this repository, in a run that Dependabot did not trigger, by
calling `ci.yml` with the mode `e2e`; a newer push to the pull request cancels its older run.
That lane is outside the check the ruleset requires, but required through the deployment rule:
a pull request into `master` needs a successful deployment to the `integration` environment,
which the lane makes, so a failing lane blocks the merge. A pull request from a fork, or a run
that Dependabot triggered, gets no secrets, so the lane skips it with a notice; a maintainer
merges such a pull request once the lane has run on a branch of this repository that holds its
commits. An outside contributor runs the offline tests and the end-to-end dry run, which CI
runs on their pull request too.

The job runs these steps for its leg, `pinned`. `tools/scripts` tests the scripts offline against
a fake of the Permit API and a stub `docker`, and `tools/cmd/scratchenvs` tests itself against a
fake of the API with a fake clock.

- `.github/scripts/e2e-env.sh create <leg>`: reads the key's project from its scope,
  `GET /v2/api-key/scope`, as scratchenvs does, and fails on a key whose scope is not a project,
  such as an environment-level or an organization-level key; creates the leg's scratch
  environment in that project, reads its API key, masks it with `::add-mask::` before anything
  else, and then exports it with the environment's ID and its project's ID. Without
  `PERMIT_E2E_PROJECT_KEY` it fails on every trigger, so that no run passes without the tests.
- `.github/scripts/pdp-up.sh up`: starts the container PDP as a step, with the environment's API
  key, on `127.0.0.1:7766`, and waits up to 300 seconds of elapsed time for `/healthy`. A
  service container would start before any step, when no key of the run exists yet. `pdp-up.sh
  logs` prints its log without the health checks when the job fails, and `pdp-up.sh down`
  removes it.
- The tests run in the environment, and checkgotest checks their output with
  `-require-file tools/e2e/required.txt -allow-skips tools/e2e/allowed-skips.txt`. Their request
  record is uploaded as the artifact `e2e-record-pinned`.
- The [upgrade test](#the-upgrade-test), after the tests, in the same environment, and checkgotest
  checks its output with `-require-file tools/upgrade/required.txt`.
- `specsnap -check-pdp http://127.0.0.1:7766 -image <image>`, whatever the tests did: fetches the
  PDP's `/openapi.json`, makes its snapshot as `-refresh` does, and fails on any difference from
  `tools/specs/pdp-container.json`, which the models and the fake PDP are checked against, and on
  an image other than the one that `lock.json` records for it. cicheck checks that the step
  comes after the one that starts the PDP, under
  `if: !cancelled() && steps.<id>.outcome == 'success'` with that step's `id`, and that the
  command passes `-image` and has no shell operator, such as `||`, so that a difference fails the
  job.
- `scratchenvs delete -leg <leg>`, built from `tools/cmd/scratchenvs`, in the job's last step,
  whatever the steps before it did: deletes the environment whose key `e2e-env.sh create` wrote
  to `GITHUB_ENV` as `PERMIT_E2E_ENV_KEY` before it sent the create, by its ID and by its key, and
  checks that both are gone. An environment that may still exist is a warning, a line in the job
  summary and a failed step that does not fail the job; see
  [Leftover scratch environments](#leftover-scratch-environments).

Runs of the job do not wait for each other: each works in a scratch environment of its own, and
the daily sweep picks only environments older than 6 hours. A failure of `e2e` on a push to
`master` or in a release fails `CI`, which is posted to Slack: on `master` by
`notify-gate-failure`; in a release by the `notify` job of `release.yml`.

The job runs in the GitHub environment `integration`, which deploys from `master`, from pull
requests (`refs/pull/*/merge`) and from `release/*` branches: a manual run from another branch fails
before its first step. It has no required reviewers, no wait timer and no custom protection rule:
every job that reads the key in it runs unattended, the daily sweep of `scratch-env-sweep.yml`
included, and with one of those rules each would wait for an approval or fail. The jobs read the key
from the organization secret `PERMITIO_SDK_CI_PROJECT_API_KEY`, which the organization shares with
this repository, as `PERMIT_E2E_PROJECT_KEY`: a project-level API key of the CI project, one that
can create, read and delete the project's environments and read their API keys. An environment-level
key cannot; `e2e-env.sh` names the key level that is missing when the API answers 401 or 403. The
lane has no organization-level key (`tools/e2e/keys.yaml`). The scripts read the project from the
key's scope, so no setting names it. They and the tests read the URL of the API from
`PERMIT_E2E_API_URL`, which `ci.yml` sets in its `env`, and have no default.

A called workflow gets only the secrets that its caller passes, whatever their level, so
`e2e-pr.yml` and the `gates` job of `release.yml` each pass `ci.yml` that one secret by name,
`PERMITIO_SDK_CI_PROJECT_API_KEY: ${{ secrets.PERMITIO_SDK_CI_PROJECT_API_KEY }}`. `ci.yml`
declares it under `on.workflow_call.secrets`, with the other secrets that it reads, which no call
passes: actionlint types the secrets of the whole workflow, its own runs too, from that list. A
secret of the same name in the `integration` environment would take precedence over the
organization's, so the environment holds no secret of that name.

An organization secret reaches every job of the repository, so cicheck checks that only an
end-to-end job, in the `integration` environment, and the job `sweep` of `scratch-env-sweep.yml`
read `PERMITIO_SDK_CI_PROJECT_API_KEY`, and only in the `env:` of a step, so that only the steps
that call the API get it; that such a job reads no other secret; that a call of `ci.yml` passes only
that secret, by name, in the modes `e2e` and `release`, and that no call passes `secrets: inherit`;
and that no workflow reads a retired setting: `PERMIT_API_KEY` or `PERMIT_ENV`, the v1 lane's, the
secret `PERMIT_E2E_PROJECT_KEY`, the variable `PERMIT_PROJECT`, or the webhooks `SLACK_WEBHOOK_URL`
and `SECURITY_SLACK_WEBHOOK_URL`. GitHub matches the names of secrets and variables in any case, and
so does cicheck. To run a leg from your machine with such a key, against Permit, or against a local
stack at `PERMIT_E2E_API_URL` that the PDP container reaches too, such as one at
`host.docker.internal`, as `pdp-up.sh` gives the container that URL:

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

### The advisory legs

Two more jobs run whenever `e2e` runs, with the same scripts, the same rule for a missing secret
and the same allowed skips, each in a scratch environment of its own,
`gosdk-ci-<run>-<attempt>-<leg>`, which they delete as `e2e` does.

- `e2e-latest`, the leg `latest`, starts the candidate release of the container PDP, the one the
  pin moves to next: `PDP_IMAGE_CANDIDATE_TAG` pinned by `PDP_IMAGE_CANDIDATE_DIGEST` in the
  workflow's `env`, the newest release that is at least 7 days old. The `spec-drift` job
  compares the digest of Docker Hub's `latest` `permitio/pdp-v2` with the image of the pinned
  snapshot, not with the candidate; a pull request moves the candidate when `latest` is a
  release newer than the candidate and at least 7 days old, with the digest that
  `docker buildx imagetools inspect permitio/pdp-v2:<tag>` prints. Until then,
  once the pin has moved to the candidate, both name the same release. No job runs an image by
  its tag alone. It runs the scenarios of the PDP container, checks them against
  `tools/e2e/required.txt`, and uploads its request record as the artifact
  `e2e-record-latest`. Then `specsnap -check-pdp http://127.0.0.1:7766`, without `-image`,
  compares the spec that this PDP serves with `tools/specs/pdp-container.json`, the snapshot of
  the pinned image. Both images are pinned, so a difference stays until a pin moves: it shows what
  moving the pin must change, and does not fail the job. The step writes the verdict of specsnap,
  which says where the two first differ, to the log and the job summary, and adds a notice. A check
  that did not run, such as one of a PDP that does not answer or of a reply that is no spec, fails
  the job, as a failed scenario does. The leg proves that the SDK works with a release of the PDP
  before the pin moves to it.
- `e2e-cloudpdp`, the leg `cloudpdp`, starts no container: the SDK's clients call the cloud PDP,
  `https://cloudpdp.api.permit.io`, the origin of the URL of the `pdp-cloud` entry of
  `tools/specs/lock.json`. It runs the scenarios of every PDP and
  `container_only_routes_on_cloud_pdp`, and checks them against `tools/e2e/required-cloudpdp.txt`.
  It proves that the decisions work against the cloud PDP, and that each route that only the PDP
  container serves fails there with `ErrContainerPDPOnly`. Its request record stays on the runner,
  and is never an input of apicoverage: its one request to `POST /allowed_url`, of `CheckURL`,
  gets a 404 from a PDP that does not serve that route, which is no end-to-end check of the route.

Both are in `ADVISORY_JOBS`, so a candidate release of the PDP or a change of the cloud PDP that
fails them makes `CI` warn and never fails it, on `master`, in a release or on a pull request.
Each uses the `integration` environment with `deployment: false`: it gets the key, under the
environment's branch policies, but makes no deployment, so that a failure of it cannot stand in
the way of the successful deployment to `integration` that a pull request into `master` needs,
which the `e2e` job makes.

cicheck checks the rules of the legs. Each end-to-end job sets its own leg in its `env` as `LEG`,
one of `pinned`, `latest` and `cloudpdp`, and `e2e` sets `pinned`, as `e2e-env.sh` names the scratch
environment by the leg. It runs `go test` on `./e2e` with `-e2e.leg "$LEG"` and a `PERMIT_PDP_URL`
of its leg's PDP: `http://127.0.0.1:7766`, the container that `pdp-up.sh` starts, or on the leg
`cloudpdp` the origin of the URL of the `pdp-cloud` entry of `tools/specs/lock.json`. It checks the
list of required tests of its leg, deletes its environment in its last step with
`scratchenvs delete -leg "$LEG"`, under `if: always()`, with `continue-on-error: true` and a
`timeout-minutes` of at least 4, reads the key only in `integration`, and checks the spec of the PDP
container that it starts; only on the leg `latest` may that check pass on a difference. The legs
`latest` and `cloudpdp` are in `ADVISORY_JOBS`, and an advisory leg sets `deployment: false`; every leg that starts the PDP container starts a release by its tag, pinned by
digest, `<image>:<tag>@sha256:<digest>`, with a tag other than `latest`; and the leg `cloudpdp`
starts no container and uploads no artifact.

### Leftover scratch environments

Each end-to-end job deletes its scratch environment in its last step, under `if: always()`, with
`continue-on-error: true` and `timeout-minutes: 5`: it builds `tools/cmd/scratchenvs` and runs
`scratchenvs delete -leg "$LEG"`. `e2e-env.sh create` writes the environment's key,
`gosdk-ci-<run>-<attempt>-<leg>`, to `GITHUB_ENV` as `PERMIT_E2E_ENV_KEY` before it sends the
create, so that the step deletes the environment even when the reply to the create was lost or a
step after it failed; without that key, or without `PERMIT_E2E_PROJECT_KEY`, the leg created
nothing, and the step does nothing. scratchenvs deletes the environment by the ID in
`PERMIT_E2E_ENV_ID` once a get of that ID shows its key, and by its key when there is no such ID
or the ID answers 404. The environment is gone only when a get of its ID and a get of its key both
answer 404, as the API may find a deleted environment by its key for a while; while either finds
it, scratchenvs deletes it again. A request that gets no reply, or a reply of 408, 429, 500, 502,
503 or 504, is sent again after the wait that its `Retry-After` asks for, at most a minute, and
never sooner than a backoff that doubles from 2 to 30 seconds, for at most 3 minutes an
environment. An environment that may still exist is a warning annotation with what the API
answered, a line in the job summary and a failed step, which does not fail the job. The scenarios
of `tools/e2e` delete the environments that they create in the same way, by ID and by key.

`.github/workflows/scratch-env-sweep.yml` sweeps up what the jobs left behind, every day at 05:17
UTC and on a manual run. `scratchenvs sweep` lists the environments of the CI project, page by
page, and picks those whose key matches this pattern and that are older than 6 hours, past the
longest job that creates one and GitHub's limit of 6 hours on a job:

```text
^gosdk-ci-[0-9]{1,20}-[0-9]{1,20}-[a-z][a-z0-9]{0,15}(?:-[a-z0-9][a-z0-9-]{0,63})?$
```

That is the key of a leg, `gosdk-ci-<run>-<attempt>-<leg>`, or the key of an environment that a
scenario creates, the same followed by `-<name>`. The CI project is shared with the CI of other
repositories, so the sweep never touches another key: `TestSweepKey` fails when the pattern grows by
one character, and `TestRepositorySweepKeyCoversCI` checks that it covers every key that `ci.yml`
and `tools/e2e` make. The job summary lists each environment that the sweep picked, with its ID, its
creation time and what became of it, and the job sets the outputs `mode`, `found`, `deleted`,
`failed` and `exit`. scratchenvs exits 0 when it listed the environments or deleted them all, 1 when
one may still exist, and 2 when it did not run.

The sweep only lists, unless the repository variable `SCRATCH_ENV_SWEEP` is `delete`: then the
scheduled run, and a manual run with the input `delete` ticked, delete what it picks, each one as
the jobs do. The step passes `-delete` only then, and scratchenvs reads the variable too, so no
other run deletes. An admin turns deletes on once a list-mode run's summary names only this
repository's environments, and turns them off by deleting the variable:

```sh
gh api --method POST repos/permitio/permit-golang/actions/variables \
  -f name=SCRATCH_ENV_SWEEP -f value=delete
gh api --method DELETE repos/permitio/permit-golang/actions/variables/SCRATCH_ENV_SWEEP
```

The job `scratch-env-sweep-notify` posts to the R&D channel, `PERMITIO_RND_SLACK_WEBHOOK_URL`,
after every manual run and after a scheduled run that found a leftover or did not pass, a
cancelled one included; a clean scheduled run posts nothing.
`.github/scripts/scratch-env-sweep-slack.ts` words the message from the outputs of the job
`sweep`, and gives only the counts: the job summary names the environments. It says which of these
happened:

- **found, none deleted**, a notice (`:information_source:`): the run only listed them. The key of
  each names the run that left it, `gosdk-ci-<run>-<attempt>-<leg>`, and the warning of that run's
  delete step says why. Once a summary names only this repository's environments, an admin turns
  deletes on, as above.
- **deleted** (`:wastebasket:`): the run deleted them. Look at the runs that left them, as above.
- **could not all be deleted**, an alert (`:rotating_light:`) with the counts found, deleted and
  still there: the job summary says what the API answered for each one still there. Run the
  workflow again, or delete them by hand in the CI project.
- **did not complete**, an alert: the job `sweep` failed, was cancelled or did not run before
  scratchenvs wrote its result, or scratchenvs exited 2, as when `PERMITIO_SDK_CI_PROJECT_API_KEY`
  is not set or the environments could not be listed. There is no result, which is not a clean
  one. Read the log and run the workflow again.
- **no leftover** (`:white_check_mark:`): only a manual run posts it.

A post that Slack refuses, or a missing webhook on `permitio/permit-golang`, fails the job, and its
last step then posts that the run failed, as [Slack messages](#slack-messages) says.

cicheck checks that the workflow runs on its schedule and on a manual run whose input `delete` is
a boolean that defaults to `false`, that its one call of `scratchenvs sweep` passes
`-older-than-hours` of at least 6 and `-delete="$DELETE"`, that the step's `DELETE` is true only
when `SCRATCH_ENV_SWEEP` is `delete`, that its job `sweep` reads the key, in the `env:` of the
step, and no other secret, and that one job posts to Slack with a script, needs `sweep` alone and
has the `if:` that posts on the runs above. To list the leftovers from your machine, with a
project-level key of the project:

```sh
PERMIT_E2E_PROJECT_KEY=... PERMIT_E2E_API_URL=https://api.permit.io \
  go -C tools run ./cmd/scratchenvs sweep -older-than-hours 6
```

### The upgrade test

[tools/upgrade](tools/upgrade) is a Go module of its own that requires
`github.com/permitio/permit-golang` v1.3.0, the v1 release that this test pins, and v2 and the
tools module through `replace` directives. Its test, `TestUpgrade`, checks that v2 reads what v1
wrote. In a scratch environment, v1 writes 31 objects, of every kind that it writes in an
environment: resources with their actions, action groups, attributes, relations and roles, an
implicit grant of a resource's role, roles, tenants, users, resource instances, relationship
tuples, role assignments, condition sets and their rules, and proxy configs. v1 also writes
projects and environments, which take an organization's API key; the test runs with the
environment's. The values are hostile but legal: unicode, quotes and control characters, `:` and
`/` where the API takes them, empty and nested attributes, an integer beyond 2^53, and the
values of the open enums that v1 can send. v2 then reads each object, and `upgrade.Diff`
compares what v1 sent, the body of its request, with what v2 read, as its model encodes to
JSON: each field that v1 wrote must be there, with an equal value. Both are decoded with each
number as a `json.Number` and compared as decimal values, so no rounding to a `float64` hides a
difference. A read names the arrays whose order the API does not keep, such as the permissions
of a role, and, with the reason, each field that v1 sends as an instruction that the API does
not store, such as `is_role` of a condition set rule, which `upgrade.Without` leaves out; the
test fails when v1 does not send one. Each object is registered in a ledger of the end-to-end
framework before v1 writes it, and the ledger tears the objects down at the end and must
reconcile.

With `-upgrade.dryrun`, it runs offline against the fake of `tools/e2e/fake`, which checks each
body against the spec, in a scratch environment that it creates. The `test` job runs it so, and
checks its output against `tools/upgrade/required.txt` too, the list of the `e2e` job:

```sh
HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9 \
  go -C tools/upgrade test -race -count=1 -p 2 -timeout 5m ./... -args -upgrade.dryrun
```

Without it, `TestUpgrade` runs against the Permit API at `PERMIT_E2E_API_URL`, which `ci.yml`
sets in its `env`, in the scratch environment whose API key, ID and project ID
`.github/scripts/e2e-env.sh create` exports as `PERMIT_E2E_ENV_API_KEY`, `PERMIT_E2E_ENV_ID` and
`PERMIT_E2E_PROJECT_ID`, and skips without the key. The `e2e` job runs it so after the
end-to-end tests, in the same environment, and checks its output against
`tools/upgrade/required.txt`.

The module pins v1.3.0 on purpose, so its Dependabot entry ignores that requirement and updates
the rest. The requirement took v1.3.0, this repository's own release, without the 7-day
cooldown, and moves by hand to each new v1 release, v1.4.0 included.
`.github/vulnscan-trees.txt` leaves it out of the vulnerability scan, as a module that never
ships. Like the consumer module's, its `go.mod` and `go.sum` record what the modules that it
replaces require too, and Dependabot's pull requests for `/` and `/tools` do not update them: a
pull request that moves a requirement of the root or the tools module, such as one of those,
fails its tidy hook and the floor legs of the `test` job, which use `go.mod` and `go.sum` as
committed, until `go -C tools/upgrade mod tidy` is run and its change pushed.

### Test tiers

| Tier | When | What | Required | Alert |
| --- | --- | --- | --- | --- |
| Offline | Every pull request and push to `master` | The tests of both modules, the end-to-end dry run, the dry run of the upgrade test and the tests of the migration skill's scanner, with no network | Yes: `CI` | The pull request's `CI` check |
| Local full stack | Before a release | A maintainer-run local full-stack suite | For a [release](#releases) | The release's harness evidence, which the release workflow checks |
| Production scratch | A push to `master`, a manual run with the mode `e2e`, a release, and a pull request from a branch of this repository | The `e2e` job above, in a scratch environment of Permit's production API | Yes on `master`, in a release and in a manual run; on a pull request into `master`, through the deployment rule | On `master`, `notify-gate-failure`; in a release, the `notify` job of `release.yml`; on a pull request, the lane's `CI` check and its `integration` deployment |
| Production scratch, advisory | Whenever the `e2e` job runs | The [advisory legs](#the-advisory-legs): the scenarios with the candidate release of the container PDP, `e2e-latest`, and against the cloud PDP, `e2e-cloudpdp`, each in a scratch environment of its own | No: they never fail `CI`, and make no deployment | A warning of `CI`, and the failed job in the run |

The code owners, whom `.github/CODEOWNERS` names, own the tiers.

## Dependency updates

Dependabot (`.github/dependabot.yml`) looks for new versions every Monday and opens pull requests
into `master`:

| Entry | What it updates | Commit prefix | Groups |
| --- | --- | --- | --- |
| `gomod` in `/` | The SDK's requirements in `go.mod`. | `deps` | `minor-and-patch`, `security` |
| `gomod` in `/tools` | Every requirement in `tools/go.mod`, the indirect ones too, so the programs its `tool` directives pin move as well. | `deps-dev` | `tooling`, `security` |
| `gomod` in `/tools/upgrade` | Every requirement in `tools/upgrade/go.mod`, the indirect ones too, such as those of v1, except v1 itself, which the [upgrade test](#the-upgrade-test) pins. | `deps-dev` | `minor-and-patch`, `security` |
| `gomod` in `/consumer` | The requirements in `consumer/go.mod`: only the SDK, which it replaces with the repository root, so nothing until it requires another module. | `deps-dev` | `minor-and-patch`, `security` |
| `gomod` in `/skills/permit-golang-v2-migration` | The requirements in `skills/permit-golang-v2-migration/go.mod`: none, as the scanner uses only the standard library, so nothing until it requires a module. | `deps-dev` | `minor-and-patch`, `security` |
| `github-actions` in `/` | The actions in `.github/workflows`, pinned to commit SHAs with version comments. | `deps-dev` | `tooling`, `security` |
| `pre-commit` in `/` | The hooks in `.pre-commit-config.yaml`, pinned to commit SHAs with `# frozen:` comments. | `deps-dev` | `tooling` |
| `npm` in `/.github/scripts` | The packages of the type check, the formatter and the linter of the Slack scripts, in `.github/scripts/package.json` and `pnpm-lock.yaml`, at exact versions, but `@types/node`, which moves by hand with the Node version of `.nvmrc`; see [Slack messages](#slack-messages). | `deps-dev` | `tooling`, `security` |

- A new version gets a pull request only once it is at least 7 days old (the cooldown), and a new
  major version of a Go module once it is 14 days old. A group takes the minor and patch updates
  of its entry; a major update gets a pull request of its own. Each entry keeps at most 5 version
  update pull requests open.
- Security updates are a repository setting; see [Repository settings](#repository-settings).
  Each entry's `security` group puts its security updates in one pull request, which waits for
  no cooldown. Dependabot has no security updates for pre-commit hooks.
- The `go` line of a `go.mod` is the minimum Go version and changes only on purpose. Dependabot
  does not move it or the `toolchain` line to new Go releases, and does not read
  `tools/binaries.lock`. Move the `toolchain` line and `tools/binaries.lock` by hand to the
  newest release that is at least 7 days old; the security message reports
  [newer releases](#newer-releases) of each, `.nvmrc` included. Move `.nvmrc` and `@types/node` in `.github/scripts/package.json` the
  same way, together, and run `pnpm install` in `.github/scripts` to update its lock. A dependency update whose new version needs a newer Go raises
  the `go` line: the Go 1.26.0 test leg then fails, and the pull request is not merged as it is.
- `consumer/go.sum` records the sums of the SDK's requirements too, and Dependabot does not update
  it with the root module's. On a pull request that changes the root's requirements, run
  `go -C consumer mod tidy` and push its change; until then the consumer's tidy hook fails.
- `tools/upgrade/go.mod` and `go.sum` record what the root and tools modules require too, and
  Dependabot does not update them with either. On a pull request that changes the root's or the
  tools module's requirements, such as one of Dependabot's for `/` or `/tools`, run
  `go -C tools/upgrade mod tidy` and push its change; until then its tidy hook and the floor legs
  of the `test` job fail.
- `.github/go.mod` has no entry and no tidy hook: it names no Go module and holds its `module`
  line alone, to keep `.github` out of the module zip. cicheck fails on a `gomod` entry that
  names it.
- v1 gets no dependency updates: it receives no fixes after v1.4.0.

Every Go module that git tracks, outside testdata directories, needs a `gomod` entry for its
directory and a hook in `.pre-commit-config.yaml` whose entry is `go mod tidy -diff` (the root)
or `go -C <dir> mod tidy -diff`. When you add a module, add both. Only an entry without a
`target-branch` counts. cicheck fails when a module lacks one, when an entry names no module, when
any of an entry's cooldown days is shorter than the times above, and when a cooldown has an
`include` or `exclude` list. Run it as the [CI](#ci) section shows.

CI checks the message of every commit of a pull request, Dependabot's included. The test
`TestCheckCommitMsgDependabot` in `tools/scripts` checks that the messages Dependabot writes for
these entries pass.

## Errors and redaction

`errors.go` holds `Error`, which a failed call returns or wraps, and the sentinel errors. The SDK
creates an `Error` only through the unexported constructors there, which the transport
(`transport.go`) calls: for a reply with an error status, for a reply in 200-299 it cannot
decode, and for a request that got no complete reply.

- To add a sentinel, declare it in the `var` block of `errors.go`, with a doc comment and a text
  that starts with `permit: `, and add it to the `sentinels` table of `errors_test.go`. A sentinel
  that stands for a status also gets a case in `Error.Is`. Then rewrite the surface snapshot and
  add the sentinel to `CHANGELOG.md`.
- Credentials are replaced when an `Error` is created, never when it is printed. Each client owns
  a `redact.Set` (`internal/redact`) that holds its API key when it has at least 16 bytes, and
  each credential of at least 8 bytes that its calls send, or that their replies return under
  the `ReplyCredentials` of their operation; a placeholder credential in a test needs 8 bytes or
  more to be replaced.
  The constructors replace its members, and what the stateless patterns of `redact.Scrub` find, in
  the fields they read from the reply, in the body they keep and in the text of the cause. No
  package-level variable holds a credential.
- The transport adds the credentials that a reply in 200-299 returns to the client's
  `redact.Set` with `Set.AddFields`, so that the client's later errors and log lines replace them
  too: only the strings, at any depth, under a field that the operation names in the
  `ReplyCredentials` of its `rest.Op` in the [operation registry](#operation-registry). No value
  joins for the name of its key alone, so that the Set does not grow with the data that the
  client reads, such as an attribute of a user named `password`. When a reply holds a credential
  of the account, a `models.Secret` of its `ResponseModel`, such as the secret of an API key, name
  its field there; the credentials of a user, such as those of an Elements login, stay out of the
  Set. `TestRepositoryReplyCredentials` (`tools/drift`) fails when the `ReplyCredentials` of an
  operation differ from the fields of its `ResponseModel` that hold a `models.Secret` and the
  `left_out_credentials` of the rows of `model-map.yaml` of the types that it holds, other than
  for an operation that it lists as one that returns the credentials of a user. A credential that
  the SDK has no use for, such as the PDP's key in the list of the PDP configs, is left out of
  the model rather than read into a `models.Secret`, and listed in `left_out_credentials`, as
  [Model drift](#model-drift) says.
- A model that holds a credential that the API returns, such as the secret of an API key, holds
  it in a `models.Secret`, which wraps a `redact.Secret`: it prints and encodes the marker in
  place of the credential, and its `Value` method returns it. The round trip of the drift tests
  expects the marker in its place; see [Model drift](#model-drift).
- A credential that a request sends, such as the secret of a proxy config, a
  `models.ProxySecret` of `models.Secret` values, is held the same way, so the model's own JSON
  holds the marker: the method builds the body from the credentials that `Value` returns, as
  `proxySecretBody` (`proxy_configs.go`) does, and adds each to the client's `redact.Set` with
  `Set.Add` before it sends the request, so that an error reply whose body echoes the credential,
  in a field or in a message, holds the marker in its place.
- When a route's body holds a credential in a field whose name holds none of the credential
  words of `redact.Scrub`, such as the `redirect_url` of an Elements login, list the field in the
  `SensitiveBodyFields` of the route's `rest.Op`: the transport passes them, with its
  `ReplyCredentials`, to `redact.Scrub`, which then replaces the field's values in the error
  bodies of that route. Scrub finds a field such as `token` or `webhook_secret` by itself. The
  values of `SensitiveBodyFields` never join the client's `redact.Set`.
- `FuzzScrub` (`internal/redact`) and `FuzzError` (the root package) check that no key reaches an
  error. `go test` runs their seeds, in `testdata/fuzz`; to search for new inputs, run one, for
  example `go test -run '^$' -fuzz '^FuzzError$' -fuzztime 1m .`, and add each input that fails
  to `testdata/fuzz` with the fix.

## Logging

Only `internal/logging` logs. depguard fails an import of `log` outside `internal/logging` and
`options.go`, which declares `WithLogger`, and of `log/slog` outside those two, `internal/redact`
and `models/secret.go`, for the `LogValue` of their `Secret` types, and test files, which record
what the SDK logs with slog's handlers. Each client has a `logging.Logger`, which wraps the handler
of the caller's logger in one that replaces the members of the client's `redact.Set`, and what the
stateless patterns of `redact.Scrub` find, in every part of a line. To log something new, add a
method to `logging.Logger`, test it there, and list its attributes in the documentation of
`WithLogger`:

- Its message is a constant that starts with `permit: `: sloglint fails a message that is not
  static, and an attribute key on its forbidden list (api_key, token, authorization, password,
  secret).
- A Debug line says what a request did: its route template, status, attempt, duration and error,
  never a header or a body. The transport writes one for each attempt. The line reports the HTTP
  attempt: a reply in 200-299 that `do` or `doList` cannot decode is the error of the call, and
  not of the line, which has its status and no error.
- Warn is for warnings about the configuration only, each logged once, from `New`.

No go.mod of the repository requires zap, so the zapslog example of `WithLogger`,
`internal/logging/testdata/zapslog_example.go.txt`, builds in a module of its own. The `docs` job
runs these commands; locally, they need the network for the module proxy:

```sh
dir=$(mktemp -d)
cp internal/logging/testdata/zapslog_example.go.txt "$dir/main.go"
go -C "$dir" mod init example.com/zapslogexample
go -C "$dir" mod edit -require=github.com/permitio/permit-golang/v2@v2.0.0 \
  -replace=github.com/permitio/permit-golang/v2="$PWD"
go -C "$dir" get go.uber.org/zap@v1.28.0 go.uber.org/zap/exp@v0.3.0
go -C "$dir" mod tidy
go -C "$dir" run .
```

Dependabot does not see those two versions, which the `docs` job sets in `ZAP_VERSION` and
`ZAP_EXP_VERSION`: move them by hand to the newest release that is at least 7 days old.

## Adding a client option

`options.go` holds the options of `permit.New`, each a `With` function that returns an `Option`,
and it is the one file that reads the environment: forbidigo fails `os.Getenv` and
`os.LookupEnv` anywhere else. To add an option:

1. Write its `With` function in `options.go`, with a doc comment that gives its default and what
   it rejects. The option sets a field of `settings`. For an argument that the SDK cannot use, its
   `apply` returns a `*configError`, so that `New` returns an error that matches
   `ErrInvalidConfig` and sends no request. The text the option prints must not hold a
   credential.
2. Give each check a rule in `internal/validate`: an ID that never changes and a one-line message,
   in the sorted `rules` list. Rewrite `testdata/validation-rules.txt` with
   `go test -run TestValidationRules -update .`; diff mode counts a new ID as a breaking change.
3. Add the option to `optionEffects` in `options_test.go`: the option with a value other than the
   default, how to read its setting from a `Client`, the value the option gives it, and, in
   `unset`, values of the option that keep the default, such as `WithLogger(nil)`.
   `TestOptionsHaveEffect` lists the exported `With` functions through `internal/surface` and
   fails for one without an entry; its count sentinel fails when the two lists differ.
4. Add each input that the option rejects to `TestInvalidConfiguration`, rewrite the surface
   snapshot, and add the option to `CHANGELOG.md` and `MIGRATION.md`.

## Operation registry

`internal/rest` holds a `rest.Op` for each operation that the SDK sends, in `defaultOps`
(`internal/rest/ops.go`): its ID, the operationId of the spec and the `op` of its row in
`tools/specs/coverage.yaml`; its method; its route, the spec's path template; and the facts about
it that the transport and the checks before a request read, so that no fact is kept in a list of
its own:

| Field | Meaning |
| --- | --- |
| `Idempotent` | A retry may send it again after a 500, 502, 503 or 504 reply or a request without a complete reply: the GET, PUT and DELETE operations, a PATCH that sets the fields it names to the values it gives, and the PDP's decisions. |
| `Facts` | A route of the facts API that the PDP container also serves under `/facts`: its route starts with `/v2/facts/{proj_id}/{env_id}/`, and with `WithFactsViaPDP` the call goes to the container, along the route that `Op.ViaPDP` gives. Not set rules, user invites or proxy configs, which only the API serves. |
| `WaitsForSync` | The PDP container can hold its answer until the change reaches its policy. Only a `Facts` operation can wait. |
| `ContainerOnly` | Only the PDP container serves it; the cloud PDP answers 404 with an empty body. |
| `KeyLevel` | The narrowest API key that may call it: `EnvironmentLevel`, `ProjectLevel` or `OrganizationLevel`. |
| `DeleteSelf` | A DELETE whose path names the object it deletes, so that a 404 means the object is gone already. Not a removal whose body names what it removes. |
| `NoRetry` | Never sent twice, not even after a 429, such as rotating an API key. |
| `RetryConflict` | A 409 means that a concurrent request created the object that it creates or replaces first, and the API changed nothing, so a retry sends it again after a 409, which replaces that object: the `PUT` of a user. Only an `Idempotent` operation can have it. |
| `SensitiveBodyFields` | Fields of its bodies, other than its `ReplyCredentials`, that hold a credential under a name in which `redact.Scrub` finds no credential word, such as the `redirect_url` of the login of Permit Elements. Their values are replaced in the bodies of its error replies, and never join the client's `redact.Set`. |
| `ReplyCredentials` | Fields of its replies in 200-299 that hold a credential of the account, a `models.Secret` of its `ResponseModel` or a field that the model leaves out so that the SDK never reads it: every string inside them joins the client's `redact.Set` for the life of the client, and is replaced in the bodies of its error replies. Only the reads of API keys (`secret`), of proxy configs (`secret`), of the statistics of an environment and of the list of its PDP configs (`client_secret`, `opal_server_access_token`) name any. No other value of a reply joins the Set, also one under a key that names a credential: not those of the data that the client reads, such as the attributes of users and resources or the audit logs (`list_audit_logs`, `get_detailed_audit_log`), not those of the PDP's decisions and lists, which can echo the request, and not the credentials of a user that the login of Permit Elements returns, so that the Set does not grow with the data that the client reads or with logins. Only an operation with a `ResponseModel` names them. |
| `MaxPerPage` | The largest `per_page` of a list operation, or 0. |
| `CountsUnlisted` | The `total_count` of a reply of the list counts items that the API leaves off its pages after it cut them, such as the operation approvals that the user of a login may not review, so a page inside the count can hold fewer items than it asked for, or none, and an All method reads on past it up to the page whose number times its size reaches the count. Only a list, an operation with a `MaxPerPage`, can have it. |
| `RequestModel`, `ResponseModel` | The names of the types of `models` that its request and reply bodies hold, or empty; an operation of the PDP names the type of the root package that its request holds, such as `CheckRequest`, and no `ResponseModel`, as the SDK reads the reply itself: `allow` of a decision, or the entries of the permissions of a user, of the authorized users or of the tenants; a list of the PDP whose items are a type of the root package, such as `LocalRoleAssignment`, names none either, as its reply holds no type of `models`. A request that is a JSON array of the type names it after `[]`, such as `[]CheckRequest`, and so does the reply of an operation that is not a list, one without a `MaxPerPage`, when it is a JSON array of the type, such as the `[]ConditionSetRuleRead` of the create of a condition set rule. An empty one for a body that the spec gives as JSON needs an entry in `tools/drift/allow.yaml` that says why; see [Model drift](#model-drift). |

A `*permit.Client` holds the registry, `rest.Default()`. The registry fails on an operation that
is not valid, such as one without a key level, `DeleteSelf` on another method than DELETE,
`WaitsForSync` without `Facts`, `Facts` on a route outside `/v2/facts/{proj_id}/{env_id}/`,
`NoRetry` with `Idempotent` or `RetryConflict` without `Idempotent`, `CountsUnlisted` without
`MaxPerPage`, `ReplyCredentials` without a `ResponseModel` or with a field that is empty or only
`-` and `_`; on two operations with one ID;
and on a route of `defaultOps` that starts with `/__test/`. `TestRepositoryWaits`, in
`tools/drift/waits_test.go`, fails unless an operation is `WaitsForSync` exactly when the PDP
container waits on its route, one of the routes
under `/facts` that `pdp-container.json` lists; see [Model drift](#model-drift).
`TestRepositoryRegistry`, in `tools/registry_test.go`, checks each operation of `rest.Default()` against `tools/specs`: its ID
is the op of a planned or covered row of `coverage.yaml`, its method and route are those that a
spec lists for the ID, or those of the row when the row is `sdk_only`, and its `RequestModel` and
`ResponseModel`, after the `[]` of a JSON array, name exported types of `models` or of the root
package; the `ResponseModel` of a list, an operation with a `MaxPerPage`, names the type of its
items without `[]`. `TestOperationMap` fails when a wire case names an operation that the registry
does not hold.

A test that needs an operation the SDK does not have, such as to check the transport, builds its
client with `newTestClient` (`export_test.go`), which takes test-only operations, whose routes
start with `/__test/`. That client's registry holds `rest.Default()` and the test's operations,
and no other registry holds them, so a test-only operation never reaches an application. The
request record leaves out requests to these routes.

## Wire encoding

`internal/wire` writes and reads what goes over the wire, one way for each shape:

- request bodies with `wire.Encode`: `encoding/json`, with `<`, `>` and `&` as they are;
- reply bodies with `wire.Decode`, which keeps a number that it reads into an `any` as a
  `json.Number`, and fails on an empty body or on a second value after the first;
- list replies with `wire.DecodeList`, which reads a bare array or the paginated envelope by the
  first byte, never by trying one shape and then the other;
- queries with `wire.Query`, which sorts the parameters, repeats the key of a list, leaves out a
  parameter that is not set, never sends a parameter of `wire.DeprecatedParams`, and writes a
  `float64` with 64 bits, as `encoding/json` does;
- paths with `wire.Path`, which escapes each path parameter on its own with `url.PathEscape`, and
  returns a `*wire.PathError`, with the validation rule `path.segment.empty` or
  `path.segment.dot`, for an empty parameter or one that is `.` or `..`, and then
  `path.segment.unsendable` for one that holds a `/`, a `?`, a `#`, a `%`, a backslash or an ASCII
  control character, which no escaping keeps in one segment on the way to the API, before anything
  is sent.

`TestRepositoryDeprecatedParams`, in `tools/registry_test.go`, checks `wire.DeprecatedParams`
against the specs: it lists every query parameter that a spec marks deprecated, and no parameter
that an operation takes without marking it deprecated. `FuzzQuery` and `FuzzPath` check that a
query and a path read back as what was put in; `go test` runs their seeds, in
`internal/wire/testdata/fuzz`, and you search for new inputs as for `FuzzScrub`, as
[Errors and redaction](#errors-and-redaction) shows.

## Adding or changing an API method

There is no code generator to run: the models in `models/` are written by hand, and the
[drift tests](#model-drift) check them against the snapshots of the Permit API's specs. The
projects of the organization follow each step below, so their files show how: `projects.go`,
`models/projects.go`, `projects_wire_test.go`, `projects_test.go`, `example_projects_test.go`
and `tools/e2e/projects_test.go`. The resources of an environment show a service whose calls act
on the environment of the client's scope, and a list whose options filter it: `resources.go`,
`models/resources.go`, `resources_wire_test.go`, `resources_test.go`,
`example_resources_test.go` and `tools/e2e/resources_test.go`.

1. Find the operation in the spec snapshots, `tools/specs/*.json`, and its row in
   `tools/specs/coverage.yaml`.
2. Write or extend the model in `models/`, its row in `tools/drift/model-map.yaml`, and for a new
   type its value in `modelTypes`; see [Model drift](#model-drift). Give each field the type that
   says what the API does with it:
   - A field of an update model that the API accepts null for is a `models.Optional[T]`, tagged
     `omitzero`: its zero value leaves the field out, so the API keeps what it stores,
     `models.Null[T]()` sends null and `models.Some(v)` sends `v`. Use it only where the API
     accepts null, the fields whose row has `null_policy: accepts`. Encoding an unset `Optional`
     fails, so a field tagged `omitempty`, or not tagged, fails instead of sending null.
   - A nested map that the API rejects null for is a plain map, tagged `omitzero`: nil leaves the
     field out, and an empty map that is not nil sends `{}`.
   - An enum is an open enum, as `models.AttributeType` in `models/enum.go` is: a string type,
     a constant for each value whose name starts with the type's name, such as
     `AttributeTypeString`, and a `Known` method, without an `UnmarshalJSON` that rejects a
     value the SDK does not know. Check it in `TestOpenEnums` (`models/enum_test.go`), which
     fails for a type with a `Known` method that it does not check.
   - Attributes, and any other map of JSON values, are `models.Attributes`, which keeps each
     number as a `json.Number`; a timestamp is a `models.Time`, which reads RFC 3339 with or without
     a zone; a property that is a string or a list of strings is a `models.StringOrList`, which
     keeps the form that it was made or decoded in; and a credential that the API returns, such as
     the secret of an API key, is a `models.Secret`, which prints a marker in place of it.

   `models/testdata/golden` holds the bodies that each kind of `Optional` field, and a map
   tagged `omitzero`, encode to, and both supported Go versions must write them byte for byte.
   `FuzzOptional` and `FuzzAttributes` check that a body decodes and encodes back by value, and
   `go test` runs their seeds, in `models/testdata/fuzz`.
3. Add the method, and its `rest.Op` to `defaultOps` in `internal/rest/ops.go`, with the fields
   that the [operation registry](#operation-registry) lists. A method of the Permit API belongs
   to the service of what it acts on, a struct `<Area>Service` in `<area>.go` that holds the
   client, such as `ProjectsService`, which a field of `Client` holds, set in `New` and tagged
   `json:"-"`, as a `Client` holds no data. A method takes a `context.Context` first, then the
   keys of its route's placeholders in the route's order, then a request body as a value of its
   model, such as `models.ProjectCreate`. The method makes its call with one
   of the functions of `transport.go`: `do` for a reply that holds an object and `doNoValue` for
   one whose body it does not read. A List method takes a `*ListOptions`, or a pointer to an
   options struct that embeds `ListOptions` when the route has filters, calls `listPage` of
   `page.go`, with the list's shape and a copy of the options, and returns its `*Page[T]`; its
   All method takes the same options and returns the iterator of `all`. A method that takes a
   `*ListOptions` copies it with `listOptions`; a method whose options struct has filters copies
   the whole struct itself, with a nil opts as the zero struct, as `localRoleAssignmentsRequest`
   does, and passes its `ListOptions`. A list that the API filters by the attributes of its items,
   with query parameters `attr_<name>` that `sdk_only_params` of `coverage.yaml` lists, has an
   `Attributes []AttributeFilter` in its options struct, whose filters `AttributeEquals` builds
   and `addAttributeFilters` (`page.go`) checks and adds to the query before any request, as
   `tenants.go` and `resource_actions.go` do.
   Two of the fields decide when a call sends the request again: `Idempotent` for an operation
   that does the same when it is sent twice, which a call sends again after a 429, a 500, 502,
   503 or 504, or a request without a complete reply; `NoRetry` for one that a call never sends
   twice, not even after a 429, such as rotating an API key; and neither for any other
   operation, such as a create, which a call sends again after a 429 only, as the server did not
   act on it. A method that fills `{proj_id}` or `{env_id}` from the client's scope, rather than
   from its parameters, gets them from `c.scopeFor(ctx, opID)` (`scope.go`), which reads the
   placeholders of the operation's route, not its `KeyLevel`: a route with `{env_id}` needs a
   project and an environment, one with `{proj_id}` alone a project, and one with neither no
   scope and no lookup. When the scope lacks what the route needs, `scopeFor` returns an error
   that matches `ErrInvalidConfig`, and the call sends no request for the operation; without
   `WithScope`, the lookup of the scope may come first. A method whose route's placeholders
   start with `{proj_id}` and `{env_id}`, as those of each route of the schema of an environment
   do, puts them before its parameters with `c.inScope(ctx, r)` (`scope.go`), and its All method
   returns the iterator of `allInScope` (`page.go`), which gets the scope in each loop, before
   the first page, as `resources.go` does. A method of the facts API instead gets
   its request from `facts.prepare` (`facts.go`), with the parameters that follow `{env_id}`:
   with `WithFactsViaPDP` the call goes to the PDP container under `/facts` and needs no scope,
   and without it to the API, with the scope that `c.inScope` puts in. A call through a copy
   that waits for sync carries the wait's headers, and fails with an error that matches
   `ErrInvalidConfig`, sending nothing, without `WithFactsViaPDP`, for an operation that is not
   `WaitsForSync`, for a timeout less than zero and for a `SyncOption` that is not valid, in any
   place among the options. A facts service holds a `facts` and has a `WaitForSync` method that
   returns a copy of the service with `facts.withWait`, as `TenantsService` (`tenants.go`) does.
   Its List method checks `c.checkOpen()` before its options, so that a closed client returns
   `ErrClosed` first; its All method returns the iterator of `factsAll` (`facts.go`), which calls
   `facts.direct` on each loop, so that a closed client yields `ErrClosed` first, and then reads
   the pages of `all` for the PDP container or of `allInScope` for the API, so that the iterator
   sends nothing until a loop asks for an item. When its options can be invalid, such as an
   attribute filter, All returns instead an iterator that yields `ErrClosed` after `Close` and
   else the error of the options, as `TenantsService.All` does.
4. Document it, with the phrases that `docRules` asks of it, the errors it returns and how its
   request is sent again. Give a new service type, and a new decision method, an Example with an
   output comment in `package permit_test`, whose routes `TestMain` (`main_test.go`) registers,
   and list a decision method in `decisionMethods`; see [API reference](#api-reference).
5. Add a wire test case for the method, in the `<area>Cases` function of `<area>_wire_test.go`
   that `wireCaseLists` lists, and a fixture with the API's reply, in `testdata/replies` as
   `<operationId>.<status>[.<variant>].json`, which the drift tests check against the spec, and
   rewrite the surface snapshot; see [Wire tests](#wire-tests), [Model drift](#model-drift) and
   [Public surface and wire cases](#public-surface-and-wire-cases). The cases of an area send keys
   that the path escapes, such as `a b` and `50|é`, and a key with a leading dot, `.hidden`,
   which it sends as it is, and give each method an error reply of the API with the error it
   returns: a 404 that matches `ErrNotFound` for a Get, a 409 that matches `ErrConflict` for a
   Create, and a 422 whose `Detail` names the field. The tests of `<area>_test.go`, in
   `package permit`, check what one case cannot: that All reads 31 items at a `PerPage` of 30,
   up to the empty page, with the `collect` and `arrayOf` of
   `page_test.go`, which take items of any type; the keys of the path that the path escapes, and
   an empty key, `.`, `..` and a key that holds a `/` or a `%`, which fail before any request;
   that a `DeleteSelf` delete returns nil for a 404; the bodies of creates and updates byte for byte
   with `ExpectBytes` and golden files in `testdata/golden`, with each state of an `Optional` field;
   the retries of each kind of operation; replies in 200-299 that are not the model; and `ErrClosed`
   after `Close`. Add each new test to `.github/required-tests.txt`.
6. Rewrite `testdata/operation-map.json` and the tables of `README.md`, with
   `go test -run '^Test(OperationMap|ReadmeTables)$' -update .`, mark the operation's row of
   `tools/specs/coverage.yaml` covered, and run the API coverage report; see
   [API coverage](#api-coverage) and [API reference](#api-reference).
7. Cover the method in a cloud scenario, or list it in `tools/e2e/pending.txt`, or in
   `tools/e2e/local-only.txt` with a reason and the phase of the local harness that proves it,
   such as `ProjectsService.List org-key api.projects` for a method that needs an
   organization-level API key, and `ProjectsService.Delete account-level-write api.projects` for
   one that would change what the cloud lane runs in; see [End-to-end tests](#end-to-end-tests).
   Name the subtest of a new scenario in `.github/required-tests.txt`, and in
   `tools/e2e/required.txt` when a run against the PDP container selects it.
8. Add its entries to `CHANGELOG.md` and `MIGRATION.md`, and remove what the `MIGRATION.md` entries
   cover from `tools/migration/pending.txt`; see
   [Public surface and migration](#public-surface-and-migration).

A call sends its request again as `internal/transport/retry.go` decides from the operation's
fields, and each attempt has its own Debug line and line of the request record. A wire test
against `mockpermit` registers a reply for each attempt, since the server fails a test that sends
more requests to a route than it has replies; a test about one attempt gives its client
`WithRetry(RetryPolicy{})`, which sends each request once. To test the retries of an operation,
and the waits between them, call it in a `testing/synctest` bubble with an in-memory
`http.RoundTripper` that `WithHTTPClient` passes, as `retry_test.go` does: the bubble's clock
moves only while every goroutine in it waits, which a request over a network connection never
lets it do, so a wait of seconds takes no real time and is exact.

## Releases

v2 is not released yet. A release of v2 is a version `v2.<minor>.<patch>` that follows the
support policy of [README.md](README.md#support-policy). A release candidate of it,
`v2.<minor>.<patch>-rc.<n>`, comes first when the release needs trying out, as `v2.0.0-rc.1`
does before `v2.0.0`. Before a release, in a pull request:

- `Version`, in `version.go`, is the version without its `v`, such as `2.1.0`, also for its
  release candidates. `TestVersion` checks that it is a semantic version, and
  `TestVersionMatchesModulePath` that its major version is that of the module path.
- The version's heading in `CHANGELOG.md` no longer says `(unreleased)`; a release candidate may
  keep it. A release that raises the `go` line of `go.mod` is a minor release, and its entry says
  so in a compatibility note.
- `tools/migration/pending.txt` and `tools/e2e/pending.txt` have no line other than blank lines
  and comments, and `apisurface -mode release` passes: gorelease checks that the version follows
  from the changes since the newest earlier tag of v2; see [Breaking changes](#breaking-changes).

### Publishing a release

The release workflow, `.github/workflows/release.yml`, is the one way to publish a version: it
publishes with the token of the release GitHub App, whose key the `release` environment holds.
The `release-dryrun` job of CI runs the checks of a release that need no release on every pull
request, and the tag watchdog reports a tag created outside the workflow; see
[Checking a release](#checking-a-release) and [Tags created by hand](#tags-created-by-hand). Once
`CI` of the push to `master` succeeded on the commit to release:

1. Run the local full-stack suite on that commit, on the Go releases of the test legs of CI
   (`GO_FLOOR`, `GO_126` and `GO_127` in the `env` of `ci.yml`), and write the summary of its
   report, the harness evidence: the commit, the report's SHA-256, the Go releases it ran on and
   the phases that passed, which include the phase of each line of `tools/e2e/local-only.txt`:

   ```json
   {"sdk_commit": "<the commit>", "report_sha256": "<the SHA-256 of the report>",
    "lanes": ["go1.26.0", "go1.26.12", "go1.27.5"], "passed_phases": ["api.api_keys", "api.projects"]}
   ```

2. Run the workflow from `master` with the tag and the harness evidence:

   ```sh
   gh workflow run release.yml --ref master -f version=v2.1.0 \
     -f harness_evidence="$(cat evidence.json)"
   ```

3. Approve the `draft` job in the `release` environment once the SHA-256 of the report matches
   the `report_sha256` that the `validate` job printed, and the `publish` job once the draft's
   notes and assets are right. The environment's required reviewers are the team that
   `.github/CODEOWNERS` names: a member of the team approves each job, the one who ran the
   workflow included.

Its jobs run in order, and each stops the release when it fails, except `gates`, whose result
`coverage` decides from `CI` and the `e2e` job, and `notify`, which posts the result. Nothing in
it is cached.

| Job | What it does |
| --- | --- |
| `validate` | `releasecheck validate`, below, and `apisurface -mode release`, whose list of incompatible changes, allowed after a release candidate, goes to the notes. |
| `gates` | Calls CI with the mode `release`: the pull request checks and the end-to-end jobs, the [upgrade test](#the-upgrade-test) of the `e2e` job included, and the secret scan of the commits since the last release; see [CI](#ci). |
| `coverage` | `releasecheck e2e`, below; `apicoverage -release` with the record of the `e2e` job, which fails on a planned row and on a covered row without end-to-end evidence (see [API coverage](#api-coverage)); the [vulnerability scan](#vulnerability-scan), whose report the release keeps; and the CycloneDX SBOM of `go.mod`, `permit-golang-<tag>.cdx.json`, which `.github/scripts/trivy.sh sbom` writes with the Trivy that `tools/binaries.lock` pins. Trivy runs here, with a read-only token, and not in `draft`, which can sign. |
| `draft` | Builds the module zip of the commit for the tag with `zipcheck -version -out`, which checks it and prints its `h1:` hash; writes the notes from the version's section of `CHANGELOG.md`, and `SHA256SUMS` of the zip and of the SBOM and the vulnerability report that `coverage` wrote; attests with `actions/attest` the build provenance of the zip and the SBOM, and the SBOM of the zip; and creates a draft release at the commit with these assets, through `.github/scripts/release-github.sh draft`. An attestation that fails fails `draft`, so `publish` never runs and nothing is public. A draft creates no tag, and its assets can be checked before publishing locks them. |
| `publish` | Publishes the draft with the token of the release GitHub App, through `release-github.sh publish`, which creates the tag at the commit: a release candidate as a prerelease that is never the latest release, any other version as the latest. |
| `verify` | Checks the version as an application gets it, through `.github/scripts/release-verify.sh`; checks the build provenance and the SBOM attestations of the release's zip with `gh attestation verify`, as a user does but by the exact signer identity, `release.yml` at `refs/heads/master`, and for the run's commit; and gives the exit code of `release-verify.sh` and the outcome of the check of the attestations as outputs, for `notify`. The tag watchdog checks a v2 tag by the provenance attestation of its zip; see [Tags created by hand](#tags-created-by-hand). |
| `notify` | Once every other job has ended, whatever their results, the run cancelled included: `.github/scripts/release-slack.ts` posts the release's result to Slack, which the `notify-gate-failure` job of the called CI, which runs on a push only, does not. When every job passed, it announces the tag, its release, its page on `pkg.go.dev`, and whether it is the Latest release or a release candidate. Otherwise it says that the release failed and how each job ended, and, when `verify` did not pass, why: a version that does not verify, which must be retracted in the next patch release; a check that did not run, such as when `sum.golang.org` does not answer, after which the `verify` job is run again; or attestations that did not verify. A failed `gates` alone is no failure. No job needs it, so it cannot stop a release; see [Slack messages](#slack-messages). |

The workflow reads these settings by name: the `release` environment, which deploys only from the
branch `master`, so `draft` and `publish` run from no other ref, and whose reviewers, the team that
`.github/CODEOWNERS` names, approve both, with no bypass for administrators; it holds the variable
`RELEASE_APP_CLIENT_ID` and the secret `RELEASE_APP_PRIVATE_KEY` of the release GitHub App, and
nothing else; the `integration` environment of the end-to-end jobs and the organization secret
`PERMITIO_SDK_CI_PROJECT_API_KEY`, which `gates` passes to the CI it calls; and the organization
secret `PERMITIO_RND_SLACK_WEBHOOK_URL`. Without the App's settings, `publish` fails before it asks
for a token, and the draft stays a draft. A run that fails before `publish` leaves at most a draft,
which only maintainers see: delete it, fix the cause in a pull request, and run the workflow again.

### Checking a release

`tools/cmd/releasecheck` checks a release, and `go -C tools doc ./cmd/releasecheck` describes
every rule:

- `validate`, before the gates: the tag is a v2 release tag as a whole string,
  `^v2\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-rc\.[1-9]\d*)?$`; it is `v` and `Version`, or a release
  candidate of that version; the commit is the head of `master`; `CI` of its push to `master`
  succeeded, in the latest attempt of the newest run of `ci.yml` for the push (a scheduled or
  manual run does not count, as it may skip the pull request checks); `CHANGELOG.md` has the
  version's section; `tools/e2e/pending.txt` is empty; and the harness evidence is of the commit,
  covers each Go release of CI's test legs and lists each local-only phase as passed. Empty
  harness evidence stops it as a check that did not run, exit 2.
- `e2e`, after the gates: `CI` and the `e2e` job of the run succeeded, whatever the advisory jobs
  did, and the request record of the `e2e` job is of a run that passed and holds at least as many
  live requests as `tools/e2e/required.txt` lists scenarios (a count sentinel).
- `notes`: prints the release notes.
- `watchdog`, in `.github/workflows/tag-watchdog.yml`: the release rules published each version
  tag, as [Tags created by hand](#tags-created-by-hand) says.
- `lanes`: prints the Go releases of the test legs of `ci.yml`, which `validate` requires in the
  harness evidence, for the dry run below.

It exits 0 when every check passed, 1 when one failed, and 2 when it did not run, such as on empty
or malformed harness evidence. Run it from the repository root:

```sh
go -C tools build -o ../bin/releasecheck ./cmd/releasecheck
sha=$(git rev-parse HEAD)
gh api "repos/permitio/permit-golang/actions/workflows/ci.yml/runs?head_sha=$sha&event=push" \
  >bin/ci-runs.json
bin/releasecheck validate -tag v2.1.0 -sha "$sha" -master "$(git rev-parse origin/master)" \
  -ci-runs bin/ci-runs.json -evidence evidence.json
bin/releasecheck notes -tag v2.1.0
```

`release-verify.sh` downloads the version with `go mod download` from the module proxy that
`GOPROXY` names, which checks it against the checksum database, checks that the hash of the zip
the proxy serves is the one that `draft` built, and checks that zip with `zipcheck -zip`. It
exits 0 when the version verifies; 1 when it does not, such as when the checksum database rejects
it with a checksum mismatch, and the version must then be retracted, as below; and 2 when it did
not run, such as when the checksum database does not answer for the version after its attempts,
which says nothing of the version: run it again later. Anyone can verify a release the same way,
with the `h1:` hash that `zipcheck -zip` prints for the zip of the release's assets, and check
the zip's provenance and SBOM attestations with `gh attestation verify`, as
[Verify a release](README.md#verify-a-release) in the README says:

```sh
go -C tools build -o ../bin/zipcheck ./cmd/zipcheck
bin/zipcheck -zip permit-golang-v2.1.0.zip
GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org \
  .github/scripts/release-verify.sh github.com/permitio/permit-golang/v2@v2.1.0 h1:...
```

`.github/scripts/release-dryrun.sh <sha>` runs the checks of a release that need no release, on
the commit `<sha>`, which must be `HEAD`, and the `release-dryrun` job runs it on every pull
request, on its head. It never tags, creates a release or reads a secret, and needs no network:

- `releasecheck validate` with the tag `v<Version>-rc.1`, a release candidate of the committed
  version, whose section of `CHANGELOG.md` may still say `(unreleased)`, and with a run of CI and
  harness evidence that it makes up to pass, so that the tree decides: the version, the
  changelog, `tools/e2e/pending.txt` and the lists that `validate` reads. The evidence names the
  Go releases that `releasecheck lanes` prints, those of the `GO_FLOOR` and `GO_<n>` variables of
  the `env` of the commit's `ci.yml`, which `validate` requires, and each phase of
  `tools/e2e/local-only.txt`;
- `apisurface -mode migration`;
- `migration-pending`: `tools/migration/pending.txt` has no line other than blank lines and
  comments, as `apisurface -mode release` requires;
- `zipcheck -version v<Version>-dryrun -out`, which builds the module zip of `HEAD` for a version
  that is never published;
- `release-verify.sh` against a module proxy in a directory that serves that zip,
  `GOPROXY=file://`, with `GOSUMDB=off`, when zipcheck passed.

Each check runs whatever the others did. It exits 0 when every check passed, 1 when one failed,
such as when the proxy serves a zip whose hash is not the one zipcheck printed, and 2 when one
did not run, or when `<sha>` is not `HEAD`. Run it from the repository root:

```sh
for tool in releasecheck apisurface zipcheck; do
  go -C tools build -o "../bin/$tool" "./cmd/$tool"
done
.github/scripts/release-dryrun.sh "$(git rev-parse HEAD)"
```

### Tags created by hand

A v2 tag is created by the release workflow, through the release GitHub App, and a v1 tag by its
GitHub release. Creating a version tag by hand, by an admin who bypasses or disables a tag
ruleset, is break-glass only: for a version that must be published when the release workflow
cannot publish it. The tag watchdog, `.github/workflows/tag-watchdog.yml`, reports every such
tag. CI calls it twice a week, and in a manual run with the mode `security`, from `master`, and
it checks every tag: that is the run to rely on. It also runs on a push of a tag `v*`, from the
tagged commit's own workflows, which build `releasecheck` and read `.github/accepted-tags.txt`
from that commit; a tag on a commit without the workflow, such as a v1 commit, starts no run. It
runs `releasecheck watchdog`, which checks each tag that is a semantic version:

- a tag that `.github/accepted-tags.txt` lists names the commit that the file gives it;
- any other v2 tag has a published GitHub release whose module zip, `permit-golang-<tag>.zip`,
  has a build provenance attestation signed by `.github/workflows/release.yml` of this
  repository at `refs/heads/master`, for the tag's commit: the one that `draft` makes. It proves
  that the release workflow built and attested the zip from `master`, not that `publish` created
  the tag: a draft that `draft` attested and an admin then published by hand passes too. While a
  run of `release.yml` named `release <tag>`, from `master`, for the tag's commit is in progress,
  the tag is pending and passes, and the next run checks it: a tag created by hand that such a
  run is publishing, as in step 1 below;
- any other v1 tag has a published GitHub release, and `CI` succeeded for a push of its commit to
  `release/v1`, or to `master` for a tag up to v1.3.0, the last v1 version released from
  `master`;
- no other tag exists, such as `v0.0.20` or `v3.0.0`: no workflow publishes it.

GitHub deletes workflow runs, with their checks and statuses, after the Actions retention
period, at most 90 days on a public repository, and keeps releases and attestations. So the
watchdog checks a v2 tag by its attestation, and reads the runs of `release.yml` only to say why
a tag has none. A v1 tag has no attestation, and is checked by the runs of `CI`: once the
watchdog passes a new v1 tag, a maintainer adds it to `.github/accepted-tags.txt`, with its
commit and a reason, within the retention period, as v1.3.0 is. The file also lists the tags
published before these rules, v0 and v1 up to v1.2.8, each at its commit.

On a finding, or when it could not read or check the tags, the releases, the runs or the
attestations, it fails. In CI's run, its result is a part of the message that `security-notify`
posts to `PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL`; on a push of a tag, the workflow's job
`tag-watchdog-notify` posts there, with `.github/scripts/tag-watchdog-slack.ts`, the tags that
the release rules did not publish, or that the check did not complete. As `draft`
attests the zip before `publish` creates the tag, a v2 tag that a release run published has its
attestation, even when `verify` failed after it; for a v2 tag without one, when a run of
`release.yml` for it completed, the watchdog names that run and its conclusion. After a tag
created by hand:

1. For a v2 tag, run the release workflow for the same tag while the tag's commit is the head of
   `master`, as [Publishing a release](#publishing-a-release) says. This works only while the
   module proxy does not list the version, as gorelease rejects a version that exists already,
   so in practice only for the first v2 version; only for a lightweight tag, as `publish`
   compares the commit with what the tag's ref names; and only while the tag has no GitHub
   release, as `draft` creates one. When its checks pass, `draft` attests the zip and `publish`
   publishes the release of the tag, which is what the watchdog asks for. Otherwise go to step 2.
   For a v1 tag, publish its GitHub release once `CI` succeeded for a push of its commit to
   `release/v1`, and add the tag to `.github/accepted-tags.txt` once the watchdog passes it.
2. When that cannot be done, because `master` has moved, a check fails or the version must not be
   used, retract the version, as [Withdrawing a version](#withdrawing-a-version) says, and add the
   tag to `.github/accepted-tags.txt` with its commit and the reason, such as
   `retracted in v2.1.1`.

A tag is never moved or deleted, and the watchdog reports a tag of `.github/accepted-tags.txt`
that names another commit. To run the watchdog from the repository root, read into `bin/` what
the first step of `tag-watchdog.yml` reads with `gh`: the lists of the GitHub API, the runs of
`ci.yml` for the commit of each v1 tag, and, as `attestations.json`, the SHA-256 of the module
zip of each published v2 release and its attestations that `gh attestation verify` verifies.
Then:

```sh
go -C tools build -o ../bin/releasecheck ./cmd/releasecheck
bin/releasecheck watchdog -repo permitio/permit-golang -tags bin/tags.json \
  -release-runs bin/release-runs.json -releases bin/releases.json -ci-runs bin/ci-runs.json \
  -attestations bin/attestations.json
```

It exits 0 when every tag passes, 1 on a finding, and 2 when it did not run, such as on a list
that is not the GitHub API's.

### Withdrawing a version

A version, once published, stays as it is: the Go module proxy and the checksum database keep
the first content they saw for it, so a tag is never moved or deleted. To withdraw a version that
must not be used, such as one with a defect that loses data, add a `retract` directive with the
version and the reason to `go.mod`, and publish it in a new patch version, which must be the
newest version of v2:

```text
retract v2.1.0 // A defect that loses data; use v2.1.1.
```

The go command reads the retractions from the `go.mod` of the newest version: `go get` and
`go mod tidy` no longer pick a retracted version. For an application that requires one,
`go list -m -u` marks the version `(retracted)`, and `go list -m -u -json` (or
`go list -m -retracted -json`) and `go get` give the reason, from the comment on the `retract`
directive. A build that requires a retracted version keeps working. Say in `CHANGELOG.md` which
version the release retracts, and why.

## Commits and pull requests

- Keep each pull request to one change.
- Write the commit subject in the imperative mood, in at most 72 characters, for example
  `Return an error for an empty user key`. Maintainers start the subject with an internal ticket
  ID, `PER-<id>: `; outside contributors leave it out.
- Commit messages must not contain `#N` or `GH-N` references, closing keywords such as `Fixes` or
  `Closes`, `@handles` or e-mail addresses. Link the issue in the pull request description
  instead. An e-mail address may appear only inside `<...>` on a `Co-authored-by`,
  `Signed-off-by`, `Reviewed-by`, `Tested-by`, `Acked-by`, `Reported-by`, `Suggested-by` or
  `Helped-by` line at the end of the message, such as `Co-authored-by: Name <email>`; a module
  version such as `golang.org/x/vuln@v1.8.0` is fine.
- `.github/scripts/check-commit-msg.sh` checks these rules in two modes. The commit-msg hook runs
  it on the message before git cleans it up, so it skips the lines that start with `#` and the
  diff that `git commit --verbose` adds, as git removes both. CI runs it with `--committed` on
  the message of every commit of a pull request, as `git log --format=%B` prints it, and checks
  every line: `git commit -m` and `-F` keep lines that start with `#`.
- A pull request lands on `master` as one squash commit, whose message the maintainer who merges
  writes to the same rules; see [Merging](#merging). Give a pull request of more than one commit
  the title its squash commit should have, as GitHub takes the commit's subject from it.
- Maintainers merge pull requests, and close the issue when the release that contains the change
  ships.
- CI runs on a pull request from a fork only after a maintainer approves the run, and the
  end-to-end tests against Permit do not run on forks; see [Against Permit](#against-permit).

## Repository settings

These rules live in the repository's settings and rulesets on GitHub, not in its files: only an
admin can change them, and a pull request cannot. This section lists the settings that the
project expects. Where a setting on GitHub differs from this list, an admin changes it to match;
until then, GitHub applies the setting it has.

### Merging

- Pull requests merge with a squash merge only: merge commits and rebase merges are off. GitHub
  fills in the squash commit's subject from the pull request's title, or from the subject of its
  commit when it has one, followed by ` (#N)`, and its message from the messages of its commits.
- CI checks the message of each commit of a pull request, not the squash commit's. Whoever merges
  writes that message to the rules of [Commits and pull requests](#commits-and-pull-requests): the
  subject without the `(#N)`, and a short summary of the change in place of the list of commit
  messages, keeping the `Co-authored-by` lines that GitHub adds for the other authors.
  `.github/scripts/check-commit-msg.sh --committed <file>` checks the message in a file.
- The branch of a merged pull request is deleted, and auto-merge is off. A pull request must be up
  to date with its base before it merges (below), and its page offers to update a branch that is
  behind.

### Branch rules

One active ruleset protects the default branch, `master`, and every branch under `release/`, such
as `release/v1`. It names the default branch as `~DEFAULT_BRANCH`, so that a renamed default
branch stays protected. On those branches:

- A change lands only through a pull request. No one can delete the branch or force-push to it,
  and its history stays linear.
- A pull request needs an approving review from a code owner (see [Code owners](#code-owners)),
  and every review thread resolved. The approval must cover the latest push, so after a push that
  follows an approval, someone other than the one who pushed approves again. A pull request that
  Copilot opens on its own, not for a person, needs one approval more.
- The `CI` check, from GitHub Actions, passes on the pull request's head, which must be up to date
  with its base; see [CI](#ci).
- A pull request into `master` has a successful deployment to the `integration` environment,
  which the end-to-end lane makes; see [Against Permit](#against-permit).
- CodeQL reports no new alert of high or critical security severity, or of the severity error,
  and GitHub's code quality analysis no new finding of the severity error.
- No commit of the pull request introduced a secret scanning alert for a provider's pattern that
  is still open, and secret scanning has scanned its head.
- Copilot reviews each pull request when it opens, or when a draft is marked ready for review,
  and not again on later pushes. Its review is a comment, and is not an approval.

Version tags have a ruleset of their own; see [Tags created by hand](#tags-created-by-hand).

### Code owners

`.github/CODEOWNERS` makes one team the owner of every file, so GitHub asks it to review every
pull request, and the code owner's approval above comes from a member of it. The team needs write
access to the repository: GitHub skips the line of a team without it, and reports it as an
unknown owner. People get write access through organization teams, and no outside collaborator
has write access or more.

### Security features

- Secret scanning, with push protection, validity checks, which check whether a secret it finds
  still works, and non-provider patterns, such as private keys, connection strings and HTTP
  authentication headers. They add to the gitleaks scans of CI; see
  [Secret scan and dependency review](#secret-scan-and-dependency-review).
- Dependabot alerts and Dependabot security updates; see [Dependency updates](#dependency-updates).
- CodeQL's default setup, for Go and for the workflows.
- Private vulnerability reporting, where [SECURITY.md](SECURITY.md) sends reporters.

### Actions

- A workflow's default `GITHUB_TOKEN` can only read, and GitHub Actions cannot approve a pull
  request. Every workflow sets `permissions: {}` at the top and gives each job the permissions it
  needs, so that none depends on the default.
- Only actions that GitHub owns, such as `actions/checkout`, may run, each pinned to a full commit
  SHA. A workflow that uses another action does not start. Install another tool from its release,
  pinned in `tools/binaries.lock`, as `.github/scripts/fetch-tool.sh` does, or have an admin allow
  the action before a pull request uses it.
- A pull request from a fork runs workflows only after a maintainer approves the run, for every
  outside contributor, not only for one who contributes for the first time.

## Public repository rules

This repository is public.

- Never commit secrets: API keys, tokens, `.env` files, private keys or certificates.
  `.gitignore` covers the usual file names (`.env*` except `.env.example`, `*.pem`, `*.key`,
  `*.p12`, `*.pfx`, `*.tfstate*`, `credentials*`). Tests, examples and docs use fake values: API
  keys that look like `permit_key_FAKE...`, and `example.com` for hosts and email addresses.
- Branch names, commit messages, code, comments, tests, workflow and job names and pull request
  text refer to internal work only by ticket ID (`PER-<id>`), and name no internal hostnames,
  private repository names, customers or paths on your machine.

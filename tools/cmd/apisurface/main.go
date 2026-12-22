// Command apisurface checks changes to the SDK's public surface: that the migration guide
// covers every part of the v1 API, and that a breaking change to the v2 API is labelled as one.
//
// Usage:
//
//	apisurface -mode migration [-root dir] [-ids-base rev] [-write]
//	apisurface -mode diff -base rev -apidiff file [-breaking-label] [-root dir]
//	apisurface -mode pr -base rev [-apidiff file] [-breaking-label] [-root dir]
//	apisurface -mode release -version vX.Y.Z -gorelease file [-root dir]
//
// -root names the repository root, the current directory by default; the paths below are
// relative to it. apisurface runs git, and in the modes that need them the apidiff and gorelease
// that tools/go.mod pins, built with go -C tools build.
//
// # The v1 surface
//
// tools/migration/v1-surface.txt lists the parts of the v1 API that the migration check counts,
// those of v1.3.0, in three blocks: a, the exported identifiers of v1's hand-written packages; b,
// operations that only its generated client sends; and c, the types of pkg/models. Its header
// describes a line of each.
//
// # Migration mode
//
// Every v1 item, a line of v1-surface.txt, must be covered exactly once, by an entry of
// MIGRATION.md whose v1: line names it. A models type (block c) is also covered when v2's models
// package exports a type of the same name. Migration mode fails when:
//
//   - an item is covered by nothing, or more than once;
//   - a v1: line's reference matches no item;
//   - an entry is malformed. An entry starts with its anchor, <a id="M-<area>-<n>"></a>, alone on
//     a line, then its heading, ### M-<area>-<n>: <title>, under one of the bucket sections
//     ## Compatibility, ## API and ## Wire behaviour. Its fields are list items: one or more
//     "- v1: " lines, exactly one "- v2: " line, and the mark "- Bug fix: could never work
//     before" at most once. A v1: or v2: line that starts with a backquote names a reference in
//     backquotes, and is otherwise prose. A v1: reference is an id or a pattern (path.Match) of
//     v1-surface.txt;
//   - a v2: line names, in backquotes, optionally after "replaced by ", a declaration that v2's
//     permit or models package does not export, as <package>.<name> or
//     <package>.<type>.<name>. v2's API is read from testdata/api-surface.txt, which
//     TestSurfaceSnapshot keeps in step with the source, and so is the list of v2's models
//     types;
//   - the v2: line of an entry that covers v1 items names no v2 declaration and is not a reason
//     from the vocabulary: "not exposed in v2", alone or followed by ": " and one of account
//     administration, dashboard or CLI helper, Elements back-end, operator route, deprecated
//     upstream or EAP;
//   - a line of an entry, from its heading to the next anchor or heading, contains secret,
//     exposes or vulnerab, in any case;
//   - with -ids-base, a commit after rev up to HEAD, or the working tree, drops the ID of an
//     entry from the MIGRATION.md before it: an ID may only be added;
//   - a link of MIGRATION.md, CHANGELOG.md or README.md to an anchor of one of them, #<anchor>
//     in the same file or <file>#<anchor>, names no anchor of that file: the id of an
//     <a id="..."> tag, or the anchor that GitHub gives a heading, its text in lower case,
//     without punctuation other than - and _ and with a hyphen for each space, then -1, -2 and
//     so on when headings before have the same anchor. Only inline links, [text](target), and
//     headings that start with # are read, so link an anchor inline; reference-style links and
//     HTML links are not checked. A fenced code block holds no link, anchor or heading. Links to
//     other files and to URLs are not checked;
//   - MIGRATION.md has no section "## Calls that could never work in v1", or the section does
//     not link, as #<ID>, each entry marked "Bug fix: could never work before", or it links an
//     entry without the mark. The exceptions, which apisurface lists with their reasons, are the
//     calls that v1.3.0 fixed and v1's OPA mode, which v2 drops: the section must link each of
//     them, and none may have the mark;
//   - the models appendix of MIGRATION.md, between <!-- apisurface:models:begin --> and
//     <!-- apisurface:models:end -->, differs from the one apisurface writes: a table of each
//     models type of v1 that an entry or a v2 type of the same name covers. -write rewrites it.
//
// # Diff mode
//
// Diff mode compares the working tree with the commit -base, both of the same module path, and
// finds the breaking changes: the incompatible changes that apidiff -m (-apidiff) reports for
// the module's packages but internal ones; each validation rule whose ID is in the working
// tree's testdata/validation-rules.txt and not in the base's, because a new rule rejects input
// the base accepted; each field of a models type of the base's tools/drift/model-map.yaml
// that the working tree's marks required: true where the base's had it not required, or did not
// have it; and the changes of behaviour below. A models type that is new in the map breaks
// nothing. apisurface reads only the flag at models.<type>.fields.<field>.required of the map,
// which may be missing from both commits. With -breaking-label, which says that the pull request
// has the breaking label, breaking changes are listed and pass. Another value of the constant
// Version in version.go, which each release has, is no breaking change. Diff mode also fails when
// a commit after -base, or the working tree, drops the ID of an entry from MIGRATION.md.
//
// The changes of behaviour are those of two files that tests of the SDK write from its code. In
// testdata/operation-map.json, an operation, or a route of the PDP container, that a method of
// the base sends and the working tree's does not is a breaking change; one that a method sends in
// addition is none. In testdata/behaviour.txt, a fact that is gone is a breaking change, a fact
// that is new is none, and one whose value changed is, by its kind, a breaking change when:
//
//   - default.<setting>, the value of a setting that nothing gives, is another;
//   - max-per-page.<operation>, the largest PerPage that a list accepts, which its All method,
//     and LocalRoleAssignments, ask for when the options give none, is lower;
//   - request.<operation>, the method and the route, is another;
//   - resent-after.<operation>, the statuses of the first reply after which a call sends its
//     request again, with no-reply for a request without a complete reply, lacks one that the
//     base has;
//   - sentinel.<status>, the sentinel errors that an Error with the status matches, lacks one
//     that the base has.
//
// A fact of another kind stops the check: add its kind to factBreaks. When only the working tree
// has testdata/behaviour.txt, diff mode says that it compared no fact.
//
// Two changes of behaviour.txt pass that can break a caller, so a review must check them: a status
// or no-reply that resent-after gains, also the first of an operation, after which the server can
// get the same request twice; and a higher max-per-page, with which an All method that starts at a
// later page starts at a later item.
//
// Diff mode does not see any other change of behaviour, so a review must: the parameters, the
// headers and the body that a method sends; an operation of a method that no wire case sends;
// a validation rule that rejects more under its ID, or that another method applies; what a method
// makes of a reply, such as a delete that returns nil for a 404; what behaviour.txt does not list,
// such as the names of the environment variables and the settings of the SDK's own http.Client;
// the statuses of a later reply after which a call sends its request again; the waits between
// retries; and the texts of errors and log lines.
//
// # Pull request mode
//
// Pull request mode runs migration mode with -ids-base set to -base when the go.mod of -base
// names another module path than the working tree's, as on the pull request that moves the SDK
// to a new major version, and diff mode otherwise.
//
// # Release mode
//
// Release mode checks the release of -version with gorelease (-gorelease), against the newest
// git tag of the same major version before it: with -base=none -version=<version> when there is
// none; with -base=<tag> when that tag is a prerelease, which lists incompatible changes and
// allows them; and with -base=<tag> -version=<version> otherwise, which fails on an incompatible
// change and on a version that does not follow from the changes. It checks the files of HEAD, and
// the value of the constant Version in version.go is no change. The tag of -version may exist
// already, as in the release workflow, which an admin starts by publishing the release: gorelease
// sees only the versions before it.
//
// The last line apisurface prints is its verdict: PASS, FAIL or DID NOT RUN, then a colon and
// what it found. The exit codes:
//
//	0  the check passed
//	1  the check failed: migration mode found a problem, diff mode found a breaking change
//	   without -breaking-label or a dropped entry ID, or gorelease rejected the version
//	2  apisurface did not run: the command line is wrong; a file or a commit cannot be read;
//	   v1-surface.txt, the v2 surface or a file that diff mode compares cannot be parsed; or
//	   apidiff or gorelease did not complete
//
// Build it before use, because go run reports every non-zero exit as 1:
//
//	go -C tools build -o ../bin/apisurface ./cmd/apisurface
//	bin/apisurface -mode migration
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	exitPassed    = 0
	exitFailed    = 1
	exitDidNotRun = 2
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, system{}))
}

// options is the command line.
type options struct {
	mode, root, idsBase, base, apidiff string
	gorelease, version                 string
	write, breakingLabel               bool
}

// modeFlags lists the flags each mode takes.
var modeFlags = map[string][]string{
	"migration": {"mode", "root", "ids-base", "write"},
	"diff":      {"mode", "root", "base", "apidiff", "breaking-label"},
	"pr":        {"mode", "root", "base", "apidiff", "breaking-label"},
	"release":   {"mode", "root", "version", "gorelease"},
}

// run parses the command line and runs its mode.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, sys system) int {
	opts, err := parseArgs(args, stderr)
	if err != nil {
		printVerdict(stdout, "DID NOT RUN", err.Error())
		return exitDidNotRun
	}
	r := &report{out: stdout}
	switch opts.mode {
	case "migration":
		migrationMode(ctx, opts, sys, r)
	case "diff":
		diffMode(ctx, opts, sys, r)
	case "pr":
		prMode(ctx, opts, sys, r)
	default:
		releaseMode(ctx, opts, sys, r)
	}
	return r.finish()
}

func parseArgs(args []string, stderr io.Writer) (options, error) {
	var opts options
	flags := flag.NewFlagSet("apisurface", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.mode, "mode", "", "the check: migration, diff, pr or release")
	flags.StringVar(&opts.root, "root", ".", "the repository root `directory`")
	flags.StringVar(&opts.idsBase, "ids-base", "",
		"check that no commit after this `rev` drops an entry ID from MIGRATION.md")
	flags.BoolVar(&opts.write, "write", false, "rewrite the models appendix of MIGRATION.md")
	flags.StringVar(&opts.base, "base", "", "the base `rev` of the pull request")
	flags.StringVar(&opts.apidiff, "apidiff", "", "the apidiff `binary`")
	flags.BoolVar(&opts.breakingLabel, "breaking-label", false,
		"the pull request has the breaking label")
	flags.StringVar(&opts.version, "version", "", "the `version` to release, such as v2.1.0")
	flags.StringVar(&opts.gorelease, "gorelease", "", "the gorelease `binary`")
	if err := flags.Parse(args); err != nil {
		return options{}, err
	}
	if flags.NArg() > 0 {
		return options{}, fmt.Errorf("unexpected arguments %q", flags.Args())
	}
	if modeFlags[opts.mode] == nil {
		return options{}, fmt.Errorf("-mode %q is not migration, diff, pr or release", opts.mode)
	}
	var extra []string
	flags.Visit(func(f *flag.Flag) {
		if !slices.Contains(modeFlags[opts.mode], f.Name) {
			extra = append(extra, "-"+f.Name)
		}
	})
	if len(extra) > 0 {
		return options{}, fmt.Errorf("-mode %s does not take %s", opts.mode,
			strings.Join(extra, ", "))
	}
	return opts, checkModeArgs(opts)
}

// checkModeArgs checks the flags a mode needs.
func checkModeArgs(opts options) error {
	switch {
	case opts.root == "":
		return errors.New("-root is empty")
	case (opts.mode == "diff" || opts.mode == "pr") && opts.base == "":
		return fmt.Errorf("-mode %s needs -base, the pull request's base commit", opts.mode)
	case opts.mode == "diff" && opts.apidiff == "":
		return errors.New("-mode diff needs -apidiff, the apidiff binary")
	case opts.mode == "release" && (opts.version == "" || opts.gorelease == ""):
		return errors.New("-mode release needs -version and -gorelease, the gorelease binary")
	}
	return nil
}

// report collects what a check prints and decides its exit code.
type report struct {
	out      io.Writer
	problems []string
	// notRun is the reason the check did not run, if it did not.
	notRun error
	// passed is the verdict's text when the check passed.
	passed string
}

// failf records a problem.
func (r *report) failf(format string, args ...any) {
	r.problems = append(r.problems, fmt.Sprintf(format, args...))
}

// printVerdict prints the verdict, such as FAIL, and what was found as the last line. When msg
// has more than one line, such as the output of a command, it prints msg whole first, and its
// first line in the verdict.
func printVerdict(w io.Writer, verdict, msg string) {
	msg = strings.TrimRight(msg, " \n")
	first, _, multiline := strings.Cut(msg, "\n")
	if multiline {
		fmt.Fprintln(w, msg)
	}
	fmt.Fprintf(w, "%s: %s\n", verdict, first)
}

// finish prints the problems and the verdict, and returns the exit code.
func (r *report) finish() int {
	if r.notRun != nil {
		printVerdict(r.out, "DID NOT RUN", r.notRun.Error())
		return exitDidNotRun
	}
	for _, p := range r.problems {
		fmt.Fprintf(r.out, "- %s\n", p)
	}
	if len(r.problems) > 0 {
		fmt.Fprintf(r.out, "FAIL: %s\n", counted(len(r.problems), "problem"))
		return exitFailed
	}
	fmt.Fprintf(r.out, "PASS: %s\n", r.passed)
	return exitPassed
}

// migrationMode runs the migration check.
func migrationMode(ctx context.Context, opts options, sys system, r *report) {
	in, err := readMigration(opts.root)
	if err != nil {
		r.notRun = err
		return
	}
	problems, cov := checkMigration(in)
	r.problems = problems
	if opts.idsBase != "" {
		dropped, err := sys.checkIDsKept(ctx, opts.root, opts.idsBase)
		if err != nil {
			r.notRun = err
			return
		}
		r.problems = append(r.problems, dropped...)
	}
	if in.guide.endLine != 0 {
		content, changed := in.guide.withAppendix(appendix(in.items, cov, in.v2))
		switch {
		case changed && opts.write:
			if err := writeFileAtomic(
				filepath.Join(opts.root, migrationFile),
				content,
			); err != nil {
				r.notRun = err
				return
			}
			fmt.Fprintf(r.out, "wrote the models appendix of %s\n", migrationFile)
		case changed:
			r.failf("the models appendix of %s is not up to date; run apisurface -mode "+
				"migration -write", migrationFile)
		}
	}
	counts := blockCounts(in.items)
	byEntry, bySameName, uncovered := 0, 0, 0
	for _, it := range in.items {
		switch {
		case len(cov[it.id]) > 0:
			byEntry++
		case sameNameInV2(it, in.v2):
			bySameName++
		default:
			uncovered++
		}
	}
	byNothing := ""
	if uncovered > 0 {
		byNothing = fmt.Sprintf(", %d covered by nothing", uncovered)
	}
	fmt.Fprintf(r.out, "v1 surface: %d identifiers (a), %d operations (b), %d models types (c); "+
		"%d in entries, %d by a v2 models type of the same name%s; %d entries\n",
		counts[blockIdentifiers], counts[blockOperations], counts[blockModels], byEntry,
		bySameName, byNothing, len(in.guide.entries))
	r.passed = fmt.Sprintf("each of the %d v1 items is covered once, every entry is well "+
		"formed, and every link to an anchor resolves", len(in.items))
}

// diffMode runs the diff check.
func diffMode(ctx context.Context, opts options, sys system, r *report) {
	modulePath, err := sys.modulePathAt(ctx, opts.root, "")
	if err != nil {
		r.notRun = err
		return
	}
	runDiff(ctx, opts, sys, r, modulePath)
}

// runDiff finds the breaking changes and the dropped entry IDs since -base.
func runDiff(ctx context.Context, opts options, sys system, r *report, modulePath string) {
	changes, notes, err := diff(ctx, opts, sys, modulePath)
	if err != nil {
		r.notRun = err
		return
	}
	dropped, err := sys.checkIDsKept(ctx, opts.root, opts.base)
	if err != nil {
		r.notRun = err
		return
	}
	r.problems = append(r.problems, dropped...)
	for _, note := range notes {
		fmt.Fprintln(r.out, note)
	}
	if len(changes) == 0 {
		r.passed = "no breaking change since " + opts.base
		return
	}
	fmt.Fprintf(r.out, "breaking changes since %s:\n", opts.base)
	for _, c := range changes {
		fmt.Fprintf(r.out, "  %s: %s\n", c.source, c.text)
	}
	if opts.breakingLabel {
		r.passed = counted(len(changes), "breaking change") +
			", and the pull request has the breaking label"
		return
	}
	r.failf("%s, and the pull request does not have the breaking label: add the label when "+
		"the change is intended, and describe it in CHANGELOG.md",
		counted(len(changes), "breaking change"))
}

// counted returns n and the noun, in the plural unless n is 1, such as "2 problems".
func counted(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// prMode runs migration mode when -base is of another module path, and diff mode otherwise.
func prMode(ctx context.Context, opts options, sys system, r *report) {
	head, err := sys.modulePathAt(ctx, opts.root, "")
	if err != nil {
		r.notRun = err
		return
	}
	base, err := sys.modulePathAt(ctx, opts.root, opts.base)
	if err != nil {
		r.notRun = err
		return
	}
	if base != head {
		fmt.Fprintf(r.out, "the base is %s and the working tree %s: migration mode\n", base, head)
		opts.idsBase = opts.base
		migrationMode(ctx, opts, sys, r)
		return
	}
	fmt.Fprintf(r.out, "the base and the working tree are %s: diff mode\n", head)
	if opts.apidiff == "" {
		r.notRun = errors.New("diff mode needs -apidiff, the apidiff binary")
		return
	}
	runDiff(ctx, opts, sys, r, head)
}

// releaseMode runs the release check.
func releaseMode(ctx context.Context, opts options, sys system, r *report) {
	modulePath, err := sys.modulePathAt(ctx, opts.root, "")
	if err != nil {
		r.notRun = err
		return
	}
	res, err := checkRelease(ctx, opts, sys, modulePath)
	if err != nil {
		r.notRun = err
		return
	}
	fmt.Fprintf(r.out, "gorelease %s\n", strings.Join(res.args, " "))
	for _, line := range res.incompatible {
		fmt.Fprintf(r.out, "  incompatible: %s\n", line)
	}
	for _, line := range res.summary {
		fmt.Fprintf(r.out, "  %s\n", line)
	}
	switch {
	case !res.valid:
		r.failf("gorelease rejects %s against %s", opts.version, res.base)
	case res.allowed && len(res.incompatible) > 0:
		r.passed = fmt.Sprintf("%s: %s since the prerelease %s, allowed after a prerelease",
			opts.version, counted(len(res.incompatible), "incompatible change"), res.base)
	default:
		r.passed = fmt.Sprintf("gorelease accepts %s against %s", opts.version, res.base)
	}
}

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// runner runs gremlins for the units of a plan.
type runner struct {
	opts  gateOptions
	tools tools
	dir   string
	// repo is the root of the copy of the repository that gremlins runs in.
	repo   string
	stdout io.Writer
	runs   int
}

// unitResult is what gremlins' runs found in one unit.
type unitResult struct {
	// ran reports whether the unit was measured: false when its module stopped at
	// another unit's failure first, or the run at its time limit.
	ran bool
	// tested reports whether gremlins tested the unit's mutants, all of them.
	tested bool
	// mutations have file names relative to the repository root.
	mutations  []mutation
	mismatched []mutation
	events     []event
	runs       int
	elapsed    time.Duration
	failure    error
	// candidates are the lines whose mutants would run, found by the dry run.
	candidates []candidate
	// sampledOut counts the mutants on candidates the sample left out.
	sampledOut int
}

// runResults are the results of every unit, and the sample when there was one.
type runResults struct {
	units   []unitResult
	sampled bool
	chosen  map[fileLine]bool
	head    string
}

// errTimeLimit is the cause with which a run's context ends at -time-limit. A signal ends
// it with another cause. The cause is the failure of each unit that the end of the context
// stopped or kept from starting.
var errTimeLimit = errors.New("the run reached its time limit")

// runUnits runs gremlins on every unit. With -max-mutants it first finds the
// mutants of each unit without testing them, chooses a sample, and then tests only
// the sampled lines. A unit that does not run stops the rest of its module, and when
// ctx is done no other unit runs.
func (r *runner) runUnits(ctx context.Context, p plan, head string) runResults {
	res := runResults{units: make([]unitResult, len(p.units)), head: head}
	scopes := make([]map[string][]lineRange, len(p.units))
	for i, u := range p.units {
		scopes[i] = u.lines
	}
	failed := map[int]bool{}
	final := make([]bool, len(p.units))
	if r.opts.maxMutants > 0 {
		var candidates []candidate
		for i, u := range p.units {
			if failed[u.module] {
				continue
			}
			res.units[i] = r.run(ctx, p, u, u.lines, true)
			if res.units[i].failure != nil {
				failed[u.module] = true
				continue
			}
			res.units[i].candidates = dryRunCandidates(res.units[i].mutations)
			candidates = append(candidates, res.units[i].candidates...)
		}
		res.sampled = true
		res.chosen = chooseSample(candidates, head, r.opts.maxMutants)
		for i, u := range p.units {
			if failed[u.module] {
				continue
			}
			scopes[i], final[i] = r.applySample(u, &res.units[i], res.chosen)
		}
	}
	for i, u := range p.units {
		if failed[u.module] {
			continue
		}
		if final[i] {
			res.units[i].tested = true
			continue
		}
		dry := res.units[i]
		res.units[i] = r.run(ctx, p, u, scopes[i], false)
		res.units[i].candidates, res.units[i].sampledOut = dry.candidates, dry.sampledOut
		res.units[i].runs += dry.runs
		res.units[i].elapsed += dry.elapsed
		res.units[i].events = append(dry.events, res.units[i].events...)
		res.units[i].mismatched = append(dry.mismatched, res.units[i].mismatched...)
		res.units[i].tested = res.units[i].failure == nil
		failed[u.module] = !res.units[i].tested
	}
	return res
}

// dryRunCandidates returns the lines on which gremlins' dry run found mutants that
// would run.
func dryRunCandidates(mutations []mutation) []candidate {
	var out []candidate
	index := map[fileLine]int{}
	for _, m := range mutations {
		if m.status != statusRunnable {
			continue
		}
		key := fileLine{m.file, m.line}
		i, ok := index[key]
		if !ok {
			i = len(out)
			index[key] = i
			out = append(out, candidate{file: m.file, line: m.line})
		}
		out[i].mutants++
	}
	return out
}

// applySample returns the lines of a unit to test after the sample, and whether
// its dry run is already its result: when the sample holds none of its lines,
// there is nothing for gremlins to test, so the mutants on the lines it left out
// count as skipped.
func (r *runner) applySample(u unit, dry *unitResult, chosen map[fileLine]bool) (
	map[string][]lineRange, bool,
) {
	drop := map[string][]int{}
	kept := 0
	for _, c := range dry.candidates {
		if chosen[fileLine{c.file, c.line}] {
			kept++
			continue
		}
		name := path.Base(c.file)
		drop[name] = append(drop[name], c.line)
		dry.sampledOut += c.mutants
	}
	lines := withoutLines(u.lines, drop)
	if kept > 0 {
		return lines, false
	}
	for i, m := range dry.mutations {
		if m.status == statusRunnable {
			dry.mutations[i].status = statusSkipped
		}
	}
	return lines, true
}

// exitNoResult is the exit code of gremlins when no mutant it tested has a result, as
// when none of them compiles or each of them timed out. It still writes what it found.
const exitNoResult = 19

// run runs gremlins once on a unit with lines in scope, and checks that gremlins
// skipped exactly the mutants outside them, and that exec started the tests of each
// mutant that has a result.
func (r *runner) run(ctx context.Context, p plan, u unit, lines map[string][]lineRange,
	dryRun bool,
) unitResult {
	if ctx.Err() != nil {
		return unitResult{failure: context.Cause(ctx)}
	}
	r.runs++
	res := unitResult{ran: true, runs: 1}
	dir := filepath.Join(r.dir, strconv.Itoa(r.runs))
	if err := os.Mkdir(dir, 0o700); err != nil {
		res.failure = err
		return res
	}
	pkgDir := filepath.Join(r.repo, filepath.FromSlash(u.pkg.rel))
	w, err := newWorkFiles(dir, r.tools, pkgDir, scopeDiff(lines))
	if err != nil {
		res.failure = err
		return res
	}
	env := gremlinsEnv(os.Environ(), r.tools.self, r.opts, w)
	args := buildGremlinsArgs(r.opts, dryRun, w, pkgDir)
	moduleDir := filepath.Join(r.repo, filepath.FromSlash(p.modules[u.module].rel))
	_, _ = fmt.Fprintf(r.stdout, "mutationgate: in %s: %s %s\n", moduleDir, r.opts.gremlins,
		strings.Join(args, " "))
	start := time.Now()
	code, err := r.tools.gremlins(ctx, r.opts.gremlins, moduleDir, args, env)
	res.elapsed = time.Since(start)
	events, started, eventsErr := readEvents(w.events)
	res.events = events
	switch {
	case ctx.Err() != nil:
		res.failure = context.Cause(ctx)
	case err != nil:
		res.failure = fmt.Errorf("gremlins on %s: %w", u.pkg.importPath, err)
	case code != 0 && code != exitNoResult:
		res.failure = fmt.Errorf("gremlins exited %d on %s, for the reason it printed, such as a "+
			"test that fails without a mutant in the read-only copy of the repository that "+
			"gremlins runs in%s", code, u.pkg.importPath, stopReasons(events))
	case eventsErr != nil:
		res.failure = eventsErr
	}
	if res.failure != nil {
		return res
	}
	mutations, err := readResults(w.results)
	if err != nil {
		res.failure = fmt.Errorf("%s: %w", u.pkg.importPath, err)
		return res
	}
	tested := 0
	for _, m := range mutations {
		if (m.status == statusSkipped) == isChanged(lines, m.file, m.line) {
			res.mismatched = append(res.mismatched, m.in(u.pkg.rel))
		}
		res.mutations = append(res.mutations, m.in(u.pkg.rel))
		if m.tested() {
			tested++
		}
	}
	if started < tested {
		res.failure = fmt.Errorf("gremlins has a result for %d mutants of %s, but the tests of "+
			"only %d started: a build that does not end is no result", tested, u.pkg.importPath,
			started)
	}
	return res
}

// workFiles are the files of one gremlins run in its work directory.
type workFiles struct {
	results string
	events  string
	config  string
	diff    string
	// bin holds the git shim, first on gremlins' PATH.
	bin string
}

// gremlinsConfig turns on the operators whose mutants the gate counts, conditionals,
// increments, arithmetic and negatives, and turns off the others that gremlins has on by
// default.
const gremlinsConfig = "mutants:\n" +
	"  arithmetic-base: {enabled: true}\n" +
	"  conditionals-boundary: {enabled: true}\n" +
	"  conditionals-negation: {enabled: true}\n" +
	"  increment-decrement: {enabled: true}\n" +
	"  invert-negatives: {enabled: true}\n" +
	"  invert-assignments: {enabled: false}\n" +
	"  invert-bwassign: {enabled: false}\n" +
	"  invert-logical: {enabled: false}\n" +
	"  remove-self-assignments: {enabled: false}\n"

// newWorkFiles creates gremlins' config file, the diff the git shim gives gremlins when
// it mutates the package directory pkgDir, and the shim in dir.
func newWorkFiles(dir string, t tools, pkgDir string, diff []byte) (workFiles, error) {
	w := workFiles{
		results: filepath.Join(dir, "results.json"),
		events:  filepath.Join(dir, "events.log"),
		config:  filepath.Join(dir, "gremlins.yaml"),
		diff:    filepath.Join(dir, "scope.diff"),
		bin:     filepath.Join(dir, "bin"),
	}
	if err := checkPlainPath("package directory", pkgDir); err != nil {
		return w, err
	}
	if err := os.WriteFile(w.config, []byte(gremlinsConfig), 0o600); err != nil {
		return w, err
	}
	if err := os.WriteFile(w.diff, diff, 0o600); err != nil {
		return w, err
	}
	if err := os.Mkdir(w.bin, 0o700); err != nil {
		return w, err
	}
	return w, writeGitShim(w.bin, t.self, gitShimOptions{
		realGit: t.gitPath, logPath: w.events, diffPath: w.diff, pkgDir: pkgDir,
	})
}

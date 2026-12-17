package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestBadArgs(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"no mode":         {nil, `-mode "" is not migration, diff, pr or release`},
		"an unknown mode": {[]string{"-mode", "check"}, `-mode "check" is not migration, diff`},
		"an argument":     {[]string{"-mode", "migration", "x"}, `unexpected arguments ["x"]`},
		"an unknown flag": {
			[]string{"-mode", "migration", "-label"}, "flag provided but not defined: -label",
		},
		"flags of another mode": {
			[]string{"-mode", "migration", "-base", "HEAD", "-apidiff", "x"},
			"-mode migration does not take -apidiff, -base",
		},
		"-write in diff mode": {
			[]string{"-mode", "diff", "-base", "HEAD", "-apidiff", "x", "-write"},
			"-mode diff does not take -write",
		},
		"-ids-base in pull request mode": {
			[]string{"-mode", "pr", "-base", "HEAD", "-ids-base", "HEAD"},
			"-mode pr does not take -ids-base",
		},
		"an empty -root": {[]string{"-mode", "migration", "-root", ""}, "-root is empty"},
		"diff mode without a base": {
			[]string{"-mode", "diff", "-apidiff", "x"},
			"-mode diff needs -base, the pull request's base commit",
		},
		"diff mode without apidiff": {
			[]string{"-mode", "diff", "-base", "HEAD"},
			"-mode diff needs -apidiff, the apidiff binary",
		},
		"pull request mode without a base": {
			[]string{"-mode", "pr"}, "-mode pr needs -base, the pull request's base commit",
		},
		"release mode without a version": {
			[]string{"-mode", "release", "-gorelease", "x"},
			"-mode release needs -version and -gorelease",
		},
		"release mode without gorelease": {
			[]string{"-mode", "release", "-version", "v2.0.0"},
			"-mode release needs -version and -gorelease",
		},
	} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), tc.args, &stdout, &stderr, system{})
			if code != exitDidNotRun {
				t.Errorf("exit code %d, want 2", code)
			}
			if got := lastLine(stdout.String()); !strings.HasPrefix(got, "DID NOT RUN: "+tc.want) {
				t.Errorf("the last line is %q, want the verdict with %q", got, tc.want)
			}
		})
	}
}

func TestPrintVerdict(t *testing.T) {
	for msg, want := range map[string]string{
		"one line\n":                 "FAIL: one line\n",
		"first\nsecond\n \n":         "first\nsecond\nFAIL: first\n",
		"cmd: exit 1: out\nSECURITY": "cmd: exit 1: out\nSECURITY\nFAIL: cmd: exit 1: out\n",
	} {
		var b bytes.Buffer
		printVerdict(&b, "FAIL", msg)
		if b.String() != want {
			t.Errorf("printVerdict(%q) printed %q, want %q", msg, b.String(), want)
		}
	}
}

func TestPullRequestMode(t *testing.T) {
	t.Parallel()
	t.Run("a base of another major version", func(t *testing.T) {
		t.Parallel()
		dir := newRepo(t, map[string]string{
			"go.mod": "module example.com/sdk\n\ngo 1.19\n", "main.go": "package main\n",
		})
		base := gitIn(t, dir, "rev-parse", "HEAD")
		gitIn(t, dir, "rm", "--quiet", "main.go")
		writeFiles(t, dir, fixtureMigration())
		commitAll(t, dir, "v2")
		code, out := runTool(t, system{}, "-mode", "pr", "-root", dir, "-base", base)
		wantRun(t, code, out, exitPassed, "the base is example.com/sdk and the working tree "+
			"example.com/sdk/v2: migration mode\n", "PASS: each of the 4 v1 items is covered once")

		// Migration mode checks that no entry ID is dropped since the base.
		writeFiles(t, dir, map[string]string{migrationFile: strings.ReplaceAll(fixtureGuide,
			"M-members-1", "M-members-2")})
		code, out = runTool(t, system{}, "-mode", "pr", "-root", dir, "-base", base)
		wantRun(t, code, out, exitFailed, "- the working tree removes the entry M-members-1 "+
			"from MIGRATION.md")
	})
	t.Run("a base of the same module", func(t *testing.T) {
		t.Parallel()
		dir := newRepo(t, fixtureSDK())
		base := gitIn(t, dir, "rev-parse", "HEAD")
		apidiff := fakeAPIDiff(t, "data", "Incompatible changes:\n- F: removed\n")
		code, out := runTool(t, system{}, "-mode", "pr", "-root", dir, "-base", base,
			"-apidiff", apidiff)
		wantRun(t, code, out, exitFailed, "the base and the working tree are "+
			"example.com/sdk/v2: diff mode\n", "  apidiff: F: removed\n",
			"the pull request does not have the breaking label")
		code, out = runTool(t, system{}, "-mode", "pr", "-root", dir, "-base", base,
			"-apidiff", apidiff, "-breaking-label")
		wantRun(t, code, out, exitPassed, "PASS: 1 breaking change, and the pull request has "+
			"the breaking label\n")
		code, out = runTool(t, system{}, "-mode", "pr", "-root", dir, "-base", base)
		wantRun(t, code, out, exitDidNotRun, "DID NOT RUN: diff mode needs -apidiff, the "+
			"apidiff binary\n")
	})
	t.Run("a base without go.mod", func(t *testing.T) {
		t.Parallel()
		dir := newRepo(t, map[string]string{"README.md": "x\n"})
		base := gitIn(t, dir, "rev-parse", "HEAD")
		writeFiles(t, dir, fixtureSDK())
		commitAll(t, dir, "v2")
		code, out := runTool(t, system{}, "-mode", "pr", "-root", dir, "-base", base)
		wantRun(t, code, out, exitDidNotRun, "DID NOT RUN: "+base+" has no go.mod at the "+
			"repository root\n")
	})
	t.Run("a go.mod without a module path", func(t *testing.T) {
		t.Parallel()
		dir := newRepo(t, map[string]string{"go.mod": "go 1.26.0\n"})
		code, out := runTool(t, system{}, "-mode", "pr", "-root", dir, "-base", "HEAD")
		wantRun(t, code, out, exitDidNotRun, "DID NOT RUN: the go.mod of the working tree "+
			"names no module path\n")
		writeFiles(t, dir, map[string]string{"go.mod": "module example.com/sdk/v2\n"})
		code, out = runTool(t, system{}, "-mode", "pr", "-root", dir, "-base", "HEAD")
		wantRun(t, code, out, exitDidNotRun, "DID NOT RUN: the go.mod of HEAD names no module "+
			"path\n")
	})
	t.Run("an unknown base", func(t *testing.T) {
		t.Parallel()
		dir := newRepo(t, fixtureSDK())
		code, out := runTool(t, system{}, "-mode", "pr", "-root", dir, "-base", "nope")
		wantRun(t, code, out, exitDidNotRun, "DID NOT RUN: git ls-tree --name-only nope -- "+
			"go.mod: ")
	})
}

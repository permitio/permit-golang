package main

import (
	_ "embed"
	"testing"
)

var (
	// validDependabot is a Dependabot configuration with a gomod entry for the root and for tools,
	// and a github-actions entry, each with the cooldown the rules ask for.
	//
	//go:embed testdata/dependabot.yml
	validDependabot string
	// validHooks is a hook configuration that checks that the root and tools are tidy.
	//
	//go:embed testdata/pre-commit-config.yaml
	validHooks string
)

// TestCheckModules checks the rules for the Go modules and the configurations that update and tidy
// them.
func TestCheckModules(t *testing.T) {
	t.Parallel()
	const (
		toolsDir    = "    directory: /tools\n"
		actionsDir  = "ecosystem: github-actions\n    directory: /\n"
		weekly      = "    schedule:\n      interval: weekly\n"
		goCooldown  = "    cooldown:\n      default-days: 7\n      semver-major-days: 14\n"
		otherBranch = "    target-branch: release/v1\n"
		lastHook    = "      - id: go-vet\n"
		rootHook    = "entry: go mod tidy -diff"
		toolsHook   = "entry: go -C tools mod tidy -diff"
		goMod       = "module example.com/m\n"
		marker      = ".github/go.mod"
		// markerMod is the go.mod of .github, a directory of zipMarkerDirs: the module line alone.
		markerMod = "// It only keeps .github out of the module zip.\nmodule example.com/m-ci\n"
		noEntry   = "without a target-branch has the directory "
		noHook    = "no hook in .pre-commit-config.yaml has the entry "
		more      = marker + " holds more than its module line"
	)
	inDependabot := func(from, to string) change {
		return change{file: dependabotFile, from: from, to: to}
	}
	inHooks := func(from, to string) change {
		return change{file: hooksFile, from: from, to: to}
	}
	// addEntries adds entries at the end of the Dependabot configuration.
	addEntries := func(entries string) change {
		return change{file: dependabotFile, to: validDependabot + entries}
	}
	gomodEntry := func(dir string) string {
		return "  - package-ecosystem: gomod\n    directory: " + dir + "\n" + weekly
	}
	checkRepositories(t, []checkCase{
		{
			name: "directories, testdata, a zip marker and another branch",
			changes: []change{
				addEntries(gomodEntry("/old") + goCooldown + otherBranch),
				inDependabot(toolsDir, "    directories: [/tools/, /consumer]\n"),
				inHooks(lastHook, "      - id: a\n        entry: go -C consumer mod tidy -diff\n"+
					"      - id: b\n        entry: go -C\n"+lastHook),
				{file: "consumer/go.mod", to: goMod},
				{file: "testdata/go.mod", to: goMod},
				{file: "tools/cmd/x/testdata/mod/go.mod", to: goMod},
				{file: "old/go.mod.orig", to: goMod},
				{file: marker, to: markerMod},
			},
		},
		{
			name: "modules without an entry for master or a tidy hook",
			changes: []change{
				inDependabot("    directory: /\n", "    directory: /\n"+otherBranch),
				inHooks(rootHook, "entry: go mod tidy"),
				// Neither hook runs go mod tidy in tools as the rule writes it.
				inHooks(toolsHook, "entry: gofmt -C tools mod tidy -diff\n      - id: again\n"+
					"        entry: go -C ./tools mod tidy -diff"),
				// Only .github itself is a zip marker.
				{file: ".github/scripts/go.mod", to: goMod},
			},
			findings: []wantFinding{
				{".github/scripts/go.mod", noEntry + "/.github/scripts, so Dependabot never " +
					"updates"},
				{".github/scripts/go.mod", noHook + "go -C .github/scripts mod tidy -diff, so " +
					"a go.mod or go.sum that is not tidy passes"},
				{"go.mod", noEntry + "/, so Dependabot never updates this module"},
				{"go.mod", noHook + "go mod tidy -diff, so"},
				{"tools/go.mod", noHook + "go -C tools mod tidy -diff, so"},
			},
		},
		{
			name: "gomod entries for a directory without a module and for a zip marker",
			changes: []change{
				addEntries(gomodEntry("/old") + goCooldown + gomodEntry("/.github") + goCooldown),
				{file: marker, to: markerMod},
			},
			findings: []wantFinding{
				{"- package-ecosystem: gomod", "the gomod entry for /old names a directory " +
					"without a go.mod that git tracks; remove it"},
				{"- package-ecosystem: gomod", "the gomod entry for /.github names a directory " +
					"in .github, where GitHub refuses"},
				{"- package-ecosystem: gomod", "the gomod entry for /.github names a directory " +
					"whose go.mod names no Go module and has no requirement; remove it"},
			},
		},
		{
			name: "entries for a directory in .github",
			changes: []change{
				addEntries("  - package-ecosystem: npm\n    directory: /.github/scripts\n" +
					weekly + goCooldown +
					"  - package-ecosystem: pip\n    directories: [/tools, .github/]\n" +
					weekly + goCooldown),
			},
			findings: []wantFinding{
				{"- package-ecosystem: npm", "the npm entry for /.github/scripts names a " +
					"directory in .github, where GitHub refuses every pull request of Dependabot " +
					"that does not update an action; move the files"},
				{"- package-ecosystem: pip", "the pip entry for /.github names a directory in " +
					".github"},
			},
		},
		{
			name: "a github-actions entry in .github, and npm entries outside it",
			changes: []change{
				addEntries("  - package-ecosystem: github-actions\n" +
					"    directory: /.github/actions/setup\n" + weekly + goCooldown +
					"  - package-ecosystem: npm\n" +
					"    directories: [/tools/slack-scripts, /.github-pages, /docs/.github]\n" +
					weekly + goCooldown),
			},
		},
		{
			name: "entries without a cooldown",
			changes: []change{
				addEntries(gomodEntry("/old") + otherBranch),
				inDependabot(actionsDir+weekly+"    cooldown:\n      default-days: 7\n",
					actionsDir+weekly),
			},
			findings: []wantFinding{
				{"github-actions", "the github-actions entry for / has no " +
					"cooldown.default-days; set it to at least 7, so Dependabot proposes a"},
				{"gomod", "the gomod entry for /old has no cooldown.default-days; set it to at " +
					"least 7"},
				{"gomod", "the gomod entry for /old has no cooldown.semver-major-days; set it " +
					"to at least 14, so Dependabot proposes a version only once it is 14 days old"},
			},
		},
		{
			name: "cooldowns that are too short or leave dependencies out",
			changes: []change{
				inDependabot("default-days: 7\n      semver-major-days: 14\n",
					"default-days: 6\n      semver-major-days: 13\n      exclude: [\"*\"]\n"),
				inDependabot(actionsDir+weekly+"    cooldown:\n", actionsDir+weekly+
					"    cooldown:\n      semver-major-days: 3\n      semver-minor-days: 3\n"+
					"      semver-patch-days: none\n      include: [actions/checkout]\n"),
			},
			findings: []wantFinding{
				{"gomod", "the gomod entry for / has cooldown.default-days: 6; set it to at " +
					"least 7"},
				{"gomod", "the gomod entry for / has cooldown.semver-major-days: 13; set it to " +
					"at least 14"},
				{"gomod", "the gomod entry for / has cooldown.exclude, which takes " +
					"dependencies out of the cooldown or limits it to some; remove it, so"},
				{"github-actions", "has cooldown.semver-major-days: 3; set it to at least 14"},
				{"github-actions", "has cooldown.semver-minor-days: 3; set it to at least 7"},
				{"github-actions", "has cooldown.semver-patch-days: none; set it to at least 7"},
				{"github-actions", "the github-actions entry for / has cooldown.include, which"},
			},
		},
		{
			name: "a zip marker with more than its module line, and a Go file under it",
			changes: []change{
				{file: marker, to: markerMod + "\ngo 1.26.0\n\nrequire example.com/x v1.0.0\n"},
				{file: ".github/scripts/x.go", to: "package x\n"},
			},
			findings: []wantFinding{
				{"go 1.26.0", more},
				{"require example.com/x", more},
				{".github/scripts/x.go", "a Go file under .github, which no check lints, tests " +
					"or scans, as the go.mod there only keeps the directory out of the module zip"},
			},
		},
		{
			name:    "a zip marker with no module line",
			changes: []change{{file: marker, to: "// It only keeps .github out of the zip.\n"}},
			findings: []wantFinding{
				{marker, "has no module line; a zip marker must name its module, and nothing else"},
			},
		},
	})
}

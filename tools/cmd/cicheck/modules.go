package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
	"golang.org/x/mod/modfile"
)

const (
	// dependabotFile is Dependabot's configuration, and hooksFile the git hooks' configuration.
	dependabotFile = ".github/dependabot.yml"
	hooksFile      = ".pre-commit-config.yaml"
	// cooldownDays is the fewest days an entry of dependabotFile waits before it proposes a new
	// version, and majorCooldownDays the fewest a gomod entry waits for a new major version.
	cooldownDays      = 7
	majorCooldownDays = 14
	// tidyEntry is the entry of the hook that checks that the root module is tidy.
	tidyEntry = "go mod tidy -diff"
)

// zipMarkerDirs are the directories whose go.mod names no Go module: it only keeps the
// directory out of the SDK's module zip, which leaves out each directory with a go.mod of its
// own. Such a go.mod holds the module line alone, and no Go file is under its directory, so
// it has no requirement to update, tidy or scan.
var zipMarkerDirs = []string{".github"}

// moduleSetup is what the module rules check: the Go modules, the directories of zipMarkerDirs
// that have a go.mod, and the configurations that update and tidy the modules.
type moduleSetup struct {
	// dirs are the directories of the go.mod files that git tracks outside testdata directories
	// and zipMarkerDirs, relative to the repository root with slashes; the root is ".".
	dirs []string
	// markers are the directories of zipMarkerDirs whose go.mod git tracks.
	markers []zipMarker
	// dependabot and hooks are the top-level mappings of dependabotFile and hooksFile.
	dependabot, hooks *yaml.Node
}

// zipMarker is a directory of zipMarkerDirs whose go.mod git tracks.
type zipMarker struct {
	// dir is the directory, relative to the repository root with slashes.
	dir string
	// goMod is its go.mod, parsed.
	goMod *modfile.File
	// goFiles are the committed Go files under dir, relative to the repository root.
	goFiles []string
}

// readModuleSetup finds the go.mod files among the committed files, reads those of the
// directories of zipMarkerDirs, and reads dependabotFile and hooksFile.
func readModuleSetup(root string, committed []string) (moduleSetup, error) {
	var setup moduleSetup
	var markerDirs []string
	for _, name := range committed {
		dir := path.Dir(name)
		switch {
		case path.Base(name) != "go.mod" || strings.Contains("/"+dir+"/", "/testdata/"):
		case slices.Contains(zipMarkerDirs, dir):
			markerDirs = append(markerDirs, dir)
		default:
			setup.dirs = append(setup.dirs, dir)
		}
	}
	if !slices.Contains(setup.dirs, ".") {
		return moduleSetup{}, errors.New("git tracks no go.mod at the repository root; add it " +
			"with git add go.mod")
	}
	for _, dir := range markerDirs {
		marker, err := readZipMarker(root, dir, committed)
		if err != nil {
			return moduleSetup{}, err
		}
		setup.markers = append(setup.markers, marker)
	}
	var err error
	if setup.dependabot, err = readMapping(root, dependabotFile); err != nil {
		return moduleSetup{}, err
	}
	if setup.hooks, err = readMapping(root, hooksFile); err != nil {
		return moduleSetup{}, err
	}
	return setup, nil
}

// readZipMarker parses the go.mod of dir, a directory of zipMarkerDirs, under root, and finds
// the committed Go files under dir. It parses the go.mod as a dependency's, so that a line that
// go would reject in the main module is still a line that checkModules reports.
func readZipMarker(root, dir string, committed []string) (zipMarker, error) {
	goMod := path.Join(dir, "go.mod")
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(goMod)))
	if err != nil {
		return zipMarker{}, err
	}
	file, err := modfile.ParseLax(goMod, data, nil)
	if err != nil {
		return zipMarker{}, err
	}
	marker := zipMarker{dir: dir, goMod: file}
	for _, name := range committed {
		if strings.HasPrefix(name, dir+"/") && path.Ext(name) == ".go" {
			marker.goFiles = append(marker.goFiles, name)
		}
	}
	return marker, nil
}

// readMapping reads name, a slash path relative to root, as YAML whose top level must be a
// mapping, and returns the mapping.
func readMapping(root, name string) (*yaml.Node, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 ||
		resolve(doc.Content[0]).Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: its top level is not a mapping", name)
	}
	return resolve(doc.Content[0]), nil
}

// checkModules checks the cooldown and the directories of every entry of dependabotFile, that
// every Go module has a gomod entry and a tidy hook, and that each directory of zipMarkerDirs
// with a go.mod has no gomod entry, no Go file under it and a go.mod that holds the module line
// alone. It returns the number of entries.
func (c *checker) checkModules(setup moduleSetup) int {
	updates := items(field(setup.dependabot, "updates"))
	// entries maps each directory that a gomod entry for master names to the entry's line.
	entries := map[string]int{}
	for _, entry := range updates {
		ecosystem, _ := scalar(field(entry, "package-ecosystem"))
		dirs := entryDirs(entry)
		c.checkCooldown(entry, ecosystem, dirs)
		c.checkRefusedDirs(entry, ecosystem, dirs)
		if ecosystem == "gomod" && field(entry, "target-branch") == nil {
			for _, dir := range dirs {
				entries[dir] = entry.Line
			}
		}
	}
	tidied := tidyHooks(setup.hooks)
	// modules holds the directory that the gomod entry of each module names, such as /tools.
	modules := map[string]bool{}
	for _, dir := range setup.dirs {
		modules[entryDir(dir)] = true
		goMod := path.Join(dir, "go.mod")
		if _, ok := entries[entryDir(dir)]; !ok {
			c.add(goMod, 0, "no gomod entry in %s without a target-branch has the directory %s, "+
				"so Dependabot never updates this module; add one", dependabotFile, entryDir(dir))
		}
		if !tidied[dir] {
			c.add(goMod, 0, "no hook in %s has the entry %s, so a go.mod or go.sum that is not "+
				"tidy passes; add one", hooksFile, tidyCommand(dir))
		}
	}
	// markers holds the directory that a gomod entry would name for each zip marker.
	markers := map[string]bool{}
	for _, marker := range setup.markers {
		markers[entryDir(marker.dir)] = true
		c.checkZipMarker(marker)
	}
	for _, dir := range slices.Sorted(maps.Keys(entries)) {
		switch {
		case modules[dir]:
		case markers[dir]:
			c.add(dependabotFile, entries[dir], "the gomod entry for %s names a directory whose "+
				"go.mod names no Go module and has no requirement; remove it", dir)
		default:
			c.add(dependabotFile, entries[dir], "the gomod entry for %s names a directory without "+
				"a go.mod that git tracks; remove it", dir)
		}
	}
	return len(updates)
}

// checkZipMarker checks that the go.mod of a directory of zipMarkerDirs holds the module line
// alone, besides comments, and that no committed Go file is under the directory.
func (c *checker) checkZipMarker(marker zipMarker) {
	goMod := path.Join(marker.dir, "go.mod")
	var moduleLine modfile.Expr
	if marker.goMod.Module == nil {
		c.add(goMod, 0, "%s has no module line; a zip marker must name its module, and nothing "+
			"else, so add the module line", goMod)
	} else {
		moduleLine = marker.goMod.Module.Syntax
	}
	for _, stmt := range marker.goMod.Syntax.Stmt {
		if _, comment := stmt.(*modfile.CommentBlock); comment || stmt == moduleLine {
			continue
		}
		start, _ := stmt.Span()
		c.add(goMod, start.Line, "%s holds more than its module line; it names no Go module and "+
			"only keeps %s out of the module zip, so nothing in it is updated, tidied or "+
			"scanned: remove the line", goMod, marker.dir)
	}
	for _, name := range marker.goFiles {
		c.add(name, 0, "a Go file under %s, which no check lints, tests or scans, as the go.mod "+
			"there only keeps the directory out of the module zip; move it to tools/", marker.dir)
	}
}

// entryDirs returns the directories that an entry of dependabotFile names, in directory or
// directories, cleaned as entryDir writes them, so /tools/ is /tools.
func entryDirs(entry *yaml.Node) []string {
	var dirs []string
	for _, key := range []string{"directory", "directories"} {
		for _, item := range items(field(entry, key)) {
			if dir, ok := scalar(item); ok {
				dirs = append(dirs, path.Join("/", dir))
			}
		}
	}
	return dirs
}

// entryDir returns the directory that the gomod entry of the module in dir names: / for the root,
// /tools for tools.
func entryDir(dir string) string {
	return path.Join("/", dir)
}

// checkRefusedDirs checks that an entry of dependabotFile names no directory in .github, unless it
// is for github-actions: GitHub refuses a pull request of Dependabot that changes a file there for
// any other ecosystem, and Dependabot's job then fails.
func (c *checker) checkRefusedDirs(entry *yaml.Node, ecosystem string, dirs []string) {
	if ecosystem == "github-actions" {
		return
	}
	for _, dir := range dirs {
		if strings.HasPrefix(dir+"/", "/.github/") {
			c.add(dependabotFile, entry.Line, "the %s entry for %s names a directory in .github, "+
				"where GitHub refuses every pull request of Dependabot that does not update an "+
				"action; move the files that it updates out of .github", ecosystem, dir)
		}
	}
}

// checkCooldown checks that an entry of dependabotFile waits cooldownDays before it proposes a
// new version, and majorCooldownDays for a new major version: default-days and, on a gomod entry,
// semver-major-days must be set, and a semver-minor-days, semver-patch-days or semver-major-days
// that is set must not be shorter. An include or exclude list fails, since a dependency it leaves
// out of the cooldown is updated as soon as it is released.
func (c *checker) checkCooldown(entry *yaml.Node, ecosystem string, dirs []string) {
	what := fmt.Sprintf("the %s entry for %s", ecosystem, strings.Join(dirs, " and "))
	cooldown := field(entry, "cooldown")
	c.checkDays(entry.Line, what, field(cooldown, "default-days"), "default-days", cooldownDays)
	major := field(cooldown, "semver-major-days")
	if ecosystem == "gomod" || major != nil {
		c.checkDays(entry.Line, what, major, "semver-major-days", majorCooldownDays)
	}
	for _, key := range []string{"semver-minor-days", "semver-patch-days"} {
		if days := field(cooldown, key); days != nil {
			c.checkDays(entry.Line, what, days, key, cooldownDays)
		}
	}
	for _, key := range []string{"include", "exclude"} {
		if field(cooldown, key) != nil {
			c.add(dependabotFile, entry.Line, "%s has cooldown.%s, which takes dependencies out "+
				"of the cooldown or limits it to some; remove it, so every dependency waits",
				what, key)
		}
	}
}

// checkDays checks that the number of days in the cooldown key of an entry is at least minDays.
func (c *checker) checkDays(line int, what string, days *yaml.Node, key string, minDays int) {
	value, ok := scalar(days)
	if !ok {
		c.add(dependabotFile, line, "%s has no cooldown.%s; set it to at least %d, so Dependabot "+
			"proposes a version only once it is %d days old", what, key, minDays, minDays)
		return
	}
	if n, err := strconv.Atoi(value); err != nil || n < minDays {
		c.add(dependabotFile, line, "%s has cooldown.%s: %s; set it to at least %d, so "+
			"Dependabot proposes a version only once it is %d days old", what, key, value, minDays,
			minDays)
	}
}

// tidyHooks returns the module directories that a hook in hooksFile runs go mod tidy -diff in:
// "." for a hook whose entry is go mod tidy -diff, and <dir> for go -C <dir> mod tidy -diff.
func tidyHooks(hooks *yaml.Node) map[string]bool {
	tidied := map[string]bool{}
	for _, repo := range items(field(hooks, "repos")) {
		for _, hook := range items(field(repo, "hooks")) {
			entry, _ := scalar(field(hook, "entry"))
			words := strings.Fields(entry)
			dir := "."
			if len(words) > 2 && words[1] == "-C" {
				dir, words = words[2], slices.Concat(words[:1], words[3:])
			}
			if strings.Join(words, " ") == tidyEntry {
				tidied[dir] = true
			}
		}
	}
	return tidied
}

// tidyCommand returns the entry of the hook that checks that the module in dir is tidy.
func tidyCommand(dir string) string {
	if dir == "." {
		return tidyEntry
	}
	return "go -C " + dir + " mod tidy -diff"
}

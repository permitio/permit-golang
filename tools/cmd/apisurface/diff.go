package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	// rulesFile lists the validation rules of the SDK, one per line as <ID> <message>.
	rulesFile = "testdata/validation-rules.txt"
	// behaviourFile lists what the SDK does that applications can notice, one fact per line as
	// <ID> <value>.
	behaviourFile = "testdata/behaviour.txt"
	// operationMapFile maps each public method to the operations that it sends.
	operationMapFile = "testdata/operation-map.json"
	// modelMapFile maps each models type to its spec schema, with a required flag per field.
	modelMapFile = "tools/drift/model-map.yaml"
)

// breakingChange is a change of the pull request that breaks code written against its base.
type breakingChange struct {
	// source is what found it: apidiff, or the file whose content changed.
	source string
	text   string
}

// diff finds the breaking changes between the commit base and the working tree: the
// incompatible changes apidiff reports for the module's packages but the internal ones, each
// validation rule whose ID is new in testdata/validation-rules.txt, each fact of
// testdata/behaviour.txt that is gone or changed in the direction that breaks a caller, each
// operation that a method of testdata/operation-map.json no longer sends, and each field of an
// existing models type that tools/drift/model-map.yaml makes required, new fields included. It
// fails with an error, for exit 2, when the base cannot be read, apidiff cannot load either
// side, or a file cannot be read or parsed.
func diff(ctx context.Context, opts options, sys system, modulePath string,
) ([]breakingChange, []string, error) {
	var notes []string
	changes, err := apidiffChanges(ctx, opts, sys, modulePath)
	if err != nil {
		return nil, nil, err
	}
	rules, err := addedRules(ctx, opts, sys)
	if err != nil {
		return nil, nil, err
	}
	changes = append(changes, rules...)
	facts, note, err := brokenFacts(ctx, opts, sys)
	if err != nil {
		return nil, nil, err
	}
	if note != "" {
		notes = append(notes, note)
	}
	changes = append(changes, facts...)
	operations, err := unsentOperations(ctx, opts, sys)
	if err != nil {
		return nil, nil, err
	}
	changes = append(changes, operations...)
	required, note, err := newlyRequired(ctx, opts, sys)
	if err != nil {
		return nil, nil, err
	}
	if note != "" {
		notes = append(notes, note)
	}
	return append(changes, required...), notes, nil
}

// apidiffChanges writes the export data of the module at the commit base with apidiff -m -w,
// compares the working tree with it, and returns the incompatible changes apidiff reports.
// apidiff exits 0 when it finds incompatible changes, so they are read from its output.
func apidiffChanges(ctx context.Context, opts options, sys system, modulePath string,
) ([]breakingChange, error) {
	if opts.apidiff == "" {
		return nil, errors.New("-apidiff names no apidiff binary; build it with go -C tools " +
			"build -o ../bin/apidiff golang.org/x/exp/cmd/apidiff")
	}
	apidiff, err := filepath.Abs(opts.apidiff)
	if err != nil {
		return nil, err
	}
	opts.apidiff = apidiff
	work, err := os.MkdirTemp("", "apisurface-base-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	export, err := baseExport(ctx, opts, sys, modulePath, work)
	if err != nil {
		return nil, err
	}
	out, stderr, err := sys.runIn(ctx, opts.root, sys.environ(), apidiff, "-m", export,
		modulePath)
	if err != nil {
		return nil, fmt.Errorf("apidiff could not compare %s with %s: %w: %s", modulePath,
			opts.base, err, strings.TrimSpace(string(stderr)))
	}
	incompatible, err := parseAPIDiff(out)
	if err != nil {
		return nil, err
	}
	var changes []breakingChange
	for _, text := range incompatible {
		changes = append(changes, breakingChange{source: "apidiff", text: text})
	}
	return changes, nil
}

// baseExport writes the files of the commit opts.base under work, with the Version of the
// working tree, and the export data of its module there with apidiff -m -w, and returns the
// export data's path. opts.apidiff must be an absolute path. It fails when apidiff cannot load
// the module or writes no export data.
func baseExport(ctx context.Context, opts options, sys system, modulePath, work string,
) (string, error) {
	tree := filepath.Join(work, "tree")
	if err := sys.extractCommit(ctx, opts.root, opts.base, tree); err != nil {
		return "", err
	}
	version, err := versionIn(opts.root)
	if err != nil {
		return "", err
	}
	if err = setVersion(tree, version); err != nil {
		return "", err
	}
	export := filepath.Join(work, "base.export")
	_, stderr, err := sys.runIn(ctx, tree, sys.environ(), opts.apidiff, "-m", "-w", export,
		modulePath)
	if err != nil {
		return "", fmt.Errorf("apidiff could not load %s at %s: %w: %s", modulePath, opts.base,
			err, strings.TrimSpace(string(stderr)))
	}
	if info, statErr := os.Stat(export); statErr != nil || info.Size() == 0 {
		return "", fmt.Errorf("apidiff wrote no export data for %s at %s", modulePath, opts.base)
	}
	return export, nil
}

// parseAPIDiff returns the incompatible changes in apidiff's output: the "- " lines under
// "Incompatible changes:", up to "Compatible changes:". It fails on any other line, so that a
// change in apidiff's output format cannot pass as no change.
func parseAPIDiff(out []byte) ([]string, error) {
	var incompatible []string
	section := ""
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "Incompatible changes:" || line == "Compatible changes:":
			section = line
		case strings.HasPrefix(line, "Ignoring internal package "):
		case strings.HasPrefix(line, "- ") && section != "":
			if section == "Incompatible changes:" {
				incompatible = append(incompatible, strings.TrimPrefix(line, "- "))
			}
		default:
			return nil, fmt.Errorf("apidiff printed a line apisurface does not know: %q", line)
		}
	}
	return incompatible, sc.Err()
}

// extractCommit writes the files of the commit rev of the repository at root into dir, with
// git archive.
func (s system) extractCommit(ctx context.Context, root, rev, dir string) error {
	out, err := s.git(ctx, root, "archive", "--format=tar", rev)
	if err != nil {
		return err
	}
	tr := tar.NewReader(bytes.NewReader(out))
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading git archive %s: %w", rev, err)
		}
		if hdr.Typeflag != tar.TypeReg || !filepath.IsLocal(hdr.Name) {
			continue
		}
		if err := writeArchived(tr, filepath.Join(dir, filepath.FromSlash(hdr.Name))); err != nil {
			return fmt.Errorf("writing %s of git archive %s: %w", hdr.Name, rev, err)
		}
	}
}

// writeArchived writes the content of the current file of an archive to name.
func writeArchived(tr *tar.Reader, name string) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		return err
	}
	content, err := io.ReadAll(tr)
	if err != nil {
		return err
	}
	return os.WriteFile(name, content, 0o600)
}

// bothSides returns the content of the file name in the base and in the working tree. It fails
// when either does not have the file.
func bothSides(ctx context.Context, opts options, sys system, name string,
) (base, head []byte, err error) {
	base, ok, err := sys.fileAt(ctx, opts.root, opts.base, name)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, fmt.Errorf("%s has no %s", opts.base, name)
	}
	head, err = os.ReadFile(filepath.Join(opts.root, name))
	return base, head, err
}

// addedRules returns a breaking change for each validation rule whose ID is in the working
// tree's testdata/validation-rules.txt but not in the base's: a new rule rejects input that the
// base accepted.
func addedRules(ctx context.Context, opts options, sys system) ([]breakingChange, error) {
	base, head, err := bothSides(ctx, opts, sys, rulesFile)
	if err != nil {
		return nil, err
	}
	before, err := textByID(base)
	if err != nil {
		return nil, fmt.Errorf("%s:%s: %w", opts.base, rulesFile, err)
	}
	after, err := textByID(head)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rulesFile, err)
	}
	var changes []breakingChange
	for _, id := range slices.Sorted(maps.Keys(after)) {
		if before[id] == "" {
			changes = append(changes, breakingChange{
				source: rulesFile,
				text:   "validation rule " + id + ": added; it rejects input that was accepted",
			})
		}
	}
	return changes, nil
}

// textByID returns the lines of a file of lines <ID> <text>, but blank lines and comments: the
// text of each by its ID. It fails on a line with no text, on a repeated ID and on a file without
// such a line.
func textByID(content []byte) (map[string]string, error) {
	texts := map[string]string{}
	var problem error
	err := eachLine(bytes.NewReader(content), func(n int, line string) {
		id, text, _ := strings.Cut(line, " ")
		text = strings.TrimSpace(text)
		switch {
		case problem != nil:
		case text == "":
			problem = fmt.Errorf("line %d, %q, is not <ID> <text>", n, line)
		case texts[id] != "":
			problem = fmt.Errorf("line %d repeats the ID %s", n, id)
		default:
			texts[id] = text
		}
	})
	if err = errors.Join(err, problem); err != nil {
		return nil, err
	}
	if len(texts) == 0 {
		return nil, errors.New("it has no line <ID> <text>")
	}
	return texts, nil
}

// factBreaks says, for each kind of fact in testdata/behaviour.txt, the part of its ID before the
// first dot, whether a change of its value breaks a caller.
var factBreaks = map[string]func(before, after string) bool{
	"default":      differs,
	"max-per-page": isLower,
	"request":      differs,
	"resent-after": losesWord,
	"sentinel":     losesWord,
}

// differs reports whether after is another value than before.
func differs(before, after string) bool { return before != after }

// isLower reports whether after is a lower number than before, or another value when either is
// not a number.
func isLower(before, after string) bool {
	old, err := strconv.Atoi(before)
	number, _ := strconv.Atoi(after) // 0, which is lower than any page size, when it is no number
	return before != after && (err != nil || number < old)
}

// losesWord reports whether before holds a word that after does not.
func losesWord(before, after string) bool {
	words := strings.Fields(after)
	return slices.ContainsFunc(strings.Fields(before), func(word string) bool {
		return !slices.Contains(words, word)
	})
}

// brokenFacts returns a breaking change for each fact of the base's testdata/behaviour.txt that
// the working tree's does not have, or has with a value that factBreaks says breaks a caller. When
// the base does not have the file, it returns a note instead. It fails when the working tree does
// not have the file, or has a fact of a kind that is not in factBreaks.
func brokenFacts(ctx context.Context, opts options, sys system,
) ([]breakingChange, string, error) {
	head, err := os.ReadFile(filepath.Join(opts.root, behaviourFile))
	if err != nil {
		return nil, "", err
	}
	after, err := textByID(head)
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", behaviourFile, err)
	}
	for _, id := range slices.Sorted(maps.Keys(after)) {
		if factBreaks[factKind(id)] == nil {
			return nil, "", fmt.Errorf("%s: apisurface does not know the kind of the fact %s; "+
				"add it to factBreaks", behaviourFile, id)
		}
	}
	base, inBase, err := sys.fileAt(ctx, opts.root, opts.base, behaviourFile)
	if err != nil {
		return nil, "", err
	}
	if !inBase {
		return nil, behaviourFile + " is new: no fact of the behaviour was compared", nil
	}
	before, err := textByID(base)
	if err != nil {
		return nil, "", fmt.Errorf("%s:%s: %w", opts.base, behaviourFile, err)
	}
	var changes []breakingChange
	for _, id := range slices.Sorted(maps.Keys(before)) {
		value, kept := after[id]
		text := id + ": removed; it was " + before[id]
		if kept {
			if !factBreaks[factKind(id)](before[id], value) {
				continue
			}
			text = id + ": changed from " + before[id] + " to " + value
		}
		changes = append(changes, breakingChange{source: behaviourFile, text: text})
	}
	return changes, "", nil
}

// factKind returns the kind of the fact id: the part before its first dot.
func factKind(id string) string {
	kind, _, _ := strings.Cut(id, ".")
	return kind
}

// operationMap is testdata/operation-map.json: in each section, the requests that each public
// method sends. The section methods holds operations, and facts_via_pdp the routes of the PDP
// container that a method calls with WithFactsViaPDP.
type operationMap map[string]map[string][]string

// unsentOperations returns a breaking change for each request that a section of the base's
// testdata/operation-map.json has for a method and the same section of the working tree's has not.
func unsentOperations(ctx context.Context, opts options, sys system) ([]breakingChange, error) {
	base, head, err := bothSides(ctx, opts, sys, operationMapFile)
	if err != nil {
		return nil, err
	}
	before, err := parseOperationMap(base)
	if err != nil {
		return nil, fmt.Errorf("%s:%s: %w", opts.base, operationMapFile, err)
	}
	after, err := parseOperationMap(head)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", operationMapFile, err)
	}
	var changes []breakingChange
	for _, section := range slices.Sorted(maps.Keys(before)) {
		changes = append(changes, unsent(before[section], after[section])...)
	}
	return changes, nil
}

// parseOperationMap parses an operation map. It fails when the map lists no method.
func parseOperationMap(content []byte) (operationMap, error) {
	var m operationMap
	if err := json.Unmarshal(content, &m); err != nil {
		return nil, err
	}
	if len(m["methods"]) == 0 {
		return nil, errors.New("its methods key maps no method")
	}
	return m, nil
}

// unsent returns a breaking change for each request that a method has in before and not in after.
func unsent(before, after map[string][]string) []breakingChange {
	var changes []breakingChange
	for _, method := range slices.Sorted(maps.Keys(before)) {
		for _, request := range before[method] {
			if !slices.Contains(after[method], request) {
				changes = append(changes, breakingChange{
					source: operationMapFile,
					text:   method + ": no longer sends " + request,
				})
			}
		}
	}
	return changes
}

// modelMap is the part of tools/drift/model-map.yaml that apisurface reads: for each models
// type, its fields with their required flags. The other keys of the file are ignored.
type modelMap struct {
	Models map[string]struct {
		Fields map[string]struct {
			Required bool `yaml:"required"`
		} `yaml:"fields"`
	} `yaml:"models"`
}

// newlyRequired returns a breaking change for each field of a models type of the base's model
// map that the working tree's map marks required and the base's has not required, or does not
// have: a request model then rejects input that the base accepted. A models type that only the
// working tree's map has is new, and its required fields break nothing. When neither commit has
// the file it returns a note instead; when only the base has it, an error.
func newlyRequired(ctx context.Context, opts options, sys system,
) ([]breakingChange, string, error) {
	base, inBase, err := sys.fileAt(ctx, opts.root, opts.base, modelMapFile)
	if err != nil {
		return nil, "", err
	}
	head, err := os.ReadFile(filepath.Join(opts.root, modelMapFile))
	inHead := err == nil
	switch {
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return nil, "", err
	case !inHead && inBase:
		return nil, "", fmt.Errorf("%s is in %s but not in the working tree", modelMapFile,
			opts.base)
	case !inHead:
		return nil, "no " + modelMapFile + " yet: no field can turn required", nil
	case !inBase:
		return nil, modelMapFile + " is new: no field turned required", nil
	}
	before, err := parseModelMap(base)
	if err != nil {
		return nil, "", fmt.Errorf("%s:%s: %w", opts.base, modelMapFile, err)
	}
	after, err := parseModelMap(head)
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", modelMapFile, err)
	}
	var changes []breakingChange
	for _, model := range slices.Sorted(maps.Keys(after.Models)) {
		baseModel, known := before.Models[model]
		if !known {
			continue
		}
		fields := after.Models[model].Fields
		for _, field := range slices.Sorted(maps.Keys(fields)) {
			old, existed := baseModel.Fields[field]
			if !fields[field].Required || old.Required {
				continue
			}
			change := "turned required"
			if !existed {
				change = "added as required"
			}
			changes = append(changes, breakingChange{
				source: modelMapFile,
				text:   "models." + model + " field " + field + ": " + change,
			})
		}
	}
	return changes, "", nil
}

// parseModelMap parses a model map. It fails when the map lists no models type.
func parseModelMap(content []byte) (modelMap, error) {
	var m modelMap
	if err := yaml.Unmarshal(content, &m); err != nil {
		return modelMap{}, err
	}
	if len(m.Models) == 0 {
		return modelMap{}, errors.New("its models key maps no models type")
	}
	return m, nil
}

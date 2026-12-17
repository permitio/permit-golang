package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The files that apicoverage reads from the specs directory.
const (
	controlPlaneFile = "control-plane.json"
	pdpContainerFile = "pdp-container.json"
	pdpCloudFile     = "pdp-cloud.json"
	pdpExtraFile     = "pdp-container.extra.json"
	coverageFile     = "coverage.yaml"
)

// The stages of an operation.
const (
	stageGA         = "GA"
	stageEAP        = "EAP"
	stageDeprecated = "deprecated"
)

// eapTag matches a tag that marks an operation EAP, such as "Policy Guards (EAP)".
var eapTag = regexp.MustCompile(`\bEAP\b`)

// known is a route that a spec or pdp-container.extra.json lists.
type known struct {
	// method is the route's method, or ANY for a route of pdp-container.extra.json that takes
	// several, which methods lists.
	method  string
	path    string
	methods []string
	// id is the operationId of the route: pdp-container.json's when it lists it, else
	// pdp-cloud.json's; empty for a route that only pdp-container.extra.json lists. aliases are
	// the route's other operationIds.
	id      string
	aliases []string
	// stage is the stage that the spec gives the operation; GA for a route no spec lists.
	stage string
	// listed says that a published spec lists the route, not only pdp-container.extra.json.
	listed bool
	// params are the names of the operation's query parameters.
	params []string
}

// key returns the route as coverage.yaml writes it.
func (k known) key() string {
	return k.method + " " + k.path
}

// inventory is what the specs list: the routes of the control plane and of the PDP, and the
// mounts of the container PDP.
type inventory struct {
	controlPlane map[string]*known
	pdp          map[string]*known
	mounts       []mount
}

// openAPI is the part of an OpenAPI spec that apicoverage reads.
type openAPI struct {
	Paths map[string]map[string]json.RawMessage `json:"paths"`
}

// openAPIOperation is the part of an operation of an OpenAPI spec that apicoverage reads.
type openAPIOperation struct {
	OperationID string   `json:"operationId"` //nolint:tagliatelle // OpenAPI's name.
	Tags        []string `json:"tags"`
	Deprecated  bool     `json:"deprecated"`
	Parameters  []struct {
		Name string `json:"name"`
		In   string `json:"in"`
	} `json:"parameters"`
}

// readSpec returns the operations of the OpenAPI spec in the file, by route.
func readSpec(file string) (map[string]*known, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var spec openAPI
	if err := json.Unmarshal(data, &spec); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", file, err)
	}
	ops := map[string]*known{}
	for path, item := range spec.Paths {
		if _, err := parseTemplate(path); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		for name, raw := range item {
			method := strings.ToUpper(name)
			if !slices.Contains(routeMethods, method) {
				continue
			}
			var op openAPIOperation
			if err := json.Unmarshal(raw, &op); err != nil {
				return nil, fmt.Errorf("%s: %s %s: %w", file, method, path, err)
			}
			if op.OperationID == "" {
				return nil, fmt.Errorf("%s: %s %s has no operationId", file, method, path)
			}
			k := &known{
				method: method, path: path, id: op.OperationID, stage: stageOf(op),
				listed: true,
			}
			for _, p := range op.Parameters {
				if p.In == "query" {
					k.params = append(k.params, p.Name)
				}
			}
			ops[k.key()] = k
		}
	}
	if len(ops) == 0 {
		return nil, fmt.Errorf("%s lists no operation", file)
	}
	return ops, nil
}

// stageOf returns the stage of an operation: deprecated when the spec marks it deprecated, else
// EAP when one of its tags says EAP, else GA.
func stageOf(op openAPIOperation) string {
	if op.Deprecated {
		return stageDeprecated
	}
	if slices.ContainsFunc(op.Tags, eapTag.MatchString) {
		return stageEAP
	}
	return stageGA
}

// extras is the part of pdp-container.extra.json that apicoverage reads.
type extras struct {
	Mounts []struct {
		Prefix string `json:"prefix"`
		SameAs string `json:"same_as"`
	} `json:"mounts"`
	Routes []struct {
		Methods []string `json:"methods"`
		Path    string   `json:"path"`
	} `json:"routes"`
}

// readInventory reads the specs from dir, and the control plane's and the cloud PDP's from live
// instead when it is not empty.
func readInventory(dir, live string) (*inventory, error) {
	liveDir := dir
	if live != "" {
		liveDir = live
	}
	control, err := readSpec(filepath.Join(liveDir, controlPlaneFile))
	if err != nil {
		return nil, err
	}
	container, err := readSpec(filepath.Join(dir, pdpContainerFile))
	if err != nil {
		return nil, err
	}
	cloud, err := readSpec(filepath.Join(liveDir, pdpCloudFile))
	if err != nil {
		return nil, err
	}
	pdp := container
	for key, op := range cloud {
		if k, ok := pdp[key]; ok {
			if op.id != k.id {
				k.aliases = append(k.aliases, op.id)
			}
			continue
		}
		pdp[key] = op
	}
	inv := &inventory{controlPlane: control, pdp: pdp}
	if err := inv.addExtras(filepath.Join(dir, pdpExtraFile)); err != nil {
		return nil, err
	}
	return inv, nil
}

// addExtras adds the routes and mounts of pdp-container.extra.json to the PDP's. The tests of
// specsnap check the rest of the file.
func (inv *inventory) addExtras(file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var ex extras
	if err := json.Unmarshal(data, &ex); err != nil {
		return fmt.Errorf("parsing %s: %w", file, err)
	}
	for _, r := range ex.Routes {
		if len(r.Methods) == 0 {
			return fmt.Errorf("%s: %s has no methods", file, r.Path)
		}
		for _, m := range r.Methods {
			if !slices.Contains(routeMethods, m) {
				return fmt.Errorf("%s: %s has the method %q", file, r.Path, m)
			}
		}
		k := &known{method: r.Methods[0], path: r.Path, stage: stageGA}
		if len(r.Methods) > 1 {
			k.method, k.methods = anyMethod, slices.Clone(r.Methods)
		}
		if _, err := parseTemplate(r.Path); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		if _, ok := inv.pdp[k.key()]; !ok {
			inv.pdp[k.key()] = k
		}
	}
	for _, m := range ex.Mounts {
		prefix, err := parseTemplate(m.Prefix)
		if err != nil {
			return fmt.Errorf("%s: the mount %s: %w", file, m.Prefix, err)
		}
		sameAs, err := parseTemplate(m.SameAs)
		if err != nil || sameAs.literals() != len(sameAs.segments) {
			return fmt.Errorf("%s: the mount %s is the same as %q, which is not a path of "+
				"literal segments", file, m.Prefix, m.SameAs)
		}
		mnt := mount{prefix: prefix}
		for _, s := range sameAs.segments {
			mnt.sameAs = append(mnt.sameAs, s.literal)
		}
		inv.mounts = append(inv.mounts, mnt)
	}
	return nil
}

// readJSON decodes the JSON file into v, rejecting unknown fields.
func readJSON(file string, v any) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("parsing %s: %w", file, err)
	}
	return nil
}

// operationMapFile is the operation map's default path, relative to the repository root.
const operationMapFile = "testdata/operation-map.json"

// opMap is testdata/operation-map.json: the operationIds of the wire cases of each public
// method, and the routes under /facts that the wire cases of a method of the facts API send to
// the PDP container, such as "POST /facts/users", whose rows the container's spec gives
// operationIds that no wire case names.
type opMap struct {
	Methods     map[string][]string `json:"methods"`
	FactsViaPDP map[string][]string `json:"facts_via_pdp"`
}

// pdpFactsPrefix starts the path of each route under which the PDP container serves the facts
// API.
const pdpFactsPrefix = "/facts/"

// readOperationMap reads the operation map, and checks that each route of its facts_via_pdp is a
// method, a space and a path under /facts/.
func readOperationMap(file string) (opMap, error) {
	var m opMap
	if err := readJSON(file, &m); err != nil {
		return opMap{}, err
	}
	if m.Methods == nil {
		return opMap{}, fmt.Errorf("%s has no methods object", file)
	}
	for _, method := range slices.Sorted(maps.Keys(m.FactsViaPDP)) {
		for _, route := range m.FactsViaPDP[method] {
			verb, path, err := parseRoute(route)
			rest, under := strings.CutPrefix(path, pdpFactsPrefix)
			if err != nil || verb == anyMethod || !under || rest == "" {
				return opMap{}, fmt.Errorf("%s: facts_via_pdp: %s sends %q, which is not a "+
					"method, a space and a path under %s", file, method, route, pdpFactsPrefix)
			}
		}
	}
	return m, nil
}

// methodName matches a public method, <Type>.<Method>.
var methodName = regexp.MustCompile(`^[A-Z][A-Za-z0-9_]*\.[A-Z][A-Za-z0-9_]*$`)

// readMethods reads a list of methods, such as those whose end-to-end scenario is advisory: one
// method and its reason per line; blank lines and lines that start with # are ignored.
func readMethods(file string) (map[string]bool, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // Read only; a close error loses nothing.
	methods := map[string]bool{}
	scanner := bufio.NewScanner(f)
	for n := 1; scanner.Scan(); n++ {
		text := scanner.Text()
		if strings.TrimSpace(text) == "" || strings.HasPrefix(text, "#") {
			continue
		}
		method, reason, _ := strings.Cut(text, " ")
		switch {
		case !methodName.MatchString(method):
			return nil, fmt.Errorf("%s:%d: %q does not start with a method, such as "+
				"UsersService.Get", file, n, text)
		case strings.TrimSpace(reason) == "":
			return nil, fmt.Errorf("%s:%d: %s has no reason", file, n, method)
		case methods[method]:
			return nil, fmt.Errorf("%s:%d: %s is listed twice", file, n, method)
		}
		methods[method] = true
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("reading %s: %w", file, err)
	}
	return methods, nil
}

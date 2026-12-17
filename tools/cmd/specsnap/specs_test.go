package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// specsDir is the committed snapshot directory, tools/specs.
var specsDir = filepath.Join("..", "..", "specs")

// sourcePattern matches a file:line citation.
var sourcePattern = regexp.MustCompile(`^[a-z][A-Za-z0-9_/.-]*\.(go|rs|py):[1-9][0-9]*$`)

// readSpecsJSON decodes a JSON file of tools/specs, rejecting unknown fields.
func readSpecsJSON(t *testing.T, name string, v any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(specsDir, name))
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

// specOperations returns the operation IDs of a committed snapshot by "METHOD path".
func specOperations(t *testing.T, name string) map[string]string {
	t.Helper()
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	data, err := os.ReadFile(filepath.Join(specsDir, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	ops := map[string]string{}
	for path, item := range spec.Paths {
		for method, raw := range item {
			if !slices.Contains(httpMethods, method) {
				continue
			}
			var op struct {
				OperationID string `json:"operationId"` //nolint:tagliatelle // OpenAPI's name.
			}
			if err := json.Unmarshal(raw, &op); err != nil {
				t.Fatal(err)
			}
			ops[strings.ToUpper(method)+" "+path] = op.OperationID
		}
	}
	return ops
}

// TestCommittedSnapshots checks that the committed snapshots match lock.json, and that they are
// the specs the SDK is built against.
func TestCommittedSnapshots(t *testing.T) {
	sys := system{sources: sources}
	code, out := runSpecsnap(t, sys, "-dir", specsDir, "-verify")
	if code != exitPassed {
		t.Fatalf("specsnap -verify on tools/specs exited %d:\n%s", code, out)
	}
	lock := readLockFile(t, specsDir)
	want := map[string]lockEntry{
		"control-plane": {
			URL: "https://api.permit.io/v2/openapi.json", Fetched: "2026-12-16",
			SourceSHA256: "4348df5ccd8a4807045902533ff908109da083c2e6b50abdb60c6c0627c65394",
			Operations:   264,
		},
		"pdp-cloud": {
			URL: "https://cloudpdp.api.permit.io/openapi.json", Fetched: "2026-12-16",
			SourceSHA256: "b4ac395bd4b64dcb22c6f976d4652fec0f35085ec0135b5ccd35770cf6fd0226",
			Operations:   11,
		},
		"pdp-container": {
			Image:        "permitio/pdp-v2:0.9.17",
			Digest:       "sha256:8ff1c2ce4d568ece7d9651d3909106b853ffb02d1a2f09d3c9e48fef76dbe848",
			Fetched:      "2026-12-16",
			SourceSHA256: "d1c1cc2050fedc3cf0373d41236b5ed9678f02afd4b02d5cbafcb25a83c6408e",
			Operations:   34,
		},
	}
	for name, entry := range want {
		got := lock[name]
		if got.URL != entry.URL || got.Image != entry.Image || got.Digest != entry.Digest ||
			got.Fetched != entry.Fetched || got.SourceSHA256 != entry.SourceSHA256 ||
			got.Operations != entry.Operations {
			t.Errorf("lock.json %s = %+v, want %+v", name, got, entry)
		}
	}
	minimums := map[string]int{"control-plane": 250, "pdp-cloud": 8, "pdp-container": 30}
	for _, src := range sources {
		if src.url != lock[src.name].URL || src.minOperations != minimums[src.name] {
			t.Errorf("source %s fetches %q with at least %d operations; lock.json has %q, and "+
				"the package doc says %d", src.name, src.url, src.minOperations,
				lock[src.name].URL, minimums[src.name])
		}
	}
	if hubTagsURL != "https://hub.docker.com/v2/repositories/permitio/pdp-v2/tags?"+
		"page_size=100&ordering=last_updated" {
		t.Errorf("Docker Hub's tag list is read from %s", hubTagsURL)
	}
}

// containerExtras is pdp-container.extra.json: what the container PDP serves without listing
// it in its /openapi.json.
type containerExtras struct {
	Image      string `json:"image"`
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
	Routes     []struct {
		Group   string   `json:"group"`
		Methods []string `json:"methods"`
		Path    string   `json:"path"`
		Source  string   `json:"source"`
	} `json:"routes"`
	Mounts []struct {
		Prefix string `json:"prefix"`
		SameAs string `json:"same_as"`
		Source string `json:"source"`
	} `json:"mounts"`
}

// TestContainerExtras checks pdp-container.extra.json: it describes the image of the snapshot,
// lists AuthZEN's 6 routes, the 3 health routes, Trino's 3, the facts catch-all and the
// compatibility mount, each with its source, and none of them is in pdp-container.json.
func TestContainerExtras(t *testing.T) {
	var doc containerExtras
	readSpecsJSON(t, "pdp-container.extra.json", &doc)
	lock := readLockFile(t, specsDir)
	if doc.Image != lock["pdp-container"].Image || doc.Tag != "0.9.17" ||
		doc.Repository != "https://github.com/permitio/PDP" {
		t.Errorf("pdp-container.extra.json is of %s at %s %s, and the snapshot of %s", doc.Image,
			doc.Repository, doc.Tag, lock["pdp-container"].Image)
	}
	ops := specOperations(t, "pdp-container.json")
	groups := map[string]int{}
	for _, route := range doc.Routes {
		groups[route.Group]++
		if !sourcePattern.MatchString(route.Source) || len(route.Methods) == 0 {
			t.Errorf("route %+v has no source or method", route)
		}
		for _, method := range route.Methods {
			if _, listed := ops[method+" "+route.Path]; listed {
				t.Errorf("%s %s is in pdp-container.json", method, route.Path)
			}
		}
	}
	want := map[string]int{"authzen": 6, "health": 3, "trino": 3, "facts": 1}
	if len(groups) != len(want) {
		t.Errorf("groups %v, want %v", groups, want)
	}
	for group, n := range want {
		if groups[group] != n {
			t.Errorf("%d %s routes, want %d", groups[group], group, n)
		}
	}
	if len(doc.Mounts) != 1 || doc.Mounts[0].Prefix != "/v2/facts/{proj_id}/{env_id}" ||
		doc.Mounts[0].SameAs != "/facts" || !sourcePattern.MatchString(doc.Mounts[0].Source) {
		t.Errorf("mounts %+v, want the facts compatibility mount", doc.Mounts)
	}
}

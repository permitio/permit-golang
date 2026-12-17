package scripts

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// trivyStub is a stand-in for Trivy. For --version it prints the version that STUB_VERSION names.
// For a scan it appends its working directory, its arguments, each in brackets, the files in its
// working directory, the go.mod there if there is one, and the TRIVY_ variables of its environment
// to the file STUB_LOG names, prints the file that STUB_REPORT names, logs a line to stderr and
// exits with STUB_EXIT.
const trivyStub = `#!/bin/sh
if [ "$1" = --version ]; then
	printf 'Version: %s\nVulnerability DB:\n  Version: 2\n' "$STUB_VERSION"
	exit 0
fi
{
	echo "$PWD"
	printf '[%s]' "$@"
	echo
	ls -A
	[ ! -f go.mod ] || cat go.mod
	env | grep '^TRIVY_'
} >>"$STUB_LOG"
cat "$STUB_REPORT"
echo "FATAL stub log line" >&2
exit "$STUB_EXIT"
`

const trivyLock = "[trivy]\nversion = 0.75.0\nurl = https://example.com/trivy-{version}.tar.gz\n"

// trivyReport returns the Trivy report fixture name, with change applied to its decoded form when
// change is not nil.
func trivyReport(t *testing.T, name string, change func(report map[string]any)) string {
	t.Helper()
	data := readFile(t, filepath.Join("testdata", name))
	if change == nil {
		return data
	}
	var report map[string]any
	if err := json.Unmarshal([]byte(data), &report); err != nil {
		t.Fatal(err)
	}
	change(report)
	changed, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	return string(changed)
}

// xnetReport returns Trivy's report of a module that requires golang.org/x/net v0.23.0, with
// changes applied to its vulnerabilities in their order; a nil value of a change removes the key.
func xnetReport(t *testing.T, changes ...map[string]any) string {
	t.Helper()
	return trivyReport(t, "trivy-xnet.json", func(report map[string]any) {
		results, _ := report["Results"].([]any)
		result, _ := results[0].(map[string]any)
		vulns, _ := result["Vulnerabilities"].([]any)
		for i, change := range changes {
			v, _ := vulns[i].(map[string]any)
			maps.Copy(v, change)
			maps.DeleteFunc(v, func(_ string, value any) bool { return value == nil })
		}
	})
}

// trivyCase is a run of trivy.sh on a module.
type trivyCase struct {
	name string
	// mode is the first argument, block when empty, and args replace all the arguments. gomod is
	// the module's go.mod, which is not written when empty, and report what Trivy prints.
	mode, gomod, report string
	args                []string
	// out passes a file as the third argument, for the findings or the SBOM, and outDir a
	// directory instead.
	out, outDir bool
	// lock replaces tools/binaries.lock, vars adds to the environment, and noTrivy leaves
	// bin/trivy out.
	lock     string
	vars     map[string]string
	noTrivy  bool
	wantExit int
	// want is in the output, in which MODULE is the module's directory and OUT the third
	// argument; findings are lines of the findings file, which has findingsLen of them.
	want        []string
	findings    []string
	findingsLen int
}

// TestTrivy checks what trivy.sh makes of Trivy's reports and SBOMs, with a stand-in for Trivy.
func TestTrivy(t *testing.T) {
	t.Parallel()
	const (
		noRequires = "module example.com/m\n\ngo 1.26.0\n"
		oneRequire = noRequires + "\nrequire golang.org/x/oauth2 v0.14.0\n"
		xnet       = noRequires + "\nrequire golang.org/x/net v0.23.0\n"
		// Requirements that Trivy leaves out, as a local directory replaces them.
		replaced = "require example.com/local v1.0.0\nreplace example.com/local => ../local\n" +
			"require example.com/one v1.0.0\nreplace example.com/one v1.0.0 => ../one\n"
		leftOut = ", 2 of them replaced by a local directory, which Trivy leaves out\n"
		usage   = "trivy: usage: trivy.sh <block|report> <module directory> [<findings file>], " +
			"or trivy.sh sbom <module directory> <SBOM file>\n"
	)
	empty := trivyReport(t, "trivy-empty.json", nil)
	root := trivyReport(t, "trivy-root.json", nil)
	sbom := trivyReport(t, "trivy-sbom.json", nil)
	tests := []trivyCase{
		{
			name: "Results null and no requirements", gomod: noRequires,
			report: trivyReport(t, "trivy-empty.json", func(report map[string]any) {
				report["Results"] = nil
			}),
			want: []string{
				"\ntrivy: MODULE/go.mod: Trivy 0.75.0; packages: 0, require directives: 0\n" +
					"trivy: HIGH or CRITICAL with a fixed version: 0, other vulnerabilities: 0 " +
					"(block)\ntrivy: PASS\n",
			},
		},
		{
			name: "no Results and one requirement", gomod: xnet, report: empty, wantExit: 2,
			want: []string{
				"trivy: Trivy reported no results for MODULE/go.mod, which has 1 require " +
					"directives\n",
			},
		},
		{
			name: "only the module itself, with no findings", gomod: noRequires, report: root,
			out: true, want: []string{"packages: 0, require directives: 0\n"},
		},
		{
			name: "block a HIGH or CRITICAL vulnerability with a fixed version", gomod: xnet,
			report: xnetReport(t, map[string]any{"FixedVersion": nil, "Status": "affected"},
				map[string]any{"Severity": "CRITICAL", "VendorIDs": nil}),
			out: true, wantExit: 1,
			want: []string{
				"\nCVE-2026-25681  FAIL, CRITICAL, fixed in 0.55.0\n",
				// Those that fail come first, each by its ID.
				"\nCVE-2026-78669 (GO-2026-6611)  FAIL, HIGH, fixed in 0.60.0\n" +
					"    golang.org/x/net v0.23.0\n    net/http: ",
				" Denial of Service via excessive HTTP/2 SETTINGS frames\n" +
					"\nCVE-2024-45338 (GHSA-w32m-9786-jp63, GO-2024-3333)  reported only, HIGH, " +
					"no fixed version\n    golang.org/x/net v0.23.0\n    golang.org/x/net/html: ",
				"\nCVE-2025-22870 (GHSA-qxp5-gwg8-xv66, GO-2025-3503)  reported only, MEDIUM, " +
					"fixed in 0.36.0\n",
				"\nCVE-2026-78659 (GO-2026-6603)  reported only, UNKNOWN, fixed in 0.60.0\n" +
					"    golang.org/x/net v0.23.0\n\n",
				"trivy: MODULE/go.mod: Trivy 0.75.0; packages: 1, require directives: 1\n" +
					"trivy: HIGH or CRITICAL with a fixed version: 6, other vulnerabilities: 12 " +
					"(block)\ntrivy: FAIL\n",
			},
			findingsLen: 18,
			findings: []string{
				`{"id":"CVE-2024-45338","package":"golang.org/x/net","version":"v0.23.0",` +
					`"fix":"","severity":"high",` +
					`"url":"https://avd.aquasec.com/nvd/cve-2024-45338"}`,
				`{"id":"CVE-2025-22870","package":"golang.org/x/net","version":"v0.23.0",` +
					`"fix":"0.36.0","severity":"medium",` +
					`"url":"https://avd.aquasec.com/nvd/cve-2025-22870"}`,
				`{"id":"CVE-2026-78659","package":"golang.org/x/net","version":"v0.23.0",` +
					`"fix":"0.60.0","severity":"",` +
					`"url":"https://avd.aquasec.com/nvd/cve-2026-78659"}`,
			},
		},
		{
			// Values that secreport would reject are cut or dropped, so that no finding is lost.
			name: "report, with findings that have odd values", mode: "report", gomod: xnet,
			report: xnetReport(t,
				map[string]any{
					"PrimaryURL": "https://x.test/" + strings.Repeat("u", 286),
					"PkgName":    strings.Repeat("p", 250), "InstalledVersion": "v0.23.0\t",
				},
				map[string]any{"PrimaryURL": "https://x.test/a)b"},
				map[string]any{"PrimaryURL": "https://x.test/" + strings.Repeat("u", 285)},
				map[string]any{"PrimaryURL": "http://avd.aquasec.com/nvd/cve-2026-33814"},
				map[string]any{"PrimaryURL": nil, "InstalledVersion": nil}),
			out: true,
			want: []string{
				"\nCVE-2026-78669 (GO-2026-6611)  reported only, HIGH, fixed in 0.60.0\n",
				"with a fixed version: 7, other vulnerabilities: 11 (report)\ntrivy: PASS\n",
			},
			findingsLen: 18,
			findings: []string{
				`{"id":"CVE-2024-45338","package":"` + strings.Repeat("p", 197) + `...",` +
					`"version":"v0.23.0 ","fix":"0.33.0","severity":"high","url":""}`,
				`{"id":"CVE-2026-25681","package":"golang.org/x/net","version":"v0.23.0",` +
					`"fix":"0.55.0","severity":"high","url":""}`,
				`{"id":"CVE-2026-27136","package":"golang.org/x/net","version":"v0.23.0",` +
					`"fix":"0.55.0","severity":"high","url":"https://x.test/` +
					strings.Repeat("u", 285) + `"}`,
				`{"id":"CVE-2026-33814","package":"golang.org/x/net","version":"v0.23.0",` +
					`"fix":"0.53.0","severity":"high","url":""}`,
				`{"id":"CVE-2026-39821","package":"golang.org/x/net","version":"",` +
					`"fix":"0.55.0","severity":"high","url":""}`,
			},
		},
		{
			name:     "a findings file that cannot be written",
			gomod:    noRequires,
			report:   root,
			outDir:   true,
			wantExit: 2,
			want:     []string{"trivy: writing the findings to OUT failed\n"},
		},
		{
			name: "requirements replaced by local directories", mode: "report",
			gomod: xnet + replaced, report: xnetReport(t),
			want: []string{"packages: 1, require directives: 3" + leftOut},
		},
		{
			name: "replacements that Trivy does not leave out", report: root, wantExit: 2,
			gomod: noRequires +
				"require example.com/local v1.0.0\nreplace example.com/local v0.9.0 => ../local\n" +
				"require example.com/a v1.0.0\nreplace example.com/a => example.com/fork v1.2.0\n",
			want: []string{
				"trivy: Trivy listed 0 packages for MODULE/go.mod, which has 2 require " +
					"directives\n",
			},
		},
		{
			name: "more packages than requirements", gomod: noRequires, report: xnetReport(t),
			wantExit: 2,
			want:     []string{"trivy: Trivy listed 1 packages for MODULE/go.mod, which has 0"},
		},
		{
			name: "two results for one go.mod", gomod: xnet, wantExit: 2,
			report: trivyReport(t, "trivy-xnet.json", func(report map[string]any) {
				results, _ := report["Results"].([]any)
				report["Results"] = append(results, results[0])
			}),
			want: []string{"trivy: Trivy reported 2 targets for one go.mod\n"},
		},
		{
			name: "Trivy failed", gomod: noRequires, report: root, wantExit: 2,
			vars: map[string]string{"STUB_EXIT": "1"},
			want: []string{"FATAL stub log line\ntrivy: Trivy exited 1\n"},
		},
		{
			name: "empty output", gomod: noRequires, wantExit: 2,
			want: []string{"trivy: Trivy's output is not a JSON report\n"},
		},
		{
			name: "JSON that is not a Trivy report", gomod: noRequires, report: `{"Results":[]}`,
			wantExit: 2, want: []string{"trivy: Trivy's output is not a JSON report\n"},
		},
		{
			name: "no bin/trivy", gomod: noRequires, noTrivy: true, wantExit: 2,
			want: []string{
				"trivy: bin/trivy is missing; install it with .github/scripts/fetch-tool.sh " +
					"trivy\n",
			},
		},
		{
			name: "another Trivy version", gomod: noRequires, wantExit: 2,
			vars: map[string]string{"STUB_VERSION": "0.74.0"},
			want: []string{
				"trivy: bin/trivy reports \"Version: 0.74.0\", want version 0.75.0 from " +
					"tools/binaries.lock; install it with .github/scripts/fetch-tool.sh trivy\n",
			},
		},
		{
			name: "a lock without trivy", gomod: noRequires, lock: "[prek]\nversion = 0.5.5\n",
			wantExit: 2, want: []string{"trivy: tools/binaries.lock has no version for trivy\n"},
		},
		{
			name: "no jq", gomod: noRequires, wantExit: 2,
			vars: map[string]string{"PATH": onlyTools(t, "bash", "dirname", "awk", "go")},
			want: []string{"trivy: jq is not installed, so Trivy's report cannot be read\n"},
		},
		{
			name: "a go.mod that cannot be read", gomod: "module example.com/m\nrequire (\n",
			wantExit: 2, want: []string{"trivy: go mod edit -json could not read MODULE/go.mod\n"},
		},
		{name: "no go.mod", wantExit: 2, want: []string{"trivy: MODULE has no go.mod\n"}},
		{
			name: "another mode", mode: "warn", gomod: noRequires, wantExit: 2,
			want: []string{"trivy: the mode \"warn\" is not block, report or sbom\n"},
		},
		{name: "no arguments", args: []string{}, wantExit: 2, want: []string{usage}},
		{
			name: "four arguments", args: []string{"block", ".", "f", "g"}, wantExit: 2,
			want: []string{usage},
		},
		{
			name: "an SBOM", mode: "sbom", gomod: oneRequire + replaced, out: true, report: sbom,
			want: []string{
				"trivy: MODULE/go.mod: Trivy 0.75.0; CycloneDX SBOM, packages: 1, require " +
					"directives: 3" + leftOut,
			},
		},
		{
			name: "an SBOM of a module without requirements", mode: "sbom", gomod: noRequires,
			out: true, report: `{"bomFormat":"CycloneDX","specVersion":"1.7","serialNumber":"u"}`,
			want: []string{"CycloneDX SBOM, packages: 0, require directives: 0\n"},
		},
		{
			name: "an SBOM without a package", mode: "sbom", out: true, wantExit: 2,
			gomod: oneRequire + "require golang.org/x/net v0.23.0\n", report: sbom,
			want: []string{
				"trivy: Trivy listed 1 packages in the SBOM of MODULE/go.mod, which has 2 " +
					"require directives\n",
			},
		},
		{
			name: "an SBOM without a serial number", mode: "sbom", gomod: noRequires, out: true,
			report: `{"bomFormat":"CycloneDX","specVersion":"1.7"}`, wantExit: 2,
			want: []string{"trivy: Trivy's output is not a CycloneDX SBOM\n"},
		},
		{
			name: "an SBOM of another format", mode: "sbom", gomod: noRequires, out: true,
			report: `{"bomFormat":"SPDX","specVersion":"1.7","serialNumber":"u"}`, wantExit: 2,
			want: []string{"trivy: Trivy's output is not a CycloneDX SBOM\n"},
		},
		{
			name: "an SBOM that Trivy fails", mode: "sbom", gomod: oneRequire, out: true,
			report: sbom, vars: map[string]string{"STUB_EXIT": "1"}, wantExit: 2,
			want: []string{"FATAL stub log line\ntrivy: Trivy exited 1\n"},
		},
		{
			name: "an SBOM file that cannot be written", mode: "sbom", gomod: oneRequire,
			outDir: true, report: sbom, wantExit: 2,
			want: []string{"trivy: writing the SBOM to OUT failed\n"},
		},
		{
			name: "an SBOM without a file", args: []string{"sbom", "."}, wantExit: 2,
			want: []string{usage},
		},
	}
	stub := writeStub(t, "trivy", trivyStub)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			runTrivy(t, tt, stub)
		})
	}
}

// runTrivy runs trivy.sh as tt says, with stub as bin/trivy, and checks what it printed, how it
// called Trivy, and the file it wrote.
func runTrivy(t *testing.T, tt trivyCase, stub string) {
	t.Helper()
	root, module, work := t.TempDir(), t.TempDir(), t.TempDir()
	linkScripts(t, root, "trivy.sh")
	if !tt.noTrivy {
		linkFile(t, root, "bin/trivy", stub)
	}
	lock := trivyLock
	if tt.lock != "" {
		lock = tt.lock
	}
	writeFiles(t, root, map[string]string{"tools/binaries.lock": lock})
	if tt.gomod != "" {
		writeFiles(t, module, map[string]string{"go.mod": tt.gomod})
	}
	writeFiles(t, work, map[string]string{"report": tt.report})
	mode, log, out := "block", filepath.Join(work, "log"), filepath.Join(work, "out")
	if tt.mode != "" {
		mode = tt.mode
	}
	args := []string{mode, module}
	switch {
	case tt.args != nil:
		args = tt.args
	case tt.out:
		args = append(args, out)
	case tt.outDir:
		out = t.TempDir()
		args = append(args, out)
	}

	got := runLinked(t, root, environ(map[string]string{
		"STUB_LOG": log, "STUB_REPORT": filepath.Join(work, "report"), "STUB_EXIT": "0",
		"STUB_VERSION": "0.75.0", "TRIVY_SEVERITY": "LOW", "TRIVY_IGNOREFILE": ".trivyignore",
	}, tt.vars), "trivy.sh", args...)

	got.stdout = strings.NewReplacer(module, "MODULE", out, "OUT").Replace(got.stdout)
	got.check(t, tt.wantExit, tt.want...)
	verdict := map[int]string{0: "trivy: PASS\n", 1: "trivy: FAIL\n", 2: "trivy: DID NOT RUN\n"}
	if !strings.HasSuffix(got.stdout, verdict[tt.wantExit]) {
		t.Errorf("stdout does not end with the verdict:\n%s", got.stdout)
	}
	if tt.wantExit != 2 {
		checkTrivyCall(t, readFile(t, log), module, root, mode == "sbom")
	}
	if !tt.out {
		return
	}
	written := readFile(t, out)
	if mode == "sbom" {
		want := tt.report
		if tt.wantExit != 0 {
			want = ""
		}
		if written != want {
			t.Errorf("the SBOM file holds\n%s\nwant\n%s", written, want)
		}
		return
	}
	lines := slices.Collect(strings.Lines(written))
	if len(lines) != tt.findingsLen {
		t.Errorf("the findings file has %d lines, want %d:\n%s", len(lines), tt.findingsLen,
			written)
	}
	for _, line := range tt.findings {
		if !slices.Contains(lines, line+"\n") {
			t.Errorf("the findings file does not hold\n%s\nit holds:\n%s", line, written)
		}
	}
}

// checkTrivyCall checks by the stub's log that it ran once, in a directory outside the repository
// and the module, with every setting on its command line and no TRIVY_ variable in its environment:
// a scan in an empty directory, of the module's go.mod by its path, or, with sbom, an SBOM in a
// directory that holds only a copy of the module's go.mod, which Trivy reads as go.mod, so that
// the SBOM names no path of the machine.
func checkTrivyCall(t *testing.T, log, module, root string, sbom bool) {
	t.Helper()
	const settings = "[--config][][--ignorefile][][--skip-version-check][--disable-telemetry]" +
		"[--no-progress]"
	gomod := filepath.Join(module, "go.mod")
	want := "[fs][--scanners][vuln][--list-all-pkgs][--format][json][--exit-code][0]" + settings +
		"[" + gomod + "]\n"
	if sbom {
		want = "[fs][--format][cyclonedx]" + settings + "[go.mod]\ngo.mod\n" + readFile(t, gomod)
	}
	dir, call, _ := strings.Cut(log, "\n")
	if call != want {
		t.Errorf("Trivy ran with:\n%s\nwant one run with:\n%s", call, want)
	}
	for _, other := range []string{module, root} {
		if strings.HasPrefix(dir, other) {
			t.Errorf("Trivy ran in %s, inside %s", dir, other)
		}
	}
}

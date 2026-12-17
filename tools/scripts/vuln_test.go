package scripts

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// vulnStub stands in for every program vuln.sh runs: go on PATH, fetch-tool.sh and trivy.sh in
// .github/scripts, and bin/govulncheck, bin/vulnscan and bin/secreport, which the stub links to
// itself when vuln.sh builds them with go. It acts by the name it was run as. It appends its name,
// its working directory, its arguments and its GH_TOKEN and GITHUB_TOKEN to the file STUB_LOG
// names; go get also logs the files of the ceiling, and secreport the results it was given. Each
// step exits with the code that STUB_CODES gives it, as space-separated "<step>=<code>" pairs, and
// 0 otherwise. A step is build:<package>, get, mod, fetch, vulnscan, trivy:<directory> for a scan
// of trivy.sh, sbom for its SBOM, or secreport.
const vulnStub = `#!/bin/sh
name=${0##*/}
{
	printf '%s|%s|' "$name" "$PWD"
	printf '%s ' "$@"
	printf '|GH_TOKEN=%s|GITHUB_TOKEN=%s\n' "${GH_TOKEN-unset}" "${GITHUB_TOKEN-unset}"
} >>"$STUB_LOG"
case "$name" in
go)
	if [ "$1" = -C ]; then
		ln -s "$STUB" "$5"
		step="build:$6"
	else
		step=$1
		[ "$1" != get ] || ls -A | sed 's/^/ceiling has /' >>"$STUB_LOG"
	fi
	;;
fetch-tool.sh) step=fetch ;;
trivy.sh)
	step="trivy:$2"
	[ "$1" != sbom ] || step=sbom
	echo "trivy $1 $2"
	;;
vulnscan) step=vulnscan; echo "vulnscan: scanned" ;;
secreport)
	step=secreport
	for file in "$6"/*; do
		printf 'result %s: %s\n' "${file##*/}" "$(cat "$file")" >>"$STUB_LOG"
	done
	echo "secreport: verdict"
	;;
*) exit 99 ;;
esac
for pair in $STUB_CODES; do
	if [ "${pair%%=*}" = "$step" ]; then exit "${pair#*=}"; fi
done
exit 0
`

// TestVuln checks which programs vuln.sh runs, with a stand-in for each: where, with which
// arguments, and with the token for secreport alone. Workflow commands resume only once the
// scans end, for the annotations of secreport.
func TestVuln(t *testing.T) {
	t.Parallel()
	const (
		scanned = "|GH_TOKEN=unset|GITHUB_TOKEN=unset"
		names   = "govulncheck trivy-floor trivy-ceiling trivy-tools trivy-sbom "
	)
	build := func(out, pkg string) string {
		return "go|ROOT|-C tools build -o ROOT/bin/" + out + " " + pkg + " " + scanned
	}
	prepared := []string{
		build("govulncheck", "golang.org/x/vuln/cmd/govulncheck"),
		build("vulnscan", "./cmd/vulnscan"),
		build("secreport", "./cmd/secreport"),
		"fetch-tool.sh|ROOT|trivy " + scanned,
		"go|WORK/ceiling|get -u -t ./... " + scanned,
		"ceiling has .github", "ceiling has go.mod", "ceiling has tools",
		"go|WORK/ceiling|mod tidy " + scanned,
	}
	scans := []string{
		"vulnscan|ROOT|-ceiling WORK/ceiling " + scanned,
		"trivy.sh|ROOT|block . " + scanned,
		"trivy.sh|WORK|block ceiling " + scanned,
		"trivy.sh|ROOT|report tools " + scanned,
		"trivy.sh|ROOT|sbom . WORK/sbom.cdx.json " + scanned,
	}
	report := "secreport|ROOT|-id vuln -title Vulnerabilities -dir WORK/results "
	// results are the lines secreport logs for the results directory, whose scans exited with
	// codes, in the order of their names.
	results := func(codes ...string) []string {
		outputs := [][2]string{
			{"govulncheck", "vulnscan: scanned"},
			{"trivy-ceiling", "trivy block ceiling"},
			{"trivy-floor", "trivy block ."},
			{"trivy-sbom", "trivy sbom ."},
			{"trivy-tools", "trivy report tools"},
		}
		var lines []string
		for i, scan := range outputs {
			lines = append(lines, "result "+scan[0]+".exit: "+codes[i],
				"result "+scan[0]+".out: "+scan[1])
		}
		return lines
	}
	tests := []struct {
		name string
		args []string
		vars map[string]string
		// wantExit is vuln.sh's exit code, wantLog the lines the stub logs, and want what
		// vuln.sh prints while workflow commands are stopped.
		wantExit int
		wantLog  []string
		want     string
	}{
		{
			name: "every scan passes, in the CI job",
			vars: map[string]string{
				"GITHUB_STEP_SUMMARY": "/summary", "GITHUB_SERVER_URL": "https://github.com",
				"GITHUB_REPOSITORY": "octo/repo", "GITHUB_RUN_ID": "99", "PR_NUMBER": "7",
				"PR_HEAD_REPO": "fork/repo",
			},
			wantLog: slices.Concat(prepared, scans, []string{
				report + "-summary /summary " +
					"-run-url https://github.com/octo/repo/actions/runs/99 " +
					"-pr 7 -repo octo/repo -head-repo fork/repo " + names +
					"|GH_TOKEN=gh-token|GITHUB_TOKEN=unset",
			}, results("0", "0", "0", "0", "0")),
			want: "vuln: govulncheck\nvulnscan: scanned\nvuln: trivy-floor\ntrivy block .\n" +
				"vuln: trivy-ceiling\ntrivy block ceiling\nvuln: trivy-tools\n" +
				"trivy report tools\nvuln: trivy-sbom\ntrivy sbom .\n",
		},
		{
			name: "scans that fail or do not run, on a clone", wantExit: 1,
			vars: map[string]string{
				"STUB_CODES": "vulnscan=1 trivy:ceiling=2 sbom=2 secreport=1",
			},
			wantLog: slices.Concat(prepared, scans, []string{
				report + names + "|GH_TOKEN=gh-token|GITHUB_TOKEN=unset",
			}, results("1", "2", "0", "2", "0")),
		},
		{
			name: "a program that does not build", wantExit: 2,
			vars:    map[string]string{"STUB_CODES": "build:./cmd/vulnscan=1"},
			wantLog: prepared[:2],
			want:    "vuln: building vulnscan failed\nvuln: DID NOT RUN\n",
		},
		{
			name: "Trivy that cannot be installed", wantExit: 2,
			vars:    map[string]string{"STUB_CODES": "fetch=2"},
			wantLog: prepared[:4],
			want: "vuln: installing Trivy with .github/scripts/fetch-tool.sh failed\n" +
				"vuln: DID NOT RUN\n",
		},
		{
			name: "a ceiling whose dependencies cannot be updated", wantExit: 2,
			vars:    map[string]string{"STUB_CODES": "get=1"},
			wantLog: prepared[:8],
			want: "vuln: moving the dependencies of the ceiling to their newest versions failed\n" +
				"vuln: DID NOT RUN\n",
		},
		{
			name: "prepare only", args: []string{"--prepare", "PREP"},
			wantLog: slices.Concat(prepared[:4], []string{
				"go|PREP|get -u -t ./... " + scanned,
				"ceiling has .github", "ceiling has go.mod", "ceiling has tools",
				"go|PREP|mod tidy " + scanned,
			}),
			want: "vuln: prepared the programs, Trivy and the ceiling in PREP\n",
		},
		{
			name: "prepare in a directory that exists", args: []string{"--prepare", "."},
			wantExit: 2, wantLog: prepared[:4],
			want: "vuln: creating the ceiling's directory . failed\nvuln: DID NOT RUN\n",
		},
		{
			name: "an argument", args: []string{"--fast"}, wantExit: 2,
			want: "vuln: usage: vuln.sh [--prepare <directory>]\nvuln: DID NOT RUN\n",
		},
		{
			name: "--prepare without a directory", args: []string{"--prepare", ""}, wantExit: 2,
			want: "vuln: usage: vuln.sh [--prepare <directory>]\nvuln: DID NOT RUN\n",
		},
	}
	stub, bin := writeStub(t, "stub", vulnStub), t.TempDir()
	linkFile(t, bin, "go", stub)
	workDir := regexp.MustCompile(`TMP/vuln\.[A-Za-z0-9]+`)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root, tmp, logs := t.TempDir(), t.TempDir(), t.TempDir()
			linkScripts(t, root, "vuln.sh")
			linkFile(t, root, ".github/scripts/fetch-tool.sh", stub)
			linkFile(t, root, ".github/scripts/trivy.sh", stub)
			writeFiles(t, root, map[string]string{
				"go.mod": "module example.com/m\n", "tools/go.mod": "module example.com/m/tools\n",
				".git/HEAD": "ref: refs/heads/main\n", "bin/old": "an old build\n",
			})
			log, prep := filepath.Join(logs, "log"), filepath.Join(logs, "ceiling")
			args := slices.Clone(tt.args)
			if i := slices.Index(args, "PREP"); i >= 0 {
				args[i] = prep
			}

			got := runLinked(t, root, environ(map[string]string{
				"PATH": pathWith(bin), "TMPDIR": tmp, "STUB": stub, "STUB_LOG": log,
				"GH_TOKEN": "gh-token", "GITHUB_TOKEN": "github-token", "GITHUB_STEP_SUMMARY": "",
				"GITHUB_SERVER_URL": "", "GITHUB_REPOSITORY": "", "GITHUB_RUN_ID": "",
				"PR_NUMBER": "", "PR_HEAD_REPO": "",
			}, tt.vars), "vuln.sh", args...)

			got.check(t, tt.wantExit)
			names := strings.NewReplacer(prep, "PREP", tmp, "TMP", root, "ROOT")
			stopped, after := splitStopped(t, names.Replace(got.stdout))
			if !strings.HasSuffix(stopped, tt.want) {
				t.Errorf("stdout does not end with %q before workflow commands resume:\n%s",
					tt.want, got.stdout)
			}
			wantAfter := ""
			if strings.Contains(strings.Join(tt.wantLog, "\n"), "secreport|") {
				wantAfter = "secreport: verdict\n"
			}
			if after != wantAfter {
				t.Errorf("printed %q after workflow commands resumed, want %q", after, wantAfter)
			}
			logged := workDir.ReplaceAllString(names.Replace(readFile(t, log)), "WORK")
			if want := strings.Join(tt.wantLog, "\n"); strings.TrimSuffix(logged, "\n") != want {
				t.Errorf("the stub logged:\n%s\nwant:\n%s", logged, want)
			}
			if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
				t.Errorf("vuln.sh left %d entries in TMPDIR (%v), want none", len(entries), err)
			}
		})
	}
}

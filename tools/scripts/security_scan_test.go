package scripts

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// scanStub stands in for every program security-scan.sh runs but git, jq, gitleaks and secreport.
// It acts by the name it was run as, and appends its name, working directory, arguments and the
// secrets in its environment to the file STUB_LOG names. Each step exits with the code that
// STUB_CODES gives it, as space-separated "<step>=<code>" pairs, and 0 otherwise.
//
//   - go: -C tools build links the program it builds to STUB_SECREPORT for secreport (step
//     build:<program>). For the consumer module, mod init writes go.mod;
//     list -m answers by STUB_LATEST: none, error, or the version to print, after a download
//     line on stderr; list -f prints three packages, one of them internal; get does nothing, and
//     mod tidy copies main.go to STUB_DIR.
//   - vuln.sh: --prepare makes the ceiling with a go.mod and links bin/vulnscan to the stub.
//   - vulnscan and trivy.sh: step vulnscan-<tree> and trivy-<tree>; unless the step exits 2 or
//     STUB_NO_FINDINGS names it, they write the findings that STUB_DIR/<step>.findings holds,
//     or an empty findings file.
//   - fetch-tool.sh: links bin/gitleaks to STUB_GITLEAKS and bin/trufflehog to the stub.
//   - gitleaks, when STUB_GITLEAKS is the stub: version prints STUB_GITLEAKS_VERSION; a scan
//     (step gitleaks) logs STUB_DIR/gitleaks.log on stderr and writes an empty report.
//   - grep, when a case puts it first in PATH: -cvxFf fails as a read error does, and any other
//     grep runs STUB_GREP, the real one.
//   - gh: prints STUB_DIR/alerts.json.
//   - trufflehog: --version prints STUB_TRUFFLEHOG_VERSION; a scan logs GIT_CONFIG_GLOBAL,
//     prints STUB_DIR/trufflehog.json and logs STUB_DIR/trufflehog.log on stderr. As TruffleHog
//     does, it exits 1 on a bare repository without --bare.
const scanStub = `#!/bin/sh
name=${0##*/}
{
	printf '%s|%s|%s|' "$name" "$PWD" "$*"
	printf 'GH_TOKEN=%s|GITHUB_TOKEN=%s|' "${GH_TOKEN-unset}" "${GITHUB_TOKEN-unset}"
	printf 'ALERTS=%s|' "${DEPENDABOT_ALERTS_TOKEN-unset}"
	printf 'ACCEPT=%s|GITLEAKS=%s\n' "${GITLEAKS_HISTORY_ACCEPT_SHA256-unset}" \
		"${GITLEAKS_CONFIG-unset}"
} >>"$STUB_LOG"
value_after() {
	want=$1
	shift
	while [ $# -gt 1 ]; do
		if [ "$1" = "$want" ]; then echo "$2"; return; fi
		shift
	done
}
findings() {
	case " $STUB_NO_FINDINGS " in
	*" $step "*) return ;;
	esac
	if [ -f "$STUB_DIR/$step.findings" ]; then
		cp "$STUB_DIR/$step.findings" "$1"
	else
		: >"$1"
	fi
}
code=0
case "$name" in
go)
	if [ "$1" = -C ]; then
		step="build:${6##*/}"
		case $step in
		build:secreport) ln -sf "$STUB_SECREPORT" "$5" ;;
		*) ln -sf "$STUB" "$5" ;;
		esac
	else
		step="go:$1"
		case "$1 $2" in
		"mod init") echo "module $3" >go.mod ;;
		"list -m")
			step=go:latest
			case $STUB_LATEST in
			none) echo "go: module $4: no matching versions for query \"latest\"" >&2; exit 1 ;;
			error) echo "go: dial tcp: lookup proxy.golang.org: no such host" >&2; exit 1 ;;
			*)
				echo "go: downloading ${4%@*} $STUB_LATEST" >&2
				printf '{"Path":"%s","Version":"%s"}\n' "${4%@*}" "$STUB_LATEST"
				;;
			esac
			;;
		"list -f")
			step=go:packages
			m=${4%/...}
			printf '%s\n%s/models\n%s/internal/x\n' "$m" "$m" "$m"
			;;
		"mod tidy") cp main.go "$STUB_DIR/main.go" ;;
		esac
		echo "GOPROXY=$GOPROXY GOFLAGS=$GOFLAGS GOSUMDB=$GOSUMDB" >>"$STUB_LOG"
	fi
	;;
vuln.sh)
	step=prepare
	mkdir "$2" && echo "module x" >"$2/go.mod"
	ln -sf "$STUB" bin/vulnscan
	;;
vulnscan)
	tree=$(value_after -only "$@")
	[ -n "$tree" ] || tree=consumer
	step="vulnscan-$tree"
	echo "vulnscan: $tree"
	;;
trivy.sh)
	step="trivy-$2"
	[ "$2" != . ] || step=trivy-floor
	echo "trivy: report $2"
	;;
fetch-tool.sh)
	step="fetch-$1"
	case $1 in
	gitleaks) ln -sf "$STUB_GITLEAKS" bin/gitleaks ;;
	*) ln -sf "$STUB" "bin/$1" ;;
	esac
	echo "$PWD/bin/$1"
	;;
gitleaks)
	if [ "$1" = version ]; then
		echo "$STUB_GITLEAKS_VERSION"
		exit 0
	fi
	step=gitleaks
	[ ! -f "$STUB_DIR/gitleaks.log" ] || cat "$STUB_DIR/gitleaks.log" >&2
	echo '[]' >"$(value_after --report-path "$@")"
	;;
grep)
	if [ "$1" = -cvxFf ]; then
		echo "grep: $3: Input/output error" >&2
		exit 2
	fi
	exec "$STUB_GREP" "$@"
	;;
gh)
	step=gh
	cat "$STUB_DIR/alerts.json"
	;;
trufflehog)
	if [ "$1" = --version ]; then
		echo "trufflehog $STUB_TRUFFLEHOG_VERSION"
		exit 0
	fi
	step=trufflehog
	echo "GIT_CONFIG_GLOBAL=$GIT_CONFIG_GLOBAL" >>"$STUB_LOG"
	case " $* " in
	*" --bare "*) ;;
	*)
		if [ ! -e "${2#file://}/.git" ]; then
			echo '{"level":"error","msg":"error running scan","error":"failed to stat .git"}' >&2
			exit 1
		fi
		;;
	esac
	[ ! -f "$STUB_DIR/trufflehog.json" ] || cat "$STUB_DIR/trufflehog.json"
	[ ! -f "$STUB_DIR/trufflehog.log" ] || cat "$STUB_DIR/trufflehog.log" >&2
	;;
*) exit 99 ;;
esac
for pair in $STUB_CODES; do
	if [ "${pair%%=*}" = "$step" ]; then code=${pair#*=}; fi
done
if [ "$code" -le 1 ]; then
	case $step in
	vulnscan-*) findings "$(value_after -findings "$@")" ;;
	trivy-*) findings "$3" ;;
	esac
fi
exit "$code"
`

// scanCase is one run of security-scan.sh.
type scanCase struct {
	name string
	// keys is the number of Permit API keys the history holds, each in a commit of its own, and
	// in keyDir, and accepted how many of them, from the last, GITLEAKS_HISTORY_ACCEPT_SHA256
	// accepts; extraDigest adds a digest that matches no finding.
	keys, accepted int
	keyDir         string
	extraDigest    bool
	// files are written in STUB_DIR: the findings of a step, alerts.json, trufflehog.json,
	// trufflehog.log and gitleaks.log.
	files map[string]string
	codes string
	// latest is STUB_LATEST, none when empty; trufflehog passes --trufflehog run.
	latest     string
	trufflehog bool
	// shallow runs the script in a shallow clone of the repository; fakeGitleaks runs the stub
	// as gitleaks; failGrep puts the stub first in PATH as grep.
	shallow, fakeGitleaks, failGrep bool
	// vars are added to the environment; args replace the arguments.
	vars map[string]string
	args []string
	// wantExit is the exit code; wantMain the consumer's main.go, when it is written.
	wantExit int
	wantMain string
	// want are parts of stdout, the job summary, the reports of the trees (SECURITY_REPORTS, each
	// a line of its file name and its JSON without spaces) and the locations of the secrets
	// (LOCATIONS_DIR, each line after its file name); wantNot must be in none, and private, the
	// alerts' advisories and where each key is, in none but the locations.
	wantStdout, wantSummary, wantReports, wantLocations, wantNot, private []string
	// wantOutputs is what GITHUB_OUTPUT gets, when it is set.
	wantOutputs string
}

// truffleHogLog is the log of a TruffleHog scan that read the given number of chunks and
// verified the given number of secrets. Its last line holds raw, which the script must never
// print.
func truffleHogLog(raw string, chunks, verified int) string {
	return "not JSON\n" + fmt.Sprintf(`{"level":"info-0","logger":"trufflehog","msg":"finished `+
		`scanning","chunks":%d,"bytes":%d,"verified_secrets":%d,"unverified_secrets":0}`,
		chunks, 100*chunks, verified) + "\n" +
		`{"level":"info-0","logger":"trufflehog","msg":"found","raw":"` + raw + "\"}\n"
}

// TestSecurityScan checks security-scan.sh with the real gitleaks and secreport, and a stand-in for
// every other program. The script runs each source whatever the others did, so a case may have a
// failure of several sources. Every case checks that no output holds a secret, that stdout, the
// summaries and the outputs do not say where a private finding is, and that each secret reaches
// only the program that needs it.
func TestSecurityScan(t *testing.T) {
	t.Parallel()
	const (
		module  = "github.com/permitio/permit-golang/v2"
		highNet = `{"id":"GHSA-4444-5555-6666","package":"golang.org/x/net","severity":"high"}`
		// The findings of Trivy in tools and in the consumer.
		mediumText = `{"id":"CVE-1","package":"golang.org/x/text","severity":"medium"}`
		mediumYAML = `{"id":"CVE-2","package":"go.yaml.in/yaml/v3","severity":"medium"}`
		// A severity that is none of Trivy's four is UNKNOWN.
		unratedText = `{"id":"CVE-3","package":"golang.org/x/text","severity":""}`
		// The findings of vulnscan, which gives no severity: one that it fails on, one in the
		// standard library and one that .github/vulnscan-accept.txt accepts.
		toFix = `{"id":"GO-2026-0002","package":"golang.org/x/net","version":"v0.23.0, ` +
			`v0.24.0","fix":"v0.36.0","url":"https://pkg.go.dev/vuln/GO-2026-0002"}`
		inStdlib = `{"id":"GO-2026-0003","package":"stdlib","version":"go1.26.5"}`
		accepted = `{"id":"GO-2026-0001","package":"golang.org/x/net",` +
			`"fix":"accepted until 2027-01-31: the SDK does not reach it"}`
		cleanLog = "security-scan: dependabot-alerts\nsecurity-scan: octo/repo has 0 open " +
			"Dependabot alerts\n"
		// clean is the report of a scanner that completed and found nothing, after its name.
		clean = `.json: {"scanned":"all its dependencies","incomplete":[],"findings":[]}` + "\n"
		// failed is the start of the report of a scanner that did not complete, after its name.
		failed = `.json: {"scanned":"all its dependencies","incomplete":["a scanner did not ` +
			`complete"],"findings":[`
		cleanOutputs = "history_exit=0\nhistory_findings=0\nhistory_new=0\nalerts_exit=0\n" +
			"alerts=0\n"
	)
	// raw is the secret TruffleHog verified; it must never be printed.
	raw := "permit_key_" + rand.Text()
	verified := fmt.Sprintf(`{"SourceMetadata":{"Data":{"Git":{"commit":"%s","file":"key1.go",`+
		`"line":1}}},"DetectorName":"PermitIO","Verified":true,"Raw":"%s",`+
		`"Redacted":"permit_key_***"}`, strings.Repeat("ab", 20), raw)
	alert := `{"security_advisory":{"ghsa_id":"GHSA-1111-2222-3333","severity":"critical"},` +
		`"security_vulnerability":{"package":{"name":"golang.org/x/net"},` +
		`"vulnerable_version_range":"< 0.40.0","first_patched_version":{"identifier":"0.40.0"}}}`
	// longVerified is a verified secret whose file and redacted value are longer than secreport
	// accepts.
	longFile := strings.Repeat("d/", 120) + "key1.go"
	longVerified, err := json.Marshal(map[string]any{
		"SourceMetadata": map[string]any{"Data": map[string]any{"Git": map[string]any{
			"commit": strings.Repeat("ab", 20), "file": longFile, "line": 1,
		}}},
		"DetectorName": "PermitIO", "Verified": true, "Raw": raw,
		"Redacted": "a\tb" + strings.Repeat("r", 320),
	})
	if err != nil {
		t.Fatal(err)
	}
	const (
		notSet = "history: 0 findings, 0 accepted, 0 new; GITLEAKS_HISTORY_ACCEPT_SHA256 is not " +
			"set, so every finding is new"
		// onPR is what a pull request says about 3 findings in the history.
		onPR = "history: 3 findings; a pull request cannot read the accepted digests, so the " +
			"scheduled scan compares the findings with them\n"
		noCount = "security-scan: TruffleHog's log does not count a scan that read something " +
			"and verified the "
	)
	tests := []scanCase{
		{
			name: "every source completed and found nothing", wantExit: 0,
			wantStdout: []string{
				"security-scan: master-floor\nvulnscan: floor\ntrivy: report .\n",
				"security-scan: master-ceiling\nvulnscan: ceiling\ntrivy: report ceiling\n",
				"security-scan: tools\nvulnscan: tools\ntrivy: report tools\n",
				"security-scan: consumer-v2-latest\nsecurity-scan: " + module +
					" has no release yet\n",
				cleanLog,
				" scanned 1 commits of every ref\n" + notSet + "\n",
				"secreport: Clean: all 6 scans completed, and none found anything.\n" +
					"secreport: Security scan: PASS\n",
			},
			wantSummary: []string{
				"## Security scan: PASS\n\nClean: all 6 scans completed, and none found anything.",
				"| consumer-v2-latest | PASS; no release yet |\n",
				"| history-secrets | PASS; " + notSet + " |\n",
				"(https://github.com/octo/repo/actions/runs/9)",
			},
			wantReports: []string{
				`accept.json: [{"id":"GO-2026-0001","package":"golang.org/x/net",` +
					`"until":"2027-01-31","reason":"the SDK does not reach it",` +
					`"file":".github/vulnscan-accept.txt"}]` + "\n" +
					`govulncheck-consumer-v2-latest.json: {"scanned":"no release yet",` +
					`"incomplete":[],"findings":[]}` + "\n" +
					"govulncheck-master-ceiling" + clean + "govulncheck-master-floor" + clean +
					"govulncheck-tools" + clean + `trivy-consumer-v2-latest.json: {"scanned":` +
					`"no release yet","incomplete":[],"findings":[]}` + "\n" +
					"trivy-master-ceiling" + clean + "trivy-master-floor" + clean +
					"trivy-tools" + clean,
			},
			wantOutputs: cleanOutputs,
		},
		{
			// The planted failure of the history scan: a third key, which no digest accepts.
			// trivy.sh report exits 0 whatever it finds, so its findings in tools count by their
			// file alone.
			name: "findings, a third key in the history among them, are reported and pass",
			keys: 3, accepted: 2,
			files: map[string]string{
				"vulnscan-floor.findings":   toFix + "\n",
				"vulnscan-ceiling.findings": inStdlib + "\n" + accepted + "\n",
				"trivy-tools.findings":      mediumText + "\n" + unratedText + "\n",
				"trivy-consumer.findings":   mediumYAML + "\n",
				"alerts.json":               "[" + alert + "]",
			},
			codes: "vulnscan-floor=1 vulnscan-consumer=1", latest: "v2.0.0",
			wantExit: 0,
			wantMain: "// Command consumer imports every public package of the SDK, as an " +
				"application does.\npackage main\n\nimport (\n\t_ \"" + module + "\"\n\t_ \"" +
				module + "/models\"\n)\n\nfunc main() {}\n",
			wantStdout: []string{
				"security-scan: " + module + "@latest is v2.0.0\n",
				"security-scan: dependabot-alerts\nsecurity-scan: octo/repo has 1 open " +
					"Dependabot alerts\n",
				"history: 3 findings, 2 accepted, 1 new\n",
				"secreport: tools: FINDINGS (exit 1)\n",
				"secreport: consumer-v2-latest: FINDINGS (exit 1); latest release v2.0.0\n",
				"secreport: dependabot-alerts: FINDINGS (exit 1); 1 open alerts\n",
				"secreport: history-secrets: FINDINGS (exit 1); history: 3 findings, 2 accepted, " +
					"1 new\n",
				"secreport: Findings: 8 (1 critical, 0 high, 2 medium, 0 low, 5 unscored), from " +
					"master-floor, master-ceiling, tools, consumer-v2-latest, " +
					"dependabot-alerts, history-secrets; all 6 scans completed.\n",
				"::warning title=Security scan::master-floor: FINDINGS (exit 1); the job summary " +
					"lists them\n",
				"::warning title=Security scan::dependabot-alerts: FINDINGS (exit 1); 1 open " +
					"alerts; they are private, so the report gives their count only\n",
				"::warning title=Security scan::history-secrets: FINDINGS (exit 1); history: 3 " +
					"findings, 2 accepted, 1 new; they are private, so the report gives their " +
					"count only\n",
				"secreport: Security scan: PASS\n",
			},
			wantSummary: []string{
				"| consumer-v2-latest | FINDINGS (exit 1); latest release v2.0.0 |\n",
				"2 private findings are counted, and not listed.\n",
			},
			// vulnscan fails on the finding of the floor, and not on those of the ceiling; in the
			// consumer it fails without a finding.
			wantReports: []string{
				`govulncheck-master-floor.json: {"scanned":"all its dependencies",` +
					`"incomplete":[],"findings":[{"severity":"HIGH","ids":["GO-2026-0002"],` +
					`"url":"https://pkg.go.dev/vuln/GO-2026-0002","package":"golang.org/x/net",` +
					`"installed":["v0.23.0","v0.24.0"],"fix":"v0.36.0"}]}` + "\n",
				`govulncheck-master-ceiling.json: {"scanned":"all its dependencies",` +
					`"incomplete":[],"findings":[{"severity":"UNKNOWN","ids":["GO-2026-0003"],` +
					`"url":"","package":"stdlib","installed":["go1.26.5"],"level":"notice",` +
					`"fix":null},{"severity":"UNKNOWN","ids":["GO-2026-0001"],"url":"",` +
					`"package":"golang.org/x/net","installed":[],"level":"notice","advice":` +
					`"accepted until 2027-01-31: the SDK does not reach it"}]}` + "\n",
				`trivy-tools.json: {"scanned":"all its dependencies","incomplete":[],` +
					`"findings":[{"severity":"MEDIUM","ids":["CVE-1"],"url":"",` +
					`"package":"golang.org/x/text","installed":[],"fix":null},` +
					`{"severity":"UNKNOWN","ids":["CVE-3"],"url":"","package":` +
					`"golang.org/x/text","installed":[],"fix":null}]}` + "\n",
				`govulncheck-consumer-v2-latest.json: {"scanned":"latest release v2.0.0",` +
					`"incomplete":["govulncheck failed with no finding to fix"],"findings":[]}` +
					"\n",
				`trivy-consumer-v2-latest.json: {"scanned":"latest release v2.0.0",` +
					`"incomplete":[],"findings":[{"severity":"MEDIUM","ids":["CVE-2"],`,
			},
			wantOutputs: "history_exit=1\nhistory_findings=3\nhistory_new=1\nalerts_exit=1\n" +
				"alerts=1\n",
			wantLocations: []string{"new.txt: permit-api-key: key1.go:1, commit "},
			wantNot:       []string{"Clean"},
			// The open Dependabot alerts are private.
			private: []string{"GHSA-1111-2222-3333", "0.40.0"},
		},
		{
			// Values that secreport would reject are cut or dropped, so no finding is lost.
			name: "an alert and a key with values longer than the report accepts", keys: 1,
			keyDir: strings.Repeat("d/", 150),
			files: map[string]string{
				"alerts.json": `[{"security_advisory":{"ghsa_id":"GHSA-(x)","severity":` +
					`"critical"},"security_vulnerability":{"package":{"name":"` +
					strings.Repeat("p", 320) + `"},"vulnerable_version_range":"< 1.0\n",` +
					`"first_patched_version":{"identifier":"1.0"}}}]`,
			},
			wantExit: 0,
			wantStdout: []string{
				"secreport: dependabot-alerts: FINDINGS (exit 1); 1 open alerts\n",
				"secreport: history-secrets: FINDINGS (exit 1); history: 1 findings, 0 " +
					"accepted, 1 new",
			},
			wantLocations: []string{
				"new.txt: permit-api-key: " +
					(strings.Repeat("d/", 150) + "key1.go:1")[:197] + "..., commit ",
			},
			private: []string{"GHSA-(x)", strings.Repeat("p", 197)},
		},
		{
			name: "findings in the history on a pull request", keys: 3,
			vars: map[string]string{"GITHUB_EVENT_NAME": "pull_request"}, wantExit: 0,
			wantStdout: []string{
				" scanned 4 commits of every ref\n" + onPR,
				"secreport: Clean: all 5 scans completed, and none found anything.\n" +
					"secreport: Security scan: PASS\n",
			},
			wantSummary: []string{"\n" + onPR},
			wantOutputs: "history_exit=1\nhistory_findings=3\nhistory_new=3\nalerts_exit=0\n" +
				"alerts=0\n",
			wantLocations: []string{"new.txt: permit-api-key: key3.go:1, commit "},
			wantNot:       []string{"::warning", "::error", "secreport: history-secrets: "},
		},
		{
			// Any other run without the digests counts each finding as new, and reports it.
			name: "findings in the history without the accepted digests", keys: 3, wantExit: 0,
			wantStdout: []string{
				"::warning title=Security scan::history-secrets: FINDINGS (exit 1); history: 3 " +
					"findings, 0 accepted, 3 new; GITLEAKS_HISTORY_ACCEPT_SHA256 is not set, so " +
					"every finding is new; they are private, so the report gives their count " +
					"only\n",
			},
			wantSummary: []string{"3 private findings are counted, and not listed.\n"},
			wantNot:     []string{"Clean", "pull request"},
		},
		{
			name: "a history scan that did not complete on a pull request", fakeGitleaks: true,
			codes: "gitleaks=1", vars: map[string]string{"GITHUB_EVENT_NAME": "pull_request"},
			wantExit: 2,
			wantStdout: []string{
				"security-scan: history-secrets\nsecurity-scan: gitleaks exited 1\n",
				"secreport: history-secrets: DID NOT RUN (exit 2)\n",
			},
			wantNot: []string{"Clean"},
		},
		{
			name: "TruffleHog verified a secret of the history on a pull request", keys: 3,
			trufflehog: true, vars: map[string]string{"GITHUB_EVENT_NAME": "pull_request"},
			files: map[string]string{
				"trufflehog.json": verified + "\n", "trufflehog.log": truffleHogLog(raw, 5, 1),
			},
			wantExit: 1,
			wantStdout: []string{
				onPR,
				"secreport: verified-secrets: FAIL (exit 1); TruffleHog verified secrets: 1\n",
				"secreport: Security scan: FAIL\n",
			},
			wantNot: []string{"Clean", "::warning"},
		},
		{
			// The scan of a pull request has no token for the alerts.
			name:       "TruffleHog found nothing, no token for the alerts, and latest a commit",
			trufflehog: true, fakeGitleaks: true, latest: "v2.0.0-20261014120000-0123456789ab",
			vars: map[string]string{"DEPENDABOT_ALERTS_TOKEN": ""},
			wantStdout: []string{
				"security-scan: " + module + "@latest is \"v2.0.0-20261014120000-0123456789ab\", " +
					"not a release; it has no release yet\n",
				"security-scan: DEPENDABOT_ALERTS_TOKEN is not set, so the open Dependabot " +
					"alerts are not read\n",
				"secreport: Clean: all 6 scans completed, and none found anything.\n",
			},
			wantOutputs: "history_exit=0\nhistory_findings=0\nhistory_new=0\nverified_exit=0\n" +
				"verified=0\n",
			wantNot: []string{"dependabot-alerts:"},
		},
		{
			// The planted failure of TruffleHog: a verified secret fails the run. What
			// TruffleHog says about a secret is cut to fit the report, so a verified secret is
			// never lost.
			name:       "TruffleHog verified a secret, and one with long values",
			trufflehog: true, fakeGitleaks: true,
			files: map[string]string{
				"trufflehog.json": verified + "\n" + string(longVerified) + "\n",
				"trufflehog.log":  truffleHogLog(raw, 5, 2),
			},
			wantExit: 1,
			wantStdout: []string{
				"security-scan: verified-secrets\nsecurity-scan: TruffleHog verified secrets: 2\n",
				"secreport: verified-secrets: FAIL (exit 1); TruffleHog verified secrets: 2\n",
				"::error title=Security scan::verified-secrets: FAIL (exit 1)",
				"secreport: Security scan: FAIL\n",
			},
			wantOutputs: "history_exit=0\nhistory_findings=0\nhistory_new=0\nverified_exit=1\n" +
				"verified=2\nalerts_exit=0\nalerts=0\n",
			wantLocations: []string{
				"verified.txt: PermitIO: key1.go:1, commit abababababab\n",
				"verified.txt: PermitIO: " + (longFile + ":1")[:197] + "..., commit " +
					"abababababab\n",
			},
		},
		{
			// In the floor, vulnscan exits 2 and Trivy 1 with findings; in the ceiling, Trivy
			// exits 2; in tools, vulnscan exits 0 and writes no findings; in the consumer,
			// vulnscan exits 1 and writes no findings, and Trivy's are not JSON lines.
			name:  "scanners that do not complete",
			codes: "vulnscan-floor=2 trivy-floor=1 trivy-ceiling=2 vulnscan-consumer=1",
			vars:  map[string]string{"STUB_NO_FINDINGS": "vulnscan-tools vulnscan-consumer"},
			files: map[string]string{
				"trivy-floor.findings": highNet + "\n", "trivy-consumer.findings": "not JSON\n",
			},
			latest: "v2.0.0", fakeGitleaks: true, wantExit: 2,
			wantStdout: []string{
				"security-scan: tools\nvulnscan: tools\ntrivy: report tools\n" +
					"security-scan: vulnscan wrote no findings file\n",
				"vulnscan: consumer\ntrivy: report consumer\n" +
					"security-scan: vulnscan wrote no findings file\n",
				"secreport: master-ceiling: DID NOT RUN (exit 2)\n",
				"secreport: Did not complete: master-floor, master-ceiling, tools, " +
					"consumer-v2-latest. ",
			},
			wantSummary: []string{"\n- master-ceiling: DID NOT RUN \\(exit 2\\)"},
			wantReports: []string{
				"govulncheck-master-floor" + failed + "]}\n",
				`trivy-master-floor.json: {"scanned":"all its dependencies","incomplete":[],` +
					`"findings":[{"severity":"HIGH","ids":["GHSA-4444-5555-6666"],`,
				"govulncheck-master-ceiling" + clean, "trivy-master-ceiling" + failed + "]}\n",
				"govulncheck-tools" + failed + "]}\n", "trivy-tools" + clean,
				`govulncheck-consumer-v2-latest.json: {"scanned":"latest release v2.0.0",` +
					`"incomplete":["latest release v2.0.0: a scanner did not complete"],`,
				`trivy-consumer-v2-latest.json: {"scanned":"latest release v2.0.0",` +
					`"incomplete":["latest release v2.0.0: a scanner did not complete"],`,
			},
			wantNot: []string{"Clean", "clean"},
		},
		{
			name: "an accepted digest that matches no finding, and TruffleHog without its count",
			keys: 2, accepted: 2, extraDigest: true, trufflehog: true,
			files: map[string]string{"trufflehog.log": ""}, wantExit: 2,
			wantStdout: []string{
				"history: 2 findings, 2 accepted, 0 new\nsecurity-scan: 1 accepted digests in " +
					"GITLEAKS_HISTORY_ACCEPT_SHA256 match no finding: the scan may have missed " +
					"part of the history, or the list is out of date\n",
				noCount + "0 secrets it printed, so it may not have scanned the history\n",
				"secreport: Did not complete: history-secrets, verified-secrets. ",
			},
			wantOutputs: "history_exit=2\nhistory_findings=2\nhistory_new=0\nverified_exit=2\n" +
				"verified=\nalerts_exit=0\nalerts=0\n",
		},
		{
			name: "an accept list with a line that is not a digest, TruffleHog of another " +
				"version than the lock, and alerts and a release that cannot be read",
			vars: map[string]string{
				"GITLEAKS_HISTORY_ACCEPT_SHA256": strings.Repeat("A", 64),
				"STUB_TRUFFLEHOG_VERSION":        "0.0.1",
			},
			fakeGitleaks: true, trufflehog: true, codes: "gh=1", latest: "error", wantExit: 2,
			wantStdout: []string{
				"security-scan: GITLEAKS_HISTORY_ACCEPT_SHA256 holds a line that is not a " +
					"sha256 digest in lowercase hex\n",
				"security-scan: bin/trufflehog reports \"trufflehog 0.0.1\", want version ",
				"security-scan: gh api could not read the open Dependabot alerts of octo/repo\n",
				"go: dial tcp: lookup proxy.golang.org: no such host\nsecurity-scan: go list -m " +
					module + "@latest failed\n",
				"secreport: Did not complete: consumer-v2-latest, dependabot-alerts, " +
					"history-secrets, verified-secrets. ",
			},
			// The sources did not count their findings.
			wantOutputs: "history_exit=2\nhistory_findings=\nhistory_new=\nverified_exit=2\n" +
				"verified=\nalerts_exit=2\nalerts=\n",
			wantNot: []string{strings.Repeat("A", 64)},
		},
		{
			name: "an accept list that lists a digest twice, TruffleHog that scanned nothing, " +
				"and alerts that are not a list",
			fakeGitleaks: true, trufflehog: true,
			vars: map[string]string{
				"GITLEAKS_HISTORY_ACCEPT_SHA256": strings.Repeat("a", 64) + "\n " +
					strings.Repeat("a", 64) + "\n",
			},
			files: map[string]string{
				"trufflehog.log": truffleHogLog(raw, 0, 0), "alerts.json": `{}`,
			},
			wantExit: 2,
			wantStdout: []string{
				"security-scan: GITLEAKS_HISTORY_ACCEPT_SHA256 lists a digest twice\n",
				noCount + "0 secrets it printed",
				"security-scan: gh api returned something other than lists of alerts\n",
				"secreport: Did not complete: dependabot-alerts, history-secrets, " +
					"verified-secrets. ",
			},
		},
		{
			name: "a shallow clone", keys: 1, shallow: true, wantExit: 2,
			wantStdout: []string{
				"security-scan: history-secrets\nsecurity-scan: the repository is a shallow " +
					"clone, which lacks part of the history; clone the full history " +
					"(fetch-depth: 0)\n",
				"secreport: Did not complete: history-secrets. ",
			},
		},
		{
			// The log is printed without the colors gitleaks gives it.
			name: "gitleaks that logs an error and exits 0, and TruffleHog that counts other " +
				"verified secrets than it printed",
			fakeGitleaks: true, trufflehog: true,
			files: map[string]string{
				"gitleaks.log": "\x1b[90m4:07AM\x1b[0m \x1b[31mERR\x1b[0m [git] fatal: bad " +
					"object\n",
				"trufflehog.json": verified + "\n", "trufflehog.log": truffleHogLog(raw, 5, 2),
			},
			wantExit: 2,
			wantStdout: []string{
				"security-scan: history-secrets\n4:07AM ERR [git] fatal: bad object\n" +
					"security-scan: gitleaks logged an error, so it may not have scanned every " +
					"commit\n",
				noCount + "1 secrets it printed",
				"secreport: Did not complete: history-secrets, verified-secrets. ",
			},
			wantNot: []string{"\x1b"},
		},
		{
			name:         "gitleaks, TruffleHog and the preparation that fail",
			fakeGitleaks: true, trufflehog: true, codes: "gitleaks=1 trufflehog=183 prepare=2",
			wantExit: 2,
			wantStdout: []string{
				"security-scan: master-floor\nsecurity-scan: vuln.sh --prepare failed, so this " +
					"tree was not scanned\n",
				"security-scan: history-secrets\nsecurity-scan: gitleaks exited 1\n",
				"security-scan: trufflehog exited 183; its log may hold secrets, so run it on " +
					"your own clone to see why\n",
				"secreport: Did not complete: master-floor, master-ceiling, tools, " +
					"consumer-v2-latest, history-secrets, verified-secrets. ",
			},
			wantReports: []string{
				"govulncheck-master-floor" + failed + "]}\n",
				"trivy-master-floor" + failed + "]}\n",
			},
		},
		{
			name: "grep that fails to compare the accepted digests, and TruffleHog output that " +
				"is not JSON",
			extraDigest: true, failGrep: true, fakeGitleaks: true, trufflehog: true,
			files: map[string]string{"trufflehog.json": "found " + raw + "\n"}, wantExit: 2,
			wantStdout: []string{
				"security-scan: grep could not compare the accepted digests with the findings\n",
				"security-scan: TruffleHog's output is not JSON results\n",
				"secreport: Did not complete: history-secrets, verified-secrets. ",
			},
		},
		{
			name: "reports that cannot be written", fakeGitleaks: true, wantExit: 2,
			vars: map[string]string{"SECURITY_REPORTS": "/dev/null"},
			wantStdout: []string{
				"secreport: Security scan: PASS\nsecurity-scan: writing the reports of the trees " +
					"to /dev/null failed\n",
			},
		},
		{
			name: "step outputs that cannot be written", fakeGitleaks: true, wantExit: 2,
			vars: map[string]string{"GITHUB_OUTPUT": "/"},
			wantStdout: []string{
				"secreport: Security scan: PASS\nsecurity-scan: writing the step outputs failed\n",
			},
		},
		{
			name: "locations that cannot be written", fakeGitleaks: true, wantExit: 2,
			vars: map[string]string{"LOCATIONS_DIR": "/dev/null"},
			wantStdout: []string{
				"secreport: Security scan: PASS\nsecurity-scan: writing the locations of the " +
					"secrets failed\n",
			},
		},
		{
			name: "GITHUB_REPOSITORY that is not owner/name",
			vars: map[string]string{"GITHUB_REPOSITORY": "x"}, wantExit: 2,
			wantStdout: []string{
				"security-scan: GITHUB_REPOSITORY \"x\" is not owner/name; set it to the " +
					"repository whose alerts to read, as CI does\nsecurity-scan: DID NOT RUN\n",
			},
		},
		{
			name: "secreport that cannot be built", codes: "build:secreport=1", wantExit: 2,
			wantStdout: []string{"security-scan: building secreport failed\n"},
		},
		{
			name: "no arguments", args: []string{}, wantExit: 2,
			wantStdout: []string{
				"security-scan: usage: security-scan.sh --trufflehog run|skip | " +
					"--history-digests <file>\nsecurity-scan: DID NOT RUN\n",
			},
		},
		{
			name: "another --trufflehog", args: []string{"--trufflehog", "always"}, wantExit: 2,
			wantStdout: []string{"security-scan: usage: "},
		},
	}
	s := newScanSetup(t)
	s.secreport = filepath.Join(t.TempDir(), "secreport")
	runScript(t, ".", nil, "go", "build", "-o", s.secreport,
		"github.com/permitio/permit-golang/v2/tools/cmd/secreport").check(t, 0)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s.run(t, tt, raw)
		})
	}
}

// scanSetup is what every run of security-scan.sh shares: the stub, the directories that hold it
// as go and gh, and as grep, the real programs, and the versions tools/binaries.lock pins.
type scanSetup struct {
	stub, bin, grepBin, grep, secreport, gitleaks, lock string
	versions                                            map[string]string
}

func newScanSetup(t *testing.T) scanSetup {
	t.Helper()
	s := scanSetup{
		gitleaks: gitleaksBinary(t), stub: writeStub(t, "stub", scanStub), bin: t.TempDir(),
		grepBin: t.TempDir(), lock: readFile(t, repositoryFile("tools/binaries.lock")),
		versions: map[string]string{},
	}
	linkFile(t, s.bin, "go", s.stub)
	linkFile(t, s.bin, "gh", s.stub)
	linkFile(t, s.grepBin, "grep", s.stub)
	var err error
	if s.grep, err = exec.LookPath("grep"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"gitleaks", "trufflehog"} {
		m := regexp.MustCompile(`(?m)^\[` + name + `\]\n(?:[^\[\n].*\n)*?version = (\S+)$`).
			FindStringSubmatch(s.lock)
		if m == nil {
			t.Fatalf("tools/binaries.lock has no version for %s", name)
		}
		s.versions[name] = m[1]
	}
	return s
}

// newScanRepository makes a git repository laid out like this one, with security-scan.sh, the
// stub as the scripts it calls, and keys Permit API keys in commits of their own, in files in
// dir, the last of them on another branch, as the script scans every ref. It returns its root and
// the fingerprint of each key's finding.
func (s scanSetup) newScanRepository(t *testing.T, keys int, dir string) (string, []string) {
	t.Helper()
	root := t.TempDir()
	linkScripts(t, root, "security-scan.sh")
	for _, name := range []string{"vuln.sh", "trivy.sh", "fetch-tool.sh"} {
		linkFile(t, root, ".github/scripts/"+name, s.stub)
	}
	writeFiles(t, root, map[string]string{
		"tools/binaries.lock": s.lock, ".gitignore": "/bin/\n",
		"go.mod": "module github.com/permitio/permit-golang/v2\n\ngo 1.26.0\n",
		".github/vulnscan-accept.txt": "# The accepted vulnerabilities.\n\n" +
			"GO-2026-0001 golang.org/x/net the SDK does not reach it 2027-01-31\n",
	})
	if err := os.Mkdir(filepath.Join(root, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "init", "--quiet")
	commitFiles(t, root, nil, "First")
	var fingerprints []string
	for i := 1; i <= keys; i++ {
		if i == keys {
			runGit(t, root, "checkout", "--quiet", "-b", "side")
			defer runGit(t, root, "checkout", "--quiet", "-")
		}
		// Each key is built when the test runs, so that no key is in this file.
		file := fmt.Sprintf("%skey%d.go", dir, i)
		commit := commitFiles(t, root, map[string]string{
			file: "const k = \"permit_key_" + rand.Text() + rand.Text() + "\"\n",
		}, "Add "+file)
		fingerprints = append(fingerprints, commit+":"+file+":permit-api-key:1")
	}
	return root, fingerprints
}

func (s scanSetup) run(t *testing.T, tt scanCase, raw string) {
	t.Helper()
	root, fingerprints := s.newScanRepository(t, tt.keys, tt.keyDir)
	if tt.shallow {
		clone := t.TempDir()
		runGit(t, root, "clone", "--quiet", "--depth", "1", "file://"+root, clone)
		if err := os.Mkdir(filepath.Join(clone, "bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		root = clone
	}
	var accept []string
	for _, fp := range fingerprints[len(fingerprints)-tt.accepted:] {
		accept = append(accept, sha256Hex([]byte(fp)))
	}
	if tt.extraDigest {
		accept = append(accept, sha256Hex([]byte("not a finding")))
	}
	tmp, out, stubDir := t.TempDir(), t.TempDir(), t.TempDir()
	files := map[string]string{"alerts.json": "[]", "trufflehog.log": truffleHogLog(raw, 5, 0)}
	maps.Copy(files, tt.files)
	writeFiles(t, stubDir, files)
	// The user's git configuration changes the format of git log, which gitleaks and TruffleHog
	// read; the script keeps it from them.
	writeFiles(t, out, map[string]string{"gitconfig": "[format]\n\tpretty = oneline\n"})
	latest, gitleaks, path, args := "none", s.gitleaks, pathWith(s.bin), tt.args
	if tt.latest != "" {
		latest = tt.latest
	}
	if tt.fakeGitleaks {
		gitleaks = s.stub
	}
	if tt.failGrep {
		path = s.grepBin + string(os.PathListSeparator) + path
	}
	if args == nil {
		args = []string{"--trufflehog", map[bool]string{true: "run", false: "skip"}[tt.trufflehog]}
	}

	got := runLinked(t, root, append(gitEnv(root), environ(map[string]string{
		"PATH":                           path,
		"TMPDIR":                         tmp,
		"STUB":                           s.stub,
		"STUB_LOG":                       filepath.Join(out, "log"),
		"STUB_DIR":                       stubDir,
		"STUB_CODES":                     tt.codes,
		"STUB_LATEST":                    latest,
		"STUB_SECREPORT":                 s.secreport,
		"STUB_GITLEAKS":                  gitleaks,
		"STUB_GREP":                      s.grep,
		"STUB_GITLEAKS_VERSION":          s.versions["gitleaks"],
		"STUB_TRUFFLEHOG_VERSION":        s.versions["trufflehog"],
		"GITHUB_REPOSITORY":              "octo/repo",
		"GITHUB_SERVER_URL":              "https://github.com",
		"GITHUB_RUN_ID":                  "9",
		"GITHUB_STEP_SUMMARY":            filepath.Join(out, "summary"),
		"GITHUB_ACTIONS":                 "",
		"GITHUB_EVENT_NAME":              "schedule",
		"GH_TOKEN":                       "gh-token",
		"GITHUB_TOKEN":                   "github-token",
		"DEPENDABOT_ALERTS_TOKEN":        "alerts-token",
		"SECURITY_REPORTS":               filepath.Join(out, "reports"),
		"GITHUB_OUTPUT":                  filepath.Join(out, "outputs"),
		"LOCATIONS_DIR":                  filepath.Join(out, "locations"),
		"GITLEAKS_HISTORY_ACCEPT_SHA256": strings.Join(accept, "\n"),
		"GITLEAKS_CONFIG":                "/allow/everything.toml",
		"GOPROXY":                        "off",
		"GOFLAGS":                        "-mod=vendor",
		"GIT_CONFIG_GLOBAL":              filepath.Join(out, "gitconfig"),
	}, tt.vars)...), "security-scan.sh", args...)

	got.check(t, tt.wantExit)
	stopped, after := splitStopped(t, got.stdout)
	if strings.Contains(stopped, "secreport: ") {
		t.Errorf("secreport ran with workflow commands stopped:\n%s", got.stdout)
	}
	summary := readFile(t, filepath.Join(out, "summary"))
	outputs := readFile(t, filepath.Join(out, "outputs"))
	if tt.wantOutputs != "" && outputs != tt.wantOutputs {
		t.Errorf("GITHUB_OUTPUT got:\n%s\nwant:\n%s", outputs, tt.wantOutputs)
	}
	reports := readLines(t, filepath.Join(out, "reports"), func(content string) string {
		var compact bytes.Buffer
		if err := json.Compact(&compact, []byte(content)); err != nil {
			t.Errorf("a report is not JSON: %v\n%s", err, content)
		}
		return compact.String()
	})
	locations := readLines(t, filepath.Join(out, "locations"),
		func(content string) string { return content })
	for what, check := range map[string]struct {
		got  string
		want []string
	}{
		"stdout":          {got.stdout, tt.wantStdout},
		"stderr":          {got.stderr, nil},
		"the job summary": {summary, tt.wantSummary},
		"the reports":     {reports, tt.wantReports},
		"the outputs":     {outputs, nil},
		"the locations":   {locations, tt.wantLocations},
	} {
		for _, want := range check.want {
			if !strings.Contains(check.got, want) {
				t.Errorf("%s does not contain %q:\n%s", what, want, check.got)
			}
		}
		// The key that TruffleHog verified and the keys of the history all start with permit_key_.
		for _, not := range append([]string{"permit_key_"}, tt.wantNot...) {
			if strings.Contains(check.got, not) {
				t.Errorf("%s holds %q:\n%s", what, not, check.got)
			}
		}
	}
	public := got.stdout + summary + reports + outputs
	for _, private := range tt.private {
		if strings.Contains(public, private) {
			t.Errorf("%q is private, but stdout, the job summary, the reports or the outputs "+
				"hold it:\n%s", private, public)
		}
	}
	for _, fp := range fingerprints {
		commit, file, _ := strings.Cut(fp, ":")
		file, _, _ = strings.Cut(file, ":")
		if strings.Contains(public, commit[:12]) ||
			strings.Contains(after+summary+reports, file+":") {
			t.Errorf("stdout, the summary, the reports or the outputs name where a key is "+
				"(%s, %s)", commit[:12], file)
		}
	}
	checkScanLog(t, readFile(t, filepath.Join(out, "log")))
	if main := readFile(t, filepath.Join(stubDir, "main.go")); main != tt.wantMain &&
		tt.wantMain != "" {
		t.Errorf("the consumer's main.go is:\n%s\nwant:\n%s", main, tt.wantMain)
	}
	if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
		t.Errorf("security-scan.sh left %d entries in TMPDIR (%v), want none", len(entries), err)
	}
}

// readLines returns the lines of each file in dir, by name, each after the file's name, once
// format changed the file's content. A directory that does not exist has none.
func readLines(t *testing.T, dir string, format func(string) string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var lines strings.Builder
	for _, entry := range entries {
		content := format(readFile(t, filepath.Join(dir, entry.Name())))
		for line := range strings.Lines(content) {
			lines.WriteString(entry.Name() + ": " + strings.TrimSuffix(line, "\n") + "\n")
		}
	}
	return lines.String()
}

// checkScanLog checks that each secret reached only the program that needs it.
func checkScanLog(t *testing.T, log string) {
	t.Helper()
	const unset = "|GH_TOKEN=unset|GITHUB_TOKEN=unset|ALERTS=unset|ACCEPT=unset|GITLEAKS=unset"
	for line := range strings.Lines(log) {
		line = strings.TrimSuffix(line, "\n")
		name, _, _ := strings.Cut(line, "|")
		switch {
		case strings.HasPrefix(line, "GOPROXY="):
			if line != "GOPROXY=https://proxy.golang.org,direct GOFLAGS=-mod=mod "+
				"GOSUMDB=sum.golang.org" {
				t.Errorf("the consumer's go ran with %s", line)
			}
		case strings.HasPrefix(line, "GIT_CONFIG_GLOBAL="):
			if line != "GIT_CONFIG_GLOBAL=/dev/null" {
				t.Errorf("TruffleHog ran with %s", line)
			}
		case name == "gh":
			want := "|GH_TOKEN=alerts-token|GITHUB_TOKEN=unset|ALERTS=unset|ACCEPT=unset|" +
				"GITLEAKS=unset"
			if !strings.HasSuffix(line, want) ||
				!strings.Contains(line, "|api --paginate repos/octo/repo/dependabot/alerts?"+
					"state=open&per_page=100|") {
				t.Errorf("gh ran as %s", line)
			}
		case !strings.HasSuffix(line, unset):
			t.Errorf("%s ran with a secret: %s", name, line)
		}
	}
}

// TestSecurityScanHistoryDigests checks the mode that writes the digests of the history's findings,
// which prints where each finding is: it does not run in GitHub Actions, whose log is public, and
// writes no digest in the clone, where it could be committed.
func TestSecurityScanHistoryDigests(t *testing.T) {
	t.Parallel()
	s := newScanSetup(t)
	root, fingerprints := s.newScanRepository(t, 2, "")
	elsewhere := t.TempDir()
	// run runs the script of root in dir, as GitHub Actions does when actions is true.
	run := func(dir, file, actions string) scriptResult {
		return runScript(t, dir, append(gitEnv(root), environ(map[string]string{
			"PATH": pathWith(s.bin), "STUB": s.stub, "STUB_LOG": filepath.Join(elsewhere, "log"),
			"STUB_GITLEAKS": s.gitleaks, "GITHUB_ACTIONS": actions,
		})...), filepath.Join(root, ".github", "scripts", "security-scan.sh"), "--history-digests",
			file)
	}

	run(elsewhere, "public", "true").check(t, 2, "security-scan: --history-digests prints where "+
		"each finding is, and the log of GitHub Actions is public; run it on your own clone\n")
	const inside = " is inside the repository; write the digests to a file outside the clone\n" +
		"security-scan: DID NOT RUN\n"
	run(root, "digests", "").check(t, 2, inside)
	run(elsewhere, filepath.Join(root, ".git", "digests"), "").check(t, 2, inside)
	for _, file := range []string{
		filepath.Join(elsewhere, "public"), filepath.Join(root, "digests"),
		filepath.Join(root, ".git", "digests"),
	} {
		if _, err := os.Stat(file); err == nil {
			t.Errorf("security-scan.sh refused to run, and wrote %s", file)
		}
	}

	// A relative path is one of the directory that the script runs in.
	got := run(elsewhere, "digests", "")

	var digests, lines []string
	for _, fp := range fingerprints {
		commit, rest, _ := strings.Cut(fp, ":")
		file, _, _ := strings.Cut(rest, ":")
		digests = append(digests, sha256Hex([]byte(fp)))
		lines = append(lines, sha256Hex([]byte(fp))+" permit-api-key "+file+":1 commit "+
			commit[:12]+"\n")
	}
	got.check(t, 0, lines...)
	if strings.Contains(got.stdout+got.stderr, "permit_key_") {
		t.Errorf("printed a key of the history:\n%s\n%s", got.stdout, got.stderr)
	}
	written := strings.Fields(readFile(t, filepath.Join(elsewhere, "digests")))
	slices.Sort(written)
	slices.Sort(digests)
	if !slices.Equal(written, digests) {
		t.Errorf("security-scan.sh wrote the digests %q, want %q", written, digests)
	}
}

// TestSecurityScanGitleaksRules checks that the history scan gives gitleaks the rules of
// .gitleaks.toml.
func TestSecurityScanGitleaksRules(t *testing.T) {
	t.Parallel()
	got := heredocRules(t, "security-scan.sh")
	want := tomlLines(readFile(t, repositoryFile(".gitleaks.toml")))
	if !slices.Equal(got, want) {
		t.Errorf("security-scan.sh gives gitleaks:\n%s\nwant the lines of .gitleaks.toml:\n%s",
			strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Every Slack message in every case it is posted: each Slack script run over each of its
// cases, the way a workflow step runs it. slack-format.test.ts renders them in memory and
// checks each one. To look at them, run `node .github/scripts/slack-previews.ts`, which
// writes what each case posts to .github/scripts/slack-previews/<message>--<case>.json as
// {message, case, channel, when, payload}, and prints a Slack Block Kit Builder link for
// each message, to see it rendered. `payload` is null when the script posts nothing. Git
// ignores that folder, and cicheck fails when a file in it is committed.
//
// A new Slack script needs one entry in MESSAGES: its main(), the job that posts it, the
// channel it posts to, and its cases. A `worst-case` case gives it text that tries to ping,
// link and format, and values longer than it shows. A `fallback` case shows what the last
// step of the job, in bash, posts in place of its script's message; run-failed-step.ts runs
// that step from the workflow.

import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { main as benchMain, SECRET_NAME as BENCH_SECRET } from "./bench-slack.ts";
import { main as ciFailureMain, SECRET_NAME as CI_FAILURE_SECRET } from "./ci-failure-slack.ts";
import { main as mutationMain, SECRET_NAME as MUTATION_SECRET } from "./mutation-slack.ts";
import {
  main as releaseMain,
  RELEASE_JOBS,
  SECRET_NAME as RELEASE_SECRET,
} from "./release-slack.ts";
import { main as specDriftMain, SECRET_NAME as SPEC_DRIFT_SECRET } from "./spec-drift-slack.ts";
import { type PostingJob, runFailedStep } from "./run-failed-step.ts";
import { main as sweepMain, SECRET_NAME as SWEEP_SECRET } from "./scratch-env-sweep-slack.ts";
import {
  main as securityMain,
  SECRET_NAME as SECURITY_SECRET,
  type SecuritySummary,
} from "./security-slack.ts";
import { type Io, type SlackPayload, validatePayload } from "./slack.ts";
import { posted, recordingIo, RUNNER_ENV, WEBHOOK } from "./slack-testing.ts";
import { main as watchdogMain, SECRET_NAME as WATCHDOG_SECRET } from "./tag-watchdog-slack.ts";

const TESTDATA = join(import.meta.dirname, "testdata");
const PREVIEWS_DIR = join(import.meta.dirname, "slack-previews");
const BLOCK_KIT_BUILDER = "https://app.slack.com/block-kit-builder#";

/**
 * The channels the webhooks post to: R&D (PERMITIO_RND_SLACK_WEBHOOK_URL) and security
 * (PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL).
 */
export type Channel = "rnd" | "security";

type CaseEnv = Readonly<Record<string, string | undefined>>;

export interface PreviewCase {
  readonly case: string;
  /** One plain sentence: when the script posts this. */
  readonly when: string;
  /** The step's environment on top of the message's; undefined leaves a variable unset. */
  readonly env?: CaseEnv;
  /** Files the script reads: the variable that names each one, and what it holds. */
  readonly files?: Readonly<Record<string, string>>;
  /** What Slack answers the post; it takes it when this is not set. */
  readonly slackAnswer?: SlackAnswer;
  /** The last step of the message's job posts it, in bash, not the message's script. */
  readonly lastStep?: true;
}

export interface SlackAnswer {
  readonly status: number;
  readonly body: string;
}

export interface PreviewMessage {
  readonly message: string;
  readonly job: PostingJob;
  readonly channel: Channel;
  /** The secret that holds the channel's webhook. */
  readonly secretName: string;
  readonly main: (io: Io) => Promise<number>;
  /** The environment every case starts from, on top of the runner's. */
  readonly env: CaseEnv;
  readonly cases: readonly PreviewCase[];
}

export interface Preview {
  readonly message: string;
  readonly case: string;
  readonly channel: Channel;
  readonly when: string;
  /** What the script posts; null when it posts nothing. */
  readonly payload: SlackPayload | null;
  /** For a case where Slack refuses the post: Slack's answer, and what the step logs. */
  readonly slackAnswer?: SlackAnswer;
  readonly log?: readonly string[];
}

// ---------------------------------------------------------------------------
// Inputs

// Text a message must show as written: it must not ping, link, format or break a line.
const SPECIAL =
  "<!channel> @here & *bold* _it_ ~s~ `code` |pipe| <https://evil.example|click> " +
  "\u202Ertl\u200B\nnext line \u{1F680}";
const LONG_BRANCH = `${SPECIAL}/${"a-very-long-branch-name-".repeat(9)}`;
// A path no case writes: a report that the job did not leave.
const NO_FILE = join(TESTDATA, "no-such-report.txt");

/** A module's section of what mutationgate prints. */
function mutationModule(dir: string, verdict: string, notice: string): string {
  return (
    `### Mutation tests: \`${dir}\` (github.com/permitio/permit-golang/v2/${dir})\n\n` +
    `**${verdict}**: ${notice}\n\nScope: every Go file of the packages in \`${dir}\`.\n\n`
  );
}

function mutantsDetected(detected: number, ran: number, percent: string): string {
  return (
    `The tests detected ${detected} of the ${ran} mutants that ran: ${percent}%, ` + "threshold 0%."
  );
}

const MUTATION_ROOT = mutationModule(".", "PASS", mutantsDetected(412, 448, "91.96"));
const MUTATION_TOOLS = mutationModule("tools", "PASS", mutantsDetected(1873, 1990, "94.12"));
// What specsnap -check-live and the drift tests print.
const SPECS_LINES =
  "control-plane: PASS: the live spec matches the snapshot\n" +
  "pdp-cloud: PASS: the live spec matches the snapshot\n" +
  "pdp-container: PASS: Docker Hub's latest permitio/pdp-v2 is permitio/pdp-v2:0.9.16\n";
const SPECS_PASSED = `${SPECS_LINES}PASS: the 3 live specs and images match lock.json\n`;
const SPECS_DRIFT =
  "control-plane: FAIL: the live spec changed: its snapshot has sha256 0123abcd, the live " +
  "spec 4567ef01\npdp-cloud: PASS: the live spec matches the snapshot\n" +
  "FAIL: drift in control-plane\n";
const MODELS_PASSED = "ok  \tgithub.com/permitio/permit-golang/v2/tools/drift\t2.481s\n";
const MODELS_DRIFT =
  "--- FAIL: TestModelsMatchSpecs (0.04s)\n" +
  "    --- FAIL: TestModelsMatchSpecs/UserRead (0.00s)\n" +
  "        drift_test.go:131: DRIFT: model UserRead field email: the spec has no such property\n" +
  "FAIL\nFAIL\tgithub.com/permitio/permit-golang/v2/tools/drift\t2.517s\n";
// The Monday of a weekly run, from which the day to fix drift by is counted.
const SPEC_DRIFT_NOW = new Date("2026-12-14T06:41:00Z");

/** What benchreport prints: a row for each benchmark and unit, then its verdict. */
function benchOutput(verdict: string): string {
  return (
    "benchmark                            unit       previous  current  change\n" +
    "BenchmarkCheck-4                     ns/op      41250     41870    +1.5%\n" +
    "BenchmarkCheck-4                     allocs/op  92        92       +0.0%\n" +
    "BenchmarkBulkCheck/checks=100-4      ns/op      1184000   1201500  +1.5%\n" +
    "BenchmarkBulkCheck/checks=100-4      allocs/op  2861      2861     +0.0%\n" +
    `benchreport: ${verdict}\n`
  );
}

const MUTATION_PASSED =
  MUTATION_ROOT +
  MUTATION_TOOLS +
  mutationModule("tools/upgrade", "PASS", mutantsDetected(96, 101, "95.05")) +
  mutationModule("skills/permit-golang-v2-migration", "PASS", mutantsDetected(77, 80, "96.25")) +
  "mutationgate: PASS\n";

// The summaries security-scan.sh writes, which security-slack.test.ts reads too.
const SECURITY_TESTDATA = join(TESTDATA, "security-slack");
const CLEAN = await readFile(join(SECURITY_TESTDATA, "clean.json"), "utf8");
const FINDINGS = await readFile(join(SECURITY_TESTDATA, "findings.json"), "utf8");

/** The clean summary, with `change` made to it. */
function cleanWith(change: (summary: SecuritySummary) => SecuritySummary): string {
  return JSON.stringify(change(JSON.parse(CLEAN) as SecuritySummary));
}

// A finding that an entry accepts until 2027-01-05.
const ACCEPTED_FINDING = {
  id: "GO-2026-0003",
  package: "golang.org/x/crypto",
  version: "v0.40.0",
  fix: "accepted until 2027-01-05: fix due",
  severity: "",
  url: "https://pkg.go.dev/vuln/GO-2026-0003",
};

// Accept entries past their last day, that no tree reports, and that end within 30 days.
const ACCEPT_ENTRIES = cleanWith((summary) => ({
  ...summary,
  trees: summary.trees.map((tree, index) =>
    index === 0 ? { ...tree, govulncheck: { exit: 0, findings: [ACCEPTED_FINDING] } } : tree,
  ),
  accepted: [
    { id: "GO-2026-0001", module: "golang.org/x/net", reason: "not reached", last: "2026-12-15" },
    { id: "GO-2025-0002", module: "golang.org/x/text", reason: "not reached", last: "2027-03-31" },
    { id: "GO-2026-0003", module: "golang.org/x/crypto", reason: "fix due", last: "2027-01-05" },
  ],
}));

// A tree whose scan did not complete, and one where govulncheck failed with no finding.
const PARTS_FAILED = cleanWith((summary) => ({
  ...summary,
  trees: summary.trees.map((tree) => {
    if (tree.name === "master-ceiling") {
      return { ...tree, exit: 2, trivy: { exit: 2, findings: [] } };
    }
    if (tree.name === "tools") {
      return { ...tree, exit: 1, govulncheck: { exit: 1, findings: [] } };
    }
    return tree;
  }),
}));

const SPECIAL_FINDING = {
  id: SPECIAL,
  package: SPECIAL,
  version: SPECIAL,
  fix: SPECIAL,
  severity: "critical",
  url: "",
};

// Findings whose every field tries to ping, link or format, and more than a list shows.
const WORST_CASE = cleanWith((summary) => ({
  ...summary,
  trees: summary.trees.map((tree, index) => {
    if (index !== 0) {
      return tree;
    }
    const findings = Array.from({ length: 15 }, (_, n) => {
      const id = `GO-2026-${String(n).padStart(4, "0")}`;
      const url = `https://pkg.go.dev/vuln/${id}`;
      return { ...SPECIAL_FINDING, id, package: `example.com/m${n}/${SPECIAL}`, severity: "", url };
    });
    return {
      ...tree,
      exit: 1,
      govulncheck: { exit: 1, findings },
      trivy: { exit: 0, findings: [SPECIAL_FINDING] },
    };
  }),
  accepted: [{ id: SPECIAL, module: SPECIAL, reason: SPECIAL.repeat(20), last: "2027-01-31" }],
}));

// newer-releases.sh's reports: newer releases of two pins, and Node not checked; and for the
// limits, more pins than the field names, with special characters.
const NEWER_RELEASES = JSON.stringify({
  newer: [
    {
      pin: "the toolchain line of go.mod",
      current: "go1.27.2",
      version: "go1.27.3",
      released: "2026-12-09",
    },
    {
      pin: "gitleaks in tools/binaries.lock",
      current: "8.30.1",
      version: "8.31.0",
      released: "2026-12-02",
    },
  ],
  unchecked: ["node in .github/scripts/package.json"],
});
const NEWER_RELEASES_WORST = JSON.stringify({
  newer: Array.from({ length: 12 }, (_, index) => ({
    pin: `${SPECIAL} ${index}`.repeat(3),
    current: SPECIAL,
    version: SPECIAL.repeat(2),
    released: "2026-12-09",
  })),
  unchecked: Array.from({ length: 12 }, (_, index) => `${SPECIAL} ${index}`.repeat(3)),
});

// More locations of secrets than the message lists, each in a file whose name is special.
const LOCATIONS_WORST = Array.from({ length: 30 }, (_, index) => {
  const kind = index % 2 === 0 ? "verified secret PermitIO" : "new history finding permit-api-key";
  const name = `${index}/${SPECIAL.replaceAll("\n", " ")}`.repeat(5);
  return `${kind}: ${name}:12, commit 0123456789ab\n`;
}).join("");

// The step's environment for a scan in which every part ran and found nothing.
const SCAN_ENV: CaseEnv = {
  GITHUB_EVENT_NAME: "schedule",
  SLACK_NOTICE: "scan",
  SUMMARY_DOWNLOAD: "success",
  SCAN_RESULT: "success",
  HISTORY_EXIT: "0",
  HISTORY_FINDINGS: "0",
  HISTORY_NEW: "0",
  VERIFIED_EXIT: "0",
  VERIFIED: "0",
  LOCATIONS_POST: "skipped",
  DEPENDABOT_OPEN: "0",
  DEPENDABOT_OLDEST_DAYS: "",
  TAG_WATCHDOG_RESULT: "success",
  TAG_WATCHDOG_EXIT: "0",
  TAG_WATCHDOG_TAGS: "",
  NEWER_RELEASES: join(SECURITY_TESTDATA, "newer-releases.json"),
};

// The step's environment for a release whose every job passed.
const RELEASE_ENV: CaseEnv = {
  GITHUB_EVENT_NAME: "workflow_dispatch",
  TAG: "v2.1.0",
  VALIDATE_RESULT: "success",
  GATES_RESULT: "success",
  COVERAGE_RESULT: "success",
  DRAFT_RESULT: "success",
  PUBLISH_RESULT: "success",
  VERIFY_RESULT: "success",
  VERIFY_EXIT: "0",
  ATTEST_OUTCOME: "success",
};

/** A release whose job of `variable` ended `result`, so no job after it ran. */
function releaseStopped(variable: string, result: string): CaseEnv {
  const variables: readonly string[] = RELEASE_JOBS.map((job) => job.variable);
  const env: Record<string, string> = { [variable]: result, VERIFY_EXIT: "", ATTEST_OUTCOME: "" };
  for (const later of variables.slice(variables.indexOf(variable) + 1)) {
    env[later] = "skipped";
  }
  return env;
}

// ---------------------------------------------------------------------------
// The messages and their cases

export const MESSAGES: readonly PreviewMessage[] = [
  {
    message: "ci-failure",
    job: { file: "ci.yml", job: "notify-gate-failure" },
    channel: "rnd",
    secretName: CI_FAILURE_SECRET,
    main: ciFailureMain,
    env: { GITHUB_EVENT_NAME: "push", CI_RESULT: "failure" },
    cases: [
      {
        case: "failed",
        when: "A job that CI needs did not pass on a push to master.",
      },
      {
        case: "cancelled",
        when: "The run of a push to master was cancelled before CI finished.",
        env: { CI_RESULT: "cancelled" },
      },
      {
        case: "did-not-run",
        when: "CI did not run on a push to master.",
        env: { CI_RESULT: "skipped" },
      },
      {
        case: "passed",
        when:
          "CI passed, which the job's if: never runs the script for, so nothing is posted if " +
          "it does.",
        env: { CI_RESULT: "success" },
      },
      {
        case: "post-refused",
        when:
          "Slack refuses the CI alert, here because the webhook was removed, so the job fails " +
          "and the run shows red.",
        slackAnswer: { status: 404, body: "no_service" },
      },
      {
        case: "worst-case",
        when: "A test of the limits, not a real run: a long branch name with special characters.",
        env: { GITHUB_REF_NAME: LONG_BRANCH },
      },
      {
        case: "fallback",
        when:
          "The CI alert did not succeed, here because Node could not be set up, so the job's " +
          "last step posts this with bash, jq and curl.",
        lastStep: true,
      },
    ],
  },
  {
    message: "mutation",
    job: { file: "ci.yml", job: "mutation-weekly-notify" },
    channel: "rnd",
    secretName: MUTATION_SECRET,
    main: mutationMain,
    env: { GITHUB_EVENT_NAME: "schedule", MUTATION_RESULT: "success" },
    cases: [
      {
        case: "passed",
        when: "The weekly mutation tests ran in every module.",
        files: { MUTATION_REPORT: MUTATION_PASSED },
      },
      {
        case: "did-not-run",
        when: "mutationgate could not measure a module, so the mutation (weekly) job failed.",
        env: { MUTATION_RESULT: "failure" },
        files: {
          MUTATION_REPORT:
            MUTATION_ROOT +
            mutationModule("tools", "DID NOT RUN", "gremlins left 3 mutants unrun") +
            "mutationgate: DID NOT RUN\n",
        },
      },
      {
        case: "no-report",
        when: "The mutation (weekly) job failed before mutationgate ran, so it left no report.",
        env: { MUTATION_RESULT: "failure", MUTATION_REPORT: NO_FILE },
      },
      {
        case: "cancelled",
        when: "The run was cancelled after mutationgate passed.",
        env: { MUTATION_RESULT: "cancelled" },
        files: { MUTATION_REPORT: MUTATION_PASSED },
      },
      {
        case: "worst-case",
        when:
          "A test of the limits, not a real run: a long branch name and notices with special " +
          "characters.",
        env: { MUTATION_RESULT: "failure", GITHUB_REF_NAME: LONG_BRANCH },
        files: {
          MUTATION_REPORT:
            mutationModule(`a/${"long-directory/".repeat(8)}`, "DID NOT RUN", SPECIAL) +
            mutationModule("tools", "DID NOT RUN", `${SPECIAL.replaceAll("\n", " ")} `.repeat(20)) +
            "mutationgate: DID NOT RUN\n",
        },
      },
      {
        case: "fallback",
        when:
          "The weekly mutation post did not succeed, here because Node could not be set up, so " +
          "the job's last step posts this with bash, jq and curl.",
        env: { MUTATION_RESULT: "failure" },
        lastStep: true,
      },
    ],
  },
  {
    message: "spec-drift",
    job: { file: "ci.yml", job: "spec-drift-notify" },
    channel: "rnd",
    secretName: SPEC_DRIFT_SECRET,
    main: (io) => specDriftMain(io, SPEC_DRIFT_NOW),
    env: {
      GITHUB_EVENT_NAME: "schedule",
      SPEC_DRIFT_RESULT: "success",
      SPECS_OUTCOME: "success",
      MODELS_OUTCOME: "success",
    },
    cases: [
      {
        case: "passed",
        when: "The live specs match the snapshots, and the models match the live specs.",
        files: { SPECS_REPORT: SPECS_PASSED, MODELS_REPORT: MODELS_PASSED },
      },
      {
        case: "specs-drift",
        when: "A published spec no longer matches its snapshot in tools/specs.",
        env: { SPEC_DRIFT_RESULT: "failure", SPECS_OUTCOME: "failure" },
        files: { SPECS_REPORT: SPECS_DRIFT, MODELS_REPORT: MODELS_PASSED },
      },
      {
        case: "models-drift",
        when: "The specs match their snapshots, but a model no longer matches the live specs.",
        env: { SPEC_DRIFT_RESULT: "failure", MODELS_OUTCOME: "failure" },
        files: { SPECS_REPORT: SPECS_PASSED, MODELS_REPORT: MODELS_DRIFT },
      },
      {
        case: "both-drift",
        when: "A published spec changed, and a model no longer matches it.",
        env: { SPEC_DRIFT_RESULT: "failure", SPECS_OUTCOME: "failure", MODELS_OUTCOME: "failure" },
        files: { SPECS_REPORT: SPECS_DRIFT, MODELS_REPORT: MODELS_DRIFT },
      },
      {
        case: "specs-did-not-run",
        when: "specsnap could not fetch the cloud PDP's spec, so the specs have no result.",
        env: { SPEC_DRIFT_RESULT: "failure", SPECS_OUTCOME: "failure" },
        files: {
          SPECS_REPORT:
            "pdp-cloud: DID NOT RUN: fetching https://pdp-api.example/openapi.json: 503\n" +
            "DID NOT RUN: did not complete for pdp-cloud\n",
          MODELS_REPORT: MODELS_PASSED,
        },
      },
      {
        case: "models-did-not-run",
        when: "A drift test could not run, here for a schema keyword that tools/drift lacks.",
        env: { SPEC_DRIFT_RESULT: "failure", MODELS_OUTCOME: "failure" },
        files: {
          SPECS_REPORT: SPECS_PASSED,
          MODELS_REPORT:
            "--- FAIL: TestModelsMatchSpecs (0.01s)\n" +
            "    drift_test.go:118: DID NOT RUN: UserRead: the keyword patternProperties\nFAIL\n",
        },
      },
      {
        case: "models-drift-and-did-not-run",
        when: "A model no longer matches the live specs, and a drift test could not run another.",
        env: { SPEC_DRIFT_RESULT: "failure", MODELS_OUTCOME: "failure" },
        files: {
          SPECS_REPORT: SPECS_PASSED,
          MODELS_REPORT:
            "--- FAIL: TestModelsMatchSpecs (0.01s)\n" +
            "    drift_test.go:118: DRIFT: model UserRead field email: the spec has no such " +
            "property\n" +
            "    drift_test.go:118: DID NOT RUN: TenantRead: the keyword patternProperties\nFAIL\n",
        },
      },
      {
        case: "cancelled",
        when: "The run was cancelled before the checks ran, so the job left no report.",
        env: {
          SPEC_DRIFT_RESULT: "cancelled",
          SPECS_OUTCOME: "",
          MODELS_OUTCOME: "",
          SPECS_REPORT: NO_FILE,
          MODELS_REPORT: NO_FILE,
        },
      },
      {
        case: "worst-case",
        when:
          "A test of the limits, not a real run: a long branch name, and checks that print " +
          "special characters at length.",
        env: {
          SPEC_DRIFT_RESULT: "failure",
          SPECS_OUTCOME: "failure",
          MODELS_OUTCOME: "failure",
          GITHUB_REF_NAME: LONG_BRANCH,
        },
        files: {
          SPECS_REPORT: `FAIL: ${`${SPECIAL.replaceAll("\n", " ")} `.repeat(20)}\n`,
          MODELS_REPORT:
            "--- FAIL: TestX (0.00s)\n    x_test.go:1: DRIFT: a finding\n" +
            `    x_test.go:1: DID NOT RUN: ${SPECIAL.replaceAll("\n", " ")}\n`,
        },
      },
      {
        case: "fallback",
        when:
          "The spec drift post did not succeed, here because Node could not be set up, so the " +
          "job's last step posts this with bash, jq and curl.",
        env: { SPEC_DRIFT_RESULT: "failure" },
        lastStep: true,
      },
    ],
  },
  {
    message: "bench",
    job: { file: "ci.yml", job: "bench-notify" },
    channel: "rnd",
    secretName: BENCH_SECRET,
    main: benchMain,
    env: { GITHUB_EVENT_NAME: "push", BENCH_RESULT: "success", REPORT_OUTCOME: "success" },
    cases: [
      {
        case: "passed",
        when: "No benchmark regressed, so nothing is posted.",
        files: {
          BENCH_REPORT: benchOutput(
            "PASS: no median more than 20% higher in ns/op or allocs/op in the 4 benchmarks " +
              "compared",
          ),
        },
      },
      {
        case: "no-previous-result",
        when:
          "There is no previous result to compare with, such as on a new Go version, so " +
          "nothing is posted.",
        files: {
          BENCH_REPORT: benchOutput(
            "NO PREVIOUS RESULT: the previous result has none of the current benchmarks; there " +
              "is nothing to compare the 4 benchmarks with",
          ),
        },
      },
      {
        case: "passed-then-failed",
        when: "No benchmark regressed, but the upload of the result failed after it.",
        env: { BENCH_RESULT: "failure" },
        files: {
          BENCH_REPORT: benchOutput(
            "PASS: no median more than 20% higher in ns/op or allocs/op in the 4 benchmarks " +
              "compared",
          ),
        },
      },
      {
        case: "regression",
        when: "Two medians are more than 20% above the previous result on master.",
        files: {
          BENCH_REPORT: benchOutput(
            "REGRESSION: BenchmarkCheck-4 ns/op +27.4% (41250 -> 52553); " +
              "BenchmarkBulkCheck/checks=100-4 allocs/op +23.1% (2861 -> 3522)",
          ),
        },
      },
      {
        case: "did-not-run",
        when: "benchreport could not read the benchmarks' output, so the bench job failed.",
        env: { BENCH_RESULT: "failure", REPORT_OUTCOME: "failure" },
        files: {
          BENCH_REPORT: benchOutput(
            "DID NOT RUN: bench.txt:9: BenchmarkCheck-4 reports no " + "allocs/op",
          ),
        },
      },
      {
        case: "no-report",
        when: "The benchmarks failed, so benchreport did not run and the job left no report.",
        env: { BENCH_RESULT: "failure", REPORT_OUTCOME: "skipped", BENCH_REPORT: NO_FILE },
      },
      {
        case: "cancelled",
        when: "The run was cancelled before benchreport ran, so the job left no report.",
        env: { BENCH_RESULT: "cancelled", REPORT_OUTCOME: "", BENCH_REPORT: NO_FILE },
      },
      {
        case: "worst-case",
        when:
          "A test of the limits, not a real run: a long branch name, and many regressions, " +
          "some with special characters at length.",
        env: { GITHUB_REF_NAME: LONG_BRANCH },
        files: {
          BENCH_REPORT: benchOutput(
            `REGRESSION: ${Array.from({ length: 30 }, (_, index) =>
              index % 2 === 0
                ? `BenchmarkCase${index}/${"sub-benchmark-".repeat(6)}-4 ns/op +25.0% (40 -> 50)`
                : `${SPECIAL.replaceAll("\n", " ")} `.repeat(4),
            ).join("; ")}`,
          ),
        },
      },
      {
        case: "fallback",
        when:
          "The benchmark alert did not succeed, here because Node could not be set up, so the " +
          "job's last step posts this with bash, jq and curl.",
        env: { BENCH_RESULT: "failure" },
        lastStep: true,
      },
    ],
  },
  {
    message: "security",
    job: { file: "ci.yml", job: "security-notify" },
    channel: "security",
    secretName: SECURITY_SECRET,
    main: securityMain,
    env: SCAN_ENV,
    cases: [
      {
        case: "nothing",
        when: "Every part of the scan ran and found nothing.",
        files: { SECURITY_SUMMARY: CLEAN },
      },
      {
        case: "notice",
        when:
          "The scan found nothing to fix: a new finding in the history, open Dependabot " +
          "alerts and an overdue Dependabot pull request.",
        files: { SECURITY_SUMMARY: CLEAN },
        env: {
          HISTORY_FINDINGS: "3",
          HISTORY_NEW: "1",
          ALERTS_EXIT: "1",
          ALERTS: "2",
          DEPENDABOT_OPEN: "4",
          DEPENDABOT_OLDEST_DAYS: "9",
        },
      },
      {
        case: "alert",
        when:
          "The scan found a govulncheck finding to fix, a HIGH Trivy finding, a verified secret " +
          "and a tag that the release rules did not publish.",
        files: { SECURITY_SUMMARY: FINDINGS },
        env: {
          SCAN_RESULT: "failure",
          VERIFIED_EXIT: "1",
          VERIFIED: "1",
          LOCATIONS_POST: "success",
          TAG_WATCHDOG_RESULT: "failure",
          TAG_WATCHDOG_EXIT: "1",
          TAG_WATCHDOG_TAGS: "v2.1.0",
        },
      },
      {
        case: "accept-entries",
        when: "An accept entry is past its last day, one is stale, and one ends within 30 days.",
        files: { SECURITY_SUMMARY: ACCEPT_ENTRIES },
      },
      {
        case: "newer-releases",
        when:
          "Two pins have a newer release that is at least 7 days old, and nodejs.org could not " +
          "be read, so the pin of Node was not checked.",
        files: { SECURITY_SUMMARY: CLEAN, NEWER_RELEASES },
      },
      {
        case: "parts-failed",
        when:
          "Parts did not complete: a tree's scan, the history scan, TruffleHog, the " +
          "Dependabot queue, the post of where the secrets are, the tag watchdog, which was " +
          "cancelled, and the check for newer releases.",
        files: { SECURITY_SUMMARY: PARTS_FAILED },
        env: {
          NEWER_RELEASES: NO_FILE,
          SCAN_RESULT: "failure",
          HISTORY_EXIT: "2",
          HISTORY_FINDINGS: "",
          HISTORY_NEW: "",
          VERIFIED_EXIT: "2",
          VERIFIED: "",
          LOCATIONS_POST: "failure",
          DEPENDABOT_OPEN: "",
          TAG_WATCHDOG_RESULT: "cancelled",
          TAG_WATCHDOG_EXIT: "",
        },
      },
      {
        case: "run-failed",
        when: "The run was cancelled before any scan produced a result.",
        env: {
          SECURITY_SUMMARY: NO_FILE,
          SUMMARY_DOWNLOAD: "failure",
          SCAN_RESULT: "cancelled",
          HISTORY_EXIT: "",
          HISTORY_FINDINGS: "",
          HISTORY_NEW: "",
          VERIFIED_EXIT: "",
          VERIFIED: "",
          LOCATIONS_POST: "",
          DEPENDABOT_OPEN: "",
          TAG_WATCHDOG_RESULT: "cancelled",
          TAG_WATCHDOG_EXIT: "",
        },
      },
      {
        case: "post-refused",
        when:
          "Slack refuses the security alert, here because the webhook was removed, so the job " +
          "fails and its last step posts that the run failed.",
        files: { SECURITY_SUMMARY: FINDINGS },
        slackAnswer: { status: 404, body: "no_service" },
      },
      {
        case: "worst-case",
        when:
          "A test of the limits, not a real run: special characters in every field of a " +
          "finding, an entry, a tag and a newer release, more findings and newer releases than " +
          "a list shows, and a long branch.",
        files: { SECURITY_SUMMARY: WORST_CASE, NEWER_RELEASES: NEWER_RELEASES_WORST },
        env: {
          GITHUB_REF_NAME: LONG_BRANCH,
          TAG_WATCHDOG_RESULT: "failure",
          TAG_WATCHDOG_EXIT: "1",
          TAG_WATCHDOG_TAGS: SPECIAL,
        },
      },
      {
        case: "fallback",
        when:
          "The security message did not succeed, here because Node could not be set up, so " +
          "the job's last step posts this with bash, jq and curl.",
        lastStep: true,
      },
    ],
  },
  {
    message: "security-where-secrets",
    job: { file: "ci.yml", job: "security-scan" },
    channel: "security",
    secretName: SECURITY_SECRET,
    main: securityMain,
    env: { GITHUB_EVENT_NAME: "workflow_dispatch", SLACK_NOTICE: "where-secrets" },
    cases: [
      {
        case: "found",
        when:
          "The security-scan job failed with a verified secret and a new finding in the " +
          "history, and posts where they are from inside the job.",
        files: {
          LOCATIONS_FILE:
            "verified secret PermitIO: internal/key1.go:12, commit 0123456789ab\n" +
            "new history finding permit-api-key: docs/example.md:3, commit abcdef012345\n",
        },
      },
      {
        case: "none",
        when: "The security-scan job failed with no secret to locate, so nothing is posted.",
        files: { LOCATIONS_FILE: "" },
      },
      {
        case: "worst-case",
        when:
          "A test of the limits, not a real run: more secrets than the message lists, in files " +
          "with long names and special characters, on a long branch.",
        env: { GITHUB_REF_NAME: LONG_BRANCH },
        files: { LOCATIONS_FILE: LOCATIONS_WORST },
      },
    ],
  },
  {
    message: "security-gitleaks-history",
    job: { file: "gitleaks-history.yml", job: "notify" },
    channel: "security",
    secretName: SECURITY_SECRET,
    main: securityMain,
    env: { GITHUB_EVENT_NAME: "schedule", SLACK_NOTICE: "gitleaks-history" },
    cases: [
      {
        case: "failed",
        when:
          "The scheduled scan of the history failed, here because the report held a snippet " +
          "that is not redacted, so it was not uploaded.",
        env: { HISTORY_RESULT: "failure" },
      },
      {
        case: "cancelled",
        when: "The scheduled scan of the history was cancelled.",
        env: { HISTORY_RESULT: "cancelled" },
      },
      {
        case: "passed",
        when:
          "The scan of the history passed, which the job's if: never runs the script for, so " +
          "nothing is posted if it does.",
        env: { HISTORY_RESULT: "success" },
      },
      {
        case: "worst-case",
        when: "A test of the limits, not a real run: a long branch name with special characters.",
        env: { HISTORY_RESULT: "failure", GITHUB_REF_NAME: LONG_BRANCH },
      },
      {
        case: "fallback",
        when:
          "The history scan alert did not succeed, here because Node could not be set up, so " +
          "the job's last step posts this with bash, jq and curl.",
        env: { HISTORY_RESULT: "failure" },
        lastStep: true,
      },
    ],
  },
  {
    message: "release",
    job: { file: "release.yml", job: "notify" },
    channel: "rnd",
    secretName: RELEASE_SECRET,
    main: releaseMain,
    env: RELEASE_ENV,
    cases: [
      {
        case: "released",
        when: "Every job passed, so the version is the Latest release.",
      },
      {
        case: "release-candidate",
        when: "Every job passed for a release candidate, a pre-release.",
        env: { TAG: "v2.1.0-rc.1" },
      },
      {
        case: "gates-advisory-failed",
        when:
          "An advisory job failed the called CI, and coverage let the release go on, so the " +
          "release is announced.",
        env: { GATES_RESULT: "failure" },
      },
      {
        case: "validate-failed",
        when: "validate refused the release, here because CI of the commit did not pass.",
        env: releaseStopped("VALIDATE_RESULT", "failure"),
      },
      {
        case: "coverage-failed",
        when: "The e2e job of gates failed, so coverage stopped the release.",
        env: { ...releaseStopped("COVERAGE_RESULT", "failure"), GATES_RESULT: "failure" },
      },
      {
        case: "draft-failed",
        when: "draft could not create the draft release, here because an attestation failed.",
        env: releaseStopped("DRAFT_RESULT", "failure"),
      },
      {
        case: "publish-failed",
        when: "publish could not publish the draft, here because the release App's key is unset.",
        env: releaseStopped("PUBLISH_RESULT", "failure"),
      },
      {
        case: "did-not-verify",
        when:
          "The published version did not verify, release-verify.sh's exit 1, so it must be " +
          "retracted.",
        env: { VERIFY_RESULT: "failure", VERIFY_EXIT: "1", ATTEST_OUTCOME: "skipped" },
      },
      {
        case: "verify-did-not-run",
        when:
          "The check of the published version did not run, exit 2, here because " +
          "sum.golang.org did not answer.",
        env: { VERIFY_RESULT: "failure", VERIFY_EXIT: "2", ATTEST_OUTCOME: "skipped" },
      },
      {
        case: "attestations-failed",
        when: "The published version verifies, but the attestations of its zip did not verify.",
        env: { VERIFY_RESULT: "failure", ATTEST_OUTCOME: "failure" },
      },
      {
        case: "cancelled",
        when: "The run was cancelled while gates ran, so no job after it ran.",
        env: releaseStopped("GATES_RESULT", "cancelled"),
      },
      {
        case: "post-refused",
        when:
          "Slack refuses the release announcement, here because the webhook was removed, so " +
          "the job fails and its last step posts that the run failed.",
        slackAnswer: { status: 404, body: "no_service" },
      },
      {
        case: "worst-case",
        when:
          "A test of the limits, not a real run: a tag that validate refused, with special " +
          "characters, and a long branch name.",
        env: {
          ...releaseStopped("VALIDATE_RESULT", "failure"),
          TAG: SPECIAL,
          GITHUB_REF_NAME: LONG_BRANCH,
        },
      },
      {
        case: "fallback",
        when:
          "The release post did not succeed, here because Node could not be set up, so the " +
          "job's last step posts this with bash, jq and curl.",
        lastStep: true,
      },
    ],
  },
  {
    message: "tag-watchdog",
    job: { file: "tag-watchdog.yml", job: "notify" },
    channel: "security",
    secretName: WATCHDOG_SECRET,
    main: watchdogMain,
    env: {
      GITHUB_EVENT_NAME: "push",
      GITHUB_REF_NAME: "v2.1.0",
      WATCHDOG_RESULT: "failure",
      CHECK_EXIT: "1",
      TAGS: "v2.1.0",
    },
    cases: [
      {
        case: "found",
        when:
          "A push of a tag started the watchdog, which found a tag that the release rules did " +
          "not publish.",
      },
      {
        case: "not-checked",
        when:
          "The watchdog could not read or check the tags, the releases, the runs or the " +
          "attestations.",
        env: { CHECK_EXIT: "2", TAGS: "" },
      },
      {
        case: "cancelled",
        when: "The watchdog job was cancelled before releasecheck ended.",
        env: { WATCHDOG_RESULT: "cancelled", CHECK_EXIT: "", TAGS: "" },
      },
      {
        case: "passed",
        when:
          "The watchdog passed, which the job's if: never runs the script for, so nothing is " +
          "posted if it does.",
        env: { WATCHDOG_RESULT: "success", CHECK_EXIT: "0", TAGS: "" },
      },
      {
        case: "worst-case",
        when:
          "A test of the limits, not a real run: a tag with special characters, more tags than " +
          "the message names, and a long pushed tag.",
        env: {
          GITHUB_REF_NAME: LONG_BRANCH,
          // The tags output is separated by spaces, so no tag holds one.
          TAGS: [
            SPECIAL.replaceAll(/\s+/g, ""),
            ...Array.from({ length: 12 }, (_, n) => `v0.0.${n}`),
          ].join(" "),
        },
      },
      {
        case: "fallback",
        when:
          "The tag watchdog alert did not succeed, here because Node could not be set up, so " +
          "the job's last step posts this with bash, jq and curl.",
        lastStep: true,
      },
    ],
  },
  {
    message: "scratch-env-sweep",
    job: { file: "scratch-env-sweep.yml", job: "notify" },
    channel: "rnd",
    secretName: SWEEP_SECRET,
    main: sweepMain,
    env: {
      GITHUB_EVENT_NAME: "schedule",
      SWEEP_RESULT: "success",
      SWEEP_EXIT: "0",
      FOUND: "3",
      DELETED: "0",
      FAILED: "0",
      MODE: "list",
    },
    cases: [
      {
        case: "found",
        when:
          "The daily sweep found leftover scratch environments and only listed them, as " +
          "deletes are not turned on.",
      },
      {
        case: "deleted",
        when: "The daily sweep, with deletes turned on, deleted every leftover it found.",
        env: { DELETED: "3", MODE: "delete" },
      },
      {
        case: "could-not-delete",
        when:
          "The daily sweep deleted some leftovers, but one may still exist, here because the " +
          "API kept answering 503, so scratchenvs exited 1.",
        env: {
          SWEEP_RESULT: "failure",
          SWEEP_EXIT: "1",
          DELETED: "2",
          FAILED: "1",
          MODE: "delete",
        },
      },
      {
        case: "did-not-run",
        when:
          "scratchenvs did not run, exit 2, here because the CI project's environments could " +
          "not be listed.",
        env: { SWEEP_RESULT: "failure", SWEEP_EXIT: "2", FOUND: "", DELETED: "", FAILED: "" },
      },
      {
        case: "cancelled",
        when: "The sweep job was cancelled before scratchenvs wrote its result.",
        env: {
          SWEEP_RESULT: "cancelled",
          SWEEP_EXIT: "",
          FOUND: "",
          DELETED: "",
          FAILED: "",
          MODE: "",
        },
      },
      {
        case: "none-manual",
        when: "A manual run found no leftover, which it posts so the Slack path can be tried.",
        env: { GITHUB_EVENT_NAME: "workflow_dispatch", FOUND: "0" },
      },
      {
        case: "none-scheduled",
        when:
          "The daily sweep found no leftover, which the job's if: never runs the script for, " +
          "so nothing is posted if it does.",
        env: { FOUND: "0" },
      },
      {
        case: "worst-case",
        when:
          "A test of the limits, not a real run: a manual run on a long branch with special " +
          "characters, with large counts, where most leftovers may still exist.",
        env: {
          GITHUB_EVENT_NAME: "workflow_dispatch",
          GITHUB_REF_NAME: LONG_BRANCH,
          SWEEP_RESULT: "failure",
          SWEEP_EXIT: "1",
          FOUND: "9999",
          DELETED: "1",
          FAILED: "9998",
          MODE: "delete",
        },
      },
      {
        case: "fallback",
        when:
          "The sweep post did not succeed, here because Node could not be set up, so the job's " +
          "last step posts this with bash, jq and curl.",
        env: { SWEEP_RESULT: "failure" },
        lastStep: true,
      },
    ],
  },
];

// ---------------------------------------------------------------------------
// Running the cases

function defined(env: CaseEnv): Record<string, string> {
  const result: Record<string, string> = {};
  for (const [name, value] of Object.entries(env)) {
    if (value !== undefined) {
      result[name] = value;
    }
  }
  return result;
}

/**
 * What the message's script posts for the case: run as a step, with its webhook set. The
 * step must pass, or fail when the case has Slack refuse the post.
 */
async function runCase(message: PreviewMessage, entry: PreviewCase): Promise<Preview> {
  const dir = await mkdtemp(join(tmpdir(), "slack-previews-"));
  try {
    const files: Record<string, string> = {};
    for (const [name, content] of Object.entries(entry.files ?? {})) {
      const path = join(dir, name);
      await writeFile(path, content);
      files[name] = path;
    }
    const env = defined({
      ...RUNNER_ENV,
      [message.secretName]: WEBHOOK,
      ...message.env,
      ...entry.env,
      ...files,
    });
    const answer = entry.slackAnswer;
    const { io, recorded } = recordingIo(
      env,
      answer === undefined ? undefined : [new Response(answer.body, { status: answer.status })],
    );
    const main = entry.lastStep === true ? runFailedStep(message.job) : message.main;
    const status = await main(io);
    const expected = answer === undefined || (answer.status >= 200 && answer.status < 300) ? 0 : 1;
    // A post Slack answers with a 5xx is tried again, with the same payload.
    const payloads = new Set(posted(recorded).map((payload) => JSON.stringify(payload)));
    if (status !== expected || payloads.size > 1) {
      throw new Error(
        `${message.message}--${entry.case}: exit ${status}, not ${expected}, and ` +
          `${payloads.size} different posts. ${recorded.lines.join(" | ")}`,
      );
    }
    const [payload] = posted(recorded);
    return {
      message: message.message,
      case: entry.case,
      channel: message.channel,
      when: entry.when,
      payload: payload === undefined ? null : validatePayload(payload),
      ...(answer === undefined ? {} : { slackAnswer: answer, log: recorded.lines }),
    };
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
}

/** Every case of every message, in the order MESSAGES lists them. */
export async function buildPreviews(): Promise<Preview[]> {
  const previews: Preview[] = [];
  for (const message of MESSAGES) {
    for (const entry of message.cases) {
      previews.push(await runCase(message, entry));
    }
  }
  return previews;
}

/** The name of the preview, and of its file without `.json`. */
export function previewName(preview: Preview): string {
  return `${preview.message}--${preview.case}`;
}

/** The Block Kit Builder page that renders the payload's blocks. */
export function blockKitBuilderUrl(payload: SlackPayload): string {
  return `${BLOCK_KIT_BUILDER}${encodeURIComponent(JSON.stringify({ blocks: payload.blocks }))}`;
}

async function writePreviews(): Promise<void> {
  const previews = await buildPreviews();
  await rm(PREVIEWS_DIR, { recursive: true, force: true });
  await mkdir(PREVIEWS_DIR);
  for (const preview of previews) {
    const name = previewName(preview);
    const json = `${JSON.stringify(preview, null, 2)}\n`;
    await writeFile(join(PREVIEWS_DIR, `${name}.json`), json);
    const shown =
      preview.payload === null ? "nothing is posted" : blockKitBuilderUrl(preview.payload);
    console.log(`${name}: ${shown}`);
  }
  console.log(`Wrote ${previews.length} previews to ${PREVIEWS_DIR}.`);
}

if (import.meta.main) {
  await writePreviews();
}

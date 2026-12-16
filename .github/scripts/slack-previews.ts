// Shows how every Slack message looks: `node .github/scripts/slack-previews.ts` runs each
// Slack script over each of its cases, the way a workflow step runs it, and writes what
// it posts to testdata/slack-previews/<message>--<case>.json as
// {message, case, channel, when, payload}. `payload` is null when the script posts
// nothing. It deletes the files of cases that no longer exist, and prints a Slack Block
// Kit Builder link for each message, to see it rendered.
//
// slack-format.test.ts checks that each file is what this script writes today, so a
// change to a message shows as a diff of these files. A new Slack script needs one entry
// in MESSAGES: its main(), the channel it posts to, and its cases. A `fallback` case
// shows what the last step of the job that posts, in bash, posts in place of its script's
// message; run-failed-step.ts runs that step from the workflow.

import { mkdtemp, readdir, rm, unlink, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { main as benchMain, SECRET_NAME as BENCH_SECRET } from "./bench-slack.ts";
import { main as ciFailureMain, SECRET_NAME as CI_FAILURE_SECRET } from "./ci-failure-slack.ts";
import { main as mutationMain, SECRET_NAME as MUTATION_SECRET } from "./mutation-slack.ts";
import { main as specDriftMain, SECRET_NAME as SPEC_DRIFT_SECRET } from "./spec-drift-slack.ts";
import { runFailedStep } from "./run-failed-step.ts";
import { type Io, type SlackPayload, validatePayload } from "./slack.ts";
import { posted, recordingIo, RUNNER_ENV, WEBHOOK } from "./slack-testing.ts";

const TESTDATA = join(import.meta.dirname, "testdata");
export const PREVIEWS_DIR = join(TESTDATA, "slack-previews");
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
  /** What posts it, when that is not the message's script. */
  readonly main?: (io: Io) => Promise<number>;
}

export interface SlackAnswer {
  readonly status: number;
  readonly body: string;
}

export interface PreviewMessage {
  readonly message: string;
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
const LONG_BRANCH = `feature/${"a-very-long-branch-name-".repeat(9)}${SPECIAL}`;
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
  return `The tests detected ${detected} of the ${ran} mutants that ran: ${percent}%, ` +
    "threshold 0%.";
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
  "        drift_test.go:131: UserRead.email: the spec has no such property\n" +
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

// ---------------------------------------------------------------------------
// The messages and their cases

export const MESSAGES: readonly PreviewMessage[] = [
  {
    message: "ci-failure",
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
        when:
          "A test of the limits, not a real run: a long branch name with special characters.",
        env: { GITHUB_REF_NAME: LONG_BRANCH },
      },
      {
        case: "fallback",
        when:
          "The CI alert did not succeed, here because Node could not be set up, so the job's " +
          "last step posts this with bash, jq and curl.",
        main: runFailedStep({ file: "ci.yml", job: "notify-gate-failure" }),
      },
    ],
  },
  {
    message: "mutation",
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
        main: runFailedStep({ file: "ci.yml", job: "mutation-weekly-notify" }),
      },
    ],
  },
  {
    message: "spec-drift",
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
          MODELS_REPORT: `    x_test.go:1: DID NOT RUN: ${SPECIAL.replaceAll("\n", " ")}\n`,
        },
      },
      {
        case: "fallback",
        when:
          "The spec drift post did not succeed, here because Node could not be set up, so the " +
          "job's last step posts this with bash, jq and curl.",
        env: { SPEC_DRIFT_RESULT: "failure" },
        main: runFailedStep({ file: "ci.yml", job: "spec-drift-notify" }),
      },
    ],
  },
  {
    message: "bench",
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
        when: "There is no previous result to compare with, such as on a new Go version, so " +
          "nothing is posted.",
        files: {
          BENCH_REPORT: benchOutput(
            "NO PREVIOUS RESULT: the previous result has none of the current benchmarks; there " +
              "is nothing to compare the 4 benchmarks with",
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
          BENCH_REPORT: benchOutput("DID NOT RUN: bench.txt:9: BenchmarkCheck-4 reports no " +
            "allocs/op"),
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
        main: runFailedStep({ file: "ci.yml", job: "bench-notify" }),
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
    const status = await (entry.main ?? message.main)(io);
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

export function previewFile(preview: Preview): string {
  return `${preview.message}--${preview.case}.json`;
}

export function previewJson(preview: Preview): string {
  return `${JSON.stringify(preview, null, 2)}\n`;
}

/** The Block Kit Builder page that renders the payload's blocks. */
export function blockKitBuilderUrl(payload: SlackPayload): string {
  return `${BLOCK_KIT_BUILDER}${encodeURIComponent(JSON.stringify({ blocks: payload.blocks }))}`;
}

async function writePreviews(): Promise<void> {
  const previews = await buildPreviews();
  const files = new Set(previews.map(previewFile));
  for (const file of await readdir(PREVIEWS_DIR)) {
    if (file.endsWith(".json") && !files.has(file)) {
      await unlink(join(PREVIEWS_DIR, file));
      console.log(`Deleted ${file}: no case writes it.`);
    }
  }
  for (const preview of previews) {
    await writeFile(join(PREVIEWS_DIR, previewFile(preview)), previewJson(preview));
    const shown =
      preview.payload === null ? "nothing is posted" : blockKitBuilderUrl(preview.payload);
    console.log(`${previewFile(preview)}: ${shown}`);
  }
}

if (import.meta.main) {
  await writePreviews();
}

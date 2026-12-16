// Posts a regression of the decision benchmarks to the R&D channel, through slack.ts: the
// bench-notify job of ci.yml runs `node .github/scripts/bench-slack.ts` after the bench job,
// whatever its result, the run cancelled included. That job runs the benchmarks, compares them
// with the previous result on master through tools/cmd/benchreport, and uploads what benchreport
// printed; this script words it.
//
// - No regression, or no previous result to compare with, in a job that passed: nothing is
//   posted.
// - A regression: an alert that lists each one.
// - benchreport did not run: an alert that gives its reason.
// - Anything else, such as a job that stopped before benchreport ran, or failed after it passed,
//   as when the upload of the result failed: an alert that the report did not complete, and why.
//   The mutation and spec drift messages alert on a job that failed after its check passed too.
// Every message ends with the branch, the commit and a link to the run.
//
// benchreport's last line is its verdict: "benchreport: <verdict>: <detail>", where the verdict is
// PASS, REGRESSION, NO PREVIOUS RESULT or DID NOT RUN. The detail of a regression is each one,
// "<benchmark> <unit> <change> (<previous> -> <current>)", joined by "; ". The step that runs
// benchreport passes unless benchreport did not run.
//
// Input, through the environment:
// - PERMITIO_RND_SLACK_WEBHOOK_URL: the R&D channel's incoming webhook,
//   https://hooks.slack.com/services/... When it is not set, slack.ts's runStep fails the step on
//   the upstream repository, and skips the post with a notice on a fork.
// - BENCH_RESULT: the bench job's result.
// - REPORT_OUTCOME: the outcome of its step that runs benchreport; empty when the job stopped
//   before it set it.
// - BENCH_REPORT: the path of what benchreport printed; no file is there when the job stopped
//   before benchreport ran, or the report could not be downloaded.
// - GITHUB_SERVER_URL, GITHUB_REPOSITORY, GITHUB_RUN_ID, GITHUB_SHA and GITHUB_REF_NAME come from
//   the runner.
//
// Exit codes are runStep's (slack.ts): 0 posted, nothing to post, or no webhook on a fork (a
// notice); 1 Slack did not take the message, the webhook secret is not a Slack webhook, or it is
// not set on the upstream repository; 2 an input is missing or invalid, or the message is not
// valid Block Kit. On 1 or 2 the job's last step posts that the run failed, without this script.

import {
  codeSpan,
  contextBlock,
  ended,
  type Env,
  escapeMrkdwn,
  fitLines,
  header,
  type Io,
  type JobResult,
  jobResult,
  type Message,
  plural,
  processIo,
  readReport,
  type RunContext,
  runContext,
  runStep,
  section,
  type SlackPayload,
  stepOutcome,
} from "./slack.ts";

export const SECRET_NAME = "PERMITIO_RND_SLACK_WEBHOOK_URL";
// The longest reason that the message quotes; the job summary has all of it.
const MAX_DETAIL_CHARS = 300;
const MAX_REGRESSIONS = 20;

const VERDICT = /^benchreport: (PASS|REGRESSION|NO PREVIOUS RESULT|DID NOT RUN):\s*(.*)$/;
// Why a report that passed, in a job that did not, is posted: the next run may have no result,
// or an older one, to compare with.
const PASSED_THEN_FAILED =
  "benchreport passed, and then a later step did not succeed, such as the upload of the result " +
  "that the next run compares with; the run's log says why";
const REGRESSION = /^(\S+) (\S+) (\S+) \((\S+) -> (\S+)\)$/;

/** What the report says: no regression, the regressions, or no result and why. */
export type BenchReport =
  | {
      readonly state: "passed";
      /** benchreport's verdict and its detail: `PASS: no median more than ...`. */
      readonly verdict: string;
    }
  | {
      readonly state: "regressed";
      /** Each regression as benchreport printed it, at least one. */
      readonly regressions: readonly string[];
    }
  | {
      readonly state: "no-result";
      /** Why, in words that follow "The benchmark report did not complete: ". */
      readonly why: string;
    };

/** A report that is posted: a regression, or no result. */
export type BenchAlert = Exclude<BenchReport, { readonly state: "passed" }>;

export interface BenchRun<Report extends BenchReport = BenchReport> {
  readonly context: RunContext;
  readonly job: JobResult;
  readonly report: Report;
}

/** Why there is no result, when benchreport's verdict does not say. */
function noResult(outcome: JobResult | null, text: string | null, verdict: string | null): string {
  const step = `the step that runs benchreport ${ended(outcome ?? "skipped")}`;
  if (text === null && outcome === "success") {
    return "the job uploaded no report of the step that runs benchreport";
  }
  if (text === null) {
    return step;
  }
  return verdict === null
    ? `${step}, and benchreport printed no verdict`
    : `${step}, and benchreport's verdict is ${verdict}`;
}

/** The report, from the outcome of the step that runs benchreport and what benchreport printed. */
export function benchReport(outcome: JobResult | null, text: string | null): BenchReport {
  const lines = (text ?? "").trimEnd().split("\n");
  const match = VERDICT.exec(lines.at(-1) ?? "");
  const verdict = match?.[1] ?? null;
  const detail = match?.[2] ?? "";
  if (outcome === "success" && (verdict === "PASS" || verdict === "NO PREVIOUS RESULT")) {
    return { state: "passed", verdict: `${verdict}: ${detail}` };
  }
  if (outcome === "success" && verdict === "REGRESSION") {
    const regressions = detail.split("; ").filter((item) => item.trim() !== "");
    const why = "benchreport's verdict is REGRESSION, but it names no regression";
    return regressions.length > 0
      ? { state: "regressed", regressions }
      : { state: "no-result", why };
  }
  if (outcome === "failure" && verdict === "DID NOT RUN") {
    return { state: "no-result", why: `benchreport did not run: ${detail}` };
  }
  return { state: "no-result", why: noResult(outcome, text, verdict) };
}

/** A regression as a line of a list: the benchmark as code, then its unit and change. */
function regressionLine(item: string): string {
  const match = REGRESSION.exec(item);
  if (match === null) {
    return `• ${escapeMrkdwn(item, MAX_DETAIL_CHARS)}`;
  }
  const [, name = "", unit = "", change = "", previous = "", current = ""] = match;
  return (
    `• ${codeSpan(name)} ${escapeMrkdwn(unit)} ${escapeMrkdwn(change)} ` +
    `(${escapeMrkdwn(previous)} → ${escapeMrkdwn(current)})`
  );
}

/** Text as the end of a sentence: escaped, cut short, and with a full stop. */
function sentenceEnd(text: string): string {
  const escaped = escapeMrkdwn(text, MAX_DETAIL_CHARS);
  return /[.…]$/.test(escaped) ? escaped : `${escaped}.`;
}

/** The alert for a regression, which lists each one, or for a report that did not complete. */
export function buildBenchAlert(run: BenchRun<BenchAlert>): SlackPayload {
  const { context, job, report } = run;
  const repo = escapeMrkdwn(context.repo);
  if (report.state === "regressed") {
    const count = report.regressions.length;
    return {
      text: `:rotating_light: ${repo}: the benchmarks regressed.`,
      blocks: [
        header(`:rotating_light: Benchmarks regressed: ${context.repo}`),
        section(
          `:x: *The benchmarks regressed*: ${plural(count, "median is", "medians are")} more ` +
            `than 20% above the previous result on ${codeSpan("master")}:`,
        ),
        section(fitLines(report.regressions.map(regressionLine), MAX_REGRESSIONS)),
        section(
          "A regression in ns/op alone can be noise from the runner: run the bench job again " +
            "before you look for a cause. The job summary has the report.",
        ),
        contextBlock(context),
      ],
      unfurl_links: false,
      unfurl_media: false,
    };
  }
  return {
    text: `:rotating_light: ${repo}: the benchmark report did not complete.`,
    blocks: [
      header(`:rotating_light: Benchmark report did not complete: ${context.repo}`),
      section(
        `:x: *The benchmark report did not complete*: ${sentenceEnd(report.why)} The bench job ` +
          `${ended(job)}.`,
      ),
      contextBlock(context),
    ],
    unfurl_links: false,
    unfurl_media: false,
  };
}

export async function readBenchRun(env: Env): Promise<BenchRun> {
  return {
    context: runContext(env),
    job: jobResult(env, "BENCH_RESULT"),
    report: benchReport(
      stepOutcome(env, "REPORT_OUTCOME"),
      await readReport(env, "BENCH_REPORT"),
    ),
  };
}

async function build(env: Env): Promise<Message | { readonly nothing: string }> {
  const run = await readBenchRun(env);
  const { report } = run;
  if (report.state === "passed" && run.job === "success") {
    return { nothing: `Nothing to post: benchreport: ${report.verdict}` };
  }
  const alert: BenchAlert =
    report.state === "passed" ? { state: "no-result", why: PASSED_THEN_FAILED } : report;
  return {
    payload: buildBenchAlert({ ...run, report: alert }),
    what: "the benchmark alert",
    secretName: SECRET_NAME,
    notConfigured:
      `${SECRET_NAME} is not set on this repository, so the benchmark alert was not posted. ` +
      "Add the secret to post it.",
  };
}

/**
 * Builds the benchmark alert and posts it, or posts nothing when benchreport passed in a job that
 * passed.
 */
export async function main(io: Io): Promise<number> {
  return runStep(io, () => build(io.env));
}

if (import.meta.main) {
  process.exitCode = await main(processIo());
}

// Posts the result of the weekly spec drift check to the R&D channel, through slack.ts: the
// spec-drift-notify job of ci.yml runs `node .github/scripts/spec-drift-slack.ts` after the
// spec-drift job, whatever its result, the run cancelled included. That job compares the
// published specs and the container PDP's latest image with the snapshots in tools/specs
// (tools/cmd/specsnap -check-live), checks the models against the live specs (the tests of
// tools/drift), and uploads what each printed; this script words them.
//
// - Both checks passed: a notice, with what specsnap found.
// - Drift, from either check: an alert that says which, and the day, 7 days on, by which the
//   owner must refresh tools/specs or fix the models in a pull request.
// - Anything else, a check that did not complete or did not run: an alert that says which and
//   why, and names the owner.
// Every message ends with the branch, the commit and a link to the run.
//
// specsnap's last line is its verdict: "PASS: ...", "FAIL: ..." or "DID NOT RUN: ...". A drift
// test prints each finding as "DRIFT: <finding>" and each check it could not run as
// "DID NOT RUN: <why>", and fails, so go test prints "--- FAIL: <test>". A test can print both:
// that is drift, with the check that did not run on its line.
//
// Input, through the environment:
// - PERMITIO_RND_SLACK_WEBHOOK_URL: the R&D channel's incoming webhook,
//   https://hooks.slack.com/services/... When it is not set, slack.ts's runStep fails the step on
//   the upstream repository, and skips the post with a notice on a fork.
// - SPEC_DRIFT_RESULT: the spec-drift job's result.
// - SPECS_OUTCOME and MODELS_OUTCOME: the outcomes of its steps that run specsnap and the drift
//   tests; empty when the job stopped before it set them.
// - SPECS_REPORT and MODELS_REPORT: the paths of what those steps printed; no file is there when
//   a step did not run, or the reports could not be downloaded.
// - GITHUB_SERVER_URL, GITHUB_REPOSITORY, GITHUB_RUN_ID, GITHUB_SHA and GITHUB_REF_NAME come from
//   the runner.
//
// Exit codes are runStep's (slack.ts): 0 posted, or no webhook on a fork (a notice); 1 Slack did
// not take the message, the webhook secret is not a Slack webhook, or it is not set on the
// upstream repository; 2 an input is missing or invalid, or the message is not valid Block Kit.
// On 1 or 2 the job's last step posts that the run failed, without this script.

import {
  codeSpan,
  contextBlock,
  ended,
  type Env,
  escapeMrkdwn,
  header,
  type Io,
  type JobResult,
  jobResult,
  type Message,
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
/** Who owns the check, as .github/CODEOWNERS names it: plain text, which Slack does not resolve. */
export const OWNER = "@permitio/r-d";
/** The days the owner has to fix drift in a pull request. */
export const FIX_DAYS = 7;
// The longest text of a check that the message quotes; the run has all of it.
const MAX_DETAIL_CHARS = 300;
const DAY_MS = 24 * 60 * 60 * 1000;

const SPECS_VERDICT = /^(PASS|FAIL|DID NOT RUN): (.*)$/;
// In a verdict that did not complete for some specs, the part that names those that drifted.
const SPECS_ALSO_DRIFT = /; drift in /;
const MODELS_DID_NOT_RUN = /DID NOT RUN: (.*)/;
// A finding as go test prints it: indented, the file and line, then "DRIFT: ".
const MODELS_DRIFT = /^\s+\S+\.go:\d+: DRIFT: /m;
const MODELS_FAILED = /^--- FAIL: /m;

/** What a check found: passed, drift, or no result. */
export type State = "passed" | "drift" | "no-result";

export interface Check {
  readonly state: State;
  /** What the check found, or why it has no result; null when it passed with no words. */
  readonly detail: string | null;
}

export interface SpecDriftRun {
  readonly context: RunContext;
  readonly job: JobResult;
  readonly specs: Check;
  readonly models: Check;
  /** When the message is built, from which the day to fix drift by is counted. */
  readonly now: Date;
}

/** Why a step left no result, when it printed nothing that says so. */
function noResult(step: string, outcome: JobResult | null, report: string | null): string {
  if (outcome === "success" && report === null) {
    return `the job uploaded no output of the step that runs ${step}`;
  }
  return `the step that runs ${step} ${ended(outcome ?? "skipped")}`;
}

/**
 * specsnap's result, from its step's outcome and its last line. A verdict that did not complete
 * for one spec and found drift in another is drift.
 */
export function specsCheck(outcome: JobResult | null, report: string | null): Check {
  const lines = (report ?? "").trimEnd().split("\n");
  const verdict = SPECS_VERDICT.exec(lines.at(-1) ?? "");
  const detail = verdict?.[2] ?? "";
  if (outcome === "success" && verdict?.[1] === "PASS") {
    return { state: "passed", detail };
  }
  if (outcome === "failure" && verdict?.[1] === "FAIL") {
    return { state: "drift", detail };
  }
  if (outcome === "failure" && verdict?.[1] === "DID NOT RUN") {
    // specsnap says DID NOT RUN when one spec did not complete, even when another drifted. The
    // drift still needs its fix, and the detail names both.
    return { state: SPECS_ALSO_DRIFT.test(detail) ? "drift" : "no-result", detail };
  }
  return { state: "no-result", detail: noResult("specsnap", outcome, report) };
}

/**
 * The drift tests' result, from their step's outcome and what go test printed: drift when a test
 * printed a finding, or failed with no check that did not run; then no result when a check did
 * not run. The detail of either says why a test did not run.
 */
export function modelsCheck(outcome: JobResult | null, report: string | null): Check {
  if (outcome === "success") {
    return { state: "passed", detail: null };
  }
  const text = report ?? "";
  const didNotRun = MODELS_DID_NOT_RUN.exec(text);
  const notRun = didNotRun === null ? null : `a test did not run: ${didNotRun[1] ?? ""}`;
  const drift = MODELS_DRIFT.test(text) || (notRun === null && MODELS_FAILED.test(text));
  if (outcome === "failure" && drift) {
    return { state: "drift", detail: notRun };
  }
  if (outcome === "failure" && notRun !== null) {
    return { state: "no-result", detail: notRun };
  }
  return { state: "no-result", detail: noResult("the drift tests", outcome, report) };
}

/** A check's words as the end of a sentence: escaped, cut short, and with a full stop. */
function detailText(check: Check): string {
  const text = escapeMrkdwn(check.detail ?? "", MAX_DETAIL_CHARS);
  return /[.…]$/.test(text) ? text : `${text}.`;
}

function specsLine(specs: Check): string {
  switch (specs.state) {
    case "passed":
      return `:white_check_mark: *Specs*: ${detailText(specs)}`;
    case "drift":
      return `:x: *Specs*: ${detailText(specs)}`;
    case "no-result":
      return `:x: *Specs*: no result: ${detailText(specs)}`;
  }
}

/** Whether specsnap left a live spec unwritten, so the drift tests read tools/specs for it. */
function specsIncomplete(specs: Check): boolean {
  return specs.state === "no-result" || (specs.detail ?? "").startsWith("did not complete for ");
}

function modelsLine(models: Check, specs: Check): string {
  switch (models.state) {
    case "passed":
      return specsIncomplete(specs)
        ? ":white_check_mark: *Models*: they match the specs that specsnap wrote, and " +
            `${codeSpan("tools/specs")} for the rest.`
        : ":white_check_mark: *Models*: they match the live specs.";
    case "drift":
      return (
        ":x: *Models*: they do not match the live specs; the tests of " +
        `${codeSpan("tools/drift")} in the run say where.` +
        (models.detail === null ? "" : ` Also, ${detailText(models)}`)
      );
    case "no-result":
      return `:x: *Models*: no result: ${detailText(models)}`;
  }
}

/** What the owner must fix, by which day. */
function fixLine(run: SpecDriftRun): string {
  const fixes = [
    ...(run.specs.state === "drift" ? [`refresh ${codeSpan("tools/specs")}`] : []),
    ...(run.models.state === "drift" ? ["fix the models or the allowlist"] : []),
  ];
  const day = new Date(run.now.getTime() + FIX_DAYS * DAY_MS).toISOString().slice(0, 10);
  return `The owner, ${OWNER}, must ${fixes.join(" and ")} in a pull request by *${day}*.`;
}

export type Level = "notice" | "alert";

/**
 * The notice when both checks passed, and an alert otherwise: for drift, from either check, with
 * the day by which to fix it, or for a check without a result.
 */
export function buildSpecDriftMessage(run: SpecDriftRun): {
  readonly level: Level;
  readonly payload: SlackPayload;
} {
  const { context, specs, models } = run;
  const repo = escapeMrkdwn(context.repo);
  const checks = section(`${specsLine(specs)}\n${modelsLine(models, specs)}`);
  if (specs.state === "passed" && models.state === "passed" && run.job === "success") {
    const payload: SlackPayload = {
      text: `:white_check_mark: ${repo}: the spec drift check passed.`,
      blocks: [
        section(`:white_check_mark: *Spec drift check passed: ${repo}*.`),
        checks,
        contextBlock(context),
      ],
      unfurl_links: false,
      unfurl_media: false,
    };
    return { level: "notice", payload };
  }
  const drift = specs.state === "drift" || models.state === "drift";
  const title = drift ? "Spec drift found" : "Spec drift check did not complete";
  const owner = drift
    ? fixLine(run)
    : `The spec-drift job ${ended(run.job)}. The owner, ${OWNER}, finds why in the run.`;
  const payload: SlackPayload = {
    text: `:rotating_light: ${repo}: ${title.toLowerCase()}.`,
    blocks: [
      header(`:rotating_light: ${title}: ${context.repo}`),
      checks,
      section(owner),
      contextBlock(context),
    ],
    unfurl_links: false,
    unfurl_media: false,
  };
  return { level: "alert", payload };
}

export async function readSpecDriftRun(env: Env, now: Date): Promise<SpecDriftRun> {
  return {
    context: runContext(env),
    job: jobResult(env, "SPEC_DRIFT_RESULT"),
    specs: specsCheck(stepOutcome(env, "SPECS_OUTCOME"), await readReport(env, "SPECS_REPORT")),
    models: modelsCheck(
      stepOutcome(env, "MODELS_OUTCOME"),
      await readReport(env, "MODELS_REPORT"),
    ),
    now,
  };
}

async function build(env: Env, now: Date): Promise<Message> {
  const { level, payload } = buildSpecDriftMessage(await readSpecDriftRun(env, now));
  return {
    payload,
    what: `the spec drift ${level}`,
    secretName: SECRET_NAME,
    notConfigured:
      `${SECRET_NAME} is not set on this repository, so the spec drift result was not posted. ` +
      "Add the secret to post it.",
  };
}

/**
 * Builds the spec drift message and posts it. Returns the exit code. `now` is when the run is,
 * from which the day to fix drift by is counted.
 */
export async function main(io: Io, now = new Date()): Promise<number> {
  return runStep(io, () => build(io.env, now));
}

if (import.meta.main) {
  process.exitCode = await main(processIo());
}

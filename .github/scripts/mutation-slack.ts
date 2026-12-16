// Posts the result of the weekly mutation tests to the R&D channel, through slack.ts: the
// mutation-weekly-notify job of ci.yml runs `node .github/scripts/mutation-slack.ts` after the
// mutation (weekly) job, whatever its result, the run cancelled included. That job runs
// tools/cmd/mutationgate on every Go file of each module with no threshold, and uploads what it
// printed; this script words it.
//
// - mutationgate passed, in a job that succeeded: a notice with each module's efficacy and count
//   of mutants that lived, or what mutationgate says of a module with nothing to mutate.
// - Anything else is an alert that the tests did not complete, which says why: the job left no
//   report, mutationgate's verdict is not PASS (with each module's result), mutationgate printed
//   no verdict or no efficacy, or the job failed after mutationgate passed.
// Every message ends with the branch, the commit and a link to the run.
//
// mutationgate prints a section for each module, which starts with
// "### Mutation tests: `<dir>` (<module>)" and then "**<verdict>**: <notice>", where the notice of
// a module whose mutants ran is "The tests detected <D> of the <N> mutants that ran: <E>%, ...".
// Its last line is "mutationgate: <verdict>", PASS, FAIL or DID NOT RUN.
//
// Input, through the environment:
// - PERMITIO_RND_SLACK_WEBHOOK_URL: the R&D channel's incoming webhook,
//   https://hooks.slack.com/services/... When it is not set, slack.ts's runStep fails the step on
//   the upstream repository, and skips the post with a notice on a fork.
// - MUTATION_RESULT: the mutation (weekly) job's result.
// - MUTATION_REPORT: the path of what mutationgate printed; no file is there when the job stopped
//   before mutationgate ran, or the report could not be downloaded.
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
  fitLines,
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
} from "./slack.ts";

export const SECRET_NAME = "PERMITIO_RND_SLACK_WEBHOOK_URL";

const VERDICTS = ["PASS", "FAIL", "DID NOT RUN"] as const;
export type Verdict = (typeof VERDICTS)[number];

// The longest notice of a module that the message quotes; the job summary has all of it.
const MAX_NOTICE_CHARS = 300;
const MAX_MODULES = 10;

const MODULE_HEADING = /^### Mutation tests: `([^`]*)` \(.*\)$/;
const MODULE_VERDICT = /^\*\*(PASS|FAIL|DID NOT RUN)\*\*: (.*)$/;
const EFFICACY = /^The tests detected (\d+) of the (\d+) mutants that ran: (\d+(?:\.\d+)?)%/;
const GATE_VERDICT = /^mutationgate: (PASS|FAIL|DID NOT RUN)$/;

export interface Efficacy {
  readonly detected: number;
  readonly ran: number;
  /** The share detected, as mutationgate printed it: `92.31`. */
  readonly percent: string;
}

export interface ModuleResult {
  /** The module's directory, as mutationgate was given it: `.` for the root module. */
  readonly dir: string;
  readonly verdict: Verdict;
  readonly notice: string;
  /** The mutants the tests detected, of those that ran; null when none ran. */
  readonly efficacy: Efficacy | null;
}

export interface MutationReport {
  readonly modules: readonly ModuleResult[];
  /** mutationgate's last line; null when it printed none. */
  readonly verdict: Verdict | null;
}

export interface MutationRun {
  readonly context: RunContext;
  readonly job: JobResult;
  /** What mutationgate printed; null when there is no report. */
  readonly report: MutationReport | null;
}

export type Level = "notice" | "alert";

function verdictOf(text: string | undefined): Verdict | null {
  return VERDICTS.find((known) => known === text) ?? null;
}

function efficacyOf(notice: string): Efficacy | null {
  const m = EFFICACY.exec(notice);
  if (m === null) {
    return null;
  }
  return { detected: Number(m[1]), ran: Number(m[2]), percent: m[3] ?? "" };
}

/** The modules and the verdict of what mutationgate printed. */
export function parseMutationReport(text: string): MutationReport {
  const modules: ModuleResult[] = [];
  let dir: string | null = null;
  let verdict: Verdict | null = null;
  for (const line of text.split("\n")) {
    const heading = MODULE_HEADING.exec(line);
    const moduleVerdict = verdictOf(MODULE_VERDICT.exec(line)?.[1]);
    if (heading !== null) {
      dir = heading[1] ?? "";
    } else if (moduleVerdict !== null && dir !== null) {
      const notice = MODULE_VERDICT.exec(line)?.[2] ?? "";
      modules.push({ dir, verdict: moduleVerdict, notice, efficacy: efficacyOf(notice) });
      dir = null;
    } else {
      verdict = verdictOf(GATE_VERDICT.exec(line)?.[1]) ?? verdict;
    }
  }
  return { modules, verdict };
}

function moduleName(dir: string): string {
  return dir === "." ? "the root module" : codeSpan(dir);
}

function moduleLine(result: ModuleResult): string {
  const name = moduleName(result.dir);
  const { efficacy } = result;
  if (efficacy !== null) {
    const lived = efficacy.ran - efficacy.detected;
    return `• ${name}: ${efficacy.percent}%, ${lived} of ${efficacy.ran} mutants lived`;
  }
  const notice = escapeMrkdwn(result.notice, MAX_NOTICE_CHARS);
  return result.verdict === "PASS"
    ? `• ${name}: ${notice}`
    : `• ${name}: *${result.verdict === "FAIL" ? "failed" : "did not run"}*: ${notice}`;
}

/** Why the run has no result, after the sentence that says the tests did not complete. */
function whyNoResult(job: JobResult, report: MutationReport | null): string {
  const log = "the job's log says why";
  if (report === null) {
    return `The job left no report, so there is no result; ${log}.`;
  }
  if (report.verdict === null) {
    return `mutationgate printed no verdict, so there is no result; ${log}.`;
  }
  if (report.verdict !== "PASS") {
    const stopped = `it stopped before it measured a module; ${log}`;
    return report.modules.length === 0
      ? `mutationgate's verdict is ${report.verdict}: ${stopped}.`
      : `mutationgate's verdict is ${report.verdict}. Each module:`;
  }
  if (job !== "success") {
    return `mutationgate passed, and then the job ${ended(job)}; ${log}. Each module:`;
  }
  return "mutationgate printed no efficacy; the job summary has its report.";
}

/** The weekly notice when mutationgate passed, and an alert that names why otherwise. */
export function buildMutationMessage(run: MutationRun): {
  readonly level: Level;
  readonly payload: SlackPayload;
} {
  const { context, job, report } = run;
  const repo = escapeMrkdwn(context.repo);
  const lines = fitLines((report?.modules ?? []).map(moduleLine), MAX_MODULES);
  const passed =
    job === "success" &&
    report?.verdict === "PASS" &&
    report.modules.some((result) => result.efficacy !== null);
  if (passed) {
    const payload: SlackPayload = {
      text: `:white_check_mark: ${repo}: the weekly mutation tests ran.`,
      blocks: [
        section(
          `:white_check_mark: *Weekly mutation tests ran: ${repo}*. The efficacy by module, and ` +
            "the mutants that lived, which the job summary lists:",
        ),
        section(lines),
        contextBlock(context),
      ],
      unfurl_links: false,
      unfurl_media: false,
    };
    return { level: "notice", payload };
  }
  const blocks = [
    header(`:rotating_light: Weekly mutation tests did not complete: ${context.repo}`),
    section(
      `:x: *The weekly mutation tests did not complete* (the mutation (weekly) job ` +
        `${ended(job)}). ${whyNoResult(job, report)}`,
    ),
  ];
  const payload: SlackPayload = {
    text: `:rotating_light: ${repo}: the weekly mutation tests did not complete.`,
    blocks: [...blocks, ...(lines === "" ? [] : [section(lines)]), contextBlock(context)],
    unfurl_links: false,
    unfurl_media: false,
  };
  return { level: "alert", payload };
}

export async function readMutationRun(env: Env): Promise<MutationRun> {
  const text = await readReport(env, "MUTATION_REPORT");
  return {
    context: runContext(env),
    job: jobResult(env, "MUTATION_RESULT"),
    report: text === null ? null : parseMutationReport(text),
  };
}

async function build(env: Env): Promise<Message> {
  const { level, payload } = buildMutationMessage(await readMutationRun(env));
  return {
    payload,
    what: `the weekly mutation ${level}`,
    secretName: SECRET_NAME,
    notConfigured:
      `${SECRET_NAME} is not set on this repository, so the weekly mutation result was not ` +
      "posted. Add the secret to post it.",
  };
}

/** Builds the weekly mutation message and posts it. Returns the exit code. */
export async function main(io: Io): Promise<number> {
  return runStep(io, () => build(io.env));
}

if (import.meta.main) {
  process.exitCode = await main(processIo());
}

// Posts the result of the weekly mutation tests to the R&D channel, through slack.ts: the
// mutation-weekly-notify job of scheduled.yml runs `node .github/scripts/mutation-slack.ts` after
// the mutation (weekly) jobs, one for each module, whatever their result, the run cancelled
// included. Each of them runs tools/cmd/mutationgate on every Go file of its module with no
// threshold, and uploads what it printed; the notify job joins these reports into one file, and
// this script words it.
//
// - Every module passed, in jobs that succeeded: a notice with each module's efficacy and count
//   of mutants that lived, or what mutationgate says of a module with nothing to mutate.
// - Anything else is an alert that the tests did not complete, with a line for each module: its
//   result, that mutationgate could not measure it and why, such as its time limit, or that its
//   job reported none.
// Every message ends with the branch, the commit and a link to the run.
//
// mutationgate prints a section for each module, which starts with
// "### Mutation tests: `<dir>` (<module>)" and then "**<verdict>**: <notice>", where <verdict> is
// PASS, FAIL or DID NOT RUN, and the notice of a module whose mutants ran is "The tests detected
// <D> of the <N> mutants that ran: <E>%, ...".
//
// Input, through the environment:
// - PERMITIO_RND_SLACK_WEBHOOK_URL: the R&D channel's incoming webhook,
//   https://hooks.slack.com/services/... When it is not set, slack.ts's runStep fails the step on
//   the upstream repository, and skips the post with a notice on a fork.
// - MUTATION_RESULT: the mutation (weekly) jobs' result: success only when each of them succeeded.
// - MUTATION_MODULES: the directories of the modules those jobs test, separated by spaces, so that
//   the message names one whose report is missing. mutation-slack.test.ts compares them with the
//   jobs of scheduled.yml.
// - MUTATION_REPORT: the path of the joined reports. No file is there when they could not be
//   joined.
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
  InputError,
  type Io,
  type JobResult,
  jobResult,
  type Message,
  processIo,
  readReport,
  required,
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

export interface MutationRun {
  readonly context: RunContext;
  /** The result of the jobs together: success only when each of them succeeded. */
  readonly job: JobResult;
  /** The directories of the modules the jobs test. */
  readonly modules: readonly string[];
  /** What mutationgate printed of each module it reported. */
  readonly results: readonly ModuleResult[];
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

/** The result of each module in the joined reports, in their order. */
export function parseMutationReports(text: string): ModuleResult[] {
  const results: ModuleResult[] = [];
  let dir: string | null = null;
  for (const line of text.split("\n")) {
    const heading = MODULE_HEADING.exec(line);
    const moduleVerdict = MODULE_VERDICT.exec(line);
    const verdict = verdictOf(moduleVerdict?.[1]);
    if (heading !== null) {
      dir = heading[1] ?? "";
    } else if (verdict !== null && dir !== null) {
      const notice = moduleVerdict?.[2] ?? "";
      results.push({ dir, verdict, notice, efficacy: efficacyOf(notice) });
      dir = null;
    }
  }
  return results;
}

function moduleName(dir: string): string {
  return dir === "." ? "the root module" : codeSpan(dir);
}

/** A module's line in the message; `result` is null when no report has the module. */
function moduleLine(dir: string, result: ModuleResult | null): string {
  const name = moduleName(dir);
  if (result === null) {
    return `• ${name}: *no result*: its job reported none; the job's log says why`;
  }
  const { efficacy, verdict } = result;
  const prefix = { PASS: "", FAIL: "*failed*: ", "DID NOT RUN": "*no result*: " }[verdict];
  if (efficacy !== null) {
    const lived = efficacy.ran - efficacy.detected;
    return `• ${name}: ${prefix}${efficacy.percent}%, ${lived} of ${efficacy.ran} mutants lived`;
  }
  return `• ${name}: ${prefix}${escapeMrkdwn(result.notice, MAX_NOTICE_CHARS)}`;
}

/** Why the run did not complete, given how many of its modules did not pass. */
function whyNoResult(job: JobResult, notPassed: number, modules: number): string {
  if (notPassed > 0) {
    return `${notPassed} of the ${modules} modules did not pass.`;
  }
  return job === "success"
    ? "mutationgate printed no efficacy; the job summaries have its reports."
    : "Every module passed, but not every job did; the jobs' logs say why.";
}

/** The weekly notice when every module passed, and an alert that names why otherwise. */
export function buildMutationMessage(run: MutationRun): {
  readonly level: Level;
  readonly payload: SlackPayload;
} {
  const { context, job, results } = run;
  const repo = escapeMrkdwn(context.repo);
  const dirs = [...new Set([...run.modules, ...results.map((result) => result.dir)])];
  const modules = dirs.map((dir) => ({
    dir,
    result: results.find((result) => result.dir === dir) ?? null,
  }));
  const lines = fitLines(
    modules.map(({ dir, result }) => moduleLine(dir, result)),
    MAX_MODULES,
  );
  const notPassed = modules.filter(({ result }) => result?.verdict !== "PASS").length;
  const measured = results.some((result) => result.efficacy !== null);
  const passed = job === "success" && notPassed === 0 && measured;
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
        `${ended(job)}). ${whyNoResult(job, notPassed, modules.length)} Each module:`,
    ),
  ];
  const payload: SlackPayload = {
    text: `:rotating_light: ${repo}: the weekly mutation tests did not complete.`,
    blocks: [...blocks, section(lines), contextBlock(context)],
    unfurl_links: false,
    unfurl_media: false,
  };
  return { level: "alert", payload };
}

async function readMutationRun(env: Env): Promise<MutationRun> {
  const modules = required(env, "MUTATION_MODULES")
    .split(/\s+/)
    .filter((dir) => dir !== "");
  if (modules.length === 0) {
    throw new InputError("MUTATION_MODULES names no module.");
  }
  return {
    context: runContext(env),
    job: jobResult(env, "MUTATION_RESULT"),
    modules,
    results: parseMutationReports((await readReport(env, "MUTATION_REPORT")) ?? ""),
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

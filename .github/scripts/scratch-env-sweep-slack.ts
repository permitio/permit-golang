// Posts the result of the scratch environment sweep (.github/workflows/scratch-env-sweep.yml)
// to the R&D channel, through slack.ts: its notify job runs
// `node .github/scripts/scratch-env-sweep-slack.ts` after the sweep job, on a scheduled run that
// found a leftover or did not pass, and on every manual run. `scratchenvs sweep`
// (tools/cmd/scratchenvs) writes its mode, how many leftover scratch environments it found,
// deleted and could not show gone, and its exit code as step outputs; this script words them.
//
// - Found, none deleted: the run only listed them. A notice, :information_source:.
// - Deleted: the run deleted every one it found. Plain, :wastebasket:.
// - Could not all be deleted: scratchenvs exited 1, so a leftover may still exist. An alert,
//   with the counts.
// - Did not complete: the sweep job failed, was cancelled or did not run before scratchenvs
//   wrote its result, or scratchenvs did not run (it exited 2). An alert, saying which.
// - None found: plain, :white_check_mark:, on a manual run, so the Slack path can be tried on
//   demand. A scheduled run that found none posts nothing.
// Each message links CONTRIBUTING.md's "Leftover scratch environments", which says what to do in
// each case, and ends with the branch, the commit and a link to the run. It names no
// environment: the job summary lists them.
//
// Input, through the environment:
// - PERMITIO_RND_SLACK_WEBHOOK_URL: the R&D channel's incoming webhook,
//   https://hooks.slack.com/services/... When it is not set, slack.ts's runStep fails the step
//   on the upstream repository, and skips the post with a notice on a fork.
// - SWEEP_RESULT: the sweep job's result.
// - SWEEP_EXIT: scratchenvs's exit code; empty when the job stopped before it wrote it.
// - FOUND, DELETED and FAILED: the counts scratchenvs writes once it listed the environments;
//   empty when it wrote none.
// - MODE: `list` or `delete`, which scratchenvs writes once its command line parses; empty when
//   the job stopped before that.
// - GITHUB_EVENT_NAME, GITHUB_SERVER_URL, GITHUB_REPOSITORY, GITHUB_RUN_ID, GITHUB_SHA and
//   GITHUB_REF_NAME come from the runner.
//
// Exit codes are runStep's (slack.ts): 0 posted, nothing to post, or no webhook on a fork (a
// notice); 1 Slack did not take the message, the webhook secret is not a Slack webhook, or it is
// not set on the upstream repository; 2 an input is missing or invalid, or the message is not
// valid Block Kit. On 1 or 2 the notify job's last step posts that the run failed, without this
// script.

import {
  type Block,
  contextBlock,
  ended,
  type Env,
  escapeMrkdwn,
  header,
  InputError,
  type Io,
  type JobResult,
  jobResult,
  type Message,
  optionalCount,
  plural,
  processIo,
  type RunContext,
  runContext,
  runStep,
  section,
  type SlackPayload,
} from "./slack.ts";

export const SECRET_NAME = "PERMITIO_RND_SLACK_WEBHOOK_URL";
export const GUIDE_ANCHOR = "leftover-scratch-environments";
const GUIDE_TITLE = "Leftover scratch environments";
/** The -older-than-hours that scratch-env-sweep.yml passes to scratchenvs sweep. */
export const OLDER_THAN_HOURS = 6;
// What starts the key of every scratch environment of this repository's CI.
const KEY_PREFIX = "gosdk-ci";
// The organization secret that the sweep step passes to scratchenvs as its key.
const KEY_SECRET = "PERMITIO_SDK_CI_PROJECT_API_KEY";

export interface SweepCounts {
  readonly found: number;
  readonly deleted: number;
  readonly failed: number;
}

export interface SweepRun {
  readonly context: RunContext;
  /** Whether a schedule started the run, rather than a person. */
  readonly scheduled: boolean;
  readonly job: JobResult;
  /** scratchenvs's exit code; null when the job stopped before it wrote it. */
  readonly exit: number | null;
  /** The counts scratchenvs wrote; null when it wrote none. */
  readonly counts: SweepCounts | null;
  /** Whether the sweep deleted the leftovers or only listed them; null when not known. */
  readonly deleting: boolean | null;
}

export type Outcome = "found" | "deleted" | "none" | "could-not-delete" | "did-not-complete";
export type Level = "alert" | "notice" | "plain";

/** What the sweep did, from its job's result and outputs. */
export function outcome(run: SweepRun): Outcome {
  const { job, exit, counts, deleting } = run;
  if (exit === 1 && counts !== null && counts.failed > 0) {
    return "could-not-delete";
  }
  if (job !== "success" || exit !== 0 || counts === null || deleting === null) {
    return "did-not-complete";
  }
  if (counts.found === 0) {
    return "none";
  }
  return deleting ? "deleted" : "found";
}

/** Why a sweep that did not complete has no result. */
function noResult(run: SweepRun): string {
  if (run.exit === 2) {
    return (
      `scratchenvs did not run: the secret \`${KEY_SECRET}\` is not set or is not a project's ` +
      "key, the CI project's environments could not be listed, or the job summary could not " +
      "be written"
    );
  }
  if (run.exit === null) {
    return `the sweep job ${ended(run.job)} before scratchenvs wrote its result`;
  }
  return `scratchenvs exited ${run.exit} without writing its counts`;
}

function leftovers(count: number): string {
  return plural(count, "leftover scratch environment", "leftover scratch environments");
}

function message(
  level: Level,
  text: string,
  blocks: readonly Block[],
): { readonly level: Level; readonly payload: SlackPayload } {
  return { level, payload: { text, blocks, unfurl_links: false, unfurl_media: false } };
}

/**
 * The message for a sweep: an alert when a leftover may still exist or the sweep did not
 * complete, a notice when it only listed the leftovers, plain when it deleted them or, on a
 * manual run, found none; null for a scheduled run that found none.
 */
export function buildSweepMessage(
  run: SweepRun,
): { readonly level: Level; readonly payload: SlackPayload } | null {
  const { context, counts } = run;
  const repo = escapeMrkdwn(context.repo);
  const guide = `<${context.repoUrl}/blob/master/CONTRIBUTING.md#${GUIDE_ANCHOR}|${GUIDE_TITLE}>`;
  const whatToDo = section(`What to do: ${guide}.`);
  const result = outcome(run);
  if (result === "did-not-complete" || counts === null) {
    const title = "Scratch environment sweep did not complete";
    const why = noResult(run);
    return message("alert", `:rotating_light: ${title} in ${repo}: ${why}.`, [
      header(`:rotating_light: ${title}: ${context.repo}`),
      section(
        `:x: *The sweep did not run to the end*: ${why}. There is no result, which is not a ` +
          "clean one. Read the log and run the workflow again.",
      ),
      whatToDo,
      contextBlock(context),
    ]);
  }
  const { found, deleted, failed } = counts;
  switch (result) {
    case "could-not-delete": {
      const title = "Leftover scratch environments could not all be deleted";
      const counted = `${found} found, ${deleted} deleted, ${failed} still there`;
      return message("alert", `:rotating_light: ${title} in ${repo}: ${counted}.`, [
        header(`:rotating_light: ${title}: ${context.repo}`),
        section(
          `:x: *${counted}.* The job summary says what the API answered for each one still ` +
            "there.",
        ),
        whatToDo,
        contextBlock(context),
      ]);
    }
    case "found": {
      const line = `${leftovers(found)} found in ${repo}, none deleted`;
      return message("notice", `:information_source: ${line}.`, [
        section(
          `:information_source: *${line}*. This run only lists them, in its job summary. Once ` +
            "an admin sets the repository variable `SCRATCH_ENV_SWEEP` to `delete`, every " +
            "scheduled run deletes them, and so does a manual run with `delete` ticked.",
        ),
        whatToDo,
        contextBlock(context),
      ]);
    }
    case "deleted": {
      const line = `${leftovers(deleted)} deleted in ${repo}`;
      return message("plain", `:wastebasket: ${line}.`, [
        section(
          `:wastebasket: *${line}*. CI runs left them in the CI project. The job summary ` +
            "lists them; the warning of each run's delete step says why it failed.",
        ),
        whatToDo,
        contextBlock(context),
      ]);
    }
    case "none": {
      if (run.scheduled) {
        return null;
      }
      const line = `No leftover scratch environments in ${repo}`;
      const age = plural(OLDER_THAN_HOURS, "hour", "hours");
      return message("plain", `:white_check_mark: ${line}.`, [
        section(
          `:white_check_mark: *${line}*. The CI project holds no ${KEY_PREFIX} environment ` +
            `older than ${age}.`,
        ),
        section(`How the sweep works: ${guide}.`),
        contextBlock(context),
      ]);
    }
  }
}

/** The counts, when scratchenvs wrote all three; null when it wrote none. */
function readCounts(env: Env): SweepCounts | null {
  const found = optionalCount(env, "FOUND");
  const deleted = optionalCount(env, "DELETED");
  const failed = optionalCount(env, "FAILED");
  if (found === null && deleted === null && failed === null) {
    return null;
  }
  if (found === null || deleted === null || failed === null) {
    throw new InputError("FOUND, DELETED and FAILED are not all set.");
  }
  return { found, deleted, failed };
}

function readDeleting(env: Env): boolean | null {
  const mode = env["MODE"] ?? "";
  if (mode === "") {
    return null;
  }
  if (mode !== "delete" && mode !== "list") {
    throw new InputError(`MODE is "${mode}", not list or delete.`);
  }
  return mode === "delete";
}

export function readSweepRun(env: Env): SweepRun {
  return {
    context: runContext(env),
    scheduled: env["GITHUB_EVENT_NAME"] === "schedule",
    job: jobResult(env, "SWEEP_RESULT"),
    exit: optionalCount(env, "SWEEP_EXIT"),
    counts: readCounts(env),
    deleting: readDeleting(env),
  };
}

const WHAT: Readonly<Record<Level, string>> = {
  alert: "the sweep alert",
  notice: "the sweep notice",
  plain: "the sweep result",
};

function build(env: Env): Message | { readonly nothing: string } {
  const built = buildSweepMessage(readSweepRun(env));
  if (built === null) {
    return { nothing: "The scheduled sweep found no leftover, so nothing is posted." };
  }
  return {
    payload: built.payload,
    what: WHAT[built.level],
    secretName: SECRET_NAME,
    notConfigured:
      `${SECRET_NAME} is not set on this repository, so the scratch environment sweep's ` +
      "result was not posted. Add the secret to post it.",
  };
}

/** Builds the sweep message and posts it. Returns the exit code. */
export async function main(io: Io): Promise<number> {
  return runStep(io, async () => build(io.env));
}

if (import.meta.main) {
  process.exitCode = await main(processIo());
}

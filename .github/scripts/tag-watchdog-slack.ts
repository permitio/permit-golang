// Posts the tag watchdog's result on a push of a tag to the security channel, through slack.ts:
// the notify job of .github/workflows/tag-watchdog.yml runs
// `node .github/scripts/tag-watchdog-slack.ts` after the watchdog job, on a push of a tag v*,
// when that job did not pass, the run cancelled included. In ci.yml's run of the workflow the
// result is a part of security-slack.ts's message instead, and this script does not run.
//
// - Tags that the release rules did not publish: releasecheck exited 1. An alert that names
//   them and links what to do.
// - The check did not complete: releasecheck exited 2, as when it could not read or check the
//   tags, the releases, the runs or the attestations, or the job stopped before releasecheck
//   ended. An alert that says the tags were not checked, and why.
// - The watchdog passed: nothing is posted. The job's if: does not run the script then; this
//   keeps a run that does from posting a false alarm.
// Each message ends with the tag that was pushed, the commit and a link to the run.
//
// Input, through the environment:
// - PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL: the security channel's incoming webhook,
//   https://hooks.slack.com/services/... When it is not set, slack.ts's runStep fails the
//   step on the upstream repository, and skips the post with a notice on a fork.
// - WATCHDOG_RESULT: the watchdog job's result.
// - CHECK_EXIT: releasecheck's exit code; empty when the job stopped before it ended.
// - TAGS: the tags that releasecheck reported, separated by spaces.
// - GITHUB_SERVER_URL, GITHUB_REPOSITORY, GITHUB_RUN_ID, GITHUB_SHA and GITHUB_REF_NAME, the
//   tag that was pushed, come from the runner.
//
// Exit codes are runStep's (slack.ts): 0 posted, nothing to post, or no webhook on a fork (a
// notice); 1 Slack did not take the message, the webhook secret is not a Slack webhook, or it
// is not set on the upstream repository; 2 an input is missing or invalid, or the message is
// not valid Block Kit. On 1 or 2 the job's last step posts that the run failed, without this
// script.

import {
  type Block,
  codeSpan,
  ended,
  type Env,
  escapeMrkdwn,
  header,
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

export const SECRET_NAME = "PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL";
const MAX_TAGS = 10;
const GUIDE_ANCHOR = "tags-created-by-hand";
const GUIDE_TITLE = "Tags created by hand";

export interface WatchdogRun {
  readonly context: RunContext;
  readonly job: JobResult;
  /** releasecheck's exit code; null when the job stopped before it ended. */
  readonly exit: number | null;
  readonly tags: readonly string[];
}

/** The pushed tag, the commit and the run, as the closing line of every message. */
function tagContextBlock(context: RunContext): Block {
  return {
    type: "context",
    elements: [
      {
        type: "mrkdwn",
        text:
          `Tag ${codeSpan(context.branch)} · ` +
          `Commit <${context.commitUrl}|${context.sha.slice(0, 7)}> · ` +
          `<${context.runUrl}|View the run>`,
      },
    ],
  };
}

/** Why the tags were not checked. */
function notChecked(run: WatchdogRun): string {
  if (run.exit === 2) {
    return (
      "releasecheck could not read or check the tags, the releases, the runs or the " +
      "attestations"
    );
  }
  if (run.job === "skipped") {
    return "the watchdog job did not run";
  }
  if (run.exit === null) {
    return `the watchdog job ${ended(run.job)} before releasecheck ended`;
  }
  return `releasecheck exited ${run.exit}, and the watchdog job ${ended(run.job)}`;
}

/**
 * The alert for a watchdog that did not pass: the tags that the release rules did not publish,
 * or why the tags were not checked; null when it passed.
 */
export function buildWatchdogMessage(run: WatchdogRun): SlackPayload | null {
  const { context } = run;
  const repo = escapeMrkdwn(context.repo);
  const guide = `<${context.repoUrl}/blob/master/CONTRIBUTING.md#${GUIDE_ANCHOR}|${GUIDE_TITLE}>`;
  let text: string;
  let blocks: Block[];
  if (run.exit === 1) {
    const found = run.tags.length === 0 ? "a tag" : plural(run.tags.length, "tag", "tags");
    const shown = run.tags.slice(0, MAX_TAGS).map((tag) => codeSpan(tag, 60));
    const more = run.tags.length - shown.length;
    const named =
      shown.length === 0 ? "" : `: ${shown.join(", ")}${more > 0 ? ` and ${more} more` : ""}`;
    text =
      `:rotating_light: Security alert: ${repo} has ${found} that the release rules did not ` +
      "publish.";
    blocks = [
      header(
        ":rotating_light: Security alert: a tag that the release rules did not publish in " +
          context.repo,
      ),
      section(
        `:x: *The tag watchdog found ${found} that the release rules did not publish*${named}. ` +
          "The run's log says why for each one.",
      ),
      section(`What to do: ${guide}.`),
    ];
  } else if (run.job === "success") {
    return null;
  } else {
    const why = notChecked(run);
    text = `:rotating_light: Security alert: the tag watchdog of ${repo} did not complete: ${why}.`;
    blocks = [
      header(
        `:rotating_light: Security alert: the tag watchdog did not complete in ${context.repo}`,
      ),
      section(
        `:x: *The tags were not checked*: ${why}. There is no result, which is not a clean ` +
          "one. Read the log, then run CI by hand in the mode `security`, which checks every " +
          "tag from `master`.",
      ),
      section(`How the watchdog works: ${guide}.`),
    ];
  }
  return {
    text,
    blocks: [...blocks, tagContextBlock(context)],
    unfurl_links: false,
    unfurl_media: false,
  };
}

export function readWatchdogRun(env: Env): WatchdogRun {
  return {
    context: runContext(env),
    job: jobResult(env, "WATCHDOG_RESULT"),
    exit: optionalCount(env, "CHECK_EXIT"),
    tags: (env["TAGS"] ?? "").split(/\s+/).filter((tag) => tag !== ""),
  };
}

function build(env: Env): Message | { readonly nothing: string } {
  const payload = buildWatchdogMessage(readWatchdogRun(env));
  if (payload === null) {
    return { nothing: "The tag watchdog passed, so nothing is posted." };
  }
  return {
    payload,
    what: "the tag watchdog alert",
    secretName: SECRET_NAME,
    notConfigured:
      `${SECRET_NAME} is not set on this repository, so the tag watchdog's result was not ` +
      "posted. Add the secret to post it.",
  };
}

/** Builds the tag watchdog's alert and posts it. Returns the exit code. */
export async function main(io: Io): Promise<number> {
  return runStep(io, async () => build(io.env));
}

if (import.meta.main) {
  process.exitCode = await main(processIo());
}

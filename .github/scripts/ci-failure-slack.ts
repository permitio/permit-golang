// Posts that CI did not pass on a push to master to the R&D channel, through slack.ts: the
// notify-gate-failure job of ci.yml runs `node .github/scripts/ci-failure-slack.ts` after the
// CI job, whatever its result, the run cancelled included, on a push to master only.
//
// - CI failed, was cancelled or did not run: an alert that says which, in words (ended() in
//   slack.ts), and links the run, whose CI job names each job that did not pass.
// - CI passed: nothing is posted. The job's if: does not run the script then; this keeps a
//   run that does from posting a false alarm.
// Every message ends with the branch, the commit and a link to the run.
//
// Input, through the environment:
// - PERMITIO_RND_SLACK_WEBHOOK_URL: the R&D channel's incoming webhook,
//   https://hooks.slack.com/services/... When it is not set, slack.ts's runStep fails the
//   step on the upstream repository, and skips the post with a notice on a fork.
// - CI_RESULT: the CI job's result.
// - GITHUB_SERVER_URL, GITHUB_REPOSITORY, GITHUB_RUN_ID, GITHUB_SHA and GITHUB_REF_NAME come
//   from the runner.
//
// Exit codes are runStep's (slack.ts): 0 posted, nothing to post, or no webhook on a fork (a
// notice); 1 Slack did not take the message, the webhook secret is not a Slack webhook, or it
// is not set on the upstream repository; 2 an input is missing or invalid, or the message is
// not valid Block Kit. On 1 or 2 the job's last step posts that the run failed, without this
// script.

import {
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
  type RunContext,
  runContext,
  runStep,
  section,
  type SlackPayload,
} from "./slack.ts";

export const SECRET_NAME = "PERMITIO_RND_SLACK_WEBHOOK_URL";

export interface CiRun {
  readonly context: RunContext;
  readonly ci: JobResult;
}

/** Why the branch has no passing CI, after the sentence that says how CI ended. */
const WHY: Readonly<Record<Exclude<JobResult, "success">, string>> = {
  failure: "A job that CI needs did not pass; the CI job of the run names each one.",
  cancelled: "The run was cancelled before CI finished, so this commit has no result.",
  skipped: "CI did not run, so this commit has no result.",
};

/** The alert for a CI that did not pass; null when CI passed, which needs no alert. */
export function buildCiFailureMessage(run: CiRun): SlackPayload | null {
  const { context, ci } = run;
  if (ci === "success") {
    return null;
  }
  const repo = escapeMrkdwn(context.repo);
  const branch = escapeMrkdwn(context.branch);
  return {
    text: `:rotating_light: ${repo}: CI ${ended(ci)} on ${branch}.`,
    blocks: [
      header(`:rotating_light: CI ${ended(ci)}: ${context.repo}`),
      section(`:x: *CI ${ended(ci)} on a push to ${branch}.* ${WHY[ci]}`),
      contextBlock(context),
    ],
    unfurl_links: false,
    unfurl_media: false,
  };
}

export function readCiRun(env: Env): CiRun {
  return { context: runContext(env), ci: jobResult(env, "CI_RESULT") };
}

function build(env: Env): Message | { readonly nothing: string } {
  const payload = buildCiFailureMessage(readCiRun(env));
  if (payload === null) {
    return { nothing: "CI passed, so nothing is posted." };
  }
  return {
    payload,
    what: "the CI alert",
    secretName: SECRET_NAME,
    notConfigured:
      `${SECRET_NAME} is not set on this repository, so Slack was not told that CI did not ` +
      "pass. Add the secret to post it.",
  };
}

/** Builds the CI alert and posts it. Returns the exit code. */
export async function main(io: Io): Promise<number> {
  return runStep(io, async () => build(io.env));
}

if (import.meta.main) {
  process.exitCode = await main(processIo());
}

// Posts the result of release.yml to the R&D channel, through slack.ts: its notify job runs
// `node .github/scripts/release-slack.ts` once every other job has ended, whatever their
// results, the run cancelled included. No job needs the notify job, so it cannot stop a release.
//
// - Every job passed: the draft of the version is ready and an admin publishes it, with a link to
//   the releases page. release-verify-slack.ts announces the release once it is published.
// - Otherwise: that the release failed, which jobs failed or were cancelled, and how each job
//   ended, :x: for each one that failed, was cancelled or did not run.
// gates is advisory: a failed gates alone is no failure, as coverage decides from CI and the e2e
// job whether the release goes on, so it is marked :warning: and "(advisory)", and the draft of a
// release whose other jobs passed is ready. The tag is the workflow's input: only a v2 release
// tag, checked as release-github.sh checks it, is shown as it is and goes into a header. Any
// other, which validate refused, is shown as code only. Every message ends with the branch, the
// commit and a link to the run.
//
// Input, through the environment:
// - PERMITIO_RND_SLACK_WEBHOOK_URL: the R&D channel's incoming webhook,
//   https://hooks.slack.com/services/... When it is not set, slack.ts's runStep fails the step on
//   the upstream repository, and skips the post with a notice on a fork.
// - VALIDATE_RESULT, GATES_RESULT, COVERAGE_RESULT and DRAFT_RESULT: the result of each job
//   before this one.
// - TAG: the tag to release, the workflow's input version.
// - GITHUB_SERVER_URL, GITHUB_REPOSITORY, GITHUB_RUN_ID, GITHUB_SHA and GITHUB_REF_NAME come from
//   the runner.
//
// Exit codes are runStep's (slack.ts): 0 posted, or no webhook on a fork (a notice); 1 Slack did
// not take the message, the webhook secret is not a Slack webhook, or it is not set on the
// upstream repository; 2 an input is missing or invalid, such as a tag that is not a release tag
// when every job passed, or the message is not valid Block Kit. On 1 or 2 the job's last step
// posts that the run failed, without this script.

import {
  codeSpan,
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
  processIo,
  required,
  type RunContext,
  runContext,
  runStep,
  section,
  type SlackPayload,
} from "./slack.ts";

export const SECRET_NAME = "PERMITIO_RND_SLACK_WEBHOOK_URL";

// A v2 release tag, as release-github.sh and releasecheck check it: v2.<minor>.<patch>, or a
// release candidate, v2.<minor>.<patch>-rc.<n>, with no leading zero.
export const TAG = /^v2\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)(?<candidate>-rc\.[1-9]\d*)?$/;

/**
 * The jobs before notify in release.yml, in the order of the run, as its page names them. An
 * advisory job's failure alone does not stop the release.
 */
export const RELEASE_JOBS = [
  { variable: "VALIDATE_RESULT", name: "validate", advisory: false },
  { variable: "GATES_RESULT", name: "gates", advisory: true },
  { variable: "COVERAGE_RESULT", name: "coverage", advisory: false },
  { variable: "DRAFT_RESULT", name: "draft", advisory: false },
] as const;

export interface JobOutcome {
  readonly name: string;
  readonly result: JobResult;
  readonly advisory: boolean;
}

export interface ReleaseRun {
  readonly context: RunContext;
  /** The workflow's input, as given: a release tag only when validate took it. */
  readonly tag: string;
  readonly jobs: readonly JobOutcome[];
}

/** Whether the draft is ready: every job that is not advisory passed. */
export function drafted(run: ReleaseRun): boolean {
  return run.jobs.every((job) => job.advisory || job.result === "success");
}

/** The tag in mrkdwn: as it is when it is a release tag, which has no special character. */
export function tagText(tag: string): string {
  return TAG.test(tag) ? tag : codeSpan(tag);
}

/**
 * That the draft of a run whose every job passed waits for an admin. Throws an InputError when
 * the tag is not a release tag, which validate would have refused.
 */
export function buildDraftPayload(run: ReleaseRun): SlackPayload {
  const { context, tag } = run;
  if (!TAG.test(tag)) {
    throw new InputError(
      "TAG is not a v2 release tag, such as v2.1.0 or v2.1.0-rc.1, although every job passed.",
    );
  }
  const repo = escapeMrkdwn(context.repo);
  return {
    text: `:memo: The draft of ${repo} ${tag} is ready: an admin publishes it.`,
    blocks: [
      section(
        `:memo: *The draft of ${repo} ${tag} is ready*: an admin reads it on the ` +
          `<${context.repoUrl}/releases|releases page> and presses Publish release.`,
      ),
      section(
        "Publishing creates the tag. The published version is then checked, and announced here.",
      ),
      contextBlock(context),
    ],
    unfurl_links: false,
    unfurl_media: false,
  };
}

/** A job's line in the list of jobs: :x: for a job that did not pass, unless it is advisory. */
function jobLine(job: JobOutcome): string {
  if (job.result === "success") {
    return `:white_check_mark: ${job.name}`;
  }
  return job.advisory
    ? `:warning: ${job.name} ${ended(job.result)} (advisory)`
    : `:x: ${job.name} ${ended(job.result)}`;
}

/** The names, as a list in words: "a", "a and b", "a, b and c". */
function listed(names: readonly string[]): string {
  if (names.length < 2) {
    return names.join("");
  }
  return `${names.slice(0, -1).join(", ")} and ${names.at(-1) ?? ""}`;
}

/** What stopped the release: each job that failed or was cancelled, or those that did not run. */
function why(run: ReleaseRun): string {
  const stopped = run.jobs.filter((job) => job.result === "failure" || job.result === "cancelled");
  if (stopped.length > 0) {
    return stopped.map((job) => `${job.name} ${ended(job.result)}`).join("; ");
  }
  const notRun = run.jobs.filter((job) => !job.advisory && job.result === "skipped");
  return `${listed(notRun.map((job) => job.name))} did not run`;
}

/** The alert for a release that did not complete: the tag, what stopped it, and each job's end. */
export function buildFailurePayload(run: ReleaseRun): SlackPayload {
  const { context, tag } = run;
  const repo = escapeMrkdwn(context.repo);
  const version = tagText(tag);
  const reason = why(run);
  const draft = run.jobs.find((job) => job.name === "draft");
  const left =
    draft?.result === "skipped"
      ? ""
      : " A draft that the run left stays a draft, which only maintainers see: delete it " +
        "before you run the workflow again.";
  return {
    text: `:x: Release failed: ${repo} ${version}: ${reason}.`,
    blocks: [
      header(`:x: Release failed: ${context.repo}${TAG.test(tag) ? ` ${tag}` : ""}`),
      section(`*The release of ${version} failed*: ${reason}. The run's log says why.${left}`),
      section(`*Jobs*\n${run.jobs.map(jobLine).join("\n")}`),
      contextBlock(context),
    ],
    unfurl_links: false,
    unfurl_media: false,
  };
}

export function readReleaseRun(env: Env): ReleaseRun {
  return {
    context: runContext(env),
    tag: required(env, "TAG"),
    jobs: RELEASE_JOBS.map((job) => ({
      name: job.name,
      result: jobResult(env, job.variable),
      advisory: job.advisory,
    })),
  };
}

/** That the draft is ready, or the alert that the release failed. */
function build(env: Env): Message {
  const run = readReleaseRun(env);
  const common = {
    secretName: SECRET_NAME,
    notConfigured:
      `${SECRET_NAME} is not set on this repository, so the release's result was not posted. ` +
      "Add the secret to post it.",
  };
  if (drafted(run)) {
    return { ...common, payload: buildDraftPayload(run), what: "that the draft is ready" };
  }
  return { ...common, payload: buildFailurePayload(run), what: "that the release failed" };
}

/** Builds the message and posts it. Returns the exit code. */
export async function main(io: Io): Promise<number> {
  return runStep(io, async () => build(io.env));
}

if (import.meta.main) {
  process.exitCode = await main(processIo());
}

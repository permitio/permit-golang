// Posts the result of release.yml to the R&D channel, through slack.ts: its notify job runs
// `node .github/scripts/release-slack.ts` once every other job has ended, whatever their
// results, the run cancelled included, after an admin published a v2 release. No job needs the
// notify job, so it cannot stop a release.
//
// - Every job passed: an announcement with the tag, the release and its link, the module's page
//   on pkg.go.dev, and whether it is the Latest release or a release candidate.
// - Otherwise: that the version is published but its release failed, which jobs failed or were
//   cancelled, how each job ended, :x: for each one that failed, was cancelled or did not run,
//   and what to do, from publish's output: the version did not verify (release-verify.sh's exit
//   1), and must be retracted in the next patch release; its check did not run (exit 2), and
//   publish is run again; or the version is not signed.
// gates is advisory: a failed gates alone is no failure, as coverage decides from CI and the e2e
// job whether the release goes on, so it is marked :warning: and "(advisory)", and a release
// whose other jobs passed is announced. Only a v2 release tag, checked as releasecheck checks it,
// is shown as it is and goes into a header or a link. Any other, which validate refused, is shown
// as code only. Every message ends with the tag, the commit and a link to the run.
//
// Input, through the environment:
// - PERMITIO_RND_SLACK_WEBHOOK_URL: the R&D channel's incoming webhook,
//   https://hooks.slack.com/services/... When it is not set, slack.ts's runStep fails the step on
//   the upstream repository, and skips the post with a notice on a fork.
// - VALIDATE_RESULT, GATES_RESULT, COVERAGE_RESULT and PUBLISH_RESULT: the result of each job
//   before this one.
// - VERIFY_EXIT: release-verify.sh's exit code, publish's output code; empty when publish stopped
//   before it ran, or did not run.
// - LATEST_TAG: the tag of the repository's Latest release; empty when it could not be read.
// - GITHUB_SERVER_URL, GITHUB_REPOSITORY, GITHUB_RUN_ID, GITHUB_SHA and GITHUB_REF_NAME, the
//   release's tag, come from the runner.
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
  mrkdwn,
  optionalCount,
  processIo,
  type RunContext,
  runContext,
  runStep,
  section,
  type SlackPayload,
} from "./slack.ts";

export const SECRET_NAME = "PERMITIO_RND_SLACK_WEBHOOK_URL";
/** The module that a release publishes, as go.mod names it. */
const MODULE = "github.com/permitio/permit-golang/v2";
const PKG_GO_DEV = "https://pkg.go.dev";

// A v2 release tag, as releasecheck checks it: v2.<minor>.<patch>, or a release candidate,
// v2.<minor>.<patch>-rc.<n>, with no leading zero.
const TAG = /^v2\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)(?<candidate>-rc\.[1-9]\d*)?$/;

/**
 * The jobs before notify in release.yml, in the order of the run, as its page names them. An
 * advisory job's failure alone does not stop the release.
 */
export const RELEASE_JOBS = [
  { variable: "VALIDATE_RESULT", name: "validate", advisory: false },
  { variable: "GATES_RESULT", name: "gates", advisory: true },
  { variable: "COVERAGE_RESULT", name: "coverage", advisory: false },
  { variable: "PUBLISH_RESULT", name: "publish", advisory: false },
] as const;

export interface JobOutcome {
  readonly name: string;
  readonly result: JobResult;
  readonly advisory: boolean;
}

export interface ReleaseRun {
  /** The run, whose ref is the release's tag. */
  readonly context: RunContext;
  readonly jobs: readonly JobOutcome[];
  /** release-verify.sh's exit code; null when publish gave none. */
  readonly exit: number | null;
  /** Whether it is the repository's Latest release; null when that could not be read. */
  readonly latest: boolean | null;
}

/** The release's name as a link to it. */
function releaseField(context: RunContext, tag: string) {
  return mrkdwn(`*Release*\n<${context.repoUrl}/releases/tag/${tag}|${tag}>`);
}

/** Which release it is: a release candidate, or a version that GitHub marks as Latest or not. */
function kind(candidate: boolean, latest: boolean | null): string {
  if (candidate) {
    return latest === true
      ? "a release candidate, but GitHub marks it as the Latest release"
      : "a release candidate";
  }
  if (latest === null) {
    return "whether it is the Latest release could not be read";
  }
  return latest ? "the Latest release" : "not marked as the Latest release";
}

/**
 * The announcement of a release whose every job passed. Throws an InputError when the tag is not
 * a release tag, which validate would have refused.
 */
export function buildReleasePayload({ context, latest }: ReleaseRun): SlackPayload {
  const tag = context.branch;
  const match = TAG.exec(tag);
  if (match === null) {
    throw new InputError(
      "GITHUB_REF_NAME is not a v2 release tag, such as v2.1.0 or v2.1.0-rc.1, although every " +
        "job passed.",
    );
  }
  const repo = escapeMrkdwn(context.repo);
  const what = kind(match.groups?.["candidate"] !== undefined, latest);
  return {
    text: `:rocket: ${repo} ${tag} is released: ${what}.`,
    blocks: [
      section(`:rocket: *${repo} ${tag} is released*: ${what}.`),
      section(
        "The module proxy serves the zip built from the tag's commit, sum.golang.org has its " +
          "hash, and its build provenance and SBOM are signed.",
      ),
      {
        type: "section",
        fields: [
          releaseField(context, tag),
          mrkdwn(`*Go module*\n<${PKG_GO_DEV}/${MODULE}@${tag}|${MODULE}@${tag}>`),
        ],
      },
      contextBlock(context, "Tag"),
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

/** What stopped the release: each job that failed or was cancelled, or that no job ran. */
function why(run: ReleaseRun): string {
  const stopped = run.jobs.filter((job) => job.result === "failure" || job.result === "cancelled");
  return stopped.length === 0
    ? "no job ran"
    : stopped.map((job) => `${job.name} ${ended(job.result)}`).join("; ");
}

/** What to do about a version that is public, and whose release did not complete. */
function advice(exit: number | null): string {
  if (exit === 1) {
    return (
      "The version did not verify, and a published version cannot change: retract it in the " +
      "next patch release, as Releases in CONTRIBUTING.md says."
    );
  }
  if (exit !== null && exit !== 0) {
    return (
      `The check of the version did not run (exit ${exit}), which says nothing of the version: ` +
      "run the publish job again."
    );
  }
  return (
    "The version is public, but its release is not signed. The run's log says why: run the " +
    "failed jobs again, or withdraw the version, as Releases in CONTRIBUTING.md says."
  );
}

/** The alert for a published version whose release failed: what stopped it, and what to do. */
export function buildFailurePayload(run: ReleaseRun): SlackPayload {
  const { context } = run;
  const tag = context.branch;
  const repo = escapeMrkdwn(context.repo);
  const isRelease = TAG.test(tag);
  const version = isRelease ? tag : codeSpan(tag);
  const reason = why(run);
  return {
    text: `:x: Release failed: ${repo} ${version}: ${reason}.`,
    blocks: [
      header(`:x: Release failed: ${context.repo}${isRelease ? ` ${tag}` : ""}`),
      section(`*${version} is published, but its release failed*: ${reason}. ${advice(run.exit)}`),
      {
        type: "section",
        fields: [
          ...(isRelease ? [releaseField(context, tag)] : []),
          mrkdwn(`*Jobs*\n${run.jobs.map(jobLine).join("\n")}`),
        ],
      },
      contextBlock(context, "Tag"),
    ],
    unfurl_links: false,
    unfurl_media: false,
  };
}

export function readReleaseRun(env: Env): ReleaseRun {
  const context = runContext(env);
  const latestTag = env["LATEST_TAG"] ?? "";
  return {
    context,
    jobs: RELEASE_JOBS.map((job) => ({
      name: job.name,
      result: jobResult(env, job.variable),
      advisory: job.advisory,
    })),
    exit: optionalCount(env, "VERIFY_EXIT"),
    latest: latestTag === "" ? null : latestTag === context.branch,
  };
}

/** The announcement when every job that is not advisory passed; the alert otherwise. */
function build(env: Env): Message {
  const run = readReleaseRun(env);
  const common = {
    secretName: SECRET_NAME,
    notConfigured:
      `${SECRET_NAME} is not set on this repository, so the release's result was not posted. ` +
      "Add the secret to post it.",
  };
  if (run.jobs.every((job) => job.advisory || job.result === "success")) {
    return { ...common, payload: buildReleasePayload(run), what: "the release announcement" };
  }
  return { ...common, payload: buildFailurePayload(run), what: "that the release failed" };
}

/** Builds the announcement or the alert and posts it. Returns the exit code. */
export async function main(io: Io): Promise<number> {
  return runStep(io, async () => build(io.env));
}

if (import.meta.main) {
  process.exitCode = await main(processIo());
}

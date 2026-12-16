// Posts a release's result to the R&D channel, through slack.ts: the notify job of release.yml
// runs `node .github/scripts/release-slack.ts` once every other job has ended, whatever their
// results, the run cancelled included. No job needs the notify job, so it cannot stop a release.
//
// - Every job passed: an announcement with the tag; the release, which release-github.sh titles
//   with the tag, and its link; the module's page on pkg.go.dev; and its kind: the Latest
//   release, or a release candidate, a pre-release that is never the Latest release.
// - Otherwise: that the release failed, which jobs failed or were cancelled, and how each job
//   ended, :x: for each one that failed, was cancelled or did not run. When publish passed and
//   verify did not, it says why in words, from verify's outputs: the version did not verify
//   (release-verify.sh's exit 1), and must be retracted in the next patch release; its check did
//   not run (exit 2), and verify is run again; or the attestations of its zip did not verify.
// gates is advisory: a failed gates alone is no failure, as coverage decides from CI and the e2e
// job whether the release goes on, so it is marked :warning: and "(advisory)", and a release
// whose other jobs passed is announced. The tag is the workflow's input: only a v2 release tag,
// checked as release-github.sh checks it, is shown as it is and goes into a header or a link.
// Any other, which validate refused, is shown as code only. Every message ends with the branch,
// the commit and a link to the run.
//
// Input, through the environment:
// - PERMITIO_RND_SLACK_WEBHOOK_URL: the R&D channel's incoming webhook,
//   https://hooks.slack.com/services/... When it is not set, slack.ts's runStep fails the step on
//   the upstream repository, and skips the post with a notice on a fork.
// - VALIDATE_RESULT, GATES_RESULT, COVERAGE_RESULT, DRAFT_RESULT, PUBLISH_RESULT and
//   VERIFY_RESULT: the result of each job before this one.
// - VERIFY_EXIT: release-verify.sh's exit code, verify's output code; empty when verify stopped
//   before it ran, or did not run.
// - ATTEST_OUTCOME: the outcome of verify's step that verifies the attestations of the zip, its
//   output attest; empty when the job gave none.
// - TAG: the tag to publish, the workflow's input version.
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
  type MrkdwnText,
  optionalCount,
  processIo,
  required,
  type RunContext,
  runContext,
  runStep,
  section,
  type SlackPayload,
  stepOutcome,
} from "./slack.ts";

export const SECRET_NAME = "PERMITIO_RND_SLACK_WEBHOOK_URL";
/** The module that a release publishes, as go.mod names it. */
export const MODULE = "github.com/permitio/permit-golang/v2";
const PKG_GO_DEV = "https://pkg.go.dev";

// A v2 release tag, as release-github.sh and releasecheck check it: v2.<minor>.<patch>, or a
// release candidate, v2.<minor>.<patch>-rc.<n>, with no leading zero.
const TAG = /^v2\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)(?<candidate>-rc\.[1-9]\d*)?$/;

/**
 * The jobs before notify in release.yml, in the order of the run, as its page names them. An
 * advisory job's failure alone does not stop the release.
 */
export const RELEASE_JOBS = [
  { variable: "VALIDATE_RESULT", name: "validate", advisory: false },
  { variable: "GATES_RESULT", name: "gates", advisory: true },
  { variable: "COVERAGE_RESULT", name: "coverage", advisory: false },
  { variable: "DRAFT_RESULT", name: "draft", advisory: false },
  { variable: "PUBLISH_RESULT", name: "publish", advisory: false },
  { variable: "VERIFY_RESULT", name: "verify", advisory: false },
] as const;

export interface JobOutcome {
  readonly name: string;
  readonly result: JobResult;
  readonly advisory: boolean;
}

/** How verify's two checks ended, from its outputs. */
export interface Verification {
  /** release-verify.sh's exit code; null when verify gave none. */
  readonly exit: number | null;
  /** The outcome of the check of the zip's attestations; null when verify gave none. */
  readonly attestations: JobResult | null;
}

export interface ReleaseRun {
  readonly context: RunContext;
  /** The workflow's input, as given: a release tag only when validate took it. */
  readonly tag: string;
  readonly jobs: readonly JobOutcome[];
  readonly verification: Verification;
}

/** Whether the release went out: every job that is not advisory passed. */
export function released(run: ReleaseRun): boolean {
  return run.jobs.every((job) => job.advisory || job.result === "success");
}

/** The tag in mrkdwn: as it is when it is a release tag, which has no special character. */
function tagText(tag: string): string {
  return TAG.test(tag) ? tag : codeSpan(tag);
}

function resultOf(run: ReleaseRun, name: string): JobResult {
  return run.jobs.find((job) => job.name === name)?.result ?? "skipped";
}

function releaseUrl(context: RunContext, tag: string): string {
  return `${context.repoUrl}/releases/tag/${tag}`;
}

/**
 * The announcement of a release whose every job passed. Throws an InputError when the tag is not
 * a release tag, which validate would have refused.
 */
export function buildReleasePayload(run: ReleaseRun): SlackPayload {
  const { context, tag } = run;
  const match = TAG.exec(tag);
  if (match === null) {
    throw new InputError(
      "TAG is not a v2 release tag, such as v2.1.0 or v2.1.0-rc.1, although every job passed.",
    );
  }
  const repo = escapeMrkdwn(context.repo);
  const pkgUrl = `${PKG_GO_DEV}/${MODULE}@${tag}`;
  const kind =
    match.groups?.["candidate"] === undefined
      ? "the Latest release"
      : "a release candidate, a pre-release that is never the Latest release";
  return {
    text: `:rocket: ${repo} ${tag} is released: ${kind}.`,
    blocks: [
      section(`:rocket: *${repo} ${tag} is released*: ${kind}.`),
      section(
        "The module proxy serves the zip built from the tagged commit, sum.golang.org has its " +
          "hash, and the zip's provenance and SBOM attestations verify.",
      ),
      {
        type: "section",
        fields: [
          { type: "mrkdwn", text: `*Release*\n<${releaseUrl(context, tag)}|${tag}>` },
          { type: "mrkdwn", text: `*Go module*\n<${pkgUrl}|${MODULE}@${tag}>` },
        ],
      },
      contextBlock(context),
    ],
    unfurl_links: false,
    unfurl_media: false,
  };
}

/** Why verify did not pass once publish did, in words that follow its headline. */
function verifyWords(verification: Verification): string {
  const { exit, attestations } = verification;
  const rerun = "which says nothing of the version: run the verify job again.";
  if (exit === 1) {
    return (
      "the version did not verify, and a published version cannot change: retract it in the " +
      "next patch release, as Releases in CONTRIBUTING.md says."
    );
  }
  if (exit !== null && exit !== 0) {
    return `its check did not run (exit ${exit}), ${rerun}`;
  }
  if (exit === null) {
    return `it stopped before it checked the version, ${rerun}`;
  }
  if (attestations !== "success") {
    return (
      `the version verifies, but the check of its zip's attestations ` +
      `${ended(attestations ?? "skipped")}: the verify job's log says why.`
    );
  }
  return "both of its checks passed, but the job did not: the verify job's log says why.";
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
  const stopped = run.jobs.filter(
    (job) => job.result === "failure" || job.result === "cancelled",
  );
  if (stopped.length > 0) {
    return stopped.map((job) => `${job.name} ${ended(job.result)}`).join("; ");
  }
  const notRun = run.jobs.filter((job) => !job.advisory && job.result === "skipped");
  return `${listed(notRun.map((job) => job.name))} did not run`;
}

/**
 * The alert for a release that did not complete: the tag, what stopped it, why in words when
 * verify did not pass after publish, and how each job ended.
 */
export function buildFailurePayload(run: ReleaseRun): SlackPayload {
  const { context, tag } = run;
  const repo = escapeMrkdwn(context.repo);
  const version = tagText(tag);
  const reason = why(run);
  const verify = resultOf(run, "verify");
  const published = resultOf(run, "publish") === "success";
  const draft =
    resultOf(run, "draft") === "skipped"
      ? ""
      : " A draft that the run left stays a draft, which only maintainers see: delete it " +
        "before you run the workflow again.";
  const headline =
    published && verify !== "success"
      ? `*${version} is published, but verify ${ended(verify)}*: ` +
        verifyWords(run.verification)
      : `*The release of ${version} failed*: ${reason}. The run's log says why.${draft}`;
  const jobs = `*Jobs*\n${run.jobs.map(jobLine).join("\n")}`;
  const fields: MrkdwnText[] = [{ type: "mrkdwn", text: jobs }];
  if (published && TAG.test(tag)) {
    fields.unshift({ type: "mrkdwn", text: `*Release*\n<${releaseUrl(context, tag)}|${tag}>` });
  }
  return {
    text: `:x: Release failed: ${repo} ${version}: ${reason}.`,
    blocks: [
      header(`:x: Release failed: ${context.repo}${TAG.test(tag) ? ` ${tag}` : ""}`),
      section(headline),
      { type: "section", fields },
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
    verification: {
      exit: optionalCount(env, "VERIFY_EXIT"),
      attestations: stepOutcome(env, "ATTEST_OUTCOME"),
    },
  };
}

/** The announcement when the release went out; the alert that it failed otherwise. */
function build(env: Env): Message {
  const run = readReleaseRun(env);
  const common = {
    secretName: SECRET_NAME,
    notConfigured:
      `${SECRET_NAME} is not set on this repository, so the release's result was not posted. ` +
      "Add the secret to post it.",
  };
  if (released(run)) {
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

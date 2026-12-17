// Posts the result of release-verify.yml to the R&D channel, through slack.ts: its notify job runs
// `node .github/scripts/release-verify-slack.ts` once verify has ended, whatever its result, the
// run cancelled included, after an admin published a v2 release.
//
// - verify passed: an announcement with the tag; the release, which release-github.sh titles with
//   the tag, and its link; the module's page on pkg.go.dev; and its kind: the Latest release, or
//   a release candidate, a pre-release that is never the Latest release.
// - Otherwise: that the version is published but verify did not pass, and why in words, from
//   verify's outputs: the attestations of its zip did not verify; the version did not verify
//   (release-verify.sh's exit 1), and must be retracted in the next patch release; or its check
//   did not run (exit 2), and verify is run again.
// Only a v2 release tag, checked as release-github.sh checks it, is shown as it is and goes into
// a header or a link. Any other is shown as code only. Every message ends with the tag, the commit
// and a link to the run.
//
// Input, through the environment:
// - PERMITIO_RND_SLACK_WEBHOOK_URL: the R&D channel's incoming webhook,
//   https://hooks.slack.com/services/... When it is not set, slack.ts's runStep fails the step on
//   the upstream repository, and skips the post with a notice on a fork.
// - VERIFY_RESULT: the result of the job verify.
// - VERIFY_EXIT: release-verify.sh's exit code, verify's output code; empty when verify stopped
//   before it ran, or did not run.
// - ATTEST_OUTCOME: the outcome of verify's step that verifies the attestations of the zip, its
//   output attest; empty when the job gave none.
// - GITHUB_SERVER_URL, GITHUB_REPOSITORY, GITHUB_RUN_ID, GITHUB_SHA and GITHUB_REF_NAME, the
//   release's tag, come from the runner.
//
// Exit codes are runStep's (slack.ts): 0 posted, or no webhook on a fork (a notice); 1 Slack did
// not take the message, the webhook secret is not a Slack webhook, or it is not set on the
// upstream repository; 2 an input is missing or invalid, such as a tag that is not a release tag
// when verify passed, or the message is not valid Block Kit. On 1 or 2 the job's last step posts
// that the run failed, without this script.

import { SECRET_NAME, TAG, tagText } from "./release-slack.ts";
import {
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
  stepOutcome,
} from "./slack.ts";

/** The module that a release publishes, as go.mod names it. */
export const MODULE = "github.com/permitio/permit-golang/v2";
const PKG_GO_DEV = "https://pkg.go.dev";

export interface VerifyRun {
  /** The run, whose ref is the release's tag. */
  readonly context: RunContext;
  readonly verify: JobResult;
  /** release-verify.sh's exit code; null when verify gave none. */
  readonly exit: number | null;
  /** The outcome of the check of the zip's attestations; null when verify gave none. */
  readonly attestations: JobResult | null;
}

/** The release's name as a link to it. */
function releaseField(context: RunContext, tag: string) {
  return mrkdwn(`*Release*\n<${context.repoUrl}/releases/tag/${tag}|${tag}>`);
}

/**
 * The announcement of a release that verifies. Throws an InputError when the tag is not a release
 * tag, of which release.yml drafts no release.
 */
export function buildReleasePayload({ context }: VerifyRun): SlackPayload {
  const tag = context.branch;
  const match = TAG.exec(tag);
  if (match === null) {
    throw new InputError(
      "GITHUB_REF_NAME is not a v2 release tag, such as v2.1.0 or v2.1.0-rc.1, although verify " +
        "passed.",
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
        fields: [releaseField(context, tag), mrkdwn(`*Go module*\n<${pkgUrl}|${MODULE}@${tag}>`)],
      },
      contextBlock(context, "Tag"),
    ],
    unfurl_links: false,
    unfurl_media: false,
  };
}

/** Why verify did not pass, in words that follow its headline. */
function verifyWords({ exit, attestations }: VerifyRun): string {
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
  if (exit === 0) {
    return "both of its checks passed, but the job did not: the verify job's log says why.";
  }
  if (attestations === "failure") {
    return (
      "the check of its zip's attestations failed, so the version was not checked: the verify " +
      "job's log says why."
    );
  }
  return `it stopped before it checked the version, ${rerun}`;
}

/** The alert for a published version that verify did not pass, with why. */
export function buildFailurePayload(run: VerifyRun): SlackPayload {
  const { context } = run;
  const tag = context.branch;
  const repo = escapeMrkdwn(context.repo);
  const version = tagText(tag);
  const failed = `verify ${ended(run.verify)}`;
  const isRelease = TAG.test(tag);
  return {
    text: `:x: Release failed: ${repo} ${version}: ${failed}.`,
    blocks: [
      header(`:x: Release failed: ${context.repo}${isRelease ? ` ${tag}` : ""}`),
      section(`*${version} is published, but ${failed}*: ${verifyWords(run)}`),
      ...(isRelease ? [{ type: "section" as const, fields: [releaseField(context, tag)] }] : []),
      contextBlock(context, "Tag"),
    ],
    unfurl_links: false,
    unfurl_media: false,
  };
}

export function readVerifyRun(env: Env): VerifyRun {
  return {
    context: runContext(env),
    verify: jobResult(env, "VERIFY_RESULT"),
    exit: optionalCount(env, "VERIFY_EXIT"),
    attestations: stepOutcome(env, "ATTEST_OUTCOME"),
  };
}

/** The announcement when the version verifies; the alert that it does not otherwise. */
function build(env: Env): Message {
  const run = readVerifyRun(env);
  const common = {
    secretName: SECRET_NAME,
    notConfigured:
      `${SECRET_NAME} is not set on this repository, so the release's result was not posted. ` +
      "Add the secret to post it.",
  };
  if (run.verify === "success") {
    return { ...common, payload: buildReleasePayload(run), what: "the release announcement" };
  }
  return { ...common, payload: buildFailurePayload(run), what: "that the release did not verify" };
}

/** Builds the announcement or the alert and posts it. Returns the exit code. */
export async function main(io: Io): Promise<number> {
  return runStep(io, async () => build(io.env));
}

if (import.meta.main) {
  process.exitCode = await main(processIo());
}

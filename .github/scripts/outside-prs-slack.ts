// Posts a pull request that someone outside the team opened to the support channel, through
// slack.ts: the notify job of .github/workflows/outside-prs.yml runs
// `node .github/scripts/outside-prs-slack.ts` when a pull request is opened.
//
// - The author is outside the team (isOutsideTeam): one line that links the author and the pull
//   request, then a link to the run.
// - The author is on the team: nothing is posted.
//
// The author writes the title, so the message shows it only through escapeMrkdwn, and this script
// never prints it, as the runner would run a workflow command in it.
//
// Input, through the environment:
// - PERMITIO_SUPPORT_GITHUB_SLACK_WEBHOOK_URL: the support channel's incoming webhook,
//   https://hooks.slack.com/services/... When it is not set, slack.ts's runStep skips the post
//   with a notice, as on every run of a pull request.
// - PR_NUMBER, PR_TITLE, PR_AUTHOR, a login, and PR_AUTHOR_ASSOCIATION, from the event.
// - PR_AUTHOR_PERMISSION: the author's access to the repository, admin, write, read or none
//   (pr-author-permission.sh); empty when it could not be read.
// - GITHUB_SERVER_URL, GITHUB_REPOSITORY, GITHUB_RUN_ID, GITHUB_SHA, GITHUB_REF_NAME and
//   GITHUB_EVENT_NAME come from the runner.
//
// Exit codes are runStep's (slack.ts): 0 posted, nothing to post, or no webhook (a notice); 1
// Slack did not take the message, or the webhook secret is not a Slack webhook; 2 an input is
// missing or invalid, or the message is not valid Block Kit. On 1 or 2 the job's last step posts
// that the run failed, without this script.

import {
  annotation,
  type Env,
  escapeMrkdwn,
  InputError,
  type Io,
  matching,
  type Message,
  mrkdwn,
  processIo,
  type RunContext,
  runContext,
  runStep,
  section,
  type SlackPayload,
} from "./slack.ts";

export const SECRET_NAME = "PERMITIO_SUPPORT_GITHUB_SLACK_WEBHOOK_URL";

// GitHub's limit for a title, so no title is cut.
const TITLE_MAX_CHARS = 256;

/** The access levels that the API gives: it gives maintain as write, and triage as read. */
const PERMISSIONS = ["admin", "write", "read", "none"] as const;
export type Permission = (typeof PERMISSIONS)[number];

const TEAM_PERMISSIONS: readonly Permission[] = ["admin", "write"];
const TEAM_ASSOCIATIONS: readonly string[] = ["OWNER", "MEMBER", "COLLABORATOR"];

export interface PullRequest {
  readonly number: string;
  readonly title: string;
  /** The author's login. */
  readonly author: string;
  /** GitHub's author_association: MEMBER, CONTRIBUTOR, NONE and so on. */
  readonly association: string;
  /** The author's access to the repository; null when it could not be read. */
  readonly permission: Permission | null;
}

/**
 * Whether the author is outside the team, which has write, maintain or admin access to the
 * repository. author_association decides only when the access could not be read, as it is less
 * exact: a member whose membership is private is a CONTRIBUTOR there, and someone who was only
 * given read access is a COLLABORATOR.
 */
export function isOutsideTeam({ association, permission }: PullRequest): boolean {
  return permission === null
    ? !TEAM_ASSOCIATIONS.includes(association)
    : !TEAM_PERMISSIONS.includes(permission);
}

function buildPayload(context: RunContext, pullRequest: PullRequest): SlackPayload {
  const { number } = pullRequest;
  const repo = escapeMrkdwn(context.repo);
  const author = escapeMrkdwn(pullRequest.author);
  const title = `#${number} ${escapeMrkdwn(pullRequest.title, TITLE_MAX_CHARS)}`.trim();
  return {
    text: `New pull request from ${author} in ${repo}: ${title}`,
    blocks: [
      section(
        `New pull request from <https://github.com/${pullRequest.author}|${author}> in ` +
          `*${repo}*: <${context.repoUrl}/pull/${number}|${title}>`,
      ),
      // Not contextBlock: the run's branch and commit are the default branch's, not the pull
      // request's.
      { type: "context", elements: [mrkdwn(`<${context.runUrl}|View the run>`)] },
    ],
    unfurl_links: false,
    unfurl_media: false,
  };
}

function readPermission(env: Env): Permission | null {
  const value = env["PR_AUTHOR_PERMISSION"] ?? "";
  if (value === "") {
    return null;
  }
  const permission = PERMISSIONS.find((known) => known === value);
  if (permission === undefined) {
    throw new InputError(`PR_AUTHOR_PERMISSION is not one of ${PERMISSIONS.join(", ")}.`);
  }
  return permission;
}

function readPullRequest(env: Env): PullRequest {
  return {
    number: matching(env, "PR_NUMBER", /^[1-9]\d*$/),
    title: env["PR_TITLE"] ?? "",
    author: matching(env, "PR_AUTHOR", /^[\w-]+$/),
    association: matching(env, "PR_AUTHOR_ASSOCIATION", /^[A-Z_]+$/),
    permission: readPermission(env),
  };
}

function build({ env, log }: Io): Message | { readonly nothing: string } {
  const context = runContext(env);
  const pullRequest = readPullRequest(env);
  const { number, author, association, permission } = pullRequest;
  if (permission === null) {
    log(
      annotation(
        "warning",
        "Author's access not read",
        `The access of ${author} to ${context.repo} could not be read, so author_association, ` +
          `${association}, decides whether #${number} comes from outside the team.`,
      ),
    );
  }
  if (!isOutsideTeam(pullRequest)) {
    return { nothing: `${author}, who opened #${number}, is on the team, so nothing is posted.` };
  }
  return {
    payload: buildPayload(context, pullRequest),
    what: `pull request #${number}`,
    secretName: SECRET_NAME,
    notConfigured:
      `${SECRET_NAME} is not set on this repository, so #${number} was not posted. Share the ` +
      "organization secret with the repository to post it.",
  };
}

/** Builds the message for an author outside the team and posts it. Returns the exit code. */
export async function main(io: Io): Promise<number> {
  return runStep(io, async () => build(io));
}

if (import.meta.main) {
  process.exitCode = await main(processIo());
}

// Tests for outside-prs-slack.ts: `node --test .github/scripts/outside-prs-slack.test.ts`.
import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { isOutsideTeam, main, type Permission, SECRET_NAME } from "./outside-prs-slack.ts";
import { type SlackPayload, validatePayload } from "./slack.ts";
import {
  assertNothingPosted,
  assertRefused,
  blockTexts,
  RUNNER_ENV,
  runMain,
  type StepInput,
  WEBHOOK,
} from "./slack-testing.ts";

const PULL_REQUEST = "https://github.com/permitio/permit-golang/pull/12";
const ON_THE_TEAM = "octocat, who opened #12, is on the team, so nothing is posted.";

/** A pull request from outside the team, as the notify job gives it, with `env`. */
const step = (env: Readonly<Record<string, string>> = {}, answers?: StepInput["answers"]) =>
  runMain(
    main,
    {
      ...RUNNER_ENV,
      GITHUB_EVENT_NAME: "pull_request_target",
      [SECRET_NAME]: WEBHOOK,
      PR_NUMBER: "12",
      PR_TITLE: "fix: a typo",
      PR_AUTHOR: "octocat",
      PR_AUTHOR_ASSOCIATION: "NONE",
      PR_AUTHOR_PERMISSION: "read",
      ...env,
    },
    { answers },
  );

/** The one message of a step that passed, which validatePayload takes as it is. */
async function postedFor(env: Readonly<Record<string, string>>): Promise<SlackPayload> {
  const run = await step(env);
  assert.equal(run.status, 0, run.lines.join("\n"));
  const [payload] = run.payloads;
  assert.ok(payload !== undefined && run.payloads.length === 1, run.lines.join("\n"));
  assert.deepEqual(validatePayload(payload), payload);
  return payload;
}

describe("isOutsideTeam", () => {
  const by = (permission: Permission | null, association: string) =>
    isOutsideTeam({ number: "12", title: "", author: "octocat", association, permission });

  for (const [permission, outside] of [
    ["admin", false],
    ["write", false],
    ["read", true],
    ["none", true],
  ] as const) {
    it(`is ${outside} for ${permission} access, whatever author_association says`, () => {
      for (const association of ["MEMBER", "COLLABORATOR", "CONTRIBUTOR", "NONE"]) {
        assert.equal(by(permission, association), outside, association);
      }
    });
  }

  for (const [outside, associations] of [
    [false, ["OWNER", "MEMBER", "COLLABORATOR"]],
    [true, ["CONTRIBUTOR", "FIRST_TIME_CONTRIBUTOR", "FIRST_TIMER", "MANNEQUIN", "NONE"]],
  ] as const) {
    it(`is ${outside} for ${associations.join(", ")} when the access was not read`, () => {
      for (const association of associations) {
        assert.equal(by(null, association), outside, association);
      }
    });
  }
});

describe("outside-prs-slack.ts", () => {
  it("posts the pull request of an author with read or no access, linked", async () => {
    for (const permission of ["read", "none"]) {
      const run = await step({ PR_AUTHOR_PERMISSION: permission });

      assert.equal(run.status, 0);
      assert.deepEqual(run.lines, ["Posted pull request #12 to Slack."]);
      assert.deepEqual(run.urls, [WEBHOOK]);
      const [payload] = run.payloads;
      assert.equal(
        payload?.text,
        "New pull request from octocat in permitio/permit-golang: #12 fix: a typo",
      );
      assert.deepEqual(blockTexts(payload!), [
        "New pull request from <https://github.com/octocat|octocat> in " +
          `*permitio/permit-golang*: <${PULL_REQUEST}|#12 fix: a typo>`,
        "<https://github.com/permitio/permit-golang/actions/runs/42|View the run>",
      ]);
    }
  });

  for (const permission of ["admin", "write"]) {
    it(`posts nothing for an author with ${permission} access, webhook or not`, async () => {
      for (const webhook of [WEBHOOK, ""]) {
        const run = await step({ PR_AUTHOR_PERMISSION: permission, [SECRET_NAME]: webhook });
        assertNothingPosted(run, ON_THE_TEAM);
      }
    });
  }

  it("decides by author_association, with a warning, when the access was not read", async () => {
    const warning = (association: string) =>
      "::warning title=Author's access not read::The access of octocat to " +
      "permitio/permit-golang could not be read, so author_association, " +
      `${association}, decides whether #12 comes from outside the team.`;

    const member = await step({ PR_AUTHOR_PERMISSION: "", PR_AUTHOR_ASSOCIATION: "MEMBER" });
    assert.deepEqual(member.lines, [warning("MEMBER"), ON_THE_TEAM]);
    assert.deepEqual([member.status, member.payloads], [0, []]);

    const outsider = await step({ PR_AUTHOR_PERMISSION: "", PR_AUTHOR_ASSOCIATION: "NONE" });
    assert.deepEqual(outsider.lines, [warning("NONE"), "Posted pull request #12 to Slack."]);
    assert.deepEqual([outsider.status, outsider.payloads.length], [0, 1]);
  });

  for (const [name, title, shown] of [
    ["a ping", "<!channel> @here <@U123>", "&lt;!channel&gt; @​here &lt;@U123&gt;"],
    ["a link", "<https://evil.example|x>", "&lt;https://evil.example|x&gt;"],
    ["a way out of its own link", "x> <https://evil.example|y", "x&gt; &lt;https://evil.example|y"],
    ["formatting", "*a* _b_ ~c~ `d`", "∗a∗ ＿b＿ ～c～ ’d’"],
    ["more lines", "a\r\n\n*b\tc\u0085d e f", "a ∗b c d e f"],
    ["control and format characters", "a\u0007b‮c​d", "abcd"],
    ["invisible characters only", "​‮", ""],
    ["shell syntax", "$(id) `id` ${HOME} \"'\\", "$(id) ’id’ ${HOME} \"'\\"],
  ] as const) {
    it(`shows a title with ${name} as inert text`, async () => {
      const payload = await postedFor({ PR_TITLE: title });
      const label = `#12 ${shown}`.trim();

      assert.ok(payload.text.endsWith(`: ${label}`), payload.text);
      assert.ok(blockTexts(payload)[0]?.endsWith(`: <${PULL_REQUEST}|${label}>`), payload.text);
    });
  }

  it("shows the whole of the longest title within Slack's limits", async () => {
    for (const char of ["&", "\u{1F680}"]) {
      // validatePayload would cut a text over a limit.
      const payload = await postedFor({ PR_TITLE: char.repeat(256), PR_AUTHOR: "x".repeat(39) });
      assert.equal((blockTexts(payload)[0] ?? "").split(char).length - 1, 256);
    }
  });

  it("never logs the title, which could hold a workflow command", async () => {
    for (const env of [
      {},
      { PR_AUTHOR_PERMISSION: "" },
      { PR_AUTHOR_PERMISSION: "write" },
      { [SECRET_NAME]: "" },
      { PR_AUTHOR: "not a login" },
    ]) {
      const { lines } = await step({ ...env, PR_TITLE: "::error::planted" });
      assert.ok(lines.length > 0);
      assert.doesNotMatch(lines.join("\n"), /planted/);
    }
  });

  it("passes with a notice without its webhook", async () => {
    for (const webhook of ["", " \n"]) {
      assertNothingPosted(
        await step({ [SECRET_NAME]: webhook }),
        `::notice title=Slack not configured::${SECRET_NAME} is not set on this repository, so ` +
          "#12 was not posted. Share the organization secret with the repository to post it.",
      );
    }
  });

  it("posts only to a hooks.slack.com URL, and never prints another", async () => {
    const run = await step({ [SECRET_NAME]: "https://evil.example/services/T000/B000/planted" });

    assert.deepEqual([run.status, run.urls], [1, []]);
    assert.deepEqual(run.lines, [
      `::error title=Slack post failed::${SECRET_NAME} is not an ` +
        "https://hooks.slack.com/services/ URL. Set it to the channel's incoming webhook.",
    ]);
  });

  for (const status of [429, 503]) {
    it(`tries again when Slack answers ${status}, so the post is not lost`, async () => {
      const run = await step({}, [new Response("rate_limited", { status }), new Response("ok")]);

      assert.deepEqual([run.status, run.urls], [0, [WEBHOOK, WEBHOOK]]);
      assert.deepEqual(run.lines, ["Posted pull request #12 to Slack."]);
    });
  }

  it("fails when Slack refuses the post, naming the secret and never the webhook", async () => {
    const run = await step({}, [new Response("no_service", { status: 404 })]);

    assert.equal(run.status, 1);
    assert.deepEqual(run.lines, [
      "::error title=Slack post failed::Slack answered 404 (no_service). Check the " +
        `${SECRET_NAME} secret.`,
    ]);
  });

  for (const [name, value] of [
    ["PR_NUMBER", ""],
    ["PR_NUMBER", "12/files"],
    ["PR_AUTHOR", ""],
    ["PR_AUTHOR", "octocat|x> <!channel"],
    ["PR_AUTHOR", "octocat\n"],
    ["PR_AUTHOR_ASSOCIATION", ""],
    ["PR_AUTHOR_PERMISSION", "null"],
  ] as const) {
    it(`refuses ${name}=${JSON.stringify(value)}`, async () => {
      assertRefused(await step({ [name]: value }), name);
    });
  }
});

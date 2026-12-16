// Tests for ci-failure-slack.ts: `node --test .github/scripts/ci-failure-slack.test.ts`.
import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { buildCiFailureMessage, main, readCiRun, SECRET_NAME } from "./ci-failure-slack.ts";
import { ended, JOB_RESULTS, runContext, type SlackPayload, validatePayload } from "./slack.ts";
import { posted, recordingIo, RUNNER_ENV, WEBHOOK } from "./slack-testing.ts";

const CONTEXT = runContext(RUNNER_ENV);
const CONTEXT_BLOCK = {
  type: "context",
  elements: [
    {
      type: "mrkdwn",
      verbatim: true,
      text:
        `Branch \`master\` · Commit <${CONTEXT.commitUrl}|0123456> · ` +
        `<${CONTEXT.runUrl}|View the run>`,
    },
  ],
};

// A push to master whose CI failed, as the notify-gate-failure job gives it.
const FAILED = {
  ...RUNNER_ENV,
  GITHUB_EVENT_NAME: "push",
  [SECRET_NAME]: WEBHOOK,
  CI_RESULT: "failure",
};

function payloadFor(result: string, env: Readonly<Record<string, string>> = {}): SlackPayload {
  const payload = buildCiFailureMessage(readCiRun({ ...FAILED, ...env, CI_RESULT: result }));
  assert.ok(payload !== null);
  return payload;
}

function sectionText(payload: SlackPayload): string {
  const block = payload.blocks[1];
  assert.ok(block?.type === "section" && "text" in block, JSON.stringify(block));
  return block.text.text;
}

describe("buildCiFailureMessage", () => {
  it("alerts that CI failed on master, and says the run names the jobs", () => {
    assert.deepEqual(payloadFor("failure"), {
      text: ":rotating_light: permitio/permit-golang: CI failed on master.",
      blocks: [
        {
          type: "header",
          text: {
            type: "plain_text",
            text: ":rotating_light: CI failed: permitio/permit-golang",
            emoji: true,
          },
        },
        {
          type: "section",
          text: {
            type: "mrkdwn",
            verbatim: true,
            text:
              ":x: *CI failed on a push to master.* A job that CI needs did not pass; the CI " +
              "job of the run names each one.",
          },
        },
        CONTEXT_BLOCK,
      ],
      unfurl_links: false,
      unfurl_media: false,
    });
  });

  it("says a cancelled run left the commit without a result", () => {
    const payload = payloadFor("cancelled");
    assert.equal(
      payload.text,
      ":rotating_light: permitio/permit-golang: CI was cancelled on master.",
    );
    assert.equal(
      sectionText(payload),
      ":x: *CI was cancelled on a push to master.* The run was cancelled before CI finished, " +
        "so this commit has no result.",
    );
  });

  it("says when CI did not run", () => {
    const payload = payloadFor("skipped");
    assert.equal(
      payload.text,
      ":rotating_light: permitio/permit-golang: CI did not run on master.",
    );
    assert.equal(
      sectionText(payload),
      ":x: *CI did not run on a push to master.* CI did not run, so this commit has no result.",
    );
  });

  for (const result of JOB_RESULTS.filter((known) => known !== "success")) {
    it(`words a CI that ended ${result} as ${ended(result)}, in valid Block Kit`, () => {
      const payload = payloadFor(result);
      assert.deepEqual(validatePayload(payload), payload);
      assert.ok(payload.text.includes(`CI ${ended(result)} on master`), payload.text);
    });
  }

  it("posts nothing when CI passed", () => {
    assert.equal(buildCiFailureMessage(readCiRun({ ...FAILED, CI_RESULT: "success" })), null);
  });

  it("keeps a branch name that tries to ping, link or format itself inert", () => {
    const branch = "<!channel> @here *bold* <https://evil.example|x> & `code`\nnext";
    const payload = payloadFor("failure", { GITHUB_REF_NAME: branch });

    assert.deepEqual(validatePayload(payload), payload);
    const text = JSON.stringify(payload);
    assert.ok(!text.includes("<!channel>"), text);
    assert.ok(!text.includes("<https://evil.example"), text);
    assert.doesNotMatch(text, /@(?:channel|here)\b/);
    assert.match(sectionText(payload), /^:x: \*CI failed on a push to &lt;!channel&gt; @​here /);
  });
});

describe("main", () => {
  it("posts the alert to the R&D webhook", async () => {
    const { io, recorded } = recordingIo(FAILED);

    assert.equal(await main(io), 0);
    assert.deepEqual(recorded.lines, ["Posted the CI alert to Slack."]);
    assert.deepEqual(
      recorded.calls.map((call) => call.url),
      [WEBHOOK],
    );
    assert.deepEqual(posted(recorded), [payloadFor("failure")]);
  });

  it("posts nothing, and says why, when CI passed", async () => {
    const { io, recorded } = recordingIo({ ...FAILED, CI_RESULT: "success" });

    assert.equal(await main(io), 0);
    assert.deepEqual(recorded.lines, ["CI passed, so nothing is posted."]);
    assert.equal(recorded.calls.length, 0);
  });

  it("fails without the webhook on permitio/permit-golang, and posts nothing", async () => {
    const { io, recorded } = recordingIo({ ...FAILED, [SECRET_NAME]: "" });

    assert.equal(await main(io), 1);
    assert.deepEqual(recorded.lines, [
      `::error title=Slack not configured::${SECRET_NAME} is not set on this repository, so ` +
        "Slack was not told that CI did not pass. Add the secret to post it.",
    ]);
    assert.equal(recorded.calls.length, 0);
  });

  it("skips the post with a notice on a fork without the webhook", async () => {
    const env = { ...FAILED, GITHUB_REPOSITORY: "someone/permit-golang", [SECRET_NAME]: "" };
    const { io, recorded } = recordingIo(env);

    assert.equal(await main(io), 0);
    assert.match(recorded.lines[0] ?? "", /^::notice title=Slack not configured::/);
    assert.equal(recorded.calls.length, 0);
  });

  it("fails when Slack refuses the post", async () => {
    const { io, recorded } = recordingIo(FAILED, [new Response("no_service", { status: 404 })]);

    assert.equal(await main(io), 1);
    assert.deepEqual(recorded.lines, [
      "::error title=Slack post failed::Slack answered 404 (no_service). " +
        `Check the ${SECRET_NAME} secret.`,
    ]);
  });

  for (const [what, value] of [
    ["is not set", undefined],
    ["is not a job result", "failed"],
  ] as const) {
    it(`exits 2, posting nothing, when CI_RESULT ${what}`, async () => {
      const env: Record<string, string> = { ...FAILED };
      if (value === undefined) {
        delete env["CI_RESULT"];
      } else {
        env["CI_RESULT"] = value;
      }
      const { io, recorded } = recordingIo(env);

      assert.equal(await main(io), 2);
      assert.match(recorded.lines[0] ?? "", /^::error title=Slack message not built::CI_RESULT /);
      assert.equal(recorded.calls.length, 0);
    });
  }
});

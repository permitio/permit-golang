// Tests for tag-watchdog-slack.ts: `node --test .github/scripts/tag-watchdog-slack.test.ts`.
import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { runContext, type SlackPayload, validatePayload } from "./slack.ts";
import { posted, recordingIo, RUNNER_ENV, WEBHOOK } from "./slack-testing.ts";
import { buildWatchdogMessage, main, readWatchdogRun, SECRET_NAME } from "./tag-watchdog-slack.ts";

const CONTEXT = runContext({ ...RUNNER_ENV, GITHUB_REF_NAME: "v2.1.0" });
const GUIDE =
  "<https://github.com/permitio/permit-golang/blob/master/CONTRIBUTING.md" +
  "#tags-created-by-hand|Tags created by hand>";
const CONTEXT_BLOCK = {
  type: "context",
  elements: [
    {
      type: "mrkdwn",
      verbatim: true,
      text:
        `Tag \`v2.1.0\` · Commit <${CONTEXT.commitUrl}|0123456> · ` +
        `<${CONTEXT.runUrl}|View the run>`,
    },
  ],
};

// A push of a tag whose watchdog found two tags, as the notify job gives it.
const FOUND = {
  ...RUNNER_ENV,
  GITHUB_REF_NAME: "v2.1.0",
  GITHUB_EVENT_NAME: "push",
  [SECRET_NAME]: WEBHOOK,
  WATCHDOG_RESULT: "failure",
  CHECK_EXIT: "1",
  TAGS: "v2.1.0 v9.0.0",
};

function payloadFor(env: Readonly<Record<string, string>>): SlackPayload {
  const payload = buildWatchdogMessage(readWatchdogRun({ ...FOUND, ...env }));
  assert.ok(payload !== null);
  assert.deepEqual(validatePayload(payload), payload);
  return payload;
}

function sectionText(payload: SlackPayload, index = 1): string {
  const block = payload.blocks[index];
  assert.ok(block?.type === "section" && "text" in block, JSON.stringify(block));
  return block.text.text;
}

describe("buildWatchdogMessage", () => {
  it("alerts with the tags that the release rules did not publish, and what to do", () => {
    assert.deepEqual(payloadFor({}), {
      text:
        ":rotating_light: Security alert: permitio/permit-golang has 2 tags that the release " +
        "rules did not publish.",
      blocks: [
        {
          type: "header",
          text: {
            type: "plain_text",
            text:
              ":rotating_light: Security alert: a tag that the release rules did not publish " +
              "in permitio/permit-golang",
            emoji: true,
          },
        },
        {
          type: "section",
          text: {
            type: "mrkdwn",
            verbatim: true,
            text:
              ":x: *The tag watchdog found 2 tags that the release rules did not publish*: " +
              "`v2.1.0`, `v9.0.0`. The run's log says why for each one.",
          },
        },
        {
          type: "section",
          text: { type: "mrkdwn", verbatim: true, text: `What to do: ${GUIDE}.` },
        },
        CONTEXT_BLOCK,
      ],
      unfurl_links: false,
      unfurl_media: false,
    });
  });

  it("names the first 10 tags and counts the rest", () => {
    const tags = Array.from({ length: 13 }, (_, n) => `v0.0.${n}`).join(" ");
    const text = sectionText(payloadFor({ TAGS: tags }));

    assert.match(text, /found 13 tags .*`v0\.0\.9` and 3 more\. /);
    assert.ok(!text.includes("v0.0.10"), text);
  });

  it("says a tag when releasecheck found one but named none", () => {
    assert.equal(
      sectionText(payloadFor({ TAGS: "" })),
      ":x: *The tag watchdog found a tag that the release rules did not publish*. The run's " +
        "log says why for each one.",
    );
  });

  for (const [what, env, why] of [
    [
      "releasecheck could not read or check",
      { CHECK_EXIT: "2" },
      "releasecheck could not read or check the tags, the releases, the runs or the attestations",
    ],
    [
      "the job failed before releasecheck ended",
      { CHECK_EXIT: "" },
      "the watchdog job failed before releasecheck ended",
    ],
    [
      "the job was cancelled",
      { WATCHDOG_RESULT: "cancelled", CHECK_EXIT: "" },
      "the watchdog job was cancelled before releasecheck ended",
    ],
    [
      "the job did not run",
      { WATCHDOG_RESULT: "skipped", CHECK_EXIT: "" },
      "the watchdog job did not run",
    ],
    [
      "releasecheck exited otherwise",
      { CHECK_EXIT: "3" },
      "releasecheck exited 3, and the watchdog job failed",
    ],
  ] as const) {
    it(`says the tags were not checked when ${what}`, () => {
      const payload = payloadFor(env);

      assert.equal(
        payload.text,
        `:rotating_light: Security alert: the tag watchdog of permitio/permit-golang did not ` +
          `complete: ${why}.`,
      );
      assert.ok(sectionText(payload).startsWith(`:x: *The tags were not checked*: ${why}. `));
      assert.match(sectionText(payload), /run CI by hand in the mode `security`/);
      assert.equal(sectionText(payload, 2), `How the watchdog works: ${GUIDE}.`);
      assert.deepEqual(payload.blocks.at(-1), CONTEXT_BLOCK);
    });
  }

  it("posts nothing when the watchdog passed", () => {
    const run = readWatchdogRun({ ...FOUND, WATCHDOG_RESULT: "success", CHECK_EXIT: "0" });
    assert.equal(buildWatchdogMessage(run), null);
  });

  it("keeps a tag that tries to ping, link or format itself inert", () => {
    const hostile = "<!channel>@here*b*<https://evil.example|x>&`c`";
    const payload = payloadFor({ GITHUB_REF_NAME: hostile, TAGS: hostile });
    const text = JSON.stringify(payload);

    assert.ok(!text.includes("<!channel>"), text);
    assert.ok(!text.includes("<https://evil.example"), text);
    assert.doesNotMatch(text, /@(?:channel|here)\b/);
  });
});

describe("main", () => {
  it("posts the alert to the security webhook", async () => {
    const { io, recorded } = recordingIo(FOUND);

    assert.equal(await main(io), 0);
    assert.deepEqual(recorded.lines, ["Posted the tag watchdog alert to Slack."]);
    assert.deepEqual(
      recorded.calls.map((call) => call.url),
      [WEBHOOK],
    );
    assert.deepEqual(posted(recorded), [payloadFor({})]);
  });

  it("posts nothing, and says why, when the watchdog passed", async () => {
    const { io, recorded } = recordingIo({ ...FOUND, WATCHDOG_RESULT: "success", CHECK_EXIT: "0" });

    assert.equal(await main(io), 0);
    assert.deepEqual(recorded.lines, ["The tag watchdog passed, so nothing is posted."]);
    assert.equal(recorded.calls.length, 0);
  });

  it("fails without the webhook on permitio/permit-golang, and posts nothing", async () => {
    const { io, recorded } = recordingIo({ ...FOUND, [SECRET_NAME]: "" });

    assert.equal(await main(io), 1);
    assert.deepEqual(recorded.lines, [
      `::error title=Slack not configured::${SECRET_NAME} is not set on this repository, so ` +
        "the tag watchdog's result was not posted. Add the secret to post it.",
    ]);
    assert.equal(recorded.calls.length, 0);
  });

  for (const [name, value, error] of [
    ["WATCHDOG_RESULT", "", /WATCHDOG_RESULT is not set/],
    ["WATCHDOG_RESULT", "failed", /WATCHDOG_RESULT is "failed"/],
    ["CHECK_EXIT", "one", /CHECK_EXIT is not a number/],
  ] as const) {
    it(`exits 2, posting nothing, when ${name} is "${value}"`, async () => {
      const { io, recorded } = recordingIo({ ...FOUND, [name]: value });

      assert.equal(await main(io), 2);
      assert.match(recorded.lines[0] ?? "", error);
      assert.equal(recorded.calls.length, 0);
    });
  }
});

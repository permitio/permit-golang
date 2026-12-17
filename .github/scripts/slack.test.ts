// Tests for slack.ts: `node --test .github/scripts/slack.test.ts`. run-failed-step.test.ts
// checks which webhooks parseWebhookUrl refuses, beside the bash that applies the same rule.
import assert from "node:assert/strict";
import { describe, it } from "node:test";

import {
  blockTexts,
  posted,
  recordingIo,
  RUNNER_ENV,
  runMain,
  type StepRun,
  WEBHOOK,
} from "./slack-testing.ts";
import {
  codeSpan,
  contextBlock,
  ended,
  escapeMrkdwn,
  fitLines,
  header,
  InputError,
  JOB_RESULTS,
  jobResult,
  optionalCount,
  plural,
  postToSlack,
  readReport,
  runContext,
  runStep,
  section,
  SLACK_MAX_RETRY_AFTER_MS,
  SlackFormatError,
  type SlackPayload,
  SlackPostError,
  stepOutcome,
  TRUNCATED,
  truncate,
  UPSTREAM_REPOSITORY,
  validatePayload,
} from "./slack.ts";

const PAYLOAD: SlackPayload = {
  text: "hello",
  blocks: [section("hello")],
  unfurl_links: false,
  unfurl_media: false,
};

describe("text", () => {
  it("keeps untrusted text from pinging, linking or formatting", () => {
    assert.equal(
      escapeMrkdwn("<!channel> @here <https://x|y> a & b *bold* _it_ ~s~ `c`"),
      "&lt;!channel&gt; @​here &lt;https://x|y&gt; a &amp; b ∗bold∗ " + "＿it＿ ～s～ ’c’",
    );
  });

  it("keeps untrusted text on one line and drops invisible characters", () => {
    assert.equal(escapeMrkdwn("a\nb\r\n\tc d‮e​f"), "a b c def");
  });

  it("joins every kind of line break into one space", () => {
    assert.equal(escapeMrkdwn("a\u0085b\u2028c\u2029\u2028d\ve\ff"), "a b c d e f");
    assert.equal(codeSpan("a\u2029b\u0085c"), "`a b c`");
  });

  it("cuts untrusted text before escaping it", () => {
    assert.equal(escapeMrkdwn("&&&&", 2), "&amp;&amp;…");
  });

  it("keeps a code span closed and the name in it as it is spelled", () => {
    assert.equal(codeSpan("typing_extensions`<b>"), "`typing_extensions’&lt;b&gt;`");
  });

  it("keeps a header on one line and within Slack's 150 characters", () => {
    const [text = ""] = blockTexts({ ...PAYLOAD, blocks: [header(`a\nb ${"x".repeat(300)}`)] });
    assert.equal(text, `a b ${"x".repeat(145)}…`);
  });

  it("words each job result to follow the job's name", () => {
    assert.deepEqual(JOB_RESULTS.map(ended), ["passed", "failed", "was cancelled", "did not run"]);
  });

  it("counts one in the singular", () => {
    assert.deepEqual(
      [0, 1, 2].map((count) => plural(count, "tag", "tags")),
      ["0 tags", "1 tag", "2 tags"],
    );
  });

  it("fits lines in a section, at most as many as asked, and counts the rest", () => {
    assert.equal(fitLines(["a", "b", "c"], 2), "a\nb\n…and 1 more.");
    assert.equal(fitLines(["a", "b"], 2), "a\nb");
    const long = "x".repeat(1000);
    assert.equal(fitLines(Array(10).fill(long), 10), `${long}\n${long}\n…and 8 more.`);
  });
});

describe("truncate", () => {
  it("leaves text within the limit as it is", () => {
    assert.equal(truncate("x".repeat(20), 20), "x".repeat(20));
  });

  it("cuts at a line break when that keeps at least half the text", () => {
    const text = ["a".repeat(30), "b".repeat(30), "c".repeat(30)].join("\n");
    assert.equal(truncate(text, 80), `${"a".repeat(30)}\n${"b".repeat(30)}\n${TRUNCATED}`);
  });

  // Each `max` puts the plain cut inside what the case names.
  for (const [what, text, max, kept] of [
    ["a link", "see <https://example.com/a/long/path|the page> now", 22, "see"],
    ["an entity", "a &amp; b &amp; c &amp; d &amp; e and more", 36, "a &amp; b &amp; c"],
    ["a code span", "run `go install a-long-name` now", 22, "run"],
    ["bold text", "plain *bold words here* end", 24, "plain"],
    [
      "a surrogate pair",
      `${"x".repeat(13)}${"\u{1F680}".repeat(10)}`,
      32,
      `${"x".repeat(13)}\u{1F680}\u{1F680}`,
    ],
  ] as const) {
    it(`does not cut inside ${what}`, () => {
      assert.equal(truncate(text, max), `${kept}${TRUNCATED}`);
    });
  }

  it("keeps a closed code span with * and a link with ` in its label", () => {
    const text = "`a*b` <https://x.example|`c`> *bold* tail of the line goes on";
    assert.equal(truncate(text, 55), `\`a*b\` <https://x.example|\`c\`> *bold* tail${TRUNCATED}`);
  });

  // Text built the way the scripts build it stays valid mrkdwn however it is cut.
  it("keeps escaped text valid wherever it cuts", () => {
    let seed = 7;
    const random = (below: number) => {
      seed = (seed * 1_103_515_245 + 12_345) % 2_147_483_648;
      return seed % below;
    };
    const pieces = ["a", " ", "\n", "&", "<", ">", "*", "_", "`", "~", "@here", "\u{1F680}", "|"];
    const untrusted = () =>
      Array.from({ length: 1 + random(30) }, () => pieces[random(pieces.length)]).join("");
    for (let round = 0; round < 500; round += 1) {
      const lines = Array.from({ length: 1 + random(6) }, () => {
        const parts = [
          `*${escapeMrkdwn(untrusted())}*`,
          codeSpan(untrusted()),
          `<https://example.com/${round}|${escapeMrkdwn(untrusted()) || "x"}>`,
          escapeMrkdwn(untrusted()),
        ];
        return parts.filter(() => random(2) === 0).join(" ") || "x";
      });
      const text = lines.join("\n");
      validatePayload({ ...PAYLOAD, blocks: [section(text)] });
      const max = TRUNCATED.length + 2 + random(text.length);
      const cut = truncate(text, max);
      assert.ok(cut.length <= max, `${cut.length} > ${max}`);
      assert.ok(cut === text || cut.endsWith(TRUNCATED));
      if (cut !== TRUNCATED) {
        validatePayload({ ...PAYLOAD, blocks: [section(cut)] });
      }
    }
  });
});

describe("validatePayload", () => {
  const plain = { type: "mrkdwn", text: "x" };
  const fields = (count: number, field: unknown = plain) => ({
    type: "section",
    fields: Array(count).fill(field),
  });
  const context = (count: number, element: unknown = plain) => ({
    type: "context",
    elements: Array(count).fill(element),
  });
  const title = (text: object) => ({ type: "header", text });
  const heading = { type: "plain_text", text: "x", emoji: true };

  it("takes every kind of block the scripts send, and 50 blocks, as they are", () => {
    const verbatim = { type: "mrkdwn", text: "see https://x.test in #general", verbatim: true };
    const blocks = [
      header(":rotating_light: Security alert"),
      section("*Title*\n• `pkg` 1.0 — <https://example.com/x|the advisory>"),
      fields(10),
      fields(1, verbatim),
      context(10),
      context(1, verbatim),
      ...Array(44).fill(section("x")),
    ];
    const payload = { ...PAYLOAD, text: "a &amp; b", blocks };
    assert.deepEqual(validatePayload(payload), payload);
  });

  for (const [what, payload, max] of [
    ["the top-level text", { ...PAYLOAD, text: "x".repeat(5000) }, 4000],
    ["a header", title({ ...heading, text: "h".repeat(400) }), 150],
    ["a section's text", section("x".repeat(5000)), 3000],
    ["a field", fields(1, { ...plain, text: "x".repeat(2500) }), 2000],
    ["a context element", context(1, { ...plain, text: "x".repeat(3500) }), 3000],
  ] as const) {
    it(`cuts ${what} to Slack's ${max} characters, with a marker`, () => {
      const cut = validatePayload(
        "blocks" in payload ? payload : { ...PAYLOAD, blocks: [payload] },
      );
      const text = "blocks" in payload ? cut.text : (blockTexts(cut)[0] ?? "");
      assert.ok(text.endsWith(TRUNCATED) && text.length <= max, `${text.length} characters`);
    });
  }

  function assertInvalid(payload: unknown, problem: string): void {
    assert.throws(
      () => validatePayload(payload),
      (error: unknown) => {
        assert.ok(error instanceof SlackFormatError);
        const expected = `The Slack message is not valid Block Kit: ${problem}`;
        assert.equal(error.message.slice(0, expected.length), expected);
        return true;
      },
    );
  }

  for (const [what, payload, problem] of [
    ["a payload that is not an object", [], "the payload is not an object"],
    ["a key a webhook ignores", { ...PAYLOAD, channel: "#x" }, "the payload has channel, which"],
    ["no top-level text", { ...PAYLOAD, text: undefined }, "text is not text, or is empty"],
    ["a blank top-level text", { ...PAYLOAD, text: " \n" }, "text is not text, or is empty"],
    ["a ping in it", { ...PAYLOAD, text: "<!here> look" }, "text has a <…> that is not an https"],
    ["unfurled links", { ...PAYLOAD, unfurl_links: true }, "unfurl_links is not false"],
    ["unfurled media", { ...PAYLOAD, unfurl_media: true }, "unfurl_media is not false"],
    ["no blocks", { ...PAYLOAD, blocks: [] }, "blocks is not a list with at least one item"],
    [
      "51 blocks",
      { ...PAYLOAD, blocks: Array(51).fill(section("x")) },
      "blocks has 51 items, and Slack takes at most 50",
    ],
  ] as const) {
    it(`refuses ${what}`, () => {
      assertInvalid(payload, problem);
    });
  }

  for (const [what, block, problem] of [
    ["a block type it does not send", { type: "divider" }, ".type is not header, section or"],
    ["a block_id", { ...section("x"), block_id: "a" }, " has block_id, which this poster does"],
    ["a mrkdwn header", title({ ...heading, type: "mrkdwn" }), '.text.type is not "plain_text"'],
    ["a header without emoji", title({ ...heading, emoji: false }), ".text.emoji is not true"],
    ["a two-line header", title({ ...heading, text: "a\nb" }), ".text.text has a line break;"],
    ["an empty section", { type: "section" }, " has neither text nor fields"],
    ["a section with both", { ...fields(1), text: plain }, " has both text and fields"],
    ["11 fields", fields(11), ".fields has 11 items, and Slack takes at most 10"],
    ["an empty field", fields(1, { ...plain, text: "" }), ".fields[0].text is not text, or is"],
    ["a plain_text field", fields(1, heading), ".fields[0] has emoji, which this poster does"],
    ["a text of no type", fields(1, { text: "x" }), '.fields[0].type is not "mrkdwn"'],
    ["a false verbatim", fields(1, { ...plain, verbatim: false }), ".fields[0].verbatim is not"],
    ["11 context elements", context(11), ".elements has 11 items, and Slack takes at most 10"],
    ["a raw <", section("a < b"), ".text.text has a < or > outside a link"],
    ["a raw >", section("> quoted"), ".text.text has a < or > outside a link"],
    ["a raw &", section("a & b"), ".text.text has an & that is not &amp;, &lt; or &gt;"],
    ["a link that is not https", section("<http://x.test|x>"), ".text.text has a <…> that is"],
    ["a channel ping", section("<!channel> look"), ".text.text has a <…> that is not an https"],
    ["a user mention", section("<@U0123> look"), ".text.text has a <…> that is not an https"],
    ["an @here", section("look @here"), ".text.text has @channel, @here or @everyone"],
  ] as const) {
    it(`refuses ${what}`, () => {
      assertInvalid({ ...PAYLOAD, blocks: [block] }, `blocks[0]${problem}`);
    });
  }

  it("never repeats the text in its error", () => {
    assert.throws(
      () => validatePayload({ ...PAYLOAD, blocks: [section("private-location & line")] }),
      (error: unknown) => error instanceof Error && !error.message.includes("private-location"),
    );
  });
});

describe("postToSlack", () => {
  function post(answers: readonly (Response | Error)[], payload = PAYLOAD) {
    const { io, recorded } = recordingIo({}, answers);
    const posting = postToSlack(new URL(WEBHOOK), payload, {
      fetch: io.fetch,
      sleep: io.sleep,
      secretName: "THE_SECRET",
    });
    return { posting, recorded };
  }

  it("posts the payload as JSON, refusing redirects", async () => {
    const { posting, recorded } = post([new Response("ok")]);
    await posting;
    const [call] = recorded.calls;
    assert.equal(call?.url, WEBHOOK);
    assert.equal(call?.init.method, "POST");
    assert.equal(call?.init.redirect, "error");
    assert.deepEqual(posted(recorded), [PAYLOAD]);
  });

  it("posts a text over Slack's limit cut", async () => {
    const { posting, recorded } = post([new Response("ok")], {
      ...PAYLOAD,
      blocks: [section("line\n".repeat(1000))],
    });
    await posting;
    assert.match(JSON.stringify(posted(recorded)), /line\\n… \(truncated\)"/);
  });

  const webhookAdvice = "Check the THE_SECRET secret.";
  const messageAdvice =
    "Slack refused the message itself: teach validatePayload in slack.ts the rule it broke.";
  for (const [status, code, advice] of [
    [401, "invalid_auth", webhookAdvice],
    [403, "invalid_token", webhookAdvice],
    [404, "no_service", webhookAdvice],
    [410, "channel_is_archived", webhookAdvice],
    [400, "no_service_id", webhookAdvice],
    [400, "invalid_blocks", messageAdvice],
    [413, "", messageAdvice],
  ] as const) {
    const answer = `${status}${code === "" ? "" : ` (${code})`}`;
    it(`fails at once, saying what to check, when Slack answers ${answer}`, async () => {
      const { posting, recorded } = post([new Response(code, { status })]);
      await assert.rejects(posting, {
        name: "SlackPostError",
        message: `Slack answered ${answer}. ${advice}`,
      });
      assert.equal(recorded.calls.length, 1);
    });
  }

  it("does not repeat a body that is not one of Slack's codes", async () => {
    const { posting } = post([new Response(`<html>${WEBHOOK}</html>`, { status: 404 })]);
    await assert.rejects(posting, new SlackPostError(`Slack answered 404. ${webhookAdvice}`));
  });

  it("tries a 5xx three times, waiting 2 s then 4 s", async () => {
    const { posting, recorded } = post([new Response("", { status: 503 })]);
    await assert.rejects(posting, { message: "Slack answered 503, after 3 attempts." });
    assert.equal(recorded.calls.length, 3);
    assert.deepEqual(recorded.sleeps, [2000, 4000]);
  });

  it("waits as long as a 429 asks, up to its cap", async () => {
    const { posting, recorded } = post([
      new Response("", { status: 429, headers: { "retry-after": "5" } }),
      new Response("", { status: 429, headers: { "retry-after": "999" } }),
      new Response("ok"),
    ]);
    await posting;
    assert.deepEqual(recorded.sleeps, [5000, SLACK_MAX_RETRY_AFTER_MS]);
  });

  it("tries a network error again, naming only the error's name and code", async () => {
    const failure = new TypeError(`fetch failed for ${WEBHOOK}`, {
      cause: { code: "ECONNRESET" },
    });
    const { posting, recorded } = post([failure]);
    await assert.rejects(posting, {
      message: "the request to Slack failed: TypeError (ECONNRESET), after 3 attempts.",
    });
    assert.equal(recorded.calls.length, 3);
  });

  it("tries again when Slack does not answer in time, and says so", async () => {
    const timeout = new DOMException("timed out", "TimeoutError");
    await post([timeout, new Response("ok")]).posting;
    await assert.rejects(post([timeout]).posting, {
      message: "Slack did not answer within 10 s, after 3 attempts.",
    });
  });
});

describe("the run", () => {
  it("links the commit and the run", () => {
    assert.deepEqual(runContext(RUNNER_ENV), {
      repo: "permitio/permit-golang",
      branch: "master",
      sha: RUNNER_ENV.GITHUB_SHA,
      repoUrl: "https://github.com/permitio/permit-golang",
      runUrl: "https://github.com/permitio/permit-golang/actions/runs/42",
      commitUrl: `https://github.com/permitio/permit-golang/commit/${RUNNER_ENV.GITHUB_SHA}`,
    });
  });

  for (const [name, value] of [
    ["GITHUB_SERVER_URL", "http://github.com"],
    ["GITHUB_REPOSITORY", "permitio/permit-golang/../x"],
    ["GITHUB_RUN_ID", "42; rm"],
    ["GITHUB_SHA", "HEAD"],
    ["GITHUB_REF_NAME", ""],
  ] as const) {
    it(`refuses ${name}=${JSON.stringify(value)}`, () => {
      assert.throws(() => runContext({ ...RUNNER_ENV, [name]: value }), InputError);
    });
  }

  it("closes a message with the branch, or the tag, the commit and the run", () => {
    const run = runContext(RUNNER_ENV);
    const line =
      ` \`master\` · Commit <${run.commitUrl}|0123456> · ` + `<${run.runUrl}|View the run>`;
    for (const label of ["Branch", "Tag"] as const) {
      assert.deepEqual(contextBlock(run, label), {
        type: "context",
        elements: [{ type: "mrkdwn", text: `${label}${line}`, verbatim: true }],
      });
    }
  });
});

describe("a step's inputs", () => {
  it("reads a result, and an outcome or a count that the job may not have set", () => {
    assert.equal(jobResult({ X: "cancelled" }, "X"), "cancelled");
    assert.deepEqual([stepOutcome({ X: "skipped" }, "X"), stepOutcome({}, "X")], ["skipped", null]);
    assert.deepEqual([optionalCount({ X: "0" }, "X"), optionalCount({}, "X")], [0, null]);
  });

  for (const [what, read, problem] of [
    ["a result that is not set", () => jobResult({ X: "" }, "X"), "X is not set."],
    [
      "a result that GitHub does not give",
      () => jobResult({ X: "failed" }, "X"),
      'X is "failed", not one of success, failure, cancelled, skipped.',
    ],
    ["a count that is not a number", () => optionalCount({ X: "-1" }, "X"), "X is not a number."],
  ] as const) {
    it(`refuses ${what}`, () => {
      assert.throws(read, new InputError(problem));
    });
  }

  it("reads the report that a variable names, and gives null when there is none", async () => {
    const read = async (env: Readonly<Record<string, string>>, files = {}) => {
      let report: string | null = "";
      await runMain(
        async (io) => {
          report = await readReport(io.env, "REPORT");
          return 0;
        },
        env,
        { files },
      );
      return report;
    };
    assert.equal(await read({}, { REPORT: "line one\nline two\n" }), "line one\nline two\n");
    assert.equal(await read({ REPORT: "/no/such/report.txt" }), null);
    await assert.rejects(read({}), new InputError("REPORT is not set."));
    await assert.rejects(
      read({ REPORT: import.meta.dirname }),
      new InputError("REPORT names a file that cannot be read (EISDIR)."),
    );
  });
});

describe("runStep", () => {
  const message = {
    payload: PAYLOAD,
    what: "the test message",
    secretName: "THE_SECRET",
    notConfigured: "THE_SECRET is not set.",
  };
  const step = (
    env: Readonly<Record<string, string>>,
    build: Parameters<typeof runStep>[1] = async () => message,
    answer = new Response("ok"),
  ) => runMain((io) => runStep(io, build), env, { answers: [answer] });

  function assertNotPosted(run: StepRun, status: number, line: string): void {
    assert.deepEqual(run, { status, lines: [line], payloads: [], urls: [] });
  }

  it("posts the message to the secret's webhook", async () => {
    assert.deepEqual(await step({ THE_SECRET: ` ${WEBHOOK} ` }), {
      status: 0,
      lines: ["Posted the test message to Slack."],
      payloads: [PAYLOAD],
      urls: [WEBHOOK],
    });
  });

  const upstream = { GITHUB_REPOSITORY: UPSTREAM_REPOSITORY };
  for (const [what, env, status, level] of [
    ["passes with a notice on a fork", { GITHUB_REPOSITORY: "someone/x" }, 0, "notice"],
    [
      "passes with a notice on a pull request",
      { ...upstream, GITHUB_EVENT_NAME: "pull_request" },
      0,
      "notice",
    ],
    ["fails on a run upstream", { ...upstream, THE_SECRET: " " }, 1, "error"],
  ] as const) {
    it(`${what} without a webhook, posting nothing`, async () => {
      const line = `::${level} title=Slack not configured::THE_SECRET is not set.`;
      assertNotPosted(await step(env), status, line);
    });
  }

  it("fails on a webhook that is not Slack's, without printing it", async () => {
    assertNotPosted(
      await step({ THE_SECRET: "https://evil.example/services/T000/B000/planted" }),
      1,
      "::error title=Slack post failed::THE_SECRET is not an https://hooks.slack.com/services/ " +
        "URL. Set it to the channel's incoming webhook.",
    );
  });

  it("fails when Slack refuses the post, without printing the webhook", async () => {
    const refusal = new Response("no_service", { status: 404 });
    const run = await step({ THE_SECRET: WEBHOOK }, undefined, refusal);
    assert.equal(run.status, 1);
    assert.deepEqual(run.lines, [
      "::error title=Slack post failed::Slack answered 404 (no_service). " +
        "Check the THE_SECRET secret.",
    ]);
  });

  it("exits 2 on an input it cannot use", async () => {
    const build = async () => {
      throw new InputError("X is not set.\nsecond line");
    };
    assertNotPosted(
      await step({ THE_SECRET: WEBHOOK }, build),
      2,
      "::error title=Slack message not built::X is not set.%0Asecond line",
    );
  });

  it("exits 2 on a message that is not valid Block Kit, posting nothing", async () => {
    const payload = { ...PAYLOAD, blocks: [section("a < b")] };
    assertNotPosted(
      await step({ THE_SECRET: WEBHOOK }, async () => ({ ...message, payload })),
      2,
      "::error title=Slack message not built::The Slack message is not valid Block Kit: " +
        "blocks[0].text.text has a < or > outside a link; escape it as &lt; or &gt;.",
    );
  });

  it("logs why there is nothing to post, and posts nothing", async () => {
    const build = async () => ({ nothing: "Nothing found." });
    assertNotPosted(await step({ THE_SECRET: WEBHOOK }, build), 0, "Nothing found.");
  });
});

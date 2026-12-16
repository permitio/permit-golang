// Runs the last step of each job that posts to Slack, "Post that the run failed", from its
// workflow (run-failed-step.ts), and checks that validatePayload takes what it posts as it is:
// for a plain run, and for a branch and a detail that try to ping, link, format or run past
// Slack's limits.
import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { fillExpressions, type PostingJob, runFailedStep } from "./run-failed-step.ts";
import {
  ended,
  JOB_RESULTS,
  parseWebhookUrl,
  type SlackPayload,
  TRUNCATED,
  validatePayload,
} from "./slack.ts";
import { posted, recordingIo, RUNNER_ENV, WEBHOOK } from "./slack-testing.ts";

// Each job that posts to Slack, the secret of its webhook, and how its step ended in words.
const POSTING_JOBS = [
  {
    posting: { file: "ci.yml", job: "notify-gate-failure" },
    secret: "PERMITIO_RND_SLACK_WEBHOOK_URL",
    resultOf: "The CI job",
    result: "CI_RESULT",
  },
  {
    posting: { file: "ci.yml", job: "mutation-weekly-notify" },
    secret: "PERMITIO_RND_SLACK_WEBHOOK_URL",
    resultOf: "The mutation (weekly) job",
    result: "MUTATION_RESULT",
  },
  {
    posting: { file: "ci.yml", job: "spec-drift-notify" },
    secret: "PERMITIO_RND_SLACK_WEBHOOK_URL",
    resultOf: "The spec-drift job",
    result: "SPEC_DRIFT_RESULT",
  },
  {
    posting: { file: "ci.yml", job: "bench-notify" },
    secret: "PERMITIO_RND_SLACK_WEBHOOK_URL",
    resultOf: "The bench job",
    result: "BENCH_RESULT",
  },
  {
    posting: { file: "ci.yml", job: "security-notify" },
    secret: "PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL",
    resultOf: "The security-scan job",
    result: "SCAN_RESULT",
  },
  {
    posting: { file: "release.yml", job: "notify" },
    secret: "PERMITIO_RND_SLACK_WEBHOOK_URL",
    resultOf: "The publish job",
    result: "PUBLISH_RESULT",
  },
  {
    posting: { file: "tag-watchdog.yml", job: "notify" },
    secret: "PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL",
    resultOf: "The watchdog job",
    result: "WATCHDOG_RESULT",
  },
  {
    posting: { file: "gitleaks-history.yml", job: "notify" },
    secret: "PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL",
    resultOf: "The history job",
    result: "HISTORY_RESULT",
  },
  {
    posting: { file: "scratch-env-sweep.yml", job: "notify" },
    secret: "PERMITIO_RND_SLACK_WEBHOOK_URL",
    resultOf: "The sweep job",
    result: "SWEEP_RESULT",
  },
] as const;

const BASE_ENV = {
  ...RUNNER_ENV,
  GITHUB_EVENT_NAME: "push",
  CI_RESULT: "failure",
  SCAN_RESULT: "failure",
};

const RUN_LINK = "<https://github.com/permitio/permit-golang/actions/runs/42|View the run>";

// Text that tries to ping, link and format itself, with control and format characters.
const SPECIAL =
  "<!channel> @here & *bold* _it_ ~s~ `code` |pipe| <https://evil.example|click> " +
  "\u202Ertl\u200B \u{1F680}\nnext line\ttab\u0007";

// Branch names that try what SPECIAL does, or run past Slack's 3000 characters once
// escaped: every `&` becomes five, and an emoji counts as two.
const HOSTILE = [
  { name: "special characters", value: SPECIAL },
  { name: "special characters, long", value: `${SPECIAL} `.repeat(80) },
  { name: "ampersands", value: "&".repeat(3000) },
  { name: "emoji", value: "\u{1F680}".repeat(3000) },
  { name: "angle brackets after text", value: `release-${"<".repeat(3000)}` },
];

// Secrets that are not a Slack incoming webhook. The bash of the step and slack.ts's
// parseWebhookUrl refuse each one, as they apply one rule.
const NOT_SLACK_WEBHOOKS = [
  "https://evil.example/services/T000/B000/planted",
  "http://hooks.slack.com/services/T000/B000/planted",
  "https://hooks.slack.com:8443/services/T000/B000/planted",
  "https://hooks.slack.com:443/services/T000/B000/planted",
  "https://user:pass@hooks.slack.com/services/T000/B000/planted",
  "https://hooks.slack.com.evil.example/services/T000/B000/planted",
  "https://HOOKS.SLACK.COM/services/T000/B000/planted",
  "https://hooks.slack.com/api/T000",
  "https://hooks.slack.com/services/",
  "https://hooks.slack.com/services/T000/B000/x evil.example",
  "https://hooks.slack.com/services/T000/B000/planted?evil=1",
  "https://hooks.slack.com/services/T000/B000/planted#evil",
  "https://hooks.slack.com/services/T000/B000/%65vil",
];

async function runStep(
  posting: PostingJob,
  env: Readonly<Record<string, string>>,
): Promise<{ status: number; payloads: SlackPayload[]; urls: string[]; lines: string[] }> {
  const { io, recorded } = recordingIo({ ...BASE_ENV, ...env });
  const status = await runFailedStep(posting)(io);
  return {
    status,
    payloads: posted(recorded),
    urls: recorded.calls.map((call) => call.url),
    lines: recorded.lines,
  };
}

function sectionText(payload: SlackPayload): string {
  const section = payload.blocks[1];
  assert.ok(section?.type === "section" && "text" in section, "no section text");
  return section.text.text;
}

describe("the post that the run failed", () => {
  for (const { posting, secret } of POSTING_JOBS) {
    const name = `${posting.file} ${posting.job}`;

    it(`${name}: posts valid Block Kit, as written, to the job's webhook`, async () => {
      const { status, payloads, urls, lines } = await runStep(posting, { [secret]: WEBHOOK });

      assert.equal(status, 0, lines.join("\n"));
      assert.deepEqual(lines, ["Posted that the run failed to Slack."]);
      assert.deepEqual(urls, [WEBHOOK]);
      const [payload] = payloads;
      assert.ok(payload !== undefined);
      assert.deepEqual(validatePayload(payload), payload);
      assert.equal(payload.blocks[0]?.type, "header");
      assert.match(payload.text, /^:(rotating_light|x): .+ failed$/);
      assert.ok(sectionText(payload).includes(BASE_ENV.GITHUB_REF_NAME), sectionText(payload));
      const detail = payload.blocks[1];
      assert.ok(detail?.type === "section" && "text" in detail);
      assert.equal(detail.text.verbatim, true);
      assert.deepEqual(payload.blocks[2], {
        type: "context",
        elements: [{ type: "mrkdwn", verbatim: true, text: RUN_LINK }],
      });
    });

    for (const { name: what, value } of HOSTILE) {
      it(`${name}: keeps a branch of ${what} inert and within Slack's limits`, async () => {
        const env = { [secret]: WEBHOOK, GITHUB_REF_NAME: value };
        const { status, payloads, lines } = await runStep(posting, env);

        assert.equal(status, 0, lines.join("\n"));
        const [payload] = payloads;
        assert.ok(payload !== undefined);
        // validatePayload throws on a ping, a link or an unescaped `&`, `<` or `>`, and
        // cuts a text over Slack's limit, which would show TRUNCATED.
        assert.deepEqual(validatePayload(payload), payload);
        assert.ok(!JSON.stringify(payload).includes(TRUNCATED));
        assert.doesNotMatch(sectionText(payload), /[\n\t\u0007\u202E]|[^@]\u200B/u);
      });
    }

    it(`${name}: fails without its webhook upstream, and posts nothing`, async () => {
      const { status, payloads, lines } = await runStep(posting, {});

      assert.equal(status, 1);
      assert.deepEqual(payloads, []);
      assert.deepEqual(lines, [
        `::error title=Slack not configured::${secret} is not set, so Slack was not told ` +
          "that this run failed.",
      ]);
    });
  }

  for (const { posting, secret } of POSTING_JOBS) {
    const name = `${posting.file} ${posting.job}`;

    for (const [where, env] of [
      ["on a fork", { GITHUB_REPOSITORY: "someone/permit-golang" }],
      ["on a pull request", { GITHUB_EVENT_NAME: "pull_request" }],
    ] as const) {
      it(`${name}: skips the post with a notice without its webhook ${where}`, async () => {
        const { status, payloads, lines } = await runStep(posting, env);

        assert.equal(status, 0, lines.join("\n"));
        assert.deepEqual(payloads, []);
        assert.match(lines[0] ?? "", /^::notice title=Slack not configured::/);
      });
    }

    it(`${name}: trims the webhook`, async () => {
      const { status, urls } = await runStep(posting, { [secret]: `  ${WEBHOOK}\n` });

      assert.equal(status, 0);
      assert.deepEqual(urls, [WEBHOOK]);
    });

    for (const webhook of NOT_SLACK_WEBHOOKS) {
      it(`${name}: refuses ${webhook}, which is not a Slack webhook`, async () => {
        const { status, payloads, lines } = await runStep(posting, { [secret]: webhook });

        assert.equal(status, 1);
        assert.deepEqual(payloads, []);
        assert.match(lines[0] ?? "", /^::error title=Slack post failed::/);
        assert.ok(!lines.join("\n").includes("evil"), lines.join("\n"));
      });
    }

    it(`${name}: fails, without printing the webhook, when curl does`, async () => {
      const { status, lines } = await runStep(posting, { [secret]: WEBHOOK, CURL_EXIT: "22" });

      assert.equal(status, 1);
      assert.match(lines.join("\n"), /::error title=Slack post failed::Slack did not take/);
      assert.ok(!lines.join("\n").includes(WEBHOOK), lines.join("\n"));
    });
  }

  it("release.yml notify: names the tag, and whether publish passed", async () => {
    const posting = { file: "release.yml", job: "notify" };
    const env = {
      PERMITIO_RND_SLACK_WEBHOOK_URL: WEBHOOK,
      TAG: "v2.1.0",
      PUBLISH_RESULT: "success",
    };
    const { status, payloads, lines } = await runStep(posting, env);

    assert.equal(status, 0, lines.join("\n"));
    assert.ok(payloads[0] !== undefined);
    assert.equal(
      sectionText(payloads[0]),
      "The release run of v2.1.0 (master) could not post its result. The publish job passed.",
    );
  });

  it("release.yml notify: keeps a tag that tries to ping, link or format inert", async () => {
    const posting = { file: "release.yml", job: "notify" };
    const env = { PERMITIO_RND_SLACK_WEBHOOK_URL: WEBHOOK, TAG: SPECIAL };
    const { status, payloads, lines } = await runStep(posting, env);

    assert.equal(status, 0, lines.join("\n"));
    const [payload] = payloads;
    assert.ok(payload !== undefined);
    assert.deepEqual(validatePayload(payload), payload);
    assert.match(sectionText(payload), /^The release run of &lt;!channel&gt; @​here &amp; /);
    assert.doesNotMatch(sectionText(payload), /[\n\t\u0007‮]/u);
  });

  it("takes the webhook that slack.ts takes, and refuses those it refuses", () => {
    assert.equal(parseWebhookUrl(WEBHOOK)?.href, WEBHOOK);
    for (const webhook of NOT_SLACK_WEBHOOKS) {
      assert.equal(parseWebhookUrl(webhook), null, webhook);
    }
  });

  it("throws when Slack refuses the post, which the stand-in curl cannot show", async () => {
    const { io } = recordingIo({ ...BASE_ENV, PERMITIO_RND_SLACK_WEBHOOK_URL: WEBHOOK }, [
      new Response("invalid_blocks", { status: 400 }),
    ]);

    await assert.rejects(runFailedStep(POSTING_JOBS[0].posting)(io), /Slack answered 400/);
  });

  it("throws for a job with no such step", async () => {
    const { io } = recordingIo(BASE_ENV);

    await assert.rejects(
      runFailedStep({ file: "ci.yml", job: "ci" })(io),
      /ci\.yml has no step named "Post that the run failed" in job ci/,
    );
  });
});

describe("how the post that the run failed says how a job or step ended", () => {
  for (const { posting, secret, resultOf, result: variable } of POSTING_JOBS) {
    const name = `${posting.file} ${posting.job}`;

    for (const result of JOB_RESULTS) {
      it(`${name}: says ${result} as ${ended(result)}, as the Slack scripts do`, async () => {
        const { payloads } = await runStep(posting, { [secret]: WEBHOOK, [variable]: result });

        const [payload] = payloads;
        assert.ok(payload !== undefined);
        assert.ok(
          sectionText(payload).endsWith(`could not post its result. ${resultOf} ${ended(result)}.`),
          sectionText(payload),
        );
      });
    }

    it(`${name}: says there is no result when GitHub gives none`, async () => {
      const { payloads } = await runStep(posting, { [secret]: WEBHOOK, [variable]: "" });

      assert.ok(payloads[0] !== undefined);
      assert.ok(sectionText(payloads[0]).endsWith(`${resultOf} has no result.`));
    });
  }
});

describe("fillExpressions", () => {
  it("fills in each expression it knows from its variable, and an unset one as empty", () => {
    const env = { GITHUB_REF_NAME: "master", CI_RESULT: "failure" };

    assert.equal(
      fillExpressions(
        "${{ github.ref_name }}, ${{needs.ci.result}}, ${{ github.repository }}.",
        env,
        "x.yml",
      ),
      "master, failure, .",
    );
  });

  it("throws on an expression it does not know, naming the workflow", () => {
    assert.throws(
      () => fillExpressions("${{ github.actor }}", {}, "x.yml"),
      /x\.yml: "Post that the run failed" uses \$\{\{ github\.actor \}\}/,
    );
  });
});

// Runs the last step of each job that posts to Slack, "Post that the run failed", from its
// workflow (run-failed-step.ts). Its bash is the same in every job, which cicheck checks, so
// each job's copy runs once, for its words and its webhook, and one copy runs through the
// branches of the bash.
import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { fillExpressions, type PostingJob, runFailedStep } from "./run-failed-step.ts";
import { ended, JOB_RESULTS, parseWebhookUrl, TRUNCATED, validatePayload } from "./slack.ts";
import { blockTexts, RUNNER_ENV, runMain, type StepRun, WEBHOOK } from "./slack-testing.ts";

const RND = "PERMITIO_RND_SLACK_WEBHOOK_URL";
const SECURITY = "PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL";
const SUPPORT = "PERMITIO_SUPPORT_GITHUB_SLACK_WEBHOOK_URL";
const REPOSITORY = RUNNER_ENV.GITHUB_REPOSITORY;

// Each job that posts another job's result to Slack: the secret of its webhook, what its run
// was of, and the job whose result it gives, with the variable that stands for that result.
const POSTING_JOBS = [
  ["ci.yml", "notify-gate-failure", RND, REPOSITORY, "The CI job", "CI_RESULT"],
  [
    "scheduled.yml",
    "mutation-weekly-notify",
    RND,
    REPOSITORY,
    "The mutation (weekly) job",
    "MUTATION_RESULT",
  ],
  [
    "scheduled.yml",
    "spec-drift-notify",
    RND,
    REPOSITORY,
    "The spec-drift job",
    "SPEC_DRIFT_RESULT",
  ],
  [
    "scheduled.yml",
    "security-notify",
    SECURITY,
    REPOSITORY,
    "The security-scan job",
    "SCAN_RESULT",
  ],
  ["release.yml", "notify", RND, "v2.1.0", "The draft job", "DRAFT_RESULT"],
  ["release-verify.yml", "notify", RND, REPOSITORY, "The verify job", "VERIFY_RESULT"],
  ["tag-watchdog.yml", "notify", SECURITY, REPOSITORY, "The watchdog job", "WATCHDOG_RESULT"],
  ["gitleaks-history.yml", "notify", SECURITY, REPOSITORY, "The history job", "HISTORY_RESULT"],
  ["scratch-env-sweep.yml", "notify", RND, REPOSITORY, "The sweep job", "SWEEP_RESULT"],
] as const;

const CI_JOB: PostingJob = { file: "ci.yml", job: "notify-gate-failure" };

// Secrets that are not a Slack incoming webhook, so the message must not go there.
const NOT_SLACK_WEBHOOKS = [
  "https://evil.example/services/T000/B000/planted",
  "https://evil.example/https://hooks.slack.com/services/T000/B000/planted",
  "http://hooks.slack.com/services/T000/B000/planted",
  "https://hooks.slack.com:8443/services/T000/B000/planted",
  "https://user:pass@hooks.slack.com/services/T000/B000/planted",
  "https://hooks.slack.com.evil.example/services/T000/B000/planted",
  "https://HOOKS.SLACK.COM/services/T000/B000/planted",
  "https://hooks.slack.com/workflows/T000/planted",
  "https://hooks.slack.com/services/",
  "https://hooks.slack.com/services/T000/B000/x evil.example",
  "https://hooks.slack.com/services/T000/B000/planted?evil=1",
  "https://hooks.slack.com/services/T000/B000/planted#evil",
  "https://hooks.slack.com/services/T000/B000/%65vil",
];

/** Runs the last step of ci.yml's notify-gate-failure with its webhook set, and `env`. */
const ciStep = (env: Readonly<Record<string, string>> = {}) =>
  runMain(runFailedStep(CI_JOB), {
    ...RUNNER_ENV,
    GITHUB_EVENT_NAME: "push",
    [RND]: WEBHOOK,
    ...env,
  });

/** The text that says which run failed, of the one message the step posted, uncut and valid. */
function detail(run: StepRun): string {
  assert.equal(run.status, 0, run.lines.join("\n"));
  const [payload] = run.payloads;
  assert.ok(payload !== undefined);
  // validatePayload throws on a ping, a link or an unescaped `&`, `<` or `>`, and cuts a text
  // over Slack's limit, which would show TRUNCATED.
  assert.deepEqual(validatePayload(payload), payload);
  assert.ok(!JSON.stringify(payload).includes(TRUNCATED), "a text is over Slack's limit");
  return blockTexts(payload)[1] ?? "";
}

describe("the post that the run failed", () => {
  for (const [file, job, secret, of, resultOf, result] of POSTING_JOBS) {
    it(`${file} ${job}: names the run and its result, and links it, to its webhook`, async () => {
      const run = await runMain(runFailedStep({ file, job }), {
        ...RUNNER_ENV,
        [secret]: WEBHOOK,
        TAG: "v2.1.0",
        [result]: "failure",
      });

      assert.ok(
        detail(run).endsWith(` of ${of} (master) could not post its result. ${resultOf} failed.`),
        detail(run),
      );
      const [payload] = run.payloads;
      assert.match(payload?.text ?? "", /^:(rotating_light|x): .+ failed$/);
      assert.deepEqual(blockTexts(payload!).toSpliced(1, 1), [
        payload?.text,
        "<https://github.com/permitio/permit-golang/actions/runs/42|View the run>",
      ]);
      assert.deepEqual(run.urls, [WEBHOOK]);
      assert.deepEqual(run.lines, ["Posted that the run failed to Slack."]);
    });
  }

  it("outside-prs.yml notify: names the pull request and links the run", async () => {
    const run = await runMain(runFailedStep({ file: "outside-prs.yml", job: "notify" }), {
      ...RUNNER_ENV,
      GITHUB_EVENT_NAME: "pull_request_target",
      [SUPPORT]: WEBHOOK,
      PR_NUMBER: "193",
    });

    assert.equal(
      detail(run),
      "Pull request #193 of permitio/permit-golang was opened, and the workflow could not post " +
        "it. It may come from outside the team.",
    );
    assert.deepEqual(blockTexts(run.payloads[0]!).toSpliced(1, 1), [
      ":x: Outside PR alert: the outside-prs workflow failed",
      "<https://github.com/permitio/permit-golang/actions/runs/42|View the run>",
    ]);
    assert.deepEqual(run.urls, [WEBHOOK]);
  });

  it("says how the job ended, as ended() in slack.ts does, or that it has no result", async () => {
    for (const result of JOB_RESULTS) {
      const text = detail(await ciStep({ CI_RESULT: result }));
      assert.ok(text.endsWith(` The CI job ${ended(result)}.`), text);
    }
    assert.match(detail(await ciStep()), / The CI job has no result\.$/);
  });

  it("keeps a branch that tries to ping, link or format itself inert, on one line", async () => {
    const branch =
      "<!channel> @here & *bold* _it_ ~s~ `code` <https://evil.example|click> " +
      "‮rtl​ \u{1F680}\nnext line\ttab\u0007";

    assert.equal(
      detail(await ciStep({ GITHUB_REF_NAME: branch })),
      "The CI run of permitio/permit-golang (&lt;!channel&gt; @​here &amp; " +
        "∗bold∗ ＿it＿ ～s～ ’code’ " +
        "&lt;https://evil.example|click&gt; rtl \u{1F680} next line tab) could not post its " +
        "result. The CI job has no result.",
    );
  });

  it("joins every kind of line break in a branch into one space", async () => {
    const branch = "a\u0085b\u2028c\u2029\u2028d\ve\ff";

    assert.match(detail(await ciStep({ GITHUB_REF_NAME: branch })), / \(a b c d e f\) could not /);
  });

  it("cuts a long branch within Slack's limits, wherever an entity is at the cut", async () => {
    for (const branch of [
      "\u{1F680}".repeat(3000),
      // Each `&` becomes the five characters of `&amp;`, so one of these cuts at each of them.
      ...[0, 1, 2, 3, 4].map((before) => "x".repeat(before) + "&".repeat(3000)),
    ]) {
      const text = detail(await ciStep({ GITHUB_REF_NAME: branch }));
      assert.match(text, /(?:\u{1F680}|&amp;)…$/u);
      assert.ok([...text].length > 1390, `${[...text].length} characters`);
    }
  });

  for (const [what, env, status, level] of [
    ["fails upstream", {}, 1, "error"],
    ["logs a notice on a fork", { GITHUB_REPOSITORY: "someone/permit-golang" }, 0, "notice"],
    ["logs a notice on a pull request", { GITHUB_EVENT_NAME: "pull_request" }, 0, "notice"],
    [
      "logs a notice on a pull request of outside-prs.yml",
      { GITHUB_EVENT_NAME: "pull_request_target" },
      0,
      "notice",
    ],
  ] as const) {
    it(`${what} without its webhook, and posts nothing`, async () => {
      assert.deepEqual(await ciStep({ [RND]: "", ...env }), {
        status,
        lines: [
          `::${level} title=Slack not configured::${RND} is not set, so Slack was not told ` +
            "that this run failed.",
        ],
        payloads: [],
        urls: [],
      });
    });
  }

  it("trims the webhook", async () => {
    assert.deepEqual((await ciStep({ [RND]: `  ${WEBHOOK}\n` })).urls, [WEBHOOK]);
  });

  for (const webhook of NOT_SLACK_WEBHOOKS) {
    it(`refuses ${webhook}, as slack.ts does, without printing it`, async () => {
      assert.deepEqual(await ciStep({ [RND]: webhook }), {
        status: 1,
        lines: [
          `::error title=Slack post failed::${RND} is not an https://hooks.slack.com/services/ ` +
            "URL.",
        ],
        payloads: [],
        urls: [],
      });
      assert.equal(parseWebhookUrl(webhook), null);
    });
  }

  it("fails, without printing the webhook, when curl does", async () => {
    const run = await ciStep({ CURL_EXIT: "22" });
    const printed = run.lines.join("\n");

    assert.equal(run.status, 1);
    assert.match(printed, /::error title=Slack post failed::Slack did not take/);
    assert.ok(!printed.includes(WEBHOOK), printed);
  });
});

describe("run-failed-step.ts", () => {
  it("throws when Slack refuses the post, which the stand-in curl cannot show", async () => {
    const answers = [new Response("invalid_blocks", { status: 400 })];

    await assert.rejects(
      runMain(runFailedStep(CI_JOB), { ...RUNNER_ENV, [RND]: WEBHOOK }, { answers }),
      /Slack answered 400/,
    );
  });

  it("throws for a job with no such step", async () => {
    await assert.rejects(
      runMain(runFailedStep({ file: "ci.yml", job: "ci" }), RUNNER_ENV),
      /ci\.yml has no step named "Post that the run failed" in job ci/,
    );
  });

  it("throws on an expression it does not know, naming the workflow", () => {
    assert.throws(
      () => fillExpressions("${{ github.actor }}", {}, "x.yml"),
      /x\.yml: "Post that the run failed" uses \$\{\{ github\.actor \}\}/,
    );
  });
});

// Tests for release-slack.ts: `node --test .github/scripts/release-slack.test.ts`.
import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { main, RELEASE_JOBS, SECRET_NAME } from "./release-slack.ts";
import { assertRefused, RUNNER_ENV, runMain, said, WEBHOOK } from "./slack-testing.ts";

const NOT_RUN = {
  GATES_RESULT: "skipped",
  COVERAGE_RESULT: "skipped",
  DRAFT_RESULT: "skipped",
};

/** The release run of v2.1.0 whose every job passed, as the notify job gives it, with `env`. */
const step = (env: Readonly<Record<string, string>> = {}) =>
  runMain(main, {
    ...RUNNER_ENV,
    [SECRET_NAME]: WEBHOOK,
    TAG: "v2.1.0",
    VALIDATE_RESULT: "success",
    GATES_RESULT: "success",
    COVERAGE_RESULT: "success",
    DRAFT_RESULT: "success",
    ...env,
  });

describe("the post that the draft is ready", () => {
  it("says that an admin publishes it, and links the releases page", async () => {
    const run = await step({ TAG: "v2.1.0-rc.2" });

    assert.deepEqual(said(run), [
      ":memo: The draft of permitio/permit-golang v2.1.0-rc.2 is ready: an admin publishes it.",
      ":memo: *The draft of permitio/permit-golang v2.1.0-rc.2 is ready*: an admin reads it on " +
        "the <https://github.com/permitio/permit-golang/releases|releases page> and presses " +
        "Publish release.",
      "Publishing creates the tag. The published version is then checked, and announced here.",
    ]);
    assert.deepEqual(run.lines, ["Posted that the draft is ready to Slack."]);
  });

  for (const tag of [
    "2.1.0",
    "v2.1",
    "v3.0.0",
    "v2.01.0",
    "v2.1.00",
    "v2.1.0-rc.0",
    "v2.1.0-beta.1",
    "v2.1.0\n",
    "<!here> v2.1.0",
  ]) {
    it(`refuses the tag ${JSON.stringify(tag)}, which is not a v2 release tag`, async () => {
      const run = await step({ TAG: tag });

      assertRefused(run, "TAG");
      assert.deepEqual(run.lines, [
        "::error title=Slack message not built::TAG is not a v2 release tag, such as v2.1.0 or " +
          "v2.1.0-rc.1, although every job passed.",
      ]);
    });
  }
});

describe("the alert that a release failed", () => {
  for (const { variable, name, advisory } of RELEASE_JOBS) {
    it(`is ${advisory ? "not " : ""}posted when only ${name} did not pass`, async () => {
      for (const [result, words] of [
        ["failure", "failed"],
        ["cancelled", "was cancelled"],
        ["skipped", "did not run"],
      ] as const) {
        const run = await step({ [variable]: result });

        if (advisory) {
          assert.deepEqual(run.lines, ["Posted that the draft is ready to Slack."], result);
          continue;
        }
        const [text, ...texts] = said(run);
        assert.equal(text, `:x: Release failed: permitio/permit-golang v2.1.0: ${name} ${words}.`);
        assert.ok(texts.at(-1)?.split("\n").includes(`:x: ${name} ${words}`), texts.at(-1));
        assert.deepEqual(run.lines, ["Posted that the release failed to Slack."]);
      }
    });
  }

  it("names the jobs that failed and how each job ended", async () => {
    const run = await step({ ...NOT_RUN, GATES_RESULT: "failure", COVERAGE_RESULT: "failure" });

    assert.deepEqual(said(run), [
      ":x: Release failed: permitio/permit-golang v2.1.0: gates failed; coverage failed.",
      ":x: Release failed: permitio/permit-golang v2.1.0",
      "*The release of v2.1.0 failed*: gates failed; coverage failed. The run's log says why.",
      "*Jobs*\n:white_check_mark: validate\n:warning: gates failed (advisory)\n" +
        ":x: coverage failed\n:x: draft did not run",
    ]);
  });

  it("shows a tag that validate refused as code only", async () => {
    const run = await step({ ...NOT_RUN, TAG: "v2.1", VALIDATE_RESULT: "failure" });
    const [text, title, headline] = said(run);

    assert.equal(text, ":x: Release failed: permitio/permit-golang `v2.1`: validate failed.");
    assert.equal(title, ":x: Release failed: permitio/permit-golang");
    assert.match(headline ?? "", /^\*The release of `v2\.1` failed\*: /);
  });

  const draftLeft =
    " A draft that the run left stays a draft, which only maintainers see: delete it before you " +
    "run the workflow again.";
  for (const [what, env, headline] of [
    [
      "the run was cancelled in gates",
      { ...NOT_RUN, GATES_RESULT: "cancelled" },
      "*The release of v2.1.0 failed*: gates was cancelled. The run's log says why.",
    ],
    [
      "no job ran",
      { ...NOT_RUN, VALIDATE_RESULT: "skipped" },
      "*The release of v2.1.0 failed*: validate, coverage and draft did not run. The run's log " +
        "says why.",
    ],
    [
      "draft failed after it may have created one",
      { DRAFT_RESULT: "failure" },
      `*The release of v2.1.0 failed*: draft failed. The run's log says why.${draftLeft}`,
    ],
  ] as const) {
    it(`says what to do when ${what}`, async () => {
      assert.equal(said(await step(env))[2], headline);
    });
  }

  for (const [name, value] of [
    ["DRAFT_RESULT", "neutral"],
    ["TAG", ""],
  ] as const) {
    it(`is not posted on ${name}=${JSON.stringify(value)}, which is refused`, async () => {
      assertRefused(await step({ VALIDATE_RESULT: "failure", [name]: value }), name);
    });
  }
});

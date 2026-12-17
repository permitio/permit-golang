// Tests for ci-failure-slack.ts: `node --test .github/scripts/ci-failure-slack.test.ts`.
import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { main, SECRET_NAME } from "./ci-failure-slack.ts";
import {
  assertNothingPosted,
  assertRefused,
  RUNNER_ENV,
  runMain,
  said,
  WEBHOOK,
} from "./slack-testing.ts";

/** A push to master whose CI job has `result`, as the notify-gate-failure job gives it. */
const step = (result: string) =>
  runMain(main, { ...RUNNER_ENV, [SECRET_NAME]: WEBHOOK, CI_RESULT: result });

describe("ci-failure-slack.ts", () => {
  for (const [result, words, why] of [
    [
      "failure",
      "failed",
      "A job that CI needs did not pass; the CI job of the run names each one.",
    ],
    [
      "cancelled",
      "was cancelled",
      "The run was cancelled before CI finished, so this commit has no result.",
    ],
    ["skipped", "did not run", "CI did not run, so this commit has no result."],
  ] as const) {
    it(`alerts that CI ${words} on master, and says why`, async () => {
      const run = await step(result);

      assert.deepEqual(said(run), [
        `:rotating_light: permitio/permit-golang: CI ${words} on master.`,
        `:rotating_light: CI ${words}: permitio/permit-golang`,
        `:x: *CI ${words} on a push to master.* ${why}`,
      ]);
      assert.deepEqual(run.lines, ["Posted the CI alert to Slack."]);
    });
  }

  it("posts nothing when CI passed", async () => {
    assertNothingPosted(await step("success"), "CI passed, so nothing is posted.");
  });

  it("refuses a CI_RESULT that is not a job's result", async () => {
    assertRefused(await step("failed"), "CI_RESULT");
  });
});

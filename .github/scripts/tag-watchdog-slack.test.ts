// Tests for tag-watchdog-slack.ts: `node --test .github/scripts/tag-watchdog-slack.test.ts`.
import assert from "node:assert/strict";
import { describe, it } from "node:test";

import {
  assertNothingPosted,
  assertRefused,
  RUNNER_ENV,
  runMain,
  said,
  WEBHOOK,
} from "./slack-testing.ts";
import { main, SECRET_NAME } from "./tag-watchdog-slack.ts";

const GUIDE =
  "<https://github.com/permitio/permit-golang/blob/master/CONTRIBUTING.md" +
  "#tags-created-by-hand|Tags created by hand>";

/** A push of a tag whose watchdog found two tags, as the notify job gives it, with `env`. */
const step = (env: Readonly<Record<string, string>> = {}) =>
  runMain(main, {
    ...RUNNER_ENV,
    GITHUB_REF_NAME: "v2.1.0",
    [SECRET_NAME]: WEBHOOK,
    WATCHDOG_RESULT: "failure",
    CHECK_EXIT: "1",
    TAGS: "v2.1.0 v9.0.0",
    ...env,
  });

describe("tag-watchdog-slack.ts", () => {
  it("alerts with the tags that the release rules did not publish, and what to do", async () => {
    const run = await step();

    assert.deepEqual(said(run), [
      ":rotating_light: Security alert: permitio/permit-golang has 2 tags that the release " +
        "rules did not publish.",
      ":rotating_light: Security alert: a tag that the release rules did not publish in " +
        "permitio/permit-golang",
      ":x: *The tag watchdog found 2 tags that the release rules did not publish*: `v2.1.0`, " +
        "`v9.0.0`. The run's log says why for each one.",
      `What to do: ${GUIDE}.`,
    ]);
    assert.deepEqual(run.lines, ["Posted the tag watchdog alert to Slack."]);
  });

  it("names the first 10 tags and counts the rest", async () => {
    const tags = Array.from({ length: 13 }, (_, n) => `v0.0.${n}`).join(" ");

    assert.match(said(await step({ TAGS: tags }))[2] ?? "", /found 13 .*`v0\.0\.9` and 3 more\. /);
  });

  it("says a tag when releasecheck found one but named none", async () => {
    assert.equal(
      said(await step({ TAGS: "" }))[2],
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
      "the job was cancelled before releasecheck ended",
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
    it(`alerts that the tags were not checked when ${what}`, async () => {
      assert.deepEqual(said(await step(env)), [
        ":rotating_light: Security alert: the tag watchdog of permitio/permit-golang did not " +
          `complete: ${why}.`,
        ":rotating_light: Security alert: the tag watchdog did not complete in " +
          "permitio/permit-golang",
        `:x: *The tags were not checked*: ${why}. There is no result, which is not a clean one. ` +
          "Read the log, then run the workflow CI (scheduled) by hand in the mode `security`, " +
          "which checks every tag from `master`.",
        `How the watchdog works: ${GUIDE}.`,
      ]);
    });
  }

  it("posts nothing when the watchdog passed", async () => {
    assertNothingPosted(
      await step({ WATCHDOG_RESULT: "success", CHECK_EXIT: "0", TAGS: "" }),
      "The tag watchdog passed, so nothing is posted.",
    );
  });

  for (const [name, value] of [
    ["WATCHDOG_RESULT", "failed"],
    ["CHECK_EXIT", "one"],
  ] as const) {
    it(`refuses ${name}=${value}`, async () => {
      assertRefused(await step({ [name]: value }), name);
    });
  }
});

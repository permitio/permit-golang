// Tests for scratch-env-sweep-slack.ts:
// `node --test .github/scripts/scratch-env-sweep-slack.test.ts`.
// The counts and the mode are the outputs that scratchenvs sweep writes; its own tests
// (tools/cmd/scratchenvs) check that it writes them, and cicheck that the notify job of
// scratch-env-sweep.yml runs after the sweep job on the runs this script expects.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { describe, it } from "node:test";

import { main, OLDER_THAN_HOURS, SECRET_NAME } from "./scratch-env-sweep-slack.ts";
import {
  assertNothingPosted,
  assertRefused,
  RUNNER_ENV,
  runMain,
  said,
  WEBHOOK,
} from "./slack-testing.ts";

const WORKFLOW = join(import.meta.dirname, "..", "workflows", "scratch-env-sweep.yml");
const GUIDE =
  "<https://github.com/permitio/permit-golang/blob/master/CONTRIBUTING.md" +
  "#leftover-scratch-environments|Leftover scratch environments>";
const MANUAL = { GITHUB_EVENT_NAME: "workflow_dispatch" };
const NO_COUNTS = { FOUND: "", DELETED: "", FAILED: "" };

/** A scheduled sweep that found no leftover, as the sweep job's outputs give it, with `env`. */
const step = (env: Readonly<Record<string, string>> = {}) =>
  runMain(main, {
    ...RUNNER_ENV,
    GITHUB_EVENT_NAME: "schedule",
    [SECRET_NAME]: WEBHOOK,
    SWEEP_RESULT: "success",
    SWEEP_EXIT: "0",
    FOUND: "0",
    DELETED: "0",
    FAILED: "0",
    MODE: "list",
    ...env,
  });

describe("scratch-env-sweep-slack.ts", () => {
  it("posts nothing for a scheduled sweep that found no leftover", async () => {
    assertNothingPosted(
      await step(),
      "The scheduled sweep found no leftover, so nothing is posted.",
    );
  });

  for (const [what, env, posts, texts] of [
    [
      "a pass for a manual run that found none, with the age it looked past",
      { ...MANUAL, MODE: "delete" },
      "the sweep result",
      [
        ":white_check_mark: No leftover scratch environments in permitio/permit-golang.",
        ":white_check_mark: *No leftover scratch environments in permitio/permit-golang*. The " +
          "CI project holds no gosdk-ci environment older than 6 hours.",
        `How the sweep works: ${GUIDE}.`,
      ],
    ],
    [
      "a notice when it only listed the leftovers",
      { FOUND: "1" },
      "the sweep notice",
      [
        ":information_source: 1 leftover scratch environment found in permitio/permit-golang, " +
          "none deleted.",
        ":information_source: *1 leftover scratch environment found in permitio/permit-golang, " +
          "none deleted*. This run only lists them, in its job summary. Once an admin sets the " +
          "repository variable `SCRATCH_ENV_SWEEP` to `delete`, every scheduled run deletes " +
          "them, and so does a manual run with `delete` ticked.",
        `What to do: ${GUIDE}.`,
      ],
    ],
    [
      "plainly that it deleted the leftovers",
      { FOUND: "4", DELETED: "4", MODE: "delete" },
      "the sweep result",
      [
        ":wastebasket: 4 leftover scratch environments deleted in permitio/permit-golang.",
        ":wastebasket: *4 leftover scratch environments deleted in permitio/permit-golang*. CI " +
          "runs left them in the CI project. The job summary lists them; the warning of each " +
          "run's delete step says why it failed.",
        `What to do: ${GUIDE}.`,
      ],
    ],
    [
      "an alert when a leftover it tried to delete may still exist, with the counts",
      {
        ...MANUAL,
        SWEEP_RESULT: "failure",
        SWEEP_EXIT: "1",
        FOUND: "3",
        DELETED: "2",
        FAILED: "1",
        MODE: "delete",
      },
      "the sweep alert",
      [
        ":rotating_light: Leftover scratch environments could not all be deleted in " +
          "permitio/permit-golang: 3 found, 2 deleted, 1 still there.",
        ":rotating_light: Leftover scratch environments could not all be deleted: " +
          "permitio/permit-golang",
        ":x: *3 found, 2 deleted, 1 still there.* The job summary says what the API answered " +
          "for each one still there.",
        `What to do: ${GUIDE}.`,
      ],
    ],
  ] as const) {
    it(`posts ${what}`, async () => {
      const run = await step(env);

      assert.deepEqual(said(run), texts);
      assert.deepEqual(run.lines, [`Posted ${posts} to Slack.`]);
    });
  }

  // Each of these could read as a clean sweep, or as leftovers that were handled.
  const didNotRun =
    "scratchenvs did not run: the secret `PERMITIO_SDK_CI_PROJECT_API_KEY` is not set or is not " +
    "a project's key, the CI project's environments could not be listed, or the job summary " +
    "could not be written";
  for (const [what, env, why] of [
    [
      "scratchenvs did not run",
      { SWEEP_RESULT: "failure", SWEEP_EXIT: "2", ...NO_COUNTS },
      didNotRun,
    ],
    [
      "scratchenvs exited 2 after it listed, as when the summary failed",
      { SWEEP_RESULT: "failure", SWEEP_EXIT: "2", FOUND: "2", DELETED: "2", MODE: "delete" },
      didNotRun,
    ],
    [
      "the sweep job was cancelled before scratchenvs wrote its result",
      { SWEEP_RESULT: "cancelled", SWEEP_EXIT: "", ...NO_COUNTS, MODE: "" },
      "the sweep job was cancelled before scratchenvs wrote its result",
    ],
    [
      "scratchenvs exited 1 with no counts",
      { SWEEP_RESULT: "failure", SWEEP_EXIT: "1", ...NO_COUNTS, MODE: "delete" },
      "scratchenvs exited 1 without writing its counts",
    ],
    [
      "scratchenvs exited 1 with no leftover that it could not delete",
      { SWEEP_RESULT: "failure", SWEEP_EXIT: "1", FOUND: "3", DELETED: "3", MODE: "delete" },
      "scratchenvs exited 1 without writing its counts",
    ],
    ["the job passed with no counts", NO_COUNTS, "scratchenvs exited 0 without writing its counts"],
    [
      "the job passed with no mode",
      { FOUND: "2", MODE: "" },
      "scratchenvs exited 0 without writing its counts",
    ],
    [
      "the job failed after scratchenvs exited 0",
      { SWEEP_RESULT: "failure" },
      "scratchenvs exited 0 without writing its counts",
    ],
  ] as const) {
    it(`alerts that the sweep did not complete when ${what}`, async () => {
      assert.deepEqual(said(await step(env)), [
        ":rotating_light: Scratch environment sweep did not complete in permitio/permit-golang: " +
          `${why}.`,
        ":rotating_light: Scratch environment sweep did not complete: permitio/permit-golang",
        `:x: *The sweep did not run to the end*: ${why}. There is no result, which is not a ` +
          "clean one. Read the log and run the workflow again.",
        `What to do: ${GUIDE}.`,
      ]);
    });
  }

  it("words the age that scratch-env-sweep.yml passes to scratchenvs sweep", async () => {
    const ages = [...(await readFile(WORKFLOW, "utf8")).matchAll(/-older-than-hours[= ](\d+)/g)];

    assert.deepEqual(
      ages.map((match) => Number(match[1])),
      [OLDER_THAN_HOURS],
    );
  });

  for (const [name, env] of [
    ["SWEEP_RESULT", { SWEEP_RESULT: "neutral" }],
    ["SWEEP_EXIT", { SWEEP_EXIT: "one" }],
    ["FOUND", { FOUND: "-1" }],
    ["FOUND, DELETED and FAILED", { FAILED: "" }],
    ["MODE", { MODE: "Delete" }],
  ] as const) {
    it(`refuses ${JSON.stringify(env)}`, async () => {
      assertRefused(await step(env), name);
    });
  }
});

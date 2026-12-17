// Tests for spec-drift-slack.ts: `node --test .github/scripts/spec-drift-slack.test.ts`.
import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { main, modelsCheck, SECRET_NAME, specsCheck } from "./spec-drift-slack.ts";
import { assertRefused, RUNNER_ENV, runMain, said, WEBHOOK } from "./slack-testing.ts";

/** What specsnap -check-live prints, ending with its verdict. */
function specsnap(verdict: string): string {
  return (
    "control-plane: PASS: the live spec matches the snapshot\n" +
    "pdp-cloud: PASS: the live spec matches the snapshot\n" +
    `${verdict}\n`
  );
}

/** What go test prints for the drift tests when one failed, having logged `lines`. */
function failedTest(...lines: readonly string[]): string {
  const logged = ["the spec control-plane.json from the live snapshots", ...lines];
  return (
    "--- FAIL: TestRepositoryModels (0.01s)\n" +
    logged.map((line) => `    drift_test.go:153: ${line}\n`).join("") +
    "FAIL\nFAIL\texample.com/tools/drift\t0.567s\n"
  );
}

const SPECS_PASSED = specsnap("PASS: the 3 live specs and images match lock.json");
const SPECS_DRIFT = specsnap("FAIL: drift in control-plane");
const SPECS_DID_NOT_RUN = specsnap("DID NOT RUN: did not complete for pdp-cloud");
const SPECS_MIXED = specsnap("DID NOT RUN: did not complete for pdp-cloud; drift in control-plane");
const FINDING = "DRIFT: model User field email: the spec has no such property";
const NOT_RUN = "DID NOT RUN: Tenant: the keyword dependentSchemas";

describe("specsCheck", () => {
  for (const [what, outcome, report, state, detail] of [
    ["passes", "success", SPECS_PASSED, "passed", "the 3 live specs and images match lock.json"],
    ["finds drift", "failure", SPECS_DRIFT, "drift", "drift in control-plane"],
    [
      "has no result when a spec did not complete",
      "failure",
      SPECS_DID_NOT_RUN,
      "no-result",
      "did not complete for pdp-cloud",
    ],
    [
      "finds drift that the verdict names beside a spec that did not complete",
      "failure",
      SPECS_MIXED,
      "drift",
      "did not complete for pdp-cloud; drift in control-plane",
    ],
    // No result when the outcome and the verdict disagree, or there is no verdict.
    [
      "does not pass on a verdict of drift",
      "success",
      SPECS_DRIFT,
      "no-result",
      "the step that runs specsnap passed",
    ],
    [
      "does not pass on a step that failed",
      "failure",
      SPECS_PASSED,
      "no-result",
      "the step that runs specsnap failed",
    ],
    [
      "has no result when the job set no outcome",
      null,
      null,
      "no-result",
      "the step that runs specsnap did not run",
    ],
    [
      "does not pass without a report",
      "success",
      null,
      "no-result",
      "the job uploaded no output of the step that runs specsnap",
    ],
  ] as const) {
    it(what, () => {
      assert.deepEqual(specsCheck(outcome, report), { state, detail });
    });
  }
});

describe("modelsCheck", () => {
  const notRun = "a test did not run: Tenant: the keyword dependentSchemas";
  for (const [what, outcome, report, state, detail] of [
    ["passes on success, whatever go test printed", "success", null, "passed", null],
    ["finds drift that a test printed", "failure", failedTest(FINDING), "drift", null],
    ["has no result when a check did not run", "failure", failedTest(NOT_RUN), "no-result", notRun],
    [
      "finds drift printed beside a check that did not run",
      "failure",
      failedTest(FINDING, NOT_RUN),
      "drift",
      notRun,
    ],
    ["finds drift in a failed test that marked nothing", "failure", failedTest(), "drift", null],
    [
      "has no result when the step failed without a test result",
      "failure",
      "go: downloading failed\n",
      "no-result",
      "the step that runs the drift tests failed",
    ],
    [
      "has no result when the job set no outcome",
      null,
      null,
      "no-result",
      "the step that runs the drift tests did not run",
    ],
  ] as const) {
    it(what, () => {
      assert.deepEqual(modelsCheck(outcome, report), { state, detail });
    });
  }
});

describe("spec-drift-slack.ts", () => {
  // A Monday, as the weekly cron runs.
  const monday = new Date("2026-12-14T06:41:00Z");

  /** The step after a spec-drift job that failed, with what its checks gave. */
  function step(
    [specsOutcome, specs]: readonly [string, string],
    [modelsOutcome, models]: readonly [string, string],
    { job = "failure", now = monday }: { job?: string; now?: Date } = {},
  ) {
    const env = {
      ...RUNNER_ENV,
      [SECRET_NAME]: WEBHOOK,
      SPEC_DRIFT_RESULT: job,
      SPECS_OUTCOME: specsOutcome,
      MODELS_OUTCOME: modelsOutcome,
    };
    const files = { SPECS_REPORT: specs, MODELS_REPORT: models };
    return runMain((io) => main(io, now), env, { files });
  }

  const specsPassed = ["success", SPECS_PASSED] as const;
  const modelsPassed = ["success", "ok  \texample.com/tools/drift\t1.234s\n"] as const;
  const specsPassedLine =
    ":white_check_mark: *Specs*: the 3 live specs and images match lock.json.";
  const modelsDriftLine =
    ":x: *Models*: they do not match the live specs; the tests of `tools/drift` in the run say " +
    "where.";
  const partlyLiveLine =
    ":white_check_mark: *Models*: they match the specs that specsnap wrote, and `tools/specs` " +
    "for the rest.";

  it("posts a notice when both checks passed", async () => {
    const run = await step(specsPassed, modelsPassed, { job: "success" });

    assert.deepEqual(said(run), [
      ":white_check_mark: permitio/permit-golang: the spec drift check passed.",
      ":white_check_mark: *Spec drift check passed: permitio/permit-golang*.",
      `${specsPassedLine}\n:white_check_mark: *Models*: they match the live specs.`,
    ]);
    assert.deepEqual(run.lines, ["Posted the spec drift notice to Slack."]);
  });

  for (const [what, specs, models, checks, fixes] of [
    [
      "the specs drifted",
      ["failure", SPECS_DRIFT],
      modelsPassed,
      ":x: *Specs*: drift in control-plane.\n" +
        ":white_check_mark: *Models*: they match the live specs.",
      "refresh `tools/specs`",
    ],
    [
      "a spec drifted and another did not complete",
      ["failure", SPECS_MIXED],
      modelsPassed,
      `:x: *Specs*: did not complete for pdp-cloud; drift in control-plane.\n${partlyLiveLine}`,
      "refresh `tools/specs`",
    ],
    [
      "the models drifted and a drift test did not run",
      specsPassed,
      ["failure", failedTest(FINDING, NOT_RUN)],
      `${specsPassedLine}\n${modelsDriftLine} Also, a test did not run: Tenant: the keyword ` +
        "dependentSchemas.",
      "fix the models or the allowlist",
    ],
    [
      "the models drifted and the specs have no result",
      ["failure", SPECS_DID_NOT_RUN],
      ["failure", failedTest(FINDING)],
      `:x: *Specs*: no result: did not complete for pdp-cloud.\n${modelsDriftLine}`,
      "fix the models or the allowlist",
    ],
    [
      "both drifted",
      ["failure", SPECS_DRIFT],
      ["failure", failedTest(FINDING)],
      `:x: *Specs*: drift in control-plane.\n${modelsDriftLine}`,
      "refresh `tools/specs` and fix the models or the allowlist",
    ],
  ] as const) {
    it(`alerts, giving the owner 7 days to fix it, when ${what}`, async () => {
      const run = await step(specs, models);

      assert.deepEqual(said(run), [
        ":rotating_light: permitio/permit-golang: spec drift found.",
        ":rotating_light: Spec drift found: permitio/permit-golang",
        checks,
        `The owner, @permitio/r-d, must ${fixes} in a pull request by *2026-12-21*.`,
      ]);
      assert.deepEqual(run.lines, ["Posted the spec drift alert to Slack."]);
    });
  }

  for (const [what, specs, models, job, checks] of [
    [
      "the specs have no result",
      ["failure", SPECS_DID_NOT_RUN],
      modelsPassed,
      "failure",
      `:x: *Specs*: no result: did not complete for pdp-cloud.\n${partlyLiveLine}`,
    ],
    [
      "a drift test did not run",
      specsPassed,
      ["failure", failedTest(NOT_RUN)],
      "failure",
      `${specsPassedLine}\n:x: *Models*: no result: a test did not run: Tenant: the keyword ` +
        "dependentSchemas.",
    ],
    [
      "the job was cancelled after both checks passed",
      specsPassed,
      modelsPassed,
      "cancelled",
      `${specsPassedLine}\n:white_check_mark: *Models*: they match the live specs.`,
    ],
  ] as const) {
    it(`alerts that the check did not complete when ${what}`, async () => {
      assert.deepEqual(said(await step(specs, models, { job })), [
        ":rotating_light: permitio/permit-golang: spec drift check did not complete.",
        ":rotating_light: Spec drift check did not complete: permitio/permit-golang",
        checks,
        `The spec-drift job ${job === "failure" ? "failed" : "was cancelled"}. The owner, ` +
          "@permitio/r-d, finds why in the run.",
      ]);
    });
  }

  it("ends a line with one full stop when a check's words end with one or are cut", async () => {
    const run = await step(
      ["failure", specsnap(`FAIL: ${"drift ".repeat(80)}`)],
      ["failure", failedTest("DID NOT RUN: a keyword it lacks.")],
    );

    assert.match(said(run)[2] ?? "", /drift ?…\n.* a keyword it lacks\.$/);
  });

  it("counts the 7 days from the clock when it is given no time", async () => {
    const env = {
      ...RUNNER_ENV,
      [SECRET_NAME]: WEBHOOK,
      SPEC_DRIFT_RESULT: "failure",
      SPECS_OUTCOME: "failure",
      MODELS_OUTCOME: "success",
    };
    const files = { SPECS_REPORT: SPECS_DRIFT, MODELS_REPORT: "" };
    // The day in 7 days, read before and after main, which reads the clock between: a run that
    // crosses 00:00 UTC gives either.
    const dayIn7 = () => new Date(Date.now() + 7 * 24 * 60 * 60 * 1000).toISOString().slice(0, 10);
    const before = dayIn7();
    const fixLine = said(await runMain(main, env, { files })).at(-1) ?? "";

    assert.ok(
      [before, dayIn7()].some((day) => fixLine.endsWith(`by *${day}*.`)),
      fixLine,
    );
  });

  for (const [name, specs, models, job] of [
    ["SPEC_DRIFT_RESULT", specsPassed, modelsPassed, ""],
    ["SPECS_OUTCOME", ["passed", SPECS_PASSED], modelsPassed, "success"],
    ["MODELS_OUTCOME", specsPassed, ["ok", ""], "success"],
  ] as const) {
    it(`refuses a ${name} that is not a result`, async () => {
      assertRefused(await step(specs, models, { job }), name);
    });
  }
});

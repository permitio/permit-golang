// Tests for spec-drift-slack.ts: `node --test .github/scripts/spec-drift-slack.test.ts`.
import assert from "node:assert/strict";
import { mkdtemp, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { describe, it } from "node:test";

import {
  buildSpecDriftMessage,
  type Check,
  main,
  modelsCheck,
  readSpecDriftRun,
  SECRET_NAME,
  specsCheck,
} from "./spec-drift-slack.ts";
import { JOB_RESULTS, type JobResult, runContext, type SlackPayload, validatePayload } from
  "./slack.ts";
import { posted, recordingIo, RUNNER_ENV, WEBHOOK } from "./slack-testing.ts";

/** What specsnap -check-live prints, ending with its verdict. */
function specsnap(verdict: string): string {
  return (
    "control-plane: PASS: the live spec matches the snapshot\n" +
    "pdp-cloud: PASS: the live spec matches the snapshot\n" +
    `${verdict}\n`
  );
}

const SPECS_PASSED = specsnap("PASS: the 3 live specs and images match lock.json");
const SPECS_DRIFT = specsnap("FAIL: drift in control-plane");
const SPECS_DID_NOT_RUN = specsnap("DID NOT RUN: did not complete for pdp-cloud");
const MODELS_PASSED = "ok  \texample.com/tools/drift\t1.234s\n";
const MODELS_DRIFT =
  "--- FAIL: TestModelsMatchSpecs (0.01s)\n    drift_test.go:90: User: field email is gone\n" +
  "FAIL\nFAIL\texample.com/tools/drift\t0.567s\n";
const MODELS_DID_NOT_RUN =
  "--- FAIL: TestModelsMatchSpecs (0.00s)\n" +
  "    drift_test.go:65: DID NOT RUN: open specs/pdp-cloud.json: no such file\nFAIL\n";

const CONTEXT = runContext(RUNNER_ENV);
// A Monday, as the weekly cron runs.
const NOW = new Date("2026-12-14T06:41:00Z");
const dir = await mkdtemp(join(tmpdir(), "spec-drift-slack-test-"));
const MISSING = join(dir, "missing.txt");

async function reportFile(text: string): Promise<string> {
  const path = join(dir, `report-${Math.random().toString(36).slice(2)}.txt`);
  await writeFile(path, text);
  return path;
}

const PASSED: Check = { state: "passed", detail: null };

function build(specs: Check, models: Check, job: JobResult = "failure") {
  return buildSpecDriftMessage({ context: CONTEXT, job, specs, models, now: NOW });
}

function texts(payload: SlackPayload): string[] {
  return payload.blocks.flatMap((block) => {
    if (block.type === "section" && "text" in block) {
      return [block.text.text];
    }
    return block.type === "header" ? [block.text.text] : [];
  });
}

describe("specsCheck", () => {
  it("reads specsnap's verdict from its last line", () => {
    assert.deepEqual(specsCheck("success", SPECS_PASSED), {
      state: "passed",
      detail: "the 3 live specs and images match lock.json",
    });
    assert.deepEqual(specsCheck("failure", SPECS_DRIFT), {
      state: "drift",
      detail: "drift in control-plane",
    });
    assert.deepEqual(specsCheck("failure", SPECS_DID_NOT_RUN), {
      state: "no-result",
      detail: "did not complete for pdp-cloud",
    });
  });

  it("has no result when the outcome and the verdict disagree, or the job set no outcome", () => {
    for (const [outcome, report, detail] of [
      ["success", SPECS_DRIFT, "the step that runs specsnap passed"],
      ["failure", SPECS_PASSED, "the step that runs specsnap failed"],
      ["failure", "go: build failed\n", "the step that runs specsnap failed"],
      ["cancelled", SPECS_PASSED, "the step that runs specsnap was cancelled"],
      [null, null, "the step that runs specsnap did not run"],
      ["success", null, "the job uploaded no output of the step that runs specsnap"],
    ] as const) {
      assert.deepEqual(specsCheck(outcome, report), { state: "no-result", detail });
    }
  });
});

describe("modelsCheck", () => {
  it("passes on success, whatever go test printed", () => {
    assert.deepEqual(modelsCheck("success", MODELS_PASSED), PASSED);
    assert.deepEqual(modelsCheck("success", null), PASSED);
  });

  it("finds drift in a failed test, and a test that did not run first", () => {
    assert.deepEqual(modelsCheck("failure", MODELS_DRIFT), { state: "drift", detail: null });
    assert.deepEqual(modelsCheck("failure", MODELS_DID_NOT_RUN), {
      state: "no-result",
      detail: "a test did not run: open specs/pdp-cloud.json: no such file",
    });
  });

  it("has no result when the step failed without a test result, or did not run", () => {
    for (const [outcome, report, detail] of [
      ["failure", "go: downloading failed\n", "the step that runs the drift tests failed"],
      ["failure", null, "the step that runs the drift tests failed"],
      ["skipped", null, "the step that runs the drift tests did not run"],
      [null, null, "the step that runs the drift tests did not run"],
    ] as const) {
      assert.deepEqual(modelsCheck(outcome, report), { state: "no-result", detail });
    }
  });
});

describe("buildSpecDriftMessage", () => {
  it("posts a notice when both checks passed", () => {
    const { level, payload } = build(specsCheck("success", SPECS_PASSED), PASSED, "success");

    assert.equal(level, "notice");
    assert.equal(payload.text, ":white_check_mark: permitio/permit-golang: the spec drift " +
      "check passed.");
    assert.deepEqual(texts(payload), [
      ":white_check_mark: *Spec drift check passed: permitio/permit-golang*.",
      ":white_check_mark: *Specs*: the 3 live specs and images match lock.json.\n" +
        ":white_check_mark: *Models*: they match the live specs.",
    ]);
    assert.deepEqual(validatePayload(payload), payload);
  });

  it("gives the owner 7 days to refresh tools/specs when the specs drifted", () => {
    const { level, payload } = build(specsCheck("failure", SPECS_DRIFT), PASSED);

    assert.equal(level, "alert");
    assert.equal(payload.text, ":rotating_light: permitio/permit-golang: spec drift found.");
    assert.deepEqual(texts(payload), [
      ":rotating_light: Spec drift found: permitio/permit-golang",
      ":x: *Specs*: drift in control-plane.\n" +
        ":white_check_mark: *Models*: they match the live specs.",
      "The owner, @permitio/r-d, must refresh `tools/specs` in a pull request by *2026-12-21*.",
    ]);
  });

  it("gives the owner 7 days to fix the models when only they drifted", () => {
    const { payload } = build(specsCheck("success", SPECS_PASSED), modelsCheck("failure",
      MODELS_DRIFT));

    assert.deepEqual(texts(payload).slice(1), [
      ":white_check_mark: *Specs*: the 3 live specs and images match lock.json.\n" +
        ":x: *Models*: they do not match the live specs; the tests of `tools/drift` in the run " +
        "say where.",
      "The owner, @permitio/r-d, must fix the models or the allowlist in a pull request by " +
        "*2026-12-21*.",
    ]);
  });

  it("names both fixes when both drifted, and counts 7 days across a month", () => {
    const { payload } = buildSpecDriftMessage({
      context: CONTEXT,
      job: "failure",
      specs: specsCheck("failure", SPECS_DRIFT),
      models: modelsCheck("failure", MODELS_DRIFT),
      now: new Date("2026-12-28T23:59:00Z"),
    });

    assert.equal(texts(payload)[2], "The owner, @permitio/r-d, must refresh `tools/specs` and " +
      "fix the models or the allowlist in a pull request by *2027-01-04*.");
  });

  it("alerts on drift even when the other check has no result", () => {
    const { payload } = build(specsCheck("failure", SPECS_DID_NOT_RUN), modelsCheck("failure",
      MODELS_DRIFT));

    assert.equal(texts(payload)[0], ":rotating_light: Spec drift found: permitio/permit-golang");
    assert.match(texts(payload)[1] ?? "", /^:x: \*Specs\*: no result: did not complete for /);
    assert.match(texts(payload)[2] ?? "", /must fix the models or the allowlist in a pull/);
  });

  it("says the check did not complete, and why, when a check has no result", () => {
    const { level, payload } = build(specsCheck("failure", SPECS_DID_NOT_RUN), PASSED);

    assert.equal(level, "alert");
    assert.equal(payload.text, ":rotating_light: permitio/permit-golang: spec drift check did " +
      "not complete.");
    assert.deepEqual(texts(payload), [
      ":rotating_light: Spec drift check did not complete: permitio/permit-golang",
      ":x: *Specs*: no result: did not complete for pdp-cloud.\n" +
        ":white_check_mark: *Models*: they match the specs that specsnap wrote, and " +
        "`tools/specs` for the rest.",
      "The spec-drift job failed. The owner, @permitio/r-d, finds why in the run.",
    ]);
  });

  it("says a drift test did not run", () => {
    const { payload } = build(specsCheck("success", SPECS_PASSED), modelsCheck("failure",
      MODELS_DID_NOT_RUN));

    assert.equal(texts(payload)[0], ":rotating_light: Spec drift check did not complete: " +
      "permitio/permit-golang");
    assert.match(texts(payload)[1] ?? "", /\n:x: \*Models\*: no result: a test did not run: open /);
  });

  for (const job of JOB_RESULTS.filter((result) => result !== "success")) {
    it(`alerts when both checks passed but the job ${job === "skipped" ? "did not run" :
      `ended ${job}`}`, () => {
      const { level, payload } = build(specsCheck("success", SPECS_PASSED), PASSED, job);

      assert.equal(level, "alert");
      assert.match(texts(payload)[0] ?? "", /did not complete/);
      assert.deepEqual(validatePayload(payload), payload);
    });
  }

  it("keeps what the checks printed inert when it tries to ping, link or format", () => {
    const planted = "<!channel> @here *bold* <https://evil.example|x> & `code`";
    const { payload } = build(specsCheck("failure", specsnap(`FAIL: ${planted}`)),
      modelsCheck("failure", `    x_test.go:1: DID NOT RUN: ${planted}\n`));

    assert.deepEqual(validatePayload(payload), payload);
    const json = JSON.stringify(payload);
    assert.ok(!json.includes("<!channel>"), json);
    assert.ok(!json.includes("<https://evil.example"), json);
    assert.doesNotMatch(json, /@(?:channel|here)\b/);
  });

  it("ends a line with one full stop, after a check's words that end with one or are cut", () => {
    const { payload } = build(specsCheck("failure", specsnap(`FAIL: ${"drift ".repeat(80)}`)),
      modelsCheck("failure", "    x_test.go:1: DID NOT RUN: a keyword it lacks.\n"));
    const [specs, models] = (texts(payload)[1] ?? "").split("\n");

    assert.match(specs ?? "", /drift ?…$/);
    assert.match(models ?? "", /a keyword it lacks\.$/);
  });
});

describe("main", () => {
  const env = async (): Promise<Record<string, string>> => ({
    ...RUNNER_ENV,
    [SECRET_NAME]: WEBHOOK,
    SPEC_DRIFT_RESULT: "success",
    SPECS_OUTCOME: "success",
    MODELS_OUTCOME: "success",
    SPECS_REPORT: await reportFile(SPECS_PASSED),
    MODELS_REPORT: await reportFile(MODELS_PASSED),
  });

  it("posts the notice to the R&D webhook", async () => {
    const { io, recorded } = recordingIo(await env());

    assert.equal(await main(io, NOW), 0);
    assert.deepEqual(recorded.lines, ["Posted the spec drift notice to Slack."]);
    assert.deepEqual(recorded.calls.map((call) => call.url), [WEBHOOK]);
    assert.deepEqual(posted(recorded), [
      buildSpecDriftMessage(await readSpecDriftRun(await env(), NOW)).payload,
    ]);
  });

  it("posts the alert when the job stopped before the checks", async () => {
    const { io, recorded } = recordingIo({
      ...(await env()),
      SPEC_DRIFT_RESULT: "failure",
      SPECS_OUTCOME: "",
      MODELS_OUTCOME: "",
      SPECS_REPORT: MISSING,
      MODELS_REPORT: MISSING,
    });

    assert.equal(await main(io, NOW), 0);
    assert.deepEqual(recorded.lines, ["Posted the spec drift alert to Slack."]);
    assert.match(JSON.stringify(posted(recorded)), /specsnap did not run/);
  });

  it("counts the day to fix drift by from the clock when it is given none", async () => {
    const { io, recorded } = recordingIo({
      ...(await env()),
      SPEC_DRIFT_RESULT: "failure",
      SPECS_OUTCOME: "failure",
      SPECS_REPORT: await reportFile(SPECS_DRIFT),
    });
    const day = new Date(Date.now() + 7 * 24 * 60 * 60 * 1000).toISOString().slice(0, 10);

    assert.equal(await main(io), 0);
    assert.ok(JSON.stringify(posted(recorded)).includes(`by *${day}*`));
  });

  it("fails without the webhook on permitio/permit-golang, and posts nothing", async () => {
    const { io, recorded } = recordingIo({ ...(await env()), [SECRET_NAME]: "" });

    assert.equal(await main(io, NOW), 1);
    assert.match(recorded.lines[0] ?? "", /^::error title=Slack not configured::/);
    assert.equal(recorded.calls.length, 0);
  });

  for (const [what, change] of [
    ["SPEC_DRIFT_RESULT is not set", { SPEC_DRIFT_RESULT: "" }],
    ["SPECS_OUTCOME is not a step outcome", { SPECS_OUTCOME: "passed" }],
    ["MODELS_OUTCOME is not a step outcome", { MODELS_OUTCOME: "ok" }],
    ["SPECS_REPORT is not set", { SPECS_REPORT: "" }],
    ["MODELS_REPORT names a directory", { MODELS_REPORT: dir }],
  ] as const) {
    it(`exits 2, posting nothing, when ${what}`, async () => {
      const { io, recorded } = recordingIo({ ...(await env()), ...change });

      assert.equal(await main(io, NOW), 2);
      assert.match(recorded.lines[0] ?? "", /^::error title=Slack message not built::(SPEC|MOD)/);
      assert.equal(recorded.calls.length, 0);
    });
  }
});

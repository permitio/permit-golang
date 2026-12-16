// Tests for bench-slack.ts: `node --test .github/scripts/bench-slack.test.ts`.
import assert from "node:assert/strict";
import { mkdtemp, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { describe, it } from "node:test";

import { benchReport, buildBenchAlert, main, readBenchRun, SECRET_NAME } from "./bench-slack.ts";
import {
  ended,
  JOB_RESULTS,
  type JobResult,
  runContext,
  type SlackPayload,
  validatePayload,
} from "./slack.ts";
import { posted, recordingIo, RUNNER_ENV, WEBHOOK } from "./slack-testing.ts";

/** What benchreport prints: its table, then its verdict. */
function benchreport(verdict: string): string {
  return (
    "benchmark         unit       previous  current  change\n" +
    "BenchmarkCheck-4  ns/op      4000      5000     +25.0%, over 20%\n" +
    "BenchmarkCheck-4  allocs/op  40        40       +0.0%\n" +
    `benchreport: ${verdict}\n`
  );
}

const PASS_VERDICT =
  "PASS: no median more than 20% higher in ns/op or allocs/op in the 4 " + "benchmarks compared";
const NO_PREVIOUS_VERDICT =
  "NO PREVIOUS RESULT: previous.txt does not exist; there is nothing " +
  "to compare the 4 benchmarks with";
const PASSED = benchreport(PASS_VERDICT);
const NO_PREVIOUS = benchreport(NO_PREVIOUS_VERDICT);
const REGRESSED = benchreport(
  "REGRESSION: BenchmarkCheck-4 ns/op +25.0% (4000 -> 5000); " +
    "BenchmarkBulkCheck/checks=100-4 allocs/op +30.0% (1200 -> 1560)",
);
const DID_NOT_RUN = benchreport("DID NOT RUN: current.txt holds no benchmark result");

const CONTEXT = runContext(RUNNER_ENV);
const dir = await mkdtemp(join(tmpdir(), "bench-slack-test-"));
const MISSING = join(dir, "missing.txt");

async function reportFile(text: string): Promise<string> {
  const path = join(dir, `report-${Math.random().toString(36).slice(2)}.txt`);
  await writeFile(path, text);
  return path;
}

/** The alert for what the step that runs benchreport left; fails when there is none. */
function alert(outcome: JobResult | null, text: string | null, job: JobResult = "success") {
  const report = benchReport(outcome, text);
  if (report.state === "passed") {
    assert.fail(`no alert: benchreport passed (${report.verdict})`);
  }
  return buildBenchAlert({ context: CONTEXT, job, report });
}

function texts(payload: SlackPayload): string[] {
  return payload.blocks.flatMap((block) => {
    if (block.type === "section" && "text" in block) {
      return [block.text.text];
    }
    return block.type === "header" ? [block.text.text] : [];
  });
}

describe("benchReport", () => {
  it("passes on PASS and on NO PREVIOUS RESULT, keeping the verdict", () => {
    assert.deepEqual(benchReport("success", PASSED), { state: "passed", verdict: PASS_VERDICT });
    assert.deepEqual(benchReport("success", NO_PREVIOUS), {
      state: "passed",
      verdict: NO_PREVIOUS_VERDICT,
    });
  });

  it("lists each regression of a REGRESSION verdict", () => {
    assert.deepEqual(benchReport("success", REGRESSED), {
      state: "regressed",
      regressions: [
        "BenchmarkCheck-4 ns/op +25.0% (4000 -> 5000)",
        "BenchmarkBulkCheck/checks=100-4 allocs/op +30.0% (1200 -> 1560)",
      ],
    });
  });

  it("gives benchreport's reason for a DID NOT RUN verdict", () => {
    assert.deepEqual(benchReport("failure", DID_NOT_RUN), {
      state: "no-result",
      why: "benchreport did not run: current.txt holds no benchmark result",
    });
  });

  it("has no result when the step's outcome and the verdict disagree", () => {
    for (const [outcome, text, why] of [
      [
        "failure",
        PASSED,
        "the step that runs benchreport failed, and benchreport's verdict is " + "PASS",
      ],
      [
        "failure",
        REGRESSED,
        "the step that runs benchreport failed, and benchreport's verdict " + "is REGRESSION",
      ],
      [
        "success",
        DID_NOT_RUN,
        "the step that runs benchreport passed, and benchreport's " + "verdict is DID NOT RUN",
      ],
      [
        "cancelled",
        NO_PREVIOUS,
        "the step that runs benchreport was cancelled, and " +
          "benchreport's verdict is NO PREVIOUS RESULT",
      ],
    ] as const) {
      assert.deepEqual(benchReport(outcome, text), { state: "no-result", why });
    }
  });

  it("has no result when benchreport printed no verdict, or the step left no report", () => {
    for (const [outcome, text, why] of [
      [
        "success",
        "go: build failed\n",
        "the step that runs benchreport passed, and " + "benchreport printed no verdict",
      ],
      [
        "failure",
        "",
        "the step that runs benchreport failed, and benchreport printed no " + "verdict",
      ],
      ["failure", null, "the step that runs benchreport failed"],
      ["skipped", null, "the step that runs benchreport did not run"],
      [null, null, "the step that runs benchreport did not run"],
      ["success", null, "the job uploaded no report of the step that runs benchreport"],
    ] as const) {
      assert.deepEqual(benchReport(outcome, text), { state: "no-result", why });
    }
  });

  it("has no result for a REGRESSION verdict that names no regression", () => {
    assert.deepEqual(benchReport("success", benchreport("REGRESSION: ")), {
      state: "no-result",
      why: "benchreport's verdict is REGRESSION, but it names no regression",
    });
  });

  it("reads the verdict from the last line only", () => {
    const report = benchReport("success", `${REGRESSED}benchreport: PASS: later\n`);

    assert.deepEqual(report, { state: "passed", verdict: "PASS: later" });
  });
});

describe("buildBenchAlert", () => {
  it("lists each regression, with the benchmark as code and the change in words", () => {
    const payload = alert("success", REGRESSED);

    assert.equal(
      payload.text,
      ":rotating_light: permitio/permit-golang: the benchmarks " + "regressed.",
    );
    assert.deepEqual(texts(payload), [
      ":rotating_light: Benchmarks regressed: permitio/permit-golang",
      ":x: *The benchmarks regressed*: 2 medians are more than 20% above the previous result " +
        "on `master`:",
      "• `BenchmarkCheck-4` ns/op +25.0% (4000 → 5000)\n" +
        "• `BenchmarkBulkCheck/checks=100-4` allocs/op +30.0% (1200 → 1560)",
      "A regression in ns/op alone can be noise from the runner: run the bench job again " +
        "before you look for a cause. The job summary has the report.",
    ]);
    assert.equal(payload.blocks.at(-1)?.type, "context");
    assert.deepEqual(validatePayload(payload), payload);
  });

  it("counts one regression in the singular", () => {
    const payload = alert(
      "success",
      benchreport("REGRESSION: BenchmarkCheck-4 allocs/op " + "+Inf% (0 -> 2)"),
    );

    assert.deepEqual(texts(payload).slice(1, 3), [
      ":x: *The benchmarks regressed*: 1 median is more than 20% above the previous result on " +
        "`master`:",
      "• `BenchmarkCheck-4` allocs/op +Inf% (0 → 2)",
    ]);
  });

  it("quotes a regression it cannot read as it is, escaped", () => {
    const payload = alert("success", benchreport("REGRESSION: a new_format *x* & y"));

    assert.equal(texts(payload)[2], "• a new＿format ∗x∗ &amp; y");
    assert.deepEqual(validatePayload(payload), payload);
  });

  it("cuts a long list of regressions to fit one section", () => {
    const many = Array.from(
      { length: 60 },
      (_, index) => `BenchmarkCase${index}/size=${"x".repeat(40)}-4 ns/op +25.0% (4000 -> 5000)`,
    );
    const payload = alert("success", benchreport(`REGRESSION: ${many.join("; ")}`));

    assert.deepEqual(validatePayload(payload), payload);
    assert.match(texts(payload)[2] ?? "", /\n…and \d+ more\.$/);
  });

  it("gives benchreport's reason when it did not run", () => {
    const payload = alert("failure", DID_NOT_RUN, "failure");

    assert.equal(
      payload.text,
      ":rotating_light: permitio/permit-golang: the benchmark report " + "did not complete.",
    );
    assert.deepEqual(texts(payload), [
      ":rotating_light: Benchmark report did not complete: permitio/permit-golang",
      ":x: *The benchmark report did not complete*: benchreport did not run: current.txt holds " +
        "no benchmark result. The bench job failed.",
    ]);
    assert.deepEqual(validatePayload(payload), payload);
  });

  it("says the report did not complete when the job stopped before it", () => {
    const payload = alert("skipped", null, "failure");

    assert.deepEqual(texts(payload).slice(1), [
      ":x: *The benchmark report did not complete*: the step that runs benchreport did not " +
        "run. The bench job failed.",
    ]);
  });

  for (const job of JOB_RESULTS) {
    it(`words the bench job's result, ${job}, in the alert`, () => {
      const payload = alert(null, null, job);

      const ended = /\. The bench job (passed|failed|was cancelled|did not run)\.$/;
      assert.match(texts(payload)[1] ?? "", ended);
      assert.deepEqual(validatePayload(payload), payload);
    });
  }

  it("keeps a reason and a regression that try to ping, link or format inert", () => {
    const planted = "<!channel> @here *bold* <https://evil.example|x> & `code`";
    for (const payload of [
      alert("failure", benchreport(`DID NOT RUN: ${planted}`), "failure"),
      alert(
        "success",
        benchreport(`REGRESSION: ${planted}; Bench<!here>-4 ns/op +25.0% ` + "(1 -> 2)"),
      ),
    ]) {
      assert.deepEqual(validatePayload(payload), payload);
      const json = JSON.stringify(payload);
      assert.ok(!json.includes("<!channel>"), json);
      assert.ok(!json.includes("<!here>"), json);
      assert.ok(!json.includes("<https://evil.example"), json);
      assert.doesNotMatch(json, /@(?:channel|here)\b/);
    }
  });

  it("ends the reason with one full stop, after words that end with one or are cut", () => {
    const [cut, stopped] = [
      alert("failure", benchreport(`DID NOT RUN: ${"open x.txt ".repeat(60)}`), "failure"),
      alert("failure", benchreport("DID NOT RUN: a reason."), "failure"),
    ].map((payload) => texts(payload)[1] ?? "");

    assert.match(cut ?? "", /… The bench job failed\.$/);
    assert.match(stopped ?? "", /: a reason\. The bench job failed\.$/);
  });
});

describe("main", () => {
  const env = async (report = PASSED): Promise<Record<string, string>> => ({
    ...RUNNER_ENV,
    [SECRET_NAME]: WEBHOOK,
    BENCH_RESULT: "success",
    REPORT_OUTCOME: "success",
    BENCH_REPORT: await reportFile(report),
  });

  for (const [what, verdict] of [
    ["PASS", PASS_VERDICT],
    ["NO PREVIOUS RESULT", NO_PREVIOUS_VERDICT],
  ] as const) {
    it(`posts nothing on ${what}, and logs the verdict`, async () => {
      const { io, recorded } = recordingIo(await env(benchreport(verdict)));

      assert.equal(await main(io), 0);
      assert.equal(recorded.calls.length, 0);
      assert.deepEqual(recorded.lines, [`Nothing to post: benchreport: ${verdict}`]);
    });
  }

  for (const [what, verdict] of [
    ["PASS", PASS_VERDICT],
    ["NO PREVIOUS RESULT", NO_PREVIOUS_VERDICT],
  ] as const) {
    for (const job of ["failure", "cancelled"] as const) {
      it(`alerts when the bench job ${ended(job)} after benchreport's ${what}`, async () => {
        const { io, recorded } = recordingIo({
          ...(await env(benchreport(verdict))),
          BENCH_RESULT: job,
        });

        assert.equal(await main(io), 0);
        assert.deepEqual(recorded.lines, ["Posted the benchmark alert to Slack."]);
        const [payload] = posted(recorded);
        assert.ok(payload !== undefined);
        assert.deepEqual(texts(payload), [
          ":rotating_light: Benchmark report did not complete: permitio/permit-golang",
          ":x: *The benchmark report did not complete*: benchreport passed, and then a later " +
            "step did not succeed, such as the upload of the result that the next run compares " +
            `with; the run's log says why. The bench job ${ended(job)}.`,
        ]);
      });
    }
  }

  it("posts nothing on PASS without the webhook, on permitio/permit-golang too", async () => {
    const { io, recorded } = recordingIo({ ...(await env()), [SECRET_NAME]: "" });

    assert.equal(await main(io), 0);
    assert.equal(recorded.calls.length, 0);
    assert.match(recorded.lines[0] ?? "", /^Nothing to post: /);
  });

  it("posts the regressions to the R&D webhook", async () => {
    const { io, recorded } = recordingIo(await env(REGRESSED));

    assert.equal(await main(io), 0);
    assert.deepEqual(recorded.lines, ["Posted the benchmark alert to Slack."]);
    assert.deepEqual(
      recorded.calls.map((call) => call.url),
      [WEBHOOK],
    );
    const run = await readBenchRun(await env(REGRESSED));
    assert.ok(run.report.state === "regressed");
    assert.deepEqual(posted(recorded), [buildBenchAlert({ ...run, report: run.report })]);
  });

  it("posts the alert when the job stopped before the report", async () => {
    const { io, recorded } = recordingIo({
      ...(await env()),
      BENCH_RESULT: "cancelled",
      REPORT_OUTCOME: "",
      BENCH_REPORT: MISSING,
    });

    assert.equal(await main(io), 0);
    assert.deepEqual(recorded.lines, ["Posted the benchmark alert to Slack."]);
    assert.match(JSON.stringify(posted(recorded)), /benchreport did not run\. The bench job was/);
  });

  it("fails on a regression without the webhook on permitio/permit-golang", async () => {
    const { io, recorded } = recordingIo({ ...(await env(REGRESSED)), [SECRET_NAME]: "" });

    assert.equal(await main(io), 1);
    assert.match(recorded.lines[0] ?? "", /^::error title=Slack not configured::/);
    assert.equal(recorded.calls.length, 0);
  });

  it("skips the post with a notice without the webhook on a fork", async () => {
    const { io, recorded } = recordingIo({
      ...(await env(REGRESSED)),
      [SECRET_NAME]: "",
      GITHUB_REPOSITORY: "someone/permit-golang",
    });

    assert.equal(await main(io), 0);
    assert.match(recorded.lines[0] ?? "", /^::notice title=Slack not configured::/);
    assert.equal(recorded.calls.length, 0);
  });

  for (const [what, change] of [
    ["BENCH_RESULT is not set", { BENCH_RESULT: "" }],
    ["BENCH_RESULT is not a job result", { BENCH_RESULT: "passed" }],
    ["REPORT_OUTCOME is not a step outcome", { REPORT_OUTCOME: "ok" }],
    ["BENCH_REPORT is not set", { BENCH_REPORT: "" }],
    ["BENCH_REPORT names a directory", { BENCH_REPORT: dir }],
  ] as const) {
    it(`exits 2, posting nothing, when ${what}`, async () => {
      const { io, recorded } = recordingIo({ ...(await env()), ...change });

      assert.equal(await main(io), 2);
      assert.match(recorded.lines[0] ?? "", /^::error title=Slack message not built::(BENCH|REP)/);
      assert.equal(recorded.calls.length, 0);
    });
  }
});

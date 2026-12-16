// Tests for mutation-slack.ts: `node --test .github/scripts/mutation-slack.test.ts`.
import assert from "node:assert/strict";
import { mkdtemp, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { describe, it } from "node:test";

import {
  buildMutationMessage,
  main,
  type MutationRun,
  parseMutationReport,
  readMutationRun,
  SECRET_NAME,
} from "./mutation-slack.ts";
import { JOB_RESULTS, runContext, type SlackPayload, validatePayload } from "./slack.ts";
import { posted, recordingIo, RUNNER_ENV, WEBHOOK } from "./slack-testing.ts";

/** A module's section of mutationgate's output. */
function mutationModule(dir: string, verdict: string, notice: string): string {
  return (
    `### Mutation tests: \`${dir}\` (example.com/${dir})\n\n**${verdict}**: ${notice}\n\n` +
    `Scope: every Go file of the packages in \`${dir}\`; files: 12.\n\n`
  );
}

/** The notice of a module whose mutants ran. */
function detected(detectedCount: number, ran: number, percent: string): string {
  return (
    `The tests detected ${detectedCount} of the ${ran} mutants that ran: ${percent}%, ` +
    "threshold 0%. 4 mutants that do not compile are not counted."
  );
}

/** What mutationgate prints on a weekly run that passed. */
const PASSED_REPORT =
  mutationModule(".", "PASS", detected(36, 39, "92.31")) +
  mutationModule("tools", "PASS", detected(195, 205, "95.12")) +
  mutationModule("tools/upgrade", "PASS", detected(40, 40, "100.00")) +
  mutationModule(
    "skills/permit-golang-v2-migration",
    "PASS",
    "gremlins found nothing to mutate " + "in `skills/permit-golang-v2-migration`.",
  ) +
  "mutationgate: PASS\n";

const CONTEXT = runContext(RUNNER_ENV);
const dir = await mkdtemp(join(tmpdir(), "mutation-slack-test-"));
const MISSING = join(dir, "missing.txt");

async function reportFile(text: string): Promise<string> {
  const path = join(dir, `report-${Math.random().toString(36).slice(2)}.txt`);
  await writeFile(path, text);
  return path;
}

function run(job: MutationRun["job"], text: string | null): MutationRun {
  return { context: CONTEXT, job, report: text === null ? null : parseMutationReport(text) };
}

function texts(payload: SlackPayload): string[] {
  return payload.blocks.flatMap((block) => {
    if (block.type === "section" && "text" in block) {
      return [block.text.text];
    }
    return block.type === "header" ? [block.text.text] : [];
  });
}

describe("parseMutationReport", () => {
  it("reads each module's verdict, notice and efficacy, and mutationgate's verdict", () => {
    const report = parseMutationReport(PASSED_REPORT);

    assert.equal(report.verdict, "PASS");
    assert.deepEqual(report.modules[0], {
      dir: ".",
      verdict: "PASS",
      notice: detected(36, 39, "92.31"),
      efficacy: { detected: 36, ran: 39, percent: "92.31" },
    });
    assert.deepEqual(
      report.modules.map((result) => [result.dir, result.efficacy?.percent ?? null]),
      [
        [".", "92.31"],
        ["tools", "95.12"],
        ["tools/upgrade", "100.00"],
        ["skills/permit-golang-v2-migration", null],
      ],
    );
  });

  it("takes mutationgate's last verdict, and none when it printed none", () => {
    assert.equal(
      parseMutationReport("mutationgate: PASS\nmutationgate: DID NOT RUN\n").verdict,
      "DID NOT RUN",
    );
    assert.deepEqual(parseMutationReport("go: downloading\n"), { modules: [], verdict: null });
  });

  it("ignores a verdict line that no module heading comes before", () => {
    const report = parseMutationReport("**DID NOT RUN**: no heading\nmutationgate: DID NOT RUN\n");

    assert.deepEqual(report, { modules: [], verdict: "DID NOT RUN" });
  });
});

describe("buildMutationMessage", () => {
  it("posts each module's efficacy and mutants that lived when mutationgate passed", () => {
    const { level, payload } = buildMutationMessage(run("success", PASSED_REPORT));

    assert.equal(level, "notice");
    assert.deepEqual(validatePayload(payload), payload);
    assert.equal(
      payload.text,
      ":white_check_mark: permitio/permit-golang: the weekly mutation " + "tests ran.",
    );
    assert.deepEqual(texts(payload), [
      ":white_check_mark: *Weekly mutation tests ran: permitio/permit-golang*. The efficacy by " +
        "module, and the mutants that lived, which the job summary lists:",
      "• the root module: 92.31%, 3 of 39 mutants lived\n" +
        "• `tools`: 95.12%, 10 of 205 mutants lived\n" +
        "• `tools/upgrade`: 100.00%, 0 of 40 mutants lived\n" +
        "• `skills/permit-golang-v2-migration`: gremlins found nothing to mutate in " +
        "’skills/permit-golang-v2-migration’.",
    ]);
  });

  it("alerts, naming no report, when the job left none", () => {
    const { level, payload } = buildMutationMessage(run("failure", null));

    assert.equal(level, "alert");
    assert.deepEqual(texts(payload), [
      ":rotating_light: Weekly mutation tests did not complete: permitio/permit-golang",
      ":x: *The weekly mutation tests did not complete* (the mutation (weekly) job failed). The " +
        "job left no report, so there is no result; the job's log says why.",
    ]);
  });

  it("alerts with each module's result when mutationgate did not run", () => {
    const text =
      mutationModule(".", "PASS", detected(36, 39, "92.31")) +
      mutationModule("tools", "DID NOT RUN", "gremlins left 3 mutants unrun") +
      "mutationgate: DID NOT RUN\n";
    const { level, payload } = buildMutationMessage(run("failure", text));

    assert.equal(level, "alert");
    assert.deepEqual(texts(payload).slice(1), [
      ":x: *The weekly mutation tests did not complete* (the mutation (weekly) job failed). " +
        "mutationgate's verdict is DID NOT RUN. Each module:",
      "• the root module: 92.31%, 3 of 39 mutants lived\n" +
        "• `tools`: *did not run*: gremlins left 3 mutants unrun",
    ]);
  });

  for (const [what, text, job, why] of [
    [
      "mutationgate stopped before it measured a module",
      "mutationgate: DID NOT RUN\n",
      "failure",
      "mutationgate's verdict is DID NOT RUN: it stopped before it measured a module; the " +
        "job's log says why.",
    ],
    [
      "mutationgate printed no verdict",
      mutationModule(".", "PASS", detected(36, 39, "92.31")),
      "failure",
      "mutationgate printed no verdict, so there is no result; the job's log says why.",
    ],
    [
      "the job was cancelled after mutationgate passed",
      PASSED_REPORT,
      "cancelled",
      "mutationgate passed, and then the job was cancelled; the job's log says why. Each module:",
    ],
    [
      "mutationgate passed with no efficacy",
      mutationModule(".", "PASS", "gremlins found nothing to mutate in `.`.") +
        "mutationgate: PASS\n",
      "success",
      "mutationgate printed no efficacy; the job summary has its report.",
    ],
    [
      "a module failed",
      mutationModule(".", "FAIL", detected(1, 39, "2.56")) + "mutationgate: FAIL\n",
      "failure",
      "mutationgate's verdict is FAIL. Each module:",
    ],
  ] as const) {
    it(`alerts, saying why, when ${what}`, () => {
      const { level, payload } = buildMutationMessage(run(job, text));

      assert.equal(level, "alert");
      assert.deepEqual(validatePayload(payload), payload);
      assert.ok(texts(payload)[1]?.endsWith(why), texts(payload)[1]);
    });
  }

  for (const job of JOB_RESULTS.filter((result) => result !== "success")) {
    it(`alerts when the job ${job === "skipped" ? "did not run" : `ended ${job}`}`, () => {
      const { level, payload } = buildMutationMessage(run(job, PASSED_REPORT));

      assert.equal(level, "alert");
      assert.deepEqual(validatePayload(payload), payload);
    });
  }

  it("keeps a notice and a directory that try to ping, link or format inert", () => {
    const planted = "<!channel> @here *bold* <https://evil.example|x> & `code`";
    const text = mutationModule(`a\`${planted}`, "DID NOT RUN", planted) + "mutationgate: FAIL\n";
    const { payload } = buildMutationMessage(run("failure", text));

    assert.deepEqual(validatePayload(payload), payload);
    const json = JSON.stringify(payload);
    assert.ok(!json.includes("<!channel>"), json);
    assert.ok(!json.includes("<https://evil.example"), json);
    assert.doesNotMatch(json, /@(?:channel|here)\b/);
  });
});

describe("main", () => {
  const env = async (text: string | null): Promise<Record<string, string>> => ({
    ...RUNNER_ENV,
    [SECRET_NAME]: WEBHOOK,
    MUTATION_RESULT: "success",
    MUTATION_REPORT: text === null ? MISSING : await reportFile(text),
  });

  it("posts the weekly notice to the R&D webhook", async () => {
    const { io, recorded } = recordingIo(await env(PASSED_REPORT));

    assert.equal(await main(io), 0);
    assert.deepEqual(recorded.lines, ["Posted the weekly mutation notice to Slack."]);
    assert.deepEqual(
      recorded.calls.map((call) => call.url),
      [WEBHOOK],
    );
    assert.deepEqual(posted(recorded), [
      buildMutationMessage(await readMutationRun(await env(PASSED_REPORT))).payload,
    ]);
  });

  it("posts the alert when there is no report", async () => {
    const { io, recorded } = recordingIo({ ...(await env(null)), MUTATION_RESULT: "failure" });

    assert.equal(await main(io), 0);
    assert.deepEqual(recorded.lines, ["Posted the weekly mutation alert to Slack."]);
  });

  it("fails without the webhook on permitio/permit-golang, and posts nothing", async () => {
    const { io, recorded } = recordingIo({ ...(await env(PASSED_REPORT)), [SECRET_NAME]: "" });

    assert.equal(await main(io), 1);
    assert.match(recorded.lines[0] ?? "", /^::error title=Slack not configured::/);
    assert.equal(recorded.calls.length, 0);
  });

  for (const [what, change] of [
    ["MUTATION_RESULT is not a job result", { MUTATION_RESULT: "passed" }],
    ["MUTATION_RESULT is not set", { MUTATION_RESULT: "" }],
    ["MUTATION_REPORT is not set", { MUTATION_REPORT: "" }],
    ["MUTATION_REPORT names a directory", { MUTATION_REPORT: dir }],
  ] as const) {
    it(`exits 2, posting nothing, when ${what}`, async () => {
      const { io, recorded } = recordingIo({ ...(await env(PASSED_REPORT)), ...change });

      assert.equal(await main(io), 2);
      assert.match(recorded.lines[0] ?? "", /^::error title=Slack message not built::MUTATION_/);
      assert.equal(recorded.calls.length, 0);
    });
  }
});

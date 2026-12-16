// Tests for mutation-slack.ts: `node --test .github/scripts/mutation-slack.test.ts`.
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { mkdtemp, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { describe, it } from "node:test";
import { promisify } from "node:util";

import {
  buildMutationMessage,
  main,
  type MutationRun,
  parseMutationReports,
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

const SKILL = "skills/permit-golang-v2-migration";
const MODULES = [".", "tools", "tools/upgrade", SKILL];

const ROOT_PASSED = mutationModule(".", "PASS", detected(36, 39, "92.31"));
const TOOLS_PASSED = mutationModule("tools", "PASS", detected(195, 205, "95.12"));
const UPGRADE_PASSED = mutationModule("tools/upgrade", "PASS", detected(40, 40, "100.00"));
const SKILL_EMPTY = mutationModule(
  SKILL,
  "PASS",
  `gremlins found nothing to mutate in \`${SKILL}\`.`,
);
const TOOLS_STOPPED = mutationModule(
  "tools",
  "DID NOT RUN",
  "The run did not complete: it reached its time limit of 2h10m0s (-time-limit) with 5 of the " +
    "17 packages of this module tested.",
);

const ROOT_LINE = "• the root module: 92.31%, 3 of 39 mutants lived";
const TOOLS_LINE = "• `tools`: 95.12%, 10 of 205 mutants lived";
const UPGRADE_LINE = "• `tools/upgrade`: 100.00%, 0 of 40 mutants lived";
const SKILL_LINE = `• \`${SKILL}\`: gremlins found nothing to mutate in ’${SKILL}’.`;

/** The joined reports: what mutationgate printed for each module, in the order given. */
function reports(...modules: string[]): string {
  return modules.map((text) => `Starting...\n${text}mutationgate: ended\n`).join("");
}

// The jobs end in any order, so the reports are not in the order of the modules.
const PASSED = reports(UPGRADE_PASSED, SKILL_EMPTY, TOOLS_PASSED, ROOT_PASSED);

const CONTEXT = runContext(RUNNER_ENV);
const dir = await mkdtemp(join(tmpdir(), "mutation-slack-test-"));
const MISSING = join(dir, "missing.txt");

async function reportFile(text: string): Promise<string> {
  const path = join(dir, `report-${Math.random().toString(36).slice(2)}.txt`);
  await writeFile(path, text);
  return path;
}

function run(job: MutationRun["job"], text: string): MutationRun {
  return { context: CONTEXT, job, modules: MODULES, results: parseMutationReports(text) };
}

function texts(payload: SlackPayload): string[] {
  return payload.blocks.flatMap((block) => {
    if (block.type === "section" && "text" in block) {
      return [block.text.text];
    }
    return block.type === "header" ? [block.text.text] : [];
  });
}

describe("parseMutationReports", () => {
  it("reads each module's verdict, notice and efficacy", () => {
    const results = parseMutationReports(PASSED);

    assert.deepEqual(results.at(-1), {
      dir: ".",
      verdict: "PASS",
      notice: detected(36, 39, "92.31"),
      efficacy: { detected: 36, ran: 39, percent: "92.31" },
    });
    assert.deepEqual(
      results.map((result) => [result.dir, result.efficacy?.percent ?? null]),
      [
        ["tools/upgrade", "100.00"],
        [SKILL, null],
        ["tools", "95.12"],
        [".", "92.31"],
      ],
    );
  });

  it("reads no module from a report that ends before its verdict", () => {
    const cut = ROOT_PASSED.slice(0, ROOT_PASSED.indexOf("**PASS**"));

    assert.deepEqual(parseMutationReports(`**DID NOT RUN**: no heading\n${cut}`), []);
    assert.deepEqual(
      parseMutationReports(cut + TOOLS_PASSED).map((result) => result.dir),
      ["tools"],
    );
  });
});

describe("buildMutationMessage", () => {
  it("posts each module's efficacy and mutants that lived when every module passed", () => {
    const { level, payload } = buildMutationMessage(run("success", PASSED));

    assert.equal(level, "notice");
    assert.deepEqual(validatePayload(payload), payload);
    assert.equal(
      payload.text,
      ":white_check_mark: permitio/permit-golang: the weekly mutation tests ran.",
    );
    assert.deepEqual(texts(payload), [
      ":white_check_mark: *Weekly mutation tests ran: permitio/permit-golang*. The efficacy by " +
        "module, and the mutants that lived, which the job summary lists:",
      [ROOT_LINE, TOOLS_LINE, UPGRADE_LINE, SKILL_LINE].join("\n"),
    ]);
  });

  for (const [what, text, job, words, why, lines] of [
    [
      "a module reached its time limit",
      reports(ROOT_PASSED, TOOLS_STOPPED, UPGRADE_PASSED, SKILL_EMPTY),
      "failure",
      "failed",
      "1 of the 4 modules did not pass. Each module:",
      [
        ROOT_LINE,
        "• `tools`: *no result*: The run did not complete: it reached its time limit of " +
          "2h10m0s (-time-limit) with 5 of the 17 packages of this module tested.",
        UPGRADE_LINE,
        SKILL_LINE,
      ],
    ],
    [
      "a module's job left no report",
      reports(ROOT_PASSED, UPGRADE_PASSED, SKILL_EMPTY),
      "cancelled",
      "was cancelled",
      "1 of the 4 modules did not pass. Each module:",
      [
        ROOT_LINE,
        "• `tools`: *no result*: its job reported none; the job's log says why",
        UPGRADE_LINE,
        SKILL_LINE,
      ],
    ],
    [
      // A report that could not be downloaded must not pass either.
      "a module has no report though the job passed",
      reports(ROOT_PASSED, TOOLS_PASSED, UPGRADE_PASSED),
      "success",
      "passed",
      "1 of the 4 modules did not pass. Each module:",
      [
        ROOT_LINE,
        TOOLS_LINE,
        UPGRADE_LINE,
        `• \`${SKILL}\`: *no result*: its job reported none; the job's log says why`,
      ],
    ],
    [
      "a module failed",
      reports(
        mutationModule(".", "FAIL", detected(1, 39, "2.56")),
        TOOLS_PASSED,
        UPGRADE_PASSED,
        SKILL_EMPTY,
      ),
      "failure",
      "failed",
      "1 of the 4 modules did not pass. Each module:",
      [
        "• the root module: *failed*: 2.56%, 38 of 39 mutants lived",
        TOOLS_LINE,
        UPGRADE_LINE,
        SKILL_LINE,
      ],
    ],
    [
      "every module passed, and then a job was cancelled",
      PASSED,
      "cancelled",
      "was cancelled",
      "Every module passed, but not every job did; the jobs' logs say why. Each module:",
      [ROOT_LINE, TOOLS_LINE, UPGRADE_LINE, SKILL_LINE],
    ],
  ] as const) {
    it(`alerts, naming each module, when ${what}`, () => {
      const { level, payload } = buildMutationMessage(run(job, text));

      assert.equal(level, "alert");
      assert.deepEqual(validatePayload(payload), payload);
      assert.equal(
        payload.text,
        ":rotating_light: permitio/permit-golang: the weekly mutation tests did not complete.",
      );
      assert.deepEqual(texts(payload), [
        ":rotating_light: Weekly mutation tests did not complete: permitio/permit-golang",
        ":x: *The weekly mutation tests did not complete* (the mutation (weekly) job " +
          `${words}). ${why}`,
        lines.join("\n"),
      ]);
    });
  }

  for (const job of JOB_RESULTS.filter((result) => result !== "success")) {
    it(`alerts when the job ${job === "skipped" ? "did not run" : `ended ${job}`}`, () => {
      const { level, payload } = buildMutationMessage(run(job, PASSED));

      assert.equal(level, "alert");
      assert.deepEqual(validatePayload(payload), payload);
    });
  }

  it("alerts when no module has an efficacy", () => {
    const empty = MODULES.map((module) => mutationModule(module, "PASS", "nothing to mutate"));
    const { level, payload } = buildMutationMessage(run("success", reports(...empty)));

    assert.equal(level, "alert");
    assert.ok(
      texts(payload)[1]?.endsWith(
        "mutationgate printed no efficacy; the job summaries have its reports. Each module:",
      ),
      texts(payload)[1],
    );
  });

  it("names a module that no job is listed for too", () => {
    const { payload } = buildMutationMessage({
      ...run("success", reports(ROOT_PASSED, TOOLS_PASSED)),
      modules: ["."],
    });

    assert.equal(texts(payload)[1], `${ROOT_LINE}\n${TOOLS_LINE}`);
  });

  it("keeps a notice and a directory that try to ping, link or format inert", () => {
    const planted = "<!channel> @here *bold* <https://evil.example|x> & `code`";
    const text = reports(mutationModule(`a\`${planted}`, "DID NOT RUN", planted), ROOT_PASSED);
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
    MUTATION_MODULES: MODULES.join(" "),
    MUTATION_REPORT: text === null ? MISSING : await reportFile(text),
  });

  it("posts the weekly notice to the R&D webhook", async () => {
    const { io, recorded } = recordingIo(await env(PASSED));

    assert.equal(await main(io), 0);
    assert.deepEqual(recorded.lines, ["Posted the weekly mutation notice to Slack."]);
    assert.deepEqual(
      recorded.calls.map((call) => call.url),
      [WEBHOOK],
    );
    assert.deepEqual(posted(recorded), [buildMutationMessage(run("success", PASSED)).payload]);
  });

  for (const [what, text] of [
    ["there is no report", null],
    ["the joined report is empty", ""],
  ] as const) {
    it(`posts the alert, naming each module, when ${what}`, async () => {
      const { io, recorded } = recordingIo({ ...(await env(text)), MUTATION_RESULT: "failure" });

      assert.equal(await main(io), 0);
      assert.deepEqual(recorded.lines, ["Posted the weekly mutation alert to Slack."]);
      const [payload] = posted(recorded);
      assert.ok(payload !== undefined);
      assert.deepEqual(texts(payload).slice(1), [
        ":x: *The weekly mutation tests did not complete* (the mutation (weekly) job failed). " +
          "4 of the 4 modules did not pass. Each module:",
        ["the root module", ...MODULES.slice(1).map((module) => `\`${module}\``)]
          .map(
            (name) =>
              `• ${name}: *no result*: its job reported none; the job's log says why`,
          )
          .join("\n"),
      ]);
    });
  }

  it("fails without the webhook on permitio/permit-golang, and posts nothing", async () => {
    const { io, recorded } = recordingIo({ ...(await env(PASSED)), [SECRET_NAME]: "" });

    assert.equal(await main(io), 1);
    assert.match(recorded.lines[0] ?? "", /^::error title=Slack not configured::/);
    assert.equal(recorded.calls.length, 0);
  });

  for (const [what, change] of [
    ["MUTATION_RESULT is not a job result", { MUTATION_RESULT: "passed" }],
    ["MUTATION_RESULT is not set", { MUTATION_RESULT: "" }],
    ["MUTATION_MODULES is not set", { MUTATION_MODULES: "" }],
    ["MUTATION_MODULES names no module", { MUTATION_MODULES: " " }],
    ["MUTATION_REPORT is not set", { MUTATION_REPORT: "" }],
    ["MUTATION_REPORT names a directory", { MUTATION_REPORT: dir }],
  ] as const) {
    it(`exits 2, posting nothing, when ${what}`, async () => {
      const { io, recorded } = recordingIo({ ...(await env(PASSED)), ...change });

      assert.equal(await main(io), 2);
      assert.match(recorded.lines[0] ?? "", /^::error title=Slack message not built::MUTATION_/);
      assert.equal(recorded.calls.length, 0);
    });
  }
});

describe("ci.yml", () => {
  // A module of the matrix that MUTATION_MODULES leaves out could lose its report unseen.
  it("gives the post each module that mutation-weekly tests in a job of its own", async () => {
    const workflow = join(import.meta.dirname, "..", "workflows", "ci.yml");
    const query =
      '[.jobs["mutation-weekly"].strategy.matrix.module, ' +
      '(.jobs["mutation-weekly-notify"].steps[].env.MUTATION_MODULES | select(.) | split(" "))]';
    const { stdout } = await promisify(execFile)("yq", ["-o=json", query, workflow]);
    const [tested, posted] = JSON.parse(stdout) as [string[], string[]];

    assert.deepEqual(posted, tested);
    assert.deepEqual(tested, MODULES);
  });
});

// Tests for mutation-slack.ts: `node --test .github/scripts/mutation-slack.test.ts`.
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { join } from "node:path";
import { describe, it } from "node:test";
import { promisify } from "node:util";

import { main, SECRET_NAME } from "./mutation-slack.ts";
import { assertRefused, RUNNER_ENV, runMain, said, WEBHOOK } from "./slack-testing.ts";

const SKILL = "skills/permit-golang-v2-migration";
const MODULES = [".", "tools", "tools/upgrade", SKILL];

/** What the job of a module leaves: mutationgate's output, with the module's section. */
function mutationModule(dir: string, verdict: string, notice: string): string {
  return (
    `Starting...\n### Mutation tests: \`${dir}\` (example.com/${dir})\n\n` +
    `**${verdict}**: ${notice}\n\n` +
    `Scope: every Go file of the packages in \`${dir}\`; files: 12.\n\n` +
    `mutationgate: ${verdict}\n`
  );
}

/** The notice of a module whose mutants ran. */
function detected(detectedCount: number, ran: number, percent: string): string {
  return (
    `The tests detected ${detectedCount} of the ${ran} mutants that ran: ${percent}%, ` +
    "threshold 0%. 4 mutants that did not build (listed below) are not counted."
  );
}

const ROOT_PASSED = mutationModule(".", "PASS", detected(36, 39, "92.31"));
const TOOLS_PASSED = mutationModule("tools", "PASS", detected(195, 205, "95.12"));
const UPGRADE_PASSED = mutationModule("tools/upgrade", "PASS", detected(40, 40, "100.00"));
const SKILL_EMPTY = mutationModule(
  SKILL,
  "PASS",
  `gremlins found nothing to mutate in \`${SKILL}\`.`,
);
// The jobs end in any order, so the joined reports are not in the order of the modules.
const PASSED = UPGRADE_PASSED + SKILL_EMPTY + TOOLS_PASSED + ROOT_PASSED;

const ROOT_LINE = "• the root module: 92.31%, 3 of 39 mutants lived";
const TOOLS_LINE = "• `tools`: 95.12%, 10 of 205 mutants lived";
const UPGRADE_LINE = "• `tools/upgrade`: 100.00%, 0 of 40 mutants lived";
const SKILL_LINE = `• \`${SKILL}\`: gremlins found nothing to mutate in ’${SKILL}’.`;
const noReport = (name: string) =>
  `• ${name}: *no result*: its job reported none; the job's log says why`;

/** The step after the mutation (weekly) jobs with `result`, whose joined reports are `report`. */
function step(result: string, report: string | null, modules = MODULES.join(" ")) {
  const env = {
    ...RUNNER_ENV,
    [SECRET_NAME]: WEBHOOK,
    MUTATION_RESULT: result,
    MUTATION_MODULES: modules,
    MUTATION_REPORT: "/no/such/report.txt",
  };
  return runMain(main, env, { files: report === null ? {} : { MUTATION_REPORT: report } });
}

describe("mutation-slack.ts", () => {
  for (const [what, report, modules, lines] of [
    [
      "every module passed",
      PASSED,
      MODULES.join(" "),
      [ROOT_LINE, TOOLS_LINE, UPGRADE_LINE, SKILL_LINE],
    ],
    [
      "a module that no job is listed for passed too",
      TOOLS_PASSED + ROOT_PASSED,
      ".",
      [ROOT_LINE, TOOLS_LINE],
    ],
  ] as const) {
    it(`posts each module's efficacy and mutants that lived when ${what}`, async () => {
      const run = await step("success", report, modules);

      assert.deepEqual(said(run), [
        ":white_check_mark: permitio/permit-golang: the weekly mutation tests ran.",
        ":white_check_mark: *Weekly mutation tests ran: permitio/permit-golang*. The efficacy " +
          "by module, and the mutants that lived, which the job summary lists:",
        lines.join("\n"),
      ]);
      assert.deepEqual(run.lines, ["Posted the weekly mutation notice to Slack."]);
    });
  }

  for (const [what, result, report, words, why, lines] of [
    [
      "a module reached its time limit",
      "failure",
      ROOT_PASSED +
        mutationModule(
          "tools",
          "DID NOT RUN",
          "The run did not complete: it reached its time limit of 2h10m0s (-time-limit) with 5 " +
            "of the 17 packages of this module tested.",
        ) +
        UPGRADE_PASSED +
        SKILL_EMPTY,
      "failed",
      "1 of the 4 modules did not pass.",
      [
        ROOT_LINE,
        "• `tools`: *no result*: The run did not complete: it reached its time limit of " +
          "2h10m0s (-time-limit) with 5 of the 17 packages of this module tested.",
        UPGRADE_LINE,
        SKILL_LINE,
      ],
    ],
    [
      "modules failed, with an efficacy and without one",
      "failure",
      mutationModule(".", "FAIL", detected(1, 39, "2.56")) +
        mutationModule("tools", "FAIL", "got <nil>") +
        UPGRADE_PASSED +
        SKILL_EMPTY,
      "failed",
      "2 of the 4 modules did not pass.",
      [
        "• the root module: *failed*: 2.56%, 38 of 39 mutants lived",
        "• `tools`: *failed*: got &lt;nil&gt;",
        UPGRADE_LINE,
        SKILL_LINE,
      ],
    ],
    [
      // A verdict line with no module heading before it is no module's.
      "a module's report ends before its verdict",
      "cancelled",
      "**DID NOT RUN**: no heading\n" +
        TOOLS_PASSED.slice(0, TOOLS_PASSED.indexOf("**PASS**")) +
        ROOT_PASSED +
        UPGRADE_PASSED +
        SKILL_EMPTY,
      "was cancelled",
      "1 of the 4 modules did not pass.",
      [ROOT_LINE, noReport("`tools`"), UPGRADE_LINE, SKILL_LINE],
    ],
    [
      // A report that could not be downloaded must not pass either.
      "a module has no report though the jobs passed",
      "success",
      ROOT_PASSED + TOOLS_PASSED + UPGRADE_PASSED,
      "passed",
      "1 of the 4 modules did not pass.",
      [ROOT_LINE, TOOLS_LINE, UPGRADE_LINE, noReport(`\`${SKILL}\``)],
    ],
    [
      "there is no report at all",
      "failure",
      null,
      "failed",
      "4 of the 4 modules did not pass.",
      ["the root module", "`tools`", "`tools/upgrade`", `\`${SKILL}\``].map(noReport),
    ],
    [
      "every module passed, and then a job was cancelled",
      "cancelled",
      PASSED,
      "was cancelled",
      "Every module passed, but not every job did; the jobs' logs say why.",
      [ROOT_LINE, TOOLS_LINE, UPGRADE_LINE, SKILL_LINE],
    ],
    [
      "no module has an efficacy",
      "success",
      MODULES.map((dir) => mutationModule(dir, "PASS", "nothing to mutate")).join(""),
      "passed",
      "mutationgate printed no efficacy; the job summaries have its reports.",
      ["the root module", "`tools`", "`tools/upgrade`", `\`${SKILL}\``].map(
        (name) => `• ${name}: nothing to mutate`,
      ),
    ],
  ] as const) {
    it(`alerts, naming each module, when ${what}`, async () => {
      const run = await step(result, report);

      assert.deepEqual(said(run), [
        ":rotating_light: permitio/permit-golang: the weekly mutation tests did not complete.",
        ":rotating_light: Weekly mutation tests did not complete: permitio/permit-golang",
        ":x: *The weekly mutation tests did not complete* (the mutation (weekly) job " +
          `${words}). ${why} Each module:`,
        lines.join("\n"),
      ]);
      assert.deepEqual(run.lines, ["Posted the weekly mutation alert to Slack."]);
    });
  }

  it("refuses a result that is not a job's, and a list that names no module", async () => {
    assertRefused(await step("passed", PASSED), "MUTATION_RESULT");
    assertRefused(await step("success", PASSED, ""), "MUTATION_MODULES");
    assertRefused(await step("success", PASSED, " "), "MUTATION_MODULES");
  });

  // A module of the matrix that MUTATION_MODULES leaves out could lose its report unseen.
  it("is given each module that mutation-weekly tests in a job of its own", async () => {
    const workflow = join(import.meta.dirname, "..", "workflows", "scheduled.yml");
    const query =
      '[.jobs["mutation-weekly"].strategy.matrix.module, ' +
      '(.jobs["mutation-weekly-notify"].steps[].env.MUTATION_MODULES | select(.) | split(" "))]';
    const { stdout } = await promisify(execFile)("yq", ["-o=json", query, workflow]);

    assert.deepEqual(JSON.parse(stdout), [MODULES, MODULES]);
  });
});

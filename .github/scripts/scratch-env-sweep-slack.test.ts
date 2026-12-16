// Tests for scratch-env-sweep-slack.ts:
// `node --test .github/scripts/scratch-env-sweep-slack.test.ts`.
// The counts and the mode are the outputs that scratchenvs sweep writes; its own tests
// (tools/cmd/scratchenvs) check that it writes them, and cicheck that the notify job of
// scratch-env-sweep.yml runs after the sweep job on the runs this script expects.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, it } from "node:test";

import {
  buildSweepMessage,
  GUIDE_ANCHOR,
  main,
  OLDER_THAN_HOURS,
  outcome,
  readSweepRun,
  SECRET_NAME,
  type SweepRun,
} from "./scratch-env-sweep-slack.ts";
import { InputError, runContext, type SlackPayload, validatePayload } from "./slack.ts";
import { posted, recordingIo, RUNNER_ENV, WEBHOOK } from "./slack-testing.ts";

const REPO_ROOT = join(import.meta.dirname, "..", "..");
const CONTEXT = runContext(RUNNER_ENV);
const GUIDE =
  "<https://github.com/permitio/permit-golang/blob/master/CONTRIBUTING.md" +
  "#leftover-scratch-environments|Leftover scratch environments>";
const WHAT_TO_DO = {
  type: "section",
  text: { type: "mrkdwn", verbatim: true, text: `What to do: ${GUIDE}.` },
};
const CONTEXT_BLOCK = {
  type: "context",
  elements: [
    {
      type: "mrkdwn",
      verbatim: true,
      text:
        `Branch \`master\` · Commit <${CONTEXT.commitUrl}|0123456> · ` +
        `<${CONTEXT.runUrl}|View the run>`,
    },
  ],
};

// A scheduled run that found none, as the sweep job's outputs give it.
const SCHEDULED = {
  ...RUNNER_ENV,
  GITHUB_EVENT_NAME: "schedule",
  [SECRET_NAME]: WEBHOOK,
  SWEEP_RESULT: "success",
  SWEEP_EXIT: "0",
  FOUND: "0",
  DELETED: "0",
  FAILED: "0",
  MODE: "list",
};
const NOT_ALL_DELETED = {
  SWEEP_RESULT: "failure",
  SWEEP_EXIT: "1",
  FOUND: "3",
  DELETED: "2",
  FAILED: "1",
  MODE: "delete",
};
const NO_COUNTS = { SWEEP_EXIT: "", FOUND: "", DELETED: "", FAILED: "" };

function run(env: Readonly<Record<string, string>> = {}): SweepRun {
  return readSweepRun({ ...SCHEDULED, ...env });
}

function payloadOf(env: Readonly<Record<string, string>>, level: string): SlackPayload {
  const message = buildSweepMessage(run(env));
  assert.equal(message?.level, level);
  assert.deepEqual(validatePayload(message.payload), message.payload);
  return message.payload;
}

function sectionText(payload: SlackPayload, index: number): string {
  const block = payload.blocks[index];
  assert.ok(block?.type === "section" && "text" in block, JSON.stringify(block));
  return block.text.text;
}

describe("buildSweepMessage", () => {
  it("posts nothing for a scheduled run that found no leftover", () => {
    assert.equal(outcome(run()), "none");
    assert.equal(buildSweepMessage(run()), null);
  });

  it("posts a pass for a manual run that found none, with the age it looked past", () => {
    assert.deepEqual(payloadOf({ GITHUB_EVENT_NAME: "workflow_dispatch" }, "plain"), {
      text: ":white_check_mark: No leftover scratch environments in permitio/permit-golang.",
      blocks: [
        {
          type: "section",
          text: {
            type: "mrkdwn",
            verbatim: true,
            text:
              ":white_check_mark: *No leftover scratch environments in permitio/permit-golang*. " +
              "The CI project holds no gosdk-ci environment older than 6 hours.",
          },
        },
        {
          type: "section",
          text: { type: "mrkdwn", verbatim: true, text: `How the sweep works: ${GUIDE}.` },
        },
        CONTEXT_BLOCK,
      ],
      unfurl_links: false,
      unfurl_media: false,
    });
  });

  it("posts a pass for a manual run that only listed, and one that deleted", () => {
    for (const mode of ["list", "delete"]) {
      const env = { GITHUB_EVENT_NAME: "workflow_dispatch", MODE: mode };
      assert.equal(outcome(run(env)), "none");
      assert.match(payloadOf(env, "plain").text, /^:white_check_mark: No leftover /);
    }
  });

  it("posts a notice when it found leftovers and only listed them", () => {
    assert.deepEqual(payloadOf({ FOUND: "15" }, "notice"), {
      text:
        ":information_source: 15 leftover scratch environments found in " +
        "permitio/permit-golang, none deleted.",
      blocks: [
        {
          type: "section",
          text: {
            type: "mrkdwn",
            verbatim: true,
            text:
              ":information_source: *15 leftover scratch environments found in " +
              "permitio/permit-golang, none deleted*. This run only lists them, in its job " +
              "summary. Once an admin sets the repository variable `SCRATCH_ENV_SWEEP` to " +
              "`delete`, every scheduled run deletes them, and so does a manual run with " +
              "`delete` ticked.",
          },
        },
        WHAT_TO_DO,
        CONTEXT_BLOCK,
      ],
      unfurl_links: false,
      unfurl_media: false,
    });
  });

  it("posts the notice for a manual run with delete ticked but deletes not turned on", () => {
    // scratchenvs sweeps in the mode list when SCRATCH_ENV_SWEEP is not delete.
    const env = { GITHUB_EVENT_NAME: "workflow_dispatch", FOUND: "2", MODE: "list" };
    assert.equal(outcome(run(env)), "found");
    assert.match(payloadOf(env, "notice").text, /2 leftover scratch environments found in /);
  });

  it("says plainly that it deleted the leftovers", () => {
    assert.deepEqual(payloadOf({ FOUND: "4", DELETED: "4", MODE: "delete" }, "plain"), {
      text: ":wastebasket: 4 leftover scratch environments deleted in permitio/permit-golang.",
      blocks: [
        {
          type: "section",
          text: {
            type: "mrkdwn",
            verbatim: true,
            text:
              ":wastebasket: *4 leftover scratch environments deleted in " +
              "permitio/permit-golang*. CI runs left them in the CI project. The job summary " +
              "lists them; the warning of each run's delete step says why it failed.",
          },
        },
        WHAT_TO_DO,
        CONTEXT_BLOCK,
      ],
      unfurl_links: false,
      unfurl_media: false,
    });
  });

  it("counts one environment in the singular", () => {
    const found = payloadOf({ FOUND: "1" }, "notice");
    assert.match(found.text, /: 1 leftover scratch environment found in /);
    const deleted = payloadOf({ FOUND: "1", DELETED: "1", MODE: "delete" }, "plain");
    assert.match(deleted.text, /: 1 leftover scratch environment deleted in /);
  });

  it("alerts when a leftover it tried to delete may still exist, with the counts", () => {
    assert.deepEqual(payloadOf(NOT_ALL_DELETED, "alert"), {
      text:
        ":rotating_light: Leftover scratch environments could not all be deleted in " +
        "permitio/permit-golang: 3 found, 2 deleted, 1 still there.",
      blocks: [
        {
          type: "header",
          text: {
            type: "plain_text",
            text:
              ":rotating_light: Leftover scratch environments could not all be deleted: " +
              "permitio/permit-golang",
            emoji: true,
          },
        },
        {
          type: "section",
          text: {
            type: "mrkdwn",
            verbatim: true,
            text:
              ":x: *3 found, 2 deleted, 1 still there.* The job summary says what the API " +
              "answered for each one still there.",
          },
        },
        WHAT_TO_DO,
        CONTEXT_BLOCK,
      ],
      unfurl_links: false,
      unfurl_media: false,
    });
  });

  it("alerts when scratchenvs did not run, saying why", () => {
    const payload = payloadOf(
      { SWEEP_RESULT: "failure", ...NO_COUNTS, SWEEP_EXIT: "2", MODE: "list" },
      "alert",
    );
    const why =
      "scratchenvs did not run: the secret `PERMITIO_SDK_CI_PROJECT_API_KEY` is not set or " +
      "is not a project's key, the CI project's environments could not be listed, or the job " +
      "summary could not be written";
    assert.deepEqual(payload, {
      text:
        ":rotating_light: Scratch environment sweep did not complete in " +
        `permitio/permit-golang: ${why}.`,
      blocks: [
        {
          type: "header",
          text: {
            type: "plain_text",
            text:
              ":rotating_light: Scratch environment sweep did not complete: " +
              "permitio/permit-golang",
            emoji: true,
          },
        },
        {
          type: "section",
          text: {
            type: "mrkdwn",
            verbatim: true,
            text:
              `:x: *The sweep did not run to the end*: ${why}. There is no result, which is ` +
              "not a clean one. Read the log and run the workflow again.",
          },
        },
        WHAT_TO_DO,
        CONTEXT_BLOCK,
      ],
      unfurl_links: false,
      unfurl_media: false,
    });
  });

  it("alerts when scratchenvs exited 2 after it listed, as when the summary failed", () => {
    // scratchenvs writes its counts once it listed, then exits 2 when the summary fails.
    const env = { SWEEP_RESULT: "failure", SWEEP_EXIT: "2", FOUND: "2", MODE: "delete" };
    assert.equal(outcome(run({ ...env, DELETED: "2" })), "did-not-complete");
    assert.match(payloadOf(env, "alert").text, /did not complete .*: scratchenvs did not run: /);
  });

  for (const [job, words] of [
    ["failure", "failed"],
    ["cancelled", "was cancelled"],
    ["skipped", "did not run"],
  ] as const) {
    it(`alerts when the sweep job ${words} before scratchenvs wrote its result`, () => {
      const payload = payloadOf({ SWEEP_RESULT: job, ...NO_COUNTS, MODE: "" }, "alert");
      assert.equal(
        sectionText(payload, 1),
        `:x: *The sweep did not run to the end*: the sweep job ${words} before scratchenvs ` +
          "wrote its result. There is no result, which is not a clean one. Read the log and " +
          "run the workflow again.",
      );
    });
  }

  it("does not count an exit 1 without counts as a leftover", () => {
    const payload = payloadOf({ ...NOT_ALL_DELETED, ...NO_COUNTS, SWEEP_EXIT: "1" }, "alert");
    assert.match(payload.text, /did not complete .*: scratchenvs exited 1 without writing its/);
  });

  it("does not count an exit 1 with no failure as a leftover", () => {
    const env = { ...NOT_ALL_DELETED, DELETED: "3", FAILED: "0" };
    assert.equal(outcome(run(env)), "did-not-complete");
  });

  it("does not take a job that passed but wrote no counts as a clean sweep", () => {
    const payload = payloadOf({ FOUND: "", DELETED: "", FAILED: "" }, "alert");
    assert.match(payload.text, /did not complete .*: scratchenvs exited 0 without writing its/);
  });

  it("does not take a job that passed with no mode as a clean sweep", () => {
    assert.equal(outcome(run({ FOUND: "2", MODE: "" })), "did-not-complete");
  });

  it("does not take a job that failed with an exit 0 as a clean sweep", () => {
    assert.equal(outcome(run({ SWEEP_RESULT: "failure" })), "did-not-complete");
  });

  it("alerts a manual run that did not pass, as a scheduled one", () => {
    const manual = run({ ...NOT_ALL_DELETED, GITHUB_EVENT_NAME: "workflow_dispatch" });
    assert.equal(buildSweepMessage(manual)?.level, "alert");
  });

  it("keeps a branch name from pinging, linking, formatting or breaking a line", () => {
    const branch = "<!channel> @here <https://evil.test|click> *bold* `code`\nnext ‮rtl";
    const payload = payloadOf({ ...NOT_ALL_DELETED, GITHUB_REF_NAME: branch }, "alert");
    const json = JSON.stringify(payload);
    for (const live of ["<!channel>", "@here", "<https://evil.test|click>", "‮", "\n"]) {
      assert.ok(!json.includes(JSON.stringify(live).slice(1, -1)), `posts ${live} as it is`);
    }
    assert.match(json, /&lt;!channel&gt; @​here &lt;https:\/\/evil\.test\|click&gt;/);
  });

  it("links a guide heading that CONTRIBUTING.md has", () => {
    const contributing = readFileSync(join(REPO_ROOT, "CONTRIBUTING.md"), "utf8");
    // GitHub's anchor: lower case, punctuation other than - and _ dropped, spaces as -.
    const anchors = [...contributing.matchAll(/^#+ (.+)$/gm)].map((match) =>
      (match[1] ?? "")
        .trim()
        .toLowerCase()
        .replaceAll(/[^\w\- ]/g, "")
        .replaceAll(" ", "-"),
    );
    assert.ok(anchors.includes(GUIDE_ANCHOR), `CONTRIBUTING.md has no #${GUIDE_ANCHOR}`);
  });

  it("words the age that scratch-env-sweep.yml passes to scratchenvs sweep", () => {
    const workflow = readFileSync(
      join(REPO_ROOT, ".github", "workflows", "scratch-env-sweep.yml"),
      "utf8",
    );
    const ages = [...workflow.matchAll(/-older-than-hours[= ](\d+)/g)].map((m) => Number(m[1]));
    assert.deepEqual(ages, [OLDER_THAN_HOURS]);
  });
});

describe("readSweepRun", () => {
  for (const [name, env, problem] of [
    ["a job result the runner never gives", { SWEEP_RESULT: "neutral" }, /SWEEP_RESULT/],
    ["no job result", { SWEEP_RESULT: "" }, /SWEEP_RESULT is not set/],
    ["an exit code that is not a number", { SWEEP_EXIT: "one" }, /SWEEP_EXIT is not a number/],
    ["a count that is not a number", { FOUND: "-1" }, /FOUND is not a number/],
    ["some counts but not all", { FAILED: "" }, /FOUND, DELETED and FAILED are not all set/],
    ["a mode it does not know", { MODE: "dry-run" }, /MODE is "dry-run", not list or delete/],
    ["a mode in another case", { MODE: "Delete" }, /MODE is "Delete"/],
  ] as const) {
    it(`refuses ${name}`, () => {
      assert.throws(
        () => run(env),
        (error) => {
          assert.ok(error instanceof InputError);
          assert.match(error.message, problem);
          return true;
        },
      );
    });
  }

  it("reads a schedule as scheduled, and any other event as manual", () => {
    assert.equal(run().scheduled, true);
    assert.equal(run({ GITHUB_EVENT_NAME: "workflow_dispatch" }).scheduled, false);
  });
});

describe("main", () => {
  it("posts nothing, and says so, for a scheduled run that found none", async () => {
    const { io, recorded } = recordingIo(SCHEDULED);
    assert.equal(await main(io), 0);
    assert.deepEqual(recorded.calls, []);
    assert.deepEqual(recorded.lines, [
      "The scheduled sweep found no leftover, so nothing is posted.",
    ]);
  });

  for (const [name, env, what] of [
    ["the alert", NOT_ALL_DELETED, "the sweep alert"],
    ["the notice", { FOUND: "2" }, "the sweep notice"],
    ["that it deleted them", { FOUND: "2", DELETED: "2", MODE: "delete" }, "the sweep result"],
    ["the pass of a manual run", { GITHUB_EVENT_NAME: "workflow_dispatch" }, "the sweep result"],
  ] as const) {
    it(`posts ${name} to the R&D webhook`, async () => {
      const { io, recorded } = recordingIo({ ...SCHEDULED, ...env });
      assert.equal(await main(io), 0, recorded.lines.join("\n"));
      assert.deepEqual(
        recorded.calls.map((call) => call.url),
        [WEBHOOK],
      );
      assert.equal(posted(recorded).length, 1);
      assert.deepEqual(recorded.lines, [`Posted ${what} to Slack.`]);
    });
  }

  it("reads the webhook from the R&D channel's secret", () => {
    assert.equal(SECRET_NAME, "PERMITIO_RND_SLACK_WEBHOOK_URL");
  });

  it("fails the step when Slack refuses the post", async () => {
    const { io, recorded } = recordingIo({ ...SCHEDULED, ...NOT_ALL_DELETED }, [
      new Response("no_service", { status: 404 }),
    ]);
    assert.equal(await main(io), 1);
    assert.equal(recorded.calls.length, 1);
    assert.deepEqual(recorded.lines, [
      "::error title=Slack post failed::Slack answered 404 (no_service). Check the " +
        "PERMITIO_RND_SLACK_WEBHOOK_URL secret.",
    ]);
  });

  it("fails the step when the webhook is not a Slack one", async () => {
    const { io, recorded } = recordingIo({
      ...SCHEDULED,
      ...NOT_ALL_DELETED,
      [SECRET_NAME]: "https://example.test/services/hook",
    });
    assert.equal(await main(io), 1);
    assert.deepEqual(recorded.calls, []);
  });

  it("fails the step without a webhook on permitio/permit-golang", async () => {
    const { io, recorded } = recordingIo({ ...SCHEDULED, ...NOT_ALL_DELETED, [SECRET_NAME]: "" });
    assert.equal(await main(io), 1);
    assert.deepEqual(recorded.calls, []);
    assert.match(
      recorded.lines.join("\n"),
      /^::error title=Slack not configured::PERMITIO_RND_SLACK_WEBHOOK_URL is not set/,
    );
  });

  it("skips the post with a notice without a webhook on a fork", async () => {
    const { io, recorded } = recordingIo({
      ...SCHEDULED,
      ...NOT_ALL_DELETED,
      GITHUB_REPOSITORY: "someone/permit-golang",
      [SECRET_NAME]: "",
    });
    assert.equal(await main(io), 0);
    assert.deepEqual(recorded.calls, []);
    assert.match(recorded.lines.join("\n"), /^::notice title=Slack not configured::/);
  });

  it("fails the step, posting nothing, on an input it cannot read", async () => {
    const { io, recorded } = recordingIo({ ...SCHEDULED, FOUND: "many" });
    assert.equal(await main(io), 2);
    assert.deepEqual(recorded.calls, []);
    assert.match(recorded.lines.join("\n"), /::error title=Slack message not built::FOUND/);
  });
});

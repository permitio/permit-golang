// Checks every Slack message in every case that slack-previews.ts lists, as it renders them
// here: that Slack takes it uncut, that untrusted text in it is inert, and that each job that
// posts has its message and its fallback. What a message says is checked by its script's own
// test. To look at the messages, run `node .github/scripts/slack-previews.ts`.
import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { jobsWithStep, type PostingJob, RUN_FAILED_STEP } from "./run-failed-step.ts";
import { TRUNCATED, validatePayload } from "./slack.ts";
import { buildPreviews, MESSAGES, type Preview, previewName } from "./slack-previews.ts";

const previews = await buildPreviews();

/** The mrkdwn texts of the message's blocks; none when nothing is posted. */
function mrkdwnTexts(preview: Preview) {
  return (preview.payload?.blocks ?? []).flatMap((block) => {
    if (block.type === "header") {
      return [];
    }
    if (block.type === "context") {
      return block.elements;
    }
    return "text" in block ? [block.text] : block.fields;
  });
}

/** The jobs as `<workflow file> <job>`, sorted. */
function jobNames(jobs: readonly PostingJob[]): string[] {
  return jobs.map(({ file, job }) => `${file} ${job}`).sort();
}

describe("every Slack message", () => {
  for (const preview of previews) {
    it(`${previewName(preview)}: valid Block Kit, within Slack's limits, as written`, () => {
      if (preview.payload !== null) {
        assert.deepEqual(validatePayload(preview.payload), preview.payload);
        assert.ok(
          !JSON.stringify(preview.payload).includes(TRUNCATED),
          "a text had to be cut to fit Slack's limits: make the message fit them itself",
        );
      }
    });
  }

  it("has an entry in MESSAGES for each job that runs a Slack script", async () => {
    const jobs = await jobsWithStep((step) => /\/[\w-]+-slack\.ts\b/.test(step.run ?? ""));
    assert.ok(jobs.length > 0, "no job runs a Slack script");
    assert.deepEqual(jobNames(MESSAGES.map((message) => message.job)), jobNames(jobs));
  });

  it(`has a fallback case for each job with the step "${RUN_FAILED_STEP}"`, async () => {
    const jobs = await jobsWithStep((step) => step.name === RUN_FAILED_STEP);
    assert.ok(jobs.length > 0, "no job has the step");
    const withFallback = MESSAGES.filter((message) =>
      message.cases.some((entry) => entry.case === "fallback" && entry.lastStep === true),
    );
    assert.deepEqual(jobNames(withFallback.map((message) => message.job)), jobNames(jobs));
    for (const preview of previews.filter((each) => each.case === "fallback")) {
      assert.ok(preview.payload !== null, `${previewName(preview)} posts nothing`);
    }
  });

  it("has a worst case that shows untrusted text, none of which pings, links or formats", () => {
    const worstCases = previews.filter((preview) => preview.case === "worst-case");
    assert.deepEqual(
      worstCases.map((preview) => preview.message),
      MESSAGES.map((message) => message.message),
    );
    for (const preview of worstCases) {
      const texts = mrkdwnTexts(preview).map((text) => text.text);
      const all = [preview.payload?.text ?? "", ...texts].join("\n");
      assert.ok(all.includes("&lt;!channel&gt;"), `${previewName(preview)} has no untrusted text`);
      for (const raw of ["<!channel>", "@here", "<https://evil.example", "`code`", "‮"]) {
        assert.ok(!all.includes(raw), `${previewName(preview)} has ${raw} as it was given`);
      }
      // Slack formats none of the text of a code span.
      const formatted = all.replaceAll(/`[^`\n]*`/g, "");
      for (const raw of ["*bold*", "_it_", "~s~"]) {
        assert.ok(!formatted.includes(raw), `${previewName(preview)} has ${raw} as it was given`);
      }
    }
  });

  it("sets verbatim on each mrkdwn text of a message", () => {
    // verbatim keeps Slack from linking a URL or a channel name, or parsing a mention, in plain
    // text.
    for (const preview of previews) {
      for (const text of mrkdwnTexts(preview)) {
        assert.equal(text.verbatim, true, `${previewName(preview)}: ${text.text}`);
      }
    }
  });

  it("words each job or step result rather than quoting GitHub's", () => {
    // "the audit job failed", not "the audit job ended failure" or "(job result: failure)".
    const raw = /\b(?:ended|result:|job|step) (?:success|failure|cancelled|skipped)\b/;
    for (const preview of previews) {
      assert.doesNotMatch(JSON.stringify(preview.payload), raw, previewName(preview));
    }
  });

  it("names each case once, with a sentence saying when it is posted", () => {
    for (const message of MESSAGES) {
      const names = message.cases.map((entry) => entry.case);
      assert.equal(new Set(names).size, names.length, `${message.message} repeats a case`);
      for (const entry of message.cases) {
        assert.match(entry.when, /^[^\n]+\.$/, `${message.message}--${entry.case}`);
      }
    }
  });
});

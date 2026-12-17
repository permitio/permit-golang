// Checks every Slack message in every case that slack-previews.ts lists, as it renders them
// here, which fails on a message that is not valid Block Kit: that Slack takes it uncut, that
// untrusted text in it is inert, that it ends with a link to its run, and that each job that
// posts has its message, its webhook and its fallback. What a message says is checked by its
// script's own test. To look at the messages, run `node .github/scripts/slack-previews.ts`.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { describe, it } from "node:test";

import { jobsWithStep, type PostingJob, RUN_FAILED_STEP } from "./run-failed-step.ts";
import { TRUNCATED } from "./slack.ts";
import { buildPreviews, MESSAGES, type Preview, previewName, runCase } from "./slack-previews.ts";
import { blockTexts } from "./slack-testing.ts";

const CONTRIBUTING = join(import.meta.dirname, "..", "..", "CONTRIBUTING.md");
const CHANNEL_SECRETS = {
  rnd: "PERMITIO_RND_SLACK_WEBHOOK_URL",
  security: "PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL",
  support: "PERMITIO_SUPPORT_GITHUB_SLACK_WEBHOOK_URL",
};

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
  it("fits Slack's limits itself, so that no text is cut", () => {
    for (const preview of previews) {
      assert.ok(!JSON.stringify(preview.payload).includes(TRUNCATED), previewName(preview));
    }
  });

  it("ends with the branch or the tag, the commit and the run, or with the run alone", () => {
    const repo = "https://github.com/permitio/permit-golang";
    const run = `<${repo}/actions/runs/42|View the run>`;
    const commit = `${repo}/commit/0123456789abcdef0123456789abcdef01234567`;
    const end = `\` · Commit <${commit}|0123456> · ${run}`;
    for (const preview of previews.filter((each) => each.case !== "fallback")) {
      if (preview.payload !== null) {
        const last = blockTexts(preview.payload).at(-1) ?? "";
        // The branch and commit of its run are the default branch's, not the pull request's.
        if (preview.message === "outside-prs") {
          assert.equal(last, run, previewName(preview));
          continue;
        }
        const onTag = ["release-verify", "tag-watchdog"].includes(preview.message);
        const start = onTag ? "Tag `" : "Branch `";
        assert.ok(
          last.startsWith(start) && last.endsWith(end),
          `${previewName(preview)} ends with ${last}`,
        );
      }
    }
  });

  it("links only to headings that CONTRIBUTING.md has", async () => {
    // GitHub's anchor: lower case, punctuation other than - and _ dropped, spaces as -.
    const headings = (await readFile(CONTRIBUTING, "utf8")).matchAll(/^#+ (.+)$/gm);
    const anchors = [...headings].map(([, heading = ""]) =>
      heading
        .trim()
        .toLowerCase()
        .replaceAll(/[^\w\- ]/g, "")
        .replaceAll(" ", "-"),
    );
    const linked = JSON.stringify(previews).matchAll(/CONTRIBUTING\.md#([^|]+)\|/g);
    const used = [...new Set([...linked].map(([, anchor = ""]) => anchor))];
    assert.ok(used.length > 0, "no message links to a heading");
    assert.deepEqual(
      used.filter((anchor) => !anchors.includes(anchor)),
      [],
    );
  });

  it("has an entry in MESSAGES for each job that runs a Slack script", async () => {
    const jobs = await jobsWithStep((step) => /\/[\w-]+-slack\.ts\b/.test(step.run ?? ""));
    assert.ok(jobs.length > 0, "no job runs a Slack script");
    assert.deepEqual(jobNames(MESSAGES.map((message) => message.job)), jobNames(jobs));
  });

  // outside-prs passes without it, as a run of a pull request does: outside-prs-slack.test.ts.
  for (const message of MESSAGES.filter((each) => each.message !== "outside-prs")) {
    it(`${message.message}: fails without its channel's webhook, naming the secret`, async () => {
      const entry = message.cases.find((each) => each.case === "worst-case");
      assert.ok(entry !== undefined, "no worst case");
      const unset = { ...entry, env: { ...entry.env, [message.secretName]: "" } };
      await assert.rejects(runCase(message, unset), (error: Error) => {
        const expected =
          `${message.message}--worst-case: exit 1, not 0, and 0 different posts. ::error ` +
          `title=Slack not configured::${CHANNEL_SECRETS[message.channel]} is not set`;
        assert.equal(error.message.slice(0, expected.length), expected);
        return true;
      });
    });
  }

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

  it("names each case once, as its preview's file has its name", () => {
    const names = previews.map(previewName);
    assert.deepEqual(names, [...new Set(names)]);
  });
});

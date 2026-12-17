// Tests for release-slack.ts: `node --test .github/scripts/release-slack.test.ts`.
import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { main, RELEASE_JOBS, SECRET_NAME } from "./release-slack.ts";
import { assertRefused, RUNNER_ENV, runMain, said, WEBHOOK } from "./slack-testing.ts";

const RELEASE_LINK =
  "*Release*\n<https://github.com/permitio/permit-golang/releases/tag/v2.1.0|v2.1.0>";
const NOT_RUN = {
  GATES_RESULT: "skipped",
  COVERAGE_RESULT: "skipped",
  DRAFT_RESULT: "skipped",
  PUBLISH_RESULT: "skipped",
  VERIFY_RESULT: "skipped",
  VERIFY_EXIT: "",
  ATTEST_OUTCOME: "",
};

/** The release of v2.1.0 whose every job passed, as the notify job gives it, with `env`. */
const step = (env: Readonly<Record<string, string>> = {}) =>
  runMain(main, {
    ...RUNNER_ENV,
    [SECRET_NAME]: WEBHOOK,
    TAG: "v2.1.0",
    VALIDATE_RESULT: "success",
    GATES_RESULT: "success",
    COVERAGE_RESULT: "success",
    DRAFT_RESULT: "success",
    PUBLISH_RESULT: "success",
    VERIFY_RESULT: "success",
    VERIFY_EXIT: "0",
    ATTEST_OUTCOME: "success",
    ...env,
  });

describe("the announcement of a release", () => {
  const verified =
    "The module proxy serves the zip built from the tagged commit, sum.golang.org has its hash, " +
    "and the zip's provenance and SBOM attestations verify.";

  it("links the release and pkg.go.dev, and says that it is the Latest release", async () => {
    const run = await step();

    assert.deepEqual(said(run), [
      ":rocket: permitio/permit-golang v2.1.0 is released: the Latest release.",
      ":rocket: *permitio/permit-golang v2.1.0 is released*: the Latest release.",
      verified,
      RELEASE_LINK,
      "*Go module*\n<https://pkg.go.dev/github.com/permitio/permit-golang/v2@v2.1.0|" +
        "github.com/permitio/permit-golang/v2@v2.1.0>",
    ]);
    assert.deepEqual(run.lines, ["Posted the release announcement to Slack."]);
  });

  it("says a release candidate is a pre-release, and links the run's repository", async () => {
    const run = await step({ TAG: "v2.1.0-rc.2", GITHUB_REPOSITORY: "someone/permit-golang" });
    const kind = "a release candidate, a pre-release that is never the Latest release";

    assert.deepEqual(said(run), [
      `:rocket: someone/permit-golang v2.1.0-rc.2 is released: ${kind}.`,
      `:rocket: *someone/permit-golang v2.1.0-rc.2 is released*: ${kind}.`,
      verified,
      "*Release*\n<https://github.com/someone/permit-golang/releases/tag/v2.1.0-rc.2|v2.1.0-rc.2>",
      "*Go module*\n<https://pkg.go.dev/github.com/permitio/permit-golang/v2@v2.1.0-rc.2|" +
        "github.com/permitio/permit-golang/v2@v2.1.0-rc.2>",
    ]);
  });

  for (const tag of [
    "2.1.0",
    "v2.1",
    "v3.0.0",
    "v2.01.0",
    "v2.1.00",
    "v2.1.0-rc.0",
    "v2.1.0-beta.1",
    "v2.1.0\n",
    "<!here> v2.1.0",
  ]) {
    it(`refuses the tag ${JSON.stringify(tag)}, which is not a v2 release tag`, async () => {
      const run = await step({ TAG: tag });

      assertRefused(run, "TAG");
      assert.deepEqual(run.lines, [
        "::error title=Slack message not built::TAG is not a v2 release tag, such as v2.1.0 or " +
          "v2.1.0-rc.1, although every job passed.",
      ]);
    });
  }
});

describe("the alert that a release failed", () => {
  for (const { variable, name, advisory } of RELEASE_JOBS) {
    it(`is ${advisory ? "not " : ""}posted when only ${name} did not pass`, async () => {
      for (const [result, words] of [
        ["failure", "failed"],
        ["cancelled", "was cancelled"],
        ["skipped", "did not run"],
      ] as const) {
        const run = await step({ [variable]: result });

        if (advisory) {
          assert.deepEqual(run.lines, ["Posted the release announcement to Slack."], result);
          continue;
        }
        const [text, ...texts] = said(run);
        assert.equal(text, `:x: Release failed: permitio/permit-golang v2.1.0: ${name} ${words}.`);
        assert.ok(texts.at(-1)?.split("\n").includes(`:x: ${name} ${words}`), texts.at(-1));
        assert.deepEqual(run.lines, ["Posted that the release failed to Slack."]);
      }
    });
  }

  it("names the jobs that failed and how each job ended, and links no release", async () => {
    const run = await step({ ...NOT_RUN, GATES_RESULT: "failure", COVERAGE_RESULT: "failure" });

    assert.deepEqual(said(run), [
      ":x: Release failed: permitio/permit-golang v2.1.0: gates failed; coverage failed.",
      ":x: Release failed: permitio/permit-golang v2.1.0",
      "*The release of v2.1.0 failed*: gates failed; coverage failed. The run's log says why.",
      "*Jobs*\n:white_check_mark: validate\n:warning: gates failed (advisory)\n" +
        ":x: coverage failed\n:x: draft did not run\n:x: publish did not run\n" +
        ":x: verify did not run",
    ]);
  });

  it("links the release once publish passed", async () => {
    const run = await step({ VERIFY_RESULT: "failure", VERIFY_EXIT: "1" });

    assert.equal(said(run)[3], RELEASE_LINK);
  });

  it("shows a tag that validate refused as code only, with no link", async () => {
    const run = await step({ TAG: "v2.1", VERIFY_RESULT: "failure", VERIFY_EXIT: "1" });
    const [text, title, headline, jobs] = said(run);

    assert.equal(text, ":x: Release failed: permitio/permit-golang `v2.1`: verify failed.");
    assert.equal(title, ":x: Release failed: permitio/permit-golang");
    assert.match(headline ?? "", /^\*`v2\.1` is published, but verify failed\*: /);
    assert.match(jobs ?? "", /^\*Jobs\*\n/);
  });

  const draftLeft =
    " A draft that the run left stays a draft, which only maintainers see: delete it before you " +
    "run the workflow again.";
  for (const [what, env, headline] of [
    [
      "the run was cancelled in gates",
      { ...NOT_RUN, GATES_RESULT: "cancelled" },
      "*The release of v2.1.0 failed*: gates was cancelled. The run's log says why.",
    ],
    [
      "no job ran",
      { ...NOT_RUN, VALIDATE_RESULT: "skipped" },
      "*The release of v2.1.0 failed*: validate, coverage, draft, publish and verify did not " +
        "run. The run's log says why.",
    ],
    [
      "draft failed after it may have created one",
      { ...NOT_RUN, GATES_RESULT: "success", COVERAGE_RESULT: "success", DRAFT_RESULT: "failure" },
      `*The release of v2.1.0 failed*: draft failed. The run's log says why.${draftLeft}`,
    ],
    [
      "the version did not verify",
      { VERIFY_RESULT: "failure", VERIFY_EXIT: "1", ATTEST_OUTCOME: "skipped" },
      "*v2.1.0 is published, but verify failed*: the version did not verify, and a published " +
        "version cannot change: retract it in the next patch release, as Releases in " +
        "CONTRIBUTING.md says.",
    ],
    [
      "the check of the version did not run",
      { VERIFY_RESULT: "failure", VERIFY_EXIT: "2", ATTEST_OUTCOME: "skipped" },
      "*v2.1.0 is published, but verify failed*: its check did not run (exit 2), which says " +
        "nothing of the version: run the verify job again.",
    ],
    [
      "verify was cancelled before it checked the version",
      { VERIFY_RESULT: "cancelled", VERIFY_EXIT: "", ATTEST_OUTCOME: "" },
      "*v2.1.0 is published, but verify was cancelled*: it stopped before it checked the " +
        "version, which says nothing of the version: run the verify job again.",
    ],
    [
      "the attestations did not verify",
      { VERIFY_RESULT: "failure", ATTEST_OUTCOME: "failure" },
      "*v2.1.0 is published, but verify failed*: the version verifies, but the check of its " +
        "zip's attestations failed: the verify job's log says why.",
    ],
    [
      "the check of the attestations did not run",
      { VERIFY_RESULT: "failure", ATTEST_OUTCOME: "" },
      "*v2.1.0 is published, but verify failed*: the version verifies, but the check of its " +
        "zip's attestations did not run: the verify job's log says why.",
    ],
    [
      "verify failed after both of its checks passed",
      { VERIFY_RESULT: "failure" },
      "*v2.1.0 is published, but verify failed*: both of its checks passed, but the job did " +
        "not: the verify job's log says why.",
    ],
  ] as const) {
    it(`says what to do when ${what}`, async () => {
      assert.equal(said(await step(env))[2], headline);
    });
  }

  for (const [name, value] of [
    ["PUBLISH_RESULT", "neutral"],
    ["VERIFY_EXIT", "-1"],
    ["ATTEST_OUTCOME", "done"],
    ["TAG", ""],
  ] as const) {
    it(`is not posted on ${name}=${JSON.stringify(value)}, which is refused`, async () => {
      assertRefused(await step({ VERIFY_RESULT: "failure", [name]: value }), name);
    });
  }
});

// Tests for release-verify-slack.ts: `node --test .github/scripts/release-verify-slack.test.ts`.
import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { SECRET_NAME } from "./release-slack.ts";
import { main } from "./release-verify-slack.ts";
import { assertRefused, RUNNER_ENV, runMain, said, WEBHOOK } from "./slack-testing.ts";

const RELEASE_LINK =
  "*Release*\n<https://github.com/permitio/permit-golang/releases/tag/v2.1.0|v2.1.0>";

/** The check of the published v2.1.0 that passed, as the notify job gives it, with `env`. */
const step = (env: Readonly<Record<string, string>> = {}) =>
  runMain(main, {
    ...RUNNER_ENV,
    [SECRET_NAME]: WEBHOOK,
    GITHUB_REF_NAME: "v2.1.0",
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
    const run = await step({
      GITHUB_REF_NAME: "v2.1.0-rc.2",
      GITHUB_REPOSITORY: "someone/permit-golang",
    });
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

  it("is refused for a tag that is not a v2 release tag", async () => {
    assertRefused(await step({ GITHUB_REF_NAME: "v2.1" }), "GITHUB_REF_NAME");
  });
});

describe("the alert that a published release did not verify", () => {
  it("names the release, says why and links it", async () => {
    const run = await step({ VERIFY_RESULT: "failure", VERIFY_EXIT: "1" });

    assert.deepEqual(said(run), [
      ":x: Release failed: permitio/permit-golang v2.1.0: verify failed.",
      ":x: Release failed: permitio/permit-golang v2.1.0",
      "*v2.1.0 is published, but verify failed*: the version did not verify, and a published " +
        "version cannot change: retract it in the next patch release, as Releases in " +
        "CONTRIBUTING.md says.",
      RELEASE_LINK,
    ]);
    assert.deepEqual(run.lines, ["Posted that the release did not verify to Slack."]);
  });

  it("shows a tag that is not a release tag as code only, with no link", async () => {
    const run = await step({
      GITHUB_REF_NAME: "v2.1",
      VERIFY_RESULT: "failure",
      VERIFY_EXIT: "",
      ATTEST_OUTCOME: "failure",
    });

    assert.deepEqual(said(run), [
      ":x: Release failed: permitio/permit-golang `v2.1`: verify failed.",
      ":x: Release failed: permitio/permit-golang",
      "*`v2.1` is published, but verify failed*: the check of its zip's attestations failed, so " +
        "the version was not checked: the verify job's log says why.",
    ]);
  });

  for (const [what, env, headline] of [
    [
      "the check of the version did not run",
      { VERIFY_RESULT: "failure", VERIFY_EXIT: "2" },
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
    ["VERIFY_RESULT", "neutral"],
    ["VERIFY_EXIT", "-1"],
    ["ATTEST_OUTCOME", "done"],
  ] as const) {
    it(`is not posted on ${name}=${JSON.stringify(value)}, which is refused`, async () => {
      assertRefused(await step({ VERIFY_RESULT: "failure", [name]: value }), name);
    });
  }
});

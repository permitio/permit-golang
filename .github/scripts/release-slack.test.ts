// Tests for release-slack.ts: `node --test .github/scripts/release-slack.test.ts`.
import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { main, RELEASE_JOBS, SECRET_NAME } from "./release-slack.ts";
import { assertRefused, RUNNER_ENV, runMain, said, WEBHOOK } from "./slack-testing.ts";

const NOT_RUN = {
  GATES_RESULT: "skipped",
  COVERAGE_RESULT: "skipped",
  PUBLISH_RESULT: "skipped",
  VERIFY_EXIT: "",
};
const RELEASE_LINK =
  "*Release*\n<https://github.com/permitio/permit-golang/releases/tag/v2.1.0|v2.1.0>";

/** The release run of v2.1.0 whose every job passed, as the notify job gives it, with `env`. */
const step = (env: Readonly<Record<string, string>> = {}) =>
  runMain(main, {
    ...RUNNER_ENV,
    [SECRET_NAME]: WEBHOOK,
    GITHUB_REF_NAME: "v2.1.0",
    VALIDATE_RESULT: "success",
    GATES_RESULT: "success",
    COVERAGE_RESULT: "success",
    PUBLISH_RESULT: "success",
    VERIFY_EXIT: "0",
    LATEST_TAG: "v2.1.0",
    ...env,
  });

describe("the announcement of a release", () => {
  const verified =
    "The module proxy serves the zip built from the tag's commit, sum.golang.org has its hash, " +
    "and its build provenance and SBOM are signed.";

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

  for (const [tag, latest, kind] of [
    ["v2.0.1", "v2.1.0", "not marked as the Latest release"],
    ["v2.1.0", "", "whether it is the Latest release could not be read"],
    ["v2.1.0-rc.2", "v2.0.0", "a release candidate"],
    ["v2.1.0-rc.2", "", "a release candidate"],
    [
      "v2.1.0-rc.2",
      "v2.1.0-rc.2",
      "a release candidate, but GitHub marks it as the Latest release",
    ],
  ] as const) {
    it(`says of ${tag}, with "${latest}" as Latest: ${kind}`, async () => {
      const [text, headline] = said(await step({ GITHUB_REF_NAME: tag, LATEST_TAG: latest }));

      assert.equal(text, `:rocket: permitio/permit-golang ${tag} is released: ${kind}.`);
      assert.equal(headline, `:rocket: *permitio/permit-golang ${tag} is released*: ${kind}.`);
    });
  }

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
      const run = await step({ GITHUB_REF_NAME: tag });

      assertRefused(run, "GITHUB_REF_NAME");
      assert.deepEqual(run.lines, [
        "::error title=Slack message not built::GITHUB_REF_NAME is not a v2 release tag, such as " +
          "v2.1.0 or v2.1.0-rc.1, although every job passed.",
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
        const reason = result === "skipped" ? "no job ran" : `${name} ${words}`;
        assert.equal(text, `:x: Release failed: permitio/permit-golang v2.1.0: ${reason}.`);
        assert.ok(texts.at(-1)?.split("\n").includes(`:x: ${name} ${words}`), texts.at(-1));
        assert.deepEqual(run.lines, ["Posted that the release failed to Slack."]);
      }
    });
  }

  it("says that the version is published, what failed and what to do", async () => {
    const run = await step({ ...NOT_RUN, GATES_RESULT: "failure", COVERAGE_RESULT: "failure" });

    assert.deepEqual(said(run), [
      ":x: Release failed: permitio/permit-golang v2.1.0: gates failed; coverage failed.",
      ":x: Release failed: permitio/permit-golang v2.1.0",
      "*v2.1.0 is published, but its release failed*: gates failed; coverage failed. The version " +
        "is public, but its release is not signed. The run's log says why: run the failed jobs " +
        "again, or withdraw the version, as Releases in CONTRIBUTING.md says.",
      RELEASE_LINK,
      "*Jobs*\n:white_check_mark: validate\n:warning: gates failed (advisory)\n" +
        ":x: coverage failed\n:x: publish did not run",
    ]);
  });

  it("shows a tag that validate refused as code only, with no link", async () => {
    const run = await step({ ...NOT_RUN, GITHUB_REF_NAME: "v2.1", VALIDATE_RESULT: "failure" });
    const [text, title, headline, ...fields] = said(run);

    assert.equal(text, ":x: Release failed: permitio/permit-golang `v2.1`: validate failed.");
    assert.equal(title, ":x: Release failed: permitio/permit-golang");
    assert.match(headline ?? "", /^\*`v2\.1` is published, but its release failed\*: /);
    assert.equal(fields.length, 1);
    assert.match(fields[0] ?? "", /^\*Jobs\*\n/);
  });

  for (const [what, exit, words] of [
    [
      "the version did not verify",
      "1",
      "The version did not verify, and a published version cannot change: retract it in the next " +
        "patch release, as Releases in CONTRIBUTING.md says.",
    ],
    [
      "the check of the version did not run",
      "2",
      "The check of the version did not run (exit 2), which says nothing of the version: run the " +
        "publish job again.",
    ],
    [
      "the version verified but was not signed",
      "0",
      "The version is public, but its release is not signed. The run's log says why: run the " +
        "failed jobs again, or withdraw the version, as Releases in CONTRIBUTING.md says.",
    ],
  ] as const) {
    it(`says what to do when ${what}`, async () => {
      const headline = said(await step({ PUBLISH_RESULT: "failure", VERIFY_EXIT: exit }))[2];

      assert.equal(
        headline,
        `*v2.1.0 is published, but its release failed*: publish failed. ${words}`,
      );
    });
  }

  for (const [name, value] of [
    ["PUBLISH_RESULT", "neutral"],
    ["VERIFY_EXIT", "-1"],
    ["GITHUB_REF_NAME", ""],
  ] as const) {
    it(`is not posted on ${name}=${JSON.stringify(value)}, which is refused`, async () => {
      assertRefused(await step({ VALIDATE_RESULT: "failure", [name]: value }), name);
    });
  }
});

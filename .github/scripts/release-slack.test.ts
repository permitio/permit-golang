// Tests for release-slack.ts: `node --test .github/scripts/release-slack.test.ts`.
import assert from "node:assert/strict";
import { describe, it } from "node:test";

import {
  buildFailurePayload,
  buildReleasePayload,
  main,
  MODULE,
  readReleaseRun,
  RELEASE_JOBS,
  type ReleaseRun,
  released,
  SECRET_NAME,
} from "./release-slack.ts";
import {
  type Block,
  InputError,
  JOB_RESULTS,
  type SlackPayload,
  validatePayload,
} from "./slack.ts";
import { posted, recordingIo, RUNNER_ENV, WEBHOOK } from "./slack-testing.ts";

const RELEASE_URL = "https://github.com/permitio/permit-golang/releases/tag/v2.1.0";
const PKG_URL = "https://pkg.go.dev/github.com/permitio/permit-golang/v2@v2.1.0";
const RUN_LINK = "<https://github.com/permitio/permit-golang/actions/runs/42|View the run>";

const PASSED = {
  VALIDATE_RESULT: "success",
  GATES_RESULT: "success",
  COVERAGE_RESULT: "success",
  DRAFT_RESULT: "success",
  PUBLISH_RESULT: "success",
  VERIFY_RESULT: "success",
  VERIFY_EXIT: "0",
  ATTEST_OUTCOME: "success",
};

const ENV: Readonly<Record<string, string>> = {
  ...RUNNER_ENV,
  ...PASSED,
  GITHUB_EVENT_NAME: "workflow_dispatch",
  [SECRET_NAME]: WEBHOOK,
  TAG: "v2.1.0",
};

/** The run of a release whose every job passed, with `change` made to its environment. */
function run(change: Readonly<Record<string, string>> = {}): ReleaseRun {
  return readReleaseRun({ ...ENV, ...change });
}

/** The env of a release whose verify job failed after publish, as release.yml gives it. */
function verifyFailed(change: Readonly<Record<string, string>>): Record<string, string> {
  return { ...ENV, VERIFY_RESULT: "failure", ...change };
}

function blockTexts(payload: SlackPayload): string[] {
  return payload.blocks.flatMap((block: Block) => {
    switch (block.type) {
      case "header": {
        return [block.text.text];
      }
      case "context": {
        return block.elements.map((element) => element.text);
      }
      case "section": {
        return "fields" in block ? block.fields.map((field) => field.text) : [block.text.text];
      }
    }
  });
}

/** The first section's text: what the message says happened. */
function headline(payload: SlackPayload): string {
  const block = payload.blocks.find((candidate) => candidate.type === "section");
  assert.ok(block?.type === "section" && "text" in block, "no section with text");
  return block.text.text;
}

/** The text of the field that starts with `title`. */
function fieldText(payload: SlackPayload, title: string): string | undefined {
  return blockTexts(payload).find((text) => text.startsWith(`*${title}*\n`));
}

describe("released", () => {
  it("is true when every job passed", () => {
    assert.equal(released(run()), true);
  });

  for (const job of RELEASE_JOBS) {
    for (const result of JOB_RESULTS.filter((known) => known !== "success")) {
      const expected = job.advisory;
      it(`is ${expected} when ${job.name} ${result === "skipped" ? "did not run" : result}`, () => {
        assert.equal(released(run({ [job.variable]: result })), expected);
      });
    }
  }
});

describe("buildReleasePayload", () => {
  it("announces the tag, the release, pkg.go.dev and that it is the Latest release", () => {
    const payload = buildReleasePayload(run());

    assert.equal(
      payload.text,
      ":rocket: permitio/permit-golang v2.1.0 is released: the Latest release.",
    );
    assert.deepEqual(blockTexts(payload), [
      ":rocket: *permitio/permit-golang v2.1.0 is released*: the Latest release.",
      "The module proxy serves the zip built from the tagged commit, sum.golang.org has its " +
        "hash, and the zip's provenance and SBOM attestations verify.",
      `*Release*\n<${RELEASE_URL}|v2.1.0>`,
      `*Go module*\n<${PKG_URL}|${MODULE}@v2.1.0>`,
      "Branch `master` · Commit " +
        `<https://github.com/permitio/permit-golang/commit/${RUNNER_ENV.GITHUB_SHA}|0123456> · ` +
        RUN_LINK,
    ]);
    assert.equal(payload.unfurl_links, false);
    assert.deepEqual(validatePayload(payload), payload);
  });

  it("says a release candidate is a pre-release, never the Latest release", () => {
    const payload = buildReleasePayload(run({ TAG: "v2.1.0-rc.2" }));

    assert.equal(
      headline(payload),
      ":rocket: *permitio/permit-golang v2.1.0-rc.2 is released*: a release candidate, a " +
        "pre-release that is never the Latest release.",
    );
    assert.equal(
      fieldText(payload, "Release"),
      `*Release*\n<${RELEASE_URL.replace("v2.1.0", "v2.1.0-rc.2")}|v2.1.0-rc.2>`,
    );
    assert.equal(
      fieldText(payload, "Go module"),
      `*Go module*\n<${PKG_URL.replace("v2.1.0", "v2.1.0-rc.2")}|${MODULE}@v2.1.0-rc.2>`,
    );
  });

  it("announces a release whose gates failed, as coverage let it go on", () => {
    const payload = buildReleasePayload(run({ GATES_RESULT: "failure" }));

    assert.match(headline(payload), /is released\*: the Latest release\.$/);
  });

  it("links the release of the repository the run is in", () => {
    const payload = buildReleasePayload(run({ GITHUB_REPOSITORY: "someone/permit-golang" }));

    assert.equal(
      fieldText(payload, "Release"),
      "*Release*\n<https://github.com/someone/permit-golang/releases/tag/v2.1.0|v2.1.0>",
    );
    assert.equal(fieldText(payload, "Go module"), `*Go module*\n<${PKG_URL}|${MODULE}@v2.1.0>`);
  });

  for (const tag of [
    "2.1.0",
    "v2.1",
    "v1.3.0",
    "v3.0.0",
    "v2.01.0",
    "v2.1.00",
    "v2.1.0-rc.0",
    "v2.1.0-rc.01",
    "v2.1.0-beta.1",
    "v2.1.0rc1",
    "v2.1.0-rc.1 ",
    "v2.1.0\n",
    "<!here> v2.1.0",
  ]) {
    it(`refuses the tag ${JSON.stringify(tag)}, which is not a v2 release tag`, () => {
      assert.throws(() => buildReleasePayload(run({ TAG: tag })), InputError);
    });
  }
});

describe("buildFailurePayload", () => {
  const failed = (change: Readonly<Record<string, string>>) =>
    buildFailurePayload(run({ ...change }));

  it("names the tag and the job that failed, and how each job ended", () => {
    const payload = failed({
      GATES_RESULT: "failure",
      COVERAGE_RESULT: "failure",
      DRAFT_RESULT: "skipped",
      PUBLISH_RESULT: "skipped",
      VERIFY_RESULT: "skipped",
      VERIFY_EXIT: "",
      ATTEST_OUTCOME: "",
    });

    assert.equal(
      payload.text,
      ":x: Release failed: permitio/permit-golang v2.1.0: gates failed; coverage failed.",
    );
    assert.deepEqual(blockTexts(payload), [
      ":x: Release failed: permitio/permit-golang v2.1.0",
      "*The release of v2.1.0 failed*: gates failed; coverage failed. The run's log says why.",
      "*Jobs*\n" +
        ":white_check_mark: validate\n" +
        ":warning: gates failed (advisory)\n" +
        ":x: coverage failed\n" +
        ":x: draft did not run\n" +
        ":x: publish did not run\n" +
        ":x: verify did not run",
      "Branch `master` · Commit " +
        `<https://github.com/permitio/permit-golang/commit/${RUNNER_ENV.GITHUB_SHA}|0123456> · ` +
        RUN_LINK,
    ]);
    assert.deepEqual(validatePayload(payload), payload);
  });

  it("names a job that was cancelled, and the advisory gates when it was", () => {
    const payload = failed({
      GATES_RESULT: "cancelled",
      COVERAGE_RESULT: "skipped",
      DRAFT_RESULT: "skipped",
      PUBLISH_RESULT: "skipped",
      VERIFY_RESULT: "skipped",
    });

    assert.equal(
      payload.text,
      ":x: Release failed: permitio/permit-golang v2.1.0: gates was cancelled.",
    );
    const jobs = fieldText(payload, "Jobs") ?? "";
    assert.match(jobs, /\n:warning: gates was cancelled \(advisory\)\n/);
  });

  it("names the jobs that did not run when none failed or was cancelled", () => {
    const payload = failed({
      VALIDATE_RESULT: "skipped",
      GATES_RESULT: "skipped",
      COVERAGE_RESULT: "skipped",
      DRAFT_RESULT: "skipped",
      PUBLISH_RESULT: "skipped",
      VERIFY_RESULT: "skipped",
    });

    assert.equal(
      payload.text,
      ":x: Release failed: permitio/permit-golang v2.1.0: validate, coverage, draft, publish " +
        "and verify did not run.",
    );
  });

  it("links no release before publish passed, and says a draft stays a draft", () => {
    const payload = failed({ PUBLISH_RESULT: "failure", VERIFY_RESULT: "skipped" });

    assert.equal(fieldText(payload, "Release"), undefined);
    assert.equal(
      headline(payload),
      "*The release of v2.1.0 failed*: publish failed. The run's log says why. A draft that " +
        "the run left stays a draft, which only maintainers see: delete it before you run the " +
        "workflow again.",
    );
  });

  it("says a draft stays a draft when draft failed after it may have created one", () => {
    const payload = failed({
      DRAFT_RESULT: "failure",
      PUBLISH_RESULT: "skipped",
      VERIFY_RESULT: "skipped",
    });

    assert.match(headline(payload), /: draft failed\. The run's log says why\. A draft that /);
  });

  for (const [what, change, words] of [
    [
      "the version did not verify, exit 1",
      { VERIFY_EXIT: "1", ATTEST_OUTCOME: "skipped" },
      "*v2.1.0 is published, but verify failed*: the version did not verify, and a published " +
        "version cannot change: retract it in the next patch release, as Releases in " +
        "CONTRIBUTING.md says.",
    ],
    [
      "its check did not run, exit 2",
      { VERIFY_EXIT: "2", ATTEST_OUTCOME: "skipped" },
      "*v2.1.0 is published, but verify failed*: its check did not run (exit 2), which says " +
        "nothing of the version: run the verify job again.",
    ],
    [
      "release-verify.sh exited with another code",
      { VERIFY_EXIT: "127", ATTEST_OUTCOME: "skipped" },
      "*v2.1.0 is published, but verify failed*: its check did not run (exit 127), which says " +
        "nothing of the version: run the verify job again.",
    ],
    [
      "the attestations did not verify",
      { VERIFY_EXIT: "0", ATTEST_OUTCOME: "failure" },
      "*v2.1.0 is published, but verify failed*: the version verifies, but the check of its " +
        "zip's attestations failed: the verify job's log says why.",
    ],
    [
      "the job stopped before release-verify.sh ran",
      { VERIFY_EXIT: "", ATTEST_OUTCOME: "skipped" },
      "*v2.1.0 is published, but verify failed*: it stopped before it checked the version, " +
        "which says nothing of the version: run the verify job again.",
    ],
    [
      "both checks passed, and the job failed after them",
      { VERIFY_EXIT: "0", ATTEST_OUTCOME: "success" },
      "*v2.1.0 is published, but verify failed*: both of its checks passed, but the job did " +
        "not: the verify job's log says why.",
    ],
  ] as const) {
    it(`says in words why verify failed when ${what}`, () => {
      const payload = buildFailurePayload(readReleaseRun(verifyFailed(change)));

      assert.equal(headline(payload), words);
      assert.equal(
        payload.text,
        ":x: Release failed: permitio/permit-golang v2.1.0: verify failed.",
      );
      assert.equal(fieldText(payload, "Release"), `*Release*\n<${RELEASE_URL}|v2.1.0>`);
      assert.match(
        fieldText(payload, "Jobs") ?? "",
        /\n:white_check_mark: publish\n:x: verify failed$/,
      );
      assert.deepEqual(validatePayload(payload), payload);
    });
  }

  it("says verify was cancelled, and why that says nothing of the version", () => {
    const cancelled = { VERIFY_RESULT: "cancelled", VERIFY_EXIT: "", ATTEST_OUTCOME: "" };
    const payload = buildFailurePayload(readReleaseRun(verifyFailed(cancelled)));

    assert.equal(
      headline(payload),
      "*v2.1.0 is published, but verify was cancelled*: it stopped before it checked the " +
        "version, which says nothing of the version: run the verify job again.",
    );
    assert.equal(
      payload.text,
      ":x: Release failed: permitio/permit-golang v2.1.0: verify was cancelled.",
    );
  });

  it("words an attestation check that was cancelled", () => {
    const payload = buildFailurePayload(
      readReleaseRun(verifyFailed({ VERIFY_RESULT: "cancelled", ATTEST_OUTCOME: "cancelled" })),
    );

    assert.match(headline(payload), /the check of its zip's attestations was cancelled:/);
  });

  for (const tag of ["latest", "v2.1", "<!here> *v9* `x` <https://evil.example|y> & @channel"]) {
    it(`shows the tag ${JSON.stringify(tag)}, which validate refused, as inert code only`, () => {
      const payload = failed({
        TAG: tag,
        VALIDATE_RESULT: "failure",
        GATES_RESULT: "skipped",
        COVERAGE_RESULT: "skipped",
        DRAFT_RESULT: "skipped",
        PUBLISH_RESULT: "skipped",
        VERIFY_RESULT: "skipped",
      });

      assert.deepEqual(validatePayload(payload), payload);
      const [title] = blockTexts(payload);
      assert.equal(title, ":x: Release failed: permitio/permit-golang");
      assert.match(payload.text, /^:x: Release failed: permitio\/permit-golang `[^`]+`: validate/);
      assert.match(headline(payload), /^\*The release of `[^`]+` failed\*: validate failed\./);
      const json = JSON.stringify(payload);
      assert.ok(!json.includes("<!here>"), json);
      assert.ok(!json.includes("<https://evil.example"), json);
      assert.doesNotMatch(json, /@(?:channel|here)\b/);
    });
  }

  it("keeps a refused tag out of the Release link even when publish passed", () => {
    const payload = failed({ TAG: "v2.1", VERIFY_RESULT: "failure", VERIFY_EXIT: "1" });

    assert.equal(fieldText(payload, "Release"), undefined);
    assert.match(headline(payload), /^\*`v2\.1` is published, but verify failed\*/);
  });

  it("cuts a long refused tag to fit", () => {
    const payload = failed({ TAG: "x".repeat(5000), VALIDATE_RESULT: "failure" });

    assert.deepEqual(validatePayload(payload), payload);
    assert.ok(payload.text.length < 400, payload.text);
  });
});

describe("readReleaseRun", () => {
  it("reads each job's result in the order of the run, and verify's outputs", () => {
    const release = run({ VERIFY_EXIT: "2", ATTEST_OUTCOME: "skipped" });

    assert.deepEqual(
      release.jobs.map((job) => [job.name, job.result, job.advisory]),
      [
        ["validate", "success", false],
        ["gates", "success", true],
        ["coverage", "success", false],
        ["draft", "success", false],
        ["publish", "success", false],
        ["verify", "success", false],
      ],
    );
    assert.deepEqual(release.verification, { exit: 2, attestations: "skipped" });
    assert.equal(release.tag, "v2.1.0");
  });

  it("reads verify's outputs as unset when the job gave none", () => {
    assert.deepEqual(run({ VERIFY_EXIT: "", ATTEST_OUTCOME: "" }).verification, {
      exit: null,
      attestations: null,
    });
  });

  for (const [name, value] of [
    ["TAG", ""],
    ["VALIDATE_RESULT", ""],
    ["GATES_RESULT", "neutral"],
    ["VERIFY_RESULT", "passed"],
    ["VERIFY_EXIT", "one"],
    ["VERIFY_EXIT", "-1"],
    ["ATTEST_OUTCOME", "ok"],
    ["GITHUB_RUN_ID", "x"],
  ] as const) {
    it(`refuses ${name}=${JSON.stringify(value)}`, () => {
      assert.throws(() => run({ [name]: value }), InputError);
    });
  }
});

describe("main", () => {
  it("posts the announcement to the R&D webhook", async () => {
    const { io, recorded } = recordingIo({
      ...ENV,
      PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL: "https://hooks.slack.com/services/T0/B0/sec",
    });

    assert.equal(await main(io), 0);
    assert.deepEqual(
      recorded.calls.map((call) => call.url),
      [WEBHOOK],
    );
    assert.deepEqual(posted(recorded), [buildReleasePayload(run())]);
    assert.deepEqual(recorded.lines, ["Posted the release announcement to Slack."]);
  });

  for (const job of RELEASE_JOBS.filter((candidate) => !candidate.advisory)) {
    for (const result of ["failure", "cancelled", "skipped"] as const) {
      it(`posts that the release failed when ${job.name} ended ${result}`, async () => {
        const { io, recorded } = recordingIo({ ...ENV, [job.variable]: result });

        assert.equal(await main(io), 0);
        const [payload] = posted(recorded);
        assert.ok(payload !== undefined);
        assert.ok(payload.text.startsWith(":x: Release failed: permitio/permit-golang v2.1.0"));
        assert.equal(payload.blocks[0]?.type, "header");
        assert.ok(
          (fieldText(payload, "Jobs") ?? "")
            .split("\n")
            .includes(
              `:x: ${job.name} ${
                result === "failure"
                  ? "failed"
                  : result === "cancelled"
                    ? "was cancelled"
                    : "did not run"
              }`,
            ),
        );
        assert.ok(blockTexts(payload).some((text) => text.includes(RUN_LINK)));
        assert.deepEqual(recorded.lines, ["Posted that the release failed to Slack."]);
      });
    }
  }

  it("posts the announcement when only gates failed", async () => {
    const { io, recorded } = recordingIo({ ...ENV, GATES_RESULT: "failure" });

    assert.equal(await main(io), 0);
    assert.deepEqual(recorded.lines, ["Posted the release announcement to Slack."]);
  });

  it("posts that the release failed on a tag that validate refused", async () => {
    const { io, recorded } = recordingIo({
      ...ENV,
      TAG: "latest",
      VALIDATE_RESULT: "failure",
      GATES_RESULT: "skipped",
      COVERAGE_RESULT: "skipped",
      DRAFT_RESULT: "skipped",
      PUBLISH_RESULT: "skipped",
      VERIFY_RESULT: "skipped",
    });

    assert.equal(await main(io), 0);
    assert.ok(posted(recorded)[0]?.text.startsWith(":x: Release failed: permitio/permit-golang"));
  });

  it("exits 2, posting nothing, when every job passed but TAG is not a release tag", async () => {
    const { io, recorded } = recordingIo({ ...ENV, TAG: "latest" });

    assert.equal(await main(io), 2);
    assert.equal(recorded.calls.length, 0);
    assert.match(recorded.lines[0] ?? "", /^::error title=Slack message not built::TAG is not/);
    assert.ok(!(recorded.lines[0] ?? "").includes("latest"), recorded.lines[0]);
  });

  it("fails without the webhook on permitio/permit-golang", async () => {
    const { io, recorded } = recordingIo({ ...ENV, [SECRET_NAME]: "" });

    assert.equal(await main(io), 1);
    assert.equal(recorded.calls.length, 0);
    assert.match(
      recorded.lines[0] ?? "",
      /^::error title=Slack not configured::PERMITIO_RND_SLACK_WEBHOOK_URL is not set/,
    );
  });

  it("skips the post with a notice without the webhook on a fork", async () => {
    const { io, recorded } = recordingIo({
      ...ENV,
      GITHUB_REPOSITORY: "someone/permit-golang",
      [SECRET_NAME]: "",
    });

    assert.equal(await main(io), 0);
    assert.equal(recorded.calls.length, 0);
    assert.match(recorded.lines[0] ?? "", /^::notice title=Slack not configured::/);
  });

  for (const [what, change] of [
    ["the announcement", {}],
    ["the alert that the release failed", { PUBLISH_RESULT: "failure" }],
  ] as const) {
    it(`fails when Slack refuses ${what}`, async () => {
      const { io, recorded } = recordingIo({ ...ENV, ...change }, [
        new Response("invalid_blocks", { status: 400 }),
      ]);

      assert.equal(await main(io), 1);
      assert.match(recorded.lines[0] ?? "", /^::error title=Slack post failed::Slack answered 400/);
    });
  }

  for (const [name, value] of [
    ["PUBLISH_RESULT", ""],
    ["GATES_RESULT", "neutral"],
    ["VERIFY_EXIT", "x"],
    ["ATTEST_OUTCOME", "done"],
    ["TAG", ""],
  ] as const) {
    it(`exits 2, posting nothing, on ${name}=${JSON.stringify(value)}`, async () => {
      const { io, recorded } = recordingIo({ ...ENV, PUBLISH_RESULT: "failure", [name]: value });

      assert.equal(await main(io), 2);
      assert.equal(recorded.calls.length, 0);
      assert.match(recorded.lines[0] ?? "", /^::error title=Slack message not built::/);
    });
  }
});

// Tests for security-slack.ts: `node --test .github/scripts/security-slack.test.ts`. The
// summaries in testdata/security-slack hold findings lines that vulnscan and trivy.sh write.
import assert from "node:assert/strict";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before, describe, it } from "node:test";

import {
  anyScanned,
  assess,
  buildHistoryPayload,
  buildScanMessage,
  buildWhereSecretsPayload,
  checkEntries,
  listFindings,
  main,
  type NewerRelease,
  type NewerReport,
  parseSummary,
  readNewerReleases,
  readSummary,
  type ScanRun,
  SECRET_NAME,
  type SecuritySummary,
  type SummaryReport,
} from "./security-slack.ts";
import { runContext, type SlackPayload, validatePayload } from "./slack.ts";
import { posted, recordingIo, RUNNER_ENV, WEBHOOK } from "./slack-testing.ts";

const TESTDATA = join(import.meta.dirname, "testdata", "security-slack");
const CONTEXT = runContext(RUNNER_ENV);

let dir = "";
let clean: SecuritySummary;
let findings: SecuritySummary;

before(async () => {
  dir = await mkdtemp(join(tmpdir(), "security-slack-"));
  clean = parseSummary(JSON.parse(await readFile(join(TESTDATA, "clean.json"), "utf8")));
  findings = parseSummary(JSON.parse(await readFile(join(TESTDATA, "findings.json"), "utf8")));
});

after(async () => {
  await rm(dir, { recursive: true, force: true });
});

/** A run in which every part ran and found nothing, with `summary` as the trees' summary. */
function cleanRun(summary: SecuritySummary = clean): ScanRun {
  return {
    context: CONTEXT,
    scan: { result: "success", download: "success", report: { state: "read", summary } },
    gitleaks: { exit: 0, findings: 0, new: 0 },
    trufflehog: { exit: 0, verified: 0 },
    locationsPost: "skipped",
    dependabotQueue: { open: 0, oldestDays: null },
    tagWatchdog: { result: "success", exit: 0, tags: [] },
    dependabotAlerts: null,
    newerReleases: { state: "read", newer: [], unchecked: [] },
  };
}

/** A clean run in which newer-releases.sh reported `report`. */
function withNewer(report: NewerReport): ScanRun {
  return { ...cleanRun(), newerReleases: report };
}

const NODE_PIN = "node in .github/scripts/package.json";
const GO_127_NEWER: NewerRelease = {
  pin: "GO_127 in .github/workflows/ci.yml",
  current: "1.27.2",
  version: "1.27.3",
  released: "2026-12-09",
};

function withTrees(summary: SecuritySummary, change: Partial<SecuritySummary>): SecuritySummary {
  return { ...summary, ...change };
}

/** The message's text: every block's text and fields, one per line. */
function allText(payload: SlackPayload): string {
  return payload.blocks
    .flatMap((block) => {
      if (block.type === "header") {
        return [block.text.text];
      }
      if (block.type === "context") {
        return block.elements.map((element) => element.text);
      }
      return "text" in block ? [block.text.text] : block.fields.map((field) => field.text);
    })
    .join("\n");
}

/** Fails unless `text` holds `want`, and shows the text. */
function includes(text: string, want: string): void {
  assert.ok(text.includes(want), `no ${JSON.stringify(want)} in:\n${text}`);
}

function message(run: ScanRun): { level: string; payload: SlackPayload; text: string } {
  const built = buildScanMessage(run);
  assert.ok(built !== null, "no message");
  validatePayload(built.payload);
  return { level: built.level, payload: built.payload, text: allText(built.payload) };
}

/** The summary that SECURITY_SUMMARY names when it is `path`. */
function summaryAt(path: string): Promise<SummaryReport> {
  return readSummary({ SECURITY_SUMMARY: path });
}

describe("readSummary", () => {
  it("reads the summary security-scan.sh writes", async () => {
    const report = await summaryAt(join(TESTDATA, "findings.json"));
    assert.equal(report.state, "read");
    assert.equal(report.state === "read" && report.summary.trees.length, 4);
  });

  it("calls a file that is not there missing", async () => {
    assert.deepEqual(await summaryAt(join(dir, "none.json")), { state: "missing" });
  });

  it("fails on a path that cannot be read as a file", async () => {
    await assert.rejects(summaryAt(dir), /SECURITY_SUMMARY names a file that cannot be read/);
  });

  it("calls a file that is not JSON unreadable", async () => {
    const path = join(dir, "not-json.json");
    await writeFile(path, "{");
    assert.deepEqual(await summaryAt(path), { state: "unreadable", reason: "it is not JSON" });
  });

  it("names the field that does not fit", async () => {
    const path = join(dir, "bad-day.json");
    await writeFile(path, JSON.stringify({ ...clean, today: "16/12/2026" }));
    assert.deepEqual(await summaryAt(path), {
      state: "unreadable",
      reason: "The summary has a today that is not a day as YYYY-MM-DD.",
    });
    await writeFile(path, JSON.stringify({ ...clean, trees: [{ name: "x", exit: -1 }] }));
    assert.deepEqual(await summaryAt(path), {
      state: "unreadable",
      reason: "trees[0] has no exit code exit.",
    });
  });
});

describe("readNewerReleases", () => {
  const reportAt = (path: string) => readNewerReleases({ NEWER_RELEASES: path });
  const written = async (content: string) => {
    const path = join(dir, "newer-releases.json");
    await writeFile(path, content);
    return reportAt(path);
  };

  it("reads the report newer-releases.sh writes", async () => {
    assert.deepEqual(
      await written(JSON.stringify({ newer: [GO_127_NEWER], unchecked: [NODE_PIN] })),
      { state: "read", newer: [GO_127_NEWER], unchecked: [NODE_PIN] },
    );
  });

  it("calls a file that is not there missing", async () => {
    assert.deepEqual(await reportAt(join(dir, "none.json")), { state: "missing" });
  });

  it("calls a report that is not JSON, or does not fit, unreadable", async () => {
    assert.deepEqual(await written("{"), { state: "unreadable", reason: "it is not JSON" });
    assert.deepEqual(await written(JSON.stringify({ unchecked: [] })), {
      state: "unreadable",
      reason: "The report of newer releases has no list newer.",
    });
    assert.deepEqual(
      await written(
        JSON.stringify({ newer: [{ ...GO_127_NEWER, released: "9 Dec" }], unchecked: [] }),
      ),
      {
        state: "unreadable",
        reason: "Newer release 1 has a released that is not a day as YYYY-MM-DD.",
      },
    );
    assert.deepEqual(await written(JSON.stringify({ newer: [], unchecked: [7] })), {
      state: "unreadable",
      reason: "Unchecked pin 1 is not text.",
    });
  });
});

describe("listFindings", () => {
  it("merges an advisory across trees and lists the worst first", () => {
    const trivy = listFindings(findings.trees, "trivy");
    assert.deepEqual(
      trivy.map((finding) => [finding.severity, finding.id, finding.trees, finding.versions]),
      [
        ["HIGH", "CVE-2024-45338", ["master-floor", "tools"], ["v0.23.0", "v0.24.0"]],
        ["MEDIUM", "CVE-2025-22870", ["master-floor"], ["v0.23.0"]],
        ["UNKNOWN", "CVE-2026-78659", ["master-floor"], ["v0.23.0"]],
      ],
    );
  });

  it("makes a govulncheck finding HIGH unless it is in the standard library or accepted", () => {
    const govulncheck = listFindings(findings.trees, "govulncheck");
    assert.deepEqual(
      govulncheck.map((finding) => [finding.severity, finding.id, finding.package]),
      [
        ["HIGH", "GO-2025-3503", "golang.org/x/net"],
        ["UNKNOWN", "GO-2024-3333", "golang.org/x/net"],
        ["UNKNOWN", "GO-2026-6603", "stdlib"],
      ],
    );
  });

  it("links only an https URL with no character that ends a Slack link or pings", () => {
    const tree = {
      name: "tools",
      exit: 1,
      state: "",
      govulncheck: null,
      trivy: {
        exit: 0,
        findings: [
          { id: "A", package: "p", version: "", fix: "", severity: "", url: "http://x.test" },
          { id: "B", package: "p", version: "", fix: "", severity: "", url: "https://x|y" },
          { id: "C", package: "p", version: "", fix: "", severity: "", url: "https://x.test" },
          { id: "D", package: "p", version: "", fix: "", severity: "", url: "https://x/@Here" },
        ],
      },
    };
    assert.deepEqual(
      listFindings([tree], "trivy").map((finding) => finding.url),
      ["", "", "https://x.test", ""],
    );
  });
});

describe("checkEntries", () => {
  it("counts the days left, and calls an entry no tree reports stale", () => {
    const entry = { id: "GO-1", module: "m", reason: "r", last: "2026-12-20" };
    const [checked] = checkEntries(withTrees(clean, { accepted: [entry] }));
    assert.deepEqual(checked, { entry, daysLeft: 4, stale: true });
  });

  it("calls no entry stale when a tree's scan did not complete", () => {
    const entry = { id: "GO-1", module: "m", reason: "r", last: "2026-12-20" };
    const trees = clean.trees.map((tree, index) => (index === 0 ? { ...tree, exit: 2 } : tree));
    const [checked] = checkEntries(withTrees(clean, { trees, accepted: [entry] }));
    assert.equal(checked?.stale, false);
  });

  it("gives an expired entry negative days", () => {
    const entry = {
      id: "GO-2024-3333",
      module: "golang.org/x/net",
      reason: "r",
      last: "2026-12-15",
    };
    const [checked] = checkEntries(withTrees(findings, { accepted: [entry] }));
    assert.deepEqual(checked, { entry, daysLeft: -1, stale: false });
  });
});

describe("buildScanMessage", () => {
  it("posts nothing when every part ran and found nothing", () => {
    assert.equal(buildScanMessage(cleanRun()), null);
    assert.deepEqual(assess(cleanRun()), { alerts: [], notices: [] });
  });

  it("posts nothing for an overdue Dependabot queue alone, and shows it in a message", () => {
    const run = { ...cleanRun(), dependabotQueue: { open: 3, oldestDays: 9 } };
    assert.equal(buildScanMessage(run), null);
    const { text } = message({ ...run, gitleaks: { exit: 0, findings: 1, new: 1 } });
    includes(text, "*Dependabot queue*\n:warning: 3 open pull requests, the oldest 9 days old.");
    const fresh = message({
      ...run,
      dependabotQueue: { open: 1, oldestDays: 0 },
      gitleaks: { exit: 0, findings: 1, new: 1 },
    });
    assert.match(fresh.text, /:inbox_tray: 1 open pull request, the oldest less than a day old\./);
  });

  it("alerts on what vulnscan fails on and HIGH Trivy findings, and lists them", () => {
    const { level, payload, text } = message(cleanRun(findings));
    assert.equal(level, "alert");
    assert.equal(
      payload.text,
      ":rotating_light: Security alert: security scan of permitio/permit-golang (master): " +
        "1 govulncheck finding to fix; 1 HIGH/CRITICAL Trivy finding; 2 govulncheck findings " +
        "in the standard library or accepted.",
    );
    assert.match(text, /\*govulncheck\*\n:rotating_light: \*1 to fix\*: vulnscan fails on it\./);
    assert.match(text, /:large_orange_diamond: 2 findings in the standard library or accepted\./);
    assert.match(text, /\*Trivy\*\n:rotating_light: \*1 HIGH\/CRITICAL\* of 3 findings\./);
    includes(
      text,
      "• HIGH <https://pkg.go.dev/vuln/GO-2025-3503|GO-2025-3503> `golang.org/x/net` v0.23.0 " +
        "— fix: v0.36.0 (master-floor)",
    );
    assert.match(text, /\*HIGH and CRITICAL Trivy findings\*\n• HIGH CVE-2024-45338 /);
    assert.doesNotMatch(text, /CVE-2025-22870/);
    includes(
      text,
      ":white_check_mark: `GO-2024-3333` `golang.org/x/net` until 2027-01-31 (46 days left): " +
        "the SDK",
    );
  });

  it("posts a notice for findings that are neither to fix nor HIGH", () => {
    const trees = findings.trees.map((tree) => ({
      ...tree,
      govulncheck:
        tree.govulncheck === null
          ? null
          : {
              exit: 0,
              findings: tree.govulncheck.findings.filter((f) => f.package === "stdlib"),
            },
      trivy:
        tree.trivy === null
          ? null
          : { exit: 0, findings: tree.trivy.findings.filter((f) => f.severity === "medium") },
    }));
    const { level, payload, text } = message(
      cleanRun(withTrees(findings, { trees, accepted: [] })),
    );
    assert.equal(level, "notice");
    assert.equal(payload.blocks[0]?.type, "section");
    assert.equal(
      payload.text,
      ":information_source: Security notice: security scan of permitio/permit-golang " +
        "(master): 1 govulncheck finding in the standard library or accepted; 1 Trivy " +
        "finding, none HIGH/CRITICAL.",
    );
    assert.match(text, /\*Trivy findings\*\n• MEDIUM <https:\/\/avd\.aquasec\.com/);
  });

  it("flags an accept entry within 30 days, and alerts on an expired or stale one", () => {
    const soon = { ...findings.accepted[0]!, last: "2027-01-15" };
    const notice = assess(cleanRun(withTrees(findings, { accepted: [soon] })));
    assert.ok(notice.notices.includes("1 accept entry that ends within 30 days"));
    const text = message(cleanRun(withTrees(findings, { accepted: [soon] }))).text;
    assert.match(text, /:warning: 1 accept entry ends within 30 days\./);
    includes(text, ":warning: `GO-2024-3333` `golang.org/x/net` until 2027-01-15 (30 days left)");

    const expired = { ...soon, last: "2026-12-15" };
    const stale = {
      id: "GO-2099-0001",
      module: "example.com/gone",
      reason: "r",
      last: "2027-06-30",
    };
    const run = cleanRun(withTrees(findings, { accepted: [expired, stale] }));
    assert.ok(assess(run).alerts.includes("2 accept entries expired or stale"));
    const broken = message(run).text;
    assert.match(broken, /:x: `GO-2024-3333` `golang\.org\/x\/net` expired on 2026-12-15/);
    assert.match(broken, /:x: `GO-2099-0001` `example\.com\/gone` stale: no tree reports it/);
  });

  it("marks each part that did not complete", () => {
    const trees = clean.trees.map((tree) =>
      tree.name === "master-ceiling"
        ? { ...tree, exit: 2, trivy: { exit: 2, findings: [] } }
        : tree.name === "tools"
          ? { ...tree, govulncheck: { exit: 1, findings: [] }, exit: 1 }
          : tree,
    );
    const run: ScanRun = {
      ...cleanRun(withTrees(clean, { trees })),
      scan: {
        result: "failure",
        download: "success",
        report: { state: "read", summary: withTrees(clean, { trees }) },
      },
      gitleaks: { exit: 2, findings: 3, new: 0 },
      trufflehog: { exit: 2, verified: null },
      dependabotQueue: { open: null, oldestDays: null },
      tagWatchdog: { result: "cancelled", exit: null, tags: [] },
      dependabotAlerts: { exit: 2, open: null },
    };
    const { level, text } = message(run);
    assert.equal(level, "alert");
    assert.deepEqual(assess(run).alerts, [
      "1 tree not fully scanned",
      "a govulncheck scan that failed with no finding to fix",
      "a history scan that did not complete",
      "a TruffleHog scan that did not complete",
      "a Dependabot queue that was not counted",
      "a tag watchdog that was cancelled",
      "open Dependabot alerts that could not be read",
    ]);
    includes(text, "*Trivy*\n:white_check_mark: No finding.\n:x: Not complete for master-ceiling.");
    assert.match(text, /:x: Failed on tools with no finding to fix\./);
    includes(
      text,
      "*gitleaks (whole history)*\n:x: Did not complete, so the history was not fully " +
        "scanned. It counted 3 findings.",
    );
    assert.match(text, /\*TruffleHog \(verified secrets\)\*\n:x: Did not complete/);
    assert.match(text, /\*Dependabot queue\*\n:x: Not counted: dependabot-queue\.sh failed\./);
    includes(
      text,
      "*Tag watchdog*\n:x: The tag watchdog was cancelled, so the tags were not checked.",
    );
    assert.match(text, /\*Dependabot alerts\*\n:x: Could not be read\./);
    includes(text, "*Trees not fully scanned*\n• master-ceiling: a scanner did not complete");
  });

  it("says why there is no summary", () => {
    for (const [scan, line] of [
      [
        { result: "cancelled", download: "failure" },
        "the security-scan job was cancelled before it wrote one",
      ],
      [{ result: "success", download: "failure" }, "its download failed"],
      [{ result: "success", download: "success" }, "the job wrote none"],
    ] as const) {
      const run: ScanRun = {
        ...cleanRun(),
        scan: { ...scan, report: { state: "missing" } },
      };
      const { text } = message(run);
      assert.ok(text.includes(`:x: No summary: ${line}.`), text);
      assert.ok(assess(run).alerts.includes("a scan that left no summary of the trees"));
    }
    const unreadable = message({
      ...cleanRun(),
      scan: {
        result: "success",
        download: "success",
        report: { state: "unreadable", reason: "trees[0] has no text name." },
      },
    });
    includes(unreadable.text, ":x: The summary could not be read: trees[0] has no text name.");
    assert.match(unreadable.text, /\*Trivy\*\n:x: Not known: see govulncheck\./);
  });

  it("alerts on a job that failed with nothing in its results to say why", () => {
    const run: ScanRun = {
      ...cleanRun(),
      scan: { result: "failure", download: "success", report: { state: "read", summary: clean } },
    };
    assert.deepEqual(assess(run).alerts, ["a security-scan job that failed"]);
  });

  it("says the scan failed when no scan produced a result", () => {
    const run: ScanRun = {
      ...cleanRun(),
      scan: { result: "failure", download: "failure", report: { state: "missing" } },
      gitleaks: { exit: null, findings: null, new: null },
      trufflehog: { exit: null, verified: null },
    };
    assert.equal(anyScanned(run), false);
    const { payload } = message(run);
    assert.deepEqual(payload.blocks[0], {
      type: "header",
      text: {
        type: "plain_text",
        text:
          ":rotating_light: Security alert: the security scan of permitio/permit-golang " +
          "(master) failed",
        emoji: true,
      },
    });
  });

  it("alerts on a verified secret, and on a post of where it is that did not succeed", () => {
    const posted = message({
      ...cleanRun(),
      trufflehog: { exit: 1, verified: 2 },
      locationsPost: "success",
      scan: { result: "failure", download: "success", report: { state: "read", summary: clean } },
    });
    assert.match(posted.text, /:rotating_light: 2 secrets in the history still work\./);
    includes(
      posted.text,
      "*Where the secrets are*\n:white_check_mark: Posted before this message.",
    );
    for (const post of ["failure", "skipped", null] as const) {
      const run: ScanRun = {
        ...cleanRun(),
        trufflehog: { exit: 1, verified: 1 },
        locationsPost: post,
        scan: { result: "failure", download: "success", report: { state: "read", summary: clean } },
      };
      assert.deepEqual(assess(run).alerts, [
        "1 verified secret",
        "a post of where the secrets are that did not succeed",
      ]);
      const words = post === null ? "did not run" : post === "failure" ? "failed" : "did not run";
      assert.match(message(run).text, new RegExp(`:x: Not posted: that step ${words}\\.`));
    }
    const failedPost = assess({ ...cleanRun(), locationsPost: "failure" });
    assert.deepEqual(failedPost.alerts, ["a post of where the secrets are that did not succeed"]);
  });

  it("posts a notice for new findings in the history, which code scanning lists", () => {
    const run = { ...cleanRun(), gitleaks: { exit: 0, findings: 3, new: 1 } };
    const { level, text } = message(run);
    assert.equal(level, "notice");
    assert.match(text, /:mag: 1 new finding of 3\. Code scanning lists where each one is/);
    const accepted = message({ ...cleanRun(findings), gitleaks: { exit: 0, findings: 2, new: 0 } });
    assert.match(accepted.text, /:white_check_mark: 2 findings, all accepted\./);
  });

  it("names the first 10 tags that the release rules did not publish, and counts the rest", () => {
    const tags = Array.from({ length: 13 }, (_, n) => `v0.0.${n}`);
    const run: ScanRun = { ...cleanRun(), tagWatchdog: { result: "failure", exit: 1, tags } };

    includes(message(run).text, "`v0.0.9` and 3 more. The run's log says why.");
  });

  it("alerts on tags that the release rules did not publish, and names them", () => {
    const run: ScanRun = {
      ...cleanRun(),
      tagWatchdog: { result: "failure", exit: 1, tags: ["v2.1.0", "v9.9.9"] },
    };
    assert.deepEqual(assess(run).alerts, ["2 tags that the release rules did not publish"]);
    assert.match(
      message(run).text,
      /:rotating_light: Tags that the release rules did not publish: `v2\.1\.0`, `v9\.9\.9`\./,
    );
  });

  it("gives the open Dependabot alerts only once the scan read them", () => {
    assert.doesNotMatch(message({ ...cleanRun(findings) }).text, /Dependabot alerts/);
    const run = { ...cleanRun(), dependabotAlerts: { exit: 1, open: 4 } };
    assert.deepEqual(assess(run).notices, ["4 open Dependabot alerts"]);
    includes(
      message(run).text,
      ":large_orange_diamond: 4 open alerts; the repository's Security tab",
    );
  });

  it("posts a notice for newer releases to adopt, and lists them", () => {
    const node = { pin: NODE_PIN, current: "24.23.0", version: "24.24.0", released: "2026-12-09" };
    const { level, text } = message(
      withNewer({ state: "read", newer: [GO_127_NEWER, node], unchecked: [] }),
    );

    assert.equal(level, "notice");
    includes(text, "security scan of permitio/permit-golang (master)*: 2 newer releases to adopt.");
    includes(
      text,
      "*Newer releases*\n:arrow_up: At least 7 days old, to adopt:\n" +
        "• GO\uff3f127 in .github/workflows/ci.yml: 1.27.2 → 1.27.3, released 2026-12-09\n" +
        "• node in .github/scripts/package.json: 24.23.0 → 24.24.0, released 2026-12-09",
    );
  });

  it("posts a notice for pins that were not checked, or a report that is missing", () => {
    const unchecked = message(
      withNewer({
        state: "read",
        newer: [],
        unchecked: [NODE_PIN, "gitleaks in tools/binaries.lock"],
      }),
    );
    assert.equal(unchecked.level, "notice");
    includes(unchecked.text, ": 2 pins not checked for newer releases.");
    includes(
      unchecked.text,
      "*Newer releases*\n:warning: Not checked: node in .github/scripts/package.json, " +
        "gitleaks in tools/binaries.lock. The run's log says why.",
    );

    const missing = message(withNewer({ state: "missing" }));
    assert.equal(missing.level, "notice");
    includes(missing.text, ": newer releases that were not checked.");
    includes(missing.text, ":warning: Not checked: newer-releases.sh wrote no report.");

    const unreadable = message(withNewer({ state: "unreadable", reason: "it is not JSON" }));
    includes(unreadable.text, ":warning: The report could not be read: it is not JSON");
  });

  it("says every pin is on its newest release in a message for another part", () => {
    const { text } = message({ ...cleanRun(), gitleaks: { exit: 0, findings: 1, new: 1 } });
    includes(
      text,
      "*Newer releases*\n:white_check_mark: Go, the release binaries and Node are on their " +
        "newest releases.",
    );
  });

  it("names the newer releases and unchecked pins that fit, and counts the rest", () => {
    const pins = Array.from({ length: 40 }, (_, index) => `${"p".repeat(57)}${index + 10}`);
    const { text } = message(
      withNewer({
        state: "read",
        newer: pins.map((pin) => ({ ...GO_127_NEWER, pin })),
        unchecked: pins,
      }),
    );
    // A release's line is 99 characters, so 12 fit in 1200; a pin is 59, so 8 fit in 500.
    includes(text, `• ${pins[11]}: 1.27.2 → 1.27.3, released 2026-12-09\n…and 28 more.`);
    assert.ok(!text.includes(`• ${pins[12]}`), text);
    includes(text, `${pins[7]} and 32 more. The run's log says why.`);
    assert.ok(!text.includes(`${pins[8]},`), text);
  });

  it("escapes what the summary and the tags hold", () => {
    const planted = "<!channel> @here *bold* <https://evil.example|click>";
    const trees = clean.trees.map((tree, index) =>
      index === 0
        ? {
            ...tree,
            exit: 1,
            trivy: {
              exit: 0,
              findings: [
                {
                  id: planted,
                  package: planted,
                  version: planted,
                  fix: planted,
                  severity: "high",
                  url: "",
                },
              ],
            },
          }
        : tree,
    );
    const run: ScanRun = {
      ...cleanRun(
        withTrees(clean, {
          trees,
          accepted: [{ id: planted, module: planted, reason: planted, last: "2027-01-31" }],
        }),
      ),
      tagWatchdog: { result: "failure", exit: 1, tags: [planted] },
    };
    const { payload, text } = message(run);
    assert.doesNotMatch(text, /<!channel>|@here|<https:\/\/evil/);
    assert.match(text, /&lt;!channel&gt; @​here/);
    assert.deepEqual(validatePayload(payload), payload);
  });

  it("links an advisory whose URL has an &, escaped as mrkdwn wants it", () => {
    const finding = {
      id: "CVE-2026-0001",
      package: "p",
      version: "1.0.0",
      fix: "1.0.1",
      severity: "high",
      url: "https://x.test/advisory?a=1&b=2",
    };
    const trees = clean.trees.map((tree, index) =>
      index === 0 ? { ...tree, exit: 1, trivy: { exit: 0, findings: [finding] } } : tree,
    );
    const { level, text } = message(cleanRun(withTrees(clean, { trees })));
    assert.equal(level, "alert");
    includes(text, "• HIGH <https://x.test/advisory?a=1&amp;b=2|CVE-2026-0001> `p` 1.0.0");
  });

  it("cuts a long list and says how many were left out", () => {
    const many = Array.from({ length: 15 }, (_, index) => ({
      id: `GO-2026-${String(index).padStart(4, "0")}`,
      package: `example.com/m${index}`,
      version: "v1.0.0",
      fix: "v1.0.1",
      severity: "",
      url: "",
    }));
    const trees = clean.trees.map((tree, index) =>
      index === 0 ? { ...tree, exit: 1, govulncheck: { exit: 1, findings: many } } : tree,
    );
    const { text } = message(cleanRun(withTrees(clean, { trees })));
    assert.match(text, /\*govulncheck findings\*\n(?:• HIGH .*\n){10}…and 5 more\./);
  });
});

describe("buildWhereSecretsPayload", () => {
  it("lists each location, and says what to do with each kind", () => {
    const payload = buildWhereSecretsPayload(CONTEXT, [
      "verified secret PermitIO: key1.go:1, commit abababababab",
      "new history finding permit-api-key: <!here> d/key3.go:1, commit 0123456789ab",
    ]);
    validatePayload(payload);
    assert.equal(
      payload.text,
      ":rotating_light: Security alert: the security scan found 1 verified secret and 1 new " +
        "finding in the history in permitio/permit-golang (master).",
    );
    const text = allText(payload);
    assert.match(text, /Revoke each verified secret where it was issued/);
    assert.match(text, /accept its digest in GITLEAKS_HISTORY_ACCEPT_SHA256/);
    assert.match(text, /• `verified secret PermitIO: key1\.go:1, commit abababababab`/);
    assert.match(text, /`new history finding permit-api-key: &lt;!here&gt; d\/key3\.go:1/);
  });
});

describe("buildHistoryPayload", () => {
  it("alerts on a history job that did not pass, and says what that leaves out", () => {
    const payload = buildHistoryPayload(CONTEXT, "failure");
    assert.ok(payload !== null);
    validatePayload(payload);
    assert.equal(
      payload.text,
      ":rotating_light: Security alert: the scan of the history of permitio/permit-golang " +
        "(master) failed.",
    );
    const text = allText(payload);
    includes(text, ":x: *The gitleaks-history job failed*, so its report of the whole history");
    includes(text, "(CONTRIBUTING.md, Secret scan and dependency review)");
    assert.match(
      allText(buildHistoryPayload(CONTEXT, "cancelled")!),
      /history of permitio\/permit-golang \(master\) was cancelled\n/,
    );
  });

  it("posts nothing when the history job passed", () => {
    assert.equal(buildHistoryPayload(CONTEXT, "success"), null);
  });
});

describe("main", () => {
  const scanEnv = {
    ...RUNNER_ENV,
    GITHUB_EVENT_NAME: "schedule",
    [SECRET_NAME]: WEBHOOK,
    SLACK_NOTICE: "scan",
    SUMMARY_DOWNLOAD: "success",
    SCAN_RESULT: "success",
    HISTORY_EXIT: "0",
    HISTORY_FINDINGS: "0",
    HISTORY_NEW: "0",
    VERIFIED_EXIT: "0",
    VERIFIED: "0",
    LOCATIONS_POST: "skipped",
    DEPENDABOT_OPEN: "0",
    DEPENDABOT_OLDEST_DAYS: "",
    TAG_WATCHDOG_RESULT: "success",
    TAG_WATCHDOG_EXIT: "0",
    TAG_WATCHDOG_TAGS: "",
    NEWER_RELEASES: join(TESTDATA, "newer-releases.json"),
  };

  it("posts the alert to the security channel", async () => {
    const { io, recorded } = recordingIo({
      ...scanEnv,
      SECURITY_SUMMARY: join(TESTDATA, "findings.json"),
    });
    assert.equal(await main(io), 0);
    assert.equal(recorded.calls[0]?.url, WEBHOOK);
    assert.match(posted(recorded)[0]?.text ?? "", /^:rotating_light: Security alert/);
    assert.deepEqual(recorded.lines, ["Posted the security alert to Slack."]);
  });

  it("posts nothing for a clean scan", async () => {
    const { io, recorded } = recordingIo({
      ...scanEnv,
      SECURITY_SUMMARY: join(TESTDATA, "clean.json"),
    });
    assert.equal(await main(io), 0);
    assert.equal(recorded.calls.length, 0);
    assert.deepEqual(recorded.lines, [
      "The security scan found nothing, so there is nothing to post.",
    ]);
  });

  it("reads TruffleHog's part of a scheduled run, and the alerts when it read them", async () => {
    const { io, recorded } = recordingIo({
      ...scanEnv,
      SECURITY_SUMMARY: join(TESTDATA, "clean.json"),
      ALERTS_EXIT: "1",
      ALERTS: "2",
    });
    assert.equal(await main(io), 0);
    const text = allText(posted(recorded)[0]!);
    assert.match(text, /\*TruffleHog \(verified secrets\)\*\n:white_check_mark:/);
    assert.match(text, /\*Dependabot alerts\*\n:large_orange_diamond: 2 open alerts/);
  });

  it("alerts when TruffleHog verified a secret or left no result on a schedule", async () => {
    for (const [env, alert] of [
      [{ VERIFIED_EXIT: "1", VERIFIED: "1", LOCATIONS_POST: "success" }, "1 verified secret"],
      [{ VERIFIED_EXIT: "2", VERIFIED: "" }, "a TruffleHog scan that did not complete"],
      [{ VERIFIED_EXIT: "", VERIFIED: "" }, "a TruffleHog scan that did not complete"],
    ] as const) {
      const { io, recorded } = recordingIo({
        ...scanEnv,
        ...env,
        SECURITY_SUMMARY: join(TESTDATA, "clean.json"),
        SCAN_RESULT: "failure",
      });
      assert.equal(await main(io), 0);
      const text = posted(recorded)[0]?.text ?? "";
      assert.match(text, /^:rotating_light: Security alert/);
      includes(text, `: ${alert}.`);
    }
  });

  it("fails on a count that is not a number", async () => {
    const { io, recorded } = recordingIo({
      ...scanEnv,
      SECURITY_SUMMARY: join(TESTDATA, "clean.json"),
      HISTORY_NEW: "two",
    });
    assert.equal(await main(io), 2);
    assert.match(recorded.lines[0] ?? "", /HISTORY_NEW is not a number\./);
  });

  it("posts where the secrets are, and nothing when the scan wrote no location", async () => {
    const locations = join(dir, "locations");
    await writeFile(locations, "verified secret PermitIO: key1.go:1, commit abababababab\n");
    const env = { ...RUNNER_ENV, [SECRET_NAME]: WEBHOOK, SLACK_NOTICE: "where-secrets" };
    const found = recordingIo({ ...env, LOCATIONS_FILE: locations });
    assert.equal(await main(found.io), 0);
    assert.deepEqual(found.recorded.lines, ["Posted where the secrets are to Slack."]);
    await writeFile(locations, "\n");
    for (const path of [locations, join(dir, "none")]) {
      const empty = recordingIo({ ...env, LOCATIONS_FILE: path });
      assert.equal(await main(empty.io), 0);
      assert.equal(empty.recorded.calls.length, 0);
      assert.deepEqual(empty.recorded.lines, [
        "The scan wrote no location of a secret, so nothing is posted.",
      ]);
    }
  });

  it("fails without NEWER_RELEASES for the scan", async () => {
    const { io, recorded } = recordingIo({
      ...scanEnv,
      SECURITY_SUMMARY: join(TESTDATA, "clean.json"),
      NEWER_RELEASES: "",
    });
    assert.equal(await main(io), 2);
    assert.match(recorded.lines[0] ?? "", /NEWER_RELEASES is not set/);
    assert.equal(recorded.calls.length, 0);
  });

  it("posts that the scan of the history did not pass, and fails on a bad result", async () => {
    const env = { ...RUNNER_ENV, [SECRET_NAME]: WEBHOOK, SLACK_NOTICE: "gitleaks-history" };
    const failed = recordingIo({ ...env, HISTORY_RESULT: "failure" });
    assert.equal(await main(failed.io), 0);
    assert.deepEqual(failed.recorded.lines, ["Posted the history scan alert to Slack."]);
    assert.equal(failed.recorded.calls[0]?.url, WEBHOOK);

    const passed = recordingIo({ ...env, HISTORY_RESULT: "success" });
    assert.equal(await main(passed.io), 0);
    assert.equal(passed.recorded.calls.length, 0);
    assert.deepEqual(passed.recorded.lines, [
      "The scan of the history passed, so nothing is posted.",
    ]);

    const unset = recordingIo(env);
    assert.equal(await main(unset.io), 2);
    assert.match(unset.recorded.lines[0] ?? "", /HISTORY_RESULT is not set/);
  });

  it("fails on another SLACK_NOTICE", async () => {
    const { io, recorded } = recordingIo({ ...scanEnv, SLACK_NOTICE: "weekly" });
    assert.equal(await main(io), 2);
    assert.match(
      recorded.lines[0] ?? "",
      /SLACK_NOTICE is not one of scan, where-secrets, gitleaks-history\./,
    );
  });
});

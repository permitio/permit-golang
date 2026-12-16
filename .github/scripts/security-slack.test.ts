// Tests for security-slack.ts: `node --test .github/scripts/security-slack.test.ts`. The
// summaries in testdata/security-slack hold findings lines that vulnscan and trivy.sh write.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { describe, it } from "node:test";

import { main, type ScanFinding, SECRET_NAME, type SecuritySummary } from "./security-slack.ts";
import {
  assertNothingPosted,
  assertRefused,
  RUNNER_ENV,
  runMain,
  said,
  type StepRun,
  WEBHOOK,
} from "./slack-testing.ts";

const TESTDATA = join(import.meta.dirname, "testdata", "security-slack");
const clean = JSON.parse(await readFile(join(TESTDATA, "clean.json"), "utf8")) as SecuritySummary;
const findings = JSON.parse(
  await readFile(join(TESTDATA, "findings.json"), "utf8"),
) as SecuritySummary;

const NO_FILE = "/no/such/file";
const LOG = "The run's log says why.";
const ALERT = ":rotating_light: Security alert: security scan of permitio/permit-golang (master): ";
const NOTICE =
  ":information_source: Security notice: security scan of permitio/permit-golang (master): ";

type Env = Readonly<Record<string, string>>;
/** What the scan's two reports hold: text as it is, JSON otherwise; null for no file. */
interface Reports {
  readonly summary?: unknown;
  readonly newer?: unknown;
}

/** The message of a scan in which every part ran and found nothing, but for `env` and reports. */
function scan(
  env: Env = {},
  { summary = clean, newer = { newer: [], unchecked: [] } }: Reports = {},
): Promise<StepRun> {
  const files: Record<string, string> = {};
  for (const [name, report] of Object.entries({
    SECURITY_SUMMARY: summary,
    NEWER_RELEASES: newer,
  })) {
    if (report !== null) {
      files[name] = typeof report === "string" ? report : JSON.stringify(report);
    }
  }
  const base = {
    ...RUNNER_ENV,
    [SECRET_NAME]: WEBHOOK,
    SLACK_NOTICE: "scan",
    SECURITY_SUMMARY: NO_FILE,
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
    NEWER_RELEASES: NO_FILE,
  };
  return runMain(main, { ...base, ...env }, { files });
}

/** The clean summary with `change` made to its first tree, master-floor. */
function withTree(change: object, accepted: readonly object[] = []): object {
  const [first, ...rest] = clean.trees;
  return { ...clean, trees: [{ ...first, ...change }, ...rest], accepted };
}

const finding = (change: Partial<ScanFinding>): ScanFinding => ({
  id: "GO-1",
  package: "p",
  version: "",
  fix: "",
  severity: "",
  url: "",
  ...change,
});

/** The words of the message's part `title`: a field, or a list below the fields. */
function part(run: StepRun, title: string): string | undefined {
  return said(run)
    .find((text) => text.startsWith(`*${title}*`))
    ?.slice(title.length + 3);
}

describe("the security scan's message", () => {
  it("alerts on what vulnscan fails on and on HIGH Trivy findings, the worst first", async () => {
    const run = await scan({}, { summary: findings });
    const found =
      "1 govulncheck finding to fix; 1 HIGH/CRITICAL Trivy finding; 2 govulncheck findings in " +
      "the standard library or accepted.";

    assert.deepEqual(said(run), [
      `${ALERT}${found}`,
      ":rotating_light: Security alert: permitio/permit-golang (master)",
      `*Security scan*: ${found}`,
      "*govulncheck*\n:rotating_light: *1 to fix*: vulnscan fails on it.\n" +
        ":large_orange_diamond: 2 findings in the standard library or accepted.",
      "*Trivy*\n:rotating_light: *1 HIGH/CRITICAL* of 3 findings.",
      "*gitleaks (whole history)*\n:white_check_mark: No finding in the history.",
      "*TruffleHog (verified secrets)*\n:white_check_mark: No verified secret in the history.",
      "*Dependabot queue*\n:white_check_mark: No open pull request.",
      "*Tag watchdog*\n:white_check_mark: Every tag was published by the release rules.",
      "*Newer releases*\n:white_check_mark: Go, the release binaries and Node are on their " +
        "newest releases.",
      "*govulncheck findings*\n" +
        "• HIGH <https://pkg.go.dev/vuln/GO-2025-3503|GO-2025-3503> `golang.org/x/net` v0.23.0 " +
        "— fix: v0.36.0 (master-floor)\n" +
        "• UNKNOWN <https://pkg.go.dev/vuln/GO-2024-3333|GO-2024-3333> `golang.org/x/net` " +
        "v0.23.0, v0.24.0 — fix: accepted until 2027-01-31: the SDK does not run an HTTP/2 " +
        "server (master-ceiling)\n" +
        "• UNKNOWN <https://pkg.go.dev/vuln/GO-2026-6603|GO-2026-6603> `stdlib` go1.26.5 " +
        "— fix: go1.26.9 (master-floor)",
      "*HIGH and CRITICAL Trivy findings*\n" +
        "• HIGH CVE-2024-45338 `golang.org/x/net` v0.23.0, v0.24.0 — fix: 0.33.0 " +
        "(master-floor, tools)",
      "*Accept entries* (`.github/vulnscan-accept.txt`)\n" +
        ":white_check_mark: `GO-2024-3333` `golang.org/x/net` until 2027-01-31 (46 days left): " +
        "the SDK does not run an HTTP/2 server",
    ]);
    assert.deepEqual(run.lines, ["Posted the security alert to Slack."]);
  });

  it("posts a notice for findings that are neither to fix nor HIGH", async () => {
    const trees = findings.trees.map((tree) => ({
      ...tree,
      govulncheck: {
        exit: 0,
        findings: tree.govulncheck?.findings.filter((each) => each.id !== "GO-2025-3503"),
      },
      trivy: { exit: 0, findings: tree.trivy?.findings.filter((each) => each.severity !== "high") },
    }));
    const run = await scan({}, { summary: { ...findings, trees } });
    const found =
      "2 govulncheck findings in the standard library or accepted; 2 Trivy findings, none " +
      "HIGH/CRITICAL.";

    assert.deepEqual(said(run).slice(0, 2), [
      `${NOTICE}${found}`,
      ":information_source: *Security notice: security scan of permitio/permit-golang " +
        `(master)*: ${found}`,
    ]);
    assert.equal(part(run, "Trivy"), ":large_orange_diamond: 2 findings, none HIGH/CRITICAL.");
    assert.equal(
      part(run, "Trivy findings"),
      "• MEDIUM <https://avd.aquasec.com/nvd/cve-2025-22870|CVE-2025-22870> `golang.org/x/net` " +
        "v0.23.0 — fix: 0.36.0 (master-floor)\n" +
        "• UNKNOWN <https://avd.aquasec.com/nvd/cve-2026-78659|CVE-2026-78659> " +
        "`golang.org/x/net` v0.23.0 — fix: 0.60.0 (master-floor)",
    );
    assert.deepEqual(run.lines, ["Posted the security notice to Slack."]);
  });

  it("posts nothing when every part found nothing, even with an overdue queue", async () => {
    const nothing = "The security scan found nothing, so there is nothing to post.";
    assertNothingPosted(await scan(), nothing);
    assertNothingPosted(await scan({ DEPENDABOT_OPEN: "3", DEPENDABOT_OLDEST_DAYS: "9" }), nothing);
  });

  // Each part of the scan: what the message's text says was found, then what its field says.
  const failed = { SCAN_RESULT: "failure" };
  const foundNew = { HISTORY_FINDINGS: "3", HISTORY_NEW: "1" };
  const newFinding = `${NOTICE}1 new finding in the history to review`;
  const verified = { ...failed, VERIFIED_EXIT: "1", VERIFIED: "1" };
  const notPosted = "a post of where the secrets are that did not succeed";
  const onAClone =
    "Run the scan on a clone to see where they are (CONTRIBUTING.md, Security scan).";
  const watchdogFailed = { TAG_WATCHDOG_RESULT: "failure", TAG_WATCHDOG_EXIT: "1" };
  for (const [what, env, text, title, words] of [
    [
      "new findings in the history",
      foundNew,
      newFinding,
      "gitleaks (whole history)",
      ":mag: 1 new finding of 3. Code scanning lists where each one is, from the " +
        "gitleaks-history workflow.",
    ],
    [
      "a history scan that did not complete",
      { ...failed, HISTORY_EXIT: "2", HISTORY_FINDINGS: "3" },
      `${ALERT}a history scan that did not complete`,
      "gitleaks (whole history)",
      ":x: Did not complete, so the history was not fully scanned. It counted 3 findings. " + LOG,
    ],
    [
      "a history scan that left no count",
      { ...failed, HISTORY_EXIT: "", HISTORY_FINDINGS: "", HISTORY_NEW: "" },
      `${ALERT}a history scan that did not complete`,
      "gitleaks (whole history)",
      `:x: Did not complete, so the history was not fully scanned. ${LOG}`,
    ],
    [
      "verified secrets",
      { ...verified, VERIFIED: "2", LOCATIONS_POST: "success" },
      `${ALERT}2 verified secrets`,
      "TruffleHog (verified secrets)",
      ":rotating_light: 2 secrets in the history still work. Revoke each one where it was issued.",
    ],
    [
      "a verified secret, with where it is posted",
      { ...verified, LOCATIONS_POST: "success" },
      `${ALERT}1 verified secret`,
      "Where the secrets are",
      ":white_check_mark: Posted before this message.",
    ],
    [
      "a verified secret, with the post of where it is skipped",
      verified,
      `${ALERT}1 verified secret; ${notPosted}`,
      "Where the secrets are",
      `:x: Not posted: that step did not run. ${onAClone}`,
    ],
    [
      "a verified secret, with no word of the post of where it is",
      { ...verified, LOCATIONS_POST: "" },
      `${ALERT}1 verified secret; ${notPosted}`,
      "Where the secrets are",
      `:x: Not posted: that step did not run. ${onAClone}`,
    ],
    [
      "a post of where the secrets are that failed",
      { LOCATIONS_POST: "failure" },
      `${ALERT}${notPosted}`,
      "Where the secrets are",
      `:x: Not posted: that step failed. ${onAClone}`,
    ],
    [
      "a post of where the secrets are that was cancelled",
      { LOCATIONS_POST: "cancelled" },
      `${ALERT}${notPosted}`,
      "Where the secrets are",
      `:x: Not posted: that step was cancelled. ${onAClone}`,
    ],
    [
      "a TruffleHog scan that did not complete",
      { ...failed, VERIFIED_EXIT: "2", VERIFIED: "" },
      `${ALERT}a TruffleHog scan that did not complete`,
      "TruffleHog (verified secrets)",
      `:x: Did not complete, so the history was not fully scanned. ${LOG}`,
    ],
    [
      "a TruffleHog scan that left no result",
      { ...failed, VERIFIED_EXIT: "", VERIFIED: "" },
      `${ALERT}a TruffleHog scan that did not complete`,
      "TruffleHog (verified secrets)",
      `:x: Did not complete, so the history was not fully scanned. ${LOG}`,
    ],
    [
      "TruffleHog's scan that found nothing",
      foundNew,
      newFinding,
      "TruffleHog (verified secrets)",
      ":white_check_mark: No verified secret in the history.",
    ],
    [
      "an overdue Dependabot queue",
      { ...foundNew, DEPENDABOT_OPEN: "3", DEPENDABOT_OLDEST_DAYS: "8" },
      newFinding,
      "Dependabot queue",
      ":warning: 3 open pull requests, the oldest 8 days old.",
    ],
    [
      "a Dependabot queue of today",
      { ...foundNew, DEPENDABOT_OPEN: "1", DEPENDABOT_OLDEST_DAYS: "0" },
      newFinding,
      "Dependabot queue",
      ":inbox_tray: 1 open pull request, the oldest less than a day old.",
    ],
    [
      "a Dependabot queue that was not counted",
      { DEPENDABOT_OPEN: "" },
      `${ALERT}a Dependabot queue that was not counted`,
      "Dependabot queue",
      `:x: Not counted: dependabot-queue.sh failed. ${LOG}`,
    ],
    [
      "tags that the release rules did not publish",
      { ...watchdogFailed, TAG_WATCHDOG_TAGS: "v2.1.0 v9.9.9" },
      `${ALERT}2 tags that the release rules did not publish`,
      "Tag watchdog",
      ":rotating_light: Tags that the release rules did not publish: `v2.1.0`, `v9.9.9`. " + LOG,
    ],
    [
      "a tag watchdog that found a tag but named none",
      watchdogFailed,
      `${ALERT}a tag watchdog finding`,
      "Tag watchdog",
      `:rotating_light: Tags that the release rules did not publish. ${LOG}`,
    ],
    [
      "a tag watchdog that was cancelled",
      { TAG_WATCHDOG_RESULT: "cancelled", TAG_WATCHDOG_EXIT: "" },
      `${ALERT}a tag watchdog that was cancelled`,
      "Tag watchdog",
      `:x: The tag watchdog was cancelled, so the tags were not checked. ${LOG}`,
    ],
    [
      "open Dependabot alerts",
      { ALERTS_EXIT: "1", ALERTS: "4" },
      `${NOTICE}4 open Dependabot alerts`,
      "Dependabot alerts",
      ":large_orange_diamond: 4 open alerts; the repository's Security tab lists them.",
    ],
    [
      "no open Dependabot alert",
      { ...foundNew, ALERTS_EXIT: "0", ALERTS: "0" },
      newFinding,
      "Dependabot alerts",
      ":white_check_mark: No open alert.",
    ],
    [
      "Dependabot alerts that could not be read",
      { ...failed, ALERTS_EXIT: "2", ALERTS: "" },
      `${ALERT}open Dependabot alerts that could not be read`,
      "Dependabot alerts",
      `:x: Could not be read. ${LOG}`,
    ],
    [
      "a job that failed with nothing in its results to say why",
      { ...failed, HISTORY_FINDINGS: "2" },
      `${ALERT}a security-scan job that failed`,
      "gitleaks (whole history)",
      ":white_check_mark: 2 findings, all accepted.",
    ],
  ] as const) {
    it(`says what it knows of ${what}`, async () => {
      const run = await scan(env);

      assert.equal(said(run)[0], `${text}.`);
      assert.equal(part(run, title), words);
    });
  }

  it("marks the trees that a scanner did not complete, or failed on with no finding", async () => {
    const trees = clean.trees.map((tree) => {
      if (tree.name === "master-ceiling") {
        return { ...tree, exit: 2, trivy: { exit: 2, findings: [] } };
      }
      return tree.name === "tools"
        ? { ...tree, exit: 1, govulncheck: { exit: 1, findings: [] } }
        : tree;
    });
    const run = await scan(failed, { summary: { ...clean, trees } });

    assert.equal(
      said(run)[0],
      `${ALERT}1 tree not fully scanned; a govulncheck scan that failed with no finding to fix.`,
    );
    assert.equal(
      part(run, "govulncheck"),
      `:white_check_mark: No finding.\n:x: Failed on tools with no finding to fix. ${LOG}`,
    );
    assert.equal(
      part(run, "Trivy"),
      ":white_check_mark: No finding.\n:x: Not complete for master-ceiling.",
    );
    assert.equal(
      part(run, "Trees not fully scanned"),
      "• master-ceiling: a scanner did not complete",
    );
  });

  describe("without a summary of the trees", () => {
    for (const [what, env, why] of [
      [
        "the job was cancelled",
        { SCAN_RESULT: "cancelled", SUMMARY_DOWNLOAD: "failure" },
        "the security-scan job was cancelled before it wrote one",
      ],
      ["its download failed", { SUMMARY_DOWNLOAD: "failure" }, "its download failed"],
      ["the job wrote none", {}, "the job wrote none"],
    ] as const) {
      it(`alerts, and says that ${what}`, async () => {
        const run = await scan(env, { summary: null });

        assert.equal(said(run)[0], `${ALERT}a scan that left no summary of the trees.`);
        assert.equal(
          part(run, "govulncheck"),
          `:x: No summary: ${why}. ${LOG} A quiet run is not evidence of clean trees.`,
        );
        assert.equal(part(run, "Trivy"), ":x: Not known: see govulncheck.");
      });
    }

    for (const [summary, why] of [
      ["{", "it is not JSON"],
      [[], "The summary is not a JSON object."],
      [
        { ...clean, today: "16/12/2026" },
        "The summary has a today that is not a day as YYYY-MM-DD.",
      ],
      [{ ...clean, trees: [{ exit: 0 }] }, "trees[0] has no text name."],
      [{ ...clean, trees: [{ name: "x", exit: -1 }] }, "trees[0] has no exit code exit."],
    ] as const) {
      it(`alerts that it could not be read: ${why}`, async () => {
        const run = await scan({}, { summary });

        assert.equal(said(run)[0], `${ALERT}a summary of the trees that could not be read.`);
        assert.equal(part(run, "govulncheck"), `:x: The summary could not be read: ${why}`);
      });
    }

    it("says the scan failed when no other scan produced a result either", async () => {
      const run = await scan(
        { ...failed, SUMMARY_DOWNLOAD: "failure", HISTORY_EXIT: "", VERIFIED_EXIT: "" },
        { summary: null },
      );
      const unknown =
        "a scan that left no summary of the trees; a history scan that did not complete; a " +
        "TruffleHog scan that did not complete.";

      assert.deepEqual(said(run).slice(0, 3), [
        ":rotating_light: Security alert: the security scan of permitio/permit-golang (master) " +
          `failed: ${unknown}`,
        ":rotating_light: Security alert: the security scan of permitio/permit-golang (master) " +
          "failed",
        "*<https://github.com/permitio/permit-golang/actions/runs/42|The run> failed: no scan " +
          "produced a result*, so nothing is known about the dependencies or the history: " +
          unknown,
      ]);
    });
  });

  describe("accept entries", () => {
    const entry = { id: "GO-1", module: "p", reason: "r", last: "2027-06-30" };
    const reported = { govulncheck: { exit: 0, findings: [finding({ fix: "accepted until x" })] } };
    const listed = "1 govulncheck finding in the standard library or accepted";
    const broken = "1 accept entry expired or stale";
    for (const [what, last, tree, text, line] of [
      [
        "flags one that ends within 30 days",
        "2027-01-15",
        reported,
        `${NOTICE}${listed}; 1 accept entry that ends within 30 days`,
        ":warning: `GO-1` `p` until 2027-01-15 (30 days left): r",
      ],
      [
        "alerts on one past its last day",
        "2026-12-15",
        reported,
        `${ALERT}${broken}; ${listed}`,
        ":x: `GO-1` `p` expired on 2026-12-15: r",
      ],
      [
        "alerts on one that no tree reports",
        "2027-06-30",
        {},
        `${ALERT}${broken}`,
        ":x: `GO-1` `p` stale: no tree reports it; until 2027-06-30: r",
      ],
      [
        "calls none stale when a tree's scan did not complete",
        "2027-06-30",
        { exit: 2 },
        `${ALERT}1 tree not fully scanned`,
        ":white_check_mark: `GO-1` `p` until 2027-06-30 (196 days left): r",
      ],
    ] as const) {
      it(what, async () => {
        const run = await scan({}, { summary: withTree(tree, [{ ...entry, last }]) });

        assert.equal(said(run)[0], `${text}.`);
        assert.equal(part(run, "Accept entries")?.split("\n")[1], line);
      });
    }

    it("counts those that vulnscan fails on, and those that end soon, by govulncheck", async () => {
      const accepted = [
        { ...entry, last: "2027-01-15" },
        { ...entry, id: "GO-2" },
      ];
      assert.deepEqual(
        part(await scan({}, { summary: withTree(reported, accepted) }), "govulncheck")?.split("\n"),
        [
          ":large_orange_diamond: 1 finding in the standard library or accepted.",
          ":x: 1 accept entry expired or stale, which vulnscan fails on.",
          ":warning: 1 accept entry ends within 30 days.",
        ],
      );
    });
  });

  it("links only an https URL with no character that ends a Slack link or pings", async () => {
    const urls = ["http://x.test", "https://x|y", "https://x/@Here", "https://x.test/?a=1&b=2"];
    const trivy = {
      exit: 0,
      findings: urls.map((url, index) => finding({ id: `C-${index}`, url })),
    };

    assert.equal(
      part(await scan({}, { summary: withTree({ trivy }) }), "Trivy findings"),
      "• UNKNOWN C-0 `p` — no fix (master-floor)\n" +
        "• UNKNOWN C-1 `p` — no fix (master-floor)\n" +
        "• UNKNOWN C-2 `p` — no fix (master-floor)\n" +
        "• UNKNOWN <https://x.test/?a=1&amp;b=2|C-3> `p` — no fix (master-floor)",
    );
  });

  it("names the first 10 findings and tags, and counts the rest", async () => {
    const many = Array.from({ length: 15 }, (_, index) => finding({ id: `GO-${index + 10}` }));
    const run = await scan(
      { ...watchdogFailed, TAG_WATCHDOG_TAGS: many.map((each) => each.id).join(" ") },
      { summary: withTree({ exit: 1, govulncheck: { exit: 1, findings: many } }) },
    );

    assert.match(part(run, "govulncheck findings") ?? "", /^(?:• HIGH .*\n){10}…and 5 more\.$/);
    assert.match(part(run, "Tag watchdog") ?? "", /: (?:`GO-\d+`, ){9}`GO-19` and 5 more\. /);
  });

  describe("newer releases", () => {
    const go = {
      pin: "GO_127 in .github/workflows/ci.yml",
      current: "1.27.2",
      version: "1.27.3",
      released: "2026-12-09",
    };
    for (const [what, newer, text, words] of [
      [
        "lists those to adopt",
        { newer: [go], unchecked: [] },
        "1 newer release to adopt",
        ":arrow_up: At least 7 days old, to adopt:\n" +
          "• GO＿127 in .github/workflows/ci.yml: 1.27.2 → 1.27.3, released 2026-12-09",
      ],
      [
        "names the pins that were not checked",
        { newer: [], unchecked: ["node", "gitleaks"] },
        "2 pins not checked for newer releases",
        `:warning: Not checked: node, gitleaks. ${LOG}`,
      ],
      [
        "says when there is no report",
        null,
        "newer releases that were not checked",
        `:warning: Not checked: newer-releases.sh wrote no report. ${LOG}`,
      ],
      ...(
        [
          ["{", "it is not JSON"],
          [{ unchecked: [] }, "The report of newer releases has no list newer."],
          [
            { newer: [{ ...go, released: "9 Dec" }], unchecked: [] },
            "Newer release 1 has a released that is not a day as YYYY-MM-DD.",
          ],
          [{ newer: [], unchecked: [7] }, "Unchecked pin 1 is not text."],
        ] as const
      ).map(
        ([report, why]) =>
          [
            `says when the report could not be read: ${why}`,
            report,
            "newer releases that were not checked",
            `:warning: The report could not be read: ${why}`,
          ] as const,
      ),
    ] as const) {
      it(`posts a notice that ${what}`, async () => {
        const run = await scan({}, { newer });

        assert.equal(said(run)[0], `${NOTICE}${text}.`);
        assert.equal(part(run, "Newer releases"), words);
      });
    }

    it("names the releases and pins that fit, and counts the rest", async () => {
      const pins = Array.from({ length: 40 }, (_, index) => `${"p".repeat(57)}${index + 10}`);
      const report = { newer: pins.map((pin) => ({ ...go, pin })), unchecked: pins };
      const lines = part(await scan({}, { newer: report }), "Newer releases")?.split("\n") ?? [];

      // A release's line is 99 characters, so 12 fit in 1200; a pin is 59, so 8 fit in 500.
      assert.equal(lines.length, 15);
      assert.equal(lines[12], `• ${pins[11]}: 1.27.2 → 1.27.3, released 2026-12-09`);
      assert.equal(lines[13], `…and 28 more. ${LOG}`);
      assert.ok(lines[14]?.endsWith(`, ${pins[7]} and 32 more. ${LOG}`), lines[14]);
    });
  });

  for (const [name, value] of [
    ["SLACK_NOTICE", "weekly"],
    ["SCAN_RESULT", "failed"],
    ["SUMMARY_DOWNLOAD", "failed"],
    ["HISTORY_NEW", "two"],
    ["LOCATIONS_POST", "posted"],
    ["TAG_WATCHDOG_RESULT", ""],
  ] as const) {
    it(`refuses ${name}=${JSON.stringify(value)}`, async () => {
      assertRefused(await scan({ [name]: value }), name);
    });
  }
});

describe("the message of where the secrets are", () => {
  const step = (locations: string | null) =>
    runMain(
      main,
      {
        ...RUNNER_ENV,
        [SECRET_NAME]: WEBHOOK,
        SLACK_NOTICE: "where-secrets",
        LOCATIONS_FILE: NO_FILE,
      },
      { files: locations === null ? {} : { LOCATIONS_FILE: locations } },
    );
  const key = "verified secret PermitIO: key1.go:1, commit abababababab";
  const revoke =
    "Revoke each verified secret where it was issued: removing it from the code does not, as it " +
    "stays in the history.";

  it("lists each location, and says what to do with each kind", async () => {
    const example = "new history finding permit-api-key: d/key3.go:1, commit 0123456789ab";
    const run = await step(`${key}\n${example}\n`);
    const found = "1 verified secret and 1 new finding in the history";

    assert.deepEqual(said(run), [
      `:rotating_light: Security alert: the security scan found ${found} in ` +
        "permitio/permit-golang (master).",
      ":rotating_light: Security alert: where the secrets are in permitio/permit-golang (master)",
      `*The security scan found ${found}.* ${revoke} Check each new finding: revoke it if it is ` +
        "a real secret, then accept its digest in GITLEAKS_HISTORY_ACCEPT_SHA256 " +
        "(CONTRIBUTING.md, Security scan).",
      `• \`${key}\`\n• \`${example}\``,
    ]);
    assert.deepEqual(run.lines, ["Posted where the secrets are to Slack."]);
  });

  it("says nothing of a kind that the scan did not find", async () => {
    assert.equal(
      said(await step(`${key}\n`))[2],
      `*The security scan found 1 verified secret.* ${revoke}`,
    );
  });

  it("is not posted when the scan wrote no location", async () => {
    for (const locations of ["\n", null]) {
      assertNothingPosted(
        await step(locations),
        "The scan wrote no location of a secret, so nothing is posted.",
      );
    }
  });
});

describe("the message of the scan of the history for code scanning", () => {
  const step = (result: string) =>
    runMain(main, {
      ...RUNNER_ENV,
      [SECRET_NAME]: WEBHOOK,
      SLACK_NOTICE: "gitleaks-history",
      HISTORY_RESULT: result,
    });

  it("alerts on a job that did not pass, and says what that leaves out", async () => {
    const run = await step("cancelled");

    assert.deepEqual(said(run), [
      ":rotating_light: Security alert: the scan of the history of permitio/permit-golang " +
        "(master) was cancelled.",
      ":rotating_light: Security alert: the scan of the history of permitio/permit-golang " +
        "(master) was cancelled",
      ":x: *The gitleaks-history job was cancelled*, so its report of the whole history did not " +
        "reach code scanning, whose findings may be out of date. The job fails before the " +
        `upload when the report holds a snippet that is not redacted. ${LOG} (CONTRIBUTING.md, ` +
        "Secret scan and dependency review)",
    ]);
    assert.deepEqual(run.lines, ["Posted the history scan alert to Slack."]);
  });

  it("is not posted when the job passed", async () => {
    assertNothingPosted(
      await step("success"),
      "The scan of the history passed, so nothing is posted.",
    );
  });

  it("refuses a HISTORY_RESULT that is not set", async () => {
    assertRefused(await step(""), "HISTORY_RESULT");
  });
});

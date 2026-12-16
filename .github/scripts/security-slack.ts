// Posts the Slack messages of the security scan to the security channel, through slack.ts:
// `node .github/scripts/security-slack.ts`. ci.yml's security-notify job runs it after the
// security-scan and tag-watchdog jobs, whatever their result, twice a week and in the
// security mode; the security-scan job runs it to post where the secrets are; and the notify
// job of gitleaks-history.yml runs it when the scheduled scan of the history did not pass.
//
// SLACK_NOTICE picks the message:
// - scan: the scan's results, as an alert, a notice or nothing.
//   - An alert for a govulncheck finding that vulnscan fails on, a HIGH or CRITICAL Trivy
//     finding, an accept entry past its last day or stale, a verified secret, a tag that the
//     release rules did not publish, and any part that failed, was cancelled or did not run:
//     a tree's scan, the history scan, TruffleHog, the post of where the secrets are, the
//     Dependabot queue, the tag watchdog, the Dependabot alerts, or the job that scans. Each
//     such part is marked :x: with what happened. When no scan produced a result, the alert
//     says the scan failed.
//   - A notice for anything else found: govulncheck findings in the standard library or
//     accepted, Trivy findings below HIGH, accept entries that end within 30 days, new
//     findings in the history, open Dependabot alerts, and newer releases of the pinned Go,
//     release binaries and Node that are at least 7 days old, or pins that were not checked
//     for them.
//   - Nothing when every part ran and found nothing. Open Dependabot pull requests alone,
//     even an overdue one, post nothing.
//   The message has a field for each part, then the findings of govulncheck and Trivy, the
//   accept entries of .github/vulnscan-accept.txt and the trees not fully scanned, and the
//   repository, branch, commit and run.
// - where-secrets: where each verified secret and each new finding in the history is
//   (detector or rule, file, line, commit; never the secret). The public log and the job
//   summary leave that out, and it never leaves the job as an artifact or an output, so the
//   security-scan job posts it from inside, when the job failed; nothing when the scan wrote
//   no location.
// - gitleaks-history: an alert that the history job of gitleaks-history.yml failed, was
//   cancelled or did not run, so its report did not reach code scanning; nothing when it
//   passed.
//
// Input, through the environment:
// - SLACK_NOTICE: scan, where-secrets or gitleaks-history.
// - PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL: the security channel's incoming webhook,
//   https://hooks.slack.com/services/... When it is not set, slack.ts's runStep fails the step
//   on the upstream repository, and skips the post with a notice on a fork.
// - GITHUB_SERVER_URL, GITHUB_REPOSITORY, GITHUB_RUN_ID, GITHUB_SHA, GITHUB_REF_NAME and
//   GITHUB_EVENT_NAME come from the runner.
// - scan: SECURITY_SUMMARY, the security-summary.json that security-scan.sh wrote (missing
//   when it wrote none); SUMMARY_DOWNLOAD, how the download of it ended; SCAN_RESULT, the
//   security-scan job's result; TRUFFLEHOG, run when the scan ran TruffleHog; HISTORY_EXIT,
//   HISTORY_FINDINGS and HISTORY_NEW, the history scan's exit code and counts; VERIFIED_EXIT
//   and VERIFIED, TruffleHog's; ALERTS_EXIT and ALERTS, those of the open Dependabot alerts,
//   set only when the scan read them; LOCATIONS_POST, how the post of where the secrets are
//   ended; DEPENDABOT_OPEN and DEPENDABOT_OLDEST_DAYS, the open Dependabot pull requests and
//   the oldest one's age in days (dependabot-queue.sh); TAG_WATCHDOG_RESULT, TAG_WATCHDOG_EXIT
//   and TAG_WATCHDOG_TAGS, the tag watchdog's result, exit code and the tags it reported,
//   separated by spaces; NEWER_RELEASES, the report that newer-releases.sh writes (missing
//   when it wrote none). A count or an exit code is empty when its job or step stopped before
//   it set it.
// - where-secrets: LOCATIONS_FILE, which security-scan.sh writes.
// - gitleaks-history: HISTORY_RESULT, the history job's result.
//
// Exit codes are runStep's (slack.ts): 0 posted, nothing to post, or no webhook on a fork (a
// notice); 1 Slack did not take the message, the webhook secret is not a Slack webhook, or it
// is not set on the upstream repository; 2 an input is missing or invalid, or the message is
// not valid Block Kit. On 1 or 2, for the scan the job's last step posts that the run failed,
// without this script; for where the secrets are, the scan's message says that post failed.

import {
  type Block,
  codeSpan,
  contextBlock,
  ended,
  type Env,
  escapeMrkdwn,
  fitLines,
  header,
  InputError,
  type Io,
  type JobResult,
  jobResult,
  type Message,
  optionalCount,
  plural,
  processIo,
  readReport,
  type RunContext,
  runContext,
  runStep,
  section,
  type SlackPayload,
} from "./slack.ts";

export const SECRET_NAME = "PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL";
const MAX_LIST_LINES = 10;
const MAX_LOCATION_LINES = 20;
// The characters of the newer releases, and of the pins not checked, that the message names,
// within Slack's 2000 for a field; the log has the rest.
const NEWER_LINES_CHARS = 1200;
const UNCHECKED_CHARS = 500;
// A Dependabot pull request open longer than this many days is overdue.
const DEPENDABOT_OVERDUE_DAYS = 7;
// An accept entry whose last day is this many days away or fewer is flagged.
const ACCEPT_WARNING_DAYS = 30;
const DAY_MS = 86_400_000;
const STDLIB = "stdlib";
const ACCEPTED_FIX = "accepted until ";
// A finding's link: an https URL with no character that ends a Slack link, and no ping. Its `&`
// is escaped when the link is written.
const SAFE_URL = /^https:\/\/[^\s<>|]+$/;
const URL_PING = /@(?:channel|here|everyone)/i;
const DATE = /^\d{4}-\d{2}-\d{2}$/;

const SEVERITIES = ["CRITICAL", "HIGH", "MEDIUM", "LOW", "UNKNOWN"] as const;
export type Severity = (typeof SEVERITIES)[number];

/** A line of a scanner's findings, as vulnscan and trivy.sh write them. */
export interface ScanFinding {
  readonly id: string;
  readonly package: string;
  readonly version: string;
  readonly fix: string;
  /** Trivy's severity in lower case; empty for vulnscan, and for an unscored finding. */
  readonly severity: string;
  readonly url: string;
}

export interface ScannerResult {
  readonly exit: number;
  readonly findings: readonly ScanFinding[];
}

/** A tree's scan; a scanner is null when it did not run, as for a release not out yet. */
export interface TreeScan {
  readonly name: string;
  readonly exit: number;
  readonly state: string;
  readonly govulncheck: ScannerResult | null;
  readonly trivy: ScannerResult | null;
}

/** An entry of .github/vulnscan-accept.txt. */
export interface AcceptEntry {
  readonly id: string;
  readonly module: string;
  readonly reason: string;
  /** The last day the entry applies, YYYY-MM-DD in UTC. */
  readonly last: string;
}

/** What security-scan.sh writes to security-summary.json. */
export interface SecuritySummary {
  /** The day of the scan, YYYY-MM-DD in UTC. */
  readonly today: string;
  readonly trees: readonly TreeScan[];
  readonly accepted: readonly AcceptEntry[];
}

export type SummaryReport =
  | { readonly state: "missing" }
  | { readonly state: "unreadable"; readonly reason: string }
  | { readonly state: "read"; readonly summary: SecuritySummary };

export interface ScanRun {
  readonly context: RunContext;
  readonly scan: {
    readonly result: JobResult;
    /** How the download of security-summary.json ended. */
    readonly download: JobResult;
    readonly report: SummaryReport;
  };
  readonly gitleaks: {
    readonly exit: number | null;
    readonly findings: number | null;
    readonly new: number | null;
  };
  /** TruffleHog's exit code and count; null when the scan does not run it. */
  readonly trufflehog: { readonly exit: number | null; readonly verified: number | null } | null;
  /** How the post of where the secrets are ended; null when the job did not set it. */
  readonly locationsPost: JobResult | null;
  readonly dependabotQueue: { readonly open: number | null; readonly oldestDays: number | null };
  readonly tagWatchdog: {
    readonly result: JobResult;
    readonly exit: number | null;
    readonly tags: readonly string[];
  };
  /** The open Dependabot alerts; null when the scan did not read them. */
  readonly dependabotAlerts: { readonly exit: number | null; readonly open: number | null } | null;
  readonly newerReleases: NewerReport;
}

/** A pinned version and its newest release that is at least 7 days old. */
export interface NewerRelease {
  readonly pin: string;
  readonly current: string;
  readonly version: string;
  /** The day of the release, YYYY-MM-DD. */
  readonly released: string;
}

/** The report of newer-releases.sh. */
export type NewerReport =
  | { readonly state: "missing" }
  | { readonly state: "unreadable"; readonly reason: string }
  | {
      readonly state: "read";
      readonly newer: readonly NewerRelease[];
      /** The pins that were not checked. */
      readonly unchecked: readonly string[];
    };

// ---------------------------------------------------------------------------
// The summary

type Json = Readonly<Record<string, unknown>>;

function object(value: unknown, what: string): Json {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    throw new InputError(`${what} is not a JSON object.`);
  }
  return value as Json;
}

function list(value: Json, key: string, what: string): readonly unknown[] {
  const item = value[key];
  if (!Array.isArray(item)) {
    throw new InputError(`${what} has no list ${key}.`);
  }
  return item;
}

function string(value: Json, key: string, what: string): string {
  const item = value[key];
  if (typeof item !== "string") {
    throw new InputError(`${what} has no text ${key}.`);
  }
  return item;
}

function optionalString(value: Json, key: string, what: string): string {
  return value[key] === undefined ? "" : string(value, key, what);
}

function date(value: Json, key: string, what: string): string {
  const item = string(value, key, what);
  if (!DATE.test(item) || Number.isNaN(Date.parse(`${item}T00:00:00Z`))) {
    throw new InputError(`${what} has a ${key} that is not a day as YYYY-MM-DD.`);
  }
  return item;
}

function exitCode(value: Json, key: string, what: string): number {
  const item = value[key];
  if (typeof item !== "number" || !Number.isInteger(item) || item < 0) {
    throw new InputError(`${what} has no exit code ${key}.`);
  }
  return item;
}

function parseFinding(value: unknown, what: string): ScanFinding {
  const item = object(value, what);
  return {
    id: string(item, "id", what),
    package: string(item, "package", what),
    version: optionalString(item, "version", what),
    fix: optionalString(item, "fix", what),
    severity: optionalString(item, "severity", what),
    url: optionalString(item, "url", what),
  };
}

function parseScanner(value: unknown, what: string): ScannerResult | null {
  if (value === null) {
    return null;
  }
  const item = object(value, what);
  return {
    exit: exitCode(item, "exit", what),
    findings: list(item, "findings", what).map((finding, index) =>
      parseFinding(finding, `${what}.findings[${index}]`),
    ),
  };
}

function parseTree(value: unknown, index: number): TreeScan {
  const what = `trees[${index}]`;
  const item = object(value, what);
  return {
    name: string(item, "name", what),
    exit: exitCode(item, "exit", what),
    state: string(item, "state", what),
    govulncheck: parseScanner(item["govulncheck"], `${what}.govulncheck`),
    trivy: parseScanner(item["trivy"], `${what}.trivy`),
  };
}

function parseAccepted(value: unknown, index: number): AcceptEntry {
  const what = `accepted[${index}]`;
  const item = object(value, what);
  return {
    id: string(item, "id", what),
    module: string(item, "module", what),
    reason: string(item, "reason", what),
    last: date(item, "last", what),
  };
}

/** The summary security-scan.sh writes; an InputError says what does not fit. */
export function parseSummary(value: unknown): SecuritySummary {
  const what = "The summary";
  const summary = object(value, what);
  return {
    today: date(summary, "today", what),
    trees: list(summary, "trees", what).map(parseTree),
    accepted: list(summary, "accepted", what).map(parseAccepted),
  };
}

/**
 * The summary that SECURITY_SUMMARY names: missing when the job wrote none or it was not
 * downloaded.
 */
export async function readSummary(env: Env): Promise<SummaryReport> {
  const raw = await readReport(env, "SECURITY_SUMMARY");
  if (raw === null) {
    return { state: "missing" };
  }
  try {
    return { state: "read", summary: parseSummary(JSON.parse(raw)) };
  } catch (error) {
    if (error instanceof SyntaxError) {
      return { state: "unreadable", reason: "it is not JSON" };
    }
    if (error instanceof InputError) {
      return { state: "unreadable", reason: error.message };
    }
    throw error;
  }
}

function parseNewerReleases(value: unknown): NewerReport {
  const what = "The report of newer releases";
  const report = object(value, what);
  const newer = list(report, "newer", what).map((item, index) => {
    const where = `Newer release ${index + 1}`;
    const entry = object(item, where);
    return {
      pin: string(entry, "pin", where),
      current: string(entry, "current", where),
      version: string(entry, "version", where),
      released: date(entry, "released", where),
    };
  });
  const unchecked = list(report, "unchecked", what).map((item, index) => {
    if (typeof item !== "string") {
      throw new InputError(`Unchecked pin ${index + 1} is not text.`);
    }
    return item;
  });
  return { state: "read", newer, unchecked };
}

/** The report that NEWER_RELEASES names: missing when newer-releases.sh wrote none. */
export async function readNewerReleases(env: Env): Promise<NewerReport> {
  const raw = await readReport(env, "NEWER_RELEASES");
  if (raw === null) {
    return { state: "missing" };
  }
  try {
    return parseNewerReleases(JSON.parse(raw));
  } catch (error) {
    if (error instanceof SyntaxError) {
      return { state: "unreadable", reason: "it is not JSON" };
    }
    if (error instanceof InputError) {
      return { state: "unreadable", reason: error.message };
    }
    throw error;
  }
}

// ---------------------------------------------------------------------------
// The findings

/** A finding as the message lists it: the same advisory and package across trees. */
export interface Listed {
  readonly id: string;
  readonly package: string;
  readonly severity: Severity;
  readonly versions: readonly string[];
  readonly fixes: readonly string[];
  readonly url: string;
  readonly trees: readonly string[];
}

/**
 * How bad a govulncheck finding is: HIGH when vulnscan fails on it, called code or a module
 * that no entry accepts; UNKNOWN in the standard library, which never fails, or accepted.
 */
function govulncheckSeverity(finding: ScanFinding): Severity {
  return finding.package === STDLIB || finding.fix.startsWith(ACCEPTED_FIX) ? "UNKNOWN" : "HIGH";
}

function trivySeverity(finding: ScanFinding): Severity {
  return SEVERITIES.find((known) => known === finding.severity.toUpperCase()) ?? "UNKNOWN";
}

function addUnique(values: string[], value: string): void {
  if (value !== "" && !values.includes(value)) {
    values.push(value);
  }
}

/** A finding being merged: its fields, and the lists that grow with each tree. */
interface Merging {
  listed: Omit<Listed, "versions" | "fixes" | "trees">;
  readonly versions: string[];
  readonly fixes: string[];
  readonly trees: string[];
}

/** Each scanner's findings, merged by advisory and package across trees, the worst first. */
export function listFindings(
  trees: readonly TreeScan[],
  scanner: "govulncheck" | "trivy",
): Listed[] {
  const merged = new Map<string, Merging>();
  for (const tree of trees) {
    for (const finding of tree[scanner]?.findings ?? []) {
      const key = `${finding.id}\u0000${finding.package}`;
      const severity =
        scanner === "govulncheck" ? govulncheckSeverity(finding) : trivySeverity(finding);
      let entry = merged.get(key);
      if (entry === undefined) {
        entry = {
          listed: { id: finding.id, package: finding.package, severity, url: "" },
          versions: [],
          fixes: [],
          trees: [],
        };
        merged.set(key, entry);
      }
      if (SEVERITIES.indexOf(severity) < SEVERITIES.indexOf(entry.listed.severity)) {
        entry.listed = { ...entry.listed, severity };
      }
      if (entry.listed.url === "" && SAFE_URL.test(finding.url) && !URL_PING.test(finding.url)) {
        entry.listed = { ...entry.listed, url: finding.url };
      }
      addUnique(entry.versions, finding.version);
      addUnique(entry.fixes, finding.fix);
      addUnique(entry.trees, tree.name);
    }
  }
  return [...merged.values()]
    .map(({ listed, versions, fixes, trees: found }) => ({
      ...listed,
      versions,
      fixes,
      trees: found,
    }))
    .sort(
      (a, b) =>
        SEVERITIES.indexOf(a.severity) - SEVERITIES.indexOf(b.severity) ||
        a.id.localeCompare(b.id) ||
        a.package.localeCompare(b.package),
    );
}

const isSevere = (severity: Severity) => severity === "CRITICAL" || severity === "HIGH";

/** An accept entry with what the scan says of it. */
export interface CheckedEntry {
  readonly entry: AcceptEntry;
  /** Days from the scan to the entry's last day: negative once it expired. */
  readonly daysLeft: number;
  /** No tree reports its vulnerability any more, though every scan completed. */
  readonly stale: boolean;
}

/**
 * Each accept entry, with the days left and whether it is stale. vulnscan does not check
 * staleness when it scans one tree, as the security scan does, so this checks it over the
 * trees: an entry is stale when every tree's govulncheck completed and none reports it.
 */
export function checkEntries(summary: SecuritySummary): CheckedEntry[] {
  const today = Date.parse(`${summary.today}T00:00:00Z`);
  const complete = summary.trees.every(
    (tree) => tree.exit <= 1 && (tree.govulncheck === null || tree.govulncheck.exit <= 1),
  );
  return summary.accepted.map((entry) => ({
    entry,
    daysLeft: Math.round((Date.parse(`${entry.last}T00:00:00Z`) - today) / DAY_MS),
    stale:
      complete &&
      !summary.trees.some((tree) =>
        (tree.govulncheck?.findings ?? []).some(
          (finding) => finding.id === entry.id && finding.package === entry.module,
        ),
      ),
  }));
}

const isBroken = (checked: CheckedEntry) => checked.daysLeft < 0 || checked.stale;
const endsSoon = (checked: CheckedEntry) =>
  !isBroken(checked) && checked.daysLeft <= ACCEPT_WARNING_DAYS;

/** The trees whose scan did not complete. */
function incompleteTrees(summary: SecuritySummary): TreeScan[] {
  return summary.trees.filter((tree) => tree.exit > 1);
}

/** The trees where govulncheck failed with no finding to fix: the log says why. */
function unexplainedGovulncheck(summary: SecuritySummary): string[] {
  return summary.trees
    .filter(
      (tree) =>
        tree.govulncheck?.exit === 1 &&
        !tree.govulncheck.findings.some((finding) => govulncheckSeverity(finding) === "HIGH"),
    )
    .map((tree) => tree.name);
}

// ---------------------------------------------------------------------------
// What the scan found

const scanned = (exit: number | null) => exit !== null && exit <= 1;

function historyScanned(gitleaks: ScanRun["gitleaks"]): boolean {
  return scanned(gitleaks.exit) && gitleaks.findings !== null && gitleaks.new !== null;
}

function trufflehogScanned(trufflehog: NonNullable<ScanRun["trufflehog"]>): boolean {
  return scanned(trufflehog.exit) && trufflehog.verified !== null;
}

/** Whether the post of where the secrets are should have run and did not succeed. */
function locationsNotPosted(run: ScanRun): boolean {
  const post = run.locationsPost;
  const verified = run.trufflehog?.verified ?? 0;
  return post === "failure" || post === "cancelled" || (verified > 0 && post !== "success");
}

/**
 * Whether any scan produced a result to report: the summary of the trees, the history's
 * counts or TruffleHog's. When none did, the message says the scan failed.
 */
export function anyScanned(run: ScanRun): boolean {
  return (
    run.scan.report.state === "read" ||
    historyScanned(run.gitleaks) ||
    (run.trufflehog !== null && trufflehogScanned(run.trufflehog))
  );
}

/** Whether the scan's own results say why its job did not succeed. */
function scanFailureExplained(run: ScanRun): boolean {
  const { report } = run.scan;
  return (
    report.state !== "read" ||
    incompleteTrees(report.summary).length > 0 ||
    !historyScanned(run.gitleaks) ||
    (run.trufflehog !== null &&
      (!trufflehogScanned(run.trufflehog) || (run.trufflehog.verified ?? 0) > 0)) ||
    (run.dependabotAlerts !== null && !scanned(run.dependabotAlerts.exit))
  );
}

function assessTrees(summary: SecuritySummary, alerts: string[], notices: string[]): void {
  const incomplete = incompleteTrees(summary).length;
  if (incomplete > 0) {
    alerts.push(`${plural(incomplete, "tree", "trees")} not fully scanned`);
  }
  const govulncheck = listFindings(summary.trees, "govulncheck");
  const toFix = govulncheck.filter((finding) => finding.severity === "HIGH").length;
  if (toFix > 0) {
    alerts.push(`${plural(toFix, "govulncheck finding", "govulncheck findings")} to fix`);
  }
  if (unexplainedGovulncheck(summary).length > 0) {
    alerts.push("a govulncheck scan that failed with no finding to fix");
  }
  const entries = checkEntries(summary);
  const broken = entries.filter(isBroken).length;
  if (broken > 0) {
    alerts.push(
      plural(broken, "accept entry expired or stale", "accept entries expired or stale"),
    );
  }
  const reported = govulncheck.length - toFix;
  if (reported > 0) {
    notices.push(
      `${plural(reported, "govulncheck finding", "govulncheck findings")} in the standard ` +
        "library or accepted",
    );
  }
  const soon = entries.filter(endsSoon).length;
  if (soon > 0) {
    notices.push(
      plural(
        soon,
        `accept entry that ends within ${ACCEPT_WARNING_DAYS} days`,
        `accept entries that end within ${ACCEPT_WARNING_DAYS} days`,
      ),
    );
  }
  const trivy = listFindings(summary.trees, "trivy");
  const severe = trivy.filter((finding) => isSevere(finding.severity)).length;
  if (severe > 0) {
    alerts.push(plural(severe, "HIGH/CRITICAL Trivy finding", "HIGH/CRITICAL Trivy findings"));
  } else if (trivy.length > 0) {
    notices.push(
      `${plural(trivy.length, "Trivy finding", "Trivy findings")}, none HIGH/CRITICAL`,
    );
  }
}

/**
 * What the scan found: the phrases that make it an alert, and those that make a notice.
 * Every part that failed, was cancelled or did not run is an alert.
 */
export function assess(run: ScanRun): { alerts: string[]; notices: string[] } {
  const alerts: string[] = [];
  const notices: string[] = [];
  const { report, result } = run.scan;
  if (report.state === "missing") {
    alerts.push("a scan that left no summary of the trees");
  } else if (report.state === "unreadable") {
    alerts.push("a summary of the trees that could not be read");
  } else {
    assessTrees(report.summary, alerts, notices);
  }
  if (result !== "success" && !scanFailureExplained(run)) {
    alerts.push(`a security-scan job that ${ended(result)}`);
  }

  if (!historyScanned(run.gitleaks)) {
    alerts.push("a history scan that did not complete");
  } else if ((run.gitleaks.new ?? 0) > 0) {
    notices.push(
      `${plural(run.gitleaks.new ?? 0, "new finding", "new findings")} in the history to review`,
    );
  }

  if (run.trufflehog !== null) {
    const verified = run.trufflehog.verified ?? 0;
    if (verified > 0) {
      alerts.push(plural(verified, "verified secret", "verified secrets"));
    } else if (!trufflehogScanned(run.trufflehog)) {
      alerts.push("a TruffleHog scan that did not complete");
    }
  }
  if (locationsNotPosted(run)) {
    alerts.push("a post of where the secrets are that did not succeed");
  }

  if (run.dependabotQueue.open === null) {
    alerts.push("a Dependabot queue that was not counted");
  }

  const watchdog = run.tagWatchdog;
  if (watchdog.exit === 1) {
    alerts.push(
      watchdog.tags.length > 0
        ? plural(
            watchdog.tags.length,
            "tag that the release rules did not publish",
            "tags that the release rules did not publish",
          )
        : "a tag watchdog finding",
    );
  } else if (watchdog.result !== "success") {
    alerts.push(`a tag watchdog that ${ended(watchdog.result)}`);
  }

  const dependabotAlerts = run.dependabotAlerts;
  if (dependabotAlerts !== null) {
    if (!scanned(dependabotAlerts.exit) || dependabotAlerts.open === null) {
      alerts.push("open Dependabot alerts that could not be read");
    } else if (dependabotAlerts.open > 0) {
      notices.push(
        plural(dependabotAlerts.open, "open Dependabot alert", "open Dependabot alerts"),
      );
    }
  }

  const releases = run.newerReleases;
  if (releases.state !== "read") {
    notices.push("newer releases that were not checked");
  } else {
    if (releases.newer.length > 0) {
      notices.push(
        plural(releases.newer.length, "newer release to adopt", "newer releases to adopt"),
      );
    }
    if (releases.unchecked.length > 0) {
      notices.push(
        plural(
          releases.unchecked.length,
          "pin not checked for newer releases",
          "pins not checked for newer releases",
        ),
      );
    }
  }
  return { alerts, notices };
}

// ---------------------------------------------------------------------------
// The scan's message

const LOG = "The run's log says why.";

/** Why there is no summary, from the scan job's result and the download. */
function missingSummaryLine(scan: ScanRun["scan"]): string {
  if (scan.result !== "success") {
    return (
      `:x: No summary: the security-scan job ${ended(scan.result)} before it wrote one. ` + LOG
    );
  }
  if (scan.download !== "success") {
    return `:x: No summary: its download ${ended(scan.download)}. ${LOG}`;
  }
  return `:x: No summary: the job wrote none. ${LOG}`;
}

function treeNames(trees: readonly string[]): string {
  return trees.map((tree) => escapeMrkdwn(tree)).join(", ");
}

/** The lines a scanner's field starts with when the summary was not read. */
function noSummaryField(scan: ScanRun["scan"]): string | null {
  const { report } = scan;
  if (report.state === "missing") {
    return `${missingSummaryLine(scan)} A quiet run is not evidence of clean trees.`;
  }
  if (report.state === "unreadable") {
    return `:x: The summary could not be read: ${escapeMrkdwn(report.reason, 200)}`;
  }
  return null;
}

/** The trees where a scanner did not complete, as a line, or null when it did everywhere. */
function notCompleteLine(
  summary: SecuritySummary,
  scanner: "govulncheck" | "trivy",
): string | null {
  const trees = summary.trees
    .filter((tree) => tree.exit > 1 && (tree[scanner]?.exit ?? 2) > 1)
    .map((tree) => tree.name);
  return trees.length === 0 ? null : `:x: Not complete for ${treeNames(trees)}.`;
}

function govulncheckField(scan: ScanRun["scan"]): string {
  const missing = noSummaryField(scan);
  if (missing !== null || scan.report.state !== "read") {
    return missing ?? "";
  }
  const { summary } = scan.report;
  const findings = listFindings(summary.trees, "govulncheck");
  const toFix = findings.filter((finding) => finding.severity === "HIGH").length;
  const reported = findings.length - toFix;
  const lines: string[] = [];
  if (toFix > 0) {
    lines.push(
      `:rotating_light: *${toFix} to fix*: vulnscan fails on ${toFix === 1 ? "it" : "them"}.`,
    );
  }
  if (reported > 0) {
    lines.push(
      `:large_orange_diamond: ${plural(reported, "finding", "findings")} in the standard ` +
        "library or accepted.",
    );
  }
  if (findings.length === 0) {
    lines.push(":white_check_mark: No finding.");
  }
  const notComplete = notCompleteLine(summary, "govulncheck");
  if (notComplete !== null) {
    lines.push(notComplete);
  }
  const unexplained = unexplainedGovulncheck(summary);
  if (unexplained.length > 0) {
    lines.push(`:x: Failed on ${treeNames(unexplained)} with no finding to fix. ${LOG}`);
  }
  const entries = checkEntries(summary);
  const broken = entries.filter(isBroken).length;
  if (broken > 0) {
    lines.push(
      `:x: ${plural(broken, "accept entry", "accept entries")} expired or stale, which ` +
        "vulnscan fails on.",
    );
  }
  const soon = entries.filter(endsSoon).length;
  if (soon > 0) {
    lines.push(
      `:warning: ${plural(soon, "accept entry ends", "accept entries end")} within ` +
        `${ACCEPT_WARNING_DAYS} days.`,
    );
  }
  return lines.join("\n");
}

function trivyField(scan: ScanRun["scan"]): string {
  const missing = noSummaryField(scan);
  if (missing !== null || scan.report.state !== "read") {
    return missing === null ? "" : ":x: Not known: see govulncheck.";
  }
  const { summary } = scan.report;
  const findings = listFindings(summary.trees, "trivy");
  const severe = findings.filter((finding) => isSevere(finding.severity)).length;
  const lines: string[] = [];
  if (severe > 0) {
    lines.push(
      `:rotating_light: *${severe} HIGH/CRITICAL* of ` +
        `${plural(findings.length, "finding", "findings")}.`,
    );
  } else if (findings.length > 0) {
    lines.push(
      `:large_orange_diamond: ${plural(findings.length, "finding", "findings")}, none ` +
        "HIGH/CRITICAL.",
    );
  } else {
    lines.push(":white_check_mark: No finding.");
  }
  const notComplete = notCompleteLine(summary, "trivy");
  if (notComplete !== null) {
    lines.push(notComplete);
  }
  return lines.join("\n");
}

function gitleaksField(gitleaks: ScanRun["gitleaks"]): string {
  const { findings, new: found } = gitleaks;
  if (!historyScanned(gitleaks)) {
    const counted =
      findings === null ? "" : ` It counted ${plural(findings, "finding", "findings")}.`;
    return `:x: Did not complete, so the history was not fully scanned.${counted} ${LOG}`;
  }
  const total = findings ?? 0;
  const fresh = found ?? 0;
  if (fresh > 0) {
    return (
      `:mag: ${plural(fresh, "new finding", "new findings")} of ${total}. Code scanning ` +
      "lists where each one is, from the gitleaks-history workflow."
    );
  }
  return total === 0
    ? ":white_check_mark: No finding in the history."
    : `:white_check_mark: ${plural(total, "finding", "findings")}, all accepted.`;
}

function trufflehogField(trufflehog: NonNullable<ScanRun["trufflehog"]>): string {
  const verified = trufflehog.verified ?? 0;
  if (verified > 0) {
    return (
      `:rotating_light: ${plural(verified, "secret", "secrets")} in the history still ` +
      `${verified === 1 ? "works" : "work"}. Revoke each one where it was issued.`
    );
  }
  if (trufflehogScanned(trufflehog)) {
    return ":white_check_mark: No verified secret in the history.";
  }
  return `:x: Did not complete, so the history was not fully scanned. ${LOG}`;
}

function locationsField(post: JobResult | null): string {
  if (post === "success") {
    return ":white_check_mark: Posted before this message.";
  }
  return (
    `:x: Not posted: that step ${post === null ? "did not run" : ended(post)}. Run the scan ` +
    "on a clone to see where they are (CONTRIBUTING.md, Security scan)."
  );
}

function dependabotQueueField(queue: ScanRun["dependabotQueue"]): string {
  const { open, oldestDays } = queue;
  if (open === null) {
    return `:x: Not counted: dependabot-queue.sh failed. ${LOG}`;
  }
  if (open === 0) {
    return ":white_check_mark: No open pull request.";
  }
  const pulls = plural(open, "open pull request", "open pull requests");
  let age = "";
  if (oldestDays === 0) {
    age = ", the oldest less than a day old";
  } else if (oldestDays !== null) {
    age = `, the oldest ${plural(oldestDays, "day", "days")} old`;
  }
  const overdue = oldestDays !== null && oldestDays > DEPENDABOT_OVERDUE_DAYS;
  return `${overdue ? ":warning:" : ":inbox_tray:"} ${pulls}${age}.`;
}

function tagWatchdogField(watchdog: ScanRun["tagWatchdog"]): string {
  if (watchdog.exit === 1) {
    const shown = watchdog.tags.slice(0, MAX_LIST_LINES).map((tag) => codeSpan(tag, 60));
    const more = watchdog.tags.length - shown.length;
    const named =
      shown.length === 0 ? "" : `: ${shown.join(", ")}${more > 0 ? ` and ${more} more` : ""}`;
    return `:rotating_light: Tags that the release rules did not publish${named}. ${LOG}`;
  }
  if (watchdog.result === "success") {
    return ":white_check_mark: Every tag was published by the release rules.";
  }
  return (
    `:x: The tag watchdog ${ended(watchdog.result)}, so the tags were not checked. ${LOG}`
  );
}

function dependabotAlertsField(alerts: NonNullable<ScanRun["dependabotAlerts"]>): string {
  if (!scanned(alerts.exit) || alerts.open === null) {
    return `:x: Could not be read. ${LOG}`;
  }
  return alerts.open === 0
    ? ":white_check_mark: No open alert."
    : `:large_orange_diamond: ${plural(alerts.open, "open alert", "open alerts")}; the ` +
        "repository's Security tab lists them.";
}

/** How many of `texts`, joined by `separator`, fit in `maxChars`; always at least one. */
function fitting(texts: readonly string[], maxChars: number, separator: string): number {
  let length = 0;
  let count = 0;
  for (const text of texts) {
    length += text.length + (count === 0 ? 0 : separator.length);
    if (count > 0 && length > maxChars) {
      break;
    }
    count += 1;
  }
  return count;
}

function newerReleasesField(report: NewerReport): string {
  if (report.state === "missing") {
    return `:warning: Not checked: newer-releases.sh wrote no report. ${LOG}`;
  }
  if (report.state === "unreadable") {
    return `:warning: The report could not be read: ${escapeMrkdwn(report.reason, 200)}`;
  }
  const lines: string[] = [];
  if (report.newer.length > 0) {
    const releases = report.newer.map(
      (release) =>
        `• ${escapeMrkdwn(release.pin, 60)}: ${escapeMrkdwn(release.current, 40)} → ` +
        `${escapeMrkdwn(release.version, 40)}, released ${release.released}`,
    );
    const kept = releases.slice(0, fitting(releases, NEWER_LINES_CHARS, "\n"));
    lines.push(":arrow_up: At least 7 days old, to adopt:", ...kept);
    if (kept.length < releases.length) {
      lines.push(`…and ${releases.length - kept.length} more. ${LOG}`);
    }
  }
  if (report.unchecked.length > 0) {
    const pins = report.unchecked.map((pin) => escapeMrkdwn(pin, 60));
    const kept = pins.slice(0, fitting(pins, UNCHECKED_CHARS, ", "));
    const more = pins.length - kept.length;
    lines.push(
      `:warning: Not checked: ${kept.join(", ")}${more > 0 ? ` and ${more} more` : ""}. ${LOG}`,
    );
  }
  if (lines.length === 0) {
    return ":white_check_mark: Go, the release binaries and Node are on their newest releases.";
  }
  return lines.join("\n");
}

/** One finding: its severity, advisory, package and versions, fix and trees. */
function findingLine(finding: Listed): string {
  const id = escapeMrkdwn(finding.id);
  const advisory =
    finding.url === "" ? id : `<${finding.url.replaceAll("&", "&amp;")}|${id}>`;
  const versions = finding.versions.map((version) => escapeMrkdwn(version, 60)).join(", ");
  const fix =
    finding.fixes.length === 0
      ? "no fix"
      : `fix: ${finding.fixes.map((fix) => escapeMrkdwn(fix, 160)).join(", ")}`;
  return (
    `• ${finding.severity} ${advisory} ${codeSpan(finding.package)}` +
    `${versions === "" ? "" : ` ${versions}`} — ${fix} (${treeNames(finding.trees)})`
  );
}

function entryLine(checked: CheckedEntry): string {
  const { entry, daysLeft, stale } = checked;
  let mark = ":white_check_mark:";
  let when = `until ${escapeMrkdwn(entry.last)} (${plural(daysLeft, "day", "days")} left)`;
  if (daysLeft < 0) {
    mark = ":x:";
    when = `expired on ${escapeMrkdwn(entry.last)}`;
  } else if (stale) {
    mark = ":x:";
    when = `stale: no tree reports it; until ${escapeMrkdwn(entry.last)}`;
  } else if (daysLeft <= ACCEPT_WARNING_DAYS) {
    mark = ":warning:";
  }
  return (
    `${mark} ${codeSpan(entry.id)} ${codeSpan(entry.module)} ${when}: ` +
    escapeMrkdwn(entry.reason, 200)
  );
}

/** The sections that list the findings, the accept entries and the trees not fully scanned. */
function summarySections(summary: SecuritySummary): Block[] {
  const blocks: Block[] = [];
  const govulncheck = listFindings(summary.trees, "govulncheck");
  if (govulncheck.length > 0) {
    blocks.push(
      section(
        `*govulncheck findings*\n${fitLines(govulncheck.map(findingLine), MAX_LIST_LINES)}`,
      ),
    );
  }
  // Only the HIGH and CRITICAL Trivy findings, when there are any: they are what to fix
  // first, and a long list would hide them.
  const trivy = listFindings(summary.trees, "trivy");
  const severe = trivy.filter((finding) => isSevere(finding.severity));
  if (trivy.length > 0) {
    const title = severe.length > 0 ? "*HIGH and CRITICAL Trivy findings*" : "*Trivy findings*";
    const shown = severe.length > 0 ? severe : trivy;
    blocks.push(section(`${title}\n${fitLines(shown.map(findingLine), MAX_LIST_LINES)}`));
  }
  const entries = checkEntries(summary);
  if (entries.length > 0) {
    blocks.push(
      section(
        `*Accept entries* (${codeSpan(".github/vulnscan-accept.txt")})\n` +
          fitLines(entries.map(entryLine), MAX_LIST_LINES),
      ),
    );
  }
  const incomplete = incompleteTrees(summary).map(
    (tree) =>
      `• ${escapeMrkdwn(tree.name)}: ` +
      (tree.state === "" ? "a scanner did not complete" : escapeMrkdwn(tree.state, 200)),
  );
  if (incomplete.length > 0) {
    blocks.push(
      section(`*Trees not fully scanned*\n${fitLines(incomplete, MAX_LIST_LINES)}`),
    );
  }
  return blocks;
}

export type Level = "alert" | "notice";

/**
 * The scan's message: an alert, a notice, or null when every part ran and found nothing.
 * The alert opens with a header, :rotating_light: and "Security alert"; the notice with a
 * line, :information_source: and "Security notice". When no scan produced a result, the
 * alert's header says the scan failed.
 */
export function buildScanMessage(
  run: ScanRun,
): { readonly level: Level; readonly payload: SlackPayload } | null {
  const { alerts, notices } = assess(run);
  if (alerts.length === 0 && notices.length === 0) {
    return null;
  }
  const isAlert = alerts.length > 0;
  const summary = [...alerts, ...notices].join("; ");
  const target = `${run.context.repo} (${run.context.branch})`;
  const targetMrkdwn = `${escapeMrkdwn(run.context.repo)} (${escapeMrkdwn(run.context.branch)})`;
  let opening: Block[];
  let text: string;
  if (!anyScanned(run)) {
    opening = [
      header(`:rotating_light: Security alert: the security scan of ${target} failed`),
      section(
        `*<${run.context.runUrl}|The run> failed: no scan produced a result*, so nothing is ` +
          `known about the dependencies or the history: ${summary}.`,
      ),
    ];
    text =
      `:rotating_light: Security alert: the security scan of ${targetMrkdwn} failed: ` +
      `${summary}.`;
  } else if (isAlert) {
    opening = [
      header(`:rotating_light: Security alert: ${target}`),
      section(`*Security scan*: ${summary}.`),
    ];
    text = `:rotating_light: Security alert: security scan of ${targetMrkdwn}: ${summary}.`;
  } else {
    opening = [
      section(
        `:information_source: *Security notice: security scan of ${targetMrkdwn}*: ${summary}.`,
      ),
    ];
    text = `:information_source: Security notice: security scan of ${targetMrkdwn}: ${summary}.`;
  }
  const fields = [
    `*govulncheck*\n${govulncheckField(run.scan)}`,
    `*Trivy*\n${trivyField(run.scan)}`,
    `*gitleaks (whole history)*\n${gitleaksField(run.gitleaks)}`,
  ];
  if (run.trufflehog !== null) {
    fields.push(`*TruffleHog (verified secrets)*\n${trufflehogField(run.trufflehog)}`);
  }
  if (locationsNotPosted(run) || (run.trufflehog?.verified ?? 0) > 0) {
    fields.push(`*Where the secrets are*\n${locationsField(run.locationsPost)}`);
  }
  fields.push(
    `*Dependabot queue*\n${dependabotQueueField(run.dependabotQueue)}`,
    `*Tag watchdog*\n${tagWatchdogField(run.tagWatchdog)}`,
  );
  if (run.dependabotAlerts !== null) {
    fields.push(`*Dependabot alerts*\n${dependabotAlertsField(run.dependabotAlerts)}`);
  }
  fields.push(`*Newer releases*\n${newerReleasesField(run.newerReleases)}`);
  const { report } = run.scan;
  const blocks: Block[] = [
    ...opening,
    { type: "section", fields: fields.map((field) => ({ type: "mrkdwn", text: field })) },
    ...(report.state === "read" ? summarySections(report.summary) : []),
    contextBlock(run.context),
  ];
  return {
    level: isAlert ? "alert" : "notice",
    payload: { text, blocks, unfurl_links: false, unfurl_media: false },
  };
}

// ---------------------------------------------------------------------------
// Where the secrets are

const VERIFIED_LINE = "verified secret ";

export function buildWhereSecretsPayload(
  context: RunContext,
  locations: readonly string[],
): SlackPayload {
  const target = `${context.repo} (${context.branch})`;
  const verified = locations.filter((line) => line.startsWith(VERIFIED_LINE)).length;
  const fresh = locations.length - verified;
  const found = [
    ...(verified > 0 ? [plural(verified, "verified secret", "verified secrets")] : []),
    ...(fresh > 0
      ? [plural(fresh, "new finding in the history", "new findings in the history")]
      : []),
  ].join(" and ");
  const advice: string[] = [];
  if (verified > 0) {
    advice.push(
      "Revoke each verified secret where it was issued: removing it from the code does not, " +
        "as it stays in the history.",
    );
  }
  if (fresh > 0) {
    advice.push(
      "Check each new finding: revoke it if it is a real secret, then accept its digest in " +
        "GITLEAKS_HISTORY_ACCEPT_SHA256 (CONTRIBUTING.md, Security scan).",
    );
  }
  // A location line names its detector or rule, file, line and commit; a file name is
  // untrusted.
  const lines = locations.map((line) => `• ${codeSpan(line, 300)}`);
  return {
    text:
      `:rotating_light: Security alert: the security scan found ${found} in ` +
      `${escapeMrkdwn(context.repo)} (${escapeMrkdwn(context.branch)}).`,
    blocks: [
      header(`:rotating_light: Security alert: where the secrets are in ${target}`),
      section(`*The security scan found ${found}.* ${advice.join(" ")}`),
      section(fitLines(lines, MAX_LOCATION_LINES)),
      contextBlock(context),
    ],
    unfurl_links: false,
    unfurl_media: false,
  };
}

// ---------------------------------------------------------------------------
// The scan of the history for code scanning

/** The alert for a history job of gitleaks-history.yml that did not pass; null when it did. */
export function buildHistoryPayload(context: RunContext, result: JobResult): SlackPayload | null {
  if (result === "success") {
    return null;
  }
  const target = `${context.repo} (${context.branch})`;
  return {
    text:
      `:rotating_light: Security alert: the scan of the history of ` +
      `${escapeMrkdwn(context.repo)} (${escapeMrkdwn(context.branch)}) ${ended(result)}.`,
    blocks: [
      header(
        `:rotating_light: Security alert: the scan of the history of ${target} ${ended(result)}`,
      ),
      section(
        `:x: *The gitleaks-history job ${ended(result)}*, so its report of the whole history ` +
          "did not reach code scanning, whose findings may be out of date. The job fails " +
          "before the upload when the report holds a snippet that is not redacted. " +
          `${LOG} (CONTRIBUTING.md, Secret scan and dependency review)`,
      ),
      contextBlock(context),
    ],
    unfurl_links: false,
    unfurl_media: false,
  };
}

// ---------------------------------------------------------------------------
// The step

function optionalResult(env: Env, name: string): JobResult | null {
  return (env[name] ?? "") === "" ? null : jobResult(env, name);
}

async function scanRun(env: Env, context: RunContext): Promise<ScanRun> {
  const tags = (env["TAG_WATCHDOG_TAGS"] ?? "").split(/\s+/).filter((tag) => tag !== "");
  return {
    context,
    scan: {
      result: jobResult(env, "SCAN_RESULT"),
      download: jobResult(env, "SUMMARY_DOWNLOAD"),
      report: await readSummary(env),
    },
    gitleaks: {
      exit: optionalCount(env, "HISTORY_EXIT"),
      findings: optionalCount(env, "HISTORY_FINDINGS"),
      new: optionalCount(env, "HISTORY_NEW"),
    },
    trufflehog:
      env["TRUFFLEHOG"] === "run"
        ? { exit: optionalCount(env, "VERIFIED_EXIT"), verified: optionalCount(env, "VERIFIED") }
        : null,
    locationsPost: optionalResult(env, "LOCATIONS_POST"),
    dependabotQueue: {
      open: optionalCount(env, "DEPENDABOT_OPEN"),
      oldestDays: optionalCount(env, "DEPENDABOT_OLDEST_DAYS"),
    },
    tagWatchdog: {
      result: jobResult(env, "TAG_WATCHDOG_RESULT"),
      exit: optionalCount(env, "TAG_WATCHDOG_EXIT"),
      tags,
    },
    dependabotAlerts:
      (env["ALERTS_EXIT"] ?? "") === ""
        ? null
        : { exit: optionalCount(env, "ALERTS_EXIT"), open: optionalCount(env, "ALERTS") },
    newerReleases: await readNewerReleases(env),
  };
}

/** The lines of the file that LOCATIONS_FILE names; none when the scan wrote no file. */
async function readLocations(env: Env): Promise<string[]> {
  const content = (await readReport(env, "LOCATIONS_FILE")) ?? "";
  return content.split("\n").filter((line) => line.trim() !== "");
}

const NOTICES = ["scan", "where-secrets", "gitleaks-history"] as const;

async function build(env: Env): Promise<Message | { readonly nothing: string }> {
  const notice = NOTICES.find((known) => known === env["SLACK_NOTICE"]);
  if (notice === undefined) {
    throw new InputError(`SLACK_NOTICE is not one of ${NOTICES.join(", ")}.`);
  }
  const context = runContext(env);
  if (notice === "scan") {
    const message = buildScanMessage(await scanRun(env, context));
    if (message === null) {
      return { nothing: "The security scan found nothing, so there is nothing to post." };
    }
    return {
      payload: message.payload,
      what: `the security ${message.level}`,
      secretName: SECRET_NAME,
      notConfigured:
        `${SECRET_NAME} is not set on this repository, so the security scan's results were ` +
        "not posted. Add the secret to post them.",
    };
  }
  if (notice === "gitleaks-history") {
    const payload = buildHistoryPayload(context, jobResult(env, "HISTORY_RESULT"));
    if (payload === null) {
      return { nothing: "The scan of the history passed, so nothing is posted." };
    }
    return {
      payload,
      what: "the history scan alert",
      secretName: SECRET_NAME,
      notConfigured:
        `${SECRET_NAME} is not set on this repository, so the history scan's result was not ` +
        "posted. Add the secret to post it.",
    };
  }
  const locations = await readLocations(env);
  if (locations.length === 0) {
    return { nothing: "The scan wrote no location of a secret, so nothing is posted." };
  }
  return {
    payload: buildWhereSecretsPayload(context, locations),
    what: "where the secrets are",
    secretName: SECRET_NAME,
    notConfigured:
      `${SECRET_NAME} is not set, so where each secret is was not posted. Run the scan on a ` +
      "clone to see it (CONTRIBUTING.md, Security scan).",
  };
}

/** Builds the message SLACK_NOTICE names and posts it. Returns the exit code. */
export async function main(io: Io): Promise<number> {
  return runStep(io, () => build(io.env));
}

if (import.meta.main) {
  process.exitCode = await main(processIo());
}

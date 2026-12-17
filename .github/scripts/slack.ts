// What the Slack scripts share. Each of these builds its messages with it, and posts them
// through runStep, which checks each one with validatePayload before it posts:
// - ci-failure-slack.ts: that CI did not pass on a push to master, in ci.yml's
//   notify-gate-failure job.
// - mutation-slack.ts: the weekly mutation tests' efficacy by module, in scheduled.yml's
//   mutation-weekly-notify job.
// - spec-drift-slack.ts: the weekly spec and model drift check's result, in scheduled.yml's
//   spec-drift-notify job.
// - security-slack.ts: the security scan's results, in scheduled.yml's security-notify job; where
//   the secrets are, from inside its security-scan job; and a scheduled scan of the history that
//   did not pass, in gitleaks-history.yml's notify job.
// - release-slack.ts: that a release's draft is ready to publish, or that the release failed, in
//   release.yml's notify job.
// - release-verify-slack.ts: a published release's announcement, or that it did not verify, in
//   release-verify.yml's notify job.
// - tag-watchdog-slack.ts: a tag that the release rules did not publish, or a check that did
//   not complete, on a push of a tag, in tag-watchdog.yml's notify job.
// - scratch-env-sweep-slack.ts: the leftover scratch environments that the daily sweep found or
//   deleted, or a sweep that did not complete, in scratch-env-sweep.yml's notify job.
// - outside-prs-slack.ts: a pull request that someone outside the team opened, in
//   outside-prs.yml's notify job.
// slack-previews.ts runs each of them over its cases. The one post not made here is the last
// step of each job that posts, in bash, which says the run failed when the script's post did
// not succeed; run-failed-step.ts runs it for the tests and the previews. Node 24 runs those
// scripts as they are, stripping the types, and needs no package: fetch, fs and the test
// runner are Node's own. Only `tsc`, `oxfmt` and `oxlint` come from package.json, to check the
// types and the format and to lint in CI.
//
// The webhook is never printed: only an https://hooks.slack.com/services/ URL whose path is
// letters, digits, `_`, `-` and `/` is posted to, and an error names the secret, never its value.

import { readFile } from "node:fs/promises";

export const SLACK_TIMEOUT_MS = 10_000;
const SLACK_ATTEMPTS = 3;
const SLACK_RETRY_DELAY_MS = 2000;
// The longest a 429's Retry-After makes the next attempt wait.
export const SLACK_MAX_RETRY_AFTER_MS = 30_000;
// The webhook as the last step of each job that posts takes it, in bash: the two apply one rule.
const SLACK_WEBHOOK = /^https:\/\/hooks\.slack\.com\/services\/[A-Za-z0-9_/-]+$/;
// Slack answers a refused post with a short code such as `invalid_token`. Any other body
// (a proxy's error page) could echo the request URL, which is the credential.
const SLACK_ERROR_CODE = /^[a-z_]{1,64}$/;
// The refusals that point at the webhook rather than the message: a 403, 404 or 410 (the
// webhook, its channel or its workspace is gone or restricted, or its token is invalid), a 401,
// and no_service_id, a webhook URL whose service ID is wrong. Slack refuses a message it cannot
// take, such as invalid_blocks or no_text, with a 400.
const WEBHOOK_REFUSAL_STATUSES: ReadonlySet<number> = new Set([401, 403, 404, 410]);
const WEBHOOK_REFUSAL_CODE = "no_service_id";

// Slack's rules for a message, from its docs:
// - https://docs.slack.dev/block-kit/: at most 50 blocks in a message.
// - .../reference/block-kit/blocks/header-block: a plain_text object of at most 150
//   characters.
// - .../reference/block-kit/blocks/section-block: a text object of 1 to 3000
//   characters, or 1 to 10 fields of at most 2000 each, or both.
// - .../reference/block-kit/blocks/context-block: 1 to 10 elements.
// - .../reference/block-kit/composition-objects/text-object: 1 to 3000 characters. A mrkdwn
//   text object without `verbatim: true` turns a URL into a link and a channel name into a
//   link, and parses certain mentions, in its plain text.
// - .../reference/methods/chat.postMessage: the top-level text is what notifications and
//   screen readers show; Slack advises at most 4000 characters.
// - .../messaging/sending-messages-using-incoming-webhooks: a webhook cannot set the
//   channel, user name or icon.
// - .../messaging/formatting-message-text: in mrkdwn, `&`, `<` and `>` are control
//   characters, escaped as `&amp;`, `&lt;` and `&gt;`; `<https://url|label>` is a link,
//   and `<!here>` or `@here` can ping a channel.
// validatePayload takes only what this poster sends: header, section and context blocks
// of mrkdwn text, a plain_text header, and https links. The scripts build each mrkdwn text
// with mrkdwn(), which sets `verbatim: true`, and the bash of the last step of a job that posts
// sets it too.
const MAX_BLOCKS = 50;
const MAX_HEADER_CHARS = 150;
const MAX_TEXT_OBJECT_CHARS = 3000;
const MAX_FIELDS = 10;
const MAX_FIELD_CHARS = 2000;
const MAX_CONTEXT_ELEMENTS = 10;
const MAX_FALLBACK_CHARS = 4000;
// What fitLines fills: a section's text, less room for its title line.
const SECTION_MAX_CHARS = MAX_TEXT_OBJECT_CHARS - 100;
const VALUE_MAX_CHARS = 100;

export const JOB_RESULTS = ["success", "failure", "cancelled", "skipped"] as const;
export type JobResult = (typeof JOB_RESULTS)[number];

export interface MrkdwnText {
  readonly type: "mrkdwn";
  readonly text: string;
  /** Slack links, pings and formats only what the mrkdwn says; see {@link mrkdwn}. */
  readonly verbatim?: true;
}

export type Block =
  | {
      readonly type: "header";
      readonly text: { readonly type: "plain_text"; readonly text: string; readonly emoji: true };
    }
  | { readonly type: "section"; readonly text: MrkdwnText }
  | { readonly type: "section"; readonly fields: readonly MrkdwnText[] }
  | { readonly type: "context"; readonly elements: readonly MrkdwnText[] };

export interface SlackPayload {
  /** The notification's text, and what clients that show no blocks show. */
  readonly text: string;
  readonly blocks: readonly Block[];
  readonly unfurl_links: false;
  readonly unfurl_media: false;
}

/** An input or a report a script cannot use; the message says which. */
export class InputError extends Error {
  override name = "InputError";
}

/** Slack did not take the message; the message never holds the webhook. */
export class SlackPostError extends Error {
  override name = "SlackPostError";
}

/** A payload that is not valid Block Kit; the message names where, never the text. */
export class SlackFormatError extends Error {
  override name = "SlackFormatError";
}

// ---------------------------------------------------------------------------
// Text

const WHITESPACE_CONTROLS = /[\t\n\v\f\r\u0085\u2028\u2029]+/g;
const INVISIBLE_CHARS = /[\p{Cc}\p{Cf}]/gu;
const MRKDWN_FORMATTING = /[`*_~]/g;
const BACKTICK_LOOKALIKE = "\u2019";
const MRKDWN_LOOKALIKES: Readonly<Record<string, string>> = {
  "`": BACKTICK_LOOKALIKE,
  "*": "\u2217",
  _: "\uFF3F",
  "~": "\uFF5E",
};
const BROADCAST_MENTION = /@(channel|here|everyone)/gi;

/** Untrusted text on one line, with control and format characters dropped, cut at maxChars. */
function oneLine(value: string, maxChars: number): string {
  const visible = value.replaceAll(WHITESPACE_CONTROLS, " ").replaceAll(INVISIBLE_CHARS, "").trim();
  const chars = [...visible];
  return chars.length > maxChars ? `${chars.slice(0, maxChars).join("")}…` : visible;
}

/**
 * Untrusted text, cut at `maxChars` and kept on one line, that can neither ping nor link in a
 * text object of {@link mrkdwn}:
 * - line breaks and tabs become one space, so the text cannot start a line of its own;
 * - other control and format characters (bidi overrides, zero-width) are dropped;
 * - the text is cut at `maxChars` before escaping;
 * - `&`, `<` and `>` become entities, so `<!channel>` and `<url|label>` neither ping
 *   nor link;
 * - `@channel`, `@here` and `@everyone` get a zero-width space after the `@`.
 */
function inertText(value: string, maxChars: number): string {
  return oneLine(value, maxChars)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll(BROADCAST_MENTION, "@\u200B$1");
}

/**
 * Makes untrusted text inert in Slack mrkdwn: {@link inertText}, and `` ` ``, `*`, `_`
 * and `~` become lookalikes, so the text cannot format itself.
 */
export function escapeMrkdwn(value: string, maxChars = VALUE_MAX_CHARS): string {
  return inertText(value, maxChars).replaceAll(
    MRKDWN_FORMATTING,
    (char) => MRKDWN_LOOKALIKES[char] ?? char,
  );
}

/**
 * Untrusted text as an inline code span: {@link inertText}, and each backtick, which
 * would close the span, becomes a lookalike. Slack does not format the text of a code
 * span, so `_`, `*` and `~` stay as they are: `typing_extensions` reads as it is spelled.
 */
export function codeSpan(value: string, maxChars = VALUE_MAX_CHARS): string {
  return `\`${inertText(value, maxChars).replaceAll("`", BACKTICK_LOOKALIKE)}\``;
}

/**
 * A header block's plain text: one line, cut to fit. Slack shows plain text as it is, so
 * it neither formats, links nor pings, and needs no escaping.
 */
export function header(text: string): Block {
  return {
    type: "header",
    text: { type: "plain_text", text: oneLine(text, MAX_HEADER_CHARS - 1), emoji: true },
  };
}

/**
 * A mrkdwn text object with `verbatim: true`, so that Slack changes none of its plain text: a
 * URL or a channel name stays text, and a mention is not parsed. Formatting and the links
 * written as `<https://url|label>` still render.
 */
export function mrkdwn(text: string): MrkdwnText {
  return { type: "mrkdwn", text, verbatim: true };
}

export function section(text: string): Block {
  return { type: "section", text: mrkdwn(text) };
}

export function plural(count: number, one: string, many: string): string {
  return `${count} ${count === 1 ? one : many}`;
}

/** The lines that fit in one section, at most `maxLines`, then how many were left out. */
export function fitLines(lines: readonly string[], maxLines: number): string {
  const kept: string[] = [];
  let length = 0;
  for (const line of lines.slice(0, maxLines)) {
    if (length + line.length + 1 > SECTION_MAX_CHARS - 40) {
      break;
    }
    kept.push(line);
    length += line.length + 1;
  }
  const left = lines.length - kept.length;
  return left > 0 ? [...kept, `…and ${left} more.`].join("\n") : kept.join("\n");
}

// ---------------------------------------------------------------------------
// Block Kit

/** What ends a text cut to fit Slack's limits. */
export const TRUNCATED = "… (truncated)";

const SURROGATE_HIGH_AT_END = /[\uD800-\uDBFF]$/;
const OPEN_LINK_AT_END = /<[^>]*$/;
const PART_ENTITY_AT_END = /&[a-z]*$/;
const LINK = /^https:\/\/[^\s<>|]+(?:\|[^<>]+)?$/;
const BARE_AMPERSAND = /&(?!(?:amp|lt|gt);)/;
const PINGS = /@(?:channel|here|everyone)/i;

/** The index of the `*` that opens bold text `line` leaves open, or -1. */
function openBoldAt(line: string): number {
  let open = -1;
  let inCode = false;
  let inLink = false;
  for (let index = 0; index < line.length; index += 1) {
    const char = line[index];
    if (char === "<") {
      inLink = true;
    } else if (char === ">") {
      inLink = false;
    } else if (char === "`" && !inLink) {
      inCode = !inCode;
    } else if (char === "*" && !inCode && !inLink) {
      open = open === -1 ? index : -1;
    }
  }
  return open;
}

/**
 * `text` cut to at most `max` characters, ending with {@link TRUNCATED}. It cuts at a
 * line break when that keeps at least half the text; otherwise it backs off out of a
 * link, an entity, a code span, bold text or a surrogate pair, so what is kept renders as
 * it was written.
 */
export function truncate(text: string, max: number): string {
  if (text.length <= max) {
    return text;
  }
  let kept = text.slice(0, max - TRUNCATED.length - 1);
  const lineBreak = kept.lastIndexOf("\n");
  if (lineBreak >= kept.length / 2) {
    return `${kept.slice(0, lineBreak)}\n${TRUNCATED}`;
  }
  kept = kept
    .replace(SURROGATE_HIGH_AT_END, "")
    .replace(OPEN_LINK_AT_END, "")
    .replace(PART_ENTITY_AT_END, "");
  const lineStart = kept.lastIndexOf("\n") + 1;
  const lastLine = kept.slice(lineStart);
  if (lastLine.split("`").length % 2 === 0) {
    kept = kept.slice(0, kept.lastIndexOf("`"));
  }
  const bold = openBoldAt(kept.slice(lineStart));
  if (bold !== -1) {
    kept = kept.slice(0, lineStart + bold);
  }
  return `${kept.trimEnd()}${TRUNCATED}`;
}

type JsonObject = Readonly<Record<string, unknown>>;

function invalid(path: string, problem: string): never {
  throw new SlackFormatError(`The Slack message is not valid Block Kit: ${path} ${problem}.`);
}

function objectAt(value: unknown, path: string, keys: readonly string[]): JsonObject {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    return invalid(path, "is not an object");
  }
  const unknown = Object.keys(value).filter((key) => !keys.includes(key));
  if (unknown.length > 0) {
    invalid(path, `has ${unknown.join(", ")}, which this poster does not send`);
  }
  return value as JsonObject;
}

function listAt(value: unknown, path: string, max: number): readonly unknown[] {
  if (!Array.isArray(value) || value.length === 0) {
    return invalid(path, "is not a list with at least one item");
  }
  if (value.length > max) {
    invalid(path, `has ${value.length} items, and Slack takes at most ${max}`);
  }
  return value;
}

function stringAt(value: unknown, path: string): string {
  if (typeof value !== "string" || value.trim() === "") {
    return invalid(path, "is not text, or is empty");
  }
  return value;
}

/** Checks mrkdwn's control characters. The error never repeats the text: it can be private. */
function checkMrkdwn(text: string, path: string): void {
  const outsideLinks = text.replaceAll(/<([^<>]*)>/g, (_match, inside: string) => {
    if (!LINK.test(inside)) {
      invalid(path, "has a <…> that is not an https link; escape < and > as &lt; and &gt;");
    }
    return "";
  });
  if (/[<>]/.test(outsideLinks)) {
    invalid(path, "has a < or > outside a link; escape it as &lt; or &gt;");
  }
  if (BARE_AMPERSAND.test(text)) {
    invalid(path, "has an & that is not &amp;, &lt; or &gt;; escape it as &amp;");
  }
  if (PINGS.test(text)) {
    invalid(path, "has @channel, @here or @everyone, which pings; use escapeMrkdwn");
  }
}

function mrkdwnAt(value: unknown, path: string, max: number): MrkdwnText {
  const object = objectAt(value, path, ["type", "text", "verbatim"]);
  if (object["type"] !== "mrkdwn") {
    invalid(`${path}.type`, 'is not "mrkdwn"');
  }
  const text = stringAt(object["text"], `${path}.text`);
  checkMrkdwn(text, `${path}.text`);
  if (!("verbatim" in object)) {
    return { type: "mrkdwn", text: truncate(text, max) };
  }
  if (object["verbatim"] !== true) {
    invalid(`${path}.verbatim`, "is not true");
  }
  return { type: "mrkdwn", text: truncate(text, max), verbatim: true };
}

function headerAt(block: JsonObject, path: string): Block {
  const text = objectAt(block["text"], `${path}.text`, ["type", "text", "emoji"]);
  if (text["type"] !== "plain_text") {
    invalid(`${path}.text.type`, 'is not "plain_text"');
  }
  if (text["emoji"] !== true) {
    invalid(`${path}.text.emoji`, "is not true");
  }
  const plain = stringAt(text["text"], `${path}.text.text`);
  if (/[\n\r]/.test(plain)) {
    invalid(`${path}.text.text`, "has a line break; a header is one line");
  }
  return {
    type: "header",
    text: { type: "plain_text", text: truncate(plain, MAX_HEADER_CHARS), emoji: true },
  };
}

function sectionAt(block: JsonObject, path: string): Block {
  const hasText = "text" in block;
  if (hasText === "fields" in block) {
    invalid(path, hasText ? "has both text and fields" : "has neither text nor fields");
  }
  if (hasText) {
    return {
      type: "section",
      text: mrkdwnAt(block["text"], `${path}.text`, MAX_TEXT_OBJECT_CHARS),
    };
  }
  const fields = listAt(block["fields"], `${path}.fields`, MAX_FIELDS);
  return {
    type: "section",
    fields: fields.map((field, index) =>
      mrkdwnAt(field, `${path}.fields[${index}]`, MAX_FIELD_CHARS),
    ),
  };
}

function contextAt(block: JsonObject, path: string): Block {
  const elements = listAt(block["elements"], `${path}.elements`, MAX_CONTEXT_ELEMENTS);
  return {
    type: "context",
    elements: elements.map((element, index) =>
      mrkdwnAt(element, `${path}.elements[${index}]`, MAX_TEXT_OBJECT_CHARS),
    ),
  };
}

function blockAt(value: unknown, path: string): Block {
  const type = objectAt(value, path, ["type", "text", "fields", "elements"])["type"];
  switch (type) {
    case "header": {
      return headerAt(objectAt(value, path, ["type", "text"]), path);
    }
    case "section": {
      return sectionAt(objectAt(value, path, ["type", "text", "fields"]), path);
    }
    case "context": {
      return contextAt(objectAt(value, path, ["type", "elements"]), path);
    }
    default: {
      return invalid(`${path}.type`, "is not header, section or context");
    }
  }
}

/**
 * The payload as this poster sends it: Block Kit that Slack takes from an incoming
 * webhook and renders as written. A text over Slack's limit is cut, ending with
 * {@link TRUNCATED}; anything else Slack would refuse or render wrong (an unknown block
 * or key, too many blocks, fields or elements, an empty text, an unescaped `&`, `<` or
 * `>`, a link that is not https, a ping) throws a {@link SlackFormatError}.
 */
export function validatePayload(payload: unknown): SlackPayload {
  const message = objectAt(payload, "the payload", [
    "text",
    "blocks",
    "unfurl_links",
    "unfurl_media",
  ]);
  const text = stringAt(message["text"], "text");
  checkMrkdwn(text, "text");
  for (const key of ["unfurl_links", "unfurl_media"]) {
    if (message[key] !== false) {
      invalid(key, "is not false, so Slack could add a preview of a link");
    }
  }
  const blocks = listAt(message["blocks"], "blocks", MAX_BLOCKS);
  return {
    text: truncate(text, MAX_FALLBACK_CHARS),
    blocks: blocks.map((block, index) => blockAt(block, `blocks[${index}]`)),
    unfurl_links: false,
    unfurl_media: false,
  };
}

// ---------------------------------------------------------------------------
// The run

export interface RunContext {
  readonly repo: string;
  readonly branch: string;
  readonly sha: string;
  readonly runUrl: string;
  readonly commitUrl: string;
  /** `https://github.com/owner/name`. */
  readonly repoUrl: string;
}

/**
 * The branch, commit and run, as the closing line of every message. `label` names the ref:
 * "Tag" for a run on a pushed tag.
 */
export function contextBlock(context: RunContext, label: "Branch" | "Tag" = "Branch"): Block {
  return {
    type: "context",
    elements: [
      mrkdwn(
        `${label} ${codeSpan(context.branch)} · ` +
          `Commit <${context.commitUrl}|${context.sha.slice(0, 7)}> · ` +
          `<${context.runUrl}|View the run>`,
      ),
    ],
  };
}

export type Env = Readonly<Record<string, string | undefined>>;

export function required(env: Env, name: string): string {
  const value = env[name];
  if (value === undefined || value === "") {
    throw new InputError(`${name} is not set.`);
  }
  return value;
}

export function matching(env: Env, name: string, pattern: RegExp): string {
  const value = required(env, name);
  if (!pattern.test(value)) {
    throw new InputError(`${name} is not in the expected form.`);
  }
  return value;
}

const ENDED: Readonly<Record<JobResult, string>> = {
  success: "passed",
  failure: "failed",
  cancelled: "was cancelled",
  skipped: "did not run",
};

/** How a job or step ended, in words that follow its name: "the audit job failed". */
export function ended(result: JobResult): string {
  return ENDED[result];
}

export function jobResult(env: Env, name: string): JobResult {
  const value = required(env, name);
  const result = JOB_RESULTS.find((known) => known === value);
  if (result === undefined) {
    throw new InputError(`${name} is "${value}", not one of ${JOB_RESULTS.join(", ")}.`);
  }
  return result;
}

/** A step's outcome that a job gave as an output: null when the job gave none. */
export function stepOutcome(env: Env, name: string): JobResult | null {
  const value = env[name] ?? "";
  return value === "" ? null : jobResult(env, name);
}

/** A count a job gave as an output: null when the job did not set it. */
export function optionalCount(env: Env, name: string): number | null {
  const value = env[name] ?? "";
  if (value !== "" && !/^\d+$/.test(value)) {
    throw new InputError(`${name} is not a number.`);
  }
  return value === "" ? null : Number(value);
}

/**
 * The text of the report file whose path the variable `name` holds, or null when there is no
 * such file, as when the job that writes it stopped before it did. The variable must be set.
 */
export async function readReport(env: Env, name: string): Promise<string | null> {
  const path = required(env, name);
  try {
    return await readFile(path, "utf8");
  } catch (error) {
    const code = error instanceof Error && "code" in error ? String(error.code) : "unknown";
    if (code === "ENOENT") {
      return null;
    }
    throw new InputError(`${name} names a file that cannot be read (${code}).`);
  }
}

export function parseHttps(raw: string): URL | null {
  try {
    const url = new URL(raw);
    return url.protocol === "https:" ? url : null;
  } catch {
    return null;
  }
}

/** The run, from the variables the runner sets. */
export function runContext(env: Env): RunContext {
  const server = required(env, "GITHUB_SERVER_URL");
  if (parseHttps(server) === null) {
    throw new InputError("GITHUB_SERVER_URL is not an https URL.");
  }
  const repo = matching(env, "GITHUB_REPOSITORY", /^[\w.-]+\/[\w.-]+$/);
  const runId = matching(env, "GITHUB_RUN_ID", /^\d+$/);
  const sha = matching(env, "GITHUB_SHA", /^[0-9a-f]{40}$/);
  const branch = required(env, "GITHUB_REF_NAME");
  const repoUrl = `${server.replace(/\/+$/, "")}/${repo}`;
  return {
    repo,
    branch,
    sha,
    repoUrl,
    runUrl: `${repoUrl}/actions/runs/${runId}`,
    commitUrl: `${repoUrl}/commit/${sha}`,
  };
}

// ---------------------------------------------------------------------------
// Posting

/**
 * Only `https://hooks.slack.com/services/...` whose path is letters, digits, `_`, `-` and `/`:
 * no user, password, port, query or fragment, so a misconfigured secret cannot send the message
 * anywhere else. The last step of each job that posts takes the same form.
 */
export function parseWebhookUrl(raw: string): URL | null {
  return SLACK_WEBHOOK.test(raw) ? new URL(raw) : null;
}

export type Fetch = (url: URL, init: RequestInit) => Promise<Response>;

export interface PostOptions {
  readonly fetch: Fetch;
  readonly sleep: (ms: number) => Promise<void>;
  /** The secret that holds the webhook, which an error tells the reader to check. */
  readonly secretName: string;
  readonly timeoutMs?: number;
}

async function slackErrorCode(response: Response): Promise<string | null> {
  try {
    const body = (await response.text()).trim();
    return SLACK_ERROR_CODE.test(body) ? body : null;
  } catch {
    return null;
  }
}

/** The error's name and code only: an error's message or cause can hold the URL. */
function describeError(error: unknown): string {
  if (!(error instanceof Error)) {
    return typeof error;
  }
  const cause: unknown = error.cause;
  const code =
    typeof cause === "object" && cause !== null && "code" in cause && typeof cause.code === "string"
      ? cause.code
      : null;
  return code === null ? error.name : `${error.name} (${code})`;
}

/** What to do about a refusal that another attempt would not change. */
function refusalAdvice(status: number, code: string | null, secretName: string): string {
  if (WEBHOOK_REFUSAL_STATUSES.has(status) || code === WEBHOOK_REFUSAL_CODE) {
    return `Check the ${secretName} secret.`;
  }
  return "Slack refused the message itself: teach validatePayload in slack.ts the rule it broke.";
}

/** A 429's Retry-After in seconds, as milliseconds up to the cap; null for any other form. */
function retryAfterMs(response: Response): number | null {
  const value = response.headers.get("retry-after")?.trim() ?? "";
  return /^\d+$/.test(value) ? Math.min(Number(value) * 1000, SLACK_MAX_RETRY_AFTER_MS) : null;
}

/**
 * Posts the payload, once {@link validatePayload} has checked it and cut any text over
 * Slack's limits. A 429, a 5xx, a network error and a timeout are tried again, up
 * to three attempts, waiting 2 s then 4 s, or as long as a 429's Retry-After asks (up to
 * 30 s); any other answer that is not 2xx fails at once, naming the secret when the answer
 * points at the webhook, and the message otherwise. Slack may have taken a post it answered too
 * late, so a timeout's retry can post the message twice.
 */
export async function postToSlack(
  webhook: URL,
  payload: SlackPayload,
  options: PostOptions,
): Promise<void> {
  const body = JSON.stringify(validatePayload(payload));
  const timeoutMs = options.timeoutMs ?? SLACK_TIMEOUT_MS;
  let failure = "";
  let delayMs = SLACK_RETRY_DELAY_MS;
  for (let attempt = 1; attempt <= SLACK_ATTEMPTS; attempt += 1) {
    if (attempt > 1) {
      await options.sleep(delayMs);
    }
    delayMs = SLACK_RETRY_DELAY_MS * attempt;
    let response: Response;
    try {
      response = await options.fetch(webhook, {
        method: "POST",
        // The payload must not leave hooks.slack.com.
        redirect: "error",
        signal: AbortSignal.timeout(timeoutMs),
        headers: { "Content-Type": "application/json" },
        body,
      });
    } catch (error) {
      failure =
        error instanceof Error && error.name === "TimeoutError"
          ? `Slack did not answer within ${timeoutMs / 1000} s`
          : `the request to Slack failed: ${describeError(error)}`;
      continue;
    }
    if (response.ok) {
      return;
    }
    const code = await slackErrorCode(response);
    failure = `Slack answered ${response.status}${code === null ? "" : ` (${code})`}`;
    if (response.status === 429) {
      delayMs = retryAfterMs(response) ?? delayMs;
    } else if (response.status < 500) {
      throw new SlackPostError(
        `${failure}. ${refusalAdvice(response.status, code, options.secretName)}`,
      );
    }
  }
  throw new SlackPostError(`${failure}, after ${SLACK_ATTEMPTS} attempts.`);
}

// ---------------------------------------------------------------------------
// The step

export interface Io {
  readonly env: Env;
  readonly fetch: Fetch;
  readonly sleep: (ms: number) => Promise<void>;
  readonly log: (line: string) => void;
}

/** A workflow command's data, with the characters that would end it escaped. */
export function annotation(
  kind: "error" | "warning" | "notice",
  title: string,
  message: string,
): string {
  const data = message.replaceAll("%", "%25").replaceAll("\r", "%0D").replaceAll("\n", "%0A");
  return `::${kind} title=${title}::${data}`;
}

/** What a script asks {@link runStep} to post. */
export interface Message {
  readonly payload: SlackPayload;
  /** What the message is, for the log: `the weekly notice`. */
  readonly what: string;
  /** The secret that holds the webhook, read from the environment under the same name. */
  readonly secretName: string;
  /** The warning when the secret is not set: what was not posted, and how to see it. */
  readonly notConfigured: string;
}

/** The repository whose runs must post: without the webhook there, the step fails. */
export const UPSTREAM_REPOSITORY = "permitio/permit-golang";

/**
 * Whether a run may skip the post when the secret is not set: a fork's run, or a pull
 * request's, which GitHub gives no secrets when it comes from a fork.
 */
function maySkipWithoutWebhook(env: Env): boolean {
  return (
    env["GITHUB_REPOSITORY"] !== UPSTREAM_REPOSITORY ||
    (env["GITHUB_EVENT_NAME"] ?? "").startsWith("pull_request")
  );
}

/**
 * Builds a message and posts it; returns the step's exit code. 0: posted, nothing to post,
 * or no webhook on a fork or a pull request (a notice); 1: Slack did not take it, the
 * secret is not a Slack webhook, or it is not set on a run of {@link UPSTREAM_REPOSITORY};
 * 2: an input is missing or invalid, or the message is not valid Block Kit.
 */
export async function runStep(
  io: Io,
  build: () => Promise<Message | { readonly nothing: string }>,
): Promise<number> {
  const { env, log } = io;
  try {
    const message = await build();
    if ("nothing" in message) {
      log(message.nothing);
      return 0;
    }
    const rawWebhook = env[message.secretName]?.trim() ?? "";
    if (rawWebhook === "") {
      if (maySkipWithoutWebhook(env)) {
        log(annotation("notice", "Slack not configured", message.notConfigured));
        return 0;
      }
      log(annotation("error", "Slack not configured", message.notConfigured));
      return 1;
    }
    const webhook = parseWebhookUrl(rawWebhook);
    if (webhook === null) {
      log(
        annotation(
          "error",
          "Slack post failed",
          `${message.secretName} is not an https://hooks.slack.com/services/ URL. ` +
            "Set it to the channel's incoming webhook.",
        ),
      );
      return 1;
    }
    await postToSlack(webhook, message.payload, {
      fetch: io.fetch,
      sleep: io.sleep,
      secretName: message.secretName,
    });
    log(`Posted ${message.what} to Slack.`);
    return 0;
  } catch (error) {
    if (error instanceof InputError || error instanceof SlackFormatError) {
      log(annotation("error", "Slack message not built", error.message));
      return 2;
    }
    if (error instanceof SlackPostError) {
      log(annotation("error", "Slack post failed", error.message));
      return 1;
    }
    throw error;
  }
}

/** The I/O a script runs with in a workflow step. */
export function processIo(): Io {
  return {
    env: process.env,
    fetch: (url, init) => fetch(url, init),
    sleep: (ms) =>
      new Promise((resolve) => {
        setTimeout(resolve, ms);
      }),
    log: (line) => console.log(line),
  };
}

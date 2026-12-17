// What the tests of the Slack scripts and slack-previews.ts share: the runner's variables,
// a webhook, an Io that records what a script logs and posts, and a run of a script with it.
import assert from "node:assert/strict";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

import type { Fetch, Io, SlackPayload } from "./slack.ts";

export const WEBHOOK = "https://hooks.slack.com/services/T000/B000/planted";

export const RUNNER_ENV = {
  GITHUB_SERVER_URL: "https://github.com",
  GITHUB_REPOSITORY: "permitio/permit-golang",
  GITHUB_RUN_ID: "42",
  GITHUB_SHA: "0123456789abcdef0123456789abcdef01234567",
  GITHUB_REF_NAME: "master",
};

export interface Recorded {
  readonly calls: { url: string; init: RequestInit }[];
  readonly sleeps: number[];
  readonly lines: string[];
}

/** An Io whose fetch answers each call with the next of `answers`, and records it all. */
export function recordingIo(
  env: Readonly<Record<string, string>>,
  answers: readonly (Response | Error)[] = [new Response("ok")],
): { io: Io; recorded: Recorded } {
  const recorded: Recorded = { calls: [], sleeps: [], lines: [] };
  let next = 0;
  const fetch: Fetch = async (url, init) => {
    recorded.calls.push({ url: url.href, init });
    const answer = answers[Math.min(next, answers.length - 1)];
    next += 1;
    if (answer instanceof Error) {
      throw answer;
    }
    return answer ?? new Response("ok");
  };
  return {
    io: {
      env,
      fetch,
      sleep: async (ms) => {
        recorded.sleeps.push(ms);
      },
      log: (line) => {
        recorded.lines.push(line);
      },
    },
    recorded,
  };
}

/** The JSON body of each post `recorded` saw. */
export function posted(recorded: Recorded): SlackPayload[] {
  return recorded.calls.map((call) => JSON.parse(String(call.init.body)) as SlackPayload);
}

/** What a step exited with, logged and posted, and the webhooks it posted to. */
export interface StepRun {
  readonly status: number;
  readonly lines: readonly string[];
  readonly payloads: readonly SlackPayload[];
  readonly urls: readonly string[];
}

export interface StepInput {
  /** Files the step reads: the variable that names each one, and what it holds. */
  readonly files?: Readonly<Record<string, string>> | undefined;
  /** What Slack answers each post; it takes it when this is not set. */
  readonly answers?: readonly (Response | Error)[] | undefined;
}

/** Runs a script's `main` as a step with `env`, its files written to a directory of its own. */
export async function runMain(
  main: (io: Io) => Promise<number>,
  env: Readonly<Record<string, string>>,
  { files = {}, answers }: StepInput = {},
): Promise<StepRun> {
  const dir = await mkdtemp(join(tmpdir(), "slack-step-"));
  try {
    const paths: Record<string, string> = {};
    for (const [name, content] of Object.entries(files)) {
      const path = join(dir, name);
      await writeFile(path, content);
      paths[name] = path;
    }
    const { io, recorded } = recordingIo({ ...env, ...paths }, answers);
    const status = await main(io);
    return {
      status,
      lines: recorded.lines,
      payloads: posted(recorded),
      urls: recorded.calls.map((call) => call.url),
    };
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
}

/** The text of each block, field and element of the payload, in order. */
export function blockTexts(payload: SlackPayload): string[] {
  return payload.blocks.flatMap((block) => {
    if (block.type === "context") {
      return block.elements.map((element) => element.text);
    }
    return "fields" in block ? block.fields.map((field) => field.text) : [block.text.text];
  });
}

/**
 * What the one message of a step that passed says: the notification's text, then each text of
 * its blocks but the closing line, which slack-format.test.ts checks in every message.
 */
export function said(run: StepRun): string[] {
  assert.equal(run.status, 0, run.lines.join("\n"));
  const [payload] = run.payloads;
  assert.ok(payload !== undefined && run.payloads.length === 1, run.lines.join("\n"));
  return [payload.text, ...blockTexts(payload).slice(0, -1)];
}

/** Fails unless the step passed and posted nothing, logging `line`. */
export function assertNothingPosted(run: StepRun, line: string): void {
  assert.deepEqual(run, { status: 0, lines: [line], payloads: [], urls: [] });
}

/** Fails unless the step exited 2 for its input `name`, naming it, and posted nothing. */
export function assertRefused(run: StepRun, name: string): void {
  assert.equal(run.status, 2, run.lines.join("\n"));
  assert.match(run.lines[0] ?? "", new RegExp(`^::error title=Slack message not built::${name} `));
  assert.deepEqual(run.payloads, []);
}

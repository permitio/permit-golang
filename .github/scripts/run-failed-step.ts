// Runs a workflow's "Post that the run failed" step, the last step of each job that posts to
// Slack, the way GitHub runs it: its bash, read from the workflow with yq, under
// `bash --noprofile --norc -eo pipefail`, with its env's `${{ }}` expressions filled in
// from the Io's environment and a stand-in `curl` that keeps the payload instead of
// sending it. The payload then goes through the Io's fetch, so the tests and
// slack-previews.ts see it as they see a Slack script's post.
//
// That step is bash so that it needs nothing from the checkout; this is how its message is
// checked against validatePayload and shown in the previews. It needs bash, jq and yq
// (mikefarah v4) on PATH, as GitHub's ubuntu-24.04 runners have them.

import { execFile } from "node:child_process";
import { mkdir, mkdtemp, readdir, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { promisify } from "node:util";

import type { Io } from "./slack.ts";

const run = promisify(execFile);

const WORKFLOWS = join(import.meta.dirname, "..", "workflows");
export const RUN_FAILED_STEP = "Post that the run failed";

/**
 * Each expression the step's env uses, and the variable that holds its value: the one the
 * job's Slack script reads for the same value, or the runner's.
 */
const EXPRESSIONS: Readonly<Record<string, string>> = {
  "github.repository": "GITHUB_REPOSITORY",
  "github.ref_name": "GITHUB_REF_NAME",
  "github.event.pull_request.number": "PR_NUMBER",
  "inputs.version": "TAG",
  "needs.ci.result": "CI_RESULT",
  "needs.mutation-weekly.result": "MUTATION_RESULT",
  "needs.spec-drift.result": "SPEC_DRIFT_RESULT",
  "needs.security-scan.result": "SCAN_RESULT",
  "needs.draft.result": "DRAFT_RESULT",
  "needs.verify.result": "VERIFY_RESULT",
  "needs.watchdog.result": "WATCHDOG_RESULT",
  "needs.history.result": "HISTORY_RESULT",
  "needs.sweep.result": "SWEEP_RESULT",
  "secrets.PERMITIO_RND_SLACK_WEBHOOK_URL": "PERMITIO_RND_SLACK_WEBHOOK_URL",
  "secrets.PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL":
    "PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL",
  "secrets.PERMITIO_SUPPORT_GITHUB_SLACK_WEBHOOK_URL": "PERMITIO_SUPPORT_GITHUB_SLACK_WEBHOOK_URL",
};

// What the step reads from the runner, beside its own env.
const RUNNER_VARIABLES = [
  "GITHUB_SERVER_URL",
  "GITHUB_REPOSITORY",
  "GITHUB_RUN_ID",
  "GITHUB_EVENT_NAME",
] as const;

// Keeps its arguments, the file --data-binary names and the --config it reads, which gives the
// URL, in CAPTURE_DIR, and exits with CURL_EXIT, 0 when it is not set, so a test can have curl
// fail.
const FAKE_CURL = `#!/usr/bin/env bash
set -euo pipefail
printf '%s\\0' "$@" >"\${CAPTURE_DIR}/argv"
previous=""
for arg in "$@"; do
  case \${previous} in
    --data-binary) cp "\${arg#@}" "\${CAPTURE_DIR}/payload.json" ;;
    --config) cat "\${arg}" >"\${CAPTURE_DIR}/config" ;;
  esac
  previous=\${arg}
done
exit "\${CURL_EXIT:-0}"
`;
// The one line of the config that the step gives curl: its URL, with no quote or backslash.
const URL_CONFIG = /^url = "([^"\\]+)"\n$/;

interface Step {
  readonly run: string;
  readonly env: Readonly<Record<string, string>>;
}

/** A job that posts to Slack: its workflow's file in .github/workflows, and its id. */
export interface PostingJob {
  readonly file: string;
  readonly job: string;
}

/** What {@link jobsWithStep} reads of a workflow's step. */
export interface WorkflowStep {
  readonly name?: string;
  readonly run?: string;
}

/** Each job of the workflows that has a step that `matches`. */
export async function jobsWithStep(
  matches: (step: WorkflowStep) => boolean,
): Promise<PostingJob[]> {
  const found: PostingJob[] = [];
  for (const file of (await readdir(WORKFLOWS)).filter((name) => name.endsWith(".yml"))) {
    const { stdout } = await run("yq", ["-o=json", ".jobs", join(WORKFLOWS, file)]);
    const jobs = JSON.parse(stdout) as Record<string, { steps?: readonly WorkflowStep[] }>;
    for (const [job, { steps }] of Object.entries(jobs)) {
      if (steps?.some(matches) === true) {
        found.push({ file, job });
      }
    }
  }
  return found;
}

async function readStep({ file, job }: PostingJob): Promise<Step> {
  const path = join(WORKFLOWS, file);
  const query = `.jobs["${job}"].steps[] | select(.name == "${RUN_FAILED_STEP}")`;
  const { stdout } = await run("yq", ["-o=json", query, path]);
  if (stdout.trim() === "") {
    throw new Error(`${file} has no step named "${RUN_FAILED_STEP}" in job ${job}.`);
  }
  return JSON.parse(stdout) as Step;
}

/**
 * `value` with each `${{ expression }}` in it as GitHub fills it in, from the variable
 * {@link EXPRESSIONS} lists for it in `env`. Throws on an expression it does not list.
 */
export function fillExpressions(value: string, env: Io["env"], workflowFile: string): string {
  return value.replaceAll(/\$\{\{\s*([\w.-]+)\s*\}\}/g, (_match, expression: string) => {
    const variable = EXPRESSIONS[expression];
    if (variable === undefined) {
      throw new Error(
        `${workflowFile}: "${RUN_FAILED_STEP}" uses \${{ ${expression} }}, which ` +
          "run-failed-step.ts does not fill in; add it to EXPRESSIONS.",
      );
    }
    return env[variable] ?? "";
  });
}

interface BashRun {
  readonly code: number;
  readonly stdout: string;
  readonly stderr: string;
}

/** What a bash run that exited non-zero left; rethrows when bash did not run at all. */
function failedRun(error: unknown): BashRun {
  if (typeof error === "object" && error !== null && "code" in error) {
    const { code } = error;
    const stdout = "stdout" in error ? error.stdout : "";
    const stderr = "stderr" in error ? error.stderr : "";
    if (typeof code === "number" && typeof stdout === "string" && typeof stderr === "string") {
      return { code, stdout, stderr };
    }
  }
  throw error;
}

/** The file's text, or null when there is no such file. */
async function readIfThere(path: string): Promise<string | null> {
  try {
    return await readFile(path, "utf8");
  } catch (error) {
    if (error instanceof Error && "code" in error && error.code === "ENOENT") {
      return null;
    }
    throw error;
  }
}

/**
 * The URL that the step gave the stand-in curl in its --config. Throws when there is none, or
 * when the URL is on curl's command line too, which every process on the runner can read.
 */
async function curlUrl(dir: string, workflowFile: string): Promise<URL> {
  const config = (await readIfThere(join(dir, "config"))) ?? "";
  const url = URL_CONFIG.exec(config)?.[1];
  if (url === undefined) {
    throw new Error(
      `${workflowFile}: "${RUN_FAILED_STEP}" gives curl no --config with the URL alone.`,
    );
  }
  if ((await readFile(join(dir, "argv"), "utf8")).includes(url)) {
    throw new Error(
      `${workflowFile}: "${RUN_FAILED_STEP}" puts the webhook on curl's command line.`,
    );
  }
  return new URL(url);
}

/**
 * A main(io) that runs the "Post that the run failed" step of `posting`, a job that posts to
 * Slack. It logs each line the step prints, posts what the step's curl was given through
 * `io.fetch`, and returns the step's exit code. The stand-in curl takes every post, so a
 * Slack that refuses one is an error here rather than a step that fails.
 */
export function runFailedStep(posting: PostingJob): (io: Io) => Promise<number> {
  const workflowFile = posting.file;
  return async (io) => {
    const step = await readStep(posting);
    const dir = await mkdtemp(join(tmpdir(), "run-failed-step-"));
    try {
      const bin = join(dir, "bin");
      await mkdir(bin);
      await writeFile(join(bin, "curl"), FAKE_CURL, { mode: 0o755 });
      const script = join(dir, "step.sh");
      await writeFile(script, step.run);
      const env: Record<string, string> = {
        PATH: `${bin}:${process.env["PATH"] ?? ""}`,
        RUNNER_TEMP: dir,
        CAPTURE_DIR: dir,
        CURL_EXIT: io.env["CURL_EXIT"] ?? "0",
      };
      for (const name of RUNNER_VARIABLES) {
        env[name] = io.env[name] ?? "";
      }
      for (const [name, value] of Object.entries(step.env)) {
        env[name] = fillExpressions(value, io.env, workflowFile);
      }
      let result: BashRun;
      try {
        const bash = ["--noprofile", "--norc", "-eo", "pipefail", script];
        result = { code: 0, ...(await run("bash", bash, { env, cwd: dir })) };
      } catch (error) {
        result = failedRun(error);
      }
      for (const line of `${result.stdout}${result.stderr}`.split("\n")) {
        if (line !== "") {
          io.log(line);
        }
      }
      const body = await readIfThere(join(dir, "payload.json"));
      if (body !== null) {
        const url = await curlUrl(dir, workflowFile);
        const answer = await io.fetch(url, { method: "POST", body });
        if (!answer.ok) {
          throw new Error(
            `Slack answered ${answer.status}, but the stand-in curl of ${workflowFile}'s ` +
              `"${RUN_FAILED_STEP}" takes every post, so the step cannot show it.`,
          );
        }
      }
      return result.code;
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  };
}

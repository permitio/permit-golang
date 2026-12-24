package scripts

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const (
	// slackNotify is the action that posts every message to Slack.
	slackNotify = "permitio/actions/slack-notify@"
	// notPostedStep is the name of the last step of a job that posts to Slack.
	notPostedStep = "Post that the message was not posted"
)

// curlStub is a stand-in for curl: it writes its arguments, the file that --config names and its
// input to the directory STUB_DIR, and exits with STUB_EXIT.
const curlStub = `#!/bin/sh
printf '%s\n' "$*" >"$STUB_DIR/args"
while [ $# -gt 0 ]; do
	[ "$1" != --config ] || cat "$2" >"$STUB_DIR/config"
	shift
done
cat >"$STUB_DIR/body"
exit "$STUB_EXIT"
`

// needsList is the needs: of a job, one name or a list.
type needsList []string

func (n *needsList) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		*n = needsList{value.Value}
		return nil
	}
	return value.Decode((*[]string)(n))
}

// slackWorkflow is what these tests read of a workflow.
type slackWorkflow struct {
	On struct {
		Call struct {
			Outputs map[string]any `yaml:"outputs"`
		} `yaml:"workflow_call"` //nolint:tagliatelle // GitHub's name.
	} `yaml:"on"`
	Jobs map[string]slackWorkflowJob `yaml:"jobs"`
}

type slackWorkflowJob struct {
	Uses     string            `yaml:"uses"`
	Needs    needsList         `yaml:"needs"`
	Outputs  map[string]string `yaml:"outputs"`
	Strategy struct {
		Matrix struct {
			Module []string `yaml:"module"`
		} `yaml:"matrix"`
	} `yaml:"strategy"`
	Steps []slackWorkflowStep `yaml:"steps"`
}

type slackWorkflowStep struct {
	ID    string            `yaml:"id"`
	Name  string            `yaml:"name"`
	Uses  string            `yaml:"uses"`
	Run   string            `yaml:"run"`
	Shell string            `yaml:"shell"`
	Env   map[string]string `yaml:"env"`
	With  map[string]string `yaml:"with"`
}

// readSlackWorkflows returns the workflows of the repository by the name of their file.
func readSlackWorkflows(t *testing.T) map[string]slackWorkflow {
	t.Helper()
	paths, err := filepath.Glob(repositoryFile(".github/workflows/*.yml"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("found no workflow (%v)", err)
	}
	workflows := map[string]slackWorkflow{}
	for _, path := range paths {
		var workflow slackWorkflow
		if err := yaml.Unmarshal([]byte(readFile(t, path)), &workflow); err != nil {
			t.Fatalf("%s: %v", filepath.Base(path), err)
		}
		workflows[filepath.Base(path)] = workflow
	}
	return workflows
}

// fillExpressions replaces each expression in text with its value, and fails the test on one that
// has none.
func fillExpressions(t *testing.T, text string, values map[string]string) string {
	t.Helper()
	expression := regexp.MustCompile(`\$\{\{ (.*?) \}\}`)
	return expression.ReplaceAllStringFunc(text, func(match string) string {
		name := expression.FindStringSubmatch(match)[1]
		value, ok := values[name]
		if !ok {
			t.Errorf("%q reads %s, which this test does not know", text, name)
		}
		return value
	})
}

// TestNotPostedSteps runs the last step of every job that posts to Slack, which posts when the
// action did not start: it names the run, the job whose result the message gives and that result,
// and links the run, in the channel of the job's message. The webhook is in no argument of curl and
// in no output, and the step fails when curl does.
func TestNotPostedSteps(t *testing.T) {
	t.Parallel()
	const (
		rnd      = "PERMITIO_RND_SLACK_WEBHOOK_URL"
		security = "PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL"
		webhook  = "https://hooks.slack.com/services/T000/B000/"
		link     = " <https://github.com/permitio/permit-golang/actions/runs/42|View the run>"
	)
	type message struct{ secret, needed, text string }
	messages := map[string]message{
		"ci.yml notify-gate-failure": {
			rnd, "ci", ":rotating_light: CI alert: the CI run of permitio/permit-golang could " +
				"not post its result. The CI job ended with cancelled.",
		},
		"gitleaks-history.yml notify": {
			security, "history", ":rotating_light: Security alert: the scan of the history of " +
				"permitio/permit-golang could not post its result. The history job ended with " +
				"cancelled.",
		},
		"release.yml notify": {
			rnd, "publish", ":x: Release alert: the release workflow of permitio/permit-golang " +
				"could not post its result. The publish job ended with cancelled.",
		},
		"scheduled.yml mutation-weekly-notify": {
			rnd, "mutation-weekly", ":rotating_light: Weekly mutation alert: the mutation run of " +
				"permitio/permit-golang could not post its result. The mutation (weekly) job " +
				"ended with cancelled.",
		},
		"scheduled.yml security-notify": {
			security, "security-scan", ":rotating_light: Security alert: the security scan of " +
				"permitio/permit-golang could not post its result. The security-scan job ended " +
				"with cancelled.",
		},
		"scheduled.yml spec-drift-notify": {
			rnd, "spec-drift", ":rotating_light: Spec drift alert: the weekly spec drift check " +
				"of permitio/permit-golang could not post its result. The spec-drift job ended " +
				"with cancelled.",
		},
		"scratch-env-sweep.yml notify": {
			rnd, "sweep", ":rotating_light: Sweep alert: the scratch environment sweep of " +
				"permitio/permit-golang could not post its result. The sweep job ended with " +
				"cancelled.",
		},
		"tag-watchdog.yml notify": {
			security, "watchdog", ":rotating_light: Security alert: the tag watchdog of " +
				"permitio/permit-golang could not post its result. The watchdog job ended with " +
				"cancelled.",
		},
	}
	steps := map[string]slackWorkflowStep{}
	for file, workflow := range readSlackWorkflows(t) {
		for id, job := range workflow.Jobs {
			for _, step := range job.Steps {
				if step.Name == notPostedStep {
					steps[file+" "+id] = step
				}
			}
		}
	}
	names := slices.Sorted(maps.Keys(messages))
	if got := slices.Sorted(maps.Keys(steps)); !slices.Equal(got, names) {
		t.Fatalf("the jobs with the step %q are %q, want %q", notPostedStep, got, names)
	}
	curl := writeStub(t, "curl", curlStub)
	for _, name := range names {
		for _, exit := range []string{"0", "22"} {
			t.Run(name+", curl exits "+exit, func(t *testing.T) {
				t.Parallel()
				step, want := steps[name], messages[name]
				values := map[string]string{
					"github.repository": "permitio/permit-golang", "github.run_id": "42",
					"github.server_url":                "https://github.com",
					"needs." + want.needed + ".result": "cancelled",
					"secrets." + want.secret:           webhook + want.secret,
				}
				root := t.TempDir()
				env := map[string]string{
					"PATH": pathWith(filepath.Dir(curl)), "STUB_DIR": root, "STUB_EXIT": exit,
				}
				for key, value := range step.Env {
					env[key] = fillExpressions(t, value, values)
				}
				writeFiles(t, root, map[string]string{"step.sh": step.Run})
				if step.Shell != "bash" {
					t.Errorf("the step runs with the shell %q, want bash", step.Shell)
				}

				// These are the options that GitHub gives the shell bash.
				result := runScript(t, root, environ(env), "bash", "--noprofile", "--norc", "-eo",
					"pipefail", "step.sh")

				if failed := result.exit != 0; failed != (exit != "0") {
					t.Errorf("exit = %d when curl exits %s", result.exit, exit)
				}
				if printed := result.stdout + result.stderr; printed != "" {
					t.Errorf("the step printed %q", printed)
				}
				var body map[string]string
				if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "body"))),
					&body); err != nil {
					t.Fatalf("curl posts no JSON: %v", err)
				}
				if text := want.text + link; len(body) != 1 || body["text"] != text {
					t.Errorf("curl posts %q, want the text %q alone", body, text)
				}
				config := readFile(t, filepath.Join(root, "config"))
				if url := "url = \"" + webhook + want.secret + "\"\n"; config != url {
					t.Errorf("curl reads the config %q, want %q", config, url)
				}
				args := readFile(t, filepath.Join(root, "args"))
				if strings.Contains(args, webhook) || !strings.Contains(args, "--fail ") {
					t.Errorf("curl gets the arguments %q", args)
				}
			})
		}
	}
}

// messageConfig is what these tests read of the config of a message.
type messageConfig struct {
	MaxAgeHours string `json:"max-age-hours"` //nolint:tagliatelle // The action's name.
	Parts       []struct {
		Job  string `json:"job"`
		Step string `json:"step"`
	} `json:"parts"`
}

// TestSlackMessageConfigs checks the config of each message that a workflow posts to Slack, which
// neither actionlint nor cicheck reads: it is JSON, the jobs and steps that it names are jobs that
// the message's job needs and steps of that job, and a job that it reads an output of has it.
func TestSlackMessageConfigs(t *testing.T) {
	t.Parallel()
	workflows := readSlackWorkflows(t)
	expression := regexp.MustCompile(`(?s)\$\{\{.*?\}\}`)
	placeholder := regexp.MustCompile(`\{(needs|steps)\.([\w-]+)\.([\w-]+)(?:\.([\w-]+))?\}`)
	messages := 0
	for file, workflow := range workflows {
		for id, job := range workflow.Jobs {
			var stepIDs []string
			for _, step := range job.Steps {
				if step.ID != "" {
					stepIDs = append(stepIDs, step.ID)
				}
			}
			for _, step := range job.Steps {
				if !strings.HasPrefix(step.Uses, slackNotify) {
					continue
				}
				messages++
				at, text := file+", job "+id, step.With["config"]
				var config messageConfig
				if err := json.Unmarshal([]byte(expression.ReplaceAllString(text, "x")),
					&config); err != nil {
					t.Errorf("%s: the config is not JSON: %v", at, err)
				}
				for _, part := range config.Parts {
					if part.Job != "" && !slices.Contains(job.Needs, part.Job) ||
						part.Step != "" && !slices.Contains(stepIDs, part.Step) {
						t.Errorf("%s: a part names the job %q and the step %q; the job needs %q "+
							"and has the steps %q", at, part.Job, part.Step, job.Needs, stepIDs)
					}
				}
				for _, m := range placeholder.FindAllStringSubmatch(text, -1) {
					switch {
					case m[1] == "steps":
						if !slices.Contains(stepIDs, m[2]) {
							t.Errorf("%s: %s names no step of the job", at, m[0])
						}
					case !slices.Contains(job.Needs, m[2]):
						t.Errorf("%s: %s names no job that the job needs", at, m[0])
					case m[3] == "outputs" && !hasOutput(workflows, workflow.Jobs[m[2]], m[4]):
						t.Errorf("%s: %s names no output of the job", at, m[0])
					}
				}
			}
		}
	}
	if messages == 0 {
		t.Error("no workflow posts to Slack")
	}
}

// hasOutput reports whether a job, or the workflow that it calls, sets the output name.
func hasOutput(workflows map[string]slackWorkflow, job slackWorkflowJob, name string) bool {
	if file, ok := strings.CutPrefix(job.Uses, "./.github/workflows/"); ok {
		_, set := workflows[file].On.Call.Outputs[name]
		return set
	}
	_, set := job.Outputs[name]
	return set
}

// TestSlackMessageFacts checks what the messages say against what the workflows do: the message of
// the mutation tests has a line for each module that a job tests, and that of the sweep names the
// age that the sweep passes to scratchenvs.
func TestSlackMessageFacts(t *testing.T) {
	t.Parallel()
	workflows := readSlackWorkflows(t)
	_, script := workflowStep(t, "scheduled.yml", "mutation-weekly-notify", "mutation-result.sh")
	_, modules, _ := strings.Cut(script, `mutation.json" `)
	if want := workflows["scheduled.yml"].Jobs["mutation-weekly"].Strategy.Matrix.Module; len(
		want) == 0 || !slices.Equal(strings.Fields(modules), want) {
		t.Errorf("mutation-result.sh gets the modules %q, and mutation-weekly tests %q", modules,
			want)
	}

	_, sweep := workflowStep(t, "scratch-env-sweep.yml", "sweep", "-older-than-hours")
	hours := regexp.MustCompile(`-older-than-hours (\d+)`).FindStringSubmatch(sweep)
	for _, step := range workflows["scratch-env-sweep.yml"].Jobs["notify"].Steps {
		if !strings.HasPrefix(step.Uses, slackNotify) {
			continue
		}
		var config messageConfig
		if err := json.Unmarshal([]byte(step.With["config"]), &config); err != nil {
			t.Fatal(err)
		}
		if hours == nil || config.MaxAgeHours != hours[1] {
			t.Errorf("the message says %q hours, and the sweep passes %q", config.MaxAgeHours,
				hours)
		}
	}
}

// TestSlackMessageLinks checks that each heading of CONTRIBUTING.md that a workflow links to, in
// a message or a comment, is there.
func TestSlackMessageLinks(t *testing.T) {
	t.Parallel()
	anchors := map[string]bool{}
	dropped := regexp.MustCompile(`[^\w\- ]`)
	for _, heading := range regexp.MustCompile(`(?m)^#+ (.+)$`).FindAllStringSubmatch(
		readFile(t, repositoryFile("CONTRIBUTING.md")), -1) {
		// This is how GitHub names the anchor of a heading.
		anchor := dropped.ReplaceAllString(strings.ToLower(strings.TrimSpace(heading[1])), "")
		anchors[strings.ReplaceAll(anchor, " ", "-")] = true
	}
	paths, err := filepath.Glob(repositoryFile(".github/workflows/*.yml"))
	if err != nil {
		t.Fatal(err)
	}
	links := 0
	for _, path := range paths {
		for _, m := range regexp.MustCompile(`CONTRIBUTING\.md#([\w-]+)`).FindAllStringSubmatch(
			readFile(t, path), -1) {
			links++
			if !anchors[m[1]] {
				t.Errorf("%s links to %s, which CONTRIBUTING.md does not have", filepath.Base(path),
					m[0])
			}
		}
	}
	if links == 0 {
		t.Error("no workflow links to a heading of CONTRIBUTING.md")
	}
}

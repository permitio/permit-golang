package main

import (
	"strings"
	"testing"
)

const (
	outsideScript = ".github/scripts/outside-prs-slack.ts"
	accessScript  = ".github/scripts/pr-author-permission.sh"
	// outsidePost is the line of outside-prs.yml that runs outsideScript.
	outsidePost = "          node " + outsideScript + "\n"
	// noCredentials is the last line of the checkout's inputs.
	noCredentials = "          persist-credentials: false\n"
	// jobX is a job x that runs wrapScript.
	jobX = "  x:\n    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n    steps:\n" +
		"      - run: " + wrapScript + "\n"
)

// withOutsidePRs returns the changes that add outside-prs.yml as outsidePRsList holds it, with its
// actions pinned and a last step that only prints, and its scripts, followed by changes.
func withOutsidePRs(changes ...change) []change {
	workflow := strings.NewReplacer(
		"actions/checkout\n", "actions/checkout@"+checkoutSHA+"  # v7.0.1\n",
		"actions/setup-node\n", "actions/setup-node@"+setupGoSHA+"  # v7.2.0\n",
		"run: "+lastStepBash, "run: echo",
	).Replace(outsidePRsYML)
	return append([]change{
		{file: outsidePRsYAML, to: workflow},
		{file: outsideScript, to: "process.exitCode = 0;\n"},
		{file: accessScript, to: validScript},
	}, changes...)
}

// inOutsidePRs replaces from with to in outside-prs.yml.
func inOutsidePRs(from, to string) change {
	return change{file: outsidePRsYAML, from: from, to: to}
}

// TestCheckSecretEvents checks that no workflow runs on an event that gives a run the secrets for
// what anyone can open, whatever the form of its on:, but outside-prs.yml.
func TestCheckSecretEvents(t *testing.T) {
	t.Parallel()
	const (
		gives = ", which gives the repository's secrets to a run that anyone can start; only " +
			".github/workflows/outside-prs.yml may run on such an event, on pull_request_target"
		job = "permissions: {}\njobs:\n" + jobX
	)
	checkRepositories(t, []checkCase{
		{name: "outside-prs.yml as it is listed", changes: withOutsidePRs()},
		{
			name: "every such event, as a key, in a list and alone",
			changes: []change{
				inCI("  pull_request:\n", "  pull_request_target:\n"),
				{file: otherYML, to: "on: [push, workflow_run]\n" + job},
				{file: releaseYML, to: "on: issue_comment\n" + job},
			},
			findings: []wantFinding{
				{"  pull_request_target:", "runs on pull_request_target" + gives},
				{"on: [push", "runs on workflow_run" + gives},
				{"on: issue", "runs on issue_comment" + gives},
			},
		},
		{
			name: "the same workflow under another file name",
			changes: withOutsidePRs(
				change{file: otherYML, to: withOutsidePRs()[0].to},
				change{file: outsidePRsYAML, remove: true},
			),
			findings: []wantFinding{
				{"  pull_request_target:", "runs on pull_request_target" + gives},
				{supportWebhook + ": >-", "job notify reads the secret " + supportWebhook},
				{"WEBHOOK: ", "job notify reads the secret " + supportWebhook},
			},
		},
	})
}

// TestCheckOutsidePRs checks that each change to what keeps outside-prs.yml safe is refused: its
// trigger, its checkout, its permissions, and its steps and expressions.
func TestCheckOutsidePRs(t *testing.T) {
	t.Parallel()
	const (
		types  = "    types: [opened]\n"
		always = "        if: ${{ always() }}\n"
		post   = "the workflow.jobs.notify.steps[3]"
		with   = "the workflow.jobs.notify.steps[0].with has "
	)
	tests := []checkCase{
		{
			name:    "a pull request that is opened again or gets a push",
			changes: withOutsidePRs(inOutsidePRs(types, "    types: [opened, reopened]\n")),
			findings: []wantFinding{{
				"types:", "the workflow.on.pull_request_target.types has 2 items, not 1",
			}},
		},
		{
			name:    "another type of event",
			changes: withOutsidePRs(inOutsidePRs(types, "    types: [synchronize]\n")),
			findings: []wantFinding{{
				"types:", "the workflow.on.pull_request_target.types[0] is \"synchronize\", not " +
					"\"opened\"",
			}},
		},
		{
			name:    "every type of event",
			changes: withOutsidePRs(inOutsidePRs(types, "")),
			findings: []wantFinding{{
				"pull_request_target:", "the workflow.on.pull_request_target has another form",
			}},
		},
		{
			name:     "another event too",
			changes:  withOutsidePRs(inOutsidePRs("on:\n", "on:\n  issue_comment:\n")),
			findings: []wantFinding{{"issue_comment:", "the workflow.on has issue_comment"}},
		},
		{
			name: "a token that writes, in the workflow and in the job",
			changes: withOutsidePRs(
				inOutsidePRs("permissions: {}\n", "permissions:\n  contents: write\n"),
				inOutsidePRs("      contents: read\n", "      contents: write\n"),
			),
			findings: []wantFinding{
				{"  contents: write", "the workflow.permissions has contents"},
				{"      contents: write", "the workflow.jobs.notify.permissions.contents is " +
					"\"write\", not \"read\""},
			},
		},
		{
			name:    "no permissions, so the token has the default ones",
			changes: withOutsidePRs(inOutsidePRs("permissions: {}\n", "")),
			findings: []wantFinding{
				{"name: outside-prs", "the workflow has no permissions"},
			},
		},
		{
			name:     "another job",
			changes:  withOutsidePRs(inOutsidePRs("jobs:\n", "jobs:\n"+jobX)),
			findings: []wantFinding{{"  x:", "the workflow.jobs has x"}},
		},
		{
			name: "another step",
			changes: withOutsidePRs(inOutsidePRs("      - name: Set up Node\n",
				"      - name: Build\n"+always+"        run: "+wrapScript+"\n"+
					"      - name: Set up Node\n")),
			findings: []wantFinding{
				{"- name: Checkout", "the workflow.jobs.notify.steps has 6 items, not 5"},
			},
		},
		{
			name:    "another action in the place of one",
			changes: withOutsidePRs(inOutsidePRs("actions/setup-node@", "actions/setup-python@")),
			findings: []wantFinding{{
				"setup-python", "the workflow.jobs.notify.steps[1].uses is " +
					"\"actions/setup-python\", not \"actions/setup-node\"",
			}},
		},
		{
			name: "a command before the script that fetches the pull request",
			changes: withOutsidePRs(inOutsidePRs(outsidePost,
				"          gh pr checkout \"$PR_NUMBER\"\n"+outsidePost)),
			findings: []wantFinding{{"run: |", post + ".run is "}},
		},
		{
			name: "an expression that is not listed, in a listed variable and in another one",
			changes: withOutsidePRs(inOutsidePRs("${{ github.event.pull_request.title }}\n",
				"${{ github.event.pull_request.body }}\n          X: ${{ github.head_ref }}\n")),
			findings: []wantFinding{
				{"PR_TITLE:", post + ".env.PR_TITLE is \"${{ github.event.pull_request.body }}\""},
				{"X: ", post + ".env has X"},
			},
		},
		{
			name: "a key that is there twice, the second time with another value",
			changes: withOutsidePRs(inOutsidePRs("        id: post\n",
				"        id: post\n        id: post\n")),
			findings: []wantFinding{{"id: post", post + " has id twice"}},
		},
		{
			name:    "another bash in the last step",
			changes: append(withSlackJob(), withOutsidePRs()...),
			findings: []wantFinding{
				{"- name: Post that", "the bash of \"Post that the run failed\" differs from that"},
			},
		},
	}
	for _, input := range []string{
		"ref: ${{ github.event.pull_request.head.sha }}", "ref: ${{ github.head_ref }}",
		"ref: refs/pull/${{ github.event.pull_request.number }}/merge",
		"repository: ${{ github.event.pull_request.head.repo.full_name }}",
		"allow-unsafe-pr-checkout: true",
	} {
		key, _, _ := strings.Cut(input, ":")
		tests = append(tests, checkCase{
			name: "a checkout with " + input,
			changes: withOutsidePRs(
				inOutsidePRs(noCredentials, noCredentials+"          "+input+"\n")),
			findings: []wantFinding{{input, with + key + ", which is not what " +
				outsidePRsList + " lists; this workflow gets a secret for a pull request that " +
				"anyone can open"}},
		})
	}
	checkRepositories(t, tests)
}

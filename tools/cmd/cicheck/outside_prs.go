package main

import (
	_ "embed" // For outsidePRsYML.
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	// outsidePRsYAML is the workflow that posts the pull requests from outside the team to Slack,
	// the one workflow that may run on pull_request_target.
	outsidePRsYAML = ".github/workflows/outside-prs.yml"
	// outsidePRsList lists all that outsidePRsYAML may do, as a workflow.
	outsidePRsList = "tools/cmd/cicheck/outside-prs.yml"
	// lastStepBash stands in outsidePRsList for the bash of the step runFailedName, which
	// checkRunFailedStep compares with that of every other copy.
	lastStepBash = "BASH OF THE LAST STEP"
)

// outsidePRsYML is the content of outsidePRsList.
//
//go:embed outside-prs.yml
var outsidePRsYML string

// secretEvents are the events that run a workflow with the repository's secrets for what anyone
// can open or write: a pull request from a fork, a run of one, or a comment.
var secretEvents = []string{"pull_request_target", "workflow_run", "issue_comment"}

// triggers returns the events that a workflow runs on, whatever the form of its on:.
func triggers(w workflow) []pair {
	on := field(w.doc, "on")
	events := pairs(on)
	for _, event := range items(on) {
		events = append(events, pair{key: event.Value, line: event.Line})
	}
	return events
}

// checkSecretEvents checks that only outsidePRsYAML runs on one of secretEvents, and that it is
// the workflow that outsidePRsList holds. So it runs once for each pull request, its checkout
// names no ref or repository, its token only reads, and each step and expression of it is one
// that a reviewer put in both files.
func (c *checker) checkSecretEvents(w workflow) {
	if w.path == outsidePRsYAML {
		listed, err := parseWorkflow(outsidePRsList, []byte(outsidePRsYML))
		if err != nil {
			c.add(outsidePRsList, 0, "cicheck cannot read its list: %v", err)
			return
		}
		c.compareListed("the workflow", w.doc, listed.doc)
		return
	}
	for _, event := range triggers(w) {
		if slices.Contains(secretEvents, event.key) {
			c.add(w.path, event.line, "runs on %s, which gives the repository's secrets to a run "+
				"that anyone can start; only %s may run on such an event, on pull_request_target",
				event.key, outsidePRsYAML)
		}
	}
}

// compareListed checks that got, the part at of outsidePRsYAML, is want, the same part of
// outsidePRsList, but the commit of an action and the bash of the last step.
func (c *checker) compareListed(at string, got, want *yaml.Node) {
	got = resolve(got)
	if got.Kind != want.Kind {
		c.addUnlisted(got.Line, at+" has another form")
		return
	}
	switch want.Kind {
	case yaml.MappingNode:
		c.compareListedKeys(at, got, want)
	case yaml.SequenceNode:
		if len(got.Content) != len(want.Content) {
			c.addUnlisted(got.Line, at+" has "+strconv.Itoa(len(got.Content))+" items, not "+
				strconv.Itoa(len(want.Content)))
			return
		}
		for i, item := range got.Content {
			c.compareListed(at+"["+strconv.Itoa(i)+"]", item, want.Content[i])
		}
	default:
		value := got.Value
		if strings.HasSuffix(at, ".uses") {
			value, _, _ = strings.Cut(value, "@")
		}
		if value != want.Value && want.Value != lastStepBash {
			c.addUnlisted(got.Line, at+" is "+strconv.Quote(value)+", not "+
				strconv.Quote(want.Value))
		}
	}
}

// compareListedKeys checks that the mapping got has each key of want once, with its value, and
// no other key.
func (c *checker) compareListedKeys(at string, got, want *yaml.Node) {
	found := map[string]bool{}
	for _, p := range pairs(got) {
		listed := field(want, p.key)
		switch {
		case found[p.key]:
			c.addUnlisted(p.line, at+" has "+p.key+" twice")
		case listed == nil:
			c.addUnlisted(p.line, at+" has "+p.key)
		default:
			c.compareListed(at+"."+p.key, p.value, listed)
		}
		found[p.key] = true
	}
	for _, p := range pairs(want) {
		if !found[p.key] {
			c.addUnlisted(got.Line, at+" has no "+p.key)
		}
	}
}

// addUnlisted reports what differs from outsidePRsList at a line of outsidePRsYAML.
func (c *checker) addUnlisted(line int, what string) {
	c.add(outsidePRsYAML, line, "%s, which is not what %s lists; this workflow gets a secret for "+
		"a pull request that anyone can open, so check that it still runs nothing of the pull "+
		"request, and change both", what, outsidePRsList)
}

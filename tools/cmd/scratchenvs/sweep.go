package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// minAgeHours is the least -older-than-hours: the pinned end-to-end job, the longest job that
	// creates an environment, runs for up to 45 minutes and its delete step for up to 5 more, so
	// a younger environment may be the one of a run that is still going.
	minAgeHours = 1
	// perPage is the page size of the listing, and maxPages the most pages it reads.
	perPage  = 100
	maxPages = 100
)

// listed is an environment as the listing of a project's environments shows it.
type listed struct {
	ID        string `json:"id"`
	Key       string `json:"key"`
	CreatedAt string `json:"created_at"`
}

// leftover is an environment that the sweep picked, and its age.
type leftover struct {
	listed

	age time.Duration
}

// runSweep runs the sweep command: it lists the leftover scratch environments of the project, and
// deletes them when deletes are on.
func runSweep(ctx context.Context, args []string, out *printer, sys system) int {
	const usage = "usage: scratchenvs sweep -older-than-hours n [-delete] [-summary file] " +
		"[-github-output file]"
	flags := newFlags("sweep", out)
	hours := flags.Int("older-than-hours", 0, "pick environments older than `n` hours, at least 1")
	deleteFlag := flags.Bool("delete", false, "delete what it picks, when SCRATCH_ENV_SWEEP is "+
		"delete too")
	summary := flags.String("summary", "", "a `file` to append the report to")
	output := flags.String("github-output", "", "a `file` to append the outputs to, as "+
		"name=value lines")
	if err := flags.Parse(args); err != nil {
		return out.didNotRun(usage)
	}
	s := &sweep{out: out, summary: *summary, output: *output, mode: "list"}
	if flags.NArg() > 0 {
		return s.finish(out.didNotRun(usage))
	}
	switch {
	case *deleteFlag && sys.getenv("SCRATCH_ENV_SWEEP") == "delete":
		s.mode = "delete"
	case *deleteFlag:
		out.annotate("warning", "Scratch environment sweep", "-delete was given, but the "+
			"repository variable SCRATCH_ENV_SWEEP is not delete, so the sweep only lists; an "+
			"admin sets it to turn deletes on")
	}
	if *hours < minAgeHours {
		return s.finish(out.didNotRun(usage + ", where n is at least " +
			strconv.Itoa(minAgeHours)))
	}
	key := sys.getenv("PERMIT_E2E_PROJECT_KEY")
	if key == "" {
		return s.finish(out.didNotRun("PERMIT_E2E_PROJECT_KEY is not set; the sweep reads it " +
			"from the organization secret PERMITIO_SDK_CI_PROJECT_API_KEY"))
	}
	c, err := newClient(key, out, sys)
	if err != nil {
		return s.finish(out.didNotRun(err.Error()))
	}
	deadline := sys.now().Add(listBudget)
	project, err := c.project(ctx, deadline)
	var envs []listed
	if err == nil {
		envs, err = c.list(ctx, project, deadline)
	}
	if err != nil {
		return s.finish(out.didNotRun("the environments of the project could not be listed: " +
			err.Error()))
	}
	olderThan := time.Duration(*hours) * time.Hour
	picked, young, undated := pick(envs, sys.now(), olderThan)
	s.listed = true
	out.logf("the project has %d environments; %d have the key of a CI scratch environment and "+
		"are older than %d hours, %d are younger, and %d have no creation time", len(envs),
		len(picked), *hours, young, undated)
	results := make([]string, len(picked))
	for i, env := range picked {
		out.logf("%s, ID %s, created %s, %s old", env.Key, env.ID, env.CreatedAt,
			env.age.Round(time.Minute))
		results[i] = "listed"
		if s.mode != "delete" {
			continue
		}
		err := c.remove(ctx, project, target{id: env.ID, key: env.Key},
			sys.now().Add(envBudget))
		if err != nil {
			s.failed++
			results[i] = "may still exist: " + err.Error()
			out.annotate("warning", "Scratch environment leaked", "the scratch environment "+
				env.Key+" may still exist: "+err.Error())
			continue
		}
		s.deleted++
		results[i] = "deleted"
		out.logf("deleted %s", env.Key)
	}
	s.found = len(picked)
	if s.mode == "list" && s.found > 0 {
		out.annotate("notice", "Scratch environment sweep", strconv.Itoa(s.found)+" leftover "+
			"scratch environments found; the sweep only lists them until an admin sets the "+
			"repository variable SCRATCH_ENV_SWEEP to delete")
	}
	s.report(picked, results, *hours, young, undated)
	if s.failed > 0 {
		return s.finish(exitLeft)
	}
	return s.finish(exitGone)
}

// sweep holds the results of a sweep, and where it writes them.
type sweep struct {
	out             *printer
	summary, output string
	// mode is list, or delete when deletes are on.
	mode string
	// listed says whether the sweep listed the environments; found, deleted and failed count
	// what it picked, deleted and could not show gone.
	listed                 bool
	found, deleted, failed int
	// markdown is the report for the summary.
	markdown string
}

// report builds the summary of the environments that the sweep picked, with the result of each.
func (s *sweep) report(picked []leftover, results []string, hours, young, undated int) {
	var b strings.Builder
	fmt.Fprintf(&b, "### Scratch environment sweep\n\nMode: %s. Environments with the key of a "+
		"CI scratch environment, older than %d hours: %d. Younger: %d. Without a creation time: "+
		"%d.\n", s.mode, hours, len(picked), young, undated)
	if len(picked) > 0 {
		b.WriteString("\n| Key | ID | Created | Age | Result |\n| --- | --- | --- | --- | --- |\n")
		for i, env := range picked {
			fmt.Fprintf(&b, "| `%s` | `%s` | %s | %s | %s |\n", env.Key, env.ID, env.CreatedAt,
				env.age.Round(time.Minute), results[i])
		}
	}
	s.markdown = b.String()
}

// finish writes the summary and the outputs, and returns code, or exitDidNotRun when code is
// exitGone and a write failed.
func (s *sweep) finish(code int) int {
	var outputs strings.Builder
	fmt.Fprintf(&outputs, "mode=%s\n", s.mode)
	if s.listed {
		fmt.Fprintf(&outputs, "found=%d\ndeleted=%d\nfailed=%d\n", s.found, s.deleted, s.failed)
	}
	if !s.listed {
		s.markdown = "### Scratch environment sweep\n\nThe sweep did not run; the log of its " +
			"step says why.\n"
	}
	failed := false
	if s.summary != "" {
		if err := s.out.appendFile(s.summary, s.markdown); err != nil {
			s.out.logf("writing the summary: %v", err)
			failed = true
		}
	}
	if failed && code == exitGone {
		code = s.out.didNotRun("the summary could not be written")
	}
	if s.output != "" {
		fmt.Fprintf(&outputs, "exit=%d\n", code)
		if err := s.out.appendFile(s.output, outputs.String()); err != nil {
			s.out.logf("writing the outputs: %v", err)
			if code == exitGone {
				code = s.out.didNotRun("the outputs could not be written")
			}
		}
	}
	return code
}

// list returns the environments of project, page by page, each once.
func (c *client) list(ctx context.Context, project string, deadline time.Time,
) ([]listed, error) {
	envs := "/v2/projects/" + url.PathEscape(project) + "/envs"
	seen := map[string]bool{}
	var all []listed
	for page := 1; page <= maxPages; page++ {
		path := envs + "?page=" + strconv.Itoa(page) + "&per_page=" + strconv.Itoa(perPage)
		r, err := c.do(ctx, http.MethodGet, path, deadline)
		if err != nil {
			return nil, err
		}
		if r.status != http.StatusOK {
			return nil, c.unexpected(http.MethodGet, path, r)
		}
		var got []listed
		if err := json.Unmarshal(r.body, &got); err != nil {
			return nil, fmt.Errorf("GET %s did not reply with a list of environments", path)
		}
		fresh := false
		for _, env := range got {
			if !idPattern.MatchString(env.ID) || env.Key == "" {
				return nil, fmt.Errorf("GET %s listed an environment without an ID or a key",
					path)
			}
			if !seen[env.ID] {
				seen[env.ID] = true
				all = append(all, env)
				fresh = true
			}
		}
		if len(got) < perPage || !fresh {
			return all, nil
		}
	}
	return nil, fmt.Errorf("the project has more than %d pages of %d environments", maxPages,
		perPage)
}

// pick returns the environments of envs whose key matches sweepKey and that are older than
// olderThan at now, sorted by key, and counts the others with such a key: the younger ones and
// those without a creation time, which it leaves alone.
func pick(envs []listed, now time.Time, olderThan time.Duration) (
	picked []leftover, young, undated int,
) {
	for _, env := range envs {
		if !sweepKey.MatchString(env.Key) {
			continue
		}
		created, ok := createdAt(env.CreatedAt)
		switch {
		case !ok:
			undated++
		case now.Sub(created) < olderThan:
			young++
		default:
			picked = append(picked, leftover{listed: env, age: now.Sub(created)})
		}
	}
	slices.SortFunc(picked, func(a, b leftover) int { return strings.Compare(a.Key, b.Key) })
	return picked, young, undated
}

// createdAt parses the creation time of an environment: RFC 3339, or the same without an offset,
// which is UTC.
func createdAt(value string) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t, true
	}
	const noOffset = "2006-01-02T15:04:05.999999999"
	if t, err := time.ParseInLocation(noOffset, value, time.UTC); err == nil {
		return t, true
	}
	return time.Time{}, false
}

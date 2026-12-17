package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// runDelete runs the delete command: it deletes the scratch environment of one leg of the run.
func runDelete(ctx context.Context, args []string, out *printer, sys system) int {
	flags := newFlags("delete", out)
	leg := flags.String("leg", "", "the `leg` of the job, such as pinned")
	summary := flags.String("summary", "", "a `file` to append a line about a leak to")
	if err := flags.Parse(args); err != nil {
		return out.didNotRun("usage: scratchenvs delete -leg leg [-summary file]")
	}
	if flags.NArg() > 0 || !legPattern.MatchString(*leg) {
		return out.didNotRun("usage: scratchenvs delete -leg leg [-summary file], where the leg " +
			"is 1 to 16 lower-case letters and digits that start with a letter")
	}
	key := sys.getenv("PERMIT_E2E_PROJECT_KEY")
	if key == "" {
		out.logf("PERMIT_E2E_PROJECT_KEY is not set, so the %s leg created no environment", *leg)
		return exitGone
	}
	run, attempt := sys.getenv("GITHUB_RUN_ID"), sys.getenv("GITHUB_RUN_ATTEMPT")
	if !numberPattern.MatchString(run) || !numberPattern.MatchString(attempt) {
		return out.didNotRun("GITHUB_RUN_ID and GITHUB_RUN_ATTEMPT must be decimal numbers of " +
			"1 to 20 digits")
	}
	c, err := newClient(key, out, sys)
	if err != nil {
		return out.didNotRun(err.Error())
	}
	env := target{key: "gosdk-ci-" + run + "-" + attempt + "-" + *leg}
	switch recorded := sys.getenv("PERMIT_E2E_ENV_KEY"); recorded {
	case "":
		out.logf("PERMIT_E2E_ENV_KEY is not set, so the %s leg sent no create of %s", *leg,
			env.key)
		return exitGone
	case env.key:
	default:
		out.annotate("warning", "Scratch environment", "PERMIT_E2E_ENV_KEY does not name "+
			env.key+", the environment of this job, so scratchenvs deletes "+env.key+" only")
	}
	deadline := sys.now().Add(envBudget)
	project, err := c.project(ctx, deadline)
	if err != nil {
		return out.didNotRun("the key's scope could not be read, so " + env.key + " was not " +
			"deleted: " + err.Error())
	}
	env.id, err = c.checkedID(ctx, project, env.key, sys.getenv("PERMIT_E2E_ENV_ID"), deadline)
	if err == nil {
		err = c.remove(ctx, project, env, deadline)
	}
	if err != nil {
		out.annotate("warning", "Scratch environment leaked", "the scratch environment "+env.key+
			" may still exist: "+err.Error()+"; the daily sweep lists it")
		if *summary != "" {
			line := "- The scratch environment `" + env.key + "` may still exist: " +
				err.Error() + ".\n"
			if err := out.appendFile(*summary, line); err != nil {
				out.logf("writing the summary: %v", err)
			}
		}
		return exitLeft
	}
	how := "a get of its key answers 404"
	if env.id != "" {
		how = "a get of its ID and a get of its key both answer 404"
	}
	out.logf("deleted the scratch environment %s: %s", env.key, how)
	return exitGone
}

// checkedID returns id, the ID that the create of the environment key recorded, when a get of
// it answers 404 or shows key; "" when id is empty or not an ID, or a get of it shows anything
// else, such as another environment, which is reported and left alone.
func (c *client) checkedID(ctx context.Context, project, key, id string, deadline time.Time,
) (string, error) {
	if id == "" {
		return "", nil
	}
	if !idPattern.MatchString(id) {
		c.out.annotate("warning", "Scratch environment", "PERMIT_E2E_ENV_ID is not an ID, so "+
			"scratchenvs deletes "+key+" by its key")
		return "", nil
	}
	path := "/v2/projects/" + url.PathEscape(project) + "/envs/" + url.PathEscape(id)
	r, err := c.do(ctx, http.MethodGet, path, deadline)
	switch {
	case err != nil:
		return "", err
	case r.status == http.StatusNotFound:
		return id, nil
	case r.status != http.StatusOK:
		return "", c.unexpected(http.MethodGet, path, r)
	}
	var env struct {
		Key string `json:"key"`
	}
	// A reply that is not an environment leaves Key empty, which is not key either.
	_ = json.Unmarshal(r.body, &env)
	if env.Key != key {
		c.out.annotate("warning", "Scratch environment", "a get of PERMIT_E2E_ENV_ID does not "+
			"show "+key+", so scratchenvs leaves that ID alone and deletes "+key+" by its key")
		return "", nil
	}
	return id, nil
}

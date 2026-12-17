package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// envBudget bounds the deletion of one environment and the check that it is gone; in delete,
	// the read of the key's scope and the check of the recorded ID too.
	envBudget = 3 * time.Minute
	// listBudget bounds the read of the key's scope and the listing of the environments.
	listBudget = 3 * time.Minute
	// requestTimeout bounds one request.
	requestTimeout = 30 * time.Second
	// firstBackoff is the first wait before a request or a delete is sent again; each wait
	// doubles, up to maxBackoff.
	firstBackoff = 2 * time.Second
	maxBackoff   = 30 * time.Second
	// maxRetryAfter bounds the wait that a Retry-After header asks for.
	maxRetryAfter = time.Minute
	// replyLimit is the most bytes of a reply that scratchenvs reads.
	replyLimit = 4 << 20
	// excerptLimit is the most bytes of a reply that the log shows.
	excerptLimit = 200
)

// transient holds the statuses of a reply after which a request is sent again.
var transient = map[int]bool{
	http.StatusRequestTimeout: true, http.StatusTooManyRequests: true,
	http.StatusInternalServerError: true, http.StatusBadGateway: true,
	http.StatusServiceUnavailable: true, http.StatusGatewayTimeout: true,
}

// client sends requests to the Permit API with a project's API key.
type client struct {
	// base is the scheme and host of the API.
	base string
	key  string
	http *http.Client
	out  *printer
	now  func() time.Time
	// sleep waits for a duration, or until its context ends.
	sleep func(ctx context.Context, d time.Duration) error
}

// reply is the reply to one request.
type reply struct {
	status int
	body   []byte
	// retryAfter is the wait that the Retry-After header asks for, when hasRetryAfter is set.
	retryAfter    time.Duration
	hasRetryAfter bool
}

// excerpt returns the start of the reply's body on one line, for the log. It hides the key before
// it cuts the text, because the log does not find a key that the cut divides.
func (c *client) excerpt(r reply) string {
	text := c.out.redact.Replace(strings.Join(strings.Fields(string(r.body)), " "))
	if len(text) > excerptLimit {
		text = text[:excerptLimit]
		for !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
		text += "..."
	}
	return text
}

// logReply logs the reply to method path, with the start of its body.
func (c *client) logReply(method, path string, r reply) {
	if text := c.excerpt(r); text != "" {
		c.out.logf("%s %s answered %d: %s", method, path, r.status, text)
		return
	}
	c.out.logf("%s %s answered %d", method, path, r.status)
}

// unexpected logs a reply to method path that is not what the request needed, and returns an
// error that names its status only, so that an annotation may show it.
func (c *client) unexpected(method, path string, r reply) error {
	c.logReply(method, path, r)
	return fmt.Errorf("%s %s answered %d", method, path, r.status)
}

// do sends method path, and again after no reply or a reply with a transient status, until it
// gets another reply, which it returns. It returns an error when ctx ends, or when the wait
// before the next try would end after deadline.
func (c *client) do(ctx context.Context, method, path string, deadline time.Time) (reply, error) {
	backoff := firstBackoff
	for {
		r, err := c.send(ctx, method, path)
		var failure string
		switch {
		case err != nil && ctx.Err() != nil:
			return reply{}, fmt.Errorf("%s %s: %w", method, path, ctx.Err())
		case err != nil:
			failure = "got no reply: " + err.Error()
			c.out.logf("%s %s %s", method, path, failure)
		case !transient[r.status]:
			return r, nil
		default:
			failure = "answered " + strconv.Itoa(r.status)
			c.logReply(method, path, r)
		}
		wait := backoff
		if r.hasRetryAfter {
			wait = max(wait, min(r.retryAfter, maxRetryAfter))
		}
		backoff = min(2*backoff, maxBackoff)
		if c.now().Add(wait).After(deadline) {
			return reply{}, fmt.Errorf("%s %s %s, and its time limit ends before another try",
				method, path, failure)
		}
		c.out.logf("trying again in %s", wait)
		if err := c.sleep(ctx, wait); err != nil {
			return reply{}, fmt.Errorf("%s %s: %w", method, path, err)
		}
	}
}

// send sends one request, and returns its reply, or the error of a request that got none.
func (c *client) send(ctx context.Context, method, path string) (reply, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, nil)
	if err != nil {
		return reply{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		if urlErr := (*url.Error)(nil); errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return reply{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, replyLimit))
	if err != nil {
		return reply{}, fmt.Errorf("reading the reply: %w", err)
	}
	r := reply{status: resp.StatusCode, body: body}
	r.retryAfter, r.hasRetryAfter = retryAfter(resp.Header.Get("Retry-After"), c.now())
	return r, nil
}

// retryAfter returns the wait that a Retry-After header asks for, in seconds or as an HTTP date,
// and whether the header holds one.
func retryAfter(value string, now time.Time) (time.Duration, bool) {
	if value == "" {
		return 0, false
	}
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return time.Duration(seconds) * time.Second, true
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(at.Sub(now), 0), true
	}
	return 0, false
}

// project returns the ID of the project of the key's scope, which must name a project and no
// environment.
func (c *client) project(ctx context.Context, deadline time.Time) (string, error) {
	const path = "/v2/api-key/scope"
	r, err := c.do(ctx, http.MethodGet, path, deadline)
	if err != nil {
		return "", err
	}
	if r.status != http.StatusOK {
		return "", c.unexpected(http.MethodGet, path, r)
	}
	var scope struct {
		ProjectID     *string `json:"project_id"`
		EnvironmentID *string `json:"environment_id"`
	}
	if err := json.Unmarshal(r.body, &scope); err != nil {
		return "", fmt.Errorf("GET %s did not reply with a scope", path)
	}
	switch {
	case scope.ProjectID == nil || !idPattern.MatchString(*scope.ProjectID):
		return "", errors.New("the key's scope names no project: PERMIT_E2E_PROJECT_KEY must " +
			"be a project-level key")
	case scope.EnvironmentID != nil:
		return "", errors.New("the key's scope names an environment: PERMIT_E2E_PROJECT_KEY " +
			"must be a project-level key")
	}
	return *scope.ProjectID, nil
}

// target is an environment to delete: its key, and its ID when it is known.
type target struct {
	id, key string
}

// remove deletes env from project and checks that it is gone: a get of its ID, when it is known,
// and a get of its key both answer 404. While either finds it, remove deletes it again, until
// deadline. It returns nil when the environment is gone.
func (c *client) remove(ctx context.Context, project string, env target, deadline time.Time,
) error {
	envs := "/v2/projects/" + url.PathEscape(project) + "/envs/"
	wait := firstBackoff
	for {
		if err := c.deleteOnce(ctx, envs, env, deadline); err != nil {
			return err
		}
		found, err := c.find(ctx, envs, env, deadline)
		if err != nil || found == "" {
			return err
		}
		if c.now().Add(wait).After(deadline) {
			return fmt.Errorf("GET %s still finds it after its delete, and its time limit ends "+
				"before another delete", found)
		}
		c.out.logf("GET %s still finds %s after its delete; deleting it again in %s", found,
			env.key, wait)
		if err := c.sleep(ctx, wait); err != nil {
			return err
		}
		wait = min(2*wait, maxBackoff)
	}
}

// deleteOnce deletes env by its ID, and by its key when it has no ID or its ID answers 404.
func (c *client) deleteOnce(ctx context.Context, envs string, env target, deadline time.Time,
) error {
	if env.id != "" {
		missing, err := c.deleteAt(ctx, envs+url.PathEscape(env.id), deadline)
		if err != nil || !missing {
			return err
		}
	}
	_, err := c.deleteAt(ctx, envs+url.PathEscape(env.key), deadline)
	return err
}

// deleteAt sends DELETE path, and reports whether it answered 404. A reply other than 200, 204
// and 404 is an error.
func (c *client) deleteAt(ctx context.Context, path string, deadline time.Time) (bool, error) {
	r, err := c.do(ctx, http.MethodDelete, path, deadline)
	switch {
	case err != nil:
		return false, err
	case r.status == http.StatusOK || r.status == http.StatusNoContent:
		return false, nil
	case r.status == http.StatusNotFound:
		return true, nil
	}
	return false, c.unexpected(http.MethodDelete, path, r)
}

// find gets env by its ID, when it is known, and by its key, and returns the path of the first
// get that finds it, or "" when both answer 404. A reply other than 200 and 404 is an error.
func (c *client) find(ctx context.Context, envs string, env target, deadline time.Time,
) (string, error) {
	paths := []string{envs + url.PathEscape(env.key)}
	if env.id != "" {
		paths = []string{envs + url.PathEscape(env.id), envs + url.PathEscape(env.key)}
	}
	for _, path := range paths {
		r, err := c.do(ctx, http.MethodGet, path, deadline)
		switch {
		case err != nil:
			return "", err
		case r.status == http.StatusOK:
			return path, nil
		case r.status != http.StatusNotFound:
			return "", c.unexpected(http.MethodGet, path, r)
		}
	}
	return "", nil
}

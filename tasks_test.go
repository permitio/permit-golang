package permit

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// taskCalls are the calls that return a task and take TaskOptions, with the ID of the operation
// and the route of each.
var taskCalls = []struct {
	name, op, route string
	call            func(ctx context.Context, c *Client, opts *TaskOptions) (any, error)
}{
	{
		"CopyAsync", opCopyEnvironmentAsync, copyAsyncRoute,
		func(ctx context.Context, c *Client, opts *TaskOptions) (any, error) {
			return c.Environments.CopyAsync(ctx, "p", "e", copyIntoQA, opts)
		},
	},
	{
		"CopyResult", opGetCopyEnvironmentResult, copyResultRoute,
		func(ctx context.Context, c *Client, opts *TaskOptions) (any, error) {
			return c.Environments.CopyResult(ctx, "p", "e", "t", opts)
		},
	},
	{
		"AssociateProject", opAssociatePolicyGuardScope, associatePolicyGuardProjectRoute,
		func(ctx context.Context, c *Client, opts *TaskOptions) (any, error) {
			return c.PolicyGuards.AssociateProject(ctx, "production", policyGuardProject, opts)
		},
	},
	{
		"CreateRule", opCreatePolicyGuardRule, createPolicyGuardRuleRoute,
		func(ctx context.Context, c *Client, opts *TaskOptions) (any, error) {
			return c.PolicyGuards.CreateRule(ctx, "production", policyGuardRule, opts)
		},
	},
}

// TestTaskWait checks the query of each call that takes TaskOptions: none for nil options and for
// the zero options; and the Wait in seconds otherwise, a fraction of a second too, and a Wait
// above the 60 seconds of the API's spec, which the client sends as it is. A Wait less than zero
// is an error that matches ErrInvalidConfig and names the operation, the options and the rule, or
// ErrClosed after Close, and no request.
func TestTaskWait(t *testing.T) {
	for _, m := range taskCalls {
		t.Run(m.name, func(t *testing.T) {
			for _, tc := range []struct {
				opts  *TaskOptions
				query string
			}{
				{nil, ""},
				{&TaskOptions{}, ""},
				{&TaskOptions{Wait: 250 * time.Millisecond}, "wait=0.25"},
				{&TaskOptions{Wait: 90 * time.Second}, "wait=90"},
			} {
				api := mockpermit.NewAPI(t)
				api.Handle(m.route, mockpermit.Reply{Body: `{"task_id":"t","status":"success"}`})
				if _, err := m.call(t.Context(), projectClient(t, api), tc.opts); err != nil {
					t.Errorf("the call with %+v returned %v", tc.opts, err)
				}
				if r := onlyAPIRequest(t, api); r.RawQuery != tc.query {
					t.Errorf("the call with %+v sent the query %q, want %q", tc.opts, r.RawQuery,
						tc.query)
				}
			}

			api := mockpermit.NewAPI(t)
			c := projectClient(t, api)
			negative := &TaskOptions{Wait: -1}
			_, err := m.call(t.Context(), c, negative)
			want := m.op + ": TaskOptions: Wait is less than zero"
			if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), want) {
				t.Errorf("the call with a Wait of -1ns returned %v, want an error that matches "+
					"ErrInvalidConfig and says %q", err, want)
			}
			if err := c.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := m.call(t.Context(), c, negative); !errors.Is(err, ErrClosed) {
				t.Errorf("the call with a Wait of -1ns after Close returned %v, want ErrClosed",
					err)
			}
			api.AssertUntouched()
		})
	}
}

// TestTasksWithoutAResult checks that each call that returns a task returns one that has no
// result as the reply holds it, without an error and after one request: a task that is still
// processing, one whose status this version of the SDK does not know, and the task of the reply
// fixture get_copy_environment_async_result.200.failure.json, which failed, with every field of
// the error that ended it, whose numbers keep every digit. Each task encodes back as its reply.
func TestTasksWithoutAResult(t *testing.T) {
	for _, m := range taskCalls {
		for status, body := range map[models.TaskStatus]string{
			models.TaskStatusProcessing: `{"task_id":"t1","status":"processing"}`,
			"queued":                    `{"task_id":"t1","status":"queued"}`,
			models.TaskStatusFailure: strings.TrimSpace(replyFixtureOf(t,
				"get_copy_environment_async_result.200.failure.json")),
		} {
			api := mockpermit.NewAPI(t)
			api.Handle(m.route, mockpermit.Reply{Body: body})
			task, err := m.call(t.Context(), projectClient(t, api), nil)
			if err != nil {
				t.Errorf("%s of a task that is %s returned %v", m.name, status, err)
				continue
			}
			if got, err := wire.Encode(task); err != nil || string(got) != body {
				t.Errorf("%s returned a task that encodes as %s, %v; want the reply\n%s", m.name,
					got, err, body)
			}
			onlyAPIRequest(t, api)
		}
	}
}

package permit

import (
	"time"

	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/internal/wire"
)

// TaskOptions are the options of a call that returns a task that the API runs in the
// background: [EnvironmentsService.CopyAsync], [EnvironmentsService.CopyResult],
// [PolicyGuardsService.AssociateProject] and [PolicyGuardsService.CreateRule]. The zero
// TaskOptions sends no wait.
type TaskOptions struct {
	// Wait is how long the API may wait for the task to end before it answers, which the call
	// sends as the query parameter wait, in seconds, such as wait=1.5 for 1500 milliseconds. 0
	// sends no wait, so that the API answers with the task as it stands. A Wait less than zero is
	// an error that matches [ErrInvalidConfig], and the call sends no request. The client sends a
	// Wait above 60 seconds as it is: CopyAsync and CopyResult then wait 60 seconds at most; the
	// API's spec allows AssociateProject and CreateRule at most 60 seconds, and what they do with
	// a Wait above 60 seconds is not confirmed yet.
	//
	// The wait counts toward the timeout of the call, [WithAPITimeout], 30 seconds by default,
	// or the deadline of its context: give the call more time than the wait.
	Wait time.Duration
}

// taskQuery returns the query of op, a call that returns a task, for opts: the wait of opts in
// seconds, or no wait for nil opts or a zero Wait. It returns ErrClosed after Close, before it
// reads opts, and an error that matches ErrInvalidConfig for a Wait less than zero.
func (c *Client) taskQuery(op string, opts *TaskOptions) (*wire.Query, error) {
	if err := c.checkOpen(); err != nil {
		return nil, err
	}
	var options TaskOptions
	if opts != nil {
		options = *opts
	}
	if options.Wait < 0 {
		return nil, &configError{setting: op + ": TaskOptions", rule: validate.TaskWaitNegative}
	}
	query := &wire.Query{}
	if options.Wait > 0 {
		query.AddFloat("wait", new(options.Wait.Seconds()))
	}
	return query, nil
}

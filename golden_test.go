package permit

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
)

// goldenCall is a call of a method that sends a body.
type goldenCall func(ctx context.Context, c *Client) error

// checkGoldenBodies makes each call of calls with the scope p and e, and checks that it sends one
// request to the API, whose body is byte for byte the golden file testdata/golden/<name>.golden,
// for the call's name in calls: the operationId of its operation, a dot and what the body shows,
// such as create_user.empty.
func checkGoldenBodies(t *testing.T, calls map[string]goldenCall) {
	t.Helper()
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			id, _, _ := strings.Cut(name, ".")
			op := defaultOp(t, id)
			reply := mockpermit.Reply{Body: `{}`}
			if strings.HasPrefix(op.ResponseModel, "[]") {
				reply.Body = `[]`
			}
			api := mockpermit.NewAPI(t)
			api.Handle(route(op), reply)
			if err := call(t.Context(), resourceClient(t, api)); err != nil {
				t.Fatalf("the call returned %v", err)
			}
			requests := api.Requests()
			if len(requests) != 1 {
				t.Fatalf("the call sent %d requests, want 1", len(requests))
			}
			requests[0].ExpectBytes(t, filepath.Join("testdata", "golden", name+".golden"))
		})
	}
}

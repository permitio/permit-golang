package permit_test

import (
	"context"
	"errors"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/transport"
)

// behaviourFile lists what the SDK does that applications can notice, which apisurface's diff
// mode compares with the base of a pull request.
const behaviourFile = "testdata/behaviour.txt"

// behaviourHeader starts behaviourFile.
const behaviourHeader = "" +
	"# What the SDK does that applications can notice and its exported API does not show, one\n" +
	"# fact per line as <ID> <value>, sorted. The first word of an ID is the kind of the fact:\n" +
	"#   default       what a client uses for a setting that nothing gives\n" +
	"#   max-per-page  the most items on a page of a list operation\n" +
	"#   request       the method and the route of an operation\n" +
	"#   resent-after  the statuses after which a call sends an operation again, and no-reply\n" +
	"#                 when it also does after a request without a complete reply\n" +
	"#   sentinel      the sentinel errors that an Error with a status matches\n" +
	"# TestBehaviour (behaviour_test.go) fails when the code differs. After an intended change,\n" +
	"# rewrite this file with go test -run TestBehaviour -update . and review the diff. The\n" +
	"# documentation of apisurface's diff mode says which changes it counts as breaking.\n"

// sentinelErrors are the sentinel errors of the SDK by their names.
var sentinelErrors = map[string]error{
	"ErrClosed":            permit.ErrClosed,
	"ErrConflict":          permit.ErrConflict,
	"ErrContainerPDPOnly":  permit.ErrContainerPDPOnly,
	"ErrForbidden":         permit.ErrForbidden,
	"ErrInvalidConfig":     permit.ErrInvalidConfig,
	"ErrMalformedDecision": permit.ErrMalformedDecision,
	"ErrNotFound":          permit.ErrNotFound,
	"ErrRateLimited":       permit.ErrRateLimited,
	"ErrUnauthorized":      permit.ErrUnauthorized,
	"ErrValidation":        permit.ErrValidation,
}

// behaviour returns the content of behaviourFile for the code.
func behaviour(t *testing.T) string {
	t.Helper()
	var lines []string
	add := func(id string, values ...string) {
		if len(values) > 0 {
			lines = append(lines, id+" "+strings.Join(values, " ")+"\n")
		}
	}
	for setting, value := range permit.Defaults(t) {
		add("default."+setting, value)
	}
	for _, op := range rest.Default().Ops() {
		add("request."+op.ID, op.Method, op.Route)
		add("resent-after."+op.ID, resentAfter(t.Context(), op)...)
		if op.MaxPerPage > 0 {
			add("max-per-page."+op.ID, strconv.Itoa(op.MaxPerPage))
		}
	}
	for status := range 600 {
		add("sentinel."+strconv.Itoa(status), matchedSentinels(status)...)
	}
	slices.Sort(lines)
	return behaviourHeader + strings.Join(lines, "")
}

// resentAfter returns the statuses after which a call of op sends its request again, and then
// no-reply when it also does after a request without a complete reply.
func resentAfter(ctx context.Context, op rest.Op) []string {
	var after []string
	policy := transport.Policy{MaxRetries: 1}
	for status := range 600 {
		if _, again := policy.Next(ctx, op, 1, transport.Reply{Status: status}, nil); again {
			after = append(after, strconv.Itoa(status))
		}
	}
	if _, again := policy.Next(ctx, op, 1, transport.Reply{}, errors.New("reset")); again {
		after = append(after, "no-reply")
	}
	return after
}

// matchedSentinels returns the names of the sentinel errors that an Error with status matches.
func matchedSentinels(status int) []string {
	var names []string
	for _, name := range slices.Sorted(maps.Keys(sentinelErrors)) {
		if errors.Is(&permit.Error{StatusCode: status}, sentinelErrors[name]) {
			names = append(names, name)
		}
	}
	return names
}

func TestBehaviour(t *testing.T) {
	for _, item := range readSurface(t)[0].Items {
		name, _, _ := strings.Cut(strings.TrimPrefix(item.Line, "var "), " ")
		if strings.HasPrefix(item.Line, "var Err") && sentinelErrors[name] == nil {
			t.Errorf("sentinelErrors does not hold %s, so %s cannot either; add it", name,
				behaviourFile)
		}
	}
	got := behaviour(t)
	if *update {
		if err := os.WriteFile(behaviourFile, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", behaviourFile)
	}
	want, err := os.ReadFile(behaviourFile)
	if err != nil {
		t.Fatalf("%v; write the file with go test -run TestBehaviour -update .", err)
	}
	if diff := snapshotDiff(string(want), got); diff != "" {
		t.Errorf("the SDK does not do what %s says (-file +code):\n%s\nWhen the change is "+
			"intended, rewrite the file with go test -run TestBehaviour -update . and review "+
			"its diff.", behaviourFile, diff)
	}
}

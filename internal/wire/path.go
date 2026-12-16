package wire

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/permitio/permit-golang/v2/internal/validate"
)

// Placeholders returns the names of the placeholders of route in order: route is a route
// template, the path of an operation in the API's spec, such as
// /v2/facts/{proj_id}/{env_id}/users/{user_id}. It returns an error when route does not start
// with a slash, has an empty segment, as // or a slash at the end make, or has a placeholder
// that is not a whole segment named with lower-case letters, digits and underscores.
func Placeholders(route string) ([]string, error) {
	rest, ok := strings.CutPrefix(route, "/")
	if !ok {
		return nil, fmt.Errorf("the route %q does not start with a slash", route)
	}
	var names []string
	for segment := range strings.SplitSeq(rest, "/") {
		if segment == "" {
			return nil, fmt.Errorf("the route %q has an empty segment; write it without // or "+
				"a slash at the end", route)
		}
		if !strings.ContainsAny(segment, "{}") {
			continue
		}
		name, opened := strings.CutPrefix(segment, "{")
		name, closed := strings.CutSuffix(name, "}")
		if !opened || !closed || name == "" ||
			strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789_") != "" {
			return nil, fmt.Errorf("the route %q has the segment %q; a placeholder is a whole "+
				"segment, a lower-case name in braces, such as {user_id}", route, segment)
		}
		names = append(names, name)
	}
	return names, nil
}

// PathError is the error of a path parameter that the SDK does not send, as it would change the
// request's route: an empty one, which would leave an empty segment; . or .., which a server or a
// proxy on the way may resolve as a step up or across the path; or one that holds a character
// that no escaping keeps in one segment on the way to the API, as [Path] says. [Path] returns it
// before anything is sent.
type PathError struct {
	// Route is the route template, such as /v2/facts/{proj_id}/{env_id}/users/{user_id}.
	Route string

	// Placeholder is the name of the placeholder that the parameter fills, such as user_id.
	Placeholder string

	// Rule is the validation rule that the parameter breaks.
	Rule validate.Rule
}

// Error returns the placeholder, the route and the rule's message.
func (e *PathError) Error() string {
	return "{" + e.Placeholder + "} of " + e.Route + ": " + e.Rule.Message
}

// Path returns route, a route template that [Placeholders] accepts, with its placeholders
// replaced by values, in order: the path as the request sends it. It escapes each value on its
// own with url.PathEscape, such as /v2/facts/p/e/users/a%20b for the user key "a b": a space
// becomes %20, a | %7C and an é %C3%A9, and a :, an @ and a + stay as they are.
//
// It returns a *PathError when a value is empty; when it is . or ..; and, after those checks,
// when it holds a /, a ?, a #, a %, a backslash, a byte under 0x20 or 0x7F, with the rule
// [validate.PathSegmentUnsendable], as no escaping keeps such a value in one segment on the way
// to the API: the API decodes an escaped / before it routes a request, and the PDP container
// forwards the path that it decoded, so that an escaped ?, # or % cuts or splits it. It returns
// an error when route is not a route template or values has another number of values than route
// has placeholders.
func Path(route string, values ...string) (string, error) {
	names, err := Placeholders(route)
	if err != nil {
		return "", err
	}
	if len(values) != len(names) {
		return "", fmt.Errorf("the route %q has %d placeholders, and %d values fill them", route,
			len(names), len(values))
	}
	segments := strings.Split(route, "/")
	next := 0
	for i, segment := range segments {
		if !strings.HasPrefix(segment, "{") {
			continue
		}
		value := values[next]
		switch value {
		case "":
			return "", &PathError{
				Route: route, Placeholder: names[next],
				Rule: validate.PathSegmentEmpty,
			}
		case ".", "..":
			return "", &PathError{
				Route: route, Placeholder: names[next],
				Rule: validate.PathSegmentDot,
			}
		}
		if Unsendable(value) {
			return "", &PathError{
				Route: route, Placeholder: names[next],
				Rule: validate.PathSegmentUnsendable,
			}
		}
		segments[i] = url.PathEscape(value)
		next++
	}
	return strings.Join(segments, "/"), nil
}

// Unsendable reports whether value holds a character that no escaping keeps in one segment of
// a path on the way to the API, as [Path] says: a /, a ?, a #, a %, a backslash, a byte under
// 0x20 or 0x7F.
func Unsendable(value string) bool {
	return strings.ContainsFunc(value, unsendable)
}

// unsendable reports whether c is a character that no escaping keeps in one segment of a path on
// the way to the API: a /, a ?, a #, a %, a backslash, or a control character under 0x20 or 0x7F.
func unsendable(c rune) bool {
	return c < 0x20 || c == 0x7f || strings.ContainsRune(`/?#%\`, c)
}

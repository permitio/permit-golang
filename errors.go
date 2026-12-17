package permit

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/permitio/permit-golang/v2/internal/redact"
	"github.com/permitio/permit-golang/v2/internal/transport"
	"github.com/permitio/permit-golang/v2/internal/wire"
)

// The sentinel errors. Check for one with [errors.Is], which also finds it in an error that wraps
// it. An [Error] matches the sentinel of its status, as [Error.Is] says.
var (
	// ErrNotFound means that the object does not exist. An Error with status 404 matches it,
	// unless it wraps [ErrContainerPDPOnly]: a route that only the PDP container serves is not a
	// missing object.
	ErrNotFound = errors.New("permit: not found")

	// ErrConflict means that the object exists already, or that the request conflicts with
	// another object. An Error with status 409 matches it.
	ErrConflict = errors.New("permit: conflict")

	// ErrUnauthorized means that the API or the PDP did not accept the API key, or, in a call
	// that acts as a user, such as those of [AccessRequestsService], that the API did not accept
	// that user, or, in a call of [ElementsService] that acts as a login of Permit Elements, the
	// token of the login. An Error with status 401 matches it.
	ErrUnauthorized = errors.New("permit: unauthorized")

	// ErrForbidden means that the API key, or the user that a call acts as, may not do what the
	// request asks. An Error with status 403 matches it.
	ErrForbidden = errors.New("permit: forbidden")

	// ErrRateLimited means that the API or the PDP got too many requests and refused this one. An
	// Error with status 429 matches it.
	ErrRateLimited = errors.New("permit: rate limited")

	// ErrValidation means that the API or the PDP did not accept a field of the request, such as
	// a missing field or a key with a character that a key may not hold. An Error with status 422
	// matches it, and lists the fields in [Error.Validation] when the reply lists them, as the
	// API's does; a PDP can answer a 422 with a text instead, which is in [Error.Body].
	ErrValidation = errors.New("permit: validation failed")

	// ErrContainerPDPOnly means that only the PDP container serves the request's route, and the
	// PDP that the client calls, such as the cloud PDP, does not.
	ErrContainerPDPOnly = errors.New("permit: only the PDP container serves this route")

	// ErrInvalidConfig means that an option of the client or an argument of a call is not one the
	// SDK can use. The call sends no request.
	ErrInvalidConfig = errors.New("permit: invalid configuration")

	// ErrMalformedDecision means that the PDP answered a check with a reply that is not a valid
	// decision, or a call for the permissions of a user, for the users that may do an action,
	// for tenants or of the AuthZEN API with a reply that is not of the shape the call reads.
	ErrMalformedDecision = errors.New("permit: malformed decision")

	// ErrClosed means that the call started after the client was closed.
	ErrClosed = errors.New("permit: the client is closed")
)

// Error is the error of a call whose request failed: the API or the PDP answered with an error
// status, the SDK could not decode a reply, or the request got no reply. Such a call returns it,
// or an error that wraps it. Check what failed with [errors.Is] and a sentinel such as
// [ErrNotFound], and read the fields with [errors.AsType] and the type *Error, or with
// [errors.As].
//
// When the SDK creates an Error, it replaces each credential it finds in the fields that come
// from the reply and in the text of Err with a marker: the client's API key when it has at least
// 16 bytes; the credentials of at least 8 bytes that the client's calls sent in the secret of a
// proxy config or in the bearer token of the webhook of an Elements config, or returned in the
// secret of an API key, in the secret of a proxy config or in the configurations of the PDPs of
// the statistics of an environment or of the list of its PDP configs; Permit API keys;
// Authorization header values; and the values of JSON fields that name a credential, such as
// secret, token, password or api_key. The client keeps no other value that its calls returned,
// such as the credentials of a login to Permit Elements or an attribute password of a user: a
// later Error that holds one outside such a JSON field shows it as it is. Then it cuts each of
// Code, Title, Detail, RequestID and SupportLink, and each text of Validation, to at most 1 KiB:
// a longer one is cut where a character starts and ends with "...".
type Error struct {
	// Op is the ID of the operation that failed, as the Permit API's specification names it,
	// such as get_user.
	Op string

	// Method is the HTTP method of the request, such as GET.
	Method string

	// Route is the request's route template, such as /v2/facts/{proj_id}/{env_id}/users/{user_id}:
	// its path before the SDK filled in the parameters, which can be the keys of your objects.
	Route string

	// StatusCode is the HTTP status of the reply, or 0 when the request got no reply.
	StatusCode int

	// Code is the error code of the API's error body, such as NOT_FOUND.
	Code string

	// Title is the title of the API's error body.
	Title string

	// Detail is what went wrong, as the reply says: the message of the API's error body, its
	// explanation of the error, the detail string of a body such as {"detail": "Not Found"}, or
	// the first 10 fields of Validation, each with its message, and how many more failed, joined
	// by "; ". It is empty when the body says none of these, such as an HTML page.
	Detail string

	// Validation holds the fields that failed validation, in the order of the detail list of the
	// reply's body, as the body of a 422 holds them, such as
	// {"detail": [{"loc": ["body", "email"], "msg": "...", "type": "..."}]}: each with its
	// location, its message and its type. It is nil when the body has no such list.
	Validation []ValidationError

	// RequestID is the id field of the API's error body, or, when the body has none, the
	// reply's X-Request-ID header: the ID that Permit's support can find the request by.
	RequestID string

	// SupportLink is the support_link field of the API's error body, the URL of a page about the
	// error, or empty when the body has none.
	SupportLink string

	// AdditionalInfo is the additional_info field of the API's error body, any JSON value that the
	// API adds about the error, with each number as a json.Number, or nil when the body has none.
	// The SDK does not cut it.
	AdditionalInfo any

	// Hint says what to check, for a failure whose likely cause the SDK knows, or is empty: for a
	// 401 or 403 of a PDP other than the cloud PDP, that the PDP may run with another API key;
	// for a 501 of the cloud PDP, that it does not decide on ABAC policies, though at the time of
	// this release it denies a check that only such a policy allows, and answers no 501; and for a
	// bulk check that the PDP answers with no decisions, that a PDP container older than 0.9.0
	// does so until its policy has loaded. It is text of the SDK, never of the reply.
	Hint string

	// Body is the body of a reply whose status is not in 200-299, cut to its first 8 KiB after
	// its credentials were replaced. The SDK reads at most 1 MiB of it. A JSON object or list that
	// is longer does not parse, so none of the other fields come from it, and Body is the marker
	// alone, the word REDACTED in square brackets. Body is empty for a reply in 200-299 and for a
	// request that got no reply. Error never prints it.
	Body []byte

	// Err is the cause, or nil: the error of a request that got no reply, such as a canceled
	// context or a refused connection, or the reason the SDK could not decode a reply. Check it
	// with errors.Is and errors.As on the Error: its text may differ from the cause's.
	Err error
}

// Error returns the operation, the method and route of the request, the status and code of the
// reply, the reply's detail or else its title, the cause and the hint, each that is set, after
// "permit:". It never returns the body.
func (e *Error) Error() string {
	if e == nil {
		return "permit: <nil>"
	}
	var b strings.Builder
	b.WriteString("permit")
	if e.Op != "" {
		b.WriteString(": " + e.Op)
	}
	if request := strings.TrimSpace(e.Method + " " + e.Route); request != "" {
		b.WriteString(": " + request)
	}
	var status string
	if e.StatusCode != 0 {
		status = "status " + strconv.Itoa(e.StatusCode)
	}
	if reply := strings.TrimSpace(status + " " + e.Code); reply != "" {
		b.WriteString(": " + reply)
	}
	if detail := cmp.Or(e.Detail, e.Title); detail != "" {
		b.WriteString(": " + detail)
	}
	if e.Err != nil {
		b.WriteString(": " + e.Err.Error())
	}
	if e.Hint != "" {
		b.WriteString(": " + e.Hint)
	}
	return b.String()
}

// Unwrap returns Err, so that [errors.Is] and [errors.As] reach the cause.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Is reports whether target is the sentinel of e's status: [ErrNotFound] for 404, unless Err is
// or wraps [ErrContainerPDPOnly], [ErrConflict] for 409, [ErrUnauthorized] for 401,
// [ErrForbidden] for 403, [ErrRateLimited] for 429 and [ErrValidation] for 422. [errors.Is] calls
// it, and then checks Err. Any other status, such as 400 or 500, matches no sentinel: read
// StatusCode.
func (e *Error) Is(target error) bool {
	if e == nil {
		return false
	}
	switch target {
	case ErrNotFound:
		return e.StatusCode == http.StatusNotFound && !errors.Is(e.Err, ErrContainerPDPOnly)
	case ErrConflict:
		return e.StatusCode == http.StatusConflict
	case ErrUnauthorized:
		return e.StatusCode == http.StatusUnauthorized
	case ErrForbidden:
		return e.StatusCode == http.StatusForbidden
	case ErrRateLimited:
		return e.StatusCode == http.StatusTooManyRequests
	case ErrValidation:
		return e.StatusCode == http.StatusUnprocessableEntity
	default:
		return false
	}
}

// ValidationError is one field that failed validation, as an entry of the detail list of the body
// of a 422 says it, the ValidationError schema of the API's spec. It is not an error: an [Error]
// lists them in its Validation field.
type ValidationError struct {
	// Loc is where the field is in the request, such as ["body", "email"] or
	// ["body", "0", "key"]: each value of the entry's loc list, a string as it is, and any other
	// value, such as the index of a list item, as its JSON text.
	Loc []string

	// Msg says why the field failed, such as "field required".
	Msg string

	// Type names the kind of failure, such as value_error.missing.
	Type string
}

// The hints of Error.Hint.
const (
	// hintPDPKey is the hint of a 401 or a 403 of a PDP other than the cloud PDP.
	hintPDPKey = "the PDP may run with an API key other than the client's: start it with the " +
		"client's API key in PDP_API_KEY"

	// hintCloudPDPPolicy is the hint of a 501 of the cloud PDP.
	hintCloudPDPPolicy = "the cloud PDP does not decide on ABAC policies: run the PDP " +
		"container and give its URL to WithPDPURL"

	// hintNoDecisions is the hint of a bulk check that the PDP answers with no decisions.
	hintNoDecisions = "a PDP container older than 0.9.0 answers no decisions when its policy " +
		"engine gives no bulk result, such as before its policy has loaded: check the PDP's logs"
)

// maxErrorBody is the most bytes of a reply's body that an Error keeps.
const maxErrorBody = 8 << 10

// maxErrorField is the most bytes of each text that an Error reads from a reply's body.
const maxErrorField = 1 << 10

// cutMarker ends a text that an Error cut.
const cutMarker = "..."

// call names the request of a call, for the Error that the call returns.
type call struct {
	// op is the operation's ID in the API's specification.
	op string

	// method is the HTTP method.
	method string

	// route is the route template, never the path with the parameters filled in.
	route string
}

// newError returns an Error for c with status.
func (c call) newError(status int) *Error {
	return &Error{Op: c.op, Method: c.method, Route: c.route, StatusCode: status}
}

// replyError returns the Error for reply, a reply to c. When its status is not in 200-299, it
// reads Code, Title, Detail, Validation, RequestID, SupportLink and AdditionalInfo from the body,
// RequestID from the reply's X-Request-ID header when the body has none, and keeps a copy of the
// body in Body, as keptBody returns it. It replaces the credentials of secrets, which may be nil,
// and those that redact.Scrub finds, in all of them before it cuts each text to 1 KiB, and in Body
// and AdditionalInfo also the values of sensitiveFields, the fields of the route's body that hold
// credentials. A status of 0 or in 200-299 keeps nothing of the reply.
func (c call) replyError(reply transport.Reply, secrets *redact.Set,
	sensitiveFields []string,
) *Error {
	e := c.newError(reply.Status)
	if reply.Status == 0 || isSuccess(reply.Status) {
		return e
	}
	clean := func(text string) string { return cut(redact.ScrubString(secrets, text)) }
	if details, ok := wire.DecodeErrorBody(reply.Body); ok {
		e.Code = clean(details.ErrorCode)
		e.Title = clean(details.Title)
		e.Detail = clean(details.Summary())
		e.Validation = validationErrors(details.Validation, clean)
		e.RequestID = clean(details.ID)
		e.SupportLink = clean(details.SupportLink)
		e.AdditionalInfo = additionalInfo(details.AdditionalInfo, secrets, sensitiveFields)
	}
	if e.RequestID == "" {
		e.RequestID = clean(reply.RequestID)
	}
	e.Body = keptBody(reply, secrets, sensitiveFields)
	return e
}

// keptBody returns what an Error keeps of the body of reply: a copy of its first 8 KiB, after
// redact.Scrub replaced the credentials of secrets and sensitiveFields in it. Scrub finds the
// credentials of a JSON body by the names of its keys, which takes the whole body, so of one that
// was cut, which starts as an object or a list, keptBody returns redact.Marker alone.
func keptBody(reply transport.Reply, secrets *redact.Set, sensitiveFields []string) []byte {
	if first := firstByte(reply.Body); reply.BodyCut && (first == '{' || first == '[') {
		return []byte(redact.Marker)
	}
	scrubbed := redact.Scrub(secrets, reply.Body, sensitiveFields...)
	return bytes.Clone(scrubbed[:min(len(scrubbed), maxErrorBody)])
}

// validationErrors returns entries, the detail list of an error body, as Error.Validation holds
// them, with clean applied to each text, or nil when there are none.
func validationErrors(entries []wire.ValidationError, clean func(string) string,
) []ValidationError {
	if len(entries) == 0 {
		return nil
	}
	fields := make([]ValidationError, 0, len(entries))
	for _, entry := range entries {
		var loc []string
		for _, part := range entry.Parts() {
			loc = append(loc, clean(part))
		}
		fields = append(fields, ValidationError{
			Loc: loc, Msg: clean(entry.Msg), Type: clean(entry.Type),
		})
	}
	return fields
}

// additionalInfo returns raw, the additional_info of an error body, as a JSON value with each
// number as a json.Number, after it replaced the credentials in it as redact.Scrub does with
// secrets and sensitiveFields; or nil when raw is nil. When Scrub keeps nothing of raw, it returns
// redact.Marker.
func additionalInfo(raw []byte, secrets *redact.Set, sensitiveFields []string) any {
	if raw == nil {
		return nil
	}
	var info any
	if err := wire.Decode(redact.Scrub(secrets, raw, sensitiveFields...), &info); err != nil {
		return redact.Marker
	}
	return info
}

// cut returns text, or, when text has more than maxErrorField bytes, its start, cut where a
// character starts, and cutMarker, which together have at most maxErrorField bytes.
func cut(text string) string {
	if len(text) <= maxErrorField {
		return text
	}
	end := maxErrorField - len(cutMarker)
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + cutMarker
}

// decodeError returns the Error for a reply to c with status whose body is not a valid model,
// such as models.UserRead. The decoder's error can quote the body, so the Error names the model
// only and keeps nothing of the body.
func (c call) decodeError(status int, model string) *Error {
	e := c.newError(status)
	e.Err = errors.New("the reply is not a valid " + model)
	return e
}

// malformedDecision returns the Error for a reply to c, a decision of the PDP, with status in
// 200-299, that is not a valid decision, as why says. It matches ErrMalformedDecision, and keeps
// nothing of the body, as decodeError does.
func (c call) malformedDecision(status int, why string) *Error {
	e := c.newError(status)
	e.Err = fmt.Errorf("%w: %s", ErrMalformedDecision, why)
	return e
}

// transportError returns the Error for a request of c that got no reply, such as one whose
// connection failed or whose context ended. Err wraps cause, so that [errors.Is] finds
// context.DeadlineExceeded and [errors.As] finds a *url.Error. The text of Err is the text of
// cause, without the URL of a *url.Error, whose path can hold the keys of the caller's objects,
// and with the credentials of secrets, which may be nil, and those that redact.Scrub finds
// replaced.
func (c call) transportError(cause error, secrets *redact.Set) *Error {
	e := c.newError(0)
	if cause == nil {
		return e
	}
	e.Err = &scrubbedError{text: redact.ScrubString(secrets, causeText(cause)), cause: cause}
	return e
}

// isSuccess reports whether status is in 200-299.
func isSuccess(status int) bool {
	return status >= 200 && status <= 299
}

// causeText returns the text of err, or, when err is or wraps a *url.Error, a text without its
// URL: the text of the error that the *url.Error wraps, else its Op, else "the request failed".
func causeText(err error) string {
	urlErr, ok := errors.AsType[*url.Error](err)
	switch {
	case !ok:
		return err.Error()
	case urlErr.Err != nil:
		return urlErr.Err.Error()
	default:
		return cmp.Or(urlErr.Op, "the request failed")
	}
}

// scrubbedError wraps an error with a text that has its credentials replaced.
type scrubbedError struct {
	text  string
	cause error
}

func (e *scrubbedError) Error() string { return e.text }

func (e *scrubbedError) Unwrap() error { return e.cause }

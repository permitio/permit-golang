package wire

import (
	"net/url"
	"slices"
	"strconv"
)

// deprecatedParams are the query parameters that the API's spec marks deprecated, on every
// operation that has them, sorted. A Query never sends them. TestRepositoryDeprecatedParams, in
// the tools module, checks this list against the specs.
var deprecatedParams = []string{"detailed", "include_total_count", "return_deleted"}

// DeprecatedParams returns the query parameters that a Query never sends, sorted.
func DeprecatedParams() []string {
	return slices.Clone(deprecatedParams)
}

// Query is the query of a request. Each Add method adds a parameter of one type, and leaves out
// a parameter that is not set, a nil pointer or an empty list, so that a filter the caller did
// not set is never sent. A parameter that the API marks deprecated, one of [DeprecatedParams],
// is never sent either. The zero Query is empty and ready to use.
type Query struct {
	values url.Values
}

// AddBool adds the parameter name as true or false, unless value is nil.
func (q *Query) AddBool(name string, value *bool) {
	if value != nil {
		q.add(name, strconv.FormatBool(*value))
	}
}

// AddInt adds the parameter name as the decimal digits of value, unless value is nil.
func (q *Query) AddInt(name string, value *int64) {
	if value != nil {
		q.add(name, strconv.FormatInt(*value, 10))
	}
}

// AddFloat adds the parameter name as the text that [FormatFloat] gives for value, unless value
// is nil.
func (q *Query) AddFloat(name string, value *float64) {
	if value != nil {
		q.add(name, FormatFloat(*value))
	}
}

// AddString adds the parameter name with value, unless value is nil. A pointer to the empty
// string adds the parameter with an empty value.
func (q *Query) AddString(name string, value *string) {
	if value != nil {
		q.add(name, *value)
	}
}

// AddStrings adds the parameter name once for each of values, in order, such as user=a&user=b,
// the form the API reads a list in. An empty list adds nothing.
func (q *Query) AddStrings(name string, values []string) {
	for _, v := range values {
		q.add(name, v)
	}
}

// Clone returns a new Query that holds a copy of the parameters of q, so that adding to either
// leaves the other as it is. The Clone of a nil Query is empty.
func (q *Query) Clone() *Query {
	if q == nil {
		return &Query{}
	}
	values := make(url.Values, len(q.values))
	for name, v := range q.values {
		values[name] = slices.Clone(v)
	}
	return &Query{values: values}
}

// add adds the parameter name with value, unless the API marks name deprecated.
func (q *Query) add(name, value string) {
	if slices.Contains(deprecatedParams, name) {
		return
	}
	if q.values == nil {
		q.values = url.Values{}
	}
	q.values.Add(name, value)
}

// Encode returns the query without the "?": its parameters sorted by name, the values of one
// name in the order they were added, each name and value escaped with url.QueryEscape. It
// returns "" for an empty query.
func (q *Query) Encode() string {
	return q.values.Encode()
}

// FormatFloat returns f as a query sends it: the shortest decimal that reads back as the same
// float64, without an exponent, such as 0.1, 9007199254740992 or 0.0000001. NaN and the infinities
// are NaN, +Inf and -Inf, which the API does not read as numbers: a caller must reject them before
// it sends the request.
func FormatFloat(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

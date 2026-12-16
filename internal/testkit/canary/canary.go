// Package canary makes fake Permit API keys and finds them in output, so that a test can prove a
// key never reaches a log, an error or a printed value. It is for tests only.
package canary

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// Prefix starts every fake Permit API key. The repository's secret scan ignores keys that start
// with it.
const Prefix = "permit_key_FAKE"

// keyLength is the length of every key that Key returns.
const keyLength = 64

// maxLabel is the longest label Key takes: the key holds Prefix, the label and at least one zero.
const maxLabel = keyLength - len(Prefix) - 1

// Key returns a fake Permit API key for label: Prefix, then label, then zeros up to 64
// characters. The label tells the keys of a test apart, so it holds 1 to 48 ASCII letters and
// digits; Key panics on any other label, as regexp.MustCompile does on a bad pattern, because the
// label is a literal in a test.
func Key(label string) string {
	if !validLabel(label) {
		panic(fmt.Sprintf("canary.Key(%q): the label must be 1 to %d ASCII letters and digits",
			label, maxLabel))
	}
	return Prefix + label + strings.Repeat("0", keyLength-len(Prefix)-len(label))
}

func validLabel(label string) bool {
	if label == "" || len(label) > maxLabel {
		return false
	}
	for _, c := range []byte(label) {
		letter := 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
		digit := '0' <= c && c <= '9'
		if !letter && !digit {
			return false
		}
	}
	return true
}

// Scanner is an io.Writer that looks for secrets in everything written to it, also a secret that
// one write starts and a later write ends. Write to it what a test must keep free of secrets,
// such as a logger's output or an error formatted with %+v, then call Check. It is safe for
// concurrent use.
type Scanner struct {
	secrets []string

	mu      sync.Mutex
	tail    []byte
	written int64
	found   map[string]bool
}

// NewScanner returns a Scanner that looks for each of secrets.
func NewScanner(secrets ...string) *Scanner {
	return &Scanner{secrets: secrets, found: map[string]bool{}}
}

// Write looks for the secrets in p and in the bytes before it that could start one. It never
// fails.
func (s *Scanner) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.written += int64(len(p))
	window := append(s.tail, p...)
	longest := 0
	for _, secret := range s.secrets {
		if secret != "" && bytes.Contains(window, []byte(secret)) {
			s.found[secret] = true
		}
		longest = max(longest, len(secret))
	}
	// The tail keeps enough of the stream to hold a secret that the next write ends.
	keep := min(len(window), longest)
	s.tail = bytes.Clone(window[len(window)-keep:])
	return len(p), nil
}

// Check fails the test for each secret that was written to the scanner. So that a test cannot
// pass without checking anything, it also fails the test when the scanner has no secrets, has
// an empty secret, or was given no bytes to scan.
func (s *Scanner) Check(tb testing.TB) {
	tb.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.secrets) == 0 {
		tb.Errorf("canary: the scanner has no secrets to look for")
	}
	for i, secret := range s.secrets {
		switch {
		case secret == "":
			tb.Errorf("canary: secret %d of the scanner is empty", i)
		case s.found[secret]:
			tb.Errorf("canary: the output has secret %d, %q", i, secret)
		}
	}
	if s.written == 0 {
		tb.Errorf("canary: nothing was written to the scanner, so it found no secret")
	}
}

// Holds reports whether v holds secret at any depth: in a string or a byte slice that contains
// it, through pointers, interfaces, the fields of structs, the unexported ones too, the items of
// slices and arrays, and the keys and the values of maps. A test calls it to prove that a value
// that the SDK returns never read a secret, which printing the value cannot show when its type
// prints a marker in place of the secret. Holds does not call the value's methods. An empty
// secret is in no value, so Holds reports false for it.
func Holds(v any, secret string) bool {
	return secret != "" && holds(reflect.ValueOf(v), secret)
}

// holds reports whether v holds secret, as Holds says.
func holds(v reflect.Value, secret string) bool {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		return !v.IsNil() && holds(v.Elem(), secret)
	case reflect.Struct:
		for _, field := range v.Fields() {
			if holds(field, secret) {
				return true
			}
		}
	case reflect.Slice, reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 && v.Kind() == reflect.Slice {
			return bytes.Contains(v.Bytes(), []byte(secret))
		}
		for i := range v.Len() {
			if holds(v.Index(i), secret) {
				return true
			}
		}
	case reflect.Map:
		for entry := v.MapRange(); entry.Next(); {
			if holds(entry.Key(), secret) || holds(entry.Value(), secret) {
				return true
			}
		}
	case reflect.String:
		return strings.Contains(v.String(), secret)
	default:
	}
	return false
}

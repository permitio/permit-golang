package mockpermit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/faketb"
	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
)

func TestExpectJSONPassesTheSameValue(t *testing.T) {
	for _, tt := range []struct{ body, want string }{
		{
			`{"a":1,"b":[true,null,"x",{"c":[]}]}`,
			"{ \"b\": [true, null, \"x\", {\"c\": []}],\n \"a\": 1 }",
		},
		{`{"key":"\u003c\u2028"}`, `{"key":"<` + fixtures.LineSeparator + `"}`},
		// Lone surrogates all decode to U+FFFD, as ExpectJSON's doc says.
		{fixtures.LoneSurrogateJSON, `"\udfff"`},
		{`[9007199254740993,-0,1e+300]`, `[9007199254740993,-0,1e+300]`},
	} {
		ft := faketb.New(t)
		Request{Method: "POST", RawPath: "/x", Body: []byte(tt.body)}.ExpectJSON(ft, tt.want)
		if got := ft.Take(); len(got) != 0 {
			t.Errorf("ExpectJSON(%s) of the body %s failed with %q, want a pass", tt.want, tt.body,
				got)
		}
	}
}

// TestExpectJSONIsExact checks values that differ, those that a lenient comparison mistakes for
// the same first, and that the failure shows the difference.
func TestExpectJSONIsExact(t *testing.T) {
	for _, tt := range []struct{ name, body, want, diff string }{
		{"2^53+1 rounded", `{"n":9007199254740993}`, `{"n":9007199254740992}`, "9007199254740993"},
		{"1.0 and 1", `{"n":1.0}`, `{"n":1}`, "1.0"},
		{"-0 and 0", `{"n":-0}`, `{"n":0}`, "-0"},
		{"null and missing", `{"a":null}`, `{}`, `"a"`},
		{"missing and null", `{}`, `{"a":null}`, `"a"`},
		{"empty string and null", `{"a":""}`, `{"a":null}`, `"a"`},
		{"array order", `[1,2]`, `[2,1]`, "1"},
		{"nested", `{"a":{"b":[{"key":"alice"}]}}`, `{"a":{"b":[{"key":"bob"}]}}`, `"alice"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ft := faketb.New(t)
			Request{Method: "PUT", RawPath: "/x", Body: []byte(tt.body)}.ExpectJSON(ft, tt.want)
			got := strings.Join(ft.Take(), "\n")
			prefix := "mockpermit: PUT /x: the body differs (-want +got):\n"
			if diff, ok := strings.CutPrefix(got, prefix); !ok || !strings.Contains(diff, tt.diff) {
				t.Errorf("ExpectJSON failed with %q, want %q and a diff with %s", got, prefix,
					tt.diff)
			}
		})
	}
}

// TestExpectJSONRejectsInexactJSON checks bodies that are not one JSON value, or that a decoder
// into a map would accept but loses part of. encoding/json words its syntax errors differently
// from one Go release to the next, so only the mock's own reasons are checked word for word.
func TestExpectJSONRejectsInexactJSON(t *testing.T) {
	for _, tt := range []struct{ name, body, want string }{
		{"empty", ``, ""},
		{"unclosed object", `{"a":1`, ""},
		{"unclosed array", `[1,2`, ""},
		{"bad array value", `[1,}]`, ""},
		{"bad key", `{1:2}`, ""},
		{"bad value after a key", `{"a":1,"b":}`, ""},
		{"two values", `{} {}`, "it has more after the first JSON value"},
		{"repeated key", `[{"b":{"c":1,"\u0063":2}}]`, `an object repeats the key "c"`},
		{"invalid UTF-8", "{\"a\":\"\xff\"}", "it is not valid UTF-8"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ft := faketb.New(t)
			Request{Method: "PATCH", RawPath: "/x", Body: []byte(tt.body)}.ExpectJSON(ft, `{}`)
			wantFailures(t, ft, "mockpermit: PATCH /x: the body is not exact JSON: "+tt.want)
			Request{Method: "PATCH", RawPath: "/x", Body: []byte(`{}`)}.ExpectJSON(ft, tt.body)
			wantFailures(t, ft, "mockpermit: ExpectJSON: want is not exact JSON: "+tt.want)
		})
	}
}

func TestExpectBytes(t *testing.T) {
	for name, tt := range map[string]struct{ golden, body, want string }{
		"the same bytes":  {"{\"key\":\"a\\u003cb\"}\n", `{"key":"a\u003cb"}`, ""},
		"the same value":  {"{\"key\":\"a\\u003cb\"}\n", `{"key":"a<b"}`, "the body differs from "},
		"the same length": {"{\"key\":\"a\"}\n", `{"key":"b"}`, "the body differs from "},
		"no final newline": {"{}", "{}", "does not end with a newline; a golden file holds the " +
			"body and then one newline"},
		"two final newlines": {"{}\n\n", "{}", "the body differs from "},
	} {
		t.Run(name, func(t *testing.T) {
			golden := filepath.Join(t.TempDir(), "x.golden")
			if err := os.WriteFile(golden, []byte(tt.golden), 0o600); err != nil {
				t.Fatal(err)
			}
			ft := faketb.New(t)
			Request{Method: "POST", RawPath: "/x", Body: []byte(tt.body)}.ExpectBytes(ft, golden)
			if tt.want == "" {
				wantFailures(t, ft)
			} else {
				wantFailures(t, ft, tt.want)
			}
		})
	}
	t.Run("missing file", func(t *testing.T) {
		ft := faketb.New(t)
		Request{}.ExpectBytes(ft, filepath.Join(t.TempDir(), "missing.golden"))
		wantFailures(t, ft, "mockpermit: ExpectBytes: open ")
	})
}

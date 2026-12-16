package models_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// TestUnsetStringOrListDoesNotEncode checks that an unset StringOrList in a field without
// omitzero fails to encode, rather than send a value that the caller did not set.
func TestUnsetStringOrListDoesNotEncode(t *testing.T) {
	got, err := models.StringOrList{}.MarshalJSON()
	if err == nil || err.Error() != "models: an unset StringOrList has no JSON value; tag its "+
		"field omitzero, so that encoding/json leaves the field out" {
		t.Errorf("MarshalJSON = %s, %v; want the error that says to tag its field omitzero", got,
			err)
	}
}

// TestStringOrListDecodes checks what each JSON value decodes to: a string as one string, an
// array of strings as a list, of one string and of none too, and null as unset, in place of a
// value that was set; and that a value that is set encodes back as it came.
func TestStringOrListDecodes(t *testing.T) {
	for _, tc := range []struct {
		data string
		want models.StringOrList
	}{
		{`"app"`, models.OneString("app")},
		{`""`, models.OneString("")},
		{`"\"\\<&>"`, models.OneString("\"\\<&>")},
		{`["app"]`, models.StringList("app")},
		{`["a","b"]`, models.StringList("a", "b")},
		{`[]`, models.StringList()},
		{`null`, models.StringOrList{}},
	} {
		got := models.StringList("before")
		if err := json.Unmarshal([]byte(tc.data), &got); err != nil || !got.Equal(tc.want) {
			t.Errorf("Unmarshal(%s) = %v, %v; want %v", tc.data, got.Values(), err,
				tc.want.Values())
			continue
		}
		if got.IsZero() {
			continue
		}
		if encoded, err := wire.Encode(got); err != nil || string(encoded) != tc.data {
			t.Errorf("%s decodes and encodes as %s, %v", tc.data, encoded, err)
		}
	}
}

// TestStringOrListRejects checks that a JSON value that is neither a string nor an array of
// strings is an error that says what a StringOrList takes, and leaves the value as it was.
func TestStringOrListRejects(t *testing.T) {
	for _, data := range []string{
		`1`, `{"a":"b"}`, `[null]`, `["a",2]`, `"a`, `["a"`,
	} {
		got := models.OneString("kept")
		err := got.UnmarshalJSON([]byte(data))
		if err == nil || !strings.HasPrefix(err.Error(), "models: a StringOrList is a JSON string "+
			"or a JSON array of strings") || !got.Equal(models.OneString("kept")) {
			t.Errorf("UnmarshalJSON(%s) = %v and the value %v, want an error and the value kept",
				data, err, got.Values())
		}
	}
}

// TestStringOrListAccessors checks Values, IsList, IsZero and Equal in each form, and that
// Values and StringList copy the strings, so that a change to either slice changes no value.
func TestStringOrListAccessors(t *testing.T) {
	for _, tc := range []struct {
		name         string
		v            models.StringOrList
		values       []string
		list, isZero bool
	}{
		{name: "unset", v: models.StringOrList{}, isZero: true},
		{name: "one", v: models.OneString("a"), values: []string{"a"}},
		{name: "list", v: models.StringList("a", "b"), values: []string{"a", "b"}, list: true},
		{name: "empty list", v: models.StringList(), values: []string{}, list: true},
	} {
		got := tc.v.Values()
		if !slices.Equal(got, tc.values) || (got == nil) != (tc.values == nil) ||
			tc.v.IsList() != tc.list || tc.v.IsZero() != tc.isZero || !tc.v.Equal(tc.v) {
			t.Errorf("%s: Values %q, IsList %t, IsZero %t; want %q, %t, %t", tc.name, got,
				tc.v.IsList(), tc.v.IsZero(), tc.values, tc.list, tc.isZero)
		}
	}
	for _, pair := range [][2]models.StringOrList{
		{models.OneString("a"), models.StringList("a")},
		{models.StringOrList{}, models.StringList()},
		{models.StringOrList{}, models.OneString("")},
		{models.StringList("a", "b"), models.StringList("b", "a")},
		{models.StringList("a"), models.StringList("a", "a")},
	} {
		if pair[0].Equal(pair[1]) || pair[1].Equal(pair[0]) {
			t.Errorf("%v (list %t) and %v (list %t) are Equal, want them to differ",
				pair[0].Values(), pair[0].IsList(), pair[1].Values(), pair[1].IsList())
		}
	}
	given := []string{"a", "b"}
	v := models.StringList(given...)
	given[0] = "changed"
	v.Values()[1] = "changed"
	if !v.Equal(models.StringList("a", "b")) {
		t.Errorf("a change to the slice given to StringList or returned by Values changed the "+
			"value to %q", v.Values())
	}
}

// FuzzStringOrList decodes data into a StringOrList with json.Unmarshal, encodes it with
// wire.Encode and decodes the result: the value keeps its form and its strings, and the second
// encoding is the first byte for byte.
func FuzzStringOrList(f *testing.F) {
	for _, seed := range []string{
		`"a"`, `""`, `[]`, `["a"]`, `["a","b"]`, `null`, `1`, `[1]`, `" "`, `["<&>"]`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var first models.StringOrList
		if json.Unmarshal(data, &first) != nil || first.IsZero() {
			return
		}
		encoded, err := wire.Encode(first)
		if err != nil {
			t.Fatalf("%s decodes, and does not encode: %v", data, err)
		}
		var second models.StringOrList
		if err = json.Unmarshal(encoded, &second); err != nil || !second.Equal(first) {
			t.Fatalf("%s encodes as %s, which decodes to %q (list %t), %v; want %q (list %t)",
				data, encoded, second.Values(), second.IsList(), err, first.Values(),
				first.IsList())
		}
		again, err := wire.Encode(second)
		if err != nil || !bytes.Equal(again, encoded) {
			t.Fatalf("%s encodes as %s, and then as %s, %v", data, encoded, again, err)
		}
	})
}

package models_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// update is the body of an update with one Optional field, tagged as every Optional field is.
type update[T any] struct {
	Description models.Optional[T] `json:"description,omitzero"`
}

// item is a struct that an Optional holds.
type item struct {
	Key string `json:"key"`
}

// readGolden returns the lines of testdata/golden/<name>. A golden file holds one body on each
// line, and ends with a newline.
func readGolden(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "golden", name))
	if err != nil {
		t.Fatal(err)
	}
	text, ok := strings.CutSuffix(string(data), "\n")
	if !ok {
		t.Fatalf("testdata/golden/%s does not end with a newline", name)
	}
	return strings.Split(text, "\n")
}

// checkOptionalGolden checks the bodies of an update[T] that is unset, null, holds empty and
// holds value against the lines of testdata/golden/optional-<kind>.golden: wire.Encode, the
// encoder of the SDK's request bodies, writes each as its line, and each line decodes back into
// its body.
func checkOptionalGolden[T any](t *testing.T, kind string, empty, value T) {
	t.Helper()
	bodies := []update[T]{
		{},
		{Description: models.Null[T]()},
		{Description: models.Some(empty)},
		{Description: models.Some(value)},
	}
	name := "optional-" + kind + ".golden"
	want := readGolden(t, name)
	if len(want) != len(bodies) {
		t.Fatalf("testdata/golden/%s has %d lines, want %d: unset, null, empty and a value",
			name, len(want), len(bodies))
	}
	for i, body := range bodies {
		got, err := wire.Encode(body)
		if err != nil {
			t.Errorf("Encode of the body on line %d of %s: %v", i+1, name, err)
			continue
		}
		if string(got) != want[i] {
			t.Errorf("Encode = %s, want %s, line %d of %s", got, want[i], i+1, name)
		}
		var decoded update[T]
		if err := json.Unmarshal([]byte(want[i]), &decoded); err != nil {
			t.Errorf("line %d of %s does not decode: %v", i+1, name, err)
			continue
		}
		if !decoded.Description.Equal(body.Description) {
			t.Errorf("line %d of %s decodes to another state or value", i+1, name)
		}
	}
}

func TestOptionalGolden(t *testing.T) {
	t.Run("string", func(t *testing.T) {
		checkOptionalGolden(t, "string", "", "v")
	})
	t.Run("int", func(t *testing.T) {
		checkOptionalGolden(t, "int", int64(0), fixtures.TwoPow53Plus1)
	})
	t.Run("bool", func(t *testing.T) {
		checkOptionalGolden(t, "bool", false, true)
	})
	t.Run("map", func(t *testing.T) {
		checkOptionalGolden(t, "map", map[string]any{}, map[string]any{"k": "v"})
	})
	t.Run("slice", func(t *testing.T) {
		checkOptionalGolden(t, "slice", []string{}, []string{"v"})
	})
	t.Run("struct", func(t *testing.T) {
		checkOptionalGolden(t, "struct", item{}, item{Key: "v"})
	})
}

// TestOptionalEqual checks that Equal tells apart the four states of an Optional[string], unset,
// null, the empty string and a value, and that each equals another Optional built the same way.
func TestOptionalEqual(t *testing.T) {
	states := map[string]func() models.Optional[string]{
		"unset":     func() models.Optional[string] { return models.Optional[string]{} },
		"null":      models.Null[string],
		`Some("")`:  func() models.Optional[string] { return models.Some("") },
		`Some("a")`: func() models.Optional[string] { return models.Some("a") },
	}
	for aName, a := range states {
		for bName, b := range states {
			if got, want := a().Equal(b()), aName == bName; got != want {
				t.Errorf("%s.Equal(%s) = %t, want %t", aName, bName, got, want)
			}
		}
	}
}

// TestOptionalEqualComparesValuesDeeply checks that Equal compares the maps that two Optionals
// hold by their content, with a json.Number unequal to the string of its digits.
func TestOptionalEqualComparesValuesDeeply(t *testing.T) {
	attributes := func(n any, tags ...any) models.Attributes {
		return models.Attributes{"n": n, "tags": append([]any{}, tags...)}
	}
	one := models.Some(attributes(json.Number("1"), "a"))
	if !one.Equal(models.Some(attributes(json.Number("1"), "a"))) {
		t.Error("two Optionals that hold equal Attributes are unequal")
	}
	for name, other := range map[string]models.Optional[models.Attributes]{
		"a string for 1":   models.Some(attributes("1", "a")),
		"one more element": models.Some(attributes(json.Number("1"), "a", "b")),
	} {
		if one.Equal(other) {
			t.Errorf("Some(n 1, tags [a]).Equal of %s = true, want false", name)
		}
	}
}

func TestUnsetOptionalWithoutOmitzeroFailsToEncode(t *testing.T) {
	got, err := wire.Encode(struct {
		Description models.Optional[string] `json:"description"`
	}{})
	if err == nil || !strings.Contains(err.Error(), "tag its field omitzero") {
		t.Errorf("Encode = %s, %v; want an error that says to tag the field omitzero, not null "+
			"in place of leaving the field out", got, err)
	}
}

func TestSomeNeverSendsNull(t *testing.T) {
	for name, body := range map[string]any{
		"a nil slice":   update[[]string]{Description: models.Some([]string(nil))},
		"a nil pointer": update[*item]{Description: models.Some[*item](nil)},
	} {
		got, err := wire.Encode(body)
		if err == nil {
			t.Errorf("Some of %s: Encode = %s, nil; want an error, as only Null sends null",
				name, got)
			continue
		}
		if !strings.Contains(err.Error(), "use Null to send null") {
			t.Errorf("Some of %s: Encode returned %q, which does not say to use Null", name,
				err)
		}
	}
}

// pointerMarshaler encodes through a MarshalJSON on its pointer, as a hand-written union does.
type pointerMarshaler struct{ n int }

func (p *pointerMarshaler) MarshalJSON() ([]byte, error) {
	return []byte(`{"n":` + strconv.Itoa(p.n) + `}`), nil
}

// TestSomeUsesAPointerMarshaler checks that an Optional encodes its value as a field of the same
// type does, also when the type's MarshalJSON is on its pointer.
func TestSomeUsesAPointerMarshaler(t *testing.T) {
	body := update[pointerMarshaler]{Description: models.Some(pointerMarshaler{n: 5})}
	data, err := wire.Encode(body)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"description":{"n":5}}`; string(data) != want {
		t.Errorf("Encode = %s, want %s", data, want)
	}
}

// TestOptionalDecodeErrorNamesItsType checks that a value that does not decode says what type it
// was for.
func TestOptionalDecodeErrorNamesItsType(t *testing.T) {
	var got update[int64]
	err := json.Unmarshal([]byte(`{"description":"x"}`), &got)
	if err == nil || !strings.Contains(err.Error(), "Optional[int64]") {
		t.Errorf("the error is %v, want one that names Optional[int64]", err)
	}
}

// hostile is an update body with values that a careless encoder or decoder changes.
type hostile struct {
	Big        models.Optional[int64]   `json:"big,omitzero"`
	Zero       models.Optional[float64] `json:"zero,omitzero"`
	Huge       models.Optional[float64] `json:"huge,omitzero"`
	Text       models.Optional[string]  `json:"text,omitzero"`
	Value      models.Optional[any]     `json:"value,omitzero"`
	Attributes models.Attributes        `json:"attributes,omitzero"`
}

func TestHostileValuesSurviveDecodeAndEncode(t *testing.T) {
	numbers := map[string]any{
		"big":  json.Number("9007199254740993"),
		"zero": json.Number("-0"),
		"huge": json.Number("1e300"),
	}
	attributes := models.Attributes{"text": fixtures.HTMLSpecial + fixtures.LineSeparator}
	maps.Copy(attributes, numbers)
	text := fixtures.HTMLSpecial + fixtures.LineSeparator + "é"
	body := hostile{
		Big:        models.Some(fixtures.TwoPow53Plus1),
		Zero:       models.Some(fixtures.NegativeZero()),
		Huge:       models.Some(fixtures.Huge),
		Text:       models.Some(text),
		Value:      models.Some[any](numbers),
		Attributes: attributes,
	}
	want := readGolden(t, "hostile.golden")[0]
	sent, err := wire.Encode(body)
	if err != nil {
		t.Fatal(err)
	}
	if string(sent) != want {
		t.Errorf("Encode = %s, want %s", sent, want)
	}

	var got hostile
	if err = json.Unmarshal([]byte(want), &got); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(body, got); diff != "" {
		t.Errorf("the body decodes to other values (-want +got):\n%s", diff)
	}

	// The second encoding also tells -0 from 0, which are equal.
	again, err := wire.Encode(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != want {
		t.Errorf("the decoded body encodes as %s, want %s", again, want)
	}
}

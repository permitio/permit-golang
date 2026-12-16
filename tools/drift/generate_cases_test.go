package drift

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/redact"
	"github.com/permitio/permit-golang/v2/models"
)

// The types below are the models of the tests' fixture spec, testdata/spec.json: each type
// maps to the schema of its name, with the fields of the schema's properties, or differs from it
// as its comment says.

// Color is the enum Color.
type Color string

// Shade is an enum that no schema of components.schemas describes, as an inline enum of strings
// is: no row maps it.
type Shade string

// Scope is Scope.
type Scope struct {
	OrganizationID string `json:"organization_id"`
	ProjectID      string `json:"project_id,omitzero"`
}

// ScopeWithoutProject is Scope without the property project_id.
type ScopeWithoutProject struct {
	OrganizationID string `json:"organization_id"`
}

// ScopeWithNumbers is Scope with the IDs as numbers.
type ScopeWithNumbers struct {
	OrganizationID int `json:"organization_id"`
	ProjectID      int `json:"project_id,omitzero"`
}

// Thing is Thing.
type Thing struct {
	Attributes models.Attributes       `json:"attributes,omitzero"`
	Audience   any                     `json:"audience,omitzero"`
	Color      Color                   `json:"color,omitzero"`
	Count      int                     `json:"count"`
	CreatedAt  models.Time             `json:"created_at,omitzero"`
	Enabled    bool                    `json:"enabled,omitzero"`
	Key        string                  `json:"key"`
	Labels     map[string]string       `json:"labels,omitzero"`
	Note       models.Optional[string] `json:"note,omitzero"`
	ParentID   string                  `json:"parent_id,omitzero"`
	Ratio      float64                 `json:"ratio,omitzero"`
	Roles      map[string]string       `json:"roles,omitzero"`
	Scope      Scope                   `json:"scope,omitzero"`
	Tags       []string                `json:"tags,omitzero"`
}

// unencodable is a type that encoding/json cannot encode.
type unencodable struct {
	C chan int `json:"c"`
}

// Node is Node.
type Node struct {
	Children []Node `json:"children,omitzero"`
	Key      string `json:"key"`
	Parent   *Node  `json:"parent,omitzero"`
}

// The types below are Note, whose property note allows null, each with a field of another kind.

// NoteOptional holds note in an Optional, which keeps null.
type NoteOptional struct {
	Note models.Optional[string] `json:"note,omitzero"`
}

// NotePlain holds note in a string tagged omitzero, which leaves null out.
type NotePlain struct {
	Note string `json:"note,omitzero"`
}

// NotePointer holds note in a pointer without omitzero, which keeps null.
type NotePointer struct {
	Note *string `json:"note"`
}

// NoteRequired holds note in a string without omitzero, which writes null back as "".
type NoteRequired struct {
	Note string `json:"note"`
}

// NoteThatLoses holds note in an Optional, and does not encode it.
type NoteThatLoses struct {
	Note models.Optional[string] `json:"note,omitzero"`
}

// MarshalJSON leaves out Note.
func (NoteThatLoses) MarshalJSON() ([]byte, error) {
	return []byte("{}"), nil
}

// The types below are Key, whose property secret is a credential.

// KeySecret holds secret in a models.Secret, which encodes as the marker.
type KeySecret struct {
	Secret models.Secret `json:"secret,omitzero"`
}

// KeyPlain holds secret in a string, which encodes the credential as it is.
type KeyPlain struct {
	Secret string `json:"secret"`
}

// ConfigSecret holds secret in a models.ProxySecret, which encodes as the marker in place of each
// credential, a string or an object of them.
type ConfigSecret struct {
	Secret models.ProxySecret `json:"secret"`
}

// Keys holds KeySecret below other types, and KeyPlain.
type Keys struct {
	ByKey map[string]KeySecret                `json:"by_key"`
	List  []KeySecret                         `json:"list"`
	One   *KeySecret                          `json:"one"`
	Opt   models.Optional[KeySecret]          `json:"opt,omitzero"`
	Plain KeyPlain                            `json:"plain"`
	Pairs [1]map[string]models.Optional[bool] `json:"pairs"`
}

// Notes holds NotePlain below other types.
type Notes struct {
	Any   any                                `json:"any"`
	ByKey map[string]NotePlain               `json:"by_key"`
	List  []NotePlain                        `json:"list"`
	One   *NotePlain                         `json:"one"`
	Opt   models.Optional[NotePlain]         `json:"opt,omitzero"`
	Pairs [1]map[string]models.Optional[int] `json:"pairs"`
}

// scopeValue is the maximal value of the schema Scope.
const scopeValue = `{"organization_id":"00000000-0000-4000-8000-000000000001",` +
	`"project_id":"00000000-0000-4000-8000-000000000001"}`

// TestMaximal checks the maximal values of a schema: those of every option of every choice, or of
// the unknown value of each enum, without the properties that leftOut gives for the schema of
// components.schemas that lists them, at any depth.
func TestMaximal(t *testing.T) {
	fixture := fixtureSpec(t)
	inline := inlineSpec(t, "pdp-cloud", `{
		"Kind": {"type": "string", "enum": ["k0", "k1", "k2", "k3"]},
		"Holder": {"type": "object", "properties": {
			"kind": {"anyOf": [{"$ref": "#/components/schemas/Kind"}, {"type": "null"}]}}},
		"Inner": {"type": "object", "properties": {
			"p": {"anyOf": [{"type": "string"}, {"type": "integer"}]}}},
		"Outer": {"type": "object", "properties": {
			"inner": {"anyOf": [{"$ref": "#/components/schemas/Inner"}, {"type": "null"}]}}},
		"Evaluations": {"type": "object", "properties": {
			"action": {"oneOf": [{"type": "null"}, {"$ref": "#/components/schemas/Action"}]}}},
		"Action": {"type": "object", "required": ["name"], "properties": {
			"name": {"type": "string"},
			"properties": {"additionalProperties": {}, "propertyNames": {"type": "string"},
				"type": ["object", "null"]}}},
		"Either": {"type": "object", "properties": {
			"u": {"anyOf": [{"$ref": "#/components/schemas/Two"},
				{"$ref": "#/components/schemas/Three"}]}}},
		"Two": {"type": "object", "properties": {"x": {"enum": ["a", "b"]}}},
		"Three": {"type": "object", "properties": {"x": {"enum": ["c", "d", "e"]}}},
		"Tuple": {"type": "array", "prefixItems": [{"enum": ["a", "b"]}],
			"items": {"enum": ["c", "d", "e"]}},
		"Strings": {"type": "object", "properties": {"plain": {"type": "string"},
			"email": {"format": "email", "type": "string"},
			"uri": {"format": "uri", "type": "string"},
			"time": {"format": "date-time", "type": "string"},
			"other": {"format": "binary", "type": "string"}}},
		"Kinds": {"type": "object", "properties": {"b": {"type": "boolean"},
			"i": {"type": "integer"}, "n": {"type": "number"}, "z": {"type": "null"}, "a": {},
			"flag": {"enum": [true, false]}, "nums": {"enum": [1, 2]}}},
		"Nested": {"type": "object", "properties": {"open": {"type": "object"},
			"closed": {"type": "object", "additionalProperties": false},
			"map": {"type": "object", "additionalProperties": {"type": "integer"}},
			"pattern": {"type": "object", "patternProperties": {"^key": {"type": "boolean"}}},
			"pair": {"prefixItems": [{"type": "integer"}, {"type": "boolean"}], "items": false}}},
		"Query": {"type": "object", "properties": {"sdk": {"type": "string"},
			"user": {"$ref": "#/components/schemas/User"},
			"meta": {"type": "object", "properties": {"sdk": {"type": "string"}}}}},
		"User": {"type": "object", "properties": {"firstName": {"type": "string"},
			"first_name": {"type": "string"}, "sdk": {"type": "string"}}}
	}`)
	for _, tc := range []struct {
		spec    *spec
		schema  string
		unknown bool
		leftOut map[string][]string
		want    []string
	}{
		{fixture, "Scope", false, nil, []string{scopeValue}},
		{fixture, "Color", false, nil, []string{`"red"`, `"green"`, `"blue"`}},
		{fixture, "Color", true, nil, []string{`"added_later"`}},
		{fixture, "Node", false, nil, []string{`{"children":[],"key":"value"}`}},
		{inline, "Strings", false, nil, []string{
			`{"email":"user@example.com","other":"value","plain":"value",` +
				`"time":"2026-10-14T09:30:00Z","uri":"https://example.com/path"}`,
		}},
		{inline, "Kinds", true, nil, []string{
			`{"a":"value","b":true,"flag":true,"i":1,"n":1.5,"nums":1,"z":null}`,
			`{"a":"value","b":true,"flag":false,"i":1,"n":1.5,"nums":2,"z":null}`,
		}},
		{inline, "Nested", false, nil, []string{
			`{"closed":{},"map":{"key":1},"open":{"key":"value"},"pair":[1,true],` +
				`"pattern":{"key-1":true}}`,
		}},
		{inline, "Holder", false, nil, []string{
			`{"kind":"k0"}`, `{"kind":null}`, `{"kind":"k1"}`, `{"kind":null}`, `{"kind":"k2"}`,
			`{"kind":null}`, `{"kind":"k3"}`,
		}},
		{inline, "Holder", true, nil, []string{`{"kind":"added_later"}`, `{"kind":null}`}},
		{inline, "Outer", false, nil, []string{
			`{"inner":{"p":"value"}}`, `{"inner":null}`, `{"inner":{"p":1}}`,
		}},
		{inline, "Evaluations", false, nil, []string{
			`{"action":null}`, `{"action":{"name":"value","properties":{"key":"value"}}}`,
			`{"action":null}`, `{"action":{"name":"value","properties":null}}`,
		}},
		{inline, "Either", false, nil, []string{
			`{"u":{"x":"a"}}`, `{"u":{"x":"c"}}`, `{"u":{"x":"b"}}`, `{"u":{"x":"d"}}`,
			`{"u":{"x":"a"}}`, `{"u":{"x":"e"}}`,
		}},
		{inline, "Tuple", false, nil, []string{`["a","c"]`, `["b","d"]`, `["a","e"]`}},
		{
			inline, "Query", false,
			map[string][]string{"Query": {"sdk"}, "User": {"firstName"}},
			[]string{`{"meta":{"sdk":"value"},"user":{"first_name":"value","sdk":"value"}}`},
		},
	} {
		values, err := tc.spec.maximal(schemaPrefix+tc.schema, tc.unknown, tc.leftOut)
		if err != nil {
			t.Fatalf("maximal(%s): %v", tc.schema, err)
		}
		got := make([]string, 0, len(values))
		for i, v := range values {
			got = append(got, compact(v))
			found := tc.spec.validate(v, schemaOf(t, tc.spec, tc.schema), "S")
			if !tc.unknown && found != nil {
				t.Errorf("maximal value %d of %s does not fit it: %v", i, tc.schema, found)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("maximal(%s, unknown %t) =\n%s\nwant\n%s", tc.schema, tc.unknown,
				strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
		}
	}
}

func TestMaximalFails(t *testing.T) {
	s := inlineSpec(t, defaultSpec, `{
		"Self": {"type": "object", "properties": {"self": {"$ref": "#/components/schemas/Self"}},
			"required": ["self"]},
		"Holder": {"type": "object", "properties": {"self": {"$ref": "#/components/schemas/Self"}}},
		"Nothing": {"type": "object", "properties": {"never": false}},
		"Keys": {"type": "object", "patternProperties": {"^[0-9]+$": {"type": "string"}}},
		"Lost": {"type": "object", "properties": {"a": {"$ref": "#/components/schemas/Gone"}}},
		"LostItem": {"type": "array", "items": {"$ref": "#/components/schemas/Gone"}},
		"LostPrefix": {"type": "array", "prefixItems": [{"$ref": "#/components/schemas/Gone"}]},
		"LostKey": {"type": "object",
			"patternProperties": {"^key": {"$ref": "#/components/schemas/Gone"}}},
		"LostValue": {"type": "object",
			"additionalProperties": {"$ref": "#/components/schemas/Gone"}},
		"Clash": {"allOf": [{"properties": {"a": {"type": "string"}}},
			{"properties": {"a": {"type": "integer"}}}]}
	}`)
	gone := "#/components/schemas/Gone: the $ref points at nothing in the spec"
	for _, tc := range []struct{ schema, want string }{
		{"Self", "#/components/schemas/Self/properties/self: the schema holds itself"},
		{"Nothing", "#/components/schemas/Nothing/properties/never: the schema allows no value"},
		{"Keys", `#/components/schemas/Keys: the generator writes the key "key-1", which the ` +
			`pattern "^[0-9]+$" does not match`},
		{"Lost", gone},
		{"LostItem", gone},
		{"LostPrefix", gone},
		{"LostKey", gone},
		{"LostValue", gone},
		{"Clash", `#/components/schemas/Clash/allOf/1: the properties "a" has two schemas in an ` +
			"allOf, which the walker does not merge"},
	} {
		_, err := s.maximal(schemaPrefix+tc.schema, false, nil)
		if err == nil || err.Error() != tc.want {
			t.Errorf("maximal(%s) fails with\n%v\nwant\n%s", tc.schema, err, tc.want)
		}
	}
	values, err := s.maximal(schemaPrefix+"Holder", false, nil)
	if err != nil || len(values) != 1 || compact(values[0]) != "{}" {
		t.Errorf("maximal(Holder) = %v, %v; want {}, which leaves out the schema that requires "+
			"itself", values, err)
	}
	options := make([]string, maxValues+1)
	for i := range options {
		options[i] = strconv.Itoa(i)
	}
	most := inlineSpec(t, defaultSpec, `{
		"Most": {"enum": [`+strings.Join(options[:maxValues], ", ")+`]},
		"TooMany": {"enum": [`+strings.Join(options, ", ")+`]}
	}`)
	values, err = most.maximal(schemaPrefix+"Most", false, nil)
	if err != nil || len(values) != maxValues {
		t.Errorf("maximal(Most) = %d values, %v; want %d", len(values), err, maxValues)
	}
	_, err = most.maximal(schemaPrefix+"TooMany", false, nil)
	want := "#/components/schemas/TooMany: the generator stops after 256 maximal values, and the " +
		"number of options of their choices that none of them holds is 1"
	if !isUnsupported(err) || err.Error() != want {
		t.Errorf("maximal(TooMany) fails with\n%v\nwant\n%s", err, want)
	}
}

// TestRoundTrip checks what comes back of a value that a type decodes. Nulls are left out of a
// field that is not an Optional, and the marker takes the place of a credential.
func TestRoundTrip(t *testing.T) {
	note := map[string]any{"note": nil}
	secret := func(value any) map[string]any { return map[string]any{"secret": value} }
	for _, tc := range []struct {
		name  string
		typ   reflect.Type
		value any
		want  []mismatch
	}{
		{
			"a value that does not encode", reflect.TypeFor[Scope](), func() {},
			[]mismatch{{"", "encoding the value: json: unsupported type: func()"}},
		},
		{
			"a value that does not encode back", reflect.TypeFor[unencodable](),
			map[string]any{},
			[]mismatch{{"", "{} decodes into drift.unencodable, which does not encode: json: " +
				"unsupported type: chan int"}},
		},
		{"null left out by a string", reflect.TypeFor[NotePlain](), note, nil},
		{"null kept by a pointer", reflect.TypeFor[NotePointer](), note, nil},
		{
			"null written back as the zero value", reflect.TypeFor[NoteRequired](), note,
			[]mismatch{{"/note", `{"note":null} decodes into drift.NoteRequired ` +
				`and encodes back as {"note":""}: #/note is new: ""`}},
		},
		{"null in an Optional", reflect.TypeFor[NoteOptional](), note, nil},
		{
			"null that an Optional loses", reflect.TypeFor[NoteThatLoses](), note,
			[]mismatch{{"/note", `{"note":null} decodes into drift.NoteThatLoses and encodes ` +
				"back as {}: #/note is missing"}},
		},
		{
			"nulls of plain fields below other types", reflect.TypeFor[Notes](),
			map[string]any{
				"any": []any{nil, note}, "by_key": map[string]any{"a": note},
				"list": []any{note}, "one": note, "opt": note,
				"pairs": []any{map[string]any{"a": nil}},
			},
			nil,
		},
		{"a credential in a Secret", reflect.TypeFor[KeySecret](), secret("s"), nil},
		{"an empty credential", reflect.TypeFor[KeySecret](), secret(""), nil},
		{"null in a Secret", reflect.TypeFor[KeySecret](), secret(nil), nil},
		{
			"credentials of Secrets below other types and of a plain string",
			reflect.TypeFor[Keys](),
			map[string]any{
				"by_key": map[string]any{"a": secret("s")}, "list": []any{secret("s")},
				"one": secret("s"), "opt": secret("s"), "plain": secret("s"),
				"pairs": []any{map[string]any{"a": true}},
			},
			nil,
		},
		{"a credential in a ProxySecret", reflect.TypeFor[ConfigSecret](), secret("s"), nil},
		{
			"the credentials of headers in a ProxySecret", reflect.TypeFor[ConfigSecret](),
			secret(map[string]any{"a": "s", "b": ""}), nil,
		},
		{
			"a number in a ProxySecret", reflect.TypeFor[ConfigSecret](), secret(json.Number("1")),
			[]mismatch{{"", `{"secret":1} does not decode into drift.ConfigSecret: models: a ` +
				"ProxySecret is read from a JSON string, a JSON object of strings or null"}},
		},
		{
			"a number in a Secret", reflect.TypeFor[KeySecret](), secret(json.Number("1")),
			[]mismatch{{"", `{"secret":1} does not decode into drift.KeySecret: models: a ` +
				"Secret is read from a JSON string or null"}},
		},
	} {
		if got := roundTrip(tc.typ, tc.value, tc.value, strictDecode); !slices.Equal(got, tc.want) {
			t.Errorf("%s: roundTrip =\n%q\nwant\n%q", tc.name, got, tc.want)
		}
	}
	for _, tc := range []struct {
		typ         reflect.Type
		value, want any
	}{
		{reflect.TypeFor[KeySecret](), "s", redact.Marker},
		{reflect.TypeFor[ConfigSecret](), "s", redact.Marker},
		{reflect.TypeFor[ConfigSecret](), "", ""},
		{
			reflect.TypeFor[ConfigSecret](),
			map[string]any{"a": "s", "b": ""},
			map[string]any{"a": redact.Marker, "b": ""},
		},
	} {
		got := markedSecrets(tc.typ, secret(tc.value))
		if want := secret(tc.want); !reflect.DeepEqual(got, want) {
			t.Errorf("markedSecrets(%s, %v) = %v, want %v", tc.typ, tc.value, got, want)
		}
	}
}

func TestDifference(t *testing.T) {
	for _, tc := range []struct {
		want, got string
		diff      []mismatch
	}{
		{`{"a": [1, {"b": "x"}]}`, `{"a": [1, {"b": "x"}]}`, nil},
		{`{"a": 1}`, `{"a": 1, "b/c": 2}`, []mismatch{{"/b~1c", "#/b~1c is new: 2"}}},
		{`{"a": [1, 2]}`, `{"a": [1]}`, []mismatch{{"/a", "#/a is [1], want [1,2]"}}},
		{`{"a": {"b": 1}}`, `{"a": {"b": 1.0}}`, []mismatch{{"/a/b", "#/a/b is 1.0, want 1"}}},
		{`{"a": 1}`, `[1]`, []mismatch{{"", `# is [1], want {"a":1}`}}},
		{`{"a": [1, 2], "b": 1, "c": 1}`, `{"a": [0, 2], "c": 2, "d": 1}`, []mismatch{
			{"/a/0", "#/a/0 is 0, want 1"},
			{"/b", "#/b is missing"},
			{"/c", "#/c is 2, want 1"},
			{"/d", "#/d is new: 1"},
		}},
	} {
		got := differences(jsonValue(t, tc.want), jsonValue(t, tc.got), "")
		if !slices.Equal(got, tc.diff) {
			t.Errorf("differences(%s, %s) =\n%q\nwant\n%q", tc.want, tc.got, got, tc.diff)
		}
	}
}

// TestRoundTripFindings checks the findings of each step: the maximal values with the strict
// decoder, those with an unknown value of each enum, and the one with an unknown field.
func TestRoundTripFindings(t *testing.T) {
	s := fixtureSpec(t)
	withoutProject := reflect.TypeFor[ScopeWithoutProject]()
	const losesProject = ` decodes into drift.ScopeWithoutProject and encodes back as ` +
		`{"organization_id":"00000000-0000-4000-8000-000000000001"}: #/project_id is missing`
	for _, tc := range []struct {
		name, schema string
		typ          reflect.Type
		leftOut      map[string][]string
		want         []string
	}{
		{"Color", "Color", reflect.TypeFor[Color](), nil, nil},
		{"Thing", "Thing", reflect.TypeFor[Thing](), nil, nil},
		{"Node", "Node", reflect.TypeFor[Node](), nil, nil},
		{"LeftOut", "Scope", withoutProject, map[string][]string{"Scope": {"project_id"}}, nil},
		{"ScopeWithoutProject", "Scope", withoutProject, nil, []string{
			"round trip ScopeWithoutProject#: maximal value 1 of 1: " + scopeValue + " does not " +
				`decode into drift.ScopeWithoutProject: json: unknown field "project_id"`,
			"round trip ScopeWithoutProject#/project_id: maximal value 1 of 1 with an unknown " +
				"value of each enum: " + scopeValue + losesProject,
			"round trip ScopeWithoutProject#/project_id: the maximal value with an unknown " +
				`field: {"added_later":{"a":[1]},` + scopeValue[1:] + losesProject,
		}},
		{"ColorAsInt", "Color", reflect.TypeFor[int](), nil, []string{
			`round trip ColorAsInt#: maximal value 1 of 3: "red" does not decode into int: ` +
				"json: cannot unmarshal string into Go value of type int",
			`round trip ColorAsInt#: maximal value 2 of 3: "green" does not decode into int: ` +
				"json: cannot unmarshal string into Go value of type int",
			`round trip ColorAsInt#: maximal value 3 of 3: "blue" does not decode into int: ` +
				"json: cannot unmarshal string into Go value of type int",
			`round trip ColorAsInt#: maximal value 1 of 1 with an unknown value of each enum: ` +
				`"added_later" does not decode into int: json: cannot unmarshal string into Go ` +
				"value of type int",
		}},
	} {
		found, err := roundTripFindings(tc.name, tc.typ, s, schemaPrefix+tc.schema, tc.leftOut)
		if got := findingTexts(found); err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("roundTripFindings(%s) =\n%s, %v\nwant\n%s", tc.name,
				strings.Join(got, "\n"), err, strings.Join(tc.want, "\n"))
		}
	}
	for _, tc := range []struct{ schema, want string }{
		{"Gone", "#/components/schemas/Gone: the $ref points at nothing in the spec"},
		{"Odd", `#/components/schemas/Odd: the keyword "not" is not one the walker implements`},
	} {
		_, err := roundTripFindings(tc.schema, reflect.TypeFor[Scope](), s,
			schemaPrefix+tc.schema, nil)
		if !isUnsupported(err) || !strings.HasPrefix(err.Error(), tc.want) {
			t.Errorf("roundTripFindings(%s) fails with %v, want %q", tc.schema, err, tc.want)
		}
	}
}

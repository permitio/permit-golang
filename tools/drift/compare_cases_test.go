package drift

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/permitio/permit-golang/v2/models"
)

// The types below are models of the comparer's tests, each against the fixture spec's schema
// that model-map.yaml would map it to, and changed from it as its comment says.

// ScopeRenamed is Scope with the JSON tag of OrganizationID renamed.
type ScopeRenamed struct {
	OrganizationID string `json:"organization_idd"`
	ProjectID      string `json:"project_id,omitzero"`
}

// ScopeUpdate is Scope as an update model, with ProjectID an Optional.
type ScopeUpdate struct {
	OrganizationID string                  `json:"organization_id"`
	ProjectID      models.Optional[string] `json:"project_id,omitzero"`
}

// ScopeTags is Scope with the tags of its fields changed as the tests need.
type ScopeTags struct {
	OrganizationID string                  `json:"organization_id,omitzero"`
	ProjectID      models.Optional[string] `json:"project_id"`
}

// ScopeOmitempty is Scope with ProjectID tagged omitempty.
type ScopeOmitempty struct {
	OrganizationID string `json:"organization_id"`
	ProjectID      string `json:"project_id,omitempty"`
}

// ScopeAlwaysSent is Scope with ProjectID, which its row says a request always holds, tagged
// without omitzero.
type ScopeAlwaysSent struct {
	OrganizationID string `json:"organization_id"`
	ProjectID      string `json:"project_id"`
}

// ScopeAlwaysSentOmitzero is ScopeAlwaysSent with ProjectID tagged omitzero.
type ScopeAlwaysSentOmitzero struct {
	OrganizationID string `json:"organization_id"`
	ProjectID      string `json:"project_id,omitzero"`
}

// ScopeRequiredOptional is Scope with OrganizationID an Optional that the body requires.
type ScopeRequiredOptional struct {
	OrganizationID models.Optional[string] `json:"organization_id,omitzero"`
	ProjectID      string                  `json:"project_id,omitzero"`
}

// Embedded is a struct that ScopeEmbedded embeds.
type Embedded struct {
	ProjectID string `json:"project_id,omitzero"`
}

// ScopeEmbedded is Scope with ProjectID from an embedded struct.
type ScopeEmbedded struct {
	*Embedded

	OrganizationID string `json:"organization_id"`
	Ignored        string `json:"-"`
	unexported     string //nolint:unused // A field that jsonFields leaves out, as the test checks.
}

// Fields is a struct whose JSON names the tests read.
type Fields struct {
	Embedded

	Untagged string
	OnlyOpts string `json:",omitzero"` //nolint:tagliatelle // No JSON name, which the test reads.
	Other    struct {
		ProjectID string `json:"project_id"`
	}
}

// Count is a type that is not a struct or a string.
type Count int

// field returns the row of a field of the comparer's tests.
func field(required bool, policy string) fieldRow {
	return fieldRow{Required: &required, Null: policy}
}

// scopeFields are the rows of the fields of Scope, and of the types that differ from it.
func scopeFields() map[string]fieldRow {
	return map[string]fieldRow{
		"organization_id": field(true, "n/a"),
		"project_id":      field(false, "n/a"),
	}
}

// alwaysSentFields are the rows of the fields of Scope, with project_id always sent.
func alwaysSentFields() map[string]fieldRow {
	fields := scopeFields()
	projectID := fields["project_id"]
	projectID.AlwaysSent = "the API replaces the scope"
	fields["project_id"] = projectID
	return fields
}

// fixtureRows are the rows of the comparer's tests, by type.
func fixtureRows() map[string]modelRow {
	return map[string]modelRow{
		"Color":            {Schema: "Color"},
		"Count":            {Schema: "Scope"},
		"Scope":            {Schema: "Scope", Fields: scopeFields()},
		"ScopeRenamed":     {Schema: "Scope", Fields: scopeFields()},
		"ScopeWithNumbers": {Schema: "Scope", Fields: scopeFields()},
		"ScopeEmbedded":    {Schema: "Scope", Fields: scopeFields()},
		"ScopeUpdate": {Schema: "Scope", Fields: map[string]fieldRow{
			"organization_id": field(true, "rejects"),
			"project_id":      field(false, "rejects"),
		}},
		"ScopeRequiredOptional": {Schema: "Scope", Fields: map[string]fieldRow{
			"organization_id": field(true, "accepts"),
			"project_id":      field(false, "rejects"),
		}},
		"ScopeTags": {Schema: "Scope", Fields: map[string]fieldRow{
			"organization_id": field(true, "accepts"),
			"project_id":      field(true, "accepts"),
		}},
		"ScopeOmitempty": {Schema: "Scope", Fields: map[string]fieldRow{
			"organization_id": field(false, "n/a"),
			"project_id":      field(false, "n/a"),
		}},
		"ScopeAlwaysSent":         {Schema: "Scope", Fields: alwaysSentFields()},
		"ScopeAlwaysSentOmitzero": {Schema: "Scope", Fields: alwaysSentFields()},
		"Thing": {Schema: "Thing", Fields: map[string]fieldRow{
			"attributes": field(false, "n/a"),
			"audience":   field(false, "n/a"),
			"color":      field(false, "n/a"),
			"count":      field(true, "n/a"),
			"created_at": field(false, "n/a"),
			"enabled":    field(false, "n/a"),
			"key":        field(true, "n/a"),
			"labels":     field(false, "n/a"),
			"note":       field(false, "accepts"),
			"parent_id":  field(false, "n/a"),
			"ratio":      field(false, "n/a"),
			"roles":      field(false, "n/a"),
			"scope":      field(false, "n/a"),
			"tags":       field(false, "n/a"),
		}},
		"Node": {Schema: "Node", Fields: map[string]fieldRow{
			"children": field(false, "n/a"),
			"key":      field(true, "n/a"),
			"parent":   field(false, "n/a"),
		}},
		"Unlisted": {Schema: "Scope"},
	}
}

// fixtureComparer returns the comparer of the tests, with the fixture spec as control-plane,
// the rows of fixtureRows, the types of this file and generate_cases_test.go, and the constants
// of Color.
func fixtureComparer(t *testing.T) *comparer {
	t.Helper()
	cloud := inlineSpec(t, "pdp-cloud", `{"Scope": {"type": "object"}}`)
	return &comparer{
		specs: map[string]*spec{defaultSpec: fixtureSpec(t), "pdp-cloud": cloud},
		rows:  fixtureRows(),
		types: typesByName([]any{
			Color(""), Count(0),
			Scope{},
			ScopeRenamed{},
			ScopeWithNumbers{},
			ScopeUpdate{},
			ScopeTags{},
			ScopeOmitempty{},
			ScopeAlwaysSent{},
			ScopeAlwaysSentOmitzero{},
			ScopeEmbedded{},
			ScopeRequiredOptional{},
			Thing{},
			Node{},
		}),
		constants: map[string]map[string]string{
			"Color": {"ColorRed": "red", "ColorGreen": "green", "ColorBlue": "blue"},
			"Shade": {"ShadeLight": "light", "ShadeDark": "dark"},
		},
		pkgPaths: []string{reflect.TypeFor[Scope]().PkgPath()},
		sent:     map[string]string{},
	}
}

// findingTexts returns the findings as the tests print them.
func findingTexts(found []finding) []string {
	texts := make([]string, 0, len(found))
	for _, f := range found {
		texts = append(texts, f.String())
	}
	return texts
}

func TestCompareModel(t *testing.T) {
	scope := "#/components/schemas/Scope/properties/"
	for _, tc := range []struct {
		name, model, sent string
		want              []string
	}{
		{"a struct with nested models, enums, maps, unions and a cycle", "Thing", "", nil},
		{"a recursive model", "Node", "", nil},
		{"a renamed JSON tag", "ScopeRenamed", "", []string{
			"model ScopeRenamed field organization_id: the schema Scope has the property " +
				"organization_id, which no field of ScopeRenamed holds: add the field",
			"model-map.yaml has the row models.ScopeRenamed.fields.organization_id, which no " +
				"field of ScopeRenamed has: remove it",
			"model ScopeRenamed field organization_idd: the field OrganizationID is not a " +
				"property of the schema Scope: fix its tag, or remove it",
			"ScopeRenamed.OrganizationID has no row under " +
				"models.ScopeRenamed.fields.organization_idd in model-map.yaml: add it",
		}},
		{"fields of another kind", "ScopeWithNumbers", "", []string{
			"model ScopeWithNumbers field organization_id: the field OrganizationID: its type " +
				"int cannot hold a string of format uuid, which the schema at " + scope +
				"organization_id allows",
			"model ScopeWithNumbers field project_id: the field ProjectID: its type int cannot " +
				"hold a string of format uuid, which the schema at " + scope + "project_id allows",
		}},
		{"an Optional whose policy is rejects", "ScopeUpdate", "", []string{
			"ScopeUpdate.ProjectID: it is a models.Optional, and its null policy is rejects; " +
				"only a field whose policy is accepts is an Optional",
		}},
		{"tags and policies against the rows", "ScopeTags", "", []string{
			"ScopeTags.OrganizationID: its null policy is accepts, so it is a models.Optional, " +
				"tagged omitzero",
			"ScopeTags.OrganizationID: it is required, so it is not tagged omitzero: the body " +
				"always holds it",
			"ScopeTags.ProjectID: it is a models.Optional, so it is tagged omitzero, which " +
				"leaves it out when unset",
			"model ScopeTags field project_id: the schema Scope does not require project_id, " +
				"and model-map.yaml has required: true",
		}},
		{"omitempty and a required flag", "ScopeOmitempty", "", []string{
			"ScopeOmitempty.OrganizationID: it is not required, so it is tagged omitzero: the " +
				"body leaves it out when unset",
			"model ScopeOmitempty field organization_id: the schema Scope requires " +
				"organization_id, and model-map.yaml has required: false",
			"ScopeOmitempty.ProjectID: it is tagged omitempty; tag it omitzero, which leaves " +
				"out only the zero value",
		}},
		{"an optional field that its row always sends", "ScopeAlwaysSent", "", nil},
		{"an always sent field tagged omitzero", "ScopeAlwaysSentOmitzero", "", []string{
			"ScopeAlwaysSentOmitzero.ProjectID: its row has always_sent, so it is not tagged " +
				"omitzero: the body always holds it",
		}},
		{"a field from an embedded struct", "ScopeEmbedded", "", nil},
		{
			"a required Optional of a model that an operation sends", "ScopeRequiredOptional",
			"create_env", nil,
		},
		{"n/a in a model that an operation sends", "Scope", "create_env", []string{
			"Scope.OrganizationID: the operation create_env sends Scope, so its null policy is " +
				"accepts, rejects or ignores, as the API does with null for it; n/a is for a " +
				"type that no request holds",
			"Scope.ProjectID: the operation create_env sends Scope, so its null policy is " +
				"accepts, rejects or ignores, as the API does with null for it; n/a is for a " +
				"type that no request holds",
		}},
		{"a type that is neither a struct nor a string", "Count", "", []string{
			"Count is a int; only a struct or a string enum maps to a schema",
		}},
		{"a row without a type", "Unlisted", "", []string{
			"the drift tests have no type Unlisted to compare",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureComparer(t)
			if tc.sent != "" {
				c.sent[tc.model] = tc.sent
			}
			found, err := c.model(tc.model)
			if err != nil {
				t.Fatal(err)
			}
			if got := findingTexts(found); !slices.Equal(got, tc.want) {
				t.Errorf("model(%s) =\n%s\nwant\n%s", tc.model, strings.Join(got, "\n"),
					strings.Join(tc.want, "\n"))
			}
		})
	}
}

// TestCompareModelOfTwoSpecs checks that a type is compared with each schema of its row, its own
// and those of also, under keys that name the spec of each schema of also, that the rows of its
// fields are checked once, against its own schema, and that the properties of left_out are
// checked against the type and its schemas.
func TestCompareModelOfTwoSpecs(t *testing.T) {
	cloud := inlineSpec(t, "pdp-cloud", `{
		"CloudScope": {"type": "object", "required": ["organization_id", "project_id"],
			"properties": {"organization_id": {"type": "integer"},
				"project_id": {"type": ["string", "null"]}, "region": {"type": "string"}}},
		"CloudColor": {"enum": ["red", "green", "cyan"], "type": "string"},
		"Odd": {"not": {}}
	}`)
	also := func(schema string) []schemaRef {
		return []schemaRef{{Spec: "pdp-cloud", Schema: schema}}
	}
	for _, tc := range []struct {
		name  string
		model string
		row   modelRow
		want  []string
	}{
		{"a struct", "Scope", modelRow{
			Schema: "Scope", Also: also("CloudScope"), Fields: map[string]fieldRow{
				"organization_id": field(true, "n/a"),
				"project_id":      field(false, "n/a"),
				"zone":            field(false, "n/a"),
			},
			LeftOut: map[string]string{"region": "r", "project_id": "r", "gone": "r"},
		}, []string{
			"model-map.yaml has the row models.Scope.fields.zone, which no field of Scope has: " +
				"remove it",
			"model Scope@pdp-cloud field organization_id: the field OrganizationID: its type " +
				"string cannot hold an integer, which the schema at " +
				"#/components/schemas/CloudScope/properties/organization_id allows",
			"model Scope@pdp-cloud field project_id: the schema CloudScope requires " +
				"project_id, and model-map.yaml has required: false",
			"model Scope@pdp-cloud field region: the schema CloudScope has the property region, " +
				"which no field of Scope holds: add the field",
			"models.Scope.left_out.gone: no schema of Scope has the property gone: remove it " +
				"from left_out",
			"models.Scope.left_out.project_id: the field ProjectID holds project_id, so the " +
				"type does not leave it out: remove it from left_out",
		}},
		{"a struct mapped to an enum of the second spec", "Scope", modelRow{
			Schema: "Scope", Also: also("CloudColor"), Fields: scopeFields(),
		}, []string{
			"model Scope@pdp-cloud: the schema CloudColor is not one object, which a struct " +
				"maps to",
		}},
		{"a schema that the second spec does not have", "Scope", modelRow{
			Schema: "Scope", Also: also("Gone"), Fields: scopeFields(),
		}, []string{
			"model Scope@pdp-cloud: the spec pdp-cloud has no schema Gone, which model-map.yaml " +
				"maps Scope to",
		}},
		{"an enum", "Color", modelRow{
			Schema: "Color", Also: also("CloudColor"),
			Fields:  map[string]fieldRow{"x": {}},
			LeftOut: map[string]string{"x": "r"},
		}, []string{
			"model-map.yaml gives the enum Color fields; remove them",
			"model Color@pdp-cloud value cyan: the schema CloudColor has the value cyan, which " +
				"no constant of Color holds: add one",
			"model Color@pdp-cloud value blue: the constant ColorBlue of Color is blue, which " +
				"is not a value of the schema CloudColor",
			"models.Color.left_out.x: no schema of Color has the property x: remove it from " +
				"left_out",
		}},
		{"an enum mapped to an object of the second spec", "Color", modelRow{
			Schema: "Color", Also: also("CloudScope"),
		}, []string{
			"model Color@pdp-cloud: the schema CloudScope is not an enum of strings, which a " +
				"string type maps to",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureComparer(t)
			c.specs["pdp-cloud"] = cloud
			c.rows[tc.model] = tc.row
			found, err := c.model(tc.model)
			if got := findingTexts(found); err != nil || !slices.Equal(got, tc.want) {
				t.Errorf("model(%s) =\n%s, %v\nwant\n%s", tc.model, strings.Join(got, "\n"),
					err, strings.Join(tc.want, "\n"))
			}
		})
	}
	c := fixtureComparer(t)
	c.specs["pdp-cloud"] = cloud
	c.rows["Scope"] = modelRow{Schema: "Scope", Also: also("Odd"), Fields: scopeFields()}
	if _, err := c.model("Scope"); !isUnsupported(err) {
		t.Errorf("model of a row whose second schema the walker does not implement fails with "+
			"%v, want an *unsupportedError", err)
	}
}

// TestMatchType checks the problems of a type against a schema that allows values it cannot hold,
// or only some of those it holds.
func TestMatchType(t *testing.T) {
	s := inlineSpec(t, defaultSpec, `{
		"Scope": {"type": "object", "properties": {"organization_id": {"type": "string"}}},
		"Color": {"enum": ["red"], "type": "string"},
		"Loop": {"anyOf": [{"$ref": "#/components/schemas/Loop"}]}
	}`)
	c := fixtureComparer(t)
	c.specs[defaultSpec] = s
	c.pkgPaths = append(c.pkgPaths, modelsPath)
	c.rows["APIKeyScopeRead"] = modelRow{Schema: "Scope"}
	c.rows["Remote"] = modelRow{Spec: "pdp-cloud", Schema: "Scope"}
	c.rows["Both"] = modelRow{
		Spec: "pdp-cloud", Schema: "Scope", Also: []schemaRef{{Spec: defaultSpec, Schema: "Scope"}},
	}
	type (
		Remote   struct{}
		Both     struct{}
		Unmapped struct{}
	)
	var (
		text       = reflect.TypeFor[string]()
		anything   = reflect.TypeFor[any]()
		textMap    = reflect.TypeFor[map[string]string]()
		intMap     = reflect.TypeFor[map[string]int]()
		attributes = reflect.TypeFor[models.Attributes]()
		timestamp  = reflect.TypeFor[models.Time]()
		secret     = reflect.TypeFor[models.Secret]()
		list       = reflect.TypeFor[models.StringOrList]()
		shade      = reflect.TypeFor[Shade]()
		scope      = reflect.TypeFor[Scope]()
		both       = reflect.TypeFor[Both]()
	)
	const (
		scopeRef = `{"$ref": "#/components/schemas/Scope"}`
		colorRef = `{"$ref": "#/components/schemas/Color"}`
		dateTime = `{"type": "string", "format": "date-time"}`
		texts    = `{"type": "array", "items": {"type": "string"}}`
	)
	// cannotHold is the problem of typ, which cannot hold what the schema at #/p, and at below it,
	// allows.
	cannotHold := func(typ, what, at string) string {
		return "its type " + typ + " cannot hold " + what + ", which the schema at #/p" + at +
			" allows"
	}
	const noRow = "its type Shade is an enum that no row maps, which holds only an inline enum " +
		"of strings, and the schema at #/p allows "
	for _, tc := range []struct {
		typ    reflect.Type
		schema string
		want   []string
	}{
		{reflect.TypeFor[*bool](), `{"type": "boolean"}`, nil},
		{reflect.TypeFor[models.Optional[int64]](), `{"type": ["integer", "null"]}`, nil},
		{
			reflect.TypeFor[json.Number](), `{"anyOf": [{"type": "number"}, {"type": "integer"}]}`,
			nil,
		},
		{reflect.TypeFor[[2]any](), `{"type": "array"}`, nil},
		{reflect.TypeFor[map[string]any](), `{"type": "object"}`, nil},
		{reflect.TypeFor[json.RawMessage](), `{}`, nil},
		{text, `{"enum": ["a", "b"], "type": "string"}`, nil},
		{text, `{"format": "uuid"}`, []string{cannotHold("string", "any JSON value", "")}},
		{text, `{"type": "null"}`, []string{"the schema at #/p allows only null"}},
		{
			text, `{"anyOf": [{"type": "string"}, ` + texts + `]}`,
			[]string{cannotHold("string", "an array", "")},
		},
		{text, dateTime, []string{"its type string is not models.Time, and the schema at #/p is " +
			"a timestamp, a string of format date-time"}},
		{text, colorRef, []string{"its type string is not the enum type that maps to the schema " +
			"Color at #/p: use the type of package models whose row names it"}},
		{
			anything, `{"type": "string", "format": "uuid"}`,
			[]string{"its type interface {} holds any JSON value, and the schema at #/p allows " +
				"only a string of format uuid: give it a type of that kind"},
		},
		{
			reflect.TypeFor[float64](), `{"type": "integer"}`,
			[]string{cannotHold("float64", "an integer", "")},
		},
		{
			reflect.TypeFor[uint8](), `{"type": "number"}`,
			[]string{cannotHold("uint8", "a number", "")},
		},
		{
			reflect.TypeFor[func()](), `{"type": "string"}`,
			[]string{cannotHold("func()", "a string", "")},
		},

		// models.Time and structs of other packages.
		{timestamp, `{"type": "string"}`, []string{cannotHold("models.Time", "a string", "")}},
		{
			reflect.TypeFor[time.Time](), dateTime,
			[]string{cannotHold("time.Time", "a string of format date-time", "")},
		},
		{
			reflect.TypeFor[time.Location](), `{"type": "object"}`,
			[]string{"its type time.Location is a struct that package models does not map; use a " +
				"type of package models, or models.Time for a timestamp"},
		},

		// models.Secret.
		{secret, `{"anyOf": [{"type": "string"}, {"type": "null"}]}`, nil},
		{
			secret, `{"anyOf": [{"type": "integer"}, {"enum": ["a"], "type": "string"}, ` +
				dateTime + `, {"type": "object"}]}`,
			[]string{
				cannotHold("models.Secret", "an integer", ""),
				cannotHold("models.Secret", "a string", ""),
				cannotHold("models.Secret", "a string of format date-time", ""),
				cannotHold("models.Secret", "an object", ""),
			},
		},

		// models.StringOrList.
		{list, `{"anyOf": [` + texts + `, {"type": "string"}, {"type": "null"}]}`, nil},
		{list, `{"type": "string"}`, []string{"its type models.StringOrList holds a string or an " +
			"array of strings, and the schema at #/p does not allow both: give it a type of the " +
			"kind that it allows"}},
		{
			list, `{"anyOf": [{"type": "string"}, {"type": "array"}]}`,
			[]string{cannotHold("string", "any JSON value", "/items")},
		},
		{
			list, `{"anyOf": [` + dateTime + `, {"enum": ["a"], "type": "string"}, ` + colorRef +
				`, {"type": "object"}, {"type": "array", "items": {"type": "integer"}}]}`,
			[]string{
				cannotHold("models.StringOrList", "a string of format date-time", ""),
				cannotHold("models.StringOrList", "an enum of strings", ""),
				cannotHold("models.StringOrList", "the schema Color", ""),
				cannotHold("models.StringOrList", "an object", ""),
				cannotHold("string", "an integer", "/items"),
			},
		},

		// models.Attributes.
		{attributes, `{"type": "object", "additionalProperties": {}}`, nil},
		{attributes, `{"type": "object", "additionalProperties": true}`, nil},
		{attributes, scopeRef, []string{cannotHold("models.Attributes", "the schema Scope", "")}},
		{
			attributes, `{"type": "object", "patternProperties": {"^a": {}}}`,
			[]string{cannotHold("models.Attributes", "an object", "")},
		},
		{
			attributes, `{"type": "object", "additionalProperties": {"type": "string"}}`,
			[]string{cannotHold("models.Attributes", "an object", "")},
		},
		{
			attributes, `{"type": "string"}`,
			[]string{cannotHold("models.Attributes", "a string", "")},
		},

		// Types of the packages of the comparer, with a row and without one.
		{reflect.TypeFor[models.APIKeyScopeRead](), scopeRef, nil},
		{reflect.TypeFor[Color](), `{"allOf": [` + colorRef + `]}`, nil},
		{both, scopeRef, nil},
		{
			both, colorRef,
			[]string{"its type Both maps to the schema Scope of pdp-cloud, or Scope of " +
				"control-plane, and the schema at #/p allows the schema Color of control-plane"},
		},
		{
			scope, `{"type": "object"}`,
			[]string{"its type Scope maps to the schema Scope of control-plane, and the schema " +
				"at #/p allows an object of control-plane"},
		},
		{
			reflect.TypeFor[Remote](), scopeRef,
			[]string{"its type Remote maps to the schema Scope of pdp-cloud, and the schema at " +
				"#/p allows the schema Scope of control-plane"},
		},
		{
			reflect.TypeFor[Unmapped](), `{"type": "object"}`,
			[]string{"its type Unmapped has no row under models in model-map.yaml"},
		},
		{shade, `{"enum": ["dark", "light"], "type": "string"}`, nil},
		{shade, `{"enum": ["dark", "pale"], "type": "string"}`, []string{
			"the schema at #/p has the value pale, which no constant of Shade holds: add one",
			"the constant ShadeLight of Shade is light, which is not a value of the schema at #/p",
		}},
		{shade, `{"type": "string"}`, []string{noRow + "a string"}},
		{shade, colorRef, []string{noRow + "the schema Color"}},
		{shade, `{"enum": [1], "type": "integer"}`, []string{noRow + "an integer"}},

		// Arrays.
		{
			reflect.TypeFor[[]int](), texts, []string{cannotHold("int", "a string", "/items")},
		},
		{
			reflect.TypeFor[[]string](), `{"type": "array"}`,
			[]string{cannotHold("string", "any JSON value", "/items")},
		},
		{
			reflect.TypeFor[[]string](), `{"type": "array", "prefixItems": [{"type": "string"}]}`,
			[]string{cannotHold("[]string", "an array", "")},
		},

		// Maps.
		{intMap, `{"type": "object", "patternProperties": {"^a": {"type": "integer"}}}`, nil},
		{
			intMap, `{"type": "object", "additionalProperties": {"type": "string"}}`,
			[]string{cannotHold("int", "a string", "/additionalProperties")},
		},
		{
			intMap, `{"type": "object", "patternProperties": {"^a/b": {"type": "string"}}}`,
			[]string{cannotHold("int", "a string", "/patternProperties/^a~1b")},
		},
		{
			textMap, `{"type": "object", "patternProperties": {"^a": {}, "^b": {}}}`,
			[]string{"its type map[string]string is a map of one type of value, and the schema " +
				"at #/p has more than one patternProperties"},
		},
		{
			textMap, scopeRef,
			[]string{"its type map[string]string is a map, and the schema at #/p lists " +
				"properties, which a struct of package models holds"},
		},
		{
			reflect.TypeFor[map[int]string](), `{"type": "object"}`,
			[]string{"its type map[int]string has keys that are not strings"},
		},
		{
			textMap, `{"type": "object"}`,
			[]string{cannotHold("string", "any JSON value", "/additionalProperties")},
		},
	} {
		got, err := c.matchType(tc.typ, jsonValue(t, tc.schema), "#/p", s)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("matchType(%s, %s) =\n%q, %v\nwant\n%q", tc.typ, tc.schema, got, err, tc.want)
		}
	}
	loop := map[string]any{"$ref": "#/components/schemas/Loop"}
	if _, err := c.matchType(text, loop, "#/p", s); !isUnsupported(err) {
		t.Errorf("matchType of a schema that is its own alternative fails with %v", err)
	}
}

func TestJSONFields(t *testing.T) {
	fields, found := jsonFields(reflect.TypeFor[Fields]())
	var names []string
	for name, f := range fields {
		names = append(names, name+" "+f.name)
	}
	slices.Sort(names)
	want := []string{"project_id ProjectID"}
	if !slices.Equal(names, want) {
		t.Errorf("jsonFields(Fields) = %q, want %q", names, want)
	}
	wantFound := []string{
		"Fields.Untagged has no JSON name: tag it json:\"<name>\" with the name of its property",
		"Fields.OnlyOpts has no JSON name: tag it json:\"<name>\" with the name of its property",
		"Fields.Other has no JSON name: tag it json:\"<name>\" with the name of its property",
	}
	if got := findingTexts(found); !slices.Equal(got, wantFound) {
		t.Errorf("jsonFields(Fields) finds\n%s\nwant\n%s", strings.Join(got, "\n"),
			strings.Join(wantFound, "\n"))
	}
	// go vet rejects a struct type with two fields of one JSON name, so these are built here.
	text := reflect.TypeFor[string]()
	for _, tc := range []struct {
		fields []reflect.StructField
		want   string
	}{
		{[]reflect.StructField{
			{Name: "A", Type: text, Tag: `json:"twice"`},
			{Name: "B", Type: text, Tag: `json:"twice,omitzero"`},
		}, ": two fields have the JSON name twice"},
		{[]reflect.StructField{
			{Name: "Embedded", Type: reflect.TypeFor[Embedded](), Anonymous: true},
			{Name: "Project", Type: text, Tag: `json:"project_id"`},
		}, ": two fields have the JSON name project_id"},
		{[]reflect.StructField{
			{Name: "Project", Type: text, Tag: `json:"project_id"`},
			{Name: "Embedded", Type: reflect.TypeFor[Embedded](), Anonymous: true},
		}, ": two fields have the JSON name project_id"},
	} {
		_, found := jsonFields(reflect.StructOf(tc.fields))
		if got := findingTexts(found); !slices.Equal(got, []string{tc.want}) {
			t.Errorf("jsonFields(%v) finds %q, want %q", tc.fields, got, tc.want)
		}
	}
	dash := reflect.StructOf([]reflect.StructField{{Name: "Dash", Type: text, Tag: `json:"-,"`}})
	if dashFields, _ := jsonFields(dash); dashFields["-"].name != "Dash" {
		t.Errorf(`jsonFields reads json:"-," as %v, want the JSON name -`, dashFields)
	}
}

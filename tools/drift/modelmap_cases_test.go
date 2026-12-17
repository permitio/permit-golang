package drift

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/surface"
	"github.com/permitio/permit-golang/v2/internal/testkit/faketb"
	"github.com/permitio/permit-golang/v2/models"
)

func TestParseModelMap(t *testing.T) {
	m, err := parseModelMap([]byte("models:\n" +
		"  User:\n" +
		"    spec: pdp-cloud\n" +
		"    schema: UserRead\n" +
		"    also:\n" +
		"      - {spec: control-plane, schema: User}\n" +
		"      - {spec: pdp-container, schema: Person}\n" +
		"    left_out: {sdk: the PDP reads a header, token: a credential}\n" +
		"    left_out_credentials: [token]\n" +
		"    fields:\n" +
		"      key: {required: true, null_policy: rejects}\n" +
		"      email: {required: false, null_policy: accepts}\n" +
		"      name: {required: false, null_policy: ignores, always_sent: the API replaces it}\n" +
		"  Kind: {schema: Kind}\n" +
		"blocks:\n" +
		"  Time: a timestamp\n"))
	if err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	want := modelMap{
		Models: map[string]modelRow{
			"User": {
				Spec: "pdp-cloud", Schema: "UserRead",
				Also: []schemaRef{
					{Spec: defaultSpec, Schema: "User"}, {Spec: "pdp-container", Schema: "Person"},
				},
				LeftOut: map[string]string{
					"sdk": "the PDP reads a header", "token": "a credential",
				},
				LeftOutCredentials: []string{"token"},
				Fields: map[string]fieldRow{
					"key":   {Required: &yes, Null: "rejects"},
					"email": {Required: &no, Null: "accepts"},
					"name":  {Required: &no, Null: "ignores", AlwaysSent: "the API replaces it"},
				},
			},
			"Kind": {Schema: "Kind"},
		},
		Blocks: map[string]string{"Time": "a timestamp"},
	}
	if !reflect.DeepEqual(m, want) {
		t.Errorf("parseModelMap = %+v, want %+v", m, want)
	}
	for _, tc := range []struct{ name, text, want string }{
		{"no models", "blocks: {Time: a timestamp}\n", "its models key maps no type"},
		{"an unknown key", "models: {A: {schema: A, table: B}}\n", "field table not found"},
		{"an unknown spec", "models: {A: {spec: pdp, schema: A}}\n", `models.A: the spec "pdp" ` +
			"is not one of control-plane, pdp-container, pdp-cloud"},
		{"no schema", "models: {A: {fields: {}}}\n", "models.A names no schema"},
		{
			"no required flag", "models: {A: {schema: A, fields: {a: {null_policy: n/a}}}}\n",
			"models.A.fields.a has no required flag",
		},
		{"an unknown null policy", "models: {A: {schema: A, fields: {a: {required: true, " +
			"null_policy: maybe}}}}\n", `models.A.fields.a: the null policy "maybe" is not one ` +
			"of accepts, rejects, ignores, n/a"},
		{
			"always_sent on a required field", "models: {A: {schema: A, fields: {a: {required: " +
				"true, null_policy: rejects, always_sent: r}}}}\n",
			"models.A.fields.a has always_sent, which is for a field that is not required and " +
				"whose null policy is not accepts",
		},
		{
			"always_sent on an Optional", "models: {A: {schema: A, fields: {a: {required: false, " +
				"null_policy: accepts, always_sent: r}}}}\n",
			"models.A.fields.a has always_sent, which is for a field that is not required",
		},
		{
			"always_sent without a required flag", "models: {A: {schema: A, fields: {a: {" +
				"null_policy: rejects, always_sent: r}}}}\n",
			"models.A.fields.a has always_sent",
		},
		{
			"also of an unknown spec", "models: {A: {schema: A, also: [{spec: pdp, schema: B}]}}\n",
			`models.A.also[0]: the spec "pdp" is not one of control-plane, pdp-container, ` +
				"pdp-cloud",
		},
		{
			"also of a spec twice", "models: {A: {schema: A, also: [{spec: pdp-cloud, schema: " +
				"B}, {spec: pdp-cloud, schema: C}]}}\n",
			"models.A.also[1]: the row maps the type to a schema of pdp-cloud already",
		},
		{
			"also of the default spec", "models: {A: {schema: A, also: [{spec: control-plane, " +
				"schema: B}]}}\n",
			"models.A.also[0]: the row maps the type to a schema of control-plane already; give " +
				"each spec one schema",
		},
		{
			"also without a schema", "models: {A: {schema: A, also: [{spec: pdp-cloud}]}}\n",
			"models.A.also[0] names no schema",
		},
		{
			"left_out without a reason", "models: {A: {schema: A, left_out: {sdk: ' '}}}\n",
			"models.A.left_out.sdk gives no reason",
		},
		{
			"a left-out credential that is not left out", "models: {A: {schema: A, left_out: " +
				"{sdk: r}, left_out_credentials: [token]}}\n",
			`models.A.left_out_credentials[0]: "token" is not a property of its left_out`,
		},
		{
			"a left-out credential twice", "models: {A: {schema: A, left_out: {token: r}, " +
				"left_out_credentials: [token, token]}}\n",
			`models.A.left_out_credentials[1]: "token" is listed twice`,
		},
		{
			"a block without a reason", "models: {A: {schema: A}}\nblocks: {B: ' '}\n",
			"blocks.B does not say what it stands for",
		},
		{
			"a row and a block", "models: {A: {schema: A}}\nblocks: {A: a type}\n",
			"A is under both models and blocks; a type that a schema describes is a row of " +
				"models",
		},
	} {
		if _, err := parseModelMap([]byte(tc.text)); err == nil ||
			!strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: parseModelMap fails with %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestParseAllowList(t *testing.T) {
	entries, err := parseAllowList([]byte("allow:\n" +
		"  - key: model UserRead field email\n" +
		"    reason: the API returns email, which the published spec does not list\n" +
		"    trigger: when the published spec lists email\n" +
		"  - {key: reply get_user.200.json#/email, reason: r, trigger: t}\n"))
	want := []allowEntry{
		{"model UserRead field email", "the API returns email, which the published spec does " +
			"not list", "when the published spec lists email"},
		{"reply get_user.200.json#/email", "r", "t"},
	}
	if err != nil || !slices.Equal(entries, want) {
		t.Errorf("parseAllowList = %+v, %v; want %+v", entries, err, want)
	}
	for _, tc := range []struct{ name, text, want string }{
		{
			"an unknown area", "allow: [{key: models A, reason: r, trigger: t}]\n",
			`entry 1, "models A": a key starts with one of ["model " "round trip " "operation " ` +
				`"reply "], as the failing test prints it`,
		},
		{
			"an area alone", "allow: [{key: 'model ', reason: r, trigger: t}]\n",
			`entry 1, "model ": a key starts with one of`,
		},
		{"a key twice", "allow: [{key: model A, reason: r, trigger: t}, {key: model A, reason: " +
			"r, trigger: t}]\n", `entry 2, "model A": another entry has the key`},
		{
			"no reason", "allow: [{key: model A, trigger: t}]\n",
			`entry 1, "model A": give it a reason and a trigger`,
		},
		{
			"a blank trigger", "allow: [{key: model A, reason: r, trigger: ' '}]\n",
			`entry 1, "model A": give it a reason and a trigger`,
		},
		{
			"a ticket in place of a trigger", "allow: [{key: model A, reason: r, ticket: t}]\n",
			"field ticket not found",
		},
	} {
		if _, err := parseAllowList([]byte(tc.text)); err == nil ||
			!strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: parseAllowList fails with %v, want %q", tc.name, err, tc.want)
		}
	}
}

// TestSentinel checks the counts of a model map against the exported types of package models,
// those of the root package, which a row may name too, and the types that the tests reflect on.
func TestSentinel(t *testing.T) {
	m := modelMap{
		Models: map[string]modelRow{"User": {}, "Kind": {}, "Gone": {}, "Check": {}, "Both": {}},
		Blocks: map[string]string{"Time": "t", "Lost": "l"},
	}
	types := typesByName([]any{Scope{}, Color("")})
	types["User"], types["Kind"] = types["Scope"], types["Color"]
	types["Check"], types["Both"] = types["Scope"], types["Scope"]
	delete(types, "Color")
	models := []string{"Both", "Kind", "New", "Time", "User"}
	found := sentinel(models, []string{"Both", "Check", "Client"}, m, types)
	want := []string{
		"the type New of package models has no row in model-map.yaml: map it to its schema " +
			"under models, or list it under blocks with what it stands for",
		"model-map.yaml maps Both, which package models and the root package both export: " +
			"rename one of the types",
		"model-map.yaml maps Gone, which neither package models nor the root package exports: " +
			"remove its row",
		"model-map.yaml maps Gone, which modelTypes in tools/drift/types_test.go does not " +
			"hold: add it there",
		"model-map.yaml lists the block Lost, which package models does not export: remove it",
		"modelTypes in tools/drift/types_test.go holds Scope, which model-map.yaml does not " +
			"map: map it, or remove it there",
	}
	if got := findingTexts(found); !slices.Equal(got, want) {
		t.Errorf("sentinel =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestReadersOfPackageModels(t *testing.T) {
	items := []surface.Item{
		{Kind: surface.Type, Name: "User", Line: "type User struct"},
		{Kind: surface.Type, Name: "Kind", Line: "type Kind string"},
		{Kind: surface.Const, Name: "KindA", Line: `const KindA Kind = "a"`},
		{Kind: surface.Const, Name: "KindB", Line: `const KindB Kind = "b\"q"`},
		{Kind: surface.Const, Name: "Other", Line: `const Other Level = "x"`},
		{Kind: surface.Const, Name: "Untyped", Line: `const Untyped = "u"`},
		{Kind: surface.Const, Name: "Number", Line: `const Number Level = 1`},
		{Kind: surface.Var, Name: "KindC", Line: `const KindC Kind = "c"`},
		{Kind: surface.Const, Name: "Bad", Line: `const Bad Kind = "\q"`},
		{Kind: surface.Func, Name: "New", Line: "func New() User"},
	}
	if got := exportedTypes(items); !slices.Equal(got, []string{"Kind", "User"}) {
		t.Errorf("exportedTypes = %q", got)
	}
	want := map[string]map[string]string{
		"Kind": {"KindA": "a", "KindB": `b"q`}, "Level": {"Other": "x"},
	}
	if got := enumConstants(items); !reflect.DeepEqual(got, want) {
		t.Errorf("enumConstants = %v, want %v", got, want)
	}
}

// The types of TestLeftOutOf: a check that holds a user, through a pointer, a list and a
// models.Optional, and a summary of a user, which maps to the user's schema and leaves out more
// of it.
type (
	leftOutUser    struct{ Key string }
	leftOutSummary struct{ Key string }
	leftOutPart    struct {
		Users models.Optional[[]*leftOutUser]
	}
	leftOutCheck struct {
		leftOutPart
	}
)

// TestLeftOutOf checks that leftOutOf gives the properties that the rows leave out of each schema
// of a spec, by the schema's name, through the row's own schema and those of its also: those of
// the rows of the type and of the structs that it holds, at any depth, also through a struct
// that it embeds, and not those of another type that maps to the same schema, nor of a row whose
// type the types do not hold.
func TestLeftOutOf(t *testing.T) {
	rows := map[string]modelRow{
		"Check": {
			Spec: "pdp-container", Schema: "Query",
			Also:    []schemaRef{{Spec: "pdp-cloud", Schema: "AllowedQuery"}},
			LeftOut: map[string]string{"sdk": "r", "debug": "r"},
		},
		"User":    {Spec: "pdp-container", Schema: "User", LeftOut: map[string]string{"name": "r"}},
		"Summary": {Spec: "pdp-container", Schema: "User", LeftOut: map[string]string{"key": "r"}},
		"Plain":   {Spec: "pdp-cloud", Schema: "Plain"},
		"Gone":    {Spec: "pdp-container", Schema: "Gone", LeftOut: map[string]string{"x": "r"}},
	}
	types := map[string]reflect.Type{
		"Check": reflect.TypeFor[leftOutCheck](), "User": reflect.TypeFor[leftOutUser](),
		"Summary": reflect.TypeFor[leftOutSummary](), "Plain": reflect.TypeFor[string](),
	}
	for _, tc := range []struct {
		typ  reflect.Type
		spec string
		want map[string][]string
	}{
		{
			reflect.TypeFor[leftOutCheck](), "pdp-container",
			map[string][]string{"Query": {"debug", "sdk"}, "User": {"name"}},
		},
		{
			reflect.TypeFor[leftOutCheck](), "pdp-cloud",
			map[string][]string{"AllowedQuery": {"debug", "sdk"}},
		},
		{reflect.TypeFor[leftOutCheck](), defaultSpec, map[string][]string{}},
		{
			reflect.TypeFor[[]leftOutUser](), "pdp-container",
			map[string][]string{"User": {"name"}},
		},
		{
			reflect.TypeFor[leftOutSummary](), "pdp-container",
			map[string][]string{"User": {"key"}},
		},
		{reflect.TypeFor[string](), "pdp-cloud", map[string][]string{}},
	} {
		if got := leftOutOf(rows, types, tc.typ, tc.spec); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("leftOutOf(%s, %s) = %v, want %v", tc.typ, tc.spec, got, tc.want)
		}
	}
}

func TestSentModels(t *testing.T) {
	type (
		Leaf    struct{ Name string }
		Branch  struct{ Leaves []*Leaf }
		Request struct {
			Branch  models.Optional[map[string][2]Branch]
			Again   *Request
			Kind    Color
			Second  models.Time
			Outside time.Location
		}
		Alone struct{ Leaf Leaf }
	)
	types := typesByName([]any{Request{}, Alone{}, Leaf{}})
	ops := []rest.Op{
		{ID: "create", RequestModel: "Request"},
		{ID: "update", RequestModel: "Request"},
		{ID: "get", ResponseModel: "Alone"},
		{ID: "lost", RequestModel: "Lost"},
		{ID: "leaf", RequestModel: "Leaf"},
		{ID: "bulk", RequestModel: "[]Alone"},
	}
	got := sentModels(ops, types, []string{reflect.TypeFor[Leaf]().PkgPath(), modelsPath})
	want := map[string]string{
		"Request": "create", "Branch": "create", "Leaf": "create", "Time": "create",
		"Alone": "bulk",
	}
	if !maps.Equal(got, want) {
		t.Errorf("sentModels = %v, want %v", got, want)
	}
}

// TestReport checks that report fails with each finding that no entry accepts, by its whole key,
// with each entry of the area that accepts none, and with each error, and that no entry accepts a
// finding without a key, one of the SDK's own files.
func TestReport(t *testing.T) {
	r := &repository{allow: []allowEntry{
		{Key: "model A field a"}, {Key: "model B without model"}, {Key: "reply x"}, {Key: ""},
	}}
	tb := faketb.New(t)
	r.report(tb, "model ", []finding{
		{"model A field a", "one"},
		{"model A field a", "two"},
		{"model A field a value", "three"},
		{"model B", "four"},
		{"", "a finding of the SDK's own files"},
	}, []error{errors.New("Odd: a keyword")})
	want := []string{
		"DRIFT: model A field a value: three",
		"DRIFT: model B: four",
		"DRIFT: a finding of the SDK's own files",
		`DRIFT: allow.yaml: the entry "model B without model" accepts no finding: remove it`,
		"DID NOT RUN: Odd: a keyword",
	}
	if got := tb.Take(); !slices.Equal(got, want) {
		t.Errorf("report fails with\n%s\nwant\n%s", strings.Join(got, "\n"),
			strings.Join(want, "\n"))
	}
}

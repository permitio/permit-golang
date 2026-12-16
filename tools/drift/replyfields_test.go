package drift

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/models"
)

// The tests in this file check the ReplyCredentials of the operations of the registry, the fields
// of their replies whose values join the client's redaction set, against their reply models.

// userCredentials are the operations whose replies hold the credentials of a user, not of the
// account, which the client does not keep, with what they return: they name no
// ReplyCredentials, although their models hold a models.Secret.
var userCredentials = map[string]string{
	"elements_login_as": "the token, the bearer token and the redirect URL of a login of a user",
}

// TestRepositoryReplyCredentials checks that the ReplyCredentials of each operation of the
// registry are the fields of its ResponseModel that hold a models.Secret, and the credentials
// that the rows of model-map.yaml of the types that it holds leave out, so that each credential
// of the account that a reply returns joins the client's redaction set, whether the SDK reads it
// or not, and no value of the application's data does; and that an operation of userCredentials
// names none.
func TestRepositoryReplyCredentials(t *testing.T) {
	data, err := os.ReadFile(modelMapFile)
	if err != nil {
		t.Fatal(err)
	}
	m, err := parseModelMap(data)
	if err != nil {
		t.Fatalf("%s: %v", modelMapFile, err)
	}
	ops := rest.Default().Ops()
	types := typesByName(modelTypes)
	for _, problem := range replyCredentialProblems(ops, types,
		omittedCredentials(m.Models, types), userCredentials) {
		t.Error(problem)
	}
	t.Logf("checked the reply credentials of the %d operations of the registry", len(ops))
}

// omittedCredentials returns the left_out_credentials of each row of rows whose type types holds
// by name, by the type.
func omittedCredentials(rows map[string]modelRow, types map[string]reflect.Type,
) map[reflect.Type][]string {
	omitted := map[reflect.Type][]string{}
	for name, row := range rows {
		if t, ok := types[name]; ok && len(row.LeftOutCredentials) > 0 {
			omitted[t] = row.LeftOutCredentials
		}
	}
	return omitted
}

// replyCredentialProblems returns a problem for each operation of ops whose ReplyCredentials, in
// any order, are not the credentialFields of its ResponseModel, which types holds by name, with
// the credentials that omitted gives for the types that it holds, or are not empty for an
// operation of users; and for each operation of users that ops does not hold or whose model
// holds no credential.
func replyCredentialProblems(ops []rest.Op, types map[string]reflect.Type,
	omitted map[reflect.Type][]string, users map[string]string,
) []string {
	var problems []string
	held := map[string]bool{}
	for _, op := range ops {
		name, _ := responseModel(op)
		var want []string
		if t, ok := types[name]; ok {
			want = credentialFields(t, omitted)
		}
		if _, ok := users[op.ID]; ok {
			held[op.ID] = true
			if len(want) == 0 {
				problems = append(problems, "userCredentials lists "+op.ID+", whose reply "+
					"holds no models.Secret: remove it")
			}
			want = nil
		}
		got := slices.Sorted(slices.Values(op.ReplyCredentials))
		if !slices.Equal(got, want) {
			problems = append(problems, fmt.Sprintf("the operation %s names the "+
				"ReplyCredentials %q, want %q, the fields of its ResponseModel %q that hold a "+
				"models.Secret or that its rows of model-map.yaml list in left_out_credentials; "+
				"list it in userCredentials when they hold the credentials of a user", op.ID,
				got, want, name))
		}
	}
	for _, id := range slices.Sorted(maps.Keys(users)) {
		if !held[id] {
			problems = append(problems, "userCredentials lists "+id+", which the registry "+
				"does not hold: remove it")
		}
	}
	return problems
}

// unmarshalerType is json.Unmarshaler, of a type that reads its own JSON.
var unmarshalerType = reflect.TypeFor[json.Unmarshaler]()

// credentialFields returns the JSON names, sorted and each once, of the fields of the struct t, at
// any depth, that hold a credential: those whose type is a models.Secret, or a type that reads
// its own JSON and holds one, such as models.ProxySecret, whose own fields are not the reply's,
// after the pointers, slices, arrays, maps and models.Optional around it; and the properties that
// omitted gives for t or for a struct that it holds, the credentials of the reply that a type
// has no field for, so that the SDK never reads them.
func credentialFields(t reflect.Type, omitted map[reflect.Type][]string) []string {
	found := map[string]bool{}
	visitCredentials(t, omitted, found, map[reflect.Type]bool{})
	return slices.Sorted(maps.Keys(found))
}

// visitCredentials adds to found the JSON names of the fields of t that credentialFields returns,
// and the properties that omitted gives for t; seen holds the structs visited already, so that a
// struct that holds itself ends.
func visitCredentials(t reflect.Type, omitted map[reflect.Type][]string, found map[string]bool,
	seen map[reflect.Type]bool,
) {
	t = innerType(t)
	if t.Kind() != reflect.Struct || seen[t] {
		return
	}
	seen[t] = true
	for _, property := range omitted[t] {
		found[property] = true
	}
	fields, _ := jsonFields(t)
	for name, field := range fields {
		inner := innerType(field.typ)
		if !reflect.PointerTo(inner).Implements(unmarshalerType) {
			visitCredentials(inner, omitted, found, seen)
			continue
		}
		if holdsSecret(inner, map[reflect.Type]bool{}) {
			found[name] = true
		}
	}
}

// holdsSecret reports whether t is a models.Secret or holds one in a field, with a JSON name or
// not, at any depth; seen holds the structs visited already.
func holdsSecret(t reflect.Type, seen map[reflect.Type]bool) bool {
	t = innerType(t)
	if t == secretType {
		return true
	}
	if t.Kind() != reflect.Struct || seen[t] {
		return false
	}
	seen[t] = true
	for field := range t.Fields() {
		if holdsSecret(field.Type, seen) {
			return true
		}
	}
	return false
}

// innerType returns t without the pointers, slices, arrays, maps and models.Optional around it.
func innerType(t reflect.Type) reflect.Type {
	for {
		if inner := optionalOf(t); inner != nil {
			t = inner
			continue
		}
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			t = t.Elem()
		default:
			return t
		}
	}
}

// The types of TestCredentialFields.
type (
	// credentialPart is a struct that credentialModel embeds, whose fields are its own.
	credentialPart struct {
		Embedded models.Secret `json:"embedded_secret"`
	}

	// credentialItem is a struct of a list, whose credential is at a depth of its own.
	credentialItem struct {
		Token models.Secret `json:"token"`
		Note  string        `json:"note"`
	}

	// ownCredential reads its own JSON, as models.ProxySecret does, and holds a credential in a
	// field without a JSON name.
	ownCredential struct {
		Credential *models.Secret
	}

	// ownPlain reads its own JSON, as models.Time does, and holds no credential.
	ownPlain struct {
		Note string `json:"note"`
	}

	// credentialLoop holds itself, so that a walk of its fields must end.
	credentialLoop struct {
		Next *credentialLoop `json:"next"`
	}

	// omittingItem is a struct of a list that has no field for the credentials of its object,
	// which omitted gives for it.
	omittingItem struct {
		Name string `json:"name"`
	}

	// omittingModel holds omittingItem in a list, and a credential of its own.
	omittingModel struct {
		Items []omittingItem `json:"items"`
		Plain models.Secret  `json:"plain"`
	}

	// credentialModel holds credentials in each shape that credentialFields finds, and values
	// that are not credentials.
	credentialModel struct {
		credentialPart
		Plain    models.Secret                  `json:"plain"`
		Pointer  *models.Secret                 `json:"pointer,omitzero"`
		List     []credentialItem               `json:"list"`
		ByName   map[string]models.Secret       `json:"by_name"`
		Own      *ownCredential                 `json:"own"`
		Optional models.Optional[models.Secret] `json:"optional"`
		OwnPlain ownPlain                       `json:"own_plain"`
		Loop     credentialLoop                 `json:"loop"`
		Data     models.Attributes              `json:"data"`
		Name     string                         `json:"name"`
		Skipped  models.Secret                  `json:"-"`
	}
)

// errOwnJSON is the error of the UnmarshalJSON methods of the types of TestCredentialFields,
// which no test decodes into.
var errOwnJSON = errors.New("drift: a type of TestCredentialFields is never decoded")

// UnmarshalJSON makes ownCredential a type that reads its own JSON.
func (*ownCredential) UnmarshalJSON([]byte) error { return errOwnJSON }

// UnmarshalJSON makes ownPlain a type that reads its own JSON.
func (*ownPlain) UnmarshalJSON([]byte) error { return errOwnJSON }

// TestCredentialFields checks the fields that credentialFields finds: a models.Secret directly,
// through a pointer, a slice, a map, a models.Optional and a struct that the model embeds, under
// the key of a nested struct at its own depth, and a type that reads its own JSON and holds one,
// under its own key; not a type that reads its own JSON and holds none, other values, nor a
// field that JSON skips. A struct that holds itself ends the walk, and a model without a
// credential has none. The credentials that omitted gives for a type join those of each model
// that holds it, at any depth, or that is it, and of no other.
func TestCredentialFields(t *testing.T) {
	want := []string{"by_name", "embedded_secret", "optional", "own", "plain", "pointer", "token"}
	got := credentialFields(reflect.TypeFor[credentialModel](), nil)
	if !slices.Equal(got, want) {
		t.Errorf("credentialFields = %q, want %q", got, want)
	}
	for _, typ := range []reflect.Type{
		reflect.TypeFor[models.UserRead](), reflect.TypeFor[credentialLoop](),
		reflect.TypeFor[string](),
	} {
		if got := credentialFields(typ, nil); len(got) != 0 {
			t.Errorf("credentialFields(%s) = %q, want none", typ, got)
		}
	}
	omitted := map[reflect.Type][]string{
		reflect.TypeFor[omittingItem](): {"client_secret", "access_token"},
	}
	for _, tc := range []struct {
		typ  reflect.Type
		want []string
	}{
		{reflect.TypeFor[omittingModel](), []string{"access_token", "client_secret", "plain"}},
		{reflect.TypeFor[[]omittingItem](), []string{"access_token", "client_secret"}},
		{reflect.TypeFor[credentialItem](), []string{"token"}},
	} {
		if got := credentialFields(tc.typ, omitted); !slices.Equal(got, tc.want) {
			t.Errorf("credentialFields(%s) with omitted credentials = %q, want %q", tc.typ, got,
				tc.want)
		}
	}
}

// TestOmittedCredentials checks that omittedCredentials gives the left_out_credentials of each
// row whose type types holds, by the type, and nothing for a row without any or of a type that
// types does not hold.
func TestOmittedCredentials(t *testing.T) {
	rows := map[string]modelRow{
		"Item":  {Schema: "Item", LeftOutCredentials: []string{"client_secret"}},
		"Model": {Schema: "Model"},
		"Gone":  {Schema: "Gone", LeftOutCredentials: []string{"token"}},
	}
	types := map[string]reflect.Type{
		"Item": reflect.TypeFor[omittingItem](), "Model": reflect.TypeFor[omittingModel](),
	}
	want := map[reflect.Type][]string{reflect.TypeFor[omittingItem](): {"client_secret"}}
	if got := omittedCredentials(rows, types); !reflect.DeepEqual(got, want) {
		t.Errorf("omittedCredentials = %v, want %v", got, want)
	}
}

// TestReplyCredentialProblems checks the problems of the ReplyCredentials of operations: none for
// those that name the credential fields of their models in any order, a model without any that
// names none, and an operation of the users' list that names none; one for an operation that
// names a field of none, misses one, names one of a model without any or one of a model that
// types does not hold, or names one although the users' list holds it; and one for each entry
// of the users' list whose operation is not there or whose model holds no credential.
func TestReplyCredentialProblems(t *testing.T) {
	types := map[string]reflect.Type{
		"Model": reflect.TypeFor[credentialModel](), "User": reflect.TypeFor[models.UserRead](),
		"Login": reflect.TypeFor[credentialItem](), "Omitting": reflect.TypeFor[omittingModel](),
		"Item": reflect.TypeFor[omittingItem](),
	}
	omitted := map[reflect.Type][]string{reflect.TypeFor[omittingItem](): {"client_secret"}}
	fields := []string{"token", "plain", "by_name", "own", "optional", "pointer", "embedded_secret"}
	valid := []rest.Op{
		{ID: "read_model", ResponseModel: "Model", ReplyCredentials: fields},
		{ID: "list_models", ResponseModel: "[]Model", ReplyCredentials: fields},
		{ID: "get_user", ResponseModel: "User"},
		{ID: "is_allowed"},
		{ID: "login", ResponseModel: "Login"},
		{
			ID: "read_omitting", ResponseModel: "Omitting",
			ReplyCredentials: []string{"plain", "client_secret"},
		},
		{ID: "list_items", ResponseModel: "Item", ReplyCredentials: []string{"client_secret"}},
	}
	users := map[string]string{"login": "the credentials of a user"}
	if problems := replyCredentialProblems(valid, types, omitted, users); problems != nil {
		t.Errorf("replyCredentialProblems of valid operations = %q, want none", problems)
	}
	for _, tc := range []struct {
		name  string
		op    rest.Op
		users map[string]string
		want  []string
	}{
		{
			name: "a field that holds no credential",
			op: rest.Op{
				ID: "read_model", ResponseModel: "Model",
				ReplyCredentials: append(slices.Clone(fields), "name"),
			},
			users: map[string]string{},
			want: []string{`the operation read_model names the ReplyCredentials ["by_name" ` +
				`"embedded_secret" "name" "optional" "own" "plain" "pointer" "token"], want ` +
				`["by_name" "embedded_secret" "optional" "own" "plain" "pointer" "token"], the ` +
				`fields of its ResponseModel "Model" that hold a models.Secret or that its rows ` +
				`of model-map.yaml list in left_out_credentials; list it in userCredentials ` +
				`when they hold the credentials of a user`},
		},
		{
			name:  "a credential that is missing",
			op:    rest.Op{ID: "read_model", ResponseModel: "Model", ReplyCredentials: fields[1:]},
			users: map[string]string{},
			want: []string{`the operation read_model names the ReplyCredentials ["by_name" ` +
				`"embedded_secret" "optional" "own" "plain" "pointer"], want ["by_name" ` +
				`"embedded_secret" "optional" "own" "plain" "pointer" "token"]`},
		},
		{
			name: "an attribute of a user",
			op: rest.Op{
				ID: "get_user", ResponseModel: "User", ReplyCredentials: []string{"password"},
			},
			users: map[string]string{},
			want: []string{`the operation get_user names the ReplyCredentials ["password"], ` +
				`want [], the fields of its ResponseModel "User"`},
		},
		{
			name: "a credential that a model leaves out, which the operation does not name",
			op: rest.Op{
				ID: "list_items", ResponseModel: "Item", ReplyCredentials: []string{},
			},
			users: map[string]string{},
			want: []string{`the operation list_items names the ReplyCredentials [], want ` +
				`["client_secret"], the fields of its ResponseModel "Item" that hold a ` +
				`models.Secret or that its rows of model-map.yaml list in left_out_credentials`},
		},
		{
			name:  "a model that types does not hold",
			op:    rest.Op{ID: "get_gone", ResponseModel: "Gone", ReplyCredentials: []string{"x"}},
			users: map[string]string{},
			want: []string{`the operation get_gone names the ReplyCredentials ["x"], want [], ` +
				`the fields of its ResponseModel "Gone"`},
		},
		{
			name: "the login of a user that names its credentials",
			op: rest.Op{
				ID: "login", ResponseModel: "Login", ReplyCredentials: []string{"token"},
			},
			users: users,
			want: []string{`the operation login names the ReplyCredentials ["token"], want [], ` +
				`the fields of its ResponseModel "Login"`},
		},
		{
			name:  "a user entry whose model holds no credential",
			op:    rest.Op{ID: "get_user", ResponseModel: "User"},
			users: map[string]string{"get_user": "a user"},
			want: []string{"userCredentials lists get_user, whose reply holds no " +
				"models.Secret: remove it"},
		},
		{
			name:  "a user entry without its operation",
			op:    rest.Op{ID: "get_user", ResponseModel: "User"},
			users: map[string]string{"gone": "a user"},
			want: []string{"userCredentials lists gone, which the registry does not hold: " +
				"remove it"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := replyCredentialProblems([]rest.Op{tc.op}, types, omitted, tc.users)
			if len(got) != len(tc.want) {
				t.Fatalf("replyCredentialProblems = %q, want %d problems", got, len(tc.want))
			}
			for i, want := range tc.want {
				if !strings.HasPrefix(got[i], want) {
					t.Errorf("problem %d is %q, want one that starts with %q", i, got[i], want)
				}
			}
		})
	}
}

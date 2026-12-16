package permit_test

import (
	"errors"
	"fmt"
	"iter"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/internal/surface"
	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/models"
)

// The tests of this file check what every public method does alike, over the wire cases of
// wireCaseLists, so that the tests of a service check only what is its own. Each covers every
// method with a wire case, in each mode of the case. What they expect comes from the wire case and
// from the HTTP method and the route of its operation, not from the registry of the operations,
// and the tables below name the operations that differ: a change to the registry that changes what
// a method does fails a test. A new list needs a line in listForms; nothing else needs one unless
// it differs.

// listForm is the form of a page of a list in the reply.
type listForm int

const (
	// The zero listForm is the form of a list that listForms does not name.
	_ listForm = iota

	// arrayForm is a JSON array of the items, and no other.
	arrayForm

	// pageForm is the paginated object that holds the items in data, and no other.
	pageForm

	// eitherForm is either of the two.
	eitherForm

	// tokenForm is a page of the AuthZEN API, which names the next page with a token. The tests of
	// the AuthZEN service check how its iterators follow it.
	tokenForm
)

// listForms are the forms of the operations that have an iterator over their items, an All method.
var listForms = map[string]listForm{
	"get_condition_set_ancestors":      arrayForm,
	"get_condition_set_descendants":    arrayForm,
	"list_access_requests":             pageForm,
	"list_api_keys":                    pageForm,
	"list_audit_logs":                  pageForm,
	"list_condition_sets":              eitherForm,
	"list_direct_group":                pageForm,
	"list_elements_configs":            eitherForm,
	"list_environments":                arrayForm,
	"list_group_children":              pageForm,
	"list_group_parents":               pageForm,
	"list_group_roles":                 pageForm,
	"list_group_users":                 pageForm,
	"list_operation_approvals":         pageForm,
	"list_pdp_configs":                 arrayForm,
	"list_policy_guard_rules":          arrayForm,
	"list_policy_guard_scopes":         arrayForm,
	"list_projects":                    arrayForm,
	"list_proxy_configs":               arrayForm,
	"list_relationship_tuples":         eitherForm,
	"list_resource_action_groups":      arrayForm,
	"list_resource_actions":            arrayForm,
	"list_resource_attributes":         arrayForm,
	"list_resource_instances":          eitherForm,
	"list_resource_instances_detailed": pageForm,
	"list_resource_relations":          pageForm,
	"list_resource_roles":              arrayForm,
	"list_resources":                   eitherForm,
	"list_role_assignments":            eitherForm,
	"list_role_assignments_detailed":   pageForm,
	"list_roles":                       eitherForm,
	"list_set_permissions":             arrayForm,
	"list_tenant_users":                pageForm,
	"list_tenants":                     eitherForm,
	"list_user_attributes":             arrayForm,
	"list_user_invites":                pageForm,
	"list_users":                       pageForm,
	"search_action_handler":            tokenForm,
	"search_resource_handler":          tokenForm,
	"search_subject_handler":           tokenForm,

	"list_relationship_tuples_detailed":                pageForm,
	"list_role_assignments_local_role_assignments_get": arrayForm,
	"list_access_requests_v2_elements__proj_id___env_id__config__" +
		"elements_config_id__access_requests_get": pageForm,
}

// resendExceptions say whether the client sends a request again after a 503, for the operations of
// the Permit API whose HTTP method says otherwise: it sends a GET, a PUT, a PATCH and a DELETE
// again, and not a POST.
var resendExceptions = map[string]bool{
	// These set a state that a second request leaves as it is, or ask for a refresh.
	"assign_permissions_to_role":          true,
	"assign_permissions_to_resource_role": true,
	"refresh_environment_pdp_data":        true,
	"refresh_pdp_data":                    true,

	// The API does not say that a second request does the same.
	"update_proxy_config":   false,
	"assign_user_to_group":  false,
	"assign_group_to_group": false,
}

// opRotateKey is the one operation whose request is never sent twice, not even after a 429, and
// opReplaceUser the one whose request is sent again after a 409.
const (
	opRotateKey   = "rotate_api_key"
	opReplaceUser = "replace_user"
)

// noBody is the body of the replies with an error status.
const noBody = `{"detail":"no"}`

// opRemoveGroupUser is the one DELETE whose route ends with a key and for which a 404 is an error:
// the key of the user does not name the membership that the call removes.
const opRemoveGroupUser = "remove_user_from_group"

// containerRoutes are the routes of the PDP, next to those under /facts, that only the PDP
// container serves.
var containerRoutes = []string{
	"POST /allowed/all-tenants", "POST /allowed_url", "GET /local/role_assignments",
}

// replyModel is the model that an error of a malformed reply names, and a reply with a field of it
// of another type.
type replyModel struct{ name, wrongType string }

// replyModels are the models of the replies of the operations whose method returns another type.
var replyModels = map[string]replyModel{
	"get_api_key_scope":             {"models.APIKeyScopeRead", `{"project_id":1}`},
	"get_role_ancestors":            {"models.RoleList", `{"roles":[{"key":1}]}`},
	"get_role_descendants":          {"models.RoleList", `{"roles":{"data":[{"key":1}]}}`},
	"get_resource_role_ancestors":   {"models.ResourceRoleList", `{"roles":[{"key":1}]}`},
	"get_resource_role_descendants": {"models.ResourceRoleList", `{"roles":{"data":{}}}`},
	opReplaceUser:                   {"models.UserRead", `{"key":1}`},
	"authzen_metadata_handler":      {"JSON object", `{"policy_decision_point":1}`},

	"list_role_assignments_local_role_assignments_get": {"items", `[{"user":1}]`},
}

// wireMethod is a public method that has a wire case, which the shared tests also call with
// arguments of their own.
type wireMethod struct {
	// wireCase is the first case of the method.
	wireCase

	// params are the parameters of the method, with the context first.
	params []surface.Param
}

// wireMethods returns the methods that have a wire case, in the order of the cases.
func wireMethods(t *testing.T) []wireMethod {
	t.Helper()
	items := publicMethods(readSurface(t)[0].Items)
	seen := make(map[string]bool)
	var methods []wireMethod
	for _, c := range wireCases(t) {
		if !seen[c.Method] {
			seen[c.Method] = true
			methods = append(methods, wireMethod{wireCase: c, params: items[c.Method].Params})
		}
	}
	return methods
}

// bind returns the method of client, or false for a function that takes a *Client, such as
// FilterObjects, which has type parameters. It fails the test when client has no such method.
func (m wireMethod) bind(t *testing.T, client *permit.Client) (reflect.Value, bool) {
	t.Helper()
	typ, name, isMethod := strings.Cut(m.Method, ".")
	if !isMethod {
		return reflect.Value{}, false
	}
	recv := reflect.ValueOf(client)
	if typ != "Client" {
		for _, field := range recv.Elem().Fields() {
			if field.Kind() == reflect.Pointer && field.Type().Elem().Name() == typ {
				recv = field
			}
		}
	}
	fn := recv.MethodByName(name)
	if !fn.IsValid() {
		t.Fatalf("the client has no field of the type *%s with the method %s", typ, name)
	}
	return fn, true
}

// isIterator reports whether fn returns an iterator, as an All method does.
func isIterator(fn reflect.Value) bool {
	return fn.Type().NumOut() == 1 && fn.Type().Out(0).Kind() == reflect.Func
}

// keySlot is where a call takes the value of a placeholder of its route: the argument, and the
// field of it when the argument is a struct.
type keySlot struct {
	placeholder string
	arg         int
	field       string
}

// set sets the value of the placeholder in args to key.
func (s keySlot) set(args []reflect.Value, key string) {
	arg := args[s.arg]
	if s.field != "" {
		arg = arg.FieldByName(s.field)
	}
	arg.SetString(key)
}

// keySlots returns the slots of the placeholders that the arguments of the method fill, in the
// order of the route. It fails the test for a placeholder that neither an argument nor the scope
// of the client fills.
func (m wireMethod) keySlots(t *testing.T) []keySlot {
	t.Helper()
	placeholders, err := routePlaceholders(m.Route)
	if err != nil {
		t.Fatal(err)
	}
	var slots []keySlot
	for _, placeholder := range placeholders {
		slot, ok := m.keySlot(placeholder)
		if ok {
			slots = append(slots, slot)
		} else if !slices.Contains(scopePlaceholders, placeholder) {
			t.Fatalf("%s has no parameter for {%s} of %s", m.Method, placeholder, m.Route)
		}
	}
	return slots
}

// looksUpScope reports whether the scope of the client fills a placeholder of the route, so that
// a call to the API without a scope looks it up.
func (m wireMethod) looksUpScope(t *testing.T) bool {
	t.Helper()
	placeholders, err := routePlaceholders(m.Route)
	if err != nil {
		t.Fatal(err)
	}
	return len(placeholders) > len(m.keySlots(t))
}

// keySlot returns the slot of placeholder: the string named after it, else the field of a group of
// keys, else the Key of the object that the call sends, as of a user; or false when the method has
// none of them.
func (m wireMethod) keySlot(placeholder string) (keySlot, bool) {
	stem, object := placeholderStem(placeholder), -1
	for i, p := range m.params {
		switch {
		case slices.Contains(groupPlaceholders[p.Type], placeholder):
			field := map[string]string{
				"elementsconfig": "ElementsConfigKey", "user": "UserKey", "tenant": "TenantKey",
			}[stem]
			return keySlot{placeholder, i, field}, true
		case paramStem(p.Name) == stem && p.Type == "string":
			return keySlot{placeholder, i, ""}, true
		case paramStem(p.Name) == stem:
			object = i
		}
	}
	return keySlot{placeholder, object, "Key"}, object >= 0
}

// args returns arguments for fn, the method: the context of t, key-1, key-2 and so on for the
// placeholders of the route, the credential that a call needs before it sends anything, and the
// zero value for everything else, such as nil options.
func (m wireMethod) args(t *testing.T, fn reflect.Value) []reflect.Value {
	t.Helper()
	args := make([]reflect.Value, fn.Type().NumIn())
	for i := range args {
		arg := reflect.New(fn.Type().In(i))
		switch value := arg.Interface().(type) {
		case *permit.ElementsSession:
			value.Token = models.NewSecret(mockpermit.ElementsToken)
		case *models.ProxyConfigUpdate:
			value.Secret.Basic = new(models.NewSecret(fixtureBasicValue))
		}
		args[i] = arg.Elem()
	}
	args[0].Set(reflect.ValueOf(t.Context()))
	for i, slot := range m.keySlots(t) {
		slot.set(args, "key-"+strconv.Itoa(i+1))
	}
	return args
}

// outcome is what a call returned: its result and its error, or the items and the errors that its
// iterator yielded.
type outcome struct {
	result any
	items  []reflect.Value
	errs   []error
}

// String returns o with the texts of its errors.
func (o outcome) String() string {
	return fmt.Sprintf("the result %+v, %d items and the errors %v", o.result, len(o.items), o.errs)
}

// invoke calls fn with args, and reads an iterator to its end. It fails the test when the iterator
// yields an item with an error, or anything after an error.
func invoke(t *testing.T, fn reflect.Value, args []reflect.Value) outcome {
	t.Helper()
	call := fn.Call
	if fn.Type().IsVariadic() {
		call = fn.CallSlice
	}
	out := call(args)
	if isIterator(fn) {
		return drain(t, out[0])
	}
	var o outcome
	if len(out) == 2 {
		o.result = out[0].Interface()
	}
	if err, ok := reflect.TypeAssert[error](out[len(out)-1]); ok {
		o.errs = []error{err}
	}
	return o
}

// drain reads seq, an iterator, as invoke does.
func drain(t *testing.T, seq reflect.Value) outcome {
	t.Helper()
	var o outcome
	for item, yielded := range seq.Seq2() {
		if len(o.errs) > 0 {
			t.Errorf("the iterator yielded %v and %v after the error %v", item, yielded, o.errs[0])
		}
		err, failed := reflect.TypeAssert[error](yielded)
		if !failed {
			o.items = append(o.items, item)
			continue
		}
		if !item.IsZero() {
			t.Errorf("the iterator yielded the item %v with the error %v", item, err)
		}
		o.errs = append(o.errs, err)
	}
	return o
}

// optionsOf returns the argument of args that is the options of a call, set to new options, and
// false when the method takes none.
func optionsOf(args []reflect.Value) (reflect.Value, bool) {
	for _, arg := range args {
		if arg.Kind() == reflect.Pointer && strings.HasSuffix(arg.Type().Elem().Name(), "Options") {
			arg.Set(reflect.New(arg.Type().Elem()))
			return arg.Elem(), true
		}
	}
	return reflect.Value{}, false
}

// isNoResult reports whether got is what a call that fails returns: nil, or the zero value.
func isNoResult(got any) bool {
	return got == nil || reflect.ValueOf(got).IsZero()
}

// wireServers are the servers of a shared test, and the route and the path of the requests of a
// case in a mode.
type wireServers struct {
	api, pdp, to, other *mockpermit.Server
	route, rawPath      string
}

// serveCase starts the servers of the calls of c in mode. The server that they go to answers their
// route with replies.
func serveCase(t *testing.T, c wireCase, mode wireMode, replies ...mockpermit.Reply) wireServers {
	t.Helper()
	s := wireServers{
		api: mockpermit.NewAPI(t), pdp: mockpermit.NewPDP(t), route: c.Route,
		rawPath: c.Request.RawPath,
	}
	s.to, s.other = s.api, s.pdp
	if mode != apiMode {
		s.to, s.other = s.pdp, s.api
	}
	if mode == factsViaPDPMode {
		s.route, _ = factsViaPDP(c.Route)
		s.rawPath, _ = factsViaPDP(c.Request.RawPath)
	}
	if c.Credential != "" && len(replies) > 0 {
		s.to.HandleAs(c.Credential, s.route, replies...)
	} else if len(replies) > 0 {
		s.to.Handle(s.route, replies...)
	}
	return s
}

// client returns a client of the servers for mode, with opts. Give it the scope of the runner,
// inWireScope, unless the test is about the scope.
func (s wireServers) client(t *testing.T, mode wireMode, opts ...permit.Option) *permit.Client {
	t.Helper()
	if mode == factsViaPDPMode {
		opts = append(opts, permit.WithFactsViaPDP())
	}
	return wireTestClient(t, s.api, s.pdp, opts...)
}

// inWireScope is the scope of the runner.
var inWireScope = permit.WithScope(wireProject, wireEnvironment)

// wireCaseModes ranges over the wire cases, each with each of its modes.
func wireCaseModes(t *testing.T) iter.Seq2[wireCase, wireMode] {
	t.Helper()
	cases := wireCases(t)
	return func(yield func(wireCase, wireMode) bool) {
		for _, c := range cases {
			for _, mode := range c.Modes {
				if !yield(c, mode) {
					return
				}
			}
		}
	}
}

// checkReplyError checks that err is the *permit.Error of a reply with status to a request of c
// along route, and that the call returned no result with it.
func checkReplyError(t *testing.T, c wireCase, route string, status int, got any, err error) {
	t.Helper()
	_, path, _ := strings.Cut(route, " ")
	e, ok := errors.AsType[*permit.Error](err)
	if !ok {
		t.Fatalf("the status %d returned %+v and %v, want a *permit.Error", status, got, err)
	}
	if e.Op != c.Op || e.Route != path || e.StatusCode != status {
		t.Errorf("the status %d returned %v, want the error of %s along %s with the status", status,
			err, c.Op, path)
	}
	if !isNoResult(got) {
		t.Errorf("the status %d returned %+v with the error %v, want no result", status, got, err)
	}
}

// waitForSync replaces the services of client that have a WaitForSync method by the copies that it
// returns for timeout and opts.
func waitForSync(client *permit.Client, timeout time.Duration, opts ...permit.SyncOption) {
	client.Tenants = client.Tenants.WaitForSync(timeout, opts...)
	client.Users = client.Users.WaitForSync(timeout, opts...)
	client.RoleAssignments = client.RoleAssignments.WaitForSync(timeout, opts...)
	client.ResourceInstances = client.ResourceInstances.WaitForSync(timeout, opts...)
	client.RelationshipTuples = client.RelationshipTuples.WaitForSync(timeout, opts...)
}

// TestEveryMethodAfterClose checks that each method returns ErrClosed after Close, and no result,
// and that its iterator yields it once: with the arguments of its wire cases, and with arguments
// that it rejects before Close, such as empty keys, a Page less than zero and a wait for sync that
// it cannot make. A decision may return the error of such arguments instead, as it checks them
// first. No call sends a request, not even the lookup of the scope.
func TestEveryMethodAfterClose(t *testing.T) {
	methods, cases := wireMethods(t), wireCases(t)
	for name, opts := range map[string][]permit.Option{
		"without a scope":   nil,
		"in a scope":        {inWireScope},
		"facts via the PDP": {permit.WithFactsViaPDP()},
	} {
		t.Run(name, func(t *testing.T) {
			api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
			client := wireTestClient(t, api, pdp, opts...)
			if err := client.Close(); err != nil {
				t.Fatal(err)
			}
			for _, waiting := range []bool{false, true} {
				if waiting {
					waitForSync(client, -time.Second)
				}
				for _, c := range cases {
					if got, err := c.Call(t.Context(), client); !errors.Is(err, permit.ErrClosed) ||
						!isNoResult(got) {
						t.Errorf("%s returned %+v and %v, want ErrClosed", c.Method, got, err)
					}
				}
				for _, m := range methods {
					fn, ok := m.bind(t, client)
					if !ok {
						continue
					}
					o := invoke(t, fn, rejectedArgs(t, fn))
					checksFirst := m.Modes[0] == pdpMode && strings.HasPrefix(m.Route, "POST ")
					if len(o.errs) != 1 || !isNoResult(o.result) || o.items != nil ||
						!errors.Is(o.errs[0], permit.ErrClosed) &&
							(!checksFirst || !errors.Is(o.errs[0], permit.ErrInvalidConfig)) {
						t.Errorf("%s with arguments that it rejects returned %v, want ErrClosed",
							m.Method, o)
					}
				}
			}
			api.AssertUntouched()
			pdp.AssertUntouched()
		})
	}
}

// rejectedArgs returns arguments for fn that a call rejects: no key, no token, and options whose
// Page or Wait is less than zero and whose attribute filter is the zero one.
func rejectedArgs(t *testing.T, fn reflect.Value) []reflect.Value {
	t.Helper()
	args := make([]reflect.Value, fn.Type().NumIn())
	for i := range args {
		args[i] = reflect.New(fn.Type().In(i)).Elem()
	}
	args[0].Set(reflect.ValueOf(t.Context()))
	if options, ok := optionsOf(args); ok {
		for _, name := range []string{"Page", "Wait"} {
			if field := options.FieldByName(name); field.IsValid() {
				field.SetInt(-1)
			}
		}
		if field := options.FieldByName("Attributes"); field.IsValid() {
			field.Set(reflect.ValueOf([]permit.AttributeFilter{{}}))
		}
	}
	return args
}

// TestEveryMethodOfAMalformedReply checks that a reply in 200-299 that does not hold what the
// method returns is an error that names the operation, its route, the status and the model, and no
// result: an empty body, null, another JSON value, the form of a list that the route does not
// answer, a field of another type and a body with more after its value. A decision of the PDP
// matches ErrMalformedDecision. A method that returns only an error reads no body, so it takes any.
func TestEveryMethodOfAMalformedReply(t *testing.T) {
	for c, mode := range wireCaseModes(t) {
		t.Run(c.Method+"/"+string(mode), func(t *testing.T) {
			if _, ok := c.WantResult.(wireNoResult); ok {
				s := serveCase(t, c, mode, mockpermit.Reply{Body: `{"key":`})
				client := s.client(t, mode, wireScope(c.Route)...)
				if _, err := c.Call(t.Context(), client); err != nil {
					t.Errorf("a method that reads no reply returned %v", err)
				}
				return
			}
			want, bodies := malformedReplies(t, c)
			replies := make([]mockpermit.Reply, len(bodies))
			for i, body := range bodies {
				replies[i] = mockpermit.Reply{Body: body}
			}
			s := serveCase(t, c, mode, replies...)
			client := s.client(t, mode, wireScope(c.Route)...)
			for _, body := range bodies {
				got, err := c.Call(t.Context(), client)
				checkReplyError(t, c, s.route, http.StatusOK, got, err)
				if want == "" && !errors.Is(err, permit.ErrMalformedDecision) ||
					!strings.HasSuffix(err.Error(), want) {
					t.Errorf("the reply %q returned %v, want an error that ends in %q, or that "+
						"matches ErrMalformedDecision when that is empty", body, err, want)
				}
			}
			if n := len(s.to.Requests()); n != len(bodies) {
				t.Errorf("the calls sent %d requests for %d replies, want no other", n, len(bodies))
			}
		})
	}
}

// malformedReplies returns the bodies of the replies that are malformed for c, and the text of the
// cause of their error, or "" for a decision of the PDP.
func malformedReplies(t *testing.T, c wireCase) (want string, bodies []string) {
	t.Helper()
	bodies = []string{``, ` `, `null`, `"a"`, `1`, c.Reply.Body + ` {}`, c.Reply.Body[:1]}
	form := listForms[c.Op]
	if form == arrayForm || form == 0 && strings.HasPrefix(c.Reply.Body, "[") {
		bodies = append(bodies, `{}`, `{"data":[]}`)
	}
	if form != arrayForm && form != eitherForm && strings.HasPrefix(c.Reply.Body, "{") {
		bodies = append(bodies, `[]`)
	}
	if form == pageForm || form == eitherForm {
		bodies = append(bodies, `{}`, `{"data":null}`, `{"data":{}}`, `{"data":[1]}`,
			`{"total_count":1,"page_count":1}`)
	}
	if form == arrayForm || form == eitherForm {
		bodies = append(bodies, `[1]`)
	}
	model, ok := replyModels[c.Op]
	switch {
	case !ok && c.Modes[0] == pdpMode:
		return "", bodies
	case !ok:
		model = modelOfResult(t, c)
	case form != 0:
		model.name = "list of " + model.name
	}
	return ": status 200: the reply is not a valid " + model.name, append(bodies, model.wrongType)
}

// modelOfResult returns the model of the reply of c from the type of its result: a *models.X, a
// *permit.Page[models.X] or a []models.X.
func modelOfResult(t *testing.T, c wireCase) replyModel {
	t.Helper()
	typ := reflect.TypeOf(c.WantResult)
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	isList := typ.Kind() == reflect.Slice
	if data, ok := pageItems(typ); ok {
		isList, typ = true, data
	}
	if isList {
		typ = typ.Elem()
	}
	if !strings.HasSuffix(typ.PkgPath(), "/v2/models") {
		t.Fatalf("%s returns a %T, which is no model; name the model of its reply in replyModels",
			c.Method, c.WantResult)
	}
	fields := reflect.VisibleFields(typ)
	first := slices.IndexFunc(fields, func(f reflect.StructField) bool { return !f.Anonymous })
	model := replyModel{"models." + typ.Name(), `{"` + jsonName(fields[first]) + `":[[]]}`}
	if isList {
		model.name = "list of " + model.name
		model.wrongType = "[" + model.wrongType + "]"
		if listForms[c.Op] == pageForm {
			model.wrongType = `{"data":` + model.wrongType + `}`
		}
	}
	return model
}

// pageItems returns the type of the items of a page of typ, a slice, and false when typ is not a
// permit.Page.
func pageItems(typ reflect.Type) (reflect.Type, bool) {
	if typ.Kind() != reflect.Struct || !strings.HasPrefix(typ.Name(), "Page[") {
		return nil, false
	}
	data, ok := typ.FieldByName("Data")
	return data.Type, ok
}

// textField returns the first field of typ, a struct, or of a struct that it embeds, that holds
// text: a string, or a type of package models that is one.
func textField(t *testing.T, typ reflect.Type) reflect.StructField {
	t.Helper()
	for _, field := range reflect.VisibleFields(typ) {
		if field.Type.Kind() == reflect.String && field.IsExported() {
			return field
		}
	}
	t.Fatalf("%v has no field that holds text", typ)
	return reflect.StructField{}
}

// jsonName returns the name of field in JSON.
func jsonName(field reflect.StructField) string {
	if name, _, _ := strings.Cut(field.Tag.Get("json"), ","); name != "" {
		return name
	}
	return field.Name
}

// TestEveryMethodRetries checks when a method sends its request again, with a client that retries
// once: after a 429, which the API did not act on, always but for the rotation of an API key;
// after a 503, only a request that does the same when sent twice, as its HTTP method or
// resendExceptions says; and after a 409, only the PUT of a user. The second request is the same
// as the first, and the method returns the result of its reply. A method that does not send it
// again returns the error of the one reply.
func TestEveryMethodRetries(t *testing.T) {
	ops := make(map[string]bool)
	for c, mode := range wireCaseModes(t) {
		t.Run(c.Method+"/"+string(mode), func(t *testing.T) {
			ops[c.Op] = true
			method, _, _ := strings.Cut(c.Route, " ")
			resends, differs := resendExceptions[c.Op]
			if !differs {
				resends = method != http.MethodPost || mode == pdpMode
			}
			for status, again := range map[int]bool{
				http.StatusTooManyRequests:    c.Op != opRotateKey,
				http.StatusServiceUnavailable: resends && c.Op != opRotateKey,
				http.StatusConflict:           c.Op == opReplaceUser,
			} {
				replies := []mockpermit.Reply{{
					Status: status, Header: http.Header{"Retry-After": {"0"}}, Body: noBody,
				}}
				if again {
					replies = append(replies, c.Reply)
				}
				s := serveCase(t, c, mode, replies...)
				retry := permit.WithRetry(permit.RetryPolicy{MaxRetries: 1})
				client := s.client(t, mode, append(wireScope(c.Route), retry)...)
				got, err := c.Call(t.Context(), client)
				requests := s.to.Requests()
				if len(requests) != len(replies) {
					t.Fatalf("the call sent %d requests after a %d, want %d", len(requests), status,
						len(replies))
				}
				if !again {
					checkReplyError(t, c, s.route, status, got, err)
					continue
				}
				if diff := cmp.Diff(c.WantResult, got); err != nil || diff != "" {
					t.Errorf("the call returned %v after a %d, and a result that differs from "+
						"that of the second reply (-want +got):\n%s", err, status, diff)
				}
				if diff := cmp.Diff(requests[0], requests[1]); diff != "" {
					t.Errorf("the second request after a %d differs (-first +second):\n%s", status,
						diff)
				}
			}
		})
	}
	for op := range resendExceptions {
		if !ops[op] {
			t.Errorf("resendExceptions names %s, the operation of no wire case; remove it", op)
		}
	}
}

// TestEveryMethodOfAMissingObject checks a 404, with a body and without one. A method that deletes
// the object that its path names returns nil, as the object is gone already. Any other returns an
// error that matches ErrNotFound, also one that removes what its body names, as a 404 can mean a
// mistyped key. A 404 without a body to a route that only the PDP container serves matches
// ErrContainerPDPOnly, also for a delete, as the cloud PDP answers so. No method sends another
// request.
func TestEveryMethodOfAMissingObject(t *testing.T) {
	for c, mode := range wireCaseModes(t) {
		t.Run(c.Method+"/"+string(mode), func(t *testing.T) {
			deletes := strings.HasPrefix(c.Route, "DELETE ") && strings.HasSuffix(c.Route, "}") &&
				c.Op != opRemoveGroupUser
			containerOnly := mode == factsViaPDPMode || slices.Contains(containerRoutes, c.Route)
			for _, body := range []string{noBody, ""} {
				reply := mockpermit.Reply{Status: http.StatusNotFound, Body: body}
				s := serveCase(t, c, mode, reply)
				got, err := c.Call(t.Context(), s.client(t, mode, wireScope(c.Route)...))
				if n := len(s.to.Requests()); n != 1 {
					t.Errorf("the call sent %d requests for a 404, want 1", n)
				}
				if deletes && (body != "" || !containerOnly) {
					if err != nil {
						t.Errorf("a 404 with the body %q returned %v, want nil", body, err)
					}
					continue
				}
				checkReplyError(t, c, s.route, http.StatusNotFound, got, err)
				want, other := permit.ErrNotFound, permit.ErrContainerPDPOnly
				if containerOnly && body == "" {
					want, other = other, want
				}
				if !errors.Is(err, want) || errors.Is(err, other) {
					t.Errorf("a 404 with the body %q returned %v, want an error that matches %v "+
						"and not %v", body, err, want, other)
				}
			}
		})
	}
}

// sentKeys are keys that a method sends as one segment of the path, with their escapes.
var sentKeys = map[string]string{
	"a b;c":                "a%20b%3Bc",
	"é":                    "%C3%A9",
	"document:doc-1":       "document:doc-1",
	"idp|dave@example.com": "idp%7Cdave@example.com",
	fixtures.UUIDKey:       fixtures.UUIDKey,
	".hidden":              ".hidden",
	"role.v2..x+1":         "role.v2..x+1",
}

// rejectedKeys are keys that no escaping keeps in one segment of the path, so that they would
// change the route.
var rejectedKeys = []string{"", ".", "..", "a/b", "50%", "a b?c#d"}

// keyOutsideReviews reports whether key holds a character that the calls of the access requests
// and of the operation approvals reject: any but a letter or a digit of ASCII and | @ + - . _.
func keyOutsideReviews(key string) bool {
	return strings.ContainsAny(key, " ;:é")
}

// TestEveryKeyInThePath checks each key that a method takes for a placeholder of its route, one at
// a time: the method sends it escaped as one segment, in its place, or returns an error that
// matches ErrInvalidConfig and names the operation and the placeholder, and sends nothing.
func TestEveryKeyInThePath(t *testing.T) {
	for _, m := range wireMethods(t) {
		slots := m.keySlots(t)
		reviews := strings.Contains(m.Route, "/access_requests") ||
			strings.Contains(m.Route, "/operation_approval")
		for _, mode := range m.Modes {
			for i, slot := range slots {
				name := m.Method + "/" + string(mode) + "/" + slot.placeholder
				t.Run(name, func(t *testing.T) {
					sent := make(map[string]string)
					rejected := slices.Clone(rejectedKeys)
					for key, escaped := range sentKeys {
						if reviews && keyOutsideReviews(key) {
							rejected = append(rejected, key)
							continue
						}
						sent[key] = escaped
					}
					m.checkSentKeys(t, mode, slots, i, sent)
					m.checkRejectedKeys(t, mode, slot, rejected)
				})
			}
		}
	}
}

// checkSentKeys checks that the method sends each key of sent in slot i of slots, and key-1, key-2
// and so on in the others.
func (m wireMethod) checkSentKeys(t *testing.T, mode wireMode, slots []keySlot, i int,
	sent map[string]string,
) {
	t.Helper()
	reply := m.Reply
	if form := listForms[m.Op]; form != 0 {
		reply = listReply(form == pageForm, nil, 0)
	}
	s := serveCase(t, m.wireCase, mode, slices.Repeat([]mockpermit.Reply{reply}, len(sent))...)
	fn, _ := m.bind(t, s.client(t, mode, inWireScope))
	for key, escaped := range sent {
		args := m.args(t, fn)
		slots[i].set(args, key)
		if o := invoke(t, fn, args); o.errs != nil {
			t.Errorf("the key %q returned %v", key, o.errs)
		}
		_, want, _ := strings.Cut(s.route, " ")
		for j, slot := range slots {
			value := "key-" + strconv.Itoa(j+1)
			if j == i {
				value = escaped
			}
			want = strings.Replace(want, "{"+slot.placeholder+"}", value, 1)
		}
		want = strings.Replace(want, "{proj_id}", wireProject, 1)
		want = strings.Replace(want, "{env_id}", wireEnvironment, 1)
		requests := s.to.Requests()
		if len(requests) == 0 || requests[len(requests)-1].RawPath != want {
			t.Errorf("the key %q sent %+v, want the last request to %s", key, requests, want)
		}
	}
}

// checkRejectedKeys checks that the method returns an error for each of keys in slot, and sends
// nothing.
func (m wireMethod) checkRejectedKeys(t *testing.T, mode wireMode, slot keySlot, keys []string) {
	t.Helper()
	s := serveCase(t, m.wireCase, mode)
	fn, _ := m.bind(t, s.client(t, mode, inWireScope))
	for _, key := range keys {
		args := m.args(t, fn)
		slot.set(args, key)
		o := invoke(t, fn, args)
		if len(o.errs) != 1 || !errors.Is(o.errs[0], permit.ErrInvalidConfig) ||
			!strings.Contains(o.errs[0].Error(), ": "+m.Op+": {"+slot.placeholder+"}") ||
			!isNoResult(o.result) {
			t.Errorf("the key %q returned %v, want an error that matches ErrInvalidConfig and "+
				"names {%s}", key, o, slot.placeholder)
		}
	}
	s.api.AssertUntouched()
	s.pdp.AssertUntouched()
}

// listReply returns a reply that holds items, the JSON of each: a JSON array, or, with paged, the
// paginated object with total, the number of items of every page, and a page_count that is not the
// number of pages.
func listReply(paged bool, items []string, total int) mockpermit.Reply {
	array := "[" + strings.Join(items, ",") + "]"
	if !paged {
		return mockpermit.Reply{Body: array}
	}
	return mockpermit.Reply{
		Body: `{"data":` + array + `,"total_count":` + strconv.Itoa(total) + `,"page_count":1}`,
	}
}

// wireList is an operation with an iterator over its items: the All method, the method that reads
// one page, and the form of its replies.
type wireList struct {
	all, page wireMethod
	form      listForm
}

// wireLists returns the lists of the SDK whose pages have a number. It fails the test for an All
// method whose operation listForms does not name or no method reads one page of, and for a line of
// listForms that no All method uses.
func wireLists(t *testing.T) []wireList {
	t.Helper()
	client, err := permit.New(permit.WithAPIKey(mockpermit.APIKey))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	pages, used := make(map[string]wireMethod), make(map[string]bool)
	var lists []wireList
	for _, m := range wireMethods(t) {
		if typ := reflect.TypeOf(m.WantResult); typ.Kind() == reflect.Pointer {
			if _, ok := pageItems(typ.Elem()); ok {
				pages[m.Op] = m
			}
		}
		if fn, ok := m.bind(t, client); ok && isIterator(fn) {
			form := listForms[m.Op]
			used[m.Op] = true
			if form == 0 {
				t.Errorf("%s is an iterator, and listForms does not name the form of %s; add it",
					m.Method, m.Op)
			}
			if form != 0 && form != tokenForm {
				lists = append(lists, wireList{all: m, form: form})
			}
		}
	}
	for i, l := range lists {
		page, ok := pages[l.all.Op]
		if !ok {
			t.Fatalf("no method returns one page of %s, the list of %s", l.all.Op, l.all.Method)
		}
		lists[i].page = page
	}
	for op := range listForms {
		if !used[op] {
			t.Errorf("listForms names %s, the operation of no iterator; remove it", op)
		}
	}
	return lists
}

// wireListModes ranges over the lists of wireLists, each with each mode of its case.
func wireListModes(t *testing.T) iter.Seq2[wireList, wireMode] {
	t.Helper()
	lists := wireLists(t)
	return func(yield func(wireList, wireMode) bool) {
		for _, l := range lists {
			for _, mode := range l.all.Modes {
				if !yield(l, mode) {
					return
				}
			}
		}
	}
}

// forms returns whether each form that the list accepts is the paginated object.
func (l wireList) forms() []bool {
	switch l.form {
	case arrayForm:
		return []bool{false}
	case pageForm:
		return []bool{true}
	case eitherForm:
		return []bool{false, true}
	case tokenForm:
	}
	return nil
}

// item returns the JSON of the item n of the list, an object with one field that holds text.
func (l wireList) item(t *testing.T, n int) string {
	t.Helper()
	field := textField(t, reflect.TypeOf(l.all.WantResult).Elem())
	return `{"` + jsonName(field) + `":"item-` + strconv.Itoa(n) + `"}`
}

// texts returns the text of the field that item sets in each of items.
func (l wireList) texts(t *testing.T, items []reflect.Value) []string {
	t.Helper()
	var got []string
	for _, item := range items {
		got = append(got, item.FieldByIndex(textField(t, item.Type()).Index).String())
	}
	return got
}

// sentTargets returns the path and the query of each request that server got.
func sentTargets(server *mockpermit.Server) []string {
	var got []string
	for _, r := range server.Requests() {
		got = append(got, r.RawPath+"?"+r.RawQuery)
	}
	return got
}

// TestEveryListReadsItsPages checks that an All method yields each item of each page once, in
// order, in each form that the list accepts: JSON arrays up to the empty page, past a page with
// fewer items than it asked for, and paginated objects up to the one that reaches the total_count,
// without the empty page. A page that fails ends the iterator with its error, once, after the items
// of the pages before it. A route that ignores the page number, and so gives the same page three
// times, ends the loop after its items, yielded once. Calling the method sends nothing: the loop
// does.
func TestEveryListReadsItsPages(t *testing.T) {
	for l, mode := range wireListModes(t) {
		t.Run(l.all.Method+"/"+string(mode), func(t *testing.T) {
			first, last := []string{l.item(t, 1), l.item(t, 2)}, []string{l.item(t, 3)}
			failed := mockpermit.Reply{Status: http.StatusForbidden, Body: noBody}
			read := func(replies ...mockpermit.Reply) outcome {
				t.Helper()
				s := serveCase(t, l.all.wireCase, mode, replies...)
				fn, _ := l.all.bind(t, s.client(t, mode, inWireScope))
				args := l.all.args(t, fn)
				options, _ := optionsOf(args)
				options.FieldByName("PerPage").SetInt(2)
				seq := fn.Call(args)[0]
				if n := len(s.to.Requests()); n != 0 {
					t.Errorf("the method sent %d requests before a loop, want none", n)
				}
				o := drain(t, seq)
				var want []string
				for i := range replies {
					want = append(want, "page="+strconv.Itoa(i+1)+"&per_page=2")
				}
				var got []string
				for _, r := range s.to.Requests() {
					got = append(got, r.RawQuery)
				}
				if diff := cmp.Diff(want, got); diff != "" {
					t.Errorf("the queries differ (-want +got):\n%s", diff)
				}
				return o
			}
			for _, paged := range l.forms() {
				replies := []mockpermit.Reply{listReply(paged, first, 3), listReply(paged, last, 3)}
				if !paged {
					replies = append(replies, listReply(paged, nil, 3))
				}
				o := read(replies...)
				want := []string{"item-1", "item-2", "item-3"}
				if diff := cmp.Diff(want, l.texts(t, o.items)); diff != "" || o.errs != nil {
					t.Errorf("the loop over paged replies (%t) yielded the errors %v and items "+
						"that differ (-want +got):\n%s", paged, o.errs, diff)
				}
				o = read(replies[0], failed)
				if len(o.errs) != 1 || !errors.Is(o.errs[0], permit.ErrForbidden) {
					t.Errorf("the loop over a page that fails yielded the errors %v, want one "+
						"that matches ErrForbidden", o.errs)
				}
				if diff := cmp.Diff(want[:2], l.texts(t, o.items)); diff != "" {
					t.Errorf("the items before a page that fails differ (-want +got):\n%s", diff)
				}
				o = read(replies[0], replies[0], replies[0])
				if diff := cmp.Diff(want[:2], l.texts(t, o.items)); diff != "" || o.errs != nil {
					t.Errorf("the loop over a page that repeats yielded the errors %v and items "+
						"that differ (-want +got):\n%s", o.errs, diff)
				}
			}
		})
	}
}

// TestEveryListSendsItsOptions checks that an All method sends each option that its options hold,
// as the method that reads one page does, with the page and the number of items; that it reads
// them when it is called, so that a later change to them, or to what they point to, changes no
// request; and that a loop that breaks asks for no other page, and the next loop starts again at
// the page of the options. Each option changes the query of the method that reads one page.
func TestEveryListSendsItsOptions(t *testing.T) {
	for l, mode := range wireListModes(t) {
		t.Run(l.all.Method+"/"+string(mode), func(t *testing.T) {
			reply := listReply(l.form == pageForm, []string{l.item(t, 1), l.item(t, 2)}, 9)
			s := serveCase(t, l.all.wireCase, mode, reply, reply, reply)
			client := s.client(t, mode, inWireScope)
			fn, _ := l.page.bind(t, client)
			args := l.page.args(t, fn)
			options, ok := optionsOf(args)
			if !ok {
				t.Fatalf("%s takes no options", l.page.Method)
			}
			fields := fillOptions(t, options, "a")
			if o := invoke(t, fn, args); o.errs != nil {
				t.Fatalf("%s returned %v", l.page.Method, o.errs)
			}
			query, sent := s.to.Requests()[0].RawQuery, 0
			for _, value := range []string{"=a", "=2", "=3", "=true"} {
				sent += strings.Count(query, value)
			}
			if sent < fields {
				t.Errorf("%s sent the query %s, which holds %d of its %d options", l.page.Method,
					query, sent, fields)
			}

			fn, _ = l.all.bind(t, client)
			args = l.all.args(t, fn)
			options, _ = optionsOf(args)
			fillOptions(t, options, "a")
			seq := fn.Call(args)[0]
			changeOptions(t, options)
			for range 2 {
				for item, err := range seq.Seq2() {
					if !err.IsNil() || l.texts(t, []reflect.Value{item})[0] != "item-1" {
						t.Errorf("the loop yielded %v and %v first, want item-1", item, err)
					}
					break
				}
			}
			first := sentTargets(s.to)[0]
			if diff := cmp.Diff([]string{first, first, first}, sentTargets(s.to)); diff != "" {
				t.Errorf("the requests of the loops differ from that of %s (-want +got):\n%s",
					l.page.Method, diff)
			}
		})
	}
}

// fillOptions sets each field of options, the options of a list: Page to 3, PerPage to 2, a string
// to text, and so on. It returns the number of values that the query must hold, and fails the test
// for a field of a type that it does not know.
func fillOptions(t *testing.T, options reflect.Value, text string) int {
	t.Helper()
	n := 0
	for structField, field := range options.Fields() {
		n++
		switch value := field.Addr().Interface().(type) {
		case *permit.ListOptions:
			n++
			value.Page, value.PerPage = 3, 2
		case *int:
			*value = map[string]int{"Page": 3, "PerPage": 2}[structField.Name]
		case **bool:
			*value = new(true)
		case **int64:
			*value = new(int64(3))
		case *[]string:
			n++
			*value = []string{text + "1", text + "2"}
		case *[]permit.AttributeFilter:
			*value = []permit.AttributeFilter{permit.AttributeEquals("tier", text)}
		default:
			if field.Kind() != reflect.String {
				t.Fatalf("%v has the field %s of the type %v; add it to fillOptions and to "+
					"changeOptions", options.Type(), structField.Name, field.Type())
			}
			field.SetString(text)
		}
	}
	return n
}

// changeOptions changes each value of options that fillOptions set, in place: also what a pointer
// points to and the elements of a slice.
func changeOptions(t *testing.T, options reflect.Value) {
	t.Helper()
	for _, field := range options.Fields() {
		switch value := field.Addr().Interface().(type) {
		case *permit.ListOptions:
			value.Page, value.PerPage = 5, 50
		case *int:
			*value = 5
		case **bool:
			**value = false
		case **int64:
			**value = 5
		case *[]string:
			(*value)[0] = "b"
		case *[]permit.AttributeFilter:
			(*value)[0] = permit.AttributeEquals("tier", "b")
		default:
			field.SetString("b")
		}
	}
}

// TestEveryListReturnsAnEmptyPage checks the page that the method that reads one returns for nil
// and for zero options, in each form that the list accepts: it asks for no page and no number of
// items, but for the local role assignments, which ask for 100; the page is page 1, and its items
// are empty, not nil.
func TestEveryListReturnsAnEmptyPage(t *testing.T) {
	for l, mode := range wireListModes(t) {
		t.Run(l.all.Method+"/"+string(mode), func(t *testing.T) {
			query, perPage := "", 0
			if l.page.Method == "Client.LocalRoleAssignments" {
				query, perPage = "per_page=100", 100
			}
			for _, paged := range l.forms() {
				reply := listReply(paged, nil, 0)
				s := serveCase(t, l.page.wireCase, mode, reply, reply)
				fn, _ := l.page.bind(t, s.client(t, mode, inWireScope))
				for _, zero := range []bool{false, true} {
					args := l.page.args(t, fn)
					if zero {
						optionsOf(args)
					}
					o := invoke(t, fn, args)
					if o.errs != nil {
						t.Fatalf("%s returned %v", l.page.Method, o.errs)
					}
					page := reflect.ValueOf(o.result).Elem()
					data := page.FieldByName("Data")
					if data.IsNil() || data.Len() != 0 || page.FieldByName("Page").Int() != 1 ||
						page.FieldByName("PerPage").Int() != int64(perPage) ||
						page.FieldByName("TotalCount").IsNil() == paged {
						t.Errorf("%s returned %+v, want page 1 with an empty list, and the count "+
							"of a paginated reply", l.page.Method, o.result)
					}
				}
				want := s.rawPath + "?" + query
				if l.page.Op == l.all.Op && len(l.page.keySlots(t)) > 0 {
					want = strings.SplitN(sentTargets(s.to)[0], "?", 2)[0] + "?" + query
				}
				if diff := cmp.Diff([]string{want, want}, sentTargets(s.to)); diff != "" {
					t.Errorf("the requests of %s differ (-want +got):\n%s", l.page.Method, diff)
				}
			}
		})
	}
}

// invalidConfig returns the text of the error that rejects setting for rule.
func invalidConfig(setting string, rule validate.Rule) string {
	return permit.ErrInvalidConfig.Error() + ": " + setting + ": " + rule.Message
}

// TestEveryListRejectsANegativePage checks that a Page or a PerPage less than zero is an error that
// matches ErrInvalidConfig and names the operation and the rule, from the method that reads one
// page and once from the All method, and that neither sends a request.
func TestEveryListRejectsANegativePage(t *testing.T) {
	for l, mode := range wireListModes(t) {
		t.Run(l.all.Method+"/"+string(mode), func(t *testing.T) {
			s := serveCase(t, l.all.wireCase, mode)
			client := s.client(t, mode, inWireScope)
			for field, rule := range map[string]validate.Rule{
				"Page": validate.ListPageNegative, "PerPage": validate.ListPerPageNegative,
			} {
				want := invalidConfig(l.all.Op+": ListOptions", rule)
				for _, m := range []wireMethod{l.page, l.all} {
					fn, _ := m.bind(t, client)
					args := m.args(t, fn)
					options, _ := optionsOf(args)
					options.FieldByName(field).SetInt(-1)
					o := invoke(t, fn, args)
					if len(o.errs) != 1 || !errors.Is(o.errs[0], permit.ErrInvalidConfig) ||
						o.errs[0].Error() != want || !isNoResult(o.result) || o.items != nil {
						t.Errorf("%s with a %s of -1 returned %v, want only the error %s", m.Method,
							field, o, want)
					}
				}
			}
			s.api.AssertUntouched()
			s.pdp.AssertUntouched()
		})
	}
}

// scopeRouteOfTheAPI is the route of the lookup of the scope of the API key.
const scopeRouteOfTheAPI = "GET /v2/api-key/scope"

// TestEveryMethodUsesItsScope checks where a method gets the project and the environment of its
// route. Without WithScope, a call to the API whose arguments do not name them looks up the scope
// of the API key before its own request, and the calls after it send their own request only. A
// lookup that fails is the error of the call, and the next call looks the scope up again. A scope
// without an environment or a project is an error that matches ErrInvalidConfig and names the
// operation, and the call sends nothing but the lookup. Every other call, such as one to the PDP
// and one whose arguments name the project, sends its own request only, along the same path with
// the scope of another project.
func TestEveryMethodUsesItsScope(t *testing.T) {
	looksUp := make(map[string]bool)
	for _, m := range wireMethods(t) {
		looksUp[m.Method] = m.looksUpScope(t)
	}
	for c, mode := range wireCaseModes(t) {
		t.Run(c.Method+"/"+string(mode), func(t *testing.T) {
			if mode != apiMode || !looksUp[c.Method] {
				checkNoLookup(t, c, mode)
				return
			}
			checkLookup(t, c)
			for _, level := range []string{"project", "organization"} {
				checkMissingScope(t, c, level)
			}
		})
	}
}

// checkNoLookup checks that the call of c in mode sends its own request only, without a scope and,
// but for Client.Scope, which then sends none, with that of another project.
func checkNoLookup(t *testing.T, c wireCase, mode wireMode) {
	t.Helper()
	scopes := [][]permit.Option{nil}
	if c.Method != "Client.Scope" {
		scopes = append(scopes, []permit.Option{permit.WithScope("other-project", "other-env")})
	}
	for _, opts := range scopes {
		s := serveCase(t, c, mode, c.Reply)
		if _, err := c.Call(t.Context(), s.client(t, mode, opts...)); err != nil {
			t.Errorf("the call with the scope %v returned %v", opts, err)
		}
		want := []string{s.rawPath + "?" + c.Request.RawQuery}
		if diff := cmp.Diff(want, sentTargets(s.to)); diff != "" {
			t.Errorf("the requests with the scope %v differ (-want +got):\n%s", opts, diff)
		}
		s.other.AssertUntouched()
	}
}

// checkLookup checks that the call of c looks the scope up until it has it, and then no more.
func checkLookup(t *testing.T, c wireCase) {
	t.Helper()
	s := serveCase(t, c, apiMode, c.Reply, c.Reply)
	s.api.Handle(scopeRouteOfTheAPI,
		mockpermit.Reply{Status: http.StatusForbidden, Body: noBody},
		mockpermit.Reply{Body: replyFixture("get_api_key_scope.200.json")})
	client := s.client(t, apiMode)
	if got, err := c.Call(t.Context(), client); !errors.Is(err, permit.ErrForbidden) ||
		!isNoResult(got) {
		t.Errorf("a call whose lookup of the scope fails returned %+v and %v, want only the error "+
			"of the lookup", got, err)
	}
	for range 2 {
		got, err := c.Call(t.Context(), client)
		if diff := cmp.Diff(c.WantResult, got); err != nil || diff != "" {
			t.Errorf("the call returned %v and a result that differs (-want +got):\n%s", err, diff)
		}
	}
	lookup := "/v2/api-key/scope?"
	own := strings.Replace(s.rawPath, "/"+wireProject+"/"+wireEnvironment+"/",
		"/"+exampleProjectID+"/"+exampleEnvironmentID+"/", 1) + "?" + c.Request.RawQuery
	if diff := cmp.Diff([]string{lookup, lookup, own, own}, sentTargets(s.api)); diff != "" {
		t.Errorf("the requests differ (-want +got):\n%s", diff)
	}
	s.pdp.AssertUntouched()
}

// checkMissingScope checks the call of c with an API key of level, whose scope lacks what the route
// needs.
func checkMissingScope(t *testing.T, c wireCase, level string) {
	t.Helper()
	s := serveCase(t, c, apiMode)
	s.api.Handle(scopeRouteOfTheAPI,
		mockpermit.Reply{Body: replyFixture("get_api_key_scope.200." + level + ".json")})
	client := s.client(t, apiMode)
	rule := validate.ScopeEnvironmentMissing
	if level == "organization" {
		rule = validate.ScopeProjectMissing
	}
	want := invalidConfig(c.Op, rule)
	for range 2 {
		got, err := c.Call(t.Context(), client)
		if !errors.Is(err, permit.ErrInvalidConfig) || err.Error() != want || !isNoResult(got) {
			t.Errorf("the call with a key of the %s returned %+v and %v, want only the error %s",
				level, got, err, want)
		}
	}
	if n := len(s.api.Requests()); n != 1 {
		t.Errorf("the calls with a key of the %s sent %d requests, want only the one lookup",
			level, n)
	}
}

// TestEveryListLooksUpTheScopeInTheLoop checks that an All method of a client without a scope
// looks the scope up in the loop, not when it is called: a lookup that fails ends that loop with
// its error, once, and the next loop looks the scope up again and yields the items.
func TestEveryListLooksUpTheScopeInTheLoop(t *testing.T) {
	for l, mode := range wireListModes(t) {
		if mode != apiMode || !l.all.looksUpScope(t) {
			continue
		}
		t.Run(l.all.Method, func(t *testing.T) {
			paged := l.form == pageForm
			replies := []mockpermit.Reply{listReply(paged, []string{l.item(t, 1)}, 1)}
			if !paged {
				replies = append(replies, listReply(paged, nil, 1))
			}
			s := serveCase(t, l.all.wireCase, mode, replies...)
			s.api.Handle(scopeRouteOfTheAPI,
				mockpermit.Reply{Status: http.StatusForbidden, Body: noBody},
				mockpermit.Reply{Body: replyFixture("get_api_key_scope.200.json")})
			fn, _ := l.all.bind(t, s.client(t, mode))
			seq := fn.Call(l.all.args(t, fn))[0]
			if n := len(s.api.Requests()); n != 0 {
				t.Errorf("the method sent %d requests before a loop, want none", n)
			}
			o := drain(t, seq)
			if len(o.errs) != 1 || !errors.Is(o.errs[0], permit.ErrForbidden) || o.items != nil {
				t.Errorf("the loop whose lookup fails yielded %v, want only its error", o)
			}
			o = drain(t, seq)
			if got := l.texts(t, o.items); !slices.Equal(got, []string{"item-1"}) || o.errs != nil {
				t.Errorf("the next loop yielded %v and the errors %v, want item-1", got, o.errs)
			}
		})
	}
}

// waitingOps are the operations that the PDP container holds its answer to until the change
// reaches its policy data, and so those whose calls carry a wait for sync. tools/drift checks the
// registry of the operations against the routes of the container.
var waitingOps = []string{
	"assign_role", "assign_role_to_user", "create_relationship_tuple", "create_resource_instance",
	"create_tenant", "create_user", opReplaceUser, "unassign_role", "unassign_role_from_user",
	"update_resource_instance", "update_user",
}

// TestEveryFactWaitsForSync checks the wait for sync of each method of a service that has
// WaitForSync. Through a copy of WaitForSync, a call of one of waitingOps carries the timeout and
// the policy of the copy; any other, and every call of a client that sends facts to the API,
// returns an error that matches ErrInvalidConfig and names the operation and the rule, and sends
// nothing. With WithWaitForSync, the calls of waitingOps carry the wait of the client, and the
// others carry none and do not fail.
func TestEveryFactWaitsForSync(t *testing.T) {
	const timeout = 1500 * time.Millisecond
	fail := permit.WithSyncPolicy(permit.SyncPolicyFail)
	for c, mode := range wireCaseModes(t) {
		if !slices.Contains(c.Modes, factsViaPDPMode) {
			continue
		}
		t.Run(c.Method+"/"+string(mode), func(t *testing.T) {
			if mode == apiMode {
				client := serveCase(t, c, mode).client(t, mode)
				waitForSync(client, timeout, fail)
				checkRejectsWait(t, c, client, validate.WaitForSyncFactsViaAPI)
				return
			}
			want := []string{"", ""}
			if slices.Contains(waitingOps, c.Op) {
				want = []string{"1.5", "fail"}
				checkWait(t, c, want, func(client *permit.Client) {
					waitForSync(client, timeout, fail)
				})
			} else {
				client := serveCase(t, c, mode).client(t, mode)
				waitForSync(client, timeout, fail)
				checkRejectsWait(t, c, client, validate.WaitForSyncNotWaiting)
			}
			checkWait(t, c, want, func(*permit.Client) {}, permit.WithWaitForSync(timeout, fail))
		})
	}
}

// checkRejectsWait checks that the call of c through client returns the error of rule and no
// result. The servers of client fail the test when it sends a request.
func checkRejectsWait(t *testing.T, c wireCase, client *permit.Client, rule validate.Rule) {
	t.Helper()
	got, err := c.Call(t.Context(), client)
	want := invalidConfig(c.Op, rule)
	if !errors.Is(err, permit.ErrInvalidConfig) || err.Error() != want || !isNoResult(got) {
		t.Errorf("the call of a copy of WaitForSync returned %+v and %v, want the error %s",
			got, err, want)
	}
}

// checkWait checks that the call of c to the PDP container, through a client with opts that set
// changes first, returns the result of its reply and sends one request with the wait headers want.
func checkWait(t *testing.T, c wireCase, want []string, set func(*permit.Client),
	opts ...permit.Option,
) {
	t.Helper()
	s := serveCase(t, c, factsViaPDPMode, c.Reply)
	client := s.client(t, factsViaPDPMode, opts...)
	set(client)
	got, err := c.Call(t.Context(), client)
	if diff := cmp.Diff(c.WantResult, got); err != nil || diff != "" {
		t.Errorf("the call returned %v and a result that differs (-want +got):\n%s", err, diff)
	}
	for i, name := range wireWaitHeaderNames {
		if got := s.to.Requests()[0].Header.Get(name); got != want[i] {
			t.Errorf("the call sent %s: %q, want %q", name, got, want[i])
		}
	}
	s.other.AssertUntouched()
}

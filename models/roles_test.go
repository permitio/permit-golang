package models_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/models"
)

// TestRoleListDecodes checks that a RoleList reads the roles of a reply whose roles are a JSON
// array or the paginated object of the API, whose data array holds them, with or without its
// counts and other fields, in the order of the reply; and that an empty array, an empty page,
// null and roles left out each read as an empty slice, not nil, in place of the roles that the
// RoleList held.
func TestRoleListDecodes(t *testing.T) {
	roles := []models.RoleRead{
		{Key: "editor", Name: "Editor", Attributes: models.Attributes{"seats": json.Number("10")}},
		{Key: "viewer", Name: "Viewer"},
	}
	const array = `[{"key":"editor","name":"Editor","attributes":{"seats":10}},` +
		`{"key":"viewer","name":"Viewer"}]`
	for _, tc := range []struct {
		name string
		data string
		want []models.RoleRead
	}{
		{"an array", `{"roles":` + array + `}`, roles},
		{"a page", `{"roles":{"data":` + array + `,"total_count":2,"page_count":2}}`, roles},
		{"an empty page", `{"roles":{"data":[],"total_count":0}}`, []models.RoleRead{}},
		{"null", `{"roles":null}`, []models.RoleRead{}},
		{"no roles", `{}`, []models.RoleRead{}},
	} {
		list := models.RoleList{Roles: []models.RoleRead{{Key: "old"}}}
		if err := json.Unmarshal([]byte(tc.data), &list); err != nil {
			t.Fatalf("%s: %s does not decode: %v", tc.name, tc.data, err)
		}
		if diff := cmp.Diff(tc.want, list.Roles); diff != "" || list.Roles == nil {
			t.Errorf("%s: %s decodes to roles that differ (-want +got), or nil:\n%s", tc.name,
				tc.data, diff)
		}
	}
}

// TestRoleListKeepsItsRoles checks that a value that is not a JSON object, and roles that are
// neither a JSON array of roles nor an object whose data array holds them, are errors, those of
// the roles with their name, and that they and null leave the RoleList as it is.
func TestRoleListKeepsItsRoles(t *testing.T) {
	old := models.RoleList{Roles: []models.RoleRead{{Key: "old"}}}
	const ofTheRoles = "the roles of a RoleList"
	for data, want := range map[string]string{
		`null`:            "",
		`[]`:              "cannot unmarshal array",
		`{"roles":"a"}`:   ofTheRoles,
		`{"roles":{}}`:    ofTheRoles,
		`{"roles":["a"]}`: ofTheRoles,
	} {
		got := old
		err := got.UnmarshalJSON([]byte(data))
		if (err != nil) != (want != "") || err != nil && !strings.Contains(err.Error(), want) ||
			!cmp.Equal(old, got) {
			t.Errorf("%s decodes to %+v and %v, want the error %q and the RoleList as it was", data,
				got, err, want)
		}
	}
}

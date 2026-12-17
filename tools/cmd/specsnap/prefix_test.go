package main

import (
	"strings"
	"testing"
)

// TestPrefix checks the pre-fix of the control plane's spec: it leaves out the second declaration
// of the tag Bulk Operations, and fails, for the patch to be removed or updated, when the spec no
// longer has the defect or has it in more places.
func TestPrefix(t *testing.T) {
	const bulk, things = `{"name": "Bulk Operations"}`, `{"name": "Things"}`
	for name, tc := range map[string]struct {
		spec string
		// want is the spec after the pre-fix, or "" when the pre-fix leaves it as it is.
		want string
		// err is what the failure says, or "" when the pre-fix succeeds.
		err string
	}{
		"the defect": {
			spec: `{"tags": [` + bulk + `, ` + things + `, ` + bulk + `]}`,
			want: `{"tags": [` + bulk + `, ` + things + `]}`,
		},
		"the tag declared once, beside tags of other shapes": {
			spec: `{"tags": ["Bulk Operations", {"name": "Bulk"}, ` + bulk + `]}`,
			err: `pre-fix "repeated Bulk Operations tag": fix no longer needed: the spec no ` +
				"longer has a second declaration of the tag Bulk Operations; remove the patch",
		},
		"no tags": {spec: `{"paths": {}}`, err: "fix no longer needed"},
		"the tag declared three times": {
			spec: `{"tags": [` + bulk + `, ` + bulk + `, ` + bulk + `]}`,
			want: `{"tags": [` + bulk + `]}`,
			err: `pre-fix "repeated Bulk Operations tag": the defect changed: it is in 2 places, ` +
				"and the patch fixes 1 place; update the patch",
		},
	} {
		t.Run(name, func(t *testing.T) {
			doc := mustParse(t, []byte(tc.spec))
			_, err := prefix(doc, controlPlanePatches)
			switch {
			case tc.err == "" && err != nil:
				t.Errorf("prefix: %v", err)
			case tc.err != "" && (err == nil || exitCode(err) != exitFailed ||
				!strings.Contains(err.Error(), tc.err)):
				t.Errorf("prefix error = %v, want a failure that contains %q", err, tc.err)
			}
			want := tc.want
			if want == "" {
				want = tc.spec
			}
			got := string(mustCanonical(t, doc))
			if want = string(mustCanonical(t, mustParse(t, []byte(want)))); got != want {
				t.Errorf("the pre-fixed spec is\n%s\nwant\n%s", got, want)
			}
		})
	}
}

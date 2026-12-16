package main

import (
	"go/types"
	"strings"
	"testing"
)

// v1Packages builds the packages of the v1 API that the scanner embeds.
func v1Packages(t *testing.T) map[string]*types.Package {
	t.Helper()
	pkgs, err := v1Model()
	if err != nil {
		t.Fatalf("v1Model: %v", err)
	}
	return pkgs
}

// TestParseRejects gives the parsers of the two embedded files a line that each must not take.
func TestParseRejects(t *testing.T) {
	t.Parallel()
	for name, parser := range map[string]struct {
		parse func(string) ([]v1Item, error)
		lines []string
	}{
		"v1-api.txt": {parseV1API, []string{
			"b openapi.UsersApiService.ListUsers GET /v2/users in-spec",
			"a permit.Client",
			"a permit.Client struct",
			"a permit.Check method",
			"a permit.Client.Check type",
			"a permit..Check method",
			"c models.PtrString func",
			"c permit.Client type",
			"c models.UserRead.GetKey type",
		}},
		"v1-models-consts.txt": {parseV1Consts, []string{
			"models.POST",
			"models.POST models.Methods extra",
			"errors.NotFound models.Methods",
			"models.POST errors.ErrorCode",
			"models. models.Methods",
		}},
	} {
		for _, line := range parser.lines {
			_, err := parser.parse("\n" + line + "\n")
			if err == nil || !strings.Contains(err.Error(), "line 2: ") {
				t.Errorf("%s: the line %q gives the error %v, want one that names line 2", name,
					line, err)
			}
		}
	}
}

func TestNewV1PackagesRejects(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		items []v1Item
		want  string
	}{
		"a method of an unknown type": {
			items: []v1Item{{id: "permit.Client.Check", kind: "method"}},
			want:  "permit.Client.Check is a method of permit.Client, which is not a type",
		},
		"a field of a type that is missing": {
			items: []v1Item{{id: "permit.Client", kind: "type"}},
			want: "the field Api of permit.Client has the type api.PermitApiClient, which is " +
				"not a type",
		},
		"a result that is missing": {
			items: []v1Item{{id: "config.NewConfigBuilder", kind: "func"}},
			want: "the result of config.NewConfigBuilder is config.PermitBuilder, which is " +
				"not a type",
		},
		"a constant of a type that is missing": {
			items: []v1Item{{id: "models.GET", kind: "const", typ: "models.Methods"}},
			want:  "the constant models.GET has the type models.Methods, which is not a type",
		},
		"a constructor that a name has already": {
			items: []v1Item{
				{id: "models.UserRead", kind: "type"},
				{id: "models.NewUserRead", kind: "const", typ: "models.UserRead"},
			},
			want: "models.NewUserRead is declared twice",
		},
		"a type listed twice": {
			items: []v1Item{
				{id: "models.UserRead", kind: "type"}, {id: "models.UserRead", kind: "type"},
			},
			want: "models.UserRead is declared twice",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := newV1Packages(test.items)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("newV1Packages = %v, want an error with %q", err, test.want)
			}
		})
	}
}

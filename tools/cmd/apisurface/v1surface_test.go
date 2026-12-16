package main

import (
	"strings"
	"testing"
)

func TestReadSurfaceErrors(t *testing.T) {
	const valid = "a api.Users type\nb openapi.S.Op GET /x in-spec\nc models.User type\n"
	for name, tc := range map[string]struct {
		content, want string
	}{
		"an unknown block": {
			valid + "d models.Other type\n",
			`line 4 is not <block> <id> <details>: "d models.Other type"`,
		},
		"no details":              {"a api.Users\n" + valid, "line 1 is not <block> <id>"},
		"an id without a package": {"a Users type\n" + valid, "line 1 is not <block> <id>"},
		"a leading space":         {" a api.A type\n" + valid, "line 1 is not <block> <id>"},
		"ids out of order":        {"a api.Z type\n" + valid, "line 2, api.Users, is not after"},
		"blocks out of order": {
			"a api.Users type\nc models.User type\nb openapi.S.Op GET /x in-spec\n",
			"line 3, openapi.S.Op, is not after models.User",
		},
		"a repeated id": {
			"a api.Users type\na api.Users method\n", "line 2, api.Users, is not after api.Users",
		},
		"an id in two blocks": {
			"a api.Users type\nb api.Users GET /x in-spec\nc models.User type\n",
			"the v1 surface lists api.Users twice",
		},
		"an empty block": {
			"a api.Users type\nc models.User type\n", "block b of the v1 surface is empty",
		},
	} {
		_, err := readSurface(strings.NewReader(tc.content))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: readSurface error = %v, want one that contains %q", name, err, tc.want)
		}
	}
}

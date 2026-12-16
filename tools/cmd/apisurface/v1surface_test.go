package main

import (
	"slices"
	"strings"
	"testing"
)

func TestReadSurface(t *testing.T) {
	const content = "# comment\n\na api.Users type\na api.Users.Create method\n" +
		"b openapi.S.Op GET /v2/x in-spec\nc models.User type\n"
	want := []item{
		{block: "a", id: "api.Users", details: "type"},
		{block: "a", id: "api.Users.Create", details: "method"},
		{block: "b", id: "openapi.S.Op", details: "GET /v2/x in-spec"},
		{block: "c", id: "models.User", details: "type"},
	}
	got, err := readSurface(strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("readSurface = %v, want %v", got, want)
	}
}

func TestReadSurfaceErrors(t *testing.T) {
	const valid = "a api.Users type\nb openapi.S.Op GET /x in-spec\nc models.User type\n"
	for name, tc := range map[string]struct {
		content, want string
	}{
		"an unknown block": {
			content: valid + "d models.Other type\n",
			want:    `line 4 is not <block> <id> <details>: "d models.Other type"`,
		},
		"no details": {
			content: "a api.Users\n" + valid,
			want:    "line 1 is not <block> <id> <details>",
		},
		"an id without a package": {
			content: "a Users type\n" + valid,
			want:    "line 1 is not <block> <id> <details>",
		},
		"an id with an empty name": {
			content: "a api..Users type\n" + valid,
			want:    "line 1 is not <block> <id> <details>",
		},
		"a leading space": {
			content: " a api.A type\n" + valid,
			want:    "line 1 is not <block> <id> <details>",
		},
		"ids out of order": {
			content: "a api.Z type\n" + valid,
			want:    "line 2, api.Users, is not after api.Z",
		},
		"blocks out of order": {
			content: "a api.Users type\nc models.User type\nb openapi.S.Op GET /x in-spec\n",
			want:    "line 3, openapi.S.Op, is not after models.User",
		},
		"a repeated id": {
			content: "a api.Users type\na api.Users method\nb openapi.S.Op GET /x in-spec\n" +
				"c models.User type\n",
			want: "line 2, api.Users, is not after api.Users",
		},
		"an id in two blocks": {
			content: "a api.Users type\nb api.Users GET /x in-spec\nc models.User type\n",
			want:    "the v1 surface lists api.Users twice",
		},
		"an empty block": {
			content: "a api.Users type\nc models.User type\n",
			want:    "block b of the v1 surface is empty",
		},
		"no item": {
			content: "# only a comment\n",
			want:    "block a of the v1 surface is empty",
		},
	} {
		_, err := readSurface(strings.NewReader(tc.content))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: readSurface error = %v, want one that contains %q", name, err, tc.want)
		}
	}
}

package fake

import (
	"testing"
)

// TestUserInvites checks the user invites of an environment, which a path names by their ID alone:
// the approval of a pending one with its email address, which creates the user; and the key, which
// may be null and not empty. The approval of an invite whose key a user has is a request that the
// fake does not implement.
func TestUserInvites(t *testing.T) {
	h := newEnvironment(t)
	h.names["invites"] = "/v2/facts/proj/dev/user_invites"
	const (
		pending  = `"status": "pending", "email": "alice@example.com"`
		approval = `{"email": "alice@example.com", "key": "alice", "attributes": {"a": "b"}}`
	)
	h.run(steps{
		{
			"POST $invites as alice", `{"key": "alice", ` + pending + `}`,
			`200 {"key": "alice", "environment_id": "$dev"}`,
		},
		{
			"POST $invites as bob", `{"key": null, "first_name": null, "status": "pending", ` +
				`"email": "bob@example.com"}`, `200 {"key": null, "first_name": null}`,
		},
		{"GET $invites?per_page=1&page=2", "", `200 {"data": [{"id": "$bob"}], "total_count": 2}`},
		{"GET $invites/$alice", "", `200 {"id": "$alice", "key": "alice"}`},
		{"GET $invites/alice", "", "404"},
		{"POST $invites", `{"key": "", ` + pending + `}`, `422 {"error_code": "VALIDATION_ERROR"}`},
		{
			"PATCH $invites/$bob", `{"key": "", "email": "x@example.com"}`,
			`422 {"error_code": "VALIDATION_ERROR"}`,
		},
		{"GET $invites/$bob", "", `200 {"key": null, "email": "bob@example.com"}`},
		{
			"PATCH $invites/$alice", `{"key": "alice", "last_name": "C", ` + pending + `}`,
			`200 {"id": "$alice", "last_name": "C"}`,
		},

		{
			"POST $invites/$alice/approve", `{"email": "bob@example.com", "key": "alice"}`,
			"400 the email requested does not match the email of the invite",
		},
		{
			"POST $invites/$alice/approve as user", approval,
			`200 {"key": "alice", "email": "alice@example.com", "attributes": {"a": "b"}}`,
		},
		{"GET $facts/users/alice", "", `200 {"id": "$user"}`},
		{"GET $invites/$alice", "", `200 {"status": "approved"}`},
		{"POST $invites/$alice/approve", approval, "400 the user is approved already"},
		{"POST $invites/gone/approve", approval, "404"},
		{"POST $invites/$bob/approve", `{"email": "bob@example.com", "key": "alice"}`, "501"},

		{"DELETE $invites/$alice", "", "204"},
		{"GET $invites/$alice", "", "404"},
		{"DELETE $invites/$alice", "", "404"},
		{"GET $invites", "", `200 {"data": [{"id": "$bob"}], "total_count": 1}`},
	})
}

package framework

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/permitio/permit-golang/v2/tools/e2e/fake"
)

// fakeKey is the project's API key of the fakes of these tests.
const fakeKey = "permit_key_FAKEframework"

// startFake starts a fake of the routes of environments, whose check accepts every body.
func startFake(t *testing.T) *fake.Fake {
	t.Helper()
	return fake.New(t, fake.Config{
		Routes: []fake.Route{
			{Method: "POST", Template: "/v2/projects/{proj_id}/envs", Op: "create_environment"},
			{
				Method:   "GET",
				Template: "/v2/projects/{proj_id}/envs/{env_id}",
				Op:       "get_environment",
			},
			{
				Method: "DELETE", Template: "/v2/projects/{proj_id}/envs/{env_id}",
				Op: "delete_environment",
			},
			{
				Method: "GET", Template: "/v2/api-key/{proj_id}/{env_id}",
				Op: "get_environment_api_key",
			},
		},
		Check:         func(string, []byte) ([]string, error) { return nil, nil },
		Project:       "project",
		ProjectAPIKey: fakeKey,
	})
}

func TestCreateEnvironment(t *testing.T) {
	f := startFake(t)
	api, apiErr := NewAPI(f.URL(), fakeKey, &http.Client{})
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	var l Ledger
	env, createErr := CreateEnvironment(t.Context(), api, &l, "project", "gosdk-ci-1-1-cloud")
	if createErr != nil {
		t.Fatal(createErr)
	}
	if env.ProjectID != f.ProjectID() || env.ID == "" || env.Key != "gosdk-ci-1-1-cloud" ||
		!strings.HasPrefix(env.APIKey(), "permit_key_FAKE") {
		t.Errorf("CreateEnvironment = %s, API key %q", env, env.APIKey())
	}
	for _, printed := range []string{fmt.Sprint(env), fmt.Sprintf("%+v %#v", env, env)} {
		if strings.Contains(printed, env.APIKey()) || !strings.Contains(printed, env.ID) {
			t.Errorf("the environment prints as %q, with its API key or without its ID", printed)
		}
	}
	if got := l.Counts(); got != (Counts{Registered: 1}) {
		t.Errorf("the ledger has %v after the create", got)
	}
	if _, err := CreateEnvironment(t.Context(), api, &l, "project", "gosdk-ci-1-1-cloud"); err ==
		nil || !strings.Contains(err.Error(), "answered 409") {
		t.Errorf("a second create of the key returned %v, want the conflict", err)
	}
	if err := l.Teardown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := l.Reconcile(); err != nil {
		t.Error(err)
	}
	reply, getErr := api.Do(t.Context(), Request{
		Method: "GET",
		Path:   "/v2/projects/project/envs/gosdk-ci-1-1-cloud",
	})
	if getErr != nil || reply.Status != http.StatusNotFound {
		t.Errorf("the environment after the teardown: %+v, %v; want 404", reply, getErr)
	}
}

func TestCreateEnvironmentRegistersFirst(t *testing.T) {
	f := startFake(t)
	api, apiErr := NewAPI(f.URL(), fakeKey, &http.Client{})
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	var l Ledger
	if _, err := CreateEnvironment(t.Context(), api, &l, "other", "gosdk-ci-1-1-cloud"); err ==
		nil || !strings.Contains(err.Error(), "answered 404") {
		t.Errorf("a create in a project that does not exist returned %v", err)
	}
	if got := l.Counts(); got.Registered != 1 {
		t.Errorf("the ledger has %v after a failed create, want it registered", got)
	}
}

func TestCreateEnvironmentChecksReplies(t *testing.T) {
	for _, tc := range []struct {
		name    string
		replies []func(http.ResponseWriter)
		want    string
	}{
		{"no id", []func(http.ResponseWriter){
			answer(200, `{"key": "k", "project_id": "p"}`),
		}, `was created as key "k", ID "" in the project "p"`},
		{"another key", []func(http.ResponseWriter){
			answer(200, `{"id": "e", "key": "x", "project_id": "p"}`),
		}, `was created as key "x"`},
		{"no project", []func(http.ResponseWriter){
			answer(200, `{"id": "e", "key": "k"}`),
		}, `in the project ""`},
		{"no secret", []func(http.ResponseWriter){
			answer(200, `{"id": "e", "key": "k", "project_id": "p"}`), answer(200, `{}`),
		}, "the API key of the environment k has no secret"},
		{"no API key", []func(http.ResponseWriter){
			answer(200, `{"id": "e", "key": "k", "project_id": "p"}`), answer(403, `no`),
		}, "GET /v2/api-key/p/e answered 403"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, s, _ := newScripted(t, tc.replies...)
			var l Ledger
			_, err := CreateEnvironment(t.Context(), api, &l, "p", "k")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("CreateEnvironment returned %v, want an error with %q", err, tc.want)
			}
			want := exchange{
				"POST", "/v2/projects/p/envs", "Bearer permit_key_FAKEapi",
				"application/json", "application/json", `{"description":"A scratch ` +
					`environment of the Go SDK's tests","key":"k","name":"k"}`,
			}
			if s.received[0] != want {
				t.Errorf("the create sent %+v, want %+v", s.received[0], want)
			}
		})
	}
}

// The routes of the environment k of the project p of TestRegisterEnvironment, by its ID e1 and
// by its key.
const (
	envByID  = "/v2/projects/p/envs/e1"
	envByKey = "/v2/projects/p/envs/k"
)

// TestRegisterEnvironment checks the teardown that RegisterEnvironment registers: it removes the
// environment by its ID, and by its key when it has no ID or its ID answers 404, and checks that
// it is gone only once a get by its ID and a get by its key both answer 404.
func TestRegisterEnvironment(t *testing.T) {
	type sent struct{ method, path string }
	for _, tc := range []struct {
		name    string
		id      string
		replies []func(http.ResponseWriter)
		want    []sent
		err     string
	}{
		{
			name: "found by its key for a while", id: "e1",
			replies: []func(http.ResponseWriter){
				answer(204, ""), answer(404, ""), answer(200, "{}"), answer(404, ""),
				answer(404, ""),
			},
			want: []sent{
				{"DELETE", envByID},
				{"GET", envByID},
				{"GET", envByKey},
				{"GET", envByID},
				{"GET", envByKey},
			},
		},
		{
			name: "an ID that answers 404", id: "e1",
			replies: []func(http.ResponseWriter){
				answer(404, ""), answer(204, ""), answer(404, ""), answer(404, ""),
			},
			want: []sent{
				{"DELETE", envByID}, {"DELETE", envByKey}, {"GET", envByID}, {"GET", envByKey},
			},
		},
		{
			name:    "no ID",
			replies: []func(http.ResponseWriter){answer(404, ""), answer(404, "")},
			want:    []sent{{"DELETE", envByKey}, {"GET", envByKey}},
		},
		{
			name: "a removal by ID that fails", id: "e1",
			replies: []func(http.ResponseWriter){answer(409, "in use")},
			want:    []sent{{"DELETE", envByID}},
			err: "removing environment k: framework: DELETE " + envByID +
				" answered 409: in use",
		},
		{
			name: "a removal by key that fails", id: "e1",
			replies: []func(http.ResponseWriter){answer(404, ""), answer(403, "no")},
			want:    []sent{{"DELETE", envByID}, {"DELETE", envByKey}},
			err:     "removing environment k: framework: DELETE " + envByKey + " answered 403: no",
		},
		{
			name: "a check that fails", id: "e1",
			replies: []func(http.ResponseWriter){
				answer(200, ""), answer(404, ""), answer(403, "no"),
			},
			want: []sent{{"DELETE", envByID}, {"GET", envByID}, {"GET", envByKey}},
			err: "checking that environment k is gone: framework: GET " + envByKey +
				" answered 403: no",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, s, _ := newScripted(t, tc.replies...)
			var l Ledger
			RegisterEnvironment(&l, api, "p", "k", func() string { return tc.id })
			err := l.Teardown(t.Context())
			if tc.err == "" && err != nil || tc.err != "" && (err == nil ||
				!strings.Contains(err.Error(), tc.err)) {
				t.Errorf("Teardown = %v, want an error with %q", err, tc.err)
			}
			var got []sent
			for _, r := range s.received {
				got = append(got, sent{r.method, r.path})
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("the teardown sent %v, want %v", got, tc.want)
			}
		})
	}
}

// TestRegisterEnvironmentGivesUp checks that the check of an environment that a get by its key
// keeps finding fails once EnvironmentTimeout has passed, and names that get.
func TestRegisterEnvironmentGivesUp(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == envByKey {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	api, err := NewAPI(server.URL, "permit_key_FAKEapi", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if api.environmentTimeout != EnvironmentTimeout || EnvironmentTimeout != 3*time.Minute {
		t.Errorf("the check of an environment lasts %s, want %s, which is 3 minutes",
			api.environmentTimeout, EnvironmentTimeout)
	}
	api.interval, api.environmentTimeout = time.Millisecond, 20*time.Millisecond
	var l Ledger
	RegisterEnvironment(&l, api, "p", "k", func() string { return "e1" })
	err = l.Teardown(t.Context())
	if err == nil || !strings.Contains(err.Error(), "checking that environment k is gone: "+
		"framework: not done after 20ms") || !strings.Contains(err.Error(),
		"the last check that found the environment: GET "+envByKey) {
		t.Errorf("Teardown = %v, want the timeout and the get by key that found it", err)
	}
}

// TestCreateEnvironmentRecordsTheID checks that the teardown of CreateEnvironment removes the
// environment by the ID of a reply to its create that names its key, and by its key when no such
// reply came: an error, or a reply for another key, gives no ID.
func TestCreateEnvironmentRecordsTheID(t *testing.T) {
	const created = `{"id": "e1", "key": "k", "project_id": "p"}`
	gone := []func(http.ResponseWriter){answer(404, ""), answer(404, "")}
	for _, tc := range []struct {
		name    string
		replies []func(http.ResponseWriter)
		remove  string
	}{
		{
			"a create that succeeded",
			append([]func(http.ResponseWriter){
				answer(201, created), answer(403, "no"),
				answer(204, ""),
			}, gone...),
			envByID,
		},
		{
			"an error that names the key and an ID",
			append([]func(http.ResponseWriter){answer(409, created), answer(404, "")}, gone...),
			envByKey,
		},
		{
			"a reply for another key",
			append([]func(http.ResponseWriter){
				answer(201, `{"id": "e1", "key": "x", "project_id": "p"}`), answer(404, ""),
			}, gone...),
			envByKey,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, s, _ := newScripted(t, tc.replies...)
			var l Ledger
			if _, err := CreateEnvironment(t.Context(), api, &l, "p", "k"); err == nil {
				t.Fatal("CreateEnvironment returned no error")
			}
			if err := l.Teardown(t.Context()); err != nil {
				t.Fatal(err)
			}
			var removed []string
			for _, r := range s.received {
				if r.method == "DELETE" {
					removed = append(removed, r.path)
				}
			}
			if len(removed) == 0 || removed[0] != tc.remove {
				t.Errorf("the teardown removed %q first, want %s", removed, tc.remove)
			}
		})
	}
}

func TestExistingEnvironment(t *testing.T) {
	env := ExistingEnvironment("p", "e", "gosdk-ci-1-1-pinned", "permit_key_FAKEexisting")
	want := Environment{
		ProjectID: "p", ID: "e", Key: "gosdk-ci-1-1-pinned", apiKey: "permit_key_FAKEexisting",
	}
	if env != want || env.APIKey() != "permit_key_FAKEexisting" {
		t.Errorf("ExistingEnvironment = %s, API key %q; want %s and its API key", env,
			env.APIKey(), want)
	}
	for _, printed := range []string{fmt.Sprint(env), fmt.Sprintf("%+v %#v", env, env)} {
		if strings.Contains(printed, env.APIKey()) {
			t.Errorf("the environment prints as %q, with its API key", printed)
		}
	}
}

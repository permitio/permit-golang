package framework

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// AbsenceTimeout bounds the check that a deleted object is gone.
const AbsenceTimeout = time.Minute

// EnvironmentTimeout bounds the check that a deleted environment is gone by its ID and by its
// key. The API may find a deleted environment by its key for a while after a get of its ID
// answers 404, so it is longer than AbsenceTimeout.
const EnvironmentTimeout = 3 * time.Minute

// Environment is a scratch environment: one that a run creates for itself in the project of the
// end-to-end tests, and deletes at its end. It prints without its API key.
type Environment struct {
	// ProjectID is the ID of its project.
	ProjectID string

	// ID is its ID.
	ID string

	// Key is its key, the run's prefix.
	Key string

	// apiKey is its API key.
	apiKey string
}

// APIKey returns the environment's API key.
func (e Environment) APIKey() string {
	return e.apiKey
}

// String returns the environment's key and IDs, without its API key.
func (e Environment) String() string {
	return fmt.Sprintf("environment %s (ID %s, project %s)", e.Key, e.ID, e.ProjectID)
}

// GoString returns what String returns, so that %#v leaves the API key out too.
func (e Environment) GoString() string {
	return e.String()
}

// ExistingEnvironment returns the scratch environment key, with the ID id in the project whose ID
// is projectID, and the API key apiKey, that a run did not create itself: in a live run,
// .github/scripts/e2e-env.sh creates it before the run, so that the leg's container PDP can start
// with its API key, and deletes it after the run.
func ExistingEnvironment(projectID, id, key, apiKey string) Environment {
	return Environment{ProjectID: projectID, ID: id, Key: key, apiKey: apiKey}
}

// RegisterEnvironment registers in l the environment key of project, the key or the ID of a
// project, with api, whose API key may delete it; id returns the environment's ID once a reply
// to its create gave one, and "" before. The removal deletes the environment by its ID, and by
// its key when it has no ID yet or its ID answers 404; it succeeds on 200, 204 or 404. The check
// sends GET by the ID, when there is one, and by the key until both answer 404, for at most
// EnvironmentTimeout, and fails on a status other than 200 and 404: an environment is gone only
// when neither finds it. Call it before the request that creates the environment.
func RegisterEnvironment(l *Ledger, api *API, project, key string, id func() string) {
	envs := "/v2/projects/" + url.PathEscape(project) + "/envs/"
	byKey := envs + url.PathEscape(key)
	remove := func(ctx context.Context) error {
		if envID := id(); envID != "" {
			r := Request{Method: http.MethodDelete, Path: envs + url.PathEscape(envID)}
			reply, err := api.Do(ctx, r)
			switch {
			case err != nil:
				return err
			case reply.Status == http.StatusOK || reply.Status == http.StatusNoContent:
				return nil
			case reply.Status != http.StatusNotFound:
				return api.statusError(r, reply)
			}
		}
		return api.Remover(byKey)(ctx)
	}
	check := func(ctx context.Context) error {
		paths := []string{byKey}
		if envID := id(); envID != "" {
			paths = []string{envs + url.PathEscape(envID), byKey}
		}
		var found string
		err := Poll(ctx, api.environmentTimeout, api.interval,
			func(ctx context.Context) (bool, error) {
				for _, path := range paths {
					r := Request{Method: http.MethodGet, Path: path}
					reply, err := api.Do(ctx, r)
					switch {
					case err != nil:
						return false, err
					case reply.Status == http.StatusOK:
						found = r.String()
						return false, nil
					case reply.Status != http.StatusNotFound:
						return false, api.statusError(r, reply)
					}
				}
				return true, nil
			})
		if err != nil && found != "" {
			return fmt.Errorf("%w; the last check that found the environment: %s", err, found)
		}
		return err
	}
	l.Register("environment "+key, remove, check)
}

// CreateEnvironment creates the environment key in project, the key or the ID of a project, with
// api, whose API key may create environments in it, and returns it with its API key. It registers
// the environment with RegisterEnvironment in l before it sends the create, with the ID of a
// reply that names the key.
func CreateEnvironment(ctx context.Context, api *API, l *Ledger, project, key string) (
	Environment, error,
) {
	envs := "/v2/projects/" + url.PathEscape(project) + "/envs"
	var id string
	RegisterEnvironment(l, api, project, key, func() string { return id })
	var created struct {
		ID        string `json:"id"`
		Key       string `json:"key"`
		ProjectID string `json:"project_id"`
	}
	body := map[string]string{
		"key": key, "name": key, "description": "A scratch environment of the Go SDK's tests",
	}
	err := api.Call(ctx, Request{Method: http.MethodPost, Path: envs, Body: body}, &created)
	if err != nil {
		return Environment{}, err
	}
	if created.Key == key {
		id = created.ID
	}
	if created.ID == "" || created.Key != key || created.ProjectID == "" {
		return Environment{}, fmt.Errorf("framework: the environment %s was created as key %q, "+
			"ID %q in the project %q", key, created.Key, created.ID, created.ProjectID)
	}
	var secret struct {
		Secret string `json:"secret"`
	}
	path := "/v2/api-key/" + url.PathEscape(created.ProjectID) + "/" + url.PathEscape(created.ID)
	if err := api.Call(ctx, Request{Method: http.MethodGet, Path: path}, &secret); err != nil {
		return Environment{}, err
	}
	if secret.Secret == "" {
		return Environment{}, errors.New("framework: the API key of the environment " + key +
			" has no secret")
	}
	return Environment{
		ProjectID: created.ProjectID, ID: created.ID, Key: key, apiKey: secret.Secret,
	}, nil
}

//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/models"
)

// pdpDataRefresh checks the refreshes of the data of the PDPs of the scratch environment, with
// its environment-level API key, whose scope the client looks up. The refresh of every PDP gets
// 2xx, and the reply names the update and at least one PDP, as an environment has a PDP of its
// own. Then the scenario reads the ID of that PDP from the statistics of the environment, with
// the project-level API key of the run, and the refresh of that PDP by its ID gets 2xx and a
// reply that names the update and at least one PDP. A refresh asks the PDPs to read the data
// that they hold already, so it changes nothing that another scenario reads.
func pdpDataRefresh(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		c := s.client(t, s.env.APIKey())
		ctx := s.ctx(t)
		refresh := models.PDPDataRefreshRequest{Reason: "an end-to-end run of the Go SDK"}
		all, err := c.PDPs.Refresh(ctx, refresh)
		if err != nil {
			t.Fatalf("Refresh of the PDPs of %s: %v", s.env, err)
		}
		if all.UpdateID == "" || len(all.PDPIDs) == 0 {
			t.Errorf("Refresh returned the update %q of the PDPs %q, want an update of at least "+
				"one PDP", all.UpdateID, all.PDPIDs)
		}

		stats, err := s.client(t, s.cfg.projectKey).Environments.Stats(ctx, s.cfg.project,
			s.env.ID)
		if err != nil {
			t.Fatalf("Stats of %s: %v", s.env, err)
		}
		if len(stats.PDPConfigs) == 0 {
			t.Fatalf("Stats of %s lists no PDP configuration, want the PDP that Refresh asked to "+
				"read its data again", s.env)
		}
		pdpID := stats.PDPConfigs[0].ID
		one, err := c.PDPs.RefreshPDP(ctx, pdpID, refresh)
		if err != nil {
			t.Fatalf("RefreshPDP of the PDP %s of %s: %v", pdpID, s.env, err)
		}
		if one.UpdateID == "" || len(one.PDPIDs) == 0 {
			t.Errorf("RefreshPDP of the PDP %s returned the update %q of the PDPs %q, want an "+
				"update of at least one PDP", pdpID, one.UpdateID, one.PDPIDs)
		}
	}
}

// pdpConfigList checks the list of the configurations of the PDPs of the scratch environment,
// with its environment-level API key, whose scope the client looks up. It reads the statistics
// of the environment first, with the project-level API key of the run, which return the
// credentials of each PDP, and adds them to the secrets that the scan of the logs looks for: a
// credential shorter than the scan needs fails it, and so do statistics without a credential, as
// an environment has a PDP of its own. List and All each return every configuration of the
// statistics, by its ID, and All the same configurations as List; each configuration that they
// return has the IDs of the scratch environment and of its project; and no configuration that
// they return holds a credential of a PDP, at any depth, nor prints one with fmt, nor encodes one
// with encoding/json. Reading the list changes nothing that another scenario reads.
func pdpConfigList(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		ctx := s.ctx(t)
		stats, err := s.client(t, s.cfg.projectKey).Environments.Stats(ctx, s.cfg.project,
			s.env.ID)
		if err != nil {
			t.Fatalf("Stats of %s: %v", s.env, err)
		}
		var credentials []string
		for _, config := range stats.PDPConfigs {
			for _, credential := range []string{
				config.ClientSecret.Value(), config.OPALServerAccessToken.Value(),
			} {
				switch {
				case credential == "":
				case len(credential) < minScannedKey:
					t.Errorf("a credential of the PDP %s has %d characters; the scan of the "+
						"logs needs %d or more", config.ID, len(credential), minScannedKey)
				default:
					credentials = append(credentials, credential)
					if !slices.Contains(s.secrets, credential) {
						s.secrets = append(s.secrets, credential)
					}
				}
			}
		}
		if len(credentials) == 0 {
			t.Fatalf("Stats of %s lists no PDP with a credential, want the PDP of the "+
				"environment, whose credentials the list must not hold", s.env)
		}

		c := s.client(t, s.env.APIKey())
		page, err := c.PDPs.List(ctx, nil)
		if err != nil {
			t.Fatalf("List of the PDP configurations of %s: %v", s.env, err)
		}
		var all []models.PDPConfig
		for config, err := range c.PDPs.All(ctx, nil) {
			if err != nil {
				t.Fatalf("All of the PDP configurations of %s: %v", s.env, err)
			}
			all = append(all, config)
		}
		listed := pdpConfigIDs(page.Data)
		if got := pdpConfigIDs(all); !slices.Equal(got, listed) {
			t.Errorf("All returned the PDP configurations %q, want those of List, %q", got,
				listed)
		}
		for _, config := range stats.PDPConfigs {
			if !slices.Contains(listed, config.ID) {
				t.Errorf("List returned the PDP configurations %q, without %s of the statistics",
					listed, config.ID)
			}
		}
		for name, configs := range map[string][]models.PDPConfig{"List": page.Data, "All": all} {
			for _, config := range configs {
				if config.EnvironmentID != s.env.ID || config.ProjectID != s.env.ProjectID {
					t.Errorf("%s returned the PDP configuration %s of the environment %s of the "+
						"project %s, want those of %s only", name, config.ID, config.EnvironmentID,
						config.ProjectID, s.env)
				}
			}
			encoded, err := json.Marshal(configs)
			if err != nil {
				t.Fatalf("json.Marshal of the configurations of %s: %v", name, err)
			}
			printed := fmt.Sprintf("%v %+v %#v %s", configs, configs, configs, encoded)
			for _, credential := range credentials {
				if canary.Holds(configs, credential) || strings.Contains(printed, credential) {
					t.Errorf("the configurations that %s returned hold a credential of a PDP",
						name)
				}
			}
		}
	}
}

// pdpConfigIDs returns the IDs of configs, sorted.
func pdpConfigIDs(configs []models.PDPConfig) []string {
	ids := make([]string, 0, len(configs))
	for _, config := range configs {
		ids = append(ids, config.ID)
	}
	slices.Sort(ids)
	return ids
}

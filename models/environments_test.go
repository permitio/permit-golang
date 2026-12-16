package models_test

import (
	"bytes"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// statsWith returns the statistics of an environment with one PDP whose client secret is
// clientSecret and whose access token is token, as a reply decodes into them.
func statsWith(clientSecret, token string) models.EnvironmentStats {
	return models.EnvironmentStats{
		EnvironmentRead: models.EnvironmentRead{Key: "production", ID: "e", Name: "Production"},
		PDPConfigs: []models.PDPConfigRead{{
			ID: "c", Name: "Production PDP", OrganizationID: "o", ProjectID: "p",
			EnvironmentID: "e", ClientSecret: models.NewSecret(clientSecret),
			OPALServerAccessToken: models.NewSecret(token),
		}},
		Stats: models.EnvironmentStatistics{Roles: 3, Users: 12},
	}
}

// TestStatsPrintNoCredential checks what prints in place of the two credentials of the PDP
// configuration of an EnvironmentStats: two markers, also for a pointer, a list and an exported
// field.
func TestStatsPrintNoCredential(t *testing.T) {
	clientSecret, token := canary.Key("statsclient"), canary.Key("statstoken")
	stats := statsWith(clientSecret, token)
	type exported struct{ Stats models.EnvironmentStats }
	type unexported struct{ stats models.EnvironmentStats }
	for name, tc := range map[string]struct {
		value   any
		markers int
	}{
		"an EnvironmentStats": {stats, 2},
		"a *EnvironmentStats": {&stats, 2},
		"a PDPConfigRead":     {stats.PDPConfigs[0], 2},
		"a []PDPConfigRead":   {stats.PDPConfigs, 2},
		"an exported field":   {exported{stats}, 2},
		"an unexported field": {unexported{stats}, 0},
	} {
		checkPrintsNoCredential(t, name, tc.value, tc.markers, clientSecret, token)
	}
}

// TestPDPCredentials checks that a PDPConfigRead that the SDK's decoder reads holds the client
// secret and the access token of the reply; that it encodes an empty client secret as "" and
// leaves out an empty access token; and that go-cmp, which uses the Equal of a Secret, finds two
// statistics equal only when both credentials of their PDP configurations are.
func TestPDPCredentials(t *testing.T) {
	var config models.PDPConfigRead
	err := wire.Decode([]byte(`{"id":"c","client_secret":"opaque-client-value",`+
		`"opal_server_access_token":"opaque-token-value"}`), &config)
	if err != nil || config.ClientSecret.Value() != "opaque-client-value" ||
		config.OPALServerAccessToken.Value() != "opaque-token-value" {
		t.Errorf("Decode of a configuration returned the credentials %q and %q and %v",
			config.ClientSecret.Value(), config.OPALServerAccessToken.Value(), err)
	}
	encoded, err := wire.Encode(models.PDPConfigRead{ID: "c"})
	if err != nil || bytes.Contains(encoded, []byte("opal_server_access_token")) ||
		!bytes.Contains(encoded, []byte(`"client_secret":""`)) {
		t.Errorf("Encode of a configuration without credentials = %s, %v; want an empty "+
			"client_secret and no access token", encoded, err)
	}
	stats := statsWith("opaque-client-value", "opaque-token-value")
	for name, tc := range map[string]struct {
		other models.EnvironmentStats
		want  bool
	}{
		"the same credentials":  {statsWith("opaque-client-value", "opaque-token-value"), true},
		"another client secret": {statsWith("opaque-other-value", "opaque-token-value"), false},
		"another access token":  {statsWith("opaque-client-value", "opaque-other-value"), false},
	} {
		if got := cmp.Equal(stats, tc.other); got != tc.want {
			t.Errorf("cmp.Equal of statistics with %s = %t, want %t", name, got, tc.want)
		}
	}
}

// TestJwksConfigStates checks the three states of the Audience, the Issuer and the UserKeyClaim of
// a JwksConfig: unset leaves the field out, and a body without it decodes unset; Null sends null,
// which decodes as null; and Some sends a string or, for the first two, a list, which decodes in
// its form. Some of an unset StringOrList fails to encode, as it has no JSON value.
func TestJwksConfigStates(t *testing.T) {
	null := models.Null[models.StringOrList]
	for _, tc := range []struct {
		name   string
		config models.JwksConfig
		body   string
	}{
		{"unset", models.JwksConfig{}, `{}`},
		{
			"null",
			models.JwksConfig{
				Audience: null(), Issuer: null(), UserKeyClaim: models.Null[string](),
			},
			`{"audience":null,"issuer":null,"user_key_claim":null}`,
		},
		{
			"one string each",
			models.JwksConfig{
				Audience:     models.Some(models.OneString("app")),
				Issuer:       models.Some(models.OneString("https://issuer.example.com")),
				UserKeyClaim: models.Some("email"),
			},
			`{"audience":"app","issuer":"https://issuer.example.com","user_key_claim":"email"}`,
		},
		{
			"a list each",
			models.JwksConfig{
				Audience: models.Some(models.StringList("app", "admin")),
				Issuer:   models.Some(models.StringList()),
			},
			`{"audience":["app","admin"],"issuer":[]}`,
		},
	} {
		got, err := wire.Encode(tc.config)
		if err != nil || string(got) != tc.body {
			t.Errorf("%s: Encode = %s, %v; want %s", tc.name, got, err, tc.body)
		}
		var decoded models.JwksConfig
		if err := wire.Decode([]byte(tc.body), &decoded); err != nil {
			t.Errorf("%s: %s does not decode: %v", tc.name, tc.body, err)
			continue
		}
		if diff := cmp.Diff(tc.config, decoded); diff != "" {
			t.Errorf("%s: %s decodes to another state or value (-want +got):\n%s", tc.name,
				tc.body, diff)
		}
	}
	unset := models.JwksConfig{Audience: models.Some(models.StringOrList{})}
	if got, err := wire.Encode(unset); err == nil {
		t.Errorf("Encode of Some of an unset StringOrList = %s, want an error", got)
	}
}

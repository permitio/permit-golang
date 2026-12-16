package models_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// pdpConfigReply returns a configuration of a PDP as the list of the PDP configs returns it,
// with the PDP's credentials clientSecret and token, and the PDPConfig that it decodes into.
func pdpConfigReply(clientSecret, token string) (string, models.PDPConfig) {
	body := `{"id":"c","name":"Production PDP","organization_id":"o","project_id":"p",` +
		`"environment_id":"e","client_secret":"` + clientSecret + `","debug_audit_logs":false,` +
		`"min_pdp_version":"0.5.0","num_shards":2,"opal_server_access_token":"` + token + `"}`
	return body, models.PDPConfig{
		ID: "c", Name: "Production PDP", OrganizationID: "o", ProjectID: "p", EnvironmentID: "e",
		DebugAuditLogs: new(false), MinPDPVersion: "0.5.0", NumShards: 2,
	}
}

// TestPDPConfigDecodesWithoutCredentials checks that a configuration of a PDP of the list of the
// PDP configs decodes into a PDPConfig with every field of the reply but the PDP's credentials,
// alone and as an item of the list, and that the value holds neither credential at any depth: the
// model has no field for them, so it never reads them.
func TestPDPConfigDecodesWithoutCredentials(t *testing.T) {
	clientSecret, token := canary.Key("pdplistclient"), canary.Key("pdplisttoken")
	body, want := pdpConfigReply(clientSecret, token)
	var config models.PDPConfig
	if err := wire.Decode([]byte(body), &config); err != nil {
		t.Fatalf("Decode of a configuration returned %v", err)
	}
	if diff := cmp.Diff(want, config); diff != "" {
		t.Errorf("Decode returned a configuration that differs (-want +got):\n%s", diff)
	}
	list, err := wire.DecodeList[models.PDPConfig]([]byte("[" + body + "," + body + "]"))
	if err != nil {
		t.Fatalf("DecodeList of the configurations returned %v", err)
	}
	if diff := cmp.Diff([]models.PDPConfig{want, want}, list.Data); diff != "" {
		t.Errorf("DecodeList returned configurations that differ (-want +got):\n%s", diff)
	}
	for _, credential := range []string{clientSecret, token} {
		if canary.Holds(config, credential) || canary.Holds(list.Data, credential) {
			t.Errorf("a decoded configuration holds the credential %s of the reply", credential)
		}
	}
}

// TestPDPConfigReadsNoCredentialValue checks that a PDPConfig reads no value of the PDP's
// credentials, whatever its JSON type, so that a reply whose credential is a number, an object
// or a list decodes as one with a string, and that null decodes too.
func TestPDPConfigReadsNoCredentialValue(t *testing.T) {
	for _, value := range []string{
		`5`, `true`, `null`, `{"value":"opaque-nested-value"}`, `["opaque-listed-value"]`,
	} {
		body := `{"id":"c","client_secret":` + value + `,"opal_server_access_token":` + value + `}`
		var config models.PDPConfig
		if err := wire.Decode([]byte(body), &config); err != nil ||
			!cmp.Equal(config, models.PDPConfig{ID: "c"}) {
			t.Errorf("Decode of %s returned %+v and %v, want the configuration c", body, config,
				err)
		}
	}
}

// TestPDPConfigPrintsNoCredential checks that a PDPConfig decoded from a reply that holds the
// PDP's credentials prints neither, with fmt and every verb, flag and width, with slog's text and
// JSON handlers, and with encoding/json, by value, by pointer and in a list, and that it encodes
// no field for them.
func TestPDPConfigPrintsNoCredential(t *testing.T) {
	clientSecret, token := canary.Key("pdpprintclient"), canary.Key("pdpprinttoken")
	body, _ := pdpConfigReply(clientSecret, token)
	var config models.PDPConfig
	if err := wire.Decode([]byte(body), &config); err != nil {
		t.Fatal(err)
	}
	forms := append(credentialTexts(clientSecret), credentialTexts(token)...)
	scanner := canary.NewScanner(forms...)
	for _, value := range []any{config, &config, []models.PDPConfig{config}} {
		for _, format := range []string{
			"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d", "%10.3s", "%-20v",
		} {
			_, _ = fmt.Fprintf(scanner, format+"\n", value)
		}
	}
	for _, newHandler := range []func(io.Writer) slog.Handler{
		func(w io.Writer) slog.Handler { return slog.NewTextHandler(w, nil) },
		func(w io.Writer) slog.Handler { return slog.NewJSONHandler(w, nil) },
	} {
		var out bytes.Buffer
		slog.New(newHandler(&out)).Info("the PDP", "config", config, "pointer", &config)
		if !strings.Contains(out.String(), "Production PDP") {
			t.Errorf("the log line does not name the PDP: %s", &out)
		}
		_, _ = scanner.Write(out.Bytes())
	}
	encoded, err := json.Marshal([]models.PDPConfig{config})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = scanner.Write(encoded)
	scanner.Check(t)
	for _, field := range []string{"client_secret", "opal_server_access_token"} {
		if bytes.Contains(encoded, []byte(field)) {
			t.Errorf("json.Marshal of a configuration = %s, want no field %s", encoded, field)
		}
	}
}

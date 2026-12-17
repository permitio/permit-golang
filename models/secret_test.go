package models_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/redact"
	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// credentialTexts returns the forms of credential that a printer could write: the credential
// itself, and its hex encoding in lower and upper case, as %x and %X write a string.
func credentialTexts(credential string) []string {
	return []string{
		credential, hex.EncodeToString([]byte(credential)),
		strings.ToUpper(hex.EncodeToString([]byte(credential))),
	}
}

// apiKeyWith returns an API key whose secret holds credential, as a reply decodes into one.
func apiKeyWith(credential string) models.APIKeyRead {
	return models.APIKeyRead{
		OrganizationID: "o", OwnerType: models.APIKeyOwnerTypeMember, ID: "k",
		Secret: models.NewSecret(credential), Name: "CI key",
	}
}

// checkPrintsNoCredential checks that value, which the failures call name, prints the marker
// markers times and never one of credentials, with fmt, with every verb, flag and width, with
// slog's text and JSON handlers, and with encoding/json. JSON holds no marker for a value that
// encoding/json refuses.
func checkPrintsNoCredential(
	t *testing.T, name string, value any, markers int, credentials ...string,
) {
	t.Helper()
	printed := map[string]string{}
	for _, format := range []string{
		"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d", "%10.3s", "%-20v",
	} {
		printed[format] = fmt.Sprintf(format, value)
	}
	var text, jsonLog bytes.Buffer
	slog.New(slog.NewTextHandler(&text, nil)).Info("printed", "value", value)
	slog.New(slog.NewJSONHandler(&jsonLog, nil)).Info("printed", "value", value)
	printed["the text log"], printed["the JSON log"] = text.String(), jsonLog.String()
	encoded, err := json.Marshal(value)
	printed["encoding/json"] = string(encoded)

	var forms []string
	for _, credential := range credentials {
		forms = append(forms, credentialTexts(credential)...)
	}
	scanner := canary.NewScanner(forms...)
	for how, got := range printed {
		_, _ = scanner.Write([]byte(got + "\n"))
		want := markers
		if err != nil && (how == "the JSON log" || how == "encoding/json") {
			want = 0
		}
		if n := strings.Count(got, redact.Marker); n != want {
			t.Errorf("%s: %s prints %q, with %s %d times, want %d", name, how, got,
				redact.Marker, n, want)
		}
	}
	scanner.Check(t)
}

// TestSecretPrintsNoCredential checks what prints in place of the credential of a Secret and of
// an APIKeyRead that holds one: the marker, also for a pointer, a list and an exported field. fmt
// cannot call the methods of a Secret in an unexported field, and prints its address.
func TestSecretPrintsNoCredential(t *testing.T) {
	credential := canary.Key("models")
	secret := models.NewSecret(credential)
	key := apiKeyWith(credential)
	type exported struct{ Key models.APIKeyRead }
	type unexported struct{ key models.APIKeyRead }
	for name, tc := range map[string]struct {
		value   any
		markers int
	}{
		"a Secret":                         {secret, 1},
		"a *Secret":                        {&secret, 1},
		"an APIKeyRead":                    {key, 1},
		"a *APIKeyRead":                    {&key, 1},
		"a []APIKeyRead":                   {[]models.APIKeyRead{key}, 1},
		"an exported field":                {exported{key}, 1},
		"a pointer to an exported field":   {&exported{key}, 1},
		"an unexported field":              {unexported{key}, 0},
		"a pointer to an unexported field": {&unexported{key}, 0},
	} {
		checkPrintsNoCredential(t, name, tc.value, tc.markers, credential)
	}
	for name, got := range map[string]string{
		"String": secret.String(), "GoString": secret.GoString(),
	} {
		if got != redact.Marker {
			t.Errorf("%s() does not return %s", name, redact.Marker)
		}
	}
}

// TestSecretKeepsItsCredential checks that Value returns the credential that a Secret holds, and
// "" for the zero Secret, which prints nothing and which an APIKeyRead leaves out when it is
// encoded; and that Equal compares credentials, so that go-cmp, which uses it, finds two keys
// with the same credential equal, and two with different credentials not, also of one length.
func TestSecretKeepsItsCredential(t *testing.T) {
	const credential = "opaque-kept-value"
	secret := models.NewSecret(credential)
	if secret.Value() != credential {
		t.Errorf("Value() = %q, want %q", secret.Value(), credential)
	}
	var empty models.Secret
	if empty.Value() != "" || empty.String() != "" || fmt.Sprintf("%v|%+v", empty, empty) != "|" {
		t.Errorf("the zero Secret holds %q and prints %q", empty.Value(), empty.String())
	}
	encoded, err := wire.Encode(models.APIKeyRead{ID: "k"})
	if err != nil || bytes.Contains(encoded, []byte("secret")) {
		t.Errorf("Encode of a key without a secret = %s, %v; want no secret field", encoded, err)
	}
	for _, tc := range []struct {
		a, b models.Secret
		want bool
	}{
		{secret, models.NewSecret(credential), true},
		{secret, models.NewSecret("opaque-kept-VALUE"), false},
		{secret, empty, false},
		{empty, models.Secret{}, true},
		{empty, models.NewSecret(""), true},
	} {
		if got := tc.a.Equal(tc.b); got != tc.want {
			t.Errorf("Equal(%q, %q) = %t, want %t", tc.a.Value(), tc.b.Value(), got, tc.want)
		}
		if got := cmp.Equal(apiKeyWith(tc.a.Value()), apiKeyWith(tc.b.Value())); got != tc.want {
			t.Errorf("cmp.Equal of keys with %q and %q = %t, want %t", tc.a.Value(),
				tc.b.Value(), got, tc.want)
		}
	}
}

// TestSecretDecodes checks that a Secret decodes from a JSON string, as the secret of a reply,
// also the empty string; that null decodes to the empty Secret; and that any other JSON value is
// an error that does not hold the value, also inside an APIKeyRead that the SDK's decoder reads.
func TestSecretDecodes(t *testing.T) {
	for data, want := range map[string]string{
		`"opaque-decoded-value"`: "opaque-decoded-value",
		`""`:                     "",
		`null`:                   "",
	} {
		secret := models.NewSecret("opaque-before-value")
		if err := json.Unmarshal([]byte(data), &secret); err != nil || secret.Value() != want {
			t.Errorf("Unmarshal(%s) = %q, %v; want %q", data, secret.Value(), err, want)
		}
	}
	for _, data := range []string{
		`5`, `true`, `{"value":"opaque-nested-value"}`, `["opaque-listed-value"]`, `"unclosed`,
	} {
		var secret models.Secret
		err := secret.UnmarshalJSON([]byte(data))
		if err == nil || secret.Value() != "" || strings.Contains(err.Error(), "opaque") ||
			strings.Contains(err.Error(), data) {
			t.Errorf("UnmarshalJSON(%s) = %q, %v; want an error without the value", data,
				secret.Value(), err)
		}
		var key models.APIKeyRead
		err = wire.Decode([]byte(`{"id":"k","secret":`+data+`}`), &key)
		if err == nil || strings.Contains(err.Error(), "opaque") {
			t.Errorf("Decode of a key whose secret is %s returned %v, want an error without "+
				"the value", data, err)
		}
	}
}

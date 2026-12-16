package models_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/models"
)

// TestEmbeddedLoginContent checks the body that Content returns: the JSON object with the URL of
// the login under url, as encoding/json writes it, with & < and > written as \u0026, \u003c and
// \u003e, and its quote and backslash escaped, which decodes to the URL; {"url":""} for a login
// without one; and that it prints the marker in place of the body.
func TestEmbeddedLoginContent(t *testing.T) {
	for url, want := range map[string]string{
		"https://api.example.com/v2/auth/login_elements?token=t0k&x=<y>": `{"url":"https://api.` +
			`example.com/v2/auth/login_elements?token=t0k\u0026x=\u003cy\u003e"}`,
		`https://example.com/a"b\c`: `{"url":"https://example.com/a\"b\\c"}`,
		"":                          `{"url":""}`,
	} {
		login := models.EmbeddedLoginRequestOutput{RedirectURL: models.NewSecret(url)}
		content := login.Content()
		if content.Value() != want {
			t.Errorf("Content of %q = %q, want %q", url, content.Value(), want)
		}
		var decoded struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal([]byte(content.Value()), &decoded); err != nil ||
			decoded.URL != url {
			t.Errorf("Content of %q decodes to %q and %v, want the URL", url, decoded.URL, err)
		}
		if url == "" {
			continue
		}
		scanner := canary.NewScanner(url)
		_, _ = fmt.Fprintf(scanner, "%v %+v %#v %s", content, content, content, content)
		scanner.Check(t)
	}
}

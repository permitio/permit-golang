package permit

import (
	"bytes"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/redact"
	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// pdpRefreshRoute is the route of the refresh of the data of every PDP of an environment, as
// mockpermit.Server.Handle takes it.
const pdpRefreshRoute = "POST /v2/pdps/{proj_id}/{env_id}/configs/refresh"

// pdpRefreshBody is a reply of the API to a refresh.
const pdpRefreshBody = `{"update_id":"u1","pdp_ids":["pdp-1","pdp-2"]}`

// TestPDPRefreshBodies checks the bodies of a refresh byte for byte against the golden files in
// testdata/golden: {} for the zero PDPDataRefreshRequest; a reason that an encoder may escape; the
// shard 0, which a pointer to 0 sends; and a shard with a reason. Refresh sends a ShardID as it is
// given, which the API's documentation says that it rejects.
func TestPDPRefreshBodies(t *testing.T) {
	reason := "<sync> & " + fixtures.LineSeparator + fixtures.ParagraphSeparator
	for _, tc := range []struct {
		golden  string
		refresh models.PDPDataRefreshRequest
	}{
		{"refresh_pdp_data.empty.golden", models.PDPDataRefreshRequest{}},
		{"refresh_pdp_data.reason.golden", models.PDPDataRefreshRequest{Reason: reason}},
		{"refresh_pdp_data.shard-0.golden", models.PDPDataRefreshRequest{ShardID: new(0)}},
		{
			"refresh_pdp_data.every-field.golden",
			models.PDPDataRefreshRequest{Reason: "reload", ShardID: new(3)},
		},
	} {
		t.Run(tc.golden, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(pdpRefreshRoute, mockpermit.Reply{Body: pdpRefreshBody})
			_, err := resourceClient(t, api).PDPs.Refresh(t.Context(), tc.refresh)
			if err != nil {
				t.Fatalf("Refresh returned %v", err)
			}
			requests := api.Requests()
			if len(requests) != 1 {
				t.Fatalf("Refresh sent %d requests, want 1", len(requests))
			}
			requests[0].ExpectBytes(t, filepath.Join("testdata", "golden", tc.golden))
		})
	}
}

// pdpConfigsRoute is the route of the list of the PDP configs, as mockpermit.Server.Handle takes
// it.
const pdpConfigsRoute = "GET /v2/pdps/{proj_id}/{env_id}/configs"

// The credentials of the PDPs of the replies of the tests of the list of the PDP configs: values
// that no pattern of the redaction finds in the message of an error body, so that only the
// client's set of credentials can replace them there.
const (
	pdpListedClientValue = "pdpclient-listed-value"
	pdpListedAccessValue = "pdpaccess-listed-value"
)

// pdpConfigBody is the JSON object of the configuration of a PDP as the list of the PDP configs
// returns it, with both credentials, and pdpConfigRead the PDPConfig that it decodes into.
const pdpConfigBody = `{"id":"pdp1","name":"PDP 1","organization_id":"o","project_id":"p",` +
	`"environment_id":"e","client_secret":"` + pdpListedClientValue + `",` +
	`"debug_audit_logs":true,"opal_server_access_token":"` + pdpListedAccessValue + `"}`

var pdpConfigRead = models.PDPConfig{
	ID: "pdp1", Name: "PDP 1", OrganizationID: "o", ProjectID: "p", EnvironmentID: "e",
	DebugAuditLogs: new(true),
}

// TestMalformedPDPConfigsHoldNoCredential checks that the error of a reply in 200-299 that holds
// the credentials of a PDP but is not a list of configurations, from List and from All, holds
// nothing of the body, and that the client's Debug lines of these calls hold no credential of it.
func TestMalformedPDPConfigsHoldNoCredential(t *testing.T) {
	logger, logged := debugLog()
	scanner := canary.NewScanner(pdpListedClientValue, pdpListedAccessValue)
	for _, body := range []string{
		pdpConfigBody, strings.Replace("["+pdpConfigBody+"]", `"pdp1"`, "5", 1),
	} {
		api := mockpermit.NewAPI(t)
		api.Handle(pdpConfigsRoute, mockpermit.Reply{Body: body}, mockpermit.Reply{Body: body})
		c := resourceClient(t, api, WithLogger(logger))
		page, err := c.PDPs.List(t.Context(), nil)
		if e := mustError(t, err); page != nil || e.Body != nil {
			t.Errorf("List of the reply %q returned %+v and an error with the body %q, want no "+
				"page and no body", body, page, e.Body)
		}
		items, errs := collect(t, c.PDPs.All(t.Context(), nil))
		if items != nil || len(errs) != 1 {
			t.Errorf(
				"All of the reply %q yielded %+v and %v, want only an error",
				body,
				items,
				errs,
			)
		}
		_, _ = fmt.Fprintf(scanner, "%v %+v %#v", err, err, errs)
	}
	_, _ = scanner.Write(logged())
	scanner.Check(t)
}

// TestPDPConfigsHoldNoCredential checks that List and All hold no credential of the PDPs of their
// reply, the client_secret and the opal_server_access_token of each configuration: the page and
// the configurations hold neither at any depth, and the client's Debug lines of the calls hold
// neither. The credentials, which the registry names as the operation's ReplyCredentials, join
// the client's redaction: after the list, the error of a later call whose reply echoes them in
// its message holds the marker in their place, in its text, its Detail and its Body, and so does
// the client's Debug log. A client that did not list the configurations keeps them in the same
// error, which shows that the reply of the list added them.
func TestPDPConfigsHoldNoCredential(t *testing.T) {
	values := []string{pdpListedClientValue, pdpListedAccessValue}
	reply := mockpermit.Reply{Body: "[" + pdpConfigBody + "]"}
	echo := mockpermit.Reply{
		Status: http.StatusBadRequest,
		Body: `{"detail":"the PDP ` + pdpListedClientValue + ` with ` + pdpListedAccessValue +
			` failed"}`,
	}
	logger, logged := debugLog()
	api := mockpermit.NewAPI(t)
	api.Handle(pdpConfigsRoute, reply, reply, mockpermit.Reply{Body: `[]`})
	api.Handle(pdpRefreshRoute, echo)
	c := resourceClient(t, api, WithLogger(logger))
	page, err := c.PDPs.List(t.Context(), nil)
	if err != nil {
		t.Fatalf("List returned %v", err)
	}
	items, errs := collect(t, c.PDPs.All(t.Context(), nil))
	want := []models.PDPConfig{pdpConfigRead}
	if !cmp.Equal(want, page.Data) || !cmp.Equal(want, items) || errs != nil {
		t.Fatalf("List returned %+v and All %+v and %v, want %+v", page.Data, items, errs, want)
	}

	for _, value := range []any{page, items} {
		for _, credential := range values {
			if canary.Holds(value, credential) {
				t.Errorf("the configurations that the calls returned hold %s", credential)
			}
		}
	}
	scanner := canary.NewScanner(values...)
	_, _ = scanner.Write(logged())
	scanner.Check(t)
	for _, credential := range values {
		if !c.secrets.Contains(credential) {
			t.Errorf("the credential %s that the list returned did not join the client's Set",
				credential)
		}
	}

	_, err = c.PDPs.Refresh(t.Context(), models.PDPDataRefreshRequest{})
	e := mustError(t, err)
	holdsAny := func(text string) bool {
		return strings.Contains(text, pdpListedClientValue) ||
			strings.Contains(text, pdpListedAccessValue)
	}
	if holdsAny(e.Error()) || holdsAny(e.Detail) || holdsAny(string(e.Body)) ||
		holdsAny(fmt.Sprintf("%+v %#v", err, e)) || strings.Count(e.Detail, redact.Marker) != 2 {
		t.Errorf("the error of a reply that echoes the credentials is %q, with the Detail %q "+
			"and the body %q; want the marker in place of each", e.Error(), e.Detail, e.Body)
	}
	if holdsAny(string(logged())) || !bytes.Contains(logged(), []byte(redact.Marker)) {
		t.Errorf("the Debug log holds a credential of a PDP, or no marker:\n%s", logged())
	}

	control := mockpermit.NewAPI(t)
	control.Handle(pdpRefreshRoute, echo)
	_, err = resourceClient(t, control).PDPs.Refresh(t.Context(), models.PDPDataRefreshRequest{})
	if e := mustError(t, err); !strings.Contains(e.Detail, pdpListedClientValue) ||
		!strings.Contains(e.Detail, pdpListedAccessValue) {
		t.Errorf("a client that did not list the configurations returned the Detail %q, want "+
			"the credentials as they are, as no pattern finds them", e.Detail)
	}
}

// TestPDPConfigErrorsHoldNoCredential checks that an error reply of the list whose body holds the
// credentials of a PDP under their fields, as a reply of the list does, is an *Error whose Body,
// text and Debug line hold the marker in their place, and neither credential.
func TestPDPConfigErrorsHoldNoCredential(t *testing.T) {
	logger, logged := debugLog()
	api := mockpermit.NewAPI(t)
	api.Handle(pdpConfigsRoute, mockpermit.Reply{
		Status: http.StatusInternalServerError, Body: `{"detail":[` + pdpConfigBody + `]}`,
	})
	c := resourceClient(t, api, WithLogger(logger), WithRetry(RetryPolicy{}))
	page, err := c.PDPs.List(t.Context(), nil)
	e := mustError(t, err)
	if page != nil || e.StatusCode != http.StatusInternalServerError ||
		bytes.Count(e.Body, []byte(redact.Marker)) != 2 {
		t.Errorf("List returned %+v and %#v, want no page and the 500 with the marker in place "+
			"of each credential in its body", page, e)
	}
	scanner := canary.NewScanner(pdpListedClientValue, pdpListedAccessValue)
	_, _ = fmt.Fprintf(scanner, "%v %+v %#v %s %s %s", err, err, e, e.Body, e.Detail, e.Error())
	_, _ = scanner.Write(logged())
	scanner.Check(t)
}

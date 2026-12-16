package permit_test

import (
	"context"
	"net/http"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// The error bodies of the Permit API in the wire cases of the PDPs: an environment without a
// PDP, and the ID of a PDP that is not a UUID.
const (
	pdpNoConfigBody = `{"error_code":"NOT_FOUND","title":"Not Found",` +
		`"message":"No PDP configurations found in this environment","id":"req-40"}`
	pdpInvalidIDBody = `{"detail":[{"loc":["path","pdp_id"],` +
		`"msg":"value is not a valid uuid","type":"type_error.uuid"}]}`
	pdpListForbiddenBody = `{"error_code":"FORBIDDEN","title":"Forbidden",` +
		`"message":"the API key may not read the PDPs of the environment","id":"req-41"}`
)

// The IDs of the PDPs of the reply fixtures of the refreshes.
const (
	pdpProductionID = "00000000-0000-4000-8000-000000000601"
	pdpStagingID    = "00000000-0000-4000-8000-000000000602"
)

// listedPDPConfigs returns the configurations of the PDPs of the reply fixture of the list of the
// PDP configs, which holds the PDP's key and OPAL token of each, as they decode: without either.
// The second has a null name, minimum version and number of shards.
func listedPDPConfigs() []models.PDPConfig {
	return []models.PDPConfig{
		{
			ID: pdpProductionID, Name: "Production PDP", OrganizationID: exampleOrganizationID,
			ProjectID: exampleProjectID, EnvironmentID: exampleEnvironmentID,
			DebugAuditLogs: new(false), MinPDPVersion: "0.5.0", NumShards: 2,
		},
		{
			ID: pdpStagingID, OrganizationID: exampleOrganizationID, ProjectID: exampleProjectID,
			EnvironmentID: exampleEnvironmentID, DebugAuditLogs: new(true),
		},
	}
}

// pdpCases returns the wire cases of the PDPs of an environment: the list of their
// configurations and the refreshes of their data. Each sends one request to the API, along a
// route of /v2/pdps/ that the runner's scope fills, p and e, as WithScope gives it. The reply of
// the list holds the PDP's key and OPAL token of each configuration, which the result does not.
// Refresh sends a reason that holds characters that an encoder may escape, <, > and &, and
// RefreshPDP the shard 0, which a pointer to 0 sends, to a PDP whose ID holds a space, which the
// path escapes.
func pdpCases() []wireCase {
	const (
		configsRoute    = "/v2/pdps/{proj_id}/{env_id}/configs"
		configs         = "/v2/pdps/p/e/configs"
		refreshRoute    = configsRoute + "/refresh"
		refreshPDPRoute = configsRoute + "/{pdp_id}/refresh"
	)
	listErr := projectError("list_pdp_configs", http.MethodGet, configsRoute,
		http.StatusUnprocessableEntity, perPageBody)
	listErr.Detail = "query.per_page: ensure this value is less than or equal to 100"
	allErr := projectError("list_pdp_configs", http.MethodGet, configsRoute,
		http.StatusForbidden, pdpListForbiddenBody)
	allErr.Code, allErr.Title, allErr.RequestID = "FORBIDDEN", "Forbidden", "req-41"
	allErr.Detail = "the API key may not read the PDPs of the environment"
	refreshErr := projectError("refresh_environment_pdp_data", http.MethodPost, refreshRoute,
		http.StatusNotFound, pdpNoConfigBody)
	refreshErr.Code, refreshErr.Title, refreshErr.RequestID = "NOT_FOUND", "Not Found", "req-40"
	refreshErr.Detail = "No PDP configurations found in this environment"
	refreshPDPErr := projectError("refresh_pdp_data", http.MethodPost, refreshPDPRoute,
		http.StatusUnprocessableEntity, pdpInvalidIDBody)
	refreshPDPErr.Detail = "path.pdp_id: value is not a valid uuid"
	return []wireCase{
		{
			Method: "PDPsService.List",
			Op:     "list_pdp_configs",
			Route:  "GET " + configsRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.PDPs.List(ctx, &permit.ListOptions{Page: 2, PerPage: 10})
			},
			Request: wireRequest{RawPath: configs, RawQuery: "page=2&per_page=10"},
			Reply:   mockpermit.Reply{Body: replyFixture("list_pdp_configs.200.json")},
			WantResult: &permit.Page[models.PDPConfig]{
				Data: listedPDPConfigs(), Page: 2, PerPage: 10,
			},
			ErrorReply: mockpermit.Reply{Status: http.StatusUnprocessableEntity, Body: perPageBody},
			WantErr:    listErr,
		},
		{
			Method: "PDPsService.All",
			Op:     "list_pdp_configs",
			Route:  "GET " + configsRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return firstOf(c.PDPs.All(ctx, nil), 2)
			},
			Request:    wireRequest{RawPath: configs, RawQuery: "page=1&per_page=100"},
			Reply:      mockpermit.Reply{Body: replyFixture("list_pdp_configs.200.json")},
			WantResult: listedPDPConfigs(),
			ErrorReply: mockpermit.Reply{Status: http.StatusForbidden, Body: pdpListForbiddenBody},
			WantErr:    allErr,
		},
		{
			Method: "PDPsService.Refresh",
			Op:     "refresh_environment_pdp_data",
			Route:  "POST " + refreshRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.PDPs.Refresh(ctx, models.PDPDataRefreshRequest{
					Reason: "<sync> & reload",
				})
			},
			Request: wireRequest{
				RawPath: "/v2/pdps/p/e/configs/refresh", Body: `{"reason":"<sync> & reload"}`,
			},
			Reply: mockpermit.Reply{Body: replyFixture("refresh_environment_pdp_data.200.json")},
			WantResult: &models.PDPDataRefreshResponse{
				UpdateID: "00000000-0000-4000-8000-000000000701",
				PDPIDs:   []string{pdpProductionID, pdpStagingID},
			},
			ErrorReply: mockpermit.Reply{Status: http.StatusNotFound, Body: pdpNoConfigBody},
			WantErr:    refreshErr,
		},
		{
			Method: "PDPsService.RefreshPDP",
			Op:     "refresh_pdp_data",
			Route:  "POST " + refreshPDPRoute,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.PDPs.RefreshPDP(ctx, "a b", models.PDPDataRefreshRequest{ShardID: new(0)})
			},
			Request: wireRequest{
				RawPath: "/v2/pdps/p/e/configs/a%20b/refresh", Body: `{"shard_id":0}`,
			},
			Reply: mockpermit.Reply{Body: replyFixture("refresh_pdp_data.200.json")},
			WantResult: &models.PDPDataRefreshResponse{
				UpdateID: "00000000-0000-4000-8000-000000000702", PDPIDs: []string{pdpProductionID},
			},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusUnprocessableEntity, Body: pdpInvalidIDBody,
			},
			WantErr: refreshPDPErr,
		},
	}
}

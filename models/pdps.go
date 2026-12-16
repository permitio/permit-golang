package models

// PDPDataRefreshRequest is a refresh of the data of the PDPs of an environment, as
// PDPsService.Refresh and PDPsService.RefreshPDP of the root package send it. Each field that
// is its zero value (empty for Reason, nil for ShardID) is left out of the request, so the zero
// PDPDataRefreshRequest sends {}.
type PDPDataRefreshRequest struct {
	// Reason says why the data is refreshed, at most 512 characters. Empty leaves it out.
	Reason string `json:"reason,omitzero"`

	// ShardID is the shard of the PDP whose data to refresh, 0 or more: a pointer to 0 sends 0,
	// and nil leaves it out. Only a refresh of one PDP takes it: the API's documentation says
	// that a refresh of every PDP of the environment does not, and the API rejects it there.
	ShardID *int `json:"shard_id,omitzero"`
}

// PDPDataRefreshResponse is the reply to a refresh of the data of the PDPs of an environment:
// the API has asked the PDPs to read their data again, and the reply does not wait until they
// have.
type PDPDataRefreshResponse struct {
	// UpdateID is the ID of the update that asks the PDPs to read their data again, a UUID.
	UpdateID string `json:"update_id"`

	// PDPIDs are the IDs of the PDPs that the update asks, each a UUID.
	PDPIDs []string `json:"pdp_ids"`
}

// PDPConfig is the configuration of a PDP of an environment, as PDPsService.List and
// PDPsService.All of the root package return it. The reply can also hold the PDP's credentials,
// its API key under client_secret and its token for the OPAL server under
// opal_server_access_token, which PDPConfig has no field for: the SDK never reads them from this
// list, so no value of it holds them, and printing, logging or encoding one cannot show them.
// EnvironmentsService.Stats returns those of its own reply, each in a [Secret], in the
// [PDPConfigRead] of each PDP.
type PDPConfig struct {
	// ID is the configuration's ID, a UUID, which PDPsService.RefreshPDP takes.
	ID string `json:"id"`

	// Name is the configuration's name, or empty when it has none.
	Name string `json:"name,omitzero"`

	// OrganizationID is the ID of the configuration's organization.
	OrganizationID string `json:"organization_id"`

	// ProjectID is the ID of the configuration's project.
	ProjectID string `json:"project_id"`

	// EnvironmentID is the ID of the configuration's environment.
	EnvironmentID string `json:"environment_id"`

	// DebugAuditLogs is the debug_audit_logs flag of the configuration, or nil when the reply
	// holds none; the API's schema gives it the default true.
	DebugAuditLogs *bool `json:"debug_audit_logs,omitzero"`

	// MinPDPVersion is the min_pdp_version of the configuration, a semantic version such as
	// 0.5.0, or empty when the reply holds none.
	MinPDPVersion string `json:"min_pdp_version,omitzero"`

	// NumShards is the num_shards of the configuration, or 0 when the reply holds none.
	NumShards int `json:"num_shards,omitzero"`
}

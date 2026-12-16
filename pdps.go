package permit

import (
	"context"
	"iter"

	"github.com/permitio/permit-golang/v2/models"
)

// The IDs of the operations of the PDPs of an environment.
const (
	opListPDPConfigs            = "list_pdp_configs"
	opRefreshEnvironmentPDPData = "refresh_environment_pdp_data"
	opRefreshPDPData            = "refresh_pdp_data"
)

// PDPsService lists the configurations of the PDPs of an environment, and asks the PDPs to read
// their data again; [Client.PDPs] holds it. A PDP reads the data of its environment, such as its
// users and their roles, from Permit in the background; a refresh asks it to read all of it
// again at once, rather than at its next poll, such as after a change in a source of data outside
// Permit. The API publishes the refresh and answers at once: the reply does not wait until the
// PDPs have read the data.
//
// Its calls act on the environment of the client's scope, whose project and environment fill the
// route: those that [WithScope] gives, or else those of the client's API key, which the first call
// that needs them looks up once, as [Client.Scope] says. A scope without an environment, such as
// that of a project-level API key without WithScope, is an error that matches [ErrInvalidConfig],
// and the call sends no request for its operation. Each method is sent with an
// environment-level API key of the environment, or with a key of a wider level and WithScope; the
// API answers a key that may not read or change the configurations of the PDPs with an error
// status, which the call returns as an [Error], such as one that matches [ErrForbidden].
type PDPsService struct {
	client *Client
}

// List returns one page of the configurations of the PDPs of the environment, in the order of the
// API's reply, with GET /v2/pdps/{proj_id}/{env_id}/configs. A nil opts, like the zero
// ListOptions, asks for the first page, with the API's default of 30 configurations on it; the
// API gives at most 100 on a page. The request's query holds page and per_page when opts sets
// them, and nothing else. The reply reports no counts, so the TotalCount and the PageCount of the
// page are nil. The ID of a configuration is the pdpID that [PDPsService.RefreshPDP] takes.
// [PDPsService.All] reads every page.
//
// The reply can hold the credentials of each PDP, its API key and its token for the OPAL
// server, which [models.PDPConfig] has no field for, so the page never holds them. Those that it
// holds join the client's set of credentials, so that an error or a log line of the client that
// echoes them later holds a marker in their place. [EnvironmentsService.Stats] returns those of
// its own reply, each in a [models.Secret].
//
// List is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as [PDPsService] says. The call changes nothing, so it sends its request again
// after a 500, 502, 503 or 504 reply or a failed connection, as after a 429.
//
// List returns every failure as an error, and never a page with it:
//
//   - a scope without an environment: an error that matches [ErrInvalidConfig], and no request
//     for the list; without WithScope, the lookup of the scope comes first;
//   - a Page or a PerPage less than zero: an error that matches ErrInvalidConfig, and no request
//     for the list;
//   - a reply with an error status, such as 422 for a PerPage above 100: an [Error] with the
//     status and the body of the reply, with the marker in place of each credential;
//   - a reply in 200-299 that is not a JSON array of configurations: an Error that says so, and
//     holds nothing of the reply's body;
//   - a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *PDPsService) List(ctx context.Context, opts *ListOptions,
) (*Page[models.PDPConfig], error) {
	r, err := s.client.inScope(ctx, request{op: opListPDPConfigs, target: apiTarget})
	if err != nil {
		return nil, err
	}
	return listPage[models.PDPConfig](ctx, s.client, r, arrayShape, listOptions(opts))
}

// All returns an iterator over the configurations of the PDPs of the environment, for a range
// loop. It reads the pages in turn, as [PDPsService.List] reads one, from the page of opts.Page
// on, or the first, each of opts.PerPage configurations, or else of 100, the most that the API
// gives on a page. It stops after the first page without configurations, and never after a page
// with fewer configurations than it asked for. It yields nothing from a page that holds the same
// items as the page before it, and it stops at the second such page in a row, which is how a
// route that ignores the page number answers. It asks for the next page only when the loop wants
// a configuration past the last of a page, so a loop that stops early sends no other request. It
// reads opts when it is called: a later change to opts does not change the iterator. Each loop
// over the iterator reads the configurations again, from the first page that opts asks for.
//
// As List does, All never holds the credentials of a PDP, which the reply of each page can hold,
// and adds them to the client's set of credentials.
//
// All is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as List is; each loop gets the scope as List does before its first page. Each
// page is a call of its own, with its own timeout and retries. When the scope or a page fails,
// with one of the errors that List returns, the iterator yields its error once, with the zero
// PDPConfig, and stops.
func (s *PDPsService) All(ctx context.Context, opts *ListOptions,
) iter.Seq2[models.PDPConfig, error] {
	r := request{op: opListPDPConfigs, target: apiTarget}
	return allInScope[models.PDPConfig](ctx, s.client, r, arrayShape, listOptions(opts))
}

// refresh makes the call of r, a refresh of the data of PDPs, in the environment of the client's
// scope, and returns the reply.
func (s *PDPsService) refresh(ctx context.Context, r request,
) (*models.PDPDataRefreshResponse, error) {
	r, err := s.client.inScope(ctx, r)
	if err != nil {
		return nil, err
	}
	return do[models.PDPDataRefreshResponse](ctx, s.client, r)
}

// Refresh asks every PDP of the environment to read its data again, with
// POST /v2/pdps/{proj_id}/{env_id}/configs/refresh, and returns the ID of the update and the IDs
// of the PDPs that it asks. The request's body holds the fields of refresh that are set, as
// [models.PDPDataRefreshRequest] says: the zero PDPDataRefreshRequest sends {}. The API's
// documentation says that this refresh takes no ShardID, a shard of one PDP: the call sends
// what refresh holds, and the API rejects a ShardID with an error status; [PDPsService.RefreshPDP]
// takes one.
//
// Refresh is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as [PDPsService] says. A second refresh asks the PDPs to read the same data again,
// so the call sends its request again after a 500, 502, 503 or 504 reply or a failed connection,
// as after a 429.
//
// Refresh returns an error, and no reply:
//
//   - for a scope without an environment: an error that matches [ErrInvalidConfig], and no
//     request for the refresh; without WithScope, the lookup of the scope comes first;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     such as one that matches [ErrNotFound] when the environment has no PDP, or one whose Detail
//     says why the API rejects the body for a 422;
//   - for a reply in 200-299 that is not a JSON object of a refresh: an Error that says so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *PDPsService) Refresh(ctx context.Context, refresh models.PDPDataRefreshRequest,
) (*models.PDPDataRefreshResponse, error) {
	return s.refresh(ctx, request{
		op: opRefreshEnvironmentPDPData, target: apiTarget, body: refresh,
	})
}

// RefreshPDP asks the PDP whose configuration's ID is pdpID, a UUID, to read its data again, with
// POST /v2/pdps/{proj_id}/{env_id}/configs/{pdp_id}/refresh, and returns the ID of the update and
// the ID of the PDP. It sends pdpID as one segment of the path, escaped. The request's body holds
// the fields of refresh that are set, as [models.PDPDataRefreshRequest] says, its ShardID too,
// which a pointer to 0 sends as 0: the zero PDPDataRefreshRequest sends {}.
//
// RefreshPDP is sent with an environment-level API key, or with a key of a wider level and
// [WithScope], as [PDPsService] says. A second refresh asks the PDP to read the same data again,
// so the call sends its request again after a 500, 502, 503 or 504 reply or a failed connection,
// as after a 429.
//
// RefreshPDP returns an error, and no reply:
//
//   - for a scope without an environment, or a pdpID that is empty, . or .., or holds a /, a ?, a
//     #, a %, a backslash or an ASCII control character: an error that matches [ErrInvalidConfig],
//     and no request for the refresh; without WithScope, the lookup of the scope comes first;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     such as one that matches [ErrNotFound] when the environment has no such PDP, or one whose
//     Detail names each field that the API rejects for a 422, such as a pdpID that is not a UUID;
//   - for a reply in 200-299 that is not a JSON object of a refresh: an Error that says so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *PDPsService) RefreshPDP(ctx context.Context, pdpID string,
	refresh models.PDPDataRefreshRequest,
) (*models.PDPDataRefreshResponse, error) {
	return s.refresh(ctx, request{
		op: opRefreshPDPData, target: apiTarget, params: []string{pdpID}, body: refresh,
	})
}

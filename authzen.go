package permit

import (
	"context"
	"encoding/json"
	"iter"
	"strconv"
	"strings"

	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/transport"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/internal/wire"
)

// The IDs of the operations of the AuthZEN API of the PDP, which the PDP container and the cloud
// PDP both serve.
const (
	opAuthZENMetadata    = "authzen_metadata_handler"
	opAuthZENEvaluation  = "access_evaluation_handler"
	opAuthZENEvaluations = "access_evaluations_handler"
	opAuthZENSubjects    = "search_subject_handler"
	opAuthZENResources   = "search_resource_handler"
	opAuthZENActions     = "search_action_handler"
)

// AuthZENService calls the AuthZEN API of the PDP, the Authorization API 1.0 of the OpenID
// AuthZEN working group: [AuthZENService.Evaluation] asks whether a subject may do an action on a
// resource, [AuthZENService.Evaluations] asks several such questions in one request, the searches
// list the subjects, the resources or the actions that a policy allows, and
// [AuthZENService.Metadata] reads the URLs of the API that the PDP gives. Use it where an
// application already speaks AuthZEN; [Client.Check] and the other decisions of the Client ask the
// same PDP in Permit's own API.
//
// Each method sends its requests to the PDP at the PDP URL, [WithPDPURL], and the PDP container
// and the cloud PDP both serve each route. Each call needs an environment-level API key, the key
// of the environment whose policy the PDP decides on; only Metadata of the cloud PDP needs none. A
// call changes nothing, so it sends its request again as [Client.Check] does.
//
// The PDP decides for the user whose key is the ID of the subject: the properties first_name,
// last_name and email of the subject are those of the user, and its other properties are the
// attributes of the user. The ID of a resource is the key of the resource instance, its property
// tenant is the key of its tenant, and its other properties are its attributes. The SDK sends
// each request as it is given: unlike [Client.Check], it adds no tenant, and [WithDefaultTenant]
// does not apply, so give the tenant of a resource in its property tenant. The PDP decides a
// resource without that property as [WithoutDefaultTenant] says of a resource without a tenant,
// and [AuthZENService.SearchSubjects] finds no subject for it.
//
// The handlers of the AuthZEN API answer an error with a text body, not with JSON: the [Error] of
// such a reply has the text in its Body, and no Detail. A reply that a PDP gives before the
// request reaches them, such as the cloud PDP's to an API key that it does not accept, has the
// body of the PDP's other routes.
type AuthZENService struct {
	client *Client
}

// AuthZENSubject is the subject of a request of the AuthZEN API, the user who acts, and a
// subject that a search of subjects returns.
type AuthZENSubject struct {
	// Type is the type of the subject, such as user.
	Type string `json:"type"`

	// ID is the key of the user, such as alice.
	ID string `json:"id"`

	// Properties are the properties of the subject: first_name, last_name and email set those of
	// the user, and any other key is an attribute of the user, with any JSON value. Nil or empty
	// sends none. A number of a reply is a json.Number.
	Properties map[string]any `json:"properties,omitzero"`
}

// sent returns s as the body of a request holds it: with empty properties left out, as nil ones
// are, rather than sent as {}.
func (s AuthZENSubject) sent() AuthZENSubject {
	s.Properties = nonEmpty(s.Properties)
	return s
}

// zero reports whether s holds nothing, so that a request leaves it out.
func (s AuthZENSubject) zero() bool {
	return s.Type == "" && s.ID == "" && len(s.Properties) == 0
}

// AuthZENSearchSubject is the subject of a search of subjects: the type of the subjects to find.
// It has no ID, as the search finds the subjects. At the time of this release, the PDP container
// and the cloud PDP find users, of the type user, whatever its Type and its Properties hold.
type AuthZENSearchSubject struct {
	// Type is the type of the subjects, such as user.
	Type string `json:"type"`

	// Properties are the properties of the subjects, with any JSON values. Nil or empty sends
	// none.
	Properties map[string]any `json:"properties,omitzero"`
}

// AuthZENResource is the resource of a request of the AuthZEN API, and a resource that a search
// of resources returns.
type AuthZENResource struct {
	// Type is the key of the resource type, such as document.
	Type string `json:"type"`

	// ID is the key of the resource instance, such as 2026-report, or empty for the resource
	// type: the request leaves it out, and a reply without it or with null gives empty.
	ID string `json:"id,omitzero"`

	// Properties are the properties of the resource: tenant is the key of its tenant, such as
	// tenant-a, and any other key is an attribute, with any JSON value. Nil or empty sends none.
	// A number of a reply is a json.Number.
	Properties map[string]any `json:"properties,omitzero"`
}

// sent returns r as the body of a request holds it, with empty properties left out.
func (r AuthZENResource) sent() AuthZENResource {
	r.Properties = nonEmpty(r.Properties)
	return r
}

// zero reports whether r holds nothing, so that a request leaves it out.
func (r AuthZENResource) zero() bool {
	return r.Type == "" && r.ID == "" && len(r.Properties) == 0
}

// AuthZENAction is the action of a request of the AuthZEN API, and an action that a search of
// actions returns.
type AuthZENAction struct {
	// Name is the key of the action, such as read. An action that a search of actions returns
	// has the name that the PDP gives it, as [AuthZENService.SearchActions] says.
	Name string `json:"name"`

	// Properties are the properties of the action, with any JSON values. Nil or empty sends none.
	// A number of a reply is a json.Number.
	Properties map[string]any `json:"properties,omitzero"`
}

// sent returns a as the body of a request holds it, with empty properties left out.
func (a AuthZENAction) sent() AuthZENAction {
	a.Properties = nonEmpty(a.Properties)
	return a
}

// zero reports whether a holds nothing, so that a request leaves it out.
func (a AuthZENAction) zero() bool {
	return a.Name == "" && len(a.Properties) == 0
}

// AuthZENEvaluationRequest is the request of [AuthZENService.Evaluation]: whether Subject may do
// Action on Resource.
type AuthZENEvaluationRequest struct {
	// Subject is the user who acts. Its ID must not be empty.
	Subject AuthZENSubject `json:"subject"`

	// Resource is the resource, an instance with an ID or a resource type without one. Its Type
	// must not be empty.
	Resource AuthZENResource `json:"resource"`

	// Action is the action. Its Name must not be empty.
	Action AuthZENAction `json:"action"`

	// Context is the context of the request, which the PDP passes to the policy: any JSON
	// values, which reach the PDP as they are. Nil or empty sends none.
	Context map[string]any `json:"context,omitzero"`
}

// sent returns r as the body of a request holds it, with each empty map left out.
func (r AuthZENEvaluationRequest) sent() AuthZENEvaluationRequest {
	r.Subject, r.Resource, r.Action = r.Subject.sent(), r.Resource.sent(), r.Action.sent()
	r.Context = nonEmpty(r.Context)
	return r
}

// AuthZENEvaluationsRequest is the request of [AuthZENService.Evaluations]: a batch of
// evaluations, each of which asks what an [AuthZENEvaluationRequest] asks. Subject, Resource,
// Action and Context are the defaults of the batch: an evaluation that leaves one out, as its
// zero value, takes the default. A subject, a resource or an action of an evaluation replaces the
// default. At the time of this release, the PDP container and the cloud PDP merge the Context of
// an evaluation over the default: the merged context holds the keys of both, and where both hold
// a key, the value of the evaluation.
type AuthZENEvaluationsRequest struct {
	// Subject is the subject of each evaluation without one, or the zero value for none.
	Subject AuthZENSubject `json:"subject,omitzero"`

	// Resource is the resource of each evaluation without one, or the zero value for none.
	Resource AuthZENResource `json:"resource,omitzero"`

	// Action is the action of each evaluation without one, or the zero value for none.
	Action AuthZENAction `json:"action,omitzero"`

	// Context is the context of the batch, any JSON values, over which the PDP merges the Context
	// of each evaluation. Nil or empty sends none.
	Context map[string]any `json:"context,omitzero"`

	// Evaluations are the evaluations of the batch, at least one. Each has a subject with an ID, a
	// resource with a type and an action with a name, of its own or the default.
	Evaluations []AuthZENEvaluationItem `json:"evaluations"`

	// Options are the options of the batch, any JSON values. AuthZEN defines one,
	// evaluations_semantic, whose values are those of [AuthZENSemantic], such as
	// map[string]any{"evaluations_semantic": AuthZENSemanticDenyOnFirstDeny}. At the time of this
	// release, the PDP container and the cloud PDP read no option, and evaluate every evaluation.
	// Nil or empty sends none.
	Options map[string]any `json:"options,omitzero"`
}

// sent returns r as the body of a request holds it, with each empty map left out, and with it
// each subject, resource and action that holds nothing else.
func (r AuthZENEvaluationsRequest) sent() AuthZENEvaluationsRequest {
	r.Subject, r.Resource, r.Action = r.Subject.sent(), r.Resource.sent(), r.Action.sent()
	r.Context, r.Options = nonEmpty(r.Context), nonEmpty(r.Options)
	items := make([]AuthZENEvaluationItem, len(r.Evaluations))
	for i, item := range r.Evaluations {
		item.Subject, item.Resource = item.Subject.sent(), item.Resource.sent()
		item.Action, item.Context = item.Action.sent(), nonEmpty(item.Context)
		items[i] = item
	}
	r.Evaluations = items
	return r
}

// AuthZENEvaluationItem is an evaluation of an [AuthZENEvaluationsRequest]. A field that is its
// zero value is left out of the request, and the evaluation takes the default of the batch.
type AuthZENEvaluationItem struct {
	// Subject is the subject of the evaluation, or the zero value for the default.
	Subject AuthZENSubject `json:"subject,omitzero"`

	// Resource is the resource of the evaluation, or the zero value for the default.
	Resource AuthZENResource `json:"resource,omitzero"`

	// Action is the action of the evaluation, or the zero value for the default.
	Action AuthZENAction `json:"action,omitzero"`

	// Context is the context of the evaluation, any JSON values, which the PDP merges over the
	// default, or nil or empty for the default alone.
	Context map[string]any `json:"context,omitzero"`
}

// AuthZENSemantic is how a PDP evaluates a batch of evaluations, the value of the option
// evaluations_semantic of an [AuthZENEvaluationsRequest], as AuthZEN defines it. Its constants
// are the values that AuthZEN defines; without the option, a PDP evaluates every evaluation.
type AuthZENSemantic string

// The values of AuthZENSemantic.
const (
	// AuthZENSemanticExecuteAll evaluates every evaluation, and answers with a decision for
	// each.
	AuthZENSemanticExecuteAll AuthZENSemantic = "execute_all"

	// AuthZENSemanticDenyOnFirstDeny stops at the first decision that denies, and answers with
	// the decisions up to it.
	AuthZENSemanticDenyOnFirstDeny AuthZENSemantic = "deny_on_first_deny"

	// AuthZENSemanticPermitOnFirstPermit stops at the first decision that allows, and answers
	// with the decisions up to it.
	AuthZENSemanticPermitOnFirstPermit AuthZENSemantic = "permit_on_first_permit"
)

// AuthZENDecision is the decision of an evaluation of the AuthZEN API.
type AuthZENDecision struct {
	// Decision is true when the PDP allows the request, and false when it denies it.
	Decision bool `json:"decision"`

	// Context is what the PDP adds to the decision, such as why it decided so, or nil when the
	// reply holds none. A number is a json.Number.
	Context map[string]any `json:"context,omitzero"`
}

// AuthZENMetadata is the metadata of the AuthZEN API of a PDP: the URL of the PDP and of each of
// its routes, as the PDP names them. A PDP builds them from the request, and can name a scheme or
// a host other than those of the PDP URL, so the SDK never sends a request to them.
type AuthZENMetadata struct {
	// PolicyDecisionPoint is the URL of the PDP.
	PolicyDecisionPoint string `json:"policy_decision_point"`

	// AccessEvaluationEndpoint is the URL of the route of an evaluation.
	AccessEvaluationEndpoint string `json:"access_evaluation_endpoint"`

	// AccessEvaluationsEndpoint is the URL of the route of a batch of evaluations.
	AccessEvaluationsEndpoint string `json:"access_evaluations_endpoint"`

	// SearchSubjectEndpoint is the URL of the route of a search of subjects.
	SearchSubjectEndpoint string `json:"search_subject_endpoint"`

	// SearchActionEndpoint is the URL of the route of a search of actions.
	SearchActionEndpoint string `json:"search_action_endpoint"`

	// SearchResourceEndpoint is the URL of the route of a search of resources.
	SearchResourceEndpoint string `json:"search_resource_endpoint"`
}

// AuthZENSubjectSearchRequest is the request of [AuthZENService.SearchSubjects]: which subjects
// of the type of Subject may do Action on Resource.
type AuthZENSubjectSearchRequest struct {
	// Subject is the type of the subjects to find.
	Subject AuthZENSearchSubject `json:"subject"`

	// Resource is the resource. Its Type must not be empty. Give its tenant in its property
	// tenant: without it, the PDP finds no subjects.
	Resource AuthZENResource `json:"resource"`

	// Action is the action. Its Name must not be empty.
	Action AuthZENAction `json:"action"`

	// Context is the context of the search, any JSON values. Nil or empty sends none.
	Context map[string]any `json:"context,omitzero"`

	// Page asks for a page of the results, or is nil for the first page.
	Page *AuthZENPageRequest `json:"page,omitzero"`
}

// AuthZENResourceSearchRequest is the request of [AuthZENService.SearchResources]: on which
// resources of the type of Resource Subject may do Action.
type AuthZENResourceSearchRequest struct {
	// Subject is the user who acts. Its ID must not be empty.
	Subject AuthZENSubject `json:"subject"`

	// Resource is the type of the resources to find, without an ID. Its Type must not be empty.
	Resource AuthZENResource `json:"resource"`

	// Action is the action. Its Name must not be empty.
	Action AuthZENAction `json:"action"`

	// Context is the context of the search, any JSON values. Nil or empty sends none.
	Context map[string]any `json:"context,omitzero"`

	// Page asks for a page of the results, or is nil for the first page.
	Page *AuthZENPageRequest `json:"page,omitzero"`
}

// AuthZENActionSearchRequest is the request of [AuthZENService.SearchActions]: which actions
// Subject may do on Resource.
type AuthZENActionSearchRequest struct {
	// Subject is the user who acts. Its ID must not be empty.
	Subject AuthZENSubject `json:"subject"`

	// Resource is the resource, an instance with an ID or a resource type without one. Its Type
	// must not be empty.
	Resource AuthZENResource `json:"resource"`

	// Context is the context of the search, any JSON values. Nil or empty sends none.
	Context map[string]any `json:"context,omitzero"`

	// Page asks for a page of the results, or is nil for the first page.
	Page *AuthZENPageRequest `json:"page,omitzero"`
}

// AuthZENPageRequest asks for a page of the results of a search of the AuthZEN API. The SDK sends
// it under the names of the PDP's schema, page.next_token and page.size. At the time of this
// release, the PDP container and the cloud PDP read neither: each answers a search with every
// result on one page, without a next token, whatever the Size.
type AuthZENPageRequest struct {
	// NextToken is the NextToken of the page before the one to read, or empty for the first
	// page.
	NextToken string `json:"next_token,omitzero"`

	// Size is the number of results to give on a page, or 0 to leave it to the PDP.
	Size int `json:"size,omitzero"`
}

// AuthZENPage is a page of the results of a search of the AuthZEN API.
type AuthZENPage[T any] struct {
	// Results are the results of the page, in the order of the reply. The list is empty, not
	// nil, when the page holds none.
	Results []T

	// NextToken names the next page, which a request whose Page has it as its NextToken reads,
	// or is empty when this page is the last one.
	NextToken string

	// Context is what the PDP adds to the results, or nil when the reply holds none. A number is
	// a json.Number.
	Context map[string]any
}

// Metadata returns the metadata of the AuthZEN API of the PDP: the URL of the PDP and of each
// route of the API, as the PDP names them, which this service's methods do not read: they send
// each request to its route under the PDP URL.
//
// Metadata sends one request, GET /.well-known/authzen-configuration, to the PDP at the PDP URL,
// [WithPDPURL]: the PDP container and the cloud PDP both serve it. The PDP container needs an
// environment-level API key for it, and the cloud PDP needs none, so its reply does not show that
// the cloud PDP accepts the client's key. The call changes nothing, so it sends its request again
// as [Client.Check] does.
//
// Metadata returns every failure as an error, and never metadata with it:
//
//   - a reply with an error status, such as 401, or 429 after the retries: an [Error] with the
//     status and the body of the reply;
//   - a reply in 200-299 that is not a JSON object of the metadata: an Error that names the JSON
//     object;
//   - a request that got no reply, such as one whose connection was refused: an Error whose Err
//     wraps the cause, such as a *url.Error.
func (s *AuthZENService) Metadata(ctx context.Context) (*AuthZENMetadata, error) {
	return do[AuthZENMetadata](ctx, s.client, request{op: opAuthZENMetadata, target: pdpTarget})
}

// Evaluation asks the PDP whether the subject of r may do the action of r on the resource of r,
// as [Client.Check] does in Permit's own API, and returns its decision, with what the PDP adds to
// it in its context. A resource with an ID is decided as that instance, and one without as its
// type.
//
// Evaluation sends one request, POST /access/v1/evaluation, to the PDP at the PDP URL,
// [WithPDPURL]: the PDP container and the cloud PDP both serve it. It needs an environment-level
// API key. The call changes nothing, so it sends its request again as Check does.
//
// Evaluation returns every failure as an error, and never a decision with it:
//
//   - a subject without an ID, a resource without a type or an action without a name: an error
//     that matches [ErrInvalidConfig], and no request;
//   - a reply with an error status, such as 400 or 401, or 429 after the retries: an [Error]
//     with the status and the body of the reply;
//   - a reply in 200-299 that is not a JSON object with one key decision, spelled so, whose value
//     is true or false, and a context, when present, that is a JSON object or null: an Error that
//     matches [ErrMalformedDecision];
//   - a request that got no reply, such as one whose connection was refused: an Error whose Err
//     wraps the cause, such as a *url.Error.
func (s *AuthZENService) Evaluation(ctx context.Context, r AuthZENEvaluationRequest,
) (*AuthZENDecision, error) {
	body := r.sent()
	if err := evaluationError("AuthZEN.Evaluation: ", body.Subject, body.Resource,
		body.Action); err != nil {
		return nil, err
	}
	op, reply, err := s.client.exchange(ctx, request{
		op: opAuthZENEvaluation, target: pdpTarget, body: body,
	}, true)
	if err != nil {
		return nil, err
	}
	decision, ok := authzenDecisionOf(reply.Body)
	if !ok {
		return nil, opCall(op).malformedDecision(reply.Status, "the reply is not a JSON object "+
			"with one key decision whose value is true or false, and a context that is a JSON "+
			"object or null")
	}
	return &decision, nil
}

// Evaluations asks the PDP for the decision of each evaluation of r, in one request, and returns
// the decisions in the order of the evaluations. An evaluation without a subject, a resource, an
// action or a context of its own takes the default of r, as [AuthZENEvaluationsRequest] says.
//
// With the semantic execute_all of AuthZEN, as without options, the reply holds a decision for
// each evaluation. With deny_on_first_deny or permit_on_first_permit, a PDP may stop at the first
// decision that denies or allows, and the reply holds the decisions up to it: at least one, and
// at most one for each evaluation. A reply with fewer decisions than evaluations ends with the
// decision that stopped the batch, false with deny_on_first_deny and true with
// permit_on_first_permit; one that ends otherwise is an [Error] that matches
// [ErrMalformedDecision]. At the time of this release, the PDP container and the cloud PDP read
// no option, and answer with a decision for each evaluation.
//
// Evaluations sends one request, POST /access/v1/evaluations, to the PDP at the PDP URL,
// [WithPDPURL]: the PDP container and the cloud PDP both serve it. It needs an environment-level
// API key. The call changes nothing, so it sends its request again as [Client.Check] does.
//
// Evaluations returns the errors that [AuthZENService.Evaluation] returns, naming the evaluation,
// such as evaluations[2].subject, whose subject, of its own or the default, has no ID, whose
// resource has no type or whose action has no name; and an error that matches
// [ErrInvalidConfig] for no evaluations, as the PDP rejects a request without one. A reply that
// does not hold, in a JSON object with one key evaluations, a list of decisions as Evaluation
// reads one, of the number above, is an [Error] that matches [ErrMalformedDecision].
func (s *AuthZENService) Evaluations(ctx context.Context, r AuthZENEvaluationsRequest,
) ([]AuthZENDecision, error) {
	body := r.sent()
	if len(body.Evaluations) == 0 {
		return nil, &configError{
			setting: "AuthZEN.Evaluations: evaluations", rule: validate.AuthZENEvaluationsEmpty,
		}
	}
	for i, item := range body.Evaluations {
		subject, resource, action := item.Subject, item.Resource, item.Action
		if subject.zero() {
			subject = body.Subject
		}
		if resource.zero() {
			resource = body.Resource
		}
		if action.zero() {
			action = body.Action
		}
		at := "AuthZEN.Evaluations: evaluations[" + strconv.Itoa(i) + "]."
		if err := evaluationError(at, subject, resource, action); err != nil {
			return nil, err
		}
	}
	op, reply, err := s.client.exchange(ctx, request{
		op: opAuthZENEvaluations, target: pdpTarget, body: body,
	}, true)
	if err != nil {
		return nil, err
	}
	return readAuthZENDecisions(op, reply, len(body.Evaluations), semanticOf(body.Options))
}

// SearchSubjects asks the PDP for the subjects of the type of the subject of r that may do the
// action of r on the resource of r, and returns a page of them. The page of r picks the page:
// nil asks for the first, and the NextToken of a page asks for the page after it.
// [AuthZENService.SearchSubjectsAll] reads every page.
//
// At the time of this release, the PDP container and the cloud PDP find users only, whatever the
// type of the subject of r, and find none for a resource without the property tenant. The PDP
// container finds the users whom a role allows, and a user whom only an attribute-based rule
// allows only when the Context of r holds the key enable_abac_authorized_users with the value
// true. Permit leaves the key off by default, as it makes the PDP do much more work. The cloud PDP
// does not evaluate attribute-based rules, and never finds such a user.
//
// SearchSubjects sends one request, POST /access/v1/search/subject, to the PDP at the PDP URL,
// [WithPDPURL]: the PDP container and the cloud PDP both serve it. It needs an environment-level
// API key. The call changes nothing, so it sends its request again as [Client.Check] does.
//
// SearchSubjects returns every failure as an error, and never a page with it:
//
//   - a resource without a type or an action without a name: an error that matches
//     [ErrInvalidConfig], and no request;
//   - a reply with an error status, such as 400 or 401, or 429 after the retries: an [Error]
//     with the status and the body of the reply;
//   - a reply in 200-299 that is not a JSON object with one key results whose value is a list of
//     subjects, each a JSON object with one key type and one key id whose values are strings, and
//     a page and a context, when present, that are each a JSON object or null: an Error that
//     matches [ErrMalformedDecision];
//   - a request that got no reply, such as one whose connection was refused: an Error whose Err
//     wraps the cause, such as a *url.Error.
func (s *AuthZENService) SearchSubjects(ctx context.Context, r AuthZENSubjectSearchRequest,
) (*AuthZENPage[AuthZENSubject], error) {
	return searchPage[AuthZENSubject](ctx, s.client, r.search("AuthZEN.SearchSubjects: "))
}

// SearchSubjectsAll returns an iterator over the subjects of every page of the search of r, from
// the page of r on, as [AuthZENService.SearchSubjects] reads each, with an environment-level API
// key. The iterator sends the NextToken of each page in the request of the next one, and stops
// after a page without one.
// It asks for the next page only when the loop wants a subject past the last one of a page, so
// a loop that stops early sends no other request, and each loop over the iterator reads the
// pages again.
//
// Each page is a call under ctx, with its own timeout, retries and Debug lines. The iterator
// yields the error of a call that fails once, with the zero AuthZENSubject, and stops, and so it
// does with an [Error] that matches [ErrMalformedDecision] for a page whose NextToken the loop
// sent already, as the pages would repeat. It yields the errors of SearchSubjects for an r that
// is not valid, before any request.
func (s *AuthZENService) SearchSubjectsAll(ctx context.Context, r AuthZENSubjectSearchRequest,
) iter.Seq2[AuthZENSubject, error] {
	return searchAll[AuthZENSubject](ctx, s.client, r.search("AuthZEN.SearchSubjectsAll: "))
}

// SearchResources asks the PDP for the resources of the type of the resource of r on which the
// subject of r may do the action of r, and returns a page of them, each with its ID and its
// properties. The page of r picks the page, as it does for [AuthZENService.SearchSubjects], and
// [AuthZENService.SearchResourcesAll] reads every page.
//
// At the time of this release, the PDP container and the cloud PDP do not read the action of r.
// Each answers from the roles of the subject on the instances of the type: with every instance
// on which the subject has a role, whatever that role grants, and with none for a role of the
// subject in a tenant. So a result is not a decision: ask [AuthZENService.Evaluation] or
// [AuthZENService.Evaluations] whether the subject may do the action on it. Leave the property
// tenant out of the resource of a search that the PDP container answers: with it, the container
// does not find what the cloud PDP finds.
//
// SearchResources sends one request, POST /access/v1/search/resource, to the PDP at the PDP URL,
// [WithPDPURL]: the PDP container and the cloud PDP both serve it. It needs an environment-level
// API key. The call changes nothing, so it sends its request again as [Client.Check] does.
//
// SearchResources returns the errors that SearchSubjects returns, and also an error that matches
// [ErrInvalidConfig] for a subject without an ID. Each result of the reply is a JSON object with
// one key type whose value is a string, and an id that is a string or null.
func (s *AuthZENService) SearchResources(ctx context.Context, r AuthZENResourceSearchRequest,
) (*AuthZENPage[AuthZENResource], error) {
	return searchPage[AuthZENResource](ctx, s.client, r.search("AuthZEN.SearchResources: "))
}

// SearchResourcesAll returns an iterator over the resources of every page of the search of r,
// from the page of r on, as [AuthZENService.SearchResources] reads each, with an
// environment-level API key. It follows the NextToken of each page, and yields its errors, as
// [AuthZENService.SearchSubjectsAll] does.
func (s *AuthZENService) SearchResourcesAll(ctx context.Context, r AuthZENResourceSearchRequest,
) iter.Seq2[AuthZENResource, error] {
	return searchAll[AuthZENResource](ctx, s.client,
		r.search("AuthZEN.SearchResourcesAll: "))
}

// SearchActions asks the PDP for the actions that the subject of r may do on the resource of r,
// and returns a page of them. The page of r picks the page, as it does for
// [AuthZENService.SearchSubjects], and [AuthZENService.SearchActionsAll] reads every page.
//
// At the time of this release, the PDP container and the cloud PDP name each action of the reply
// as a permission, <type>:<action>, such as document:read, as the Permissions of an
// [ObjectPermissions] hold it, and SearchActions returns each name as the reply holds it: the
// text after the colon is the key of the action, the Name that an evaluation takes. Each answers
// from the roles of the subject on the instances of the type, or on the instance of the ID when
// the resource has one, and with nothing of what a role of the subject in a tenant grants. Leave
// the property tenant out of the resource of a search that the PDP container answers: with it, the
// container does not find what the cloud PDP finds.
//
// SearchActions sends one request, POST /access/v1/search/action, to the PDP at the PDP URL,
// [WithPDPURL]: the PDP container and the cloud PDP both serve it. It needs an environment-level
// API key. The call changes nothing, so it sends its request again as [Client.Check] does.
//
// SearchActions returns the errors that SearchSubjects returns, with an error that matches
// [ErrInvalidConfig] for a subject without an ID or a resource without a type. Each result of the
// reply is a JSON object with one key name whose value is a string.
func (s *AuthZENService) SearchActions(ctx context.Context, r AuthZENActionSearchRequest,
) (*AuthZENPage[AuthZENAction], error) {
	return searchPage[AuthZENAction](ctx, s.client, r.search("AuthZEN.SearchActions: "))
}

// SearchActionsAll returns an iterator over the actions of every page of the search of r, from
// the page of r on, as [AuthZENService.SearchActions] reads each, with an environment-level API
// key. It follows the NextToken of each page, and yields its errors, as
// [AuthZENService.SearchSubjectsAll] does.
func (s *AuthZENService) SearchActionsAll(ctx context.Context, r AuthZENActionSearchRequest,
) iter.Seq2[AuthZENAction, error] {
	return searchAll[AuthZENAction](ctx, s.client, r.search("AuthZEN.SearchActionsAll: "))
}

// evaluationError returns the error of the subject, the resource and the action of an
// evaluation, under the settings that start with at, such as AuthZEN.Evaluation: subject, when
// the subject has no ID, the resource no type or the action no name; or nil.
func evaluationError(at string, subject AuthZENSubject, resource AuthZENResource,
	action AuthZENAction,
) error {
	if err := subjectError(at, subject); err != nil {
		return err
	}
	if err := zenResourceError(at, resource); err != nil {
		return err
	}
	return actionError(at, action)
}

// subjectError returns the error of subject, of the setting at+subject, when it has no ID, as the
// PDP decides for the user whose key is the ID; or nil.
func subjectError(at string, subject AuthZENSubject) error {
	if subject.ID == "" {
		return &configError{setting: at + "subject", rule: validate.AuthZENSubjectIDEmpty}
	}
	return nil
}

// zenResourceError returns the error of resource, of the setting at+resource, when it has no type,
// as no PDP decides on a resource without one; or nil.
func zenResourceError(at string, resource AuthZENResource) error {
	if resource.Type == "" {
		return &configError{setting: at + "resource", rule: validate.DecisionResourceTypeEmpty}
	}
	return nil
}

// actionError returns the error of action, of the setting at+action, when it has no name; or nil.
func actionError(at string, action AuthZENAction) error {
	if action.Name == "" {
		return &configError{setting: at + "action", rule: validate.AuthZENActionNameEmpty}
	}
	return nil
}

// search returns the search of r, whose errors name settings that start with at.
func (r AuthZENSubjectSearchRequest) search(at string) authzenSearch {
	r.Subject.Properties = nonEmpty(r.Subject.Properties)
	r.Resource, r.Action, r.Context = r.Resource.sent(), r.Action.sent(), nonEmpty(r.Context)
	invalid := zenResourceError(at, r.Resource)
	if invalid == nil {
		invalid = actionError(at, r.Action)
	}
	return authzenSearch{
		op: opAuthZENSubjects, invalid: invalid, required: []string{"type", "id"},
		first: firstPage(r.Page),
		body: func(page AuthZENPageRequest) any {
			sent := r
			sent.Page = sentPage(page)
			return sent
		},
	}
}

// search returns the search of r, whose errors name settings that start with at.
func (r AuthZENResourceSearchRequest) search(at string) authzenSearch {
	r.Subject, r.Resource, r.Action = r.Subject.sent(), r.Resource.sent(), r.Action.sent()
	r.Context = nonEmpty(r.Context)
	return authzenSearch{
		op: opAuthZENResources, invalid: evaluationError(at, r.Subject, r.Resource, r.Action),
		required: []string{"type"},
		first:    firstPage(r.Page),
		body: func(page AuthZENPageRequest) any {
			sent := r
			sent.Page = sentPage(page)
			return sent
		},
	}
}

// search returns the search of r, whose errors name settings that start with at.
func (r AuthZENActionSearchRequest) search(at string) authzenSearch {
	r.Subject, r.Resource, r.Context = r.Subject.sent(), r.Resource.sent(), nonEmpty(r.Context)
	invalid := subjectError(at, r.Subject)
	if invalid == nil {
		invalid = zenResourceError(at, r.Resource)
	}
	return authzenSearch{
		op: opAuthZENActions, invalid: invalid, required: []string{"name"},
		first: firstPage(r.Page),
		body: func(page AuthZENPageRequest) any {
			sent := r
			sent.Page = sentPage(page)
			return sent
		},
	}
}

// authzenSearch is a search of the AuthZEN API: its operation, the error of its request when the
// request is not valid, the page that the request asks for, the body of the request of a page,
// and the keys whose values each result of a reply holds as strings. Loops over one iterator of
// searchAll call body at the same time, so body writes to no variable that it shares.
type authzenSearch struct {
	op       string
	invalid  error
	first    AuthZENPageRequest
	body     func(page AuthZENPageRequest) any
	required []string
}

// firstPage returns the page that page asks for, the zero AuthZENPageRequest, the first, for nil.
func firstPage(page *AuthZENPageRequest) AuthZENPageRequest {
	if page == nil {
		return AuthZENPageRequest{}
	}
	return *page
}

// sentPage returns page as the body of a request holds it: nil, left out, for the first page.
func sentPage(page AuthZENPageRequest) *AuthZENPageRequest {
	if page == (AuthZENPageRequest{}) {
		return nil
	}
	return &page
}

// searchPage returns the page of s that its request asks for, or the error of s when its request
// is not valid, before any request.
func searchPage[T any](ctx context.Context, c *Client, s authzenSearch) (*AuthZENPage[T], error) {
	if s.invalid != nil {
		return nil, s.invalid
	}
	got, _, _, err := readSearchPage[T](ctx, c, s, s.first)
	if err != nil {
		return nil, err
	}
	return got, nil
}

// readSearchPage sends the request of the page of s that page asks for, and returns the page that
// its reply holds, with the operation and the status of the reply.
func readSearchPage[T any](ctx context.Context, c *Client, s authzenSearch,
	page AuthZENPageRequest,
) (*AuthZENPage[T], rest.Op, int, error) {
	op, reply, err := c.exchange(ctx, request{op: s.op, target: pdpTarget, body: s.body(page)},
		true)
	if err != nil {
		return nil, op, 0, err
	}
	got, err := readAuthZENPage[T](op, reply, s.required)
	return got, op, reply.Status, err
}

// searchAll returns an iterator over the results of every page of s, from the page that its
// request asks for on: it sends the NextToken of each page in the request of the next one, and
// stops after a page without one. It yields the error of s when its request is not valid, the
// error of a page that fails, and an Error that matches ErrMalformedDecision for a NextToken that
// the loop sent already, each once, with the zero T, and stops.
func searchAll[T any](ctx context.Context, c *Client, s authzenSearch) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var zero T
		if s.invalid != nil {
			yield(zero, s.invalid)
			return
		}
		page := s.first
		sent := map[string]bool{}
		for {
			sent[page.NextToken] = true
			got, op, status, err := readSearchPage[T](ctx, c, s, page)
			if err != nil {
				yield(zero, err)
				return
			}
			for _, item := range got.Results {
				if !yield(item, nil) {
					return
				}
			}
			if got.NextToken == "" {
				return
			}
			if sent[got.NextToken] {
				yield(zero, opCall(op).malformedDecision(status, "the next_token of the reply "+
					"is one that the loop sent already, so its pages repeat"))
				return
			}
			page.NextToken = got.NextToken
		}
	}
}

// The keys of the replies of the AuthZEN API that the SDK checks, and the key of the option of
// the semantic of a batch of evaluations.
const (
	decisionKey    = "decision"
	evaluationsKey = "evaluations"
	resultsKey     = "results"
	semanticKey    = "evaluations_semantic"
)

// semanticOf returns the semantic that options, the options of a batch of evaluations, give, as
// an AuthZENSemantic or as a string, or empty when they give none.
func semanticOf(options map[string]any) AuthZENSemantic {
	switch semantic := options[semanticKey].(type) {
	case AuthZENSemantic:
		return semantic
	case string:
		return AuthZENSemantic(semantic)
	default:
		return ""
	}
}

// authzenDecisionOf returns the decision that data, a JSON object of a reply of the AuthZEN API,
// holds, and false when data is not a JSON object with one key decision, as fieldOf reads it,
// whose value is true or false, or does not decode into an AuthZENDecision, as when its context
// is not a JSON object or null. Fields other than decision and context are ignored.
func authzenDecisionOf(data []byte) (AuthZENDecision, bool) {
	members, ok := membersOf(data)
	if !ok {
		return AuthZENDecision{}, false
	}
	value, ok := fieldOf(members, decisionKey)
	_, isBool := boolOf(value)
	var d AuthZENDecision
	if !ok || !isBool || wire.Decode(data, &d) != nil {
		return AuthZENDecision{}, false
	}
	return d, true
}

// readAuthZENDecisions returns the decisions that reply, the reply in 200-299 to a batch of n
// evaluations of op with semantic, holds, in order: a JSON object whose one key evaluations, as
// fieldOf reads it, is a list of decisions, each as authzenDecisionOf reads it, one for each
// evaluation, whatever its decisions, or with deny_on_first_deny or permit_on_first_permit from
// one to n, of which a list of fewer than n ends with the decision that stops the batch, false
// with deny_on_first_deny and true with permit_on_first_permit. Any other reply is an Error that
// matches ErrMalformedDecision, whose message holds nothing of the body.
func readAuthZENDecisions(op rest.Op, reply transport.Reply, n int, semantic AuthZENSemantic,
) ([]AuthZENDecision, error) {
	failed := opCall(op)
	members, ok := membersOf(reply.Body)
	var items []json.RawMessage
	if ok {
		var list json.RawMessage
		list, ok = fieldOf(members, evaluationsKey)
		ok = ok && firstByte(list) == '[' && wire.Decode(list, &items) == nil
	}
	if !ok {
		return nil, failed.malformedDecision(reply.Status, "the reply is not a JSON object "+
			"with one key evaluations whose value is a list of decisions")
	}
	fewest := n
	if semantic == AuthZENSemanticDenyOnFirstDeny ||
		semantic == AuthZENSemanticPermitOnFirstPermit {
		fewest = 1
	}
	if len(items) < fewest || len(items) > n {
		return nil, failed.malformedDecision(reply.Status, "the number of decisions in the "+
			"reply, "+strconv.Itoa(len(items))+", is not that of the evaluations, "+
			strconv.Itoa(n))
	}
	decisions := make([]AuthZENDecision, len(items))
	for i, item := range items {
		if decisions[i], ok = authzenDecisionOf(item); !ok {
			return nil, failed.malformedDecision(reply.Status, "decision "+strconv.Itoa(i+1)+
				" of the reply is not a JSON object with one key decision whose value is true "+
				"or false, and a context that is a JSON object or null")
		}
	}
	if len(decisions) < n &&
		decisions[len(decisions)-1].Decision != (semantic == AuthZENSemanticPermitOnFirstPermit) {
		return nil, failed.malformedDecision(reply.Status, "the number of decisions in the "+
			"reply, "+strconv.Itoa(len(decisions))+", is less than that of the evaluations, "+
			strconv.Itoa(n)+", and its last decision is not the one that stops a batch of "+
			string(semantic))
	}
	return decisions, nil
}

// readAuthZENPage returns the page that reply, the reply in 200-299 to a search of op, holds: a
// JSON object whose one key results, as fieldOf reads it, is a list of JSON objects that each
// hold a string under each of required, each key as fieldOf reads it, and whose page, when
// present, is a JSON object or null whose next_token is a string or null, and whose context is a
// JSON object or null. Any other reply is an Error that matches ErrMalformedDecision.
func readAuthZENPage[T any](op rest.Op, reply transport.Reply, required []string,
) (*AuthZENPage[T], error) {
	failed := opCall(op)
	members, ok := membersOf(reply.Body)
	var results json.RawMessage
	if ok {
		results, ok = fieldOf(members, resultsKey)
	}
	var items []json.RawMessage
	if !ok || !isListOf(results, '{') || wire.Decode(results, &items) != nil {
		return nil, failed.malformedDecision(reply.Status, "the reply is not a JSON object "+
			"with one key results whose value is a list of JSON objects")
	}
	for i, item := range items {
		if !holdsStrings(item, required) {
			return nil, failed.malformedDecision(reply.Status, "result "+strconv.Itoa(i+1)+
				" of the reply does not hold a string under each of the keys "+
				strings.Join(required, ", "))
		}
	}
	var body struct {
		Results []T `json:"results"`
		Page    *struct {
			NextToken *string `json:"next_token"`
		} `json:"page"`
		Context map[string]any `json:"context"`
	}
	if wire.Decode(reply.Body, &body) != nil {
		return nil, failed.malformedDecision(reply.Status, "the results, the page or the "+
			"context of the reply do not decode: the page is a JSON object whose next_token is "+
			"a string or null, and the context a JSON object")
	}
	page := &AuthZENPage[T]{Results: body.Results, Context: body.Context}
	if body.Page != nil && body.Page.NextToken != nil {
		page.NextToken = *body.Page.NextToken
	}
	return page, nil
}

// holdsStrings reports whether item is a JSON object with one key of each of keys, as fieldOf
// reads it, whose value is a string.
func holdsStrings(item json.RawMessage, keys []string) bool {
	members, ok := membersOf(item)
	if !ok {
		return false
	}
	for _, key := range keys {
		value, ok := fieldOf(members, key)
		if !ok || firstByte(value) != '"' {
			return false
		}
	}
	return true
}

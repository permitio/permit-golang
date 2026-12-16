package fake

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// authzenBase is the base URL of the PDP in the metadata of the AuthZEN API of the fake PDP: that
// of a PDP container at its default port.
const authzenBase = "http://localhost:7766"

// zenEntity is a subject or a resource of a request of the AuthZEN API: its type, its ID and its
// properties, of which the property tenant is the tenant of a resource.
type zenEntity struct {
	Type       string `json:"type"`
	ID         string `json:"id"`
	Properties object `json:"properties"`
}

// resource returns e, a resource, as a check names it.
func (e *zenEntity) resource() pdpResource {
	return pdpResource{Type: e.Type, Key: e.ID, Tenant: text(e.Properties, "tenant")}
}

// zenEvaluation is an evaluation of the AuthZEN API: whether its subject, a user by the ID, may
// do its action on its resource. A search has the same fields, of which it leaves one out.
type zenEvaluation struct {
	Subject  *zenEntity `json:"subject"`
	Resource *zenEntity `json:"resource"`
	Action   *struct {
		Name string `json:"name"`
	} `json:"action"`
}

// decidesZen returns the decision of e in the environment of s on a PDP of kind kind, as a check of
// the subject's ID, the action's name and the resource decides. The caller holds f.mu.
func (f *Fake) decidesZen(kind PDPKind, s scope, e zenEvaluation) bool {
	return f.decides(kind, s, e.Subject.ID, e.Action.Name, e.Resource.resource())
}

// authzenMetadata answers GET /.well-known/authzen-configuration: the URL of the PDP and of each
// route of its AuthZEN API, under authzenBase.
func (f *Fake) authzenMetadata(_ PDPKind, _ scope, _ []byte, _ url.Values) (int, any) {
	return http.StatusOK, object{
		"policy_decision_point":       authzenBase,
		"access_evaluation_endpoint":  authzenBase + "/access/v1/evaluation",
		"access_evaluations_endpoint": authzenBase + "/access/v1/evaluations",
		"search_subject_endpoint":     authzenBase + "/access/v1/search/subject",
		"search_resource_endpoint":    authzenBase + "/access/v1/search/resource",
		"search_action_endpoint":      authzenBase + "/access/v1/search/action",
	}
}

// authzenEvaluation answers POST /access/v1/evaluation: the decision of the evaluation, as a
// check decides it, with the tenant of the resource's property tenant.
func (f *Fake) authzenEvaluation(kind PDPKind, s scope, body []byte, _ url.Values) (int, any) {
	var e zenEvaluation
	if !f.decode(body, &e) {
		return http.StatusUnprocessableEntity, badBody
	}
	return http.StatusOK, object{"decision": f.decidesZen(kind, s, e)}
}

// authzenEvaluations answers POST /access/v1/evaluations: the decision of each evaluation of the
// list evaluations, in order, whose subject, resource and action default to those of the request.
// It answers 400, as the PDP container does, for a request without evaluations, and for an
// evaluation without a subject, a resource or an action. It evaluates every evaluation, whatever
// the options, as the PDP container does.
func (f *Fake) authzenEvaluations(kind PDPKind, s scope, body []byte, _ url.Values) (int, any) {
	var request struct {
		zenEvaluation
		Evaluations []zenEvaluation `json:"evaluations"`
	}
	if !f.decode(body, &request) {
		return http.StatusUnprocessableEntity, badBody
	}
	if len(request.Evaluations) == 0 {
		return http.StatusBadRequest, pdpError("No evaluations provided")
	}
	decisions := make([]object, len(request.Evaluations))
	for i, e := range request.Evaluations {
		e.Subject = cmp.Or(e.Subject, request.Subject)
		e.Resource = cmp.Or(e.Resource, request.Resource)
		e.Action = cmp.Or(e.Action, request.Action)
		if e.Subject == nil || e.Resource == nil || e.Action == nil {
			return http.StatusBadRequest, pdpError("evaluations[" + strconv.Itoa(i) + "] has " +
				"no subject, resource or action")
		}
		decisions[i] = object{"decision": f.decidesZen(kind, s, e)}
	}
	return http.StatusOK, object{"evaluations": decisions}
}

// authzenSubjects answers POST /access/v1/search/subject: each user, once, in the order of the
// first of its role assignments, with a role assignment in the resource's tenant that allows the
// action on the resource, as authorizedUsers finds them, on one page without a next page. For a
// resource without the property tenant it finds no user on either PDP, though the cloud PDP
// decides a check of such a resource in the tenant default, as decides says: this is the fake's
// own rule, as the scenarios of tools/e2e send no such search to the cloud PDP.
func (f *Fake) authzenSubjects(_ PDPKind, s scope, body []byte, _ url.Values) (int, any) {
	var request zenEvaluation
	if !f.decode(body, &request) {
		return http.StatusUnprocessableEntity, badBody
	}
	r := request.Resource.resource()
	results := []object{}
	var users []string
	for _, a := range f.assignments(s) {
		if a.tenant == r.Tenant && a.grants(request.Action.Name, r) &&
			!slices.Contains(users, a.user) {
			users = append(users, a.user)
			results = append(results, object{"type": "user", "id": a.user})
		}
	}
	return http.StatusOK, object{"results": results, "page": object{}}
}

// authzenResources answers POST /access/v1/search/resource: each instance of the resource's type,
// once, on which the subject has a resource role, whatever the action of the request, as both
// PDPs answer at the time of this release, in the order of the first of its role assignments, in
// the tenant of the resource's property tenant when it has one, on one page without a next page.
// A role in a tenant finds no instance, as both PDPs find the instances of the resource roles
// only.
func (f *Fake) authzenResources(_ PDPKind, s scope, body []byte, _ url.Values) (int, any) {
	var request zenEvaluation
	if !f.decode(body, &request) {
		return http.StatusUnprocessableEntity, badBody
	}
	tenant := text(request.Resource.Properties, "tenant")
	results := []object{}
	var instances []string
	for _, a := range f.assignments(s) {
		resourceType, key, onInstance := strings.Cut(a.instance, ":")
		switch {
		case !onInstance, a.user != request.Subject.ID, resourceType != request.Resource.Type,
			tenant != "" && a.tenant != tenant, slices.Contains(instances, a.instance):
			continue
		}
		instances = append(instances, a.instance)
		results = append(results, object{"type": resourceType, "id": key})
	}
	return http.StatusOK, object{"results": results, "page": object{}}
}

// authzenActions answers POST /access/v1/search/action: each permission of the resource's type,
// once and sorted, as both PDPs sort them, that a resource role of the subject on an instance of
// the type grants, in the tenant of the resource's property tenant when it has one, and on the
// resource when the resource has an ID, as the cloud PDP filters them, each named <type>:<action>,
// as both PDPs name them, on one page without a next page. A role in a tenant grants no action, as
// both PDPs list the searched type only.
func (f *Fake) authzenActions(_ PDPKind, s scope, body []byte, _ url.Values) (int, any) {
	var request zenEvaluation
	if !f.decode(body, &request) {
		return http.StatusUnprocessableEntity, badBody
	}
	r := request.Resource.resource()
	var names []string
	for _, a := range f.assignments(s) {
		resourceType, _, _ := strings.Cut(a.instance, ":")
		switch {
		case a.user != request.Subject.ID, resourceType != r.Type,
			r.Tenant != "" && a.tenant != r.Tenant, r.Key != "" && a.instance != r.Type+":"+r.Key:
			continue
		}
		for _, p := range a.permissions {
			if strings.HasPrefix(p, r.Type+":") && !slices.Contains(names, p) {
				names = append(names, p)
			}
		}
	}
	slices.Sort(names)
	results := []object{}
	for _, name := range names {
		results = append(results, object{"name": name})
	}
	return http.StatusOK, object{"results": results, "page": object{}}
}

package enforcement

import (
	"bytes"
	"encoding/json"
	"github.com/permitio/permit-golang/pkg/errors"
	"go.uber.org/zap"
	"io"
	"net/http"
)

// Deprecated: use a string instead, the Action of permit.CheckRequest of v2. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-9.
type Action string

// Deprecated: not exposed in v2, whose permit.Client.Check returns the decision as a bool and
// permit.Client.BulkCheck as a []bool. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-10.
type CheckResponse struct {
	Allow  bool                   `json:"allow"`
	Query  map[string]interface{} `json:"query"`
	Debug  map[string]interface{} `json:"debug"`
	Result bool                   `json:"result"`
}

// Deprecated: use a permit.CheckRequest struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-9.
type CheckRequest struct {
	User     User              `json:"user"`
	Action   Action            `json:"action"`
	Resource Resource          `json:"resource"`
	Context  map[string]string `json:"context,omitempty"`
}

// Deprecated: use a permit.CheckRequest struct literal of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-9.
func NewCheckRequest(user User, action Action, resource Resource, context map[string]string) *CheckRequest {
	return &CheckRequest{
		User:     user,
		Action:   action,
		Resource: resource,
		Context:  context,
	}
}

func newJsonCheckRequest(opaUrl string, user User, action Action, resource Resource, context map[string]string) ([]byte, error) {
	checkReq := NewCheckRequest(user, action, withKeyFromID(resource), context)
	var genericCheckReq interface{} = checkReq
	if opaUrl != "" {
		genericCheckReq = &struct {
			Input *CheckRequest `json:"input"`
		}{checkReq}
	}
	jsonCheckReq, err := json.Marshal(genericCheckReq)
	if err != nil {
		return nil, err
	}
	return jsonCheckReq, nil
}

func (e *PermitEnforcer) getCheckEndpoint() string {
	return e.getEndpointByPolicyPackage(mainPolicyPackage)
}

func (e *PermitEnforcer) parseResponse(res *http.Response) (*CheckResponse, error) {
	var result CheckResponse
	err := errors.HttpErrorHandle(nil, res)
	if err != nil {
		e.logErrorResponse("Permit.Check()", err)
		return nil, err
	}

	bodyBytes, err := io.ReadAll(res.Body)
	if err != nil {
		permitError := errors.NewPermitUnexpectedError(err, nil)
		e.logger.Error("error reading Permit.Check() response from PDP", zap.Error(permitError))
		return nil, permitError
	}

	if e.config.GetOpaUrl() != "" {
		opaStruct := &struct {
			Result *CheckResponse `json:"result"`
		}{&result}

		if err := json.Unmarshal(bodyBytes, opaStruct); err != nil {
			permitError := errors.NewPermitUnexpectedError(err, nil)
			e.logger.Error("error unmarshalling Permit.Check() response from OPA", zap.Error(permitError))
			return nil, err
		}
	} else {
		if err := json.Unmarshal(bodyBytes, &result); err != nil {
			permitError := errors.NewPermitUnexpectedError(err, nil)
			e.logger.Error("error unmarshalling Permit.Check response from PDP", zap.Error(permitError))
			return nil, permitError
		}
	}

	return &result, nil
}

// Deprecated: use permit.Client.Check of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-1.
func (e *PermitEnforcer) Check(user User, action Action, resource Resource, additionalContext ...map[string]string) (bool, error) {
	reqAuthValue := "Bearer " + e.config.GetToken()

	if additionalContext == nil {
		additionalContext = make([]map[string]string, 0)
		additionalContext = append(additionalContext, make(map[string]string))
	}
	jsonCheckReq, err := newJsonCheckRequest(e.config.GetOpaUrl(), user, action, resource, additionalContext[0])
	if err != nil {
		permitError := errors.NewPermitUnexpectedError(err, nil)
		e.logger.Error("error marshalling Permit.Check() request", zap.Error(permitError))
		return false, permitError
	}
	reqBody := bytes.NewBuffer(jsonCheckReq)
	httpRequest, err := http.NewRequest(reqMethod, e.getCheckEndpoint(), reqBody)
	if err != nil {
		permitError := errors.NewPermitUnexpectedError(err, nil)
		e.logger.Error("error creating Permit.Check() request", zap.Error(permitError))
		return false, permitError
	}
	httpRequest.Header.Set(reqContentTypeKey, reqContentTypeValue)
	httpRequest.Header.Set(reqAuthKey, reqAuthValue)
	res, err := e.client.Do(httpRequest)
	if err != nil {
		permitError := errors.NewPermitUnexpectedError(err, res)
		e.logger.Error("error sending Permit.Check() request to PDP", zap.Error(permitError))
		return false, permitError
	}
	result, err := e.parseResponse(res)
	if err != nil {
		return false, err
	}
	return result.Allow, nil
}

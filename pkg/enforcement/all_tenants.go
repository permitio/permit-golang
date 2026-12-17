package enforcement

import (
	"bytes"
	"encoding/json"
	"github.com/permitio/permit-golang/pkg/errors"
	"go.uber.org/zap"
	"io"
	"net/http"
)

// Deprecated: use permit.TenantDetails of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-19.
type TenantDetails struct {
	Key        string                 `json:"key"`
	Attributes map[string]interface{} `json:"attributes"`
}

// Deprecated: not exposed in v2, whose permit.Client.AllTenantsCheck returns the tenants that the
// PDP allows as a []permit.TenantDetails. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-24.
type AllTenantsCheckResponse struct {
	CheckResponse
	Tenant TenantDetails `json:"tenant"`
}

type opaAllTenantsResponse struct {
	Result *allowedTenantsResponse `json:"result"`
}

type allowedTenantsResponse struct {
	AllowedTenants *[]AllTenantsCheckResponse `json:"allowed_tenants"`
}

func (e *PermitEnforcer) getAllTenantsCheckEndpoint() string {
	return e.getEndpointByPolicyPackage(allTenantsPolicyPackage)
}

func (e *PermitEnforcer) parseAllTenantsResponse(res *http.Response) ([]AllTenantsCheckResponse, error) {
	var result []AllTenantsCheckResponse
	bodyBytes, err := io.ReadAll(res.Body)
	if err != nil {
		permitError := errors.NewPermitUnexpectedError(err, res)
		e.logger.Error("error reading Permit.AllTenantsCheck() response from PDP", zap.Error(permitError))
		return nil, permitError
	}
	res.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	err = errors.HttpErrorHandle(err, res)
	if err != nil {
		e.logErrorResponse("Permit.AllTenantsCheck()", err)
		return nil, err
	}
	if e.config.GetOpaUrl() != "" {
		opaStruct := &opaAllTenantsResponse{
			Result: &allowedTenantsResponse{
				&result,
			},
		}

		if err := json.Unmarshal(bodyBytes, opaStruct); err != nil {
			permitError := errors.NewPermitUnexpectedError(err, res)
			e.logger.Error("error unmarshalling Permit.AllTenantsCheck() response from OPA", zap.Error(permitError))
			return nil, err
		}
	} else {
		pdpStruct := &allowedTenantsResponse{&result}
		if err := json.Unmarshal(bodyBytes, &pdpStruct); err != nil {
			permitError := errors.NewPermitUnexpectedError(err, res)
			e.logger.Error("error unmarshalling Permit.AllTenantsCheck() response from PDP", zap.Error(permitError))
			return nil, permitError
		}
	}

	return result, nil
}

// Deprecated: use permit.Client.AllTenantsCheck of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-23.
func (e *PermitEnforcer) AllTenantsCheck(user User, action Action, resource Resource, additionalContext ...map[string]string) ([]TenantDetails, error) {
	reqAuthValue := "Bearer " + e.config.GetToken()

	if additionalContext == nil {
		additionalContext = make([]map[string]string, 0)
		additionalContext = append(additionalContext, make(map[string]string))
	}
	jsonCheckReq, err := newJsonCheckRequest(e.config.GetOpaUrl(), user, action, resource, additionalContext[0])
	if err != nil {
		permitError := errors.NewPermitUnexpectedError(err, nil)
		e.logger.Error("error marshalling Permit.AllTenantsCheck() request", zap.Error(permitError))
		return nil, permitError
	}
	reqBody := bytes.NewBuffer(jsonCheckReq)
	httpRequest, err := http.NewRequest(reqMethod, e.getAllTenantsCheckEndpoint(), reqBody)
	if err != nil {
		permitError := errors.NewPermitUnexpectedError(err, nil)
		e.logger.Error("error creating Permit.AllTenantsCheck() request", zap.Error(permitError))
		return nil, permitError
	}
	httpRequest.Header.Set(reqContentTypeKey, reqContentTypeValue)
	httpRequest.Header.Set(reqAuthKey, reqAuthValue)
	res, err := e.client.Do(httpRequest)
	if err != nil {
		permitError := errors.NewPermitUnexpectedError(err, res)
		e.logger.Error("error sending Permit.AllTenantsCheck() request to PDP", zap.Error(permitError))
		return nil, permitError
	}
	results, err := e.parseAllTenantsResponse(res)
	if err != nil {
		return nil, err
	}
	allowResults := make([]TenantDetails, 0, len(results))
	for _, result := range results {
		if result.Allow {
			allowResults = append(allowResults, result.Tenant)
		}
	}
	return allowResults, nil
}

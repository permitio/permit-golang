package enforcement

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/permitio/permit-golang/pkg/errors"
	"go.uber.org/zap"
)

// Deprecated: use permit.ResourceDetails of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-20.
type ResourceDetails struct {
	Type       string                 `json:"type,omitempty"`
	Key        string                 `json:"key,omitempty"`
	Attributes map[string]interface{} `json:"attributes,omitempty"`
}

// Deprecated: use permit.ObjectPermissions of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-18.
type TenantUserPermissions struct {
	Tenant      TenantDetails    `json:"tenant"`
	Resource    *ResourceDetails `json:"resource,omitempty"`
	Permissions []string         `json:"permissions"`
	Roles       []string         `json:"roles"`
}

// Deprecated: v2 has no type for it: its permit.Client.UserPermissions returns a
// map[string]permit.ObjectPermissions. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-18.
type UserPermissions map[string]TenantUserPermissions

type userPermissionsResponse struct {
	Permissions *UserPermissions `json:"permissions"`
}

type opaUserPermissionsResponse struct {
	Result *userPermissionsResponse `json:"result"`
}

func (e *PermitEnforcer) getUserPermissionsEndpoint() string {
	return e.getEndpointByPolicyPackage(userPermissionsPackage)
}

func (e *PermitEnforcer) parseUserPermissionsResponse(res *http.Response) (UserPermissions, error) {
	var result UserPermissions
	bodyBytes, err := io.ReadAll(res.Body)
	if err != nil {
		permitError := errors.NewPermitUnexpectedError(err, res)
		e.logger.Error("error reading Permit.GetUserPermissions() response from PDP", zap.Error(permitError))
		return nil, permitError
	}
	res.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	err = errors.HttpErrorHandle(err, res)
	if err != nil {
		e.logErrorResponse("Permit.GetUserPermissions()", err)
		return nil, err
	}
	if e.config.GetOpaUrl() != "" {
		opaStruct := &opaUserPermissionsResponse{
			Result: &userPermissionsResponse{
				&result,
			},
		}

		if err := json.Unmarshal(bodyBytes, opaStruct); err != nil {
			permitError := errors.NewPermitUnexpectedError(err, res)
			e.logger.Error("error unmarshalling Permit.GetUserPermissions() response from OPA", zap.Error(permitError))
			return nil, err
		}
	} else {
		pdpStruct := &userPermissionsResponse{&result}
		if err := json.Unmarshal(bodyBytes, &pdpStruct.Permissions); err != nil {
			permitError := errors.NewPermitUnexpectedError(err, res)
			e.logger.Error("error unmarshalling Permit.GetUserPermissions() response from PDP", zap.Error(permitError))
			return nil, permitError
		}
	}

	return result, nil
}

// Deprecated: use permit.UserPermissionsRequest of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-21.
type GetUserPermissionsRequest struct {
	User          User                   `json:"user"`
	Tenants       []string               `json:"tenants,omitempty"`
	Resources     []string               `json:"resources,omitempty"`
	ResourceTypes []string               `json:"resource_types,omitempty"`
	Context       map[string]interface{} `json:"context,omitempty"`
}

// Deprecated: use permit.PermissionsOption of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-16.
type UserPermissionsOption func(*GetUserPermissionsRequest)

// Deprecated: use permit.WithTenants of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-16.
func WithTenants(tenants []string) UserPermissionsOption {
	return func(req *GetUserPermissionsRequest) {
		req.Tenants = tenants
	}
}

// Deprecated: use permit.WithResources of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-16.
func WithResources(resources []string) UserPermissionsOption {
	return func(req *GetUserPermissionsRequest) {
		req.Resources = resources
	}
}

// Deprecated: use permit.WithResourceTypes of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-16.
func WithResourceTypes(resourceTypes []string) UserPermissionsOption {
	return func(req *GetUserPermissionsRequest) {
		req.ResourceTypes = resourceTypes
	}
}

// Deprecated: use permit.WithDecisionContext of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-17.
func WithContext(context map[string]interface{}) UserPermissionsOption {
	return func(req *GetUserPermissionsRequest) {
		req.Context = context
	}
}

// Deprecated: use permit.UserPermissionsRequest of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-21.
func NewGetUserPermissionsRequest(user User, tenants []string) *GetUserPermissionsRequest {
	return &GetUserPermissionsRequest{
		User:    user,
		Tenants: tenants,
		Context: nil,
	}
}

func newJsonGetUserPermissionsRequest(opaUrl string, user User, tenants []string) ([]byte, error) {
	getUserPermissionsReq := NewGetUserPermissionsRequest(user, tenants)
	var genericCheckReq interface{} = getUserPermissionsReq
	if opaUrl != "" {
		genericCheckReq = &struct {
			Input *GetUserPermissionsRequest `json:"input"`
		}{getUserPermissionsReq}
	}
	jsonCheckReq, err := json.Marshal(genericCheckReq)
	if err != nil {
		return nil, err
	}
	return jsonCheckReq, nil
}

// Deprecated: use permit.Client.UserPermissions of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-15.
func (e *PermitEnforcer) GetUserPermissions(user User, tenants ...string) (UserPermissions, error) {
	reqAuthValue := "Bearer " + e.config.GetToken()

	jsonCheckReq, err := newJsonGetUserPermissionsRequest(e.config.GetOpaUrl(), user, tenants)
	if err != nil {
		permitError := errors.NewPermitUnexpectedError(err, nil)
		e.logger.Error("error marshalling Permit.GetUserPermissions() request", zap.Error(permitError))
		return nil, permitError
	}
	reqBody := bytes.NewBuffer(jsonCheckReq)
	httpRequest, err := http.NewRequest(reqMethod, e.getUserPermissionsEndpoint(), reqBody)
	if err != nil {
		permitError := errors.NewPermitUnexpectedError(err, nil)
		e.logger.Error("error creating Permit.GetUserPermissions() request", zap.Error(permitError))
		return nil, permitError
	}
	httpRequest.Header.Set(reqContentTypeKey, reqContentTypeValue)
	httpRequest.Header.Set(reqAuthKey, reqAuthValue)
	res, err := e.client.Do(httpRequest)
	if err != nil {
		permitError := errors.NewPermitUnexpectedError(err, res)
		e.logger.Error("error sending Permit.GetUserPermissions() request to PDP", zap.Error(permitError))
		return nil, permitError
	}
	result, err := e.parseUserPermissionsResponse(res)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// Deprecated: use permit.Client.UserPermissions of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-15.
func (e *PermitEnforcer) GetUserPermissionsWithOptions(user User, opts ...UserPermissionsOption) (UserPermissions, error) {
	// Create base request with just the required user
	req := &GetUserPermissionsRequest{
		User: user,
	}

	// Apply all options
	for _, opt := range opts {
		opt(req)
	}

	// Build request and send to API
	reqAuthValue := "Bearer " + e.config.GetToken()

	var genericCheckReq interface{} = req
	if e.config.GetOpaUrl() != "" {
		genericCheckReq = &struct {
			Input *GetUserPermissionsRequest `json:"input"`
		}{req}
	}

	jsonCheckReq, err := json.Marshal(genericCheckReq)
	if err != nil {
		permitError := errors.NewPermitUnexpectedError(err, nil)
		e.logger.Error("error marshalling Permit.GetUserPermissionWithOptions() request", zap.Error(permitError))
		return nil, permitError
	}

	reqBody := bytes.NewBuffer(jsonCheckReq)
	httpRequest, err := http.NewRequest(reqMethod, e.getUserPermissionsEndpoint(), reqBody)
	if err != nil {
		permitError := errors.NewPermitUnexpectedError(err, nil)
		e.logger.Error("error creating Permit.GetUserPermissionWithOptions() request", zap.Error(permitError))
		return nil, permitError
	}

	httpRequest.Header.Set(reqContentTypeKey, reqContentTypeValue)
	httpRequest.Header.Set(reqAuthKey, reqAuthValue)
	res, err := e.client.Do(httpRequest)
	if err != nil {
		permitError := errors.NewPermitUnexpectedError(err, res)
		e.logger.Error("error sending Permit.GetUserPermissionWithOptions() request to PDP", zap.Error(permitError))
		return nil, permitError
	}

	result, err := e.parseUserPermissionsResponse(res)
	if err != nil {
		return nil, err
	}

	return result, nil
}

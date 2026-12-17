package api

import (
	"context"
	"fmt"
	"github.com/permitio/permit-golang/pkg/config"
	"github.com/permitio/permit-golang/pkg/errors"
	"github.com/permitio/permit-golang/pkg/models"
	"github.com/permitio/permit-golang/pkg/openapi"
	"go.uber.org/zap"
)

// Deprecated: use permit.ResourceRolesService of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-roles-1.
type ResourceRoles struct {
	permitBaseApi
}

// Deprecated: v2 has no constructor for it: permit.New of v2 builds permit.ResourceRolesService.
// See https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-roles-1.
func NewResourceRolesApi(client *openapi.APIClient, config *config.PermitConfig) *ResourceRoles {
	return &ResourceRoles{
		permitBaseApi{
			client: client,
			config: config,
			logger: config.Logger,
		},
	}
}

// Deprecated: use permit.ResourceRolesService.Create of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-roles-4.
func (r *ResourceRoles) Create(
	ctx context.Context,
	resourceId string,
	resourceRoleCreate models.ResourceRoleCreate,
) (*models.ResourceRoleRead, error) {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return nil, err
	}

	created, httpRes, err := r.client.ResourceRoles.CreateResourceRole(ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
		resourceId,
	).ResourceRoleCreate(resourceRoleCreate).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error creating resource role", zap.Error(err))
		return nil, err
	}

	return created, nil
}

// Deprecated: use permit.ResourceRolesService.Delete of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-roles-6.
func (r *ResourceRoles) Delete(
	ctx context.Context,
	resourceId string,
	roleId string,
) error {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return err
	}

	httpRes, err := r.client.ResourceRoles.DeleteResourceRole(ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
		resourceId,
		roleId,
	).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error deleting resource role", zap.Error(err))
		return err
	}

	return nil
}

// Deprecated: use permit.ResourceRolesService.Get of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-roles-3.
func (r *ResourceRoles) Get(
	ctx context.Context,
	resourceId string,
	roleId string,
) (*models.ResourceRoleRead, error) {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return nil, err
	}

	retrieved, httpRes, err := r.client.ResourceRoles.GetResourceRole(ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
		resourceId,
		roleId,
	).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error getting resource role", zap.Error(err))
		return nil, err
	}

	return retrieved, nil
}

// Deprecated: use permit.ResourceRolesService.List of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-roles-2.
func (r *ResourceRoles) List(
	ctx context.Context,
	page int,
	perPage int,
	resourceId string,
) (*[]models.ResourceRoleRead, error) {
	perPageLimit := int32(DefaultPerPageLimit)

	if !isPaginationInLimit(int32(page), int32(perPage), perPageLimit) {
		err := errors.NewPermitPaginationError()
		r.logger.Error("error listing resource roles - max per page: "+fmt.Sprint(perPageLimit), zap.Error(err))
		return nil, err
	}

	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return nil, err
	}

	request := r.client.ResourceRoles.ListResourceRoles(
		ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
		resourceId,
	).Page(int32(page)).PerPage(int32(perPage))

	retrieved, httpRes, err := request.Execute()

	err = errors.HttpErrorHandle(err, httpRes)
	if err != nil {
		r.logger.Error("error listing resource roles", zap.Error(err))
		return nil, err
	}

	return &retrieved, nil
}

// Deprecated: use permit.ResourceRolesService.Update of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-roles-5.
func (r *ResourceRoles) Update(
	ctx context.Context,
	resourceId string,
	roleId string,
	resourceInstanceUpdate models.ResourceRoleUpdate,
) (*models.ResourceRoleRead, error) {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return nil, err
	}

	updated, httpRes, err := r.client.ResourceRoles.UpdateResourceRole(
		ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
		resourceId,
		roleId,
	).ResourceRoleUpdate(resourceInstanceUpdate).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error updating resource role", zap.Error(err))
		return nil, err
	}

	return updated, nil
}

// Deprecated: replaced by permit.ResourceRolesService.Update of v2, with the parents of the role in
// Extends. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-roles-9.
func (r *ResourceRoles) AddParent(
	ctx context.Context,
	resourceId string,
	roleId string,
	parentRoleId string,
) (*models.ResourceRoleRead, error) {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return nil, err
	}

	updated, httpRes, err := r.client.ResourceRoles.AddParentResourceRole(ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
		resourceId,
		roleId,
		parentRoleId,
	).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error adding parent to resource role", zap.Error(err))
		return nil, err
	}

	return updated, nil
}

// Deprecated: replaced by permit.ResourceRolesService.Update of v2, with the parents of the role in
// Extends. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-roles-9.
func (r *ResourceRoles) RemoveParent(
	ctx context.Context,
	resourceId string,
	roleId string,
	parentRoleId string,
) (*models.ResourceRoleRead, error) {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return nil, err
	}

	updated, httpRes, err := r.client.ResourceRoles.RemoveParentResourceRole(ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
		resourceId,
		roleId,
		parentRoleId,
	).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error creating resource instance", zap.Error(err))
		return nil, err
	}

	return updated, nil
}

// Deprecated: use permit.ResourceRolesService.AssignPermissions of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-roles-7.
func (r *ResourceRoles) AssignPermissions(
	ctx context.Context,
	resourceId string,
	roleId string,
	addRolePermissions models.AddRolePermissions,
) (*models.ResourceRoleRead, error) {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return nil, err
	}

	updated, httpRes, err := r.client.ResourceRoles.AssignPermissionsToResourceRole(
		ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
		resourceId,
		roleId,
	).AddRolePermissions(addRolePermissions).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error assigning permissions", zap.Error(err))
		return nil, err
	}

	return updated, nil
}

// Deprecated: use permit.ResourceRolesService.RemovePermissions of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-roles-8.
func (r *ResourceRoles) RemovePermissions(
	ctx context.Context,
	resourceId string,
	roleId string,
	removeRolePermissions models.RemoveRolePermissions,
) (*models.ResourceRoleRead, error) {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return nil, err
	}

	updated, httpRes, err := r.client.ResourceRoles.RemovePermissionsFromResourceRole(
		ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
		resourceId,
		roleId,
	).RemoveRolePermissions(removeRolePermissions).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error removing permissions", zap.Error(err))
		return nil, err
	}

	return updated, nil
}

// Deprecated: use permit.ResourceRolesService.Ancestors of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-roles-10.
func (r *ResourceRoles) GetAncestors(
	ctx context.Context,
	resourceId string,
	roleId string,
) (*[]models.ResourceRoleRead, error) {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return nil, err
	}

	retrieved, httpRes, err := r.client.ResourceRoles.GetResourceRoleAncestors(
		ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
		resourceId,
		roleId,
	).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error assigning permissions", zap.Error(err))
		return nil, err
	}

	return resourceRoleListData(retrieved), nil
}

// Deprecated: use permit.ResourceRolesService.Descendants of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-roles-11.
func (r *ResourceRoles) GetDescendants(
	ctx context.Context,
	resourceId string,
	roleId string,
) (*[]models.ResourceRoleRead, error) {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return nil, err
	}

	retrieved, httpRes, err := r.client.ResourceRoles.GetResourceRoleDescendants(
		ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
		resourceId,
		roleId,
	).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error assigning permissions", zap.Error(err))
		return nil, err
	}

	return resourceRoleListData(retrieved), nil
}

// resourceRoleListData returns the roles in an ancestors or descendants response, which holds
// either a bare JSON array or a paginated envelope.
func resourceRoleListData(response *models.ResourceRoleList) *[]models.ResourceRoleRead {
	if response != nil && response.Roles.PaginatedResultResourceRoleRead != nil {
		return &response.Roles.PaginatedResultResourceRoleRead.Data
	}
	if response != nil && response.Roles.ResourceRoleRead != nil {
		return response.Roles.ResourceRoleRead
	}
	return &[]models.ResourceRoleRead{}
}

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

// Deprecated: use permit.ResourceRelationsService of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-relations-1.
type ResourceRelations struct {
	permitBaseApi
}

// Deprecated: v2 has no constructor for it: permit.New of v2 builds
// permit.ResourceRelationsService. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-relations-1.
func NewResourceRelationsApi(client *openapi.APIClient, config *config.PermitConfig) *ResourceRelations {
	return &ResourceRelations{
		permitBaseApi{
			client: client,
			config: config,
			logger: config.Logger,
		},
	}
}

// Deprecated: use permit.ResourceRelationsService.Create of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-relations-4.
func (r *ResourceRelations) Create(
	ctx context.Context,
	resourceId string,
	relationCreate models.RelationCreate,
) (*models.RelationRead, error) {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return nil, err
	}

	created, httpRes, err := r.client.ResourceRelations.CreateResourceRelation(
		ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
		resourceId,
	).RelationCreate(relationCreate).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error creating resource relation", zap.Error(err))
		return nil, err
	}

	return created, nil
}

// Deprecated: use permit.ResourceRelationsService.Delete of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-relations-5.
func (r *ResourceRelations) Delete(
	ctx context.Context,
	resourceId string,
	relationId string,
) error {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return err
	}

	httpRes, err := r.client.ResourceRelations.DeleteResourceRelation(ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
		resourceId,
		relationId,
	).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error deleting resource instance", zap.Error(err))
		return err
	}

	return nil
}

// Deprecated: use permit.ResourceRelationsService.Get of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-relations-3.
func (r *ResourceRelations) Get(
	ctx context.Context,
	resourceId string,
	relationId string,
) (*models.RelationRead, error) {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return nil, err
	}

	retrieved, httpRes, err := r.client.ResourceRelations.GetResourceRelation(ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
		resourceId,
		relationId,
	).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error deleting resource instance", zap.Error(err))
		return nil, err
	}

	return retrieved, nil
}

// Deprecated: use permit.ResourceRelationsService.List of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-resource-relations-2.
func (r *ResourceRelations) List(
	ctx context.Context,
	page int,
	perPage int,
	resourceId string,
) (*[]models.RelationRead, error) {
	perPageLimit := int32(DefaultPerPageLimit)

	if !isPaginationInLimit(int32(page), int32(perPage), perPageLimit) {
		err := errors.NewPermitPaginationError()
		r.logger.Error("error listing resource relations - max per page: "+fmt.Sprint(perPageLimit), zap.Error(err))
		return nil, err
	}

	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return nil, err
	}

	request := r.client.ResourceRelations.ListResourceRelations(
		ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
		resourceId,
	).Page(int32(page)).PerPage(int32(perPage))

	retrieved, httpRes, err := request.Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error listing resource instances", zap.Error(err))
		return nil, err
	}

	if retrieved == nil {
		errorMsg := "error listing resource instances - retrieved is nil"
		r.logger.Error(errorMsg)
		return nil, fmt.Errorf(errorMsg)
	}

	return &retrieved.Data, nil
}

package api

import (
	"context"
	"fmt"
	"time"

	"github.com/permitio/permit-golang/pkg/config"
	"github.com/permitio/permit-golang/pkg/errors"
	"github.com/permitio/permit-golang/pkg/models"
	"github.com/permitio/permit-golang/pkg/openapi"
	"go.uber.org/zap"
)

// Deprecated: use permit.RelationshipTuplesService of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-relationship-tuples-1.
type RelationshipTuples struct {
	PermitBaseFactsApi
}

// Deprecated: v2 has no constructor for it: permit.New of v2 builds
// permit.RelationshipTuplesService. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-relationship-tuples-1.
func NewRelationshipTuplesApi(client *openapi.APIClient, config *config.PermitConfig) *RelationshipTuples {
	return &RelationshipTuples{
		PermitBaseFactsApi{
			permitBaseApi{
				client: client,
				config: config,
				logger: config.Logger,
			},
		},
	}
}

// WaitForSync configures the client to wait for facts synchronization.
//
// Parameters:
//   - timeout: Optional duration to wait for synchronization.
//   - options: Additional configuration options for facts synchronization
//
// Deprecated: use permit.RelationshipTuplesService.WaitForSync of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-relationship-tuples-4.
func (u *RelationshipTuples) WaitForSync(timeout *time.Duration, options WaitForSyncOptions) *RelationshipTuples {
	return NewRelationshipTuplesApi(u.PermitBaseFactsApi.WaitForSync(timeout, options).client, u.config)
}

// Deprecated: use permit.RelationshipTuplesService.Create of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-relationship-tuples-5.
func (r *RelationshipTuples) Create(
	ctx context.Context,
	relationshipTupleCreate models.RelationshipTupleCreate,
) (*models.RelationshipTupleRead, error) {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return nil, err
	}

	relTuple, httpRes, err := r.client.RelationshipTuplesApi.CreateRelationshipTuple(ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
	).RelationshipTupleCreate(relationshipTupleCreate).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error creating relationship tuple", zap.Error(err))
		return nil, err
	}

	return relTuple, nil
}

// Deprecated: use permit.RelationshipTuplesService.Delete of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-relationship-tuples-6.
func (r *RelationshipTuples) Delete(
	ctx context.Context,
	relationshipTupleDelete models.RelationshipTupleDelete,
) error {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return err
	}

	httpRes, err := r.client.RelationshipTuplesApi.DeleteRelationshipTuple(ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
	).RelationshipTupleDelete(relationshipTupleDelete).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error deleting relationship tuple", zap.Error(err))
		return err
	}

	return nil
}

// Deprecated: use permit.RelationshipTuplesService.List of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-relationship-tuples-2.
func (r *RelationshipTuples) List(
	ctx context.Context,
	page int,
	perPage int,
	tenantFilter string,
	subjectFilter string,
	relationFilter string,
	objectFilter string,
) (*[]models.RelationshipTupleRead, error) {
	return r.list(ctx, page, perPage, tenantFilter, subjectFilter, relationFilter, objectFilter, false)
}

// Deprecated: use permit.RelationshipTuplesService.ListDetailed of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-relationship-tuples-3.
func (r *RelationshipTuples) ListDetailed(
	ctx context.Context,
	page int,
	perPage int,
	tenantFilter string,
	subjectFilter string,
	relationFilter string,
	objectFilter string,
) (*[]models.RelationshipTupleRead, error) {
	return r.list(ctx, page, perPage, tenantFilter, subjectFilter, relationFilter, objectFilter, true)
}

func (r *RelationshipTuples) list(ctx context.Context,
	page int,
	perPage int,
	tenantFilter,
	subjectFilter,
	relationFilter,
	objectFilter string,
	detailed bool,
) (*[]models.RelationshipTupleRead, error) {
	perPageLimit := int32(DefaultPerPageLimit)

	if !isPaginationInLimit(int32(page), int32(perPage), perPageLimit) {
		err := errors.NewPermitPaginationError()
		r.logger.Error("error listing relationship tuples - max per page: "+fmt.Sprint(perPageLimit), zap.Error(err))
		return nil, err
	}

	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return nil, err
	}

	request := r.client.RelationshipTuplesApi.ListRelationshipTuples(
		ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
	).Page(int32(page)).PerPage(int32(perPage))

	if tenantFilter != "" {
		request = request.Tenant(tenantFilter)
	}

	if subjectFilter != "" {
		request = request.Subject(subjectFilter)
	}

	if relationFilter != "" {
		request = request.Relation(relationFilter)
	}

	if objectFilter != "" {
		request = request.Object(objectFilter)
	}

	if detailed {
		request = request.Detailed(detailed)
	}

	relTuples, httpRes, err := request.Execute()

	err = errors.HttpErrorHandle(err, httpRes)
	if err != nil {
		r.logger.Error("error listing relationship tuples", zap.Error(err))
		return nil, err
	}

	return &relTuples, nil
}

// Deprecated: use permit.RelationshipTuplesService.BulkCreate of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-relationship-tuples-8.
func (r *RelationshipTuples) BulkCreate(
	ctx context.Context,
	bulkCreateOperation models.RelationshipTupleCreateBulkOperation,
) error {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return err
	}

	_, httpRes, err := r.client.RelationshipTuplesApi.BulkCreateRelationshipTuples(ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
	).RelationshipTupleCreateBulkOperation(bulkCreateOperation).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error executing bulk relationship tuple creation", zap.Error(err))
		return err
	}

	return nil
}

// Deprecated: use permit.RelationshipTuplesService.BulkDelete of v2 instead. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-relationship-tuples-9.
func (r *RelationshipTuples) BulkDelete(
	ctx context.Context,
	bulkDeleteOperation models.RelationshipTupleDeleteBulkOperation,
) error {
	err := r.lazyLoadPermitContext(ctx)

	if err != nil {
		r.logger.Error("", zap.Error(err))
		return err
	}

	_, httpRes, err := r.client.RelationshipTuplesApi.BulkDeleteRelationshipTuples(ctx,
		r.config.Context.GetProject(),
		r.config.Context.GetEnvironment(),
	).RelationshipTupleDeleteBulkOperation(bulkDeleteOperation).Execute()

	err = errors.HttpErrorHandle(err, httpRes)

	if err != nil {
		r.logger.Error("error executing bulk relationship tuple deletion", zap.Error(err))
		return err
	}

	return nil
}

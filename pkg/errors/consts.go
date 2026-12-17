package errors

// Deprecated: use permit.Error.Code of v2 instead, the error code as the API spells it. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-7.
type ErrorCode string

const (
	// Deprecated: read StatusCode of permit.Error of v2 instead, for a status that has no sentinel.
	// See https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-7.
	UnexpectedError ErrorCode = "UnexpectedError"
	// Deprecated: use permit.ErrNotFound of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-2.
	NotFound ErrorCode = "NotFound"
	// Deprecated: use permit.ErrConflict of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-3.
	Conflict ErrorCode = "Conflict"
	// Deprecated: use permit.ErrInvalidConfig of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-9.
	PaginationError ErrorCode = "PaginationError"
	// Deprecated: not exposed in v2, and v1 never returned it. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-10.
	TeapotError ErrorCode = "TeapotError"
	// Deprecated: use permit.ErrInvalidConfig of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-9.
	ContextError ErrorCode = "ContextError"
	// Deprecated: use permit.ErrConflict of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-3.
	DuplicateEntity ErrorCode = "DuplicateEntity"
	// Deprecated: use permit.Error.Err of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-6.
	ConnectionError ErrorCode = "ConnectionError"
	// Deprecated: use permit.ErrValidation of v2 instead, and read the fields that failed from
	// permit.Error.Validation. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-8.
	UnprocessableEntityError ErrorCode = "UnprocessableEntityError"
	// Deprecated: use permit.Error.Code of v2 instead, the error code as the API spells it. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-7.
	EmptyDecisionLogs ErrorCode = "EmptyDecisionLogs"
	// Deprecated: use permit.Error.Code of v2 instead, the error code as the API spells it. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-7.
	MissingRequestAttribute ErrorCode = "MissingRequestAttribute"
	// Deprecated: use permit.ErrForbidden of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-5.
	ForbiddenAccess ErrorCode = "ForbiddenAccess"
	// Deprecated: use permit.ErrUnauthorized of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-4.
	Unauthorized ErrorCode = "Unauthorized"
	// Deprecated: use permit.Error.Code of v2 instead, the error code as the API spells it. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-7.
	InvalidPermissionFormat ErrorCode = "InvalidPermissionFormat"
	// Deprecated: use permit.Error.Code of v2 instead, the error code as the API spells it. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-7.
	MissingPermissions ErrorCode = "MissingPermissions"
	// Deprecated: use permit.Error.Code of v2 instead, the error code as the API spells it. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-7.
	UnsupportedAttributeType ErrorCode = "UnsupportedAttributeType"
	// Deprecated: use permit.Error.Code of v2 instead, the error code as the API spells it. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-7.
	MissingResourceAttribute ErrorCode = "MissingResourceAttribute"
	// Deprecated: use permit.Error.Code of v2 instead, the error code as the API spells it. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-7.
	InvalidPolicyRepoStatus ErrorCode = "InvalidPolicyRepoStatus"
	// Deprecated: use permit.Error.Code of v2 instead, the error code as the API spells it. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-7.
	MismatchAttributesTypes ErrorCode = "MismatchAttributesTypes"
)

// Deprecated: not exposed in v2, which does not sort errors into types: check an error with
// errors.Is and the sentinels of v2, or read StatusCode of permit.Error. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-10.
type ErrorType string

const (
	// Deprecated: not exposed in v2, which does not sort errors into types: check an error with
	// errors.Is and the sentinels of v2, or read StatusCode of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-10.
	GENERAL_ERROR ErrorType = "general_error"
	// Deprecated: not exposed in v2, which does not sort errors into types: check an error with
	// errors.Is and the sentinels of v2, or read StatusCode of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-10.
	API_ERROR ErrorType = "api_error"
	// Deprecated: not exposed in v2, which does not sort errors into types: check an error with
	// errors.Is and the sentinels of v2, or read StatusCode of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-10.
	CACHE_ERROR ErrorType = "cache_error"
	// Deprecated: not exposed in v2, which does not sort errors into types: check an error with
	// errors.Is and the sentinels of v2, or read StatusCode of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-10.
	INVALID_REQUEST_ERROR ErrorType = "invalid_request_error"
)

// Deprecated: not exposed in v2: do not match the text of an error, use errors.Is with the
// sentinels of v2, or read StatusCode and Code of permit.Error. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-11.
type ErrorMessage string

const (
	// Deprecated: not exposed in v2: do not match the text of an error, use errors.Is with the
	// sentinels of v2, or read StatusCode and Code of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-11.
	EmptyErrorMessage ErrorMessage = ""
	// Deprecated: not exposed in v2: do not match the text of an error, use errors.Is with the
	// sentinels of v2, or read StatusCode and Code of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-11.
	PaginationMessage ErrorMessage = "The pagination page and size per page are invalid"
	// Deprecated: not exposed in v2: do not match the text of an error, use errors.Is with the
	// sentinels of v2, or read StatusCode and Code of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-11.
	ConflictMessage ErrorMessage = "The resource already exists"
	// Deprecated: not exposed in v2: do not match the text of an error, use errors.Is with the
	// sentinels of v2, or read StatusCode and Code of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-11.
	NotFoundMessage ErrorMessage = "The resource was not found"
	// Deprecated: not exposed in v2: do not match the text of an error, use errors.Is with the
	// sentinels of v2, or read StatusCode and Code of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-11.
	UnexpectedErrorMessage ErrorMessage = "An unexpected error happened."
	// Deprecated: not exposed in v2: do not match the text of an error, use errors.Is with the
	// sentinels of v2, or read StatusCode and Code of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-11.
	ForbiddenMessage ErrorMessage = "The access for this object is forbidden using the provided API key"
	// Deprecated: not exposed in v2: do not match the text of an error, use errors.Is with the
	// sentinels of v2, or read StatusCode and Code of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-11.
	ContextMessage ErrorMessage = "The context is missing or invalid"
	// Deprecated: not exposed in v2: do not match the text of an error, use errors.Is with the
	// sentinels of v2, or read StatusCode and Code of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-11.
	ContextUnexpectedMessage ErrorMessage = "The context is missing or invalid"
	// Deprecated: not exposed in v2: do not match the text of an error, use errors.Is with the
	// sentinels of v2, or read StatusCode and Code of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-11.
	UnauthorizedMessage ErrorMessage = "The access for this object is not authorized using the provided API key, make sure you have the right permissions with the right API key"
	// Deprecated: not exposed in v2: do not match the text of an error, use errors.Is with the
	// sentinels of v2, or read StatusCode and Code of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-11.
	DuplicateEntityMessage ErrorMessage = "The entity already exists"
	// Deprecated: not exposed in v2: do not match the text of an error, use errors.Is with the
	// sentinels of v2, or read StatusCode and Code of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-11.
	ConnectionErrorMessage ErrorMessage = "The connection to the api failed"
	// Deprecated: not exposed in v2: do not match the text of an error, use errors.Is with the
	// sentinels of v2, or read StatusCode and Code of permit.Error. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-errors-11.
	UnprocessableEntityMessage ErrorMessage = "The entity send with the request is not valid"
)

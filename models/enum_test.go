package models_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/surface"
	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// openEnum is an enum of package models: a string type with a Known method.
type openEnum interface {
	~string
	Known() bool
}

// unknownValue is a value that no enum of package models knows, as a value that the API adds
// later is.
const unknownValue = "added_later"

// checkOpenEnum checks E in a subtest named after it, and returns its name. Each of known, every
// constant of E, is Known and encodes as its string; the empty string is not Known; and a value
// that E does not know decodes as it is, is not Known and encodes back unchanged.
func checkOpenEnum[E openEnum](t *testing.T, known ...E) string {
	t.Helper()
	name := reflect.TypeFor[E]().Name()
	t.Run(name, func(t *testing.T) {
		for _, value := range known {
			if !value.Known() {
				t.Errorf("%q is not Known", value)
			}
			encoded, err := wire.Encode(value)
			if err != nil {
				t.Fatal(err)
			}
			if want := `"` + string(value) + `"`; string(encoded) != want {
				t.Errorf("Encode(%q) = %s, want %s", value, encoded, want)
			}
		}
		if E("").Known() {
			t.Error(`"" is Known`)
		}

		var got E
		if err := json.Unmarshal([]byte(`"`+unknownValue+`"`), &got); err != nil {
			t.Fatalf("a value that the SDK does not know fails to decode: %v; an enum must "+
				"have no UnmarshalJSON that rejects it", err)
		}
		if got != E(unknownValue) || got.Known() {
			t.Errorf("%q decodes to %q with Known() = %t, want %q with Known() = false",
				unknownValue, got, got.Known(), unknownValue)
		}
		encoded, err := wire.Encode(got)
		if err != nil {
			t.Fatal(err)
		}
		if want := `"` + unknownValue + `"`; string(encoded) != want {
			t.Errorf("Encode(%q) = %s, want %s", got, encoded, want)
		}
	})
	return name
}

// TestOpenEnums checks each enum of package models with all its constants, and fails when the
// package has a type with a Known method that it does not check: add each new enum here.
func TestOpenEnums(t *testing.T) {
	checked := []string{
		checkOpenEnum(t, models.AttributeTypeBool, models.AttributeTypeNumber,
			models.AttributeTypeString, models.AttributeTypeTime, models.AttributeTypeArray,
			models.AttributeTypeJSON, models.AttributeTypeObject,
			models.AttributeTypeObjectArray),
		checkOpenEnum(t, models.MemberAccessObjOrg, models.MemberAccessObjProject,
			models.MemberAccessObjEnv),
		checkOpenEnum(t, models.MemberAccessLevelAdmin, models.MemberAccessLevelWrite,
			models.MemberAccessLevelRead, models.MemberAccessLevelNoAccess),
		checkOpenEnum(t, models.APIKeyOwnerTypePDPConfig, models.APIKeyOwnerTypeMember,
			models.APIKeyOwnerTypeElements, models.APIKeyOwnerTypeNATSPDPConfig),
		checkOpenEnum(t, models.EnvironmentCopyConflictStrategyFail,
			models.EnvironmentCopyConflictStrategyOverwrite),
		checkOpenEnum(t, models.TaskStatusProcessing, models.TaskStatusSuccess,
			models.TaskStatusFailure, models.TaskStatusCancelled),
		checkOpenEnum(t, models.ConditionSetTypeUserSet, models.ConditionSetTypeResourceSet),
		checkOpenEnum(t, models.ErrorCodeInvalidInput, models.ErrorCodeInvalidJWKSConfiguration,
			models.ErrorCodeUnexpectedError, models.ErrorCodeNotFound,
			models.ErrorCodeDuplicateEntity, models.ErrorCodeEmptyDecisionLogs,
			models.ErrorCodeMissingRequestAttribute, models.ErrorCodeForbiddenAccess,
			models.ErrorCodeInvalidPermissionFormat, models.ErrorCodeMissingPermissions,
			models.ErrorCodeUnsupportedAttributeType, models.ErrorCodeMissingResourceAttribute,
			models.ErrorCodeMismatchAttributesTypes, models.ErrorCodeInvalidPolicyRepoStatus,
			models.ErrorCodeInvalidSMTPConfiguration,
			models.ErrorCodeMismatchResourceInstancesTenants,
			models.ErrorCodePaginationSizeOverreached, models.ErrorCodeMismatchRelationType,
			models.ErrorCodeConcurrentOperationDisallowed, models.ErrorCodeUnauthorized,
			models.ErrorCodeConditionSetOverDepth, models.ErrorCodePolicyGuardProtected,
			models.ErrorCodeKeyScope, models.ErrorCodeNotProvisioned,
			models.ErrorCodePolicyBuildNotRecorded),
		checkOpenEnum(t, models.RenderIssueCodeOPACheck, models.RenderIssueCodeUnreadable,
			models.RenderIssueCodePortability, models.RenderIssueCodeTooLarge),
		checkOpenEnum(t, models.UserStatusActive, models.UserStatusPending),
		checkOpenEnum(t, models.AuthMechanismBearer, models.AuthMechanismBasic,
			models.AuthMechanismHeaders),
		checkOpenEnum(t, models.MethodsGet, models.MethodsPost, models.MethodsPut,
			models.MethodsPatch, models.MethodsDelete, models.MethodsHead, models.MethodsOptions),
		checkOpenEnum(t, models.URLTypeRegex),
		checkOpenEnum(t, models.MissingUserPolicyFail, models.MissingUserPolicyIgnore,
			models.MissingUserPolicyCreate),
		checkOpenEnum(t, models.AuditLogQueryTypeCheck, models.AuditLogQueryTypeGetUserPermissions,
			models.AuditLogQueryTypeGetAuthorizedUsers, models.AuditLogQueryTypeNone),
		checkOpenEnum(t, models.AuditLogSortKeyNone, models.AuditLogSortKeyTimestamp),
		checkOpenEnum(t, models.UserInviteStatusPending, models.UserInviteStatusApproved),
		checkOpenEnum(t, models.ElementsTypeUserManagement, models.ElementsTypeAuditLog,
			models.ElementsTypeApprovalFlow, models.ElementsTypeOperationApproval,
			models.ElementsTypeApprovalManagement),
		checkOpenEnum(t, models.ElementsPermissionLevel1, models.ElementsPermissionLevel2,
			models.ElementsPermissionLevel3, models.ElementsPermissionLevel4,
			models.ElementsPermissionLevelHidden, models.ElementsPermissionLevelUnconfigured),
		checkOpenEnum(t, models.WebhookTypeElements, models.WebhookTypePDPSyncError),
		checkOpenEnum(t, models.RequestStatusPending, models.RequestStatusApproved,
			models.RequestStatusDenied, models.RequestStatusCanceled),
		checkOpenEnum(t, models.RequestTypeAccessRequest, models.RequestTypeOperationApproval),
	}

	p, err := surface.Read(".")
	if err != nil {
		t.Fatal(err)
	}
	var withKnown []string
	for _, item := range p.Items {
		if item.Kind == surface.Method && item.Name == "Known" {
			withKnown = append(withKnown, item.Recv)
		}
	}
	slices.Sort(withKnown)
	slices.Sort(checked)
	if !slices.Equal(withKnown, checked) {
		t.Errorf("package models has Known methods on %q, and TestOpenEnums checks %q; check "+
			"each enum in TestOpenEnums", withKnown, checked)
	}
}

// TestErrorCodesOfAReply checks that the codes that the API added to its errors decode from the
// error of a reply, each into its constant.
func TestErrorCodesOfAReply(t *testing.T) {
	for code, want := range map[string]models.ErrorCode{
		"CONDITION_SET_OVER_DEPTH":  models.ErrorCodeConditionSetOverDepth,
		"POLICY_GUARD_PROTECTED":    models.ErrorCodePolicyGuardProtected,
		"KEY_SCOPE":                 models.ErrorCodeKeyScope,
		"NOT_PROVISIONED":           models.ErrorCodeNotProvisioned,
		"POLICY_BUILD_NOT_RECORDED": models.ErrorCodePolicyBuildNotRecorded,
	} {
		body := `{"id":"req-1","title":"t","error_code":"` + code + `"}`
		var details models.ErrorDetails
		if err := wire.Decode([]byte(body), &details); err != nil {
			t.Fatalf("%s does not decode into an ErrorDetails: %v", body, err)
		}
		if details.ErrorCode != want || !details.ErrorCode.Known() {
			t.Errorf("%s decodes with the code %q, Known %t, want %q, Known", body,
				details.ErrorCode, details.ErrorCode.Known(), want)
		}
	}
}

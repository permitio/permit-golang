package enforcement

import "strings"

const (
	// Deprecated: use permit.WithDefaultTenant of v2 instead. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-26.
	DefaultTenant = "default"
	// Deprecated: v2 has no constant for it: the default of permit.WithTimeout of v2 is 30 seconds.
	// See https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-12.
	DefaultTimeout = 30
	// Deprecated: not exposed in v2, whose permit.Client.Check returns the decision as a bool and
	// permit.Client.BulkCheck as a []bool. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-10.
	AllowKey = "allow"
)

const (
	reqMethod           = "POST"
	reqContentTypeKey   = "Content-Type"
	reqContentTypeValue = "application/json"
	reqAuthKey          = "Authorization"
)

type packageName string
type sidecarPath string

const (
	mainPolicyPackage       packageName = "permit.root"
	bulkPolicyPackage       packageName = "permit.bulk"
	allTenantsPolicyPackage packageName = "permit.all_tenants"
	userPermissionsPackage  packageName = "permit.user_permissions"
)

const (
	mainPolicy       sidecarPath = "/allowed"
	bulkPolicy       sidecarPath = "/allowed/bulk"
	allTenantsPolicy sidecarPath = "/allowed/all-tenants"
	userPermissions  sidecarPath = "/user-permissions"
)

type checkOperationConfig struct {
	sidecarPath sidecarPath
	opaPath     string
}

var policyMap = map[packageName]checkOperationConfig{
	mainPolicyPackage: {
		sidecarPath: mainPolicy,
		opaPath:     strings.Replace(string(mainPolicyPackage), ".", "/", -1),
	},
	bulkPolicyPackage: {
		sidecarPath: bulkPolicy,
		opaPath:     strings.Replace(string(bulkPolicyPackage), ".", "/", -1),
	},
	allTenantsPolicyPackage: {
		sidecarPath: allTenantsPolicy,
		opaPath:     strings.Replace(string(allTenantsPolicyPackage), ".", "/", -1),
	},
	userPermissionsPackage: {
		sidecarPath: userPermissions,
		opaPath:     strings.Replace(string(userPermissionsPackage), ".", "/", -1),
	},
}

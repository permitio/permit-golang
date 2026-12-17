package rules

import . "github.com/permitio/permit-golang/pkg/enforcement" // v1: github.com/permitio/permit-golang/pkg/enforcement

var (
	_ = UserBuilder("u").Build() // v1: enforcement.UserBuilder enforcement.User.Build
	_ = DefaultTenant            // v1: enforcement.DefaultTenant
)

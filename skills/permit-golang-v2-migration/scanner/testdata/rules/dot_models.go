package rules

import . "github.com/permitio/permit-golang/pkg/models" // v1: github.com/permitio/permit-golang/pkg/models

// The model of v1 leaves PtrString out, so the scanner cannot tell what it is.
var (
	_ = PtrString("x")    // v1 missed: models.PtrString
	_ = NewUserRead().Key // v1: models.NewUserRead models.UserRead.Key
)

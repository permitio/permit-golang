package rules

import (
	"fmt"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
)

// The names of v2 and of other modules are no uses of v1.
var (
	_ = permit.New
	_ models.UserCreate
	_ = fmt.Sprint
)

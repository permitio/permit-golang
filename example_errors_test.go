package permit_test

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/permitio/permit-golang/v2"
)

// Check what failed with errors.Is and a sentinel, through any wrapping, and read the request, the
// status and the API's error details with errors.AsType, or errors.As.
func ExampleError() {
	err := fmt.Errorf("load the profile: %w", &permit.Error{
		Op:         "get_user",
		Method:     http.MethodGet,
		Route:      "/v2/facts/{proj_id}/{env_id}/users/{user_id}",
		StatusCode: http.StatusNotFound,
		Code:       "NOT_FOUND",
		Title:      "Not Found",
		Detail:     "no user with the key alice",
		RequestID:  "8f2c1d",
	})

	switch {
	case errors.Is(err, permit.ErrNotFound):
		fmt.Println("no such user: create it")
	case errors.Is(err, permit.ErrRateLimited):
		fmt.Println("slow down and retry")
	}

	if permitErr, ok := errors.AsType[*permit.Error](err); ok {
		fmt.Println(permitErr.Op, permitErr.Method, permitErr.Route)
		fmt.Println(permitErr.StatusCode, permitErr.Code, permitErr.RequestID)
		fmt.Println(permitErr.Detail)
	}
	// Output:
	// no such user: create it
	// get_user GET /v2/facts/{proj_id}/{env_id}/users/{user_id}
	// 404 NOT_FOUND 8f2c1d
	// no user with the key alice
}

// Read the fields that the API did not accept from an error that matches ErrValidation.
func ExampleError_validation() {
	err := fmt.Errorf("add the user: %w", &permit.Error{
		Op:         "create_user",
		Method:     http.MethodPost,
		Route:      "/v2/facts/{proj_id}/{env_id}/users",
		StatusCode: http.StatusUnprocessableEntity,
		Detail:     "body.email: value is not a valid email address",
		Validation: []permit.ValidationError{{
			Loc:  []string{"body", "email"},
			Msg:  "value is not a valid email address",
			Type: "value_error.email",
		}},
	})

	permitErr, ok := errors.AsType[*permit.Error](err)
	if ok && errors.Is(err, permit.ErrValidation) {
		for _, field := range permitErr.Validation {
			fmt.Printf("%s: %s (%s)\n", strings.Join(field.Loc, "."), field.Msg, field.Type)
		}
	}
	// Output:
	// body.email: value is not a valid email address (value_error.email)
}

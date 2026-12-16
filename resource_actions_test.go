package permit

import (
	"context"
	"errors"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/models"
)

// TestResourceActionAttributeFilters checks that a filter that is not valid, here the second, is an
// error that matches ErrInvalidConfig and names the rule and the place of the filter, from List
// and once from All, and that neither sends a request, not even the lookup of the scope; and that
// after Close, both return ErrClosed instead.
func TestResourceActionAttributeFilters(t *testing.T) {
	api := mockpermit.NewAPI(t)
	c := projectClient(t, api)
	opts := &ResourceActionsListOptions{
		Attributes: []AttributeFilter{AttributeEquals("risk", "low"), {}},
	}
	errs := func() []error {
		_, err := c.ResourceActions.List(t.Context(), "document", opts)
		_, allErrs := collect(t, c.ResourceActions.All(t.Context(), "document", opts))
		return append(allErrs, err)
	}
	want := (&configError{
		setting: opListResourceActions + ": attribute filter 2",
		rule:    validate.ListAttributeFilterNameEmpty,
	}).Error()
	got := errs()
	if len(got) != 2 || !errors.Is(got[0], ErrInvalidConfig) || got[0].Error() != want ||
		!errors.Is(got[1], ErrInvalidConfig) || got[1].Error() != want {
		t.Errorf("All and List returned %v, want %s from each", got, want)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	got = errs()
	if len(got) != 2 || !errors.Is(got[0], ErrClosed) || !errors.Is(got[1], ErrClosed) {
		t.Errorf("after Close, All and List returned %v, want ErrClosed from each", got)
	}
	api.AssertUntouched()
}

// TestResourceActionBodies checks the bodies of Create and Update byte for byte against the
// golden files in testdata/golden: a create with the required fields only, one with empty
// attributes, which sends {}, and one with every field, with values that an encoder may change:
// 2^53+1, a line separator and <, > and &; the zero update, which sends {}; an update that sends
// null for the description and the attributes; one that sends an empty description and empty
// attributes; and one that sets every field.
func TestResourceActionBodies(t *testing.T) {
	attributes := models.Attributes{"n": fixtures.TwoPow53Plus1, "s": "<a>&b"}
	description := "a" + fixtures.LineSeparator + "b"
	create := func(action models.ResourceActionCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.ResourceActions.Create(ctx, "r", action)
			return err
		}
	}
	update := func(change models.ResourceActionUpdate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.ResourceActions.Update(ctx, "r", "a", change)
			return err
		}
	}
	checkGoldenBodies(t, map[string]goldenCall{
		"create_resource_action.required": create(models.ResourceActionCreate{Key: "r", Name: "R"}),
		"create_resource_action.empty-attributes": create(models.ResourceActionCreate{
			Key: "r", Name: "R", Attributes: models.Attributes{},
		}),
		"create_resource_action.every-field": create(models.ResourceActionCreate{
			Key: "r", Name: "<R> & S", Description: description, Attributes: attributes,
		}),
		"update_resource_action.unset": update(models.ResourceActionUpdate{}),
		"update_resource_action.null": update(models.ResourceActionUpdate{
			Description: models.Null[string](), Attributes: models.Null[models.Attributes](),
		}),
		"update_resource_action.empty-values": update(models.ResourceActionUpdate{
			Name: "R", Description: models.Some(""),
			Attributes: models.Some(models.Attributes{}),
		}),
		"update_resource_action.values": update(models.ResourceActionUpdate{
			Name: "<R> & S", Description: models.Some(description),
			Attributes: models.Some(attributes),
		}),
	})
}

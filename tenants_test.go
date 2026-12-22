package permit

import (
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/models"
)

// listTenantsRoute is the route of the list of the tenants, as mockpermit.Server.Handle takes it.
const listTenantsRoute = "GET /v2/facts/{proj_id}/{env_id}/tenants"

// TestTenantsListReturnsTheError checks that a 500 to List is an *Error with the status, and no
// page, and that All yields it once: v1 returned an empty list without an error for it before
// v1.3.0.
func TestTenantsListReturnsTheError(t *testing.T) {
	const status = http.StatusInternalServerError
	api := mockpermit.NewAPI(t)
	reply := mockpermit.Reply{Status: status, Body: `{"detail":"no"}`}
	api.Handle(listTenantsRoute, reply, reply)
	c := resourceClient(t, api, WithRetry(RetryPolicy{}))
	page, err := c.Tenants.List(t.Context(), nil)
	if e := mustError(t, err); page != nil || e.StatusCode != status {
		t.Errorf("List returned %+v and %v, want no page and the error of the 500", page, err)
	}
	items, errs := collect(t, c.Tenants.All(t.Context(), nil))
	if len(items) != 0 || len(errs) != 1 || mustError(t, errs[0]).StatusCode != status {
		t.Errorf("All yielded %d tenants and the errors %v, want the error of the 500 once",
			len(items), errs)
	}
}

// TestTenantAttributeFilters checks the query of a list with an attribute filter of each type of
// value: the names are sorted, the name and the value are escaped, an empty value stays, and a
// float64 is in digits, without an exponent, and without the sign of a negative zero.
func TestTenantAttributeFilters(t *testing.T) {
	api := mockpermit.NewAPI(t)
	api.Handle(listTenantsRoute, mockpermit.Reply{Body: `[]`})
	_, err := resourceClient(t, api).Tenants.List(t.Context(), &TenantsListOptions{
		Attributes: []AttributeFilter{
			AttributeEquals("on", true), AttributeEquals("off", false), AttributeEquals("n", -3),
			AttributeEquals("big", fixtures.TwoPow53Plus1), AttributeEquals("none", ""),
			AttributeEquals("huge", 1e21), AttributeEquals("zero", fixtures.NegativeZero()),
			AttributeEquals("tiny", 1e-7), AttributeEquals("a b&c", "x=y&z é"),
		},
	})
	if err != nil {
		t.Fatalf("List returned %v", err)
	}
	want := "attr_a+b%26c=x%3Dy%26z+%C3%A9&attr_big=9007199254740993&" +
		"attr_huge=1000000000000000000000&attr_n=-3&attr_none=&attr_off=false&attr_on=true&" +
		"attr_tiny=0.0000001&attr_zero=0"
	if got := queries(api); !slices.Equal(got, []string{want}) {
		t.Errorf("List sent the queries %q, want %q", got, want)
	}
}

// TestTenantsRejectAnInvalidFilter checks that List and All return the error of an attribute
// filter that is not valid, one without a name or of an infinite number, which All yields once,
// and send nothing, not even the lookup of the scope.
func TestTenantsRejectAnInvalidFilter(t *testing.T) {
	for _, tc := range []struct {
		filter AttributeFilter
		rule   validate.Rule
	}{
		{AttributeFilter{}, validate.ListAttributeFilterNameEmpty},
		{AttributeEquals("n", math.Inf(1)), validate.ListAttributeFilterNotFinite},
		{AttributeEquals("n", math.Inf(-1)), validate.ListAttributeFilterNotFinite},
	} {
		api := mockpermit.NewAPI(t)
		s := projectClient(t, api).Tenants
		opts := &TenantsListOptions{
			Attributes: []AttributeFilter{AttributeEquals("a", 1), tc.filter},
		}
		page, err := s.List(t.Context(), opts)
		items, errs := collect(t, s.All(t.Context(), opts))
		if page != nil || items != nil || len(errs) != 1 {
			t.Errorf("with the filter %+v, List returned %+v, and All yielded %v and the errors "+
				"%v, want one error", tc.filter, page, items, errs)
		}
		want := (&configError{
			setting: "list_tenants: attribute filter 2", rule: tc.rule,
		}).Error()
		for _, err := range append(errs, err) {
			if !errors.Is(err, ErrInvalidConfig) || err.Error() != want {
				t.Errorf("with the filter %+v, the call returned %v, want %s", tc.filter, err, want)
			}
		}
		api.AssertUntouched()
	}
}

// TestTenantBodies checks, byte for byte against golden files, the bodies of Create and Update that
// the wire cases do not send: the zero tenant, which sends the key and the name, empty, and leaves
// the others out; one with the empty attributes {}, which it sends; and an update whose Optional
// fields are unset, null and empty, each of which the API reads as another change.
func TestTenantBodies(t *testing.T) {
	create := func(tenant models.TenantCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.Tenants.Create(ctx, tenant)
			return err
		}
	}
	update := func(change models.TenantUpdate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.Tenants.Update(ctx, "tenant-a", change)
			return err
		}
	}
	checkGoldenBodies(t, map[string]goldenCall{
		"create_tenant.zero": create(models.TenantCreate{}),
		"create_tenant.empty-attributes": create(models.TenantCreate{
			Key: "tenant-a", Name: "Tenant A", Attributes: models.Attributes{},
		}),
		"update_tenant.unset": update(models.TenantUpdate{}),
		"update_tenant.null": update(models.TenantUpdate{
			Description: models.Null[string](), Attributes: models.Null[models.Attributes](),
		}),
		"update_tenant.empty": update(models.TenantUpdate{
			Description: models.Some(""), Attributes: models.Some(models.Attributes{}),
		}),
	})
}

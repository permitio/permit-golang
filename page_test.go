package permit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"math"
	"net/http"
	"reflect"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/internal/wire"
)

// opPaged is the test-only list operation of the page tests: its largest per_page is 30.
var opPaged = rest.Op{
	ID: "test_paged", Method: http.MethodGet, Route: rest.TestPrefix + "paged",
	Idempotent: true, KeyLevel: rest.EnvironmentLevel, MaxPerPage: 30,
	ResponseModel: "TestObject",
}

// paged is the request of opPaged, without a query.
var paged = request{op: opPaged.ID, target: apiTarget}

// pageClient returns a test client with opPaged whose URLs point at api, with mockpermit's API
// key.
func pageClient(t *testing.T, api *mockpermit.Server) *Client {
	t.Helper()
	clearEnv(t)
	return newTestClient(t, []Option{
		WithAPIKey(mockpermit.APIKey), WithAPIURL(api.URL), WithPDPURL(api.URL),
	}, opPaged)
}

// objects returns the test objects k<from> to k<to-1>, an empty list when to is from.
func objects(from, to int) []testObject {
	items := make([]testObject, 0, to-from)
	for i := from; i < to; i++ {
		items = append(items, testObject{Key: "k" + strconv.Itoa(i)})
	}
	return items
}

// arrayOf returns a reply whose body is the JSON array of items, of any type of item, for the
// tests of every list.
func arrayOf[T any](t *testing.T, items []T) mockpermit.Reply {
	t.Helper()
	body, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	return mockpermit.Reply{Body: string(body)}
}

// pageOf returns a reply whose body is the paginated object that holds items in data, of any type
// of item, followed by counts, the members of the counts, such as `,"page_count":2`.
func pageOf[T any](t *testing.T, items []T, counts string) mockpermit.Reply {
	t.Helper()
	return mockpermit.Reply{Body: `{"data":` + arrayOf(t, items).Body + counts + `}`}
}

// collect ranges over seq, the iterator of an All method or of all, to its end, and returns the
// items and the errors it yields, for the tests of every iterator. It fails the test when seq
// yields an item that is not the zero T with an error, or anything after an error.
func collect[T any](t *testing.T, seq iter.Seq2[T, error]) ([]T, []error) {
	t.Helper()
	var (
		items []T
		errs  []error
	)
	for item, err := range seq {
		if len(errs) > 0 {
			t.Errorf("the iterator yielded %+v and %v after the error %v", item, err, errs[0])
		}
		if err != nil {
			if !reflect.ValueOf(&item).Elem().IsZero() {
				t.Errorf("the iterator yielded the item %+v with the error %v", item, err)
			}
			errs = append(errs, err)
			continue
		}
		items = append(items, item)
	}
	return items, errs
}

// counted ranges over seq, as collect does, and returns the number of items and the errors that
// it yields, for the tests of iterators of any type of item.
func counted[T any](t *testing.T, seq iter.Seq2[T, error]) (int, []error) {
	t.Helper()
	items, errs := collect(t, seq)
	return len(items), errs
}

// queries returns the query of each request that server received, in order.
func queries(server *mockpermit.Server) []string {
	var got []string
	for _, r := range server.Requests() {
		got = append(got, r.RawQuery)
	}
	return got
}

// TestAllReadsEveryPage checks the items that all yields and the pages that it asks for, one after
// the other from the page of the options, each with their per_page as given or with the largest of
// the route, 30. It reads:
//   - up to the first empty page when the replies do not report a total_count on each page, also
//     past a page with fewer items than it asked for and past a page_count, which the API sends as
//     the number of items on the page;
//   - up to the page whose items reach the total_count of its reply, when the loop started at the
//     first page; and up to the empty page from a later one, which does not tell how many items the
//     pages before it hold, and after replies whose total_count is below the items read;
//   - past one page that repeats the page before it, as through a newest-first list that gains a
//     page of items during the loop, and up to the second such page in a row, which is how a route
//     that ignores the page number answers.
func TestAllReadsEveryPage(t *testing.T) {
	array := func(from, to int) mockpermit.Reply { return arrayOf(t, objects(from, to)) }
	page := func(from, to int, total string) mockpermit.Reply {
		return pageOf(t, objects(from, to), total+`,"page_count":`+strconv.Itoa(to-from))
	}
	const of4, of5, of7, of8 = `,"total_count":4`, `,"total_count":5`, `,"total_count":7`,
		`,"total_count":8`
	two := ListOptions{PerPage: 2}
	for _, tc := range []struct {
		name    string
		opts    ListOptions
		replies []mockpermit.Reply
		want    []testObject
	}{
		{
			name:    "arrays",
			replies: []mockpermit.Reply{array(0, 30), array(30, 31), array(0, 0)},
			want:    objects(0, 31),
		},
		{
			name:    "arrays from page 2",
			opts:    ListOptions{Page: 2},
			replies: []mockpermit.Reply{array(30, 31), array(0, 0)},
			want:    objects(30, 31),
		},
		{
			name:    "a per_page above the largest, and arrays with fewer items",
			opts:    ListOptions{PerPage: 100},
			replies: []mockpermit.Reply{array(0, 10), array(10, 20), array(0, 0)},
			want:    objects(0, 20),
		},
		{
			name: "a page_count alone",
			opts: two,
			replies: []mockpermit.Reply{
				page(0, 2, ""), page(2, 4, ""), page(4, 6, ""), page(6, 7, ""), page(0, 0, ""),
			},
			want: objects(0, 7),
		},
		{
			name: "a total_count",
			opts: two,
			replies: []mockpermit.Reply{
				page(0, 2, of7), page(2, 4, of7), page(4, 6, of7), page(6, 7, of7),
			},
			want: objects(0, 7),
		},
		{
			name:    "a total_count and pages with fewer items",
			opts:    ListOptions{PerPage: 100},
			replies: []mockpermit.Reply{page(0, 2, of5), page(2, 4, of5), page(4, 5, of5)},
			want:    objects(0, 5),
		},
		{
			name:    "a total_count on the first page alone",
			opts:    two,
			replies: []mockpermit.Reply{page(0, 2, of4), page(2, 4, ""), page(0, 0, "")},
			want:    objects(0, 4),
		},
		{
			name:    "a total_count that grows",
			opts:    two,
			replies: []mockpermit.Reply{page(0, 2, of4), page(2, 4, of5), page(4, 5, of5)},
			want:    objects(0, 5),
		},
		{
			name: "a total_count below the items read",
			opts: two,
			replies: []mockpermit.Reply{
				page(0, 2, `,"total_count":0`), page(2, 4, `,"total_count":0`),
				page(0, 0, `,"total_count":0`),
			},
			want: objects(0, 4),
		},
		{
			name: "a total_count from page 2, after a first page with fewer items",
			opts: ListOptions{Page: 2, PerPage: 2},
			replies: []mockpermit.Reply{
				page(1, 3, of8), page(3, 5, of8), page(5, 7, of8), page(7, 8, of8), page(0, 0, of8),
			},
			want: objects(1, 8),
		},
		{
			name:    "a total_count that the items from page 2 on reach",
			opts:    ListOptions{Page: 2, PerPage: 2},
			replies: []mockpermit.Reply{page(2, 4, of4), page(4, 6, of4), page(0, 0, of4)},
			want:    objects(2, 6),
		},
		{
			name:    "a page that repeats",
			opts:    two,
			replies: []mockpermit.Reply{array(0, 2), array(0, 2), array(2, 4), array(0, 0)},
			want:    objects(0, 4),
		},
		{
			name:    "a later page that repeats twice",
			opts:    two,
			replies: []mockpermit.Reply{array(0, 2), array(2, 4), array(2, 4), array(2, 4)},
			want:    objects(0, 4),
		},
		{
			name: "two pages that repeat, not in a row",
			opts: two,
			replies: []mockpermit.Reply{
				array(0, 2), array(0, 2), array(2, 4), array(2, 4), array(4, 6), array(0, 0),
			},
			want: objects(0, 6),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(route(opPaged), tc.replies...)
			items, errs := collect(t, all[testObject](t.Context(), pageClient(t, api), paged,
				arrayOrPageShape, tc.opts))
			if diff := cmp.Diff(tc.want, items); diff != "" || errs != nil {
				t.Errorf("all yielded the errors %v and items that differ (-want +got):\n%s",
					errs, diff)
			}
			first, perPage := max(tc.opts.Page, 1), tc.opts.PerPage
			if perPage == 0 {
				perPage = 30
			}
			var want []string
			for i := range tc.replies {
				want = append(want, fmt.Sprintf("page=%d&per_page=%d", first+i, perPage))
			}
			if diff := cmp.Diff(want, queries(api)); diff != "" {
				t.Errorf("the queries differ (-want +got):\n%s", diff)
			}
		})
	}
}

// TestAllSendsNoRequestAfterABreak checks that a loop that stops at the last item of a page sends
// no request for the next one: all reads no page ahead.
func TestAllSendsNoRequestAfterABreak(t *testing.T) {
	api := mockpermit.NewAPI(t)
	api.Handle(route(opPaged), arrayOf(t, objects(0, 30)))
	read := 0
	for _, err := range all[testObject](t.Context(), pageClient(t, api), paged, arrayShape,
		ListOptions{}) {
		if err != nil {
			t.Fatalf("all yielded %v", err)
		}
		read++
		if read == 30 {
			break
		}
	}
	if diff := cmp.Diff([]string{"page=1&per_page=30"}, queries(api)); diff != "" {
		t.Errorf("a loop that stops at item %d sent queries that differ (-want +got):\n%s", read,
			diff)
	}
}

// TestAllStopsWhenTheContextEnds checks that a context that ends between two pages ends the
// list with an error that matches the context's error, and that the next page is not sent.
func TestAllStopsWhenTheContextEnds(t *testing.T) {
	api := mockpermit.NewAPI(t)
	api.Handle(route(opPaged), arrayOf(t, objects(0, 30)))
	c := pageClient(t, api)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var read int
	var errs []error
	for _, err := range all[testObject](ctx, c, paged, arrayShape, ListOptions{}) {
		if err != nil {
			errs = append(errs, err)
			continue
		}
		read++
		if read == 30 {
			cancel()
		}
	}
	if read != 30 || len(errs) != 1 || !errors.Is(errs[0], context.Canceled) {
		t.Errorf("all yielded %d items and the errors %v, want 30 items and context.Canceled",
			read, errs)
	}
	if diff := cmp.Diff([]string{"page=1&per_page=30"}, queries(api)); diff != "" {
		t.Errorf("the queries differ (-want +got):\n%s", diff)
	}
}

// TestAllGivesEachPageItsOwnTimeout checks that the client's timeout bounds each page, not the
// whole loop: a loop that spends longer than the timeout on the items of a page still reads the
// next page.
func TestAllGivesEachPageItsOwnTimeout(t *testing.T) {
	const timeout = 10 * time.Second
	c, _ := scriptedClient(t, []step{
		{status: http.StatusOK, body: arrayOf(t, objects(0, 1)).Body},
		{status: http.StatusOK, body: arrayOf(t, objects(1, 2)).Body},
		{status: http.StatusOK, body: "[]"},
	}, WithTimeout(timeout))
	synctest.Test(t, func(t *testing.T) {
		var items []testObject
		for item, err := range all[testObject](t.Context(), c,
			request{op: opList.ID, target: apiTarget}, arrayShape, ListOptions{}) {
			if err != nil {
				t.Fatalf("all yielded %v after %d items", err, len(items))
			}
			items = append(items, item)
			time.Sleep(timeout + time.Second)
		}
		if diff := cmp.Diff(objects(0, 2), items); diff != "" {
			t.Errorf("all yielded items that differ (-want +got):\n%s", diff)
		}
	})
}

// TestListPage checks the page that listPage returns and the query it sends: page and per_page
// only when the options set them, per_page as given, after the request's own parameters, which
// stay as they were. Page holds the page and per_page that the call asked for, the first page
// for a Page of 0, and the counts when the reply reports them.
func TestListPage(t *testing.T) {
	data := []testObject{{Key: "a"}, {Key: "b"}}
	for _, tc := range []struct {
		name      string
		opts      ListOptions
		body      string
		wantQuery string
		want      Page[testObject]
	}{
		{
			name: "an array with no options", body: `[{"key":"a"},{"key":"b"}]`,
			wantQuery: "search=x", want: Page[testObject]{Data: data, Page: 1},
		},
		{
			name: "a page with counts", opts: ListOptions{Page: 2, PerPage: 1000},
			body:      `{"data":[{"key":"a"},{"key":"b"}],"total_count":1002,"page_count":2}`,
			wantQuery: "page=2&per_page=1000&search=x",
			want: Page[testObject]{
				Data: data, Page: 2, PerPage: 1000, TotalCount: new(1002), PageCount: new(2),
			},
		},
		{
			name: "an empty page without counts", opts: ListOptions{PerPage: 5},
			body: `{"data":[]}`, wantQuery: "per_page=5&search=x",
			want: Page[testObject]{Data: []testObject{}, Page: 1, PerPage: 5},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(route(opPaged), mockpermit.Reply{Body: tc.body})
			var query wire.Query
			query.AddString("search", new("x"))
			r := request{op: opPaged.ID, target: apiTarget, query: &query}
			got, err := listPage[testObject](t.Context(), pageClient(t, api), r,
				arrayOrPageShape, tc.opts)
			if err != nil {
				t.Fatalf("listPage returned %v", err)
			}
			if diff := cmp.Diff(&tc.want, got); diff != "" {
				t.Errorf("listPage returned a page that differs (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]string{tc.wantQuery}, queries(api)); diff != "" {
				t.Errorf("the query differs (-want +got):\n%s", diff)
			}
			if query.Encode() != "search=x" {
				t.Errorf("listPage changed the request's query to %q", query.Encode())
			}
		})
	}
}

// TestAttributeFilterValues checks the parameter that addAttributeFilters adds for a value at the
// edges of its type: an int of 0, an int64 at its limits, and a float64 with every digit, without
// a fraction, at its largest and at its smallest above zero.
func TestAttributeFilterValues(t *testing.T) {
	for _, tc := range []struct {
		filter AttributeFilter
		want   string
	}{
		{AttributeEquals("k", 0), "attr_k=0"},
		{AttributeEquals("k", int64(math.MaxInt64)), "attr_k=9223372036854775807"},
		{AttributeEquals("k", int64(math.MinInt64)), "attr_k=-9223372036854775808"},
		{AttributeEquals("k", 0.1), "attr_k=0.1"},
		{AttributeEquals("k", 1.0), "attr_k=1"},
		{AttributeEquals("k", math.MaxFloat64), "attr_k=1.7976931348623157e%2B308"},
		{AttributeEquals("k", math.SmallestNonzeroFloat64), "attr_k=5e-324"},
	} {
		query := &wire.Query{}
		if err := addAttributeFilters(query, "op", []AttributeFilter{tc.filter}); err != nil {
			t.Errorf("%+v: addAttributeFilters returned %v", tc.filter, err)
		}
		if got := query.Encode(); got != tc.want {
			t.Errorf("%+v: the query is %q, want %q", tc.filter, got, tc.want)
		}
	}
}

// TestAttributeFiltersThatAreNotValid checks the rule and the place of the filter that the error
// of addAttributeFilters names, and that the query then holds no filter: a filter that breaks two
// rules gets the first of name-empty, not-finite and repeated, and a repeat is a name that an
// earlier filter has, whatever the type and the value of either.
func TestAttributeFiltersThatAreNotValid(t *testing.T) {
	valid := AttributeEquals("a", 1.0)
	for _, tc := range []struct {
		name    string
		filters []AttributeFilter
		place   int
		rule    validate.Rule
	}{
		{
			"an empty name and NaN",
			[]AttributeFilter{AttributeEquals("", math.NaN())},
			1, validate.ListAttributeFilterNameEmpty,
		},
		{
			"NaN for the name of an earlier filter",
			[]AttributeFilter{valid, AttributeEquals("a", math.NaN())},
			2, validate.ListAttributeFilterNotFinite,
		},
		{
			"a repeat after another name",
			[]AttributeFilter{valid, AttributeEquals("b", "x"), AttributeEquals("a", true)},
			3, validate.ListAttributeFilterRepeated,
		},
		{
			"a repeat of the same value",
			[]AttributeFilter{valid, valid},
			2, validate.ListAttributeFilterRepeated,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query := &wire.Query{}
			err := addAttributeFilters(query, "op", tc.filters)
			want := &configError{
				setting: "op: attribute filter " + strconv.Itoa(tc.place), rule: tc.rule,
			}
			if !errors.Is(err, ErrInvalidConfig) || err.Error() != want.Error() {
				t.Errorf("addAttributeFilters returned %v, want %v", err, want)
			}
			if got := query.Encode(); got != "" {
				t.Errorf("the query is %q, want no filter", got)
			}
		})
	}
}

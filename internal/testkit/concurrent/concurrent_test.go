package concurrent

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/permitio/permit-golang/v2/internal/testkit/faketb"
)

// TestRunStartsTheCallsTogether checks that every call runs at the same time as the others:
// each waits until all have started, which deadlocks unless they run together.
func TestRunStartsTheCallsTogether(t *testing.T) {
	const n = 16
	var mu sync.Mutex
	var called []int
	allStarted := make(chan struct{})
	err := Run(t, n, 10*time.Second, func(ctx context.Context, i int) error {
		mu.Lock()
		called = append(called, i)
		if len(called) == n {
			close(allStarted)
		}
		mu.Unlock()
		select {
		case <-allStarted:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	if err != nil {
		t.Fatalf("Run() = %v, want nil", err)
	}
	slices.Sort(called)
	for i, got := range called {
		if got != i {
			t.Fatalf("Run called %v, want each of 0 to %d once", called, n-1)
		}
	}
}

// TestRunReturnsTheLowestFailedCall checks that Run waits for every call, even after one failed,
// and returns the error of the failed call with the lowest index.
func TestRunReturnsTheLowestFailedCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		errFirst, errSecond := errors.New("first"), errors.New("second")
		slowReturned := false
		err := Run(t, 5, 10*time.Second, func(_ context.Context, i int) error {
			switch i {
			case 1:
				return errFirst
			case 3:
				return errSecond
			case 4:
				time.Sleep(time.Second)
				slowReturned = true
			}
			return nil
		})
		if !errors.Is(err, errFirst) || err.Error() != "call 1 of 5: first" {
			t.Errorf("Run() = %v, want call 1's error, wrapped", err)
		}
		if !slowReturned {
			t.Error("Run returned before every call had returned")
		}
	})
}

// TestRunFailsWhenACallNeverReturns checks that Run fails the test at the timeout, names the calls
// that still run, and cancels their context.
func TestRunFailsWhenACallNeverReturns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ft := faketb.New(t)
		var canceled atomic.Int32
		start := time.Now()
		returned := ft.Run(func() {
			_ = Run(ft, 4, time.Minute, func(ctx context.Context, i int) error {
				if i == 0 || i == 2 {
					<-ctx.Done()
					canceled.Add(1)
				}
				return nil
			})
		})
		if elapsed := time.Since(start); returned || elapsed != time.Minute {
			t.Errorf("Run returned: %t after %v, want it to end the test at the timeout, 1m",
				returned, elapsed)
		}
		want := []string{"concurrent: 2 of 4 calls did not return within 1m0s: call 0, call 2"}
		if got := ft.Take(); !slices.Equal(got, want) {
			t.Errorf("Run reported %q, want %q", got, want)
		}
		synctest.Wait()
		if got := canceled.Load(); got != 2 {
			t.Errorf("%d calls saw their context canceled after Run failed the test, want 2", got)
		}
	})
}

// TestRunChecksItsArguments checks the arguments that Run refuses, and that one call is enough.
func TestRunChecksItsArguments(t *testing.T) {
	ok := func(context.Context, int) error { return nil }
	for name, tt := range map[string]struct {
		n       int
		timeout time.Duration
		fn      func(context.Context, int) error
		// want is what Run got, or empty when it takes the arguments.
		want string
	}{
		"one call":    {1, time.Minute, ok, ""},
		"no calls":    {0, time.Second, ok, "n = 0, timeout = 1s and a nil function: false"},
		"no timeout":  {1, 0, ok, "n = 1, timeout = 0s and a nil function: false"},
		"no function": {1, time.Second, nil, "n = 1, timeout = 1s and a nil function: true"},
	} {
		t.Run(name, func(t *testing.T) {
			ft := faketb.New(t)
			returned := ft.Run(func() { _ = Run(ft, tt.n, tt.timeout, tt.fn) })
			var want []string
			if tt.want != "" {
				want = []string{"concurrent: Run needs n of 1 or more, a positive timeout and a " +
					"function; got " + tt.want}
			}
			if got := ft.Take(); returned != (want == nil) || !slices.Equal(got, want) {
				t.Errorf("Run returned: %t and reported %q, want %t and %q", returned, got,
					want == nil, want)
			}
		})
	}
}

// TestDrainReturned checks that drainReturned records every result that is waiting and does not
// wait for another, so that Run does not name a call that returned as the timeout passed.
func TestDrainReturned(t *testing.T) {
	results := make(chan result, 3)
	results <- result{i: 2}
	results <- result{i: 0, err: context.Canceled}
	var recorded []result
	got := drainReturned(results, func(r result) { recorded = append(recorded, r) })
	want := []result{{i: 2}, {i: 0, err: context.Canceled}}
	if got != 2 || !slices.Equal(recorded, want) {
		t.Errorf("drainReturned() = %d and recorded %v, want 2 and %v", got, recorded, want)
	}
}

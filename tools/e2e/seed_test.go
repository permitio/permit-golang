//go:build e2e

package e2e

import (
	"net/http"
	"testing"
	"time"

	"github.com/permitio/permit-golang/v2/tools/e2e/framework"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework/seed"
)

// TestSeedBuilder runs the calls of the seed builder that a relationship tuple needs, which no
// scenario seeds, offline against the fake of the dry run, which serves the routes of the control
// plane's spec and checks each body, the bodies of the teardowns too, with the structural walker
// of tools/drift. The ledger holds the scratch environment and each seed object; the run
// reconciles it, and the fake holds no object of the run after the teardown, as tearDownRun says.
func TestSeedBuilder(t *testing.T) {
	f := startFake(t)
	api, err := framework.NewAPI(f.URL(), dryRunProjectKey, &http.Client{Timeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	ledger := newLedger(t.Name())
	var env framework.Environment
	t.Cleanup(func() {
		tearDownRun(t, ledger, f, env.ID, func(reason string) { markBroken(t, "%s", reason) })
	})
	env, err = framework.CreateEnvironment(ctx, api, ledger, dryRunProject, string(dryRunPrefix))
	if err != nil {
		t.Fatal(err)
	}
	b := seed.New(api, ledger, env)
	for _, call := range []func() error{
		func() error {
			return b.Resource(ctx, seed.Resource{Key: "document", Actions: []string{"read"}})
		},
		func() error { return b.Resource(ctx, seed.Resource{Key: "folder"}) },
		func() error {
			return b.Relation(ctx, seed.Relation{
				Resource: "document", Key: "parent", SubjectResource: "folder",
			})
		},
		func() error { return b.Tenant(ctx, "t1") },
		func() error {
			return b.Instance(ctx, seed.Instance{Resource: "document", Key: "doc-1", Tenant: "t1"})
		},
		func() error {
			return b.Instance(ctx, seed.Instance{Resource: "folder", Key: "f1", Tenant: "t1"})
		},
		func() error {
			return b.Tuple(ctx, seed.Tuple{
				Subject: "folder:f1", Relation: "parent", Object: "document:doc-1", Tenant: "t1",
			})
		},
	} {
		if err := call(); err != nil {
			t.Fatal(err)
		}
	}
	if got := ledger.Counts(); got != (framework.Counts{Registered: 8}) {
		t.Errorf("the ledger holds %v, want the environment and 7 objects", got)
	}
}

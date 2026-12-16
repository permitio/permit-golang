//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/internal/testhook"
	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/models"
	"github.com/permitio/permit-golang/v2/tools/drift"
	"github.com/permitio/permit-golang/v2/tools/e2e/fake"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework"
)

// teardownTimeout bounds the teardown of a suite.
const teardownTimeout = 5 * time.Minute

// scenario is a scenario of the cloud lane, which runs in the suite's scratch environment.
type scenario struct {
	name string

	// methods are the public methods that the scenario covers, such as Client.Scope.
	// TestE2ESurfaceComplete counts such a method as cloud when the scenario's dry run sends
	// each of the method's operations.
	methods []string

	// pdp is the PDP that the scenario needs: everyPDP for a scenario that every leg runs, or
	// the kind of the PDP of the legs that run it, which selects reads.
	pdp pdpKind

	// run returns the body of the scenario's subtest in the suite s.
	run func(s *suite) func(t *testing.T)
}

// cloudScenarios are the scenarios of the cloud lane.
var cloudScenarios = []scenario{
	{name: "scope_single_flight", methods: []string{"Client.Scope"}, run: scopeSingleFlight},
	{name: "unauthorized_key", methods: []string{"Client.Scope"}, run: unauthorizedKey},
	{name: "get_project", methods: []string{"ProjectsService.Get"}, run: getProject},
	{
		name: "environment_lifecycle", methods: []string{
			"EnvironmentsService.Create", "EnvironmentsService.Get", "EnvironmentsService.List",
			"EnvironmentsService.All", "EnvironmentsService.Update", "EnvironmentsService.Delete",
		},
		run: environmentLifecycle,
	},
	{
		name: "environment_stats_and_copy", methods: []string{
			"EnvironmentsService.Stats", "EnvironmentsService.Copy",
			"EnvironmentsService.CopyAsync", "EnvironmentsService.CopyResult",
		},
		run: environmentStatsAndCopy,
	},
	{
		name: "get_environment_key", methods: []string{"APIKeysService.GetEnvironmentKey"},
		run: getEnvironmentKey,
	},
	{
		name: "resource_lifecycle", methods: []string{
			"ResourcesService.Create", "ResourcesService.Get", "ResourcesService.List",
			"ResourcesService.All", "ResourcesService.Replace", "ResourcesService.Update",
			"ResourcesService.Delete",
		},
		run: resourceLifecycle,
	},
	{
		name: "tenant_lifecycle", methods: []string{
			"TenantsService.Create", "TenantsService.Get", "TenantsService.List",
			"TenantsService.All", "TenantsService.Update", "TenantsService.Delete",
			"TenantsService.AddUser", "TenantsService.ListUsers", "TenantsService.AllUsers",
			"TenantsService.RemoveUser",
		},
		run: tenantLifecycle,
	},
	{
		name: "resource_action_lifecycle", methods: []string{
			"ResourceActionsService.Create", "ResourceActionsService.Get",
			"ResourceActionsService.List", "ResourceActionsService.All",
			"ResourceActionsService.Update", "ResourceActionsService.Delete",
		},
		run: resourceActionLifecycle,
	},
	{
		name: "resource_action_group_lifecycle", methods: []string{
			"ResourceActionGroupsService.Create", "ResourceActionGroupsService.Get",
			"ResourceActionGroupsService.List", "ResourceActionGroupsService.All",
			"ResourceActionGroupsService.Update", "ResourceActionGroupsService.Delete",
		},
		run: resourceActionGroupLifecycle,
	},
	{
		name: "resource_attribute_lifecycle", methods: []string{
			"ResourceAttributesService.Create", "ResourceAttributesService.Get",
			"ResourceAttributesService.List", "ResourceAttributesService.All",
			"ResourceAttributesService.Update", "ResourceAttributesService.Delete",
		},
		run: resourceAttributeLifecycle,
	},
	{
		name: "resource_relation_lifecycle", methods: []string{
			"ResourceRelationsService.Create", "ResourceRelationsService.Get",
			"ResourceRelationsService.List", "ResourceRelationsService.All",
			"ResourceRelationsService.Delete",
		},
		run: resourceRelationLifecycle,
	},
	{
		name: "role_lifecycle", methods: []string{
			"RolesService.Create", "RolesService.Get", "RolesService.List", "RolesService.All",
			"RolesService.Ancestors", "RolesService.Descendants", "RolesService.Update",
			"RolesService.AssignPermissions", "RolesService.RemovePermissions",
			"RolesService.BulkReplace", "RolesService.Delete",
		},
		run: roleLifecycle,
	},
	{
		name: "resource_role_lifecycle", methods: []string{
			"ResourceRolesService.Create", "ResourceRolesService.List", "ResourceRolesService.All",
			"ResourceRolesService.Get", "ResourceRolesService.Ancestors",
			"ResourceRolesService.Descendants", "ResourceRolesService.Update",
			"ResourceRolesService.AssignPermissions", "ResourceRolesService.RemovePermissions",
			"ResourceRolesService.Delete",
		},
		run: resourceRoleLifecycle,
	},
	{
		name: "implicit_grant_lifecycle", methods: []string{
			"ImplicitGrantsService.Create", "ImplicitGrantsService.UpdateConditions",
			"ImplicitGrantsService.Delete",
		},
		run: implicitGrantLifecycle,
	},
	{
		name: "user_attribute_lifecycle", methods: []string{
			"UserAttributesService.Create", "UserAttributesService.Get",
			"UserAttributesService.List", "UserAttributesService.All",
			"UserAttributesService.Update", "UserAttributesService.Delete",
		},
		run: userAttributeLifecycle,
	},
	{
		name: "condition_set_lifecycle", methods: []string{
			"ConditionSetsService.Create", "ConditionSetsService.Get",
			"ConditionSetsService.List", "ConditionSetsService.All",
			"ConditionSetsService.Update", "ConditionSetsService.Ancestors",
			"ConditionSetsService.AncestorsAll", "ConditionSetsService.Descendants",
			"ConditionSetsService.DescendantsAll", "ConditionSetsService.Delete",
			"ConditionSetRulesService.Create", "ConditionSetRulesService.All",
			"ConditionSetRulesService.List", "ConditionSetRulesService.Delete",
		},
		run: conditionSetLifecycle,
	},
	{
		name: "user_lifecycle", methods: []string{
			"UsersService.Create", "UsersService.Get", "UsersService.List", "UsersService.All",
			"UsersService.Update", "UsersService.Sync", "UsersService.Delete",
			"UsersService.AssignRole", "UsersService.UnassignRole",
		},
		run: userLifecycle,
	},
	{
		name: "concurrent_sync_of_a_new_user", methods: []string{"UsersService.Sync"},
		run: concurrentSyncOfANewUser,
	},
	{
		name: "role_assignment_lifecycle", methods: []string{
			"RoleAssignmentsService.List", "RoleAssignmentsService.All",
			"RoleAssignmentsService.ListDetailed", "RoleAssignmentsService.AllDetailed",
			"RoleAssignmentsService.Assign", "RoleAssignmentsService.Unassign",
			"RoleAssignmentsService.BulkAssign", "RoleAssignmentsService.BulkUnassign",
		},
		run: roleAssignmentLifecycle,
	},
	{
		name: "resource_instance_lifecycle", methods: []string{
			"ResourceInstancesService.Create", "ResourceInstancesService.Get",
			"ResourceInstancesService.Update", "ResourceInstancesService.List",
			"ResourceInstancesService.All", "ResourceInstancesService.ListDetailed",
			"ResourceInstancesService.AllDetailed", "ResourceInstancesService.Delete",
		},
		run: resourceInstanceLifecycle,
	},
	{
		name: "relationship_tuple_lifecycle", methods: []string{
			"RelationshipTuplesService.List", "RelationshipTuplesService.All",
			"RelationshipTuplesService.ListDetailed", "RelationshipTuplesService.AllDetailed",
			"RelationshipTuplesService.Create", "RelationshipTuplesService.Delete",
			"RelationshipTuplesService.BulkCreate", "RelationshipTuplesService.BulkDelete",
		},
		run: relationshipTupleLifecycle,
	},
	{
		name: "bulk_lifecycle", methods: []string{
			"TenantsService.BulkCreate", "UsersService.BulkCreate", "UsersService.BulkReplace",
			"ResourceInstancesService.BulkReplace", "ResourceInstancesService.BulkDelete",
			"UsersService.BulkDelete", "TenantsService.BulkDelete",
		},
		run: bulkLifecycle,
	},
	{
		name: "proxy_config_lifecycle", methods: []string{
			"ProxyConfigsService.Create", "ProxyConfigsService.Get", "ProxyConfigsService.List",
			"ProxyConfigsService.All", "ProxyConfigsService.Update", "ProxyConfigsService.Delete",
		},
		run: proxyConfigLifecycle,
	},
	{
		name: "group_lifecycle", methods: []string{
			"GroupsService.Create", "GroupsService.Get", "GroupsService.List",
			"GroupsService.All", "GroupsService.AssignUser", "GroupsService.AllUsers",
			"GroupsService.ListUsers", "GroupsService.RemoveUser", "GroupsService.Delete",
		},
		run: groupLifecycle,
	},
	{
		name: "pdp_data_refresh", methods: []string{
			"PDPsService.Refresh", "PDPsService.RefreshPDP",
		},
		run: pdpDataRefresh,
	},
	{
		name: "pdp_config_list", methods: []string{"PDPsService.List", "PDPsService.All"},
		run: pdpConfigList,
	},
	{
		name: "audit_log_of_a_check", methods: []string{
			"AuditLogsService.List", "AuditLogsService.All", "AuditLogsService.Get",
		},
		run: auditLogOfACheck,
	},
	{
		name: "elements_login_as", methods: []string{"ElementsService.LoginAs"},
		run: elementsLoginAs,
	},
	{
		name: "elements_config_lifecycle", methods: []string{
			"ElementsConfigsService.Create", "ElementsConfigsService.Get",
			"ElementsConfigsService.List", "ElementsConfigsService.All",
			"ElementsConfigsService.Update", "ElementsConfigsService.Delete",
		},
		run: elementsConfigLifecycle,
	},
	{
		name: "access_request_lifecycle", methods: []string{
			"AccessRequestsService.Create", "AccessRequestsService.List",
			"AccessRequestsService.Get", "AccessRequestsService.Approve",
			"AccessRequestsService.Deny", "AccessRequestsService.Cancel",
			"AccessRequestsService.All", "AccessRequestsService.UpdateReviewer",
		},
		run: accessRequestLifecycle,
	},
	{
		name: "elements_session_access_requests", methods: []string{
			"ElementsService.CreateAccessRequest", "ElementsService.ListAccessRequests",
			"ElementsService.GetAccessRequest", "ElementsService.ApproveAccessRequest",
			"ElementsService.DenyAccessRequest", "ElementsService.CancelAccessRequest",
			"ElementsService.AllAccessRequests", "ElementsService.UpdateAccessRequestReviewer",
		},
		run: elementsSessionAccessRequests,
	},
	{
		name: "operation_approval_lifecycle", methods: []string{
			"ElementsService.CreateOperationApproval", "ElementsService.ListOperationApprovals",
			"ElementsService.GetOperationApproval", "ElementsService.ApproveOperationApproval",
			"ElementsService.DenyOperationApproval", "ElementsService.CancelOperationApproval",
			"ElementsService.AllOperationApprovals",
			"ElementsService.UpdateOperationApprovalReviewer",
		},
		run: operationApprovalLifecycle,
	},
	{
		name: "group_roles_and_nesting", methods: []string{
			"GroupsService.AssignRole", "GroupsService.AllRoles", "GroupsService.ListRoles",
			"GroupsService.RemoveRole", "GroupsService.AssignGroup", "GroupsService.AllChildren",
			"GroupsService.ListChildren", "GroupsService.AllParents", "GroupsService.ListParents",
			"GroupsService.RemoveGroup",
		},
		run: groupRolesAndNesting,
	},
	{
		name: "user_invite_lifecycle", methods: []string{
			"UserInvitesService.Create", "UserInvitesService.Get", "UserInvitesService.List",
			"UserInvitesService.All", "UserInvitesService.Update", "UserInvitesService.Approve",
			"UserInvitesService.Delete",
		},
		run: userInviteLifecycle,
	},
	{
		name: "role_on_one_instance", methods: []string{"Client.Check", "FilterObjects"},
		run: roleOnOneInstance,
	},
	{name: "decision_context", methods: []string{"Client.Check"}, run: decisionContext},
	{name: "two_tenants_bulk_check", methods: []string{"Client.BulkCheck"}, run: twoTenantsBulk},
	{
		name: "user_permissions", methods: []string{"Client.UserPermissions"},
		run: userPermissions,
	},
	{name: "authorized_users", methods: []string{"Client.AuthorizedUsers"}, run: authorizedUsers},
	{name: "user_tenants", methods: []string{"Client.UserTenants"}, run: userTenants},
	{
		name:    "default_tenant",
		methods: []string{"Client.Check", "Client.BulkCheck", "Client.AuthorizedUsers"},
		run:     defaultTenant,
	},
	{
		name: "tenants_and_local_role_assignments", methods: containerOnlyMethods,
		pdp: containerPDP, run: tenantsAndLocalRoleAssignments,
	},
	{
		name: "url_check", methods: []string{"Client.CheckURL"}, pdp: containerPDP,
		run: urlCheck,
	},
	{name: "authzen", methods: authzenMethods, pdp: containerPDP, run: authzen},
	{
		name: "facts_wait_for_sync", methods: factsWriteMethods, pdp: containerPDP,
		run: factsWaitForSync,
	},
	{
		name: "facts_through_the_pdp_container", methods: factsContainerMethods,
		pdp: containerPDP, run: factsThroughTheContainer,
	},
	{
		name: "facts_list_of_two_keys", methods: factsListMethods, pdp: containerPDP,
		run: factsListOfTwoKeys,
	},
	{
		name: "container_only_routes_on_cloud_pdp", methods: containerOnlyMethods,
		pdp: cloudPDP, run: containerOnlyRoutesOnCloudPDP,
	},
	{
		name: "facts_on_cloud_pdp", methods: factsWriteMethods, pdp: cloudPDP,
		run: factsOnCloudPDP,
	},
}

// TestCloud runs the scenarios of the cloud lane, then checks that the Debug logs of every
// client of the run hold no API key, and that the record holds a request of each scenario that
// passed: a scenario that passes without one checked nothing against the API.
func TestCloud(t *testing.T) {
	if run.cfg.mode == "" {
		t.Skip(run.skip)
	}
	passed := runCloud(t, run.cfg, run.record)
	requests := readRecord(t, run.recordPath, run.cfg.mode)
	for _, name := range unrecorded(requests, passed) {
		markBroken(t, "%s passed, and the record holds no request of it", name)
	}
	t.Logf("the record holds %d requests of the %d scenarios that passed", len(requests),
		len(passed))
}

// runCloud runs each of cloudScenarios that cfg plans as a subtest of t, in a suite of cfg that
// records to record, then checks the suite's logs. It returns the names of the scenarios'
// subtests that passed, and did not skip. In a dry run, the clients of each scenario call the
// fake of the PDP of the leg that runs it.
func runCloud(t *testing.T, cfg config, record *testhook.File) []string {
	t.Helper()
	s := startSuite(t, cfg, record)
	var passed []string
	for _, sc := range cfg.plan(cloudScenarios) {
		s.pdpURL, s.pdp = s.fakePDPs[sc.calls], sc.calls
		var name string
		skipped := false
		ok := t.Run(sc.name, func(t *testing.T) {
			name = t.Name()
			defer func() { skipped = t.Skipped() }()
			sc.run(s)(t)
		})
		// A subtest that -run leaves out has no name, as it never ran.
		if ok && name != "" && !skipped {
			passed = append(passed, name)
		}
	}
	t.Run("logs_hold_no_key", logsHoldNoKey(s))
	return passed
}

// unrecorded returns each of passed, the names of the scenarios' subtests that passed, that sent
// none of requests, nor did a subtest of it.
func unrecorded(requests []recorded, passed []string) []string {
	var missing []string
	for _, name := range passed {
		if !slices.ContainsFunc(requests, func(r recorded) bool {
			return r.Test == name || strings.HasPrefix(r.Test, name+"/")
		}) {
			missing = append(missing, name)
		}
	}
	return missing
}

// TestUnrecorded checks which scenarios that passed the record holds no request of: a request of
// the scenario or of a subtest of it counts, and one of another scenario whose name starts the
// same does not.
func TestUnrecorded(t *testing.T) {
	requests := []recorded{
		{Test: "TestCloud/a"}, {Test: "TestCloud/b/sub"}, {Test: "TestCloud/cc"},
	}

	got := unrecorded(requests, []string{"TestCloud/a", "TestCloud/b", "TestCloud/c"})

	if want := []string{"TestCloud/c"}; !slices.Equal(got, want) {
		t.Errorf("unrecorded = %q, want %q", got, want)
	}
	if got := unrecorded(nil, nil); got != nil {
		t.Errorf("unrecorded of no scenario = %q, want none", got)
	}
}

// suite is a run of the scenarios in one scratch environment.
type suite struct {
	cfg    config
	record *testhook.File

	// apiURL is the URL of the Permit API that the suite's clients call: in a dry run, the
	// fake's.
	apiURL string

	// fakePDPs are the URLs of the fake PDPs of a dry run, by the kind of PDP of the legs whose
	// scenarios call each, and pdpURL is the one of the scenario that runs. A live run has none:
	// its clients call the PDP at PERMIT_PDP_URL.
	fakePDPs map[pdpKind]string
	pdpURL   string

	// lastValuePDP is the URL of the fake of a PDP container older than 0.9.17 of a dry run,
	// which sends a request under /facts on with only the last value of each query parameter that
	// the request repeats, as fake.LastValueContainerPDP says. A live run has none.
	lastValuePDP string

	// pdp is the kind of PDP that the clients of the scenario that runs call.
	pdp pdpKind

	// env is the scratch environment, and api, with the project's key, seeds it.
	env framework.Environment
	api *framework.API

	// environments holds each environment that a scenario creates, and ledger each object in the
	// scratch environment. The suite tears environments down at its end. A dry run has one ledger
	// for both, so it tears down ledger too, and must reconcile it; a live run leaves the objects
	// of ledger to the deletion of its scratch environment, as a deletion of each, one by one,
	// takes as long as the scenarios.
	environments, ledger *framework.Ledger

	// reports creates the objects of the world reports at its first call, and returns the error of
	// that call at each one. seedReports calls it.
	reports func() error

	// logs holds what the suite's clients log at Debug, and logger writes to it.
	logs   *lockedBuffer
	logger *slog.Logger

	// secrets are what no log of the run may hold: its API keys, and the credentials of the PDPs
	// that a scenario read.
	secrets []string
}

// lockedBuffer is a bytes.Buffer that is safe for concurrent use.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// Bytes returns a copy of what the buffer holds.
func (b *lockedBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Clone(b.buf.Bytes())
}

// newLogger returns a logger that writes what it logs at Debug and above to w as text, as each
// client of a suite logs.
func newLogger(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

// startSuite starts a suite of cfg on t, whose clients record to record. A dry run starts a fake
// and creates the scratch environment, whose teardown it registers on t first; a live run uses
// the one that e2e-env.sh created, which is deleted, with every object in it, after the run.
// After the teardown of a dry run, each object that the fake still holds and that a request of
// the run created makes the run DID NOT RUN, as tearDownRun says.
func startSuite(t *testing.T, cfg config, record *testhook.File) *suite {
	t.Helper()
	s := &suite{
		cfg: cfg, record: record, apiURL: cfg.apiURL, logs: &lockedBuffer{},
		secrets: []string{cfg.projectKey},
	}
	s.logger = newLogger(s.logs)
	var f *fake.Fake
	if cfg.mode == testhook.DryRun {
		f = startFake(t)
		s.apiURL = f.URL()
		s.fakePDPs = map[pdpKind]string{
			containerPDP: f.StartPDP(fake.ContainerPDP), cloudPDP: f.StartPDP(fake.CloudPDP),
		}
		s.lastValuePDP = f.StartPDP(fake.LastValueContainerPDP)
	}
	api, apiErr := framework.NewAPI(s.apiURL, cfg.projectKey, &http.Client{Timeout: time.Minute})
	if apiErr != nil {
		markBroken(t, "%v", apiErr)
		t.FailNow()
	}
	s.api, s.environments = api, newLedger(t.Name())
	s.reports = sync.OnceValue(func() error { return s.create(t.Context(), reports) })
	t.Cleanup(func() {
		tearDownRun(t, s.environments, f, s.env.ID,
			func(reason string) { markBroken(t, "%s", reason) })
	})
	if cfg.mode == testhook.Live {
		s.env, s.ledger = cfg.env, &framework.Ledger{}
	} else {
		s.ledger = s.environments
		var err error
		s.env, err = framework.CreateEnvironment(t.Context(), api, s.ledger, cfg.project,
			string(cfg.prefix))
		if err != nil {
			t.Fatalf("creating the scratch environment: %v", err)
		}
	}
	s.secrets = append(s.secrets, s.env.APIKey())
	return s
}

// tearDownRun tears down ledger, the ledger of a run on t, within teardownTimeout, and fails t
// when the teardown fails; then, for a dry run against the fake f, it reports to broken, as a
// reason that the run is not valid, each object that a request of the run created and that f
// still holds, which the run's ledger never removes, as fake.Fake.Leftovers names it with
// scratch, the ID of the run's scratch environment: every scenario of the run shares it, so each
// must remove what it creates in it, though the API deletes those objects with the environment.
// A live run has no fake: its f is nil.
func tearDownRun(t *testing.T, ledger *framework.Ledger, f *fake.Fake, scratch string,
	broken func(string),
) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), teardownTimeout)
	defer cancel()
	if err := ledger.Teardown(ctx); err != nil {
		t.Errorf("tearing down the run: %v", err)
	}
	if f == nil {
		return
	}
	for _, left := range f.Leftovers(scratch) {
		broken("the fake still holds " + left + " after the teardown; register each object " +
			"in a ledger before the request that creates it")
	}
}

// TestUnregisteredCreate runs a tiny scenario offline against a fake of its own, in a scratch
// environment of a ledger of its own: it creates a tenant with the SDK, and tears the ledger down
// with tearDownRun, which reports each reason that the run is not valid. When it registers the
// tenant in the ledger before the create, the fake holds nothing of the run after the teardown,
// and the verdict is PASS; when it does not, the ledger still reconciles, and tearDownRun makes
// the verdict DID NOT RUN, with a reason that names the tenant and the request that created it.
// A tenant that it does not register in another environment of the ledger, which the teardown
// deletes, goes with that environment, and the verdict is PASS.
func TestUnregisteredCreate(t *testing.T) {
	const tenant = "gosdk-ci-0-1-leftover-tenant"
	for _, tc := range []struct {
		name     string
		register bool
		ownEnv   bool
		code     int
	}{
		{"registered", true, false, 0},
		{"unregistered", false, false, 2},
		{"unregistered_in_a_deleted_environment", false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := startFake(t)
			api, err := framework.NewAPI(f.URL(), dryRunProjectKey,
				&http.Client{Timeout: time.Minute})
			if err != nil {
				t.Fatal(err)
			}
			ledger := &framework.Ledger{}
			scratch, err := framework.CreateEnvironment(t.Context(), api, ledger, dryRunProject,
				"gosdk-ci-0-1-leftover")
			if err != nil {
				t.Fatal(err)
			}
			env := scratch
			if tc.ownEnv {
				env, err = framework.CreateEnvironment(t.Context(), api, ledger, dryRunProject,
					"gosdk-ci-0-1-leftover-own")
				if err != nil {
					t.Fatal(err)
				}
			}
			tenants := "/v2/facts/" + url.PathEscape(env.ProjectID) + "/" + url.PathEscape(env.ID) +
				"/tenants"
			if tc.register {
				self := tenants + "/" + tenant
				ledger.Register("tenant "+tenant, api.Remover(self),
					api.Absence(self, framework.AbsenceTimeout))
			}
			c, err := permit.New(permit.WithAPIKey(env.APIKey()), permit.WithAPIURL(f.URL()))
			if err != nil {
				t.Fatal(err)
			}
			_, createErr := c.Tenants.Create(t.Context(), models.TenantCreate{
				Key: tenant, Name: tenant,
			})
			if err := errors.Join(createErr, c.Close()); err != nil {
				t.Fatal(err)
			}
			var reasons []string
			tearDownRun(t, ledger, f, scratch.ID, func(reason string) {
				reasons = append(reasons, reason)
			})
			var out bytes.Buffer
			code := verdict(&out, 0, reasons, map[string]*framework.Ledger{"run": ledger})
			want := "e2e: PASS\n"
			if tc.code == 2 {
				want = "e2e: the fake still holds tenants " + tenant + ", created by POST " +
					tenants + " after the teardown; register each object in a ledger before " +
					"the request that creates it\ne2e: DID NOT RUN\n"
			}
			if code != tc.code || out.String() != want {
				t.Errorf("the verdict of the run is %d, printing %q; want %d, printing %q", code,
					out.String(), tc.code, want)
			}
		})
	}
}

// specs returns the committed spec snapshots, which it reads once.
var specs = sync.OnceValues(func() (*drift.Specs, error) {
	return drift.ReadSpecs("../specs")
})

// startFake starts a fake of the routes of the control plane's spec and of the login of Permit
// Elements, which checks each request body with the structural walker of tools/drift, that of a
// fake PDP too. A list whose reply the spec gives as a paginated envelope alone, such as that of
// the relations of a resource, answers one, as drift.Specs.Paged says.
func startFake(t *testing.T) *fake.Fake {
	t.Helper()
	s, err := specs()
	if err != nil {
		markBroken(t, "reading the spec snapshots: %v", err)
		t.FailNow()
	}
	var routes []fake.Route
	for _, spec := range []string{"control-plane", "elements-login"} {
		for _, op := range s.Operations(spec) {
			routes = append(routes, fake.Route{Method: op.Method, Template: op.Route, Op: op.ID})
		}
	}
	return fake.New(t, fake.Config{
		Routes: routes, Check: s.CheckRequestBody,
		Project: dryRunProject, ProjectAPIKey: dryRunProjectKey, Paged: s.Paged,
	})
}

// clientRetry is the retry policy of the suite's clients, and clientTimeout the timeout of each
// of their calls, which the waits of the retries count toward. The Permit API answers 429 while
// a window of the rate limits of the project is full, which the legs of a run and the runs of CI
// share, and the SDK's default retries wait 1.4 seconds at most in all when the reply has no
// Retry-After header. 15 retries, each after a random wait of up to a limit that starts at 200
// milliseconds and doubles up to 30 seconds, wait 130 seconds on average, so a call outlasts a
// minute of 429s in all but rare runs, and sends its first retry after that minute within 90
// seconds of its start. The SDK sends the same retries after a 500, 502, 503 or 504, or a failed
// connection, to an operation that it may send twice, such as a GET, and their waits can add up
// to 261 seconds: clientTimeout, 2 minutes, ends such a call when the API keeps failing.
var clientRetry = permit.RetryPolicy{MaxRetries: 15, MaxBackoff: 30 * time.Second}

const clientTimeout = 2 * time.Minute

// client returns a client of the scratch environment that authenticates with key, retries as
// clientRetry says within clientTimeout, has opts, and logs to the suite's logs at Debug. In a
// dry run, its PDP is the fake of the scenario's PDP. Its calls take the context that ctx
// returns.
func (s *suite) client(t *testing.T, key string, opts ...permit.Option) *permit.Client {
	t.Helper()
	all := []permit.Option{
		permit.WithAPIKey(key), permit.WithAPIURL(s.apiURL), permit.WithLogger(s.logger),
		permit.WithRetry(clientRetry), permit.WithTimeout(clientTimeout),
	}
	if s.pdpURL != "" {
		all = append(all, permit.WithPDPURL(s.pdpURL))
	}
	all = append(all, opts...)
	c, err := permit.New(all...)
	if err != nil {
		t.Fatalf("permit.New: %v", err)
	}
	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Errorf("closing the client: %v", err)
		}
	})
	s.logger.Debug("a client of the run", "client", c)
	return c
}

// TestClientRetries429s checks that a client of the suite outlasts more replies of status 429
// in a row than the SDK's default retries do: 10, each with a Retry-After of 0, so that the test
// does not wait, before the reply to its lookup of the scope.
func TestClientRetries429s(t *testing.T) {
	var attempts atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if attempts.Add(1) <= 10 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"organization_id":"o","project_id":"p","environment_id":"e"}`)
	}))
	t.Cleanup(server.Close)
	s := &suite{apiURL: server.URL, logger: newLogger(io.Discard)}
	c := s.client(t, canary.Key("e2eratelimit"))

	scope, err := c.Scope(t.Context())

	if want := (permit.Scope{Project: "p", Environment: "e"}); err != nil || scope != want {
		t.Errorf("Scope after 10 replies of 429 = %+v, %v; want %+v", scope, err, want)
	}
	if n := attempts.Load(); n != 11 {
		t.Errorf("the client sent %d attempts, want 11", n)
	}
}

// TestClientTimeoutBounds checks the two bounds of clientTimeout that clientRetry describes: it
// is longer than a minute of 429s and the longest wait of clientRetry, so that a call that gets
// them sends a retry after that minute; and it is at most 2 minutes, so that a call that gets a
// 5xx or no reply each time, which clientRetry retries too, ends within 2 minutes.
func TestClientTimeoutBounds(t *testing.T) {
	if floor := time.Minute + clientRetry.MaxBackoff; clientTimeout <= floor {
		t.Errorf("clientTimeout is %v, want more than %v, a minute of 429s and the longest wait "+
			"of clientRetry", clientTimeout, floor)
	}
	if ceiling := 2 * time.Minute; clientTimeout > ceiling {
		t.Errorf("clientTimeout is %v, want at most %v, so that a call to an API that keeps "+
			"failing ends within it", clientTimeout, ceiling)
	}
}

// ctx returns the context of t, which carries the recorder of t's requests.
func (s *suite) ctx(t *testing.T) context.Context {
	t.Helper()
	rec, err := testhook.NewRecorder(s.record, s.cfg.mode, t.Name())
	if err != nil {
		markBroken(t, "%v", err)
		t.FailNow()
	}
	return testhook.WithRecorder(t.Context(), rec)
}

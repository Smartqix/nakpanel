package quota

import (
	"slices"
	"testing"

	"github.com/nakroteck/nakpanel/internal/types"
	"github.com/riverqueue/river/rivertype"
)

func TestMutationConvergenceCanQueueSuccessorWhileRunning(t *testing.T) {
	for name, states := range map[string][]rivertype.JobState{
		"subscription": (ConvergeSubscriptionArgs{}).InsertOpts().UniqueOpts.ByState,
		"plan":         (SyncPlanArgs{}).InsertOpts().UniqueOpts.ByState,
		"add-on":       (SyncAddonArgs{}).InsertOpts().UniqueOpts.ByState,
	} {
		if !slices.Contains(states, rivertype.JobStateRunning) {
			t.Fatalf("%s mutation job omits River's required running state", name)
		}
		if !slices.Contains(states, rivertype.JobStatePending) || !slices.Contains(states, rivertype.JobStateRetryable) {
			t.Fatalf("%s mutation job does not deduplicate queued successors", name)
		}
	}

	firstSubscription := NewConvergeSubscriptionArgs(42)
	secondSubscription := NewConvergeSubscriptionArgs(42)
	if firstSubscription.Revision == secondSubscription.Revision {
		t.Fatal("subscription mutations share a revision")
	}
	firstPlan := NewSyncPlanArgs(42)
	secondPlan := NewSyncPlanArgs(42)
	if firstPlan.Revision == secondPlan.Revision {
		t.Fatal("plan mutations share a revision")
	}
	firstAddon := NewSyncAddonArgs(42)
	secondAddon := NewSyncAddonArgs(42)
	if firstAddon.Revision == secondAddon.Revision {
		t.Fatal("add-on mutations share a revision")
	}
}

func TestScheduledTaskJobUniquenessIncludesDeferredJobs(t *testing.T) {
	states := (RunScheduledTaskArgs{}).InsertOpts().UniqueOpts.ByState
	for _, state := range []rivertype.JobState{
		rivertype.JobStateAvailable,
		rivertype.JobStatePending,
		rivertype.JobStateRetryable,
		rivertype.JobStateRunning,
		rivertype.JobStateScheduled,
	} {
		if !slices.Contains(states, state) {
			t.Fatalf("RunScheduledTaskArgs ByState = %#v, missing %s", states, state)
		}
	}
}

func TestRevokedToolkitPermissionsConvergeServicesOff(t *testing.T) {
	var policy types.HostingPolicy
	if effectiveFTPSAccountEnabled(true, policy) {
		t.Fatal("revoked FTPS permission left an account enabled")
	}
	if got := effectiveValkeyState("active", "enabled", policy); got != "disabled" {
		t.Fatalf("revoked Valkey state = %q, want disabled", got)
	}
	policy.Permissions.FTPS = true
	policy.Access.FTPSEnabled = true
	policy.Permissions.Valkey = true
	policy.Valkey = runnableValkeyPolicy().Valkey
	policy.Resources = runnableValkeyPolicy().Resources
	if !effectiveFTPSAccountEnabled(true, policy) {
		t.Fatal("permitted active FTPS account was disabled")
	}
	if got := effectiveValkeyState("suspended", "enabled", policy); got != "suspended" {
		t.Fatalf("inherited Valkey suspension = %q, want suspended", got)
	}
}

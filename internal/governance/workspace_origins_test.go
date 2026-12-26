package governance

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"sync"
	"testing"
)

func originRegistration(path, prefix, counter, scope string) string {
	return strings.Replace(discoveryRegistration(path, prefix, scope), "next_point_id: 1", "next_point_id: "+counter, 1)
}

func originDiscovery(t *testing.T, registrations string, sources map[string]string) *WorkspaceDiscovery {
	t.Helper()
	ledger := t.TempDir()
	writeDiscoveryFile(t, ledger, "index.yaml", discoveryIndex(registrations))
	for name, source := range sources {
		writeDiscoveryFile(t, ledger, name, source)
	}
	discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	return discovery
}

func originsFor(t *testing.T, registrations string, sources map[string]string) *WorkspaceOriginIndex {
	t.Helper()
	index, err := ValidateWorkspaceOrigins(lockTestContext(t), originDiscovery(t, registrations, sources))
	if err != nil {
		t.Fatal(err)
	}
	return index
}

func TestWorkspaceOriginsMovedPointsAndSnapshots(t *testing.T) {
	a := identityFragment("a.integration", "implemented", "A-000001", "A-9999999")
	a += "    specification:\n      required_tests:\n        - id: UNKNOWN-999999\n          description: Historical requirement\n"
	b := identityFragment("b.integration", "remaining", "A-1000000", "")
	b = strings.Replace(b, "    partial: []", "    partial:\n      - id: A-999999\n        description: Another moved point", 1)
	registrations := originRegistration("b.yaml", "B", "1", "library") + originRegistration("a.yaml", "A", "1000001", "")
	index := originsFor(t, registrations, map[string]string{"a.yaml": a, "b.yaml": b})
	if index.Coverage() != WorkspaceOriginsOnly {
		t.Fatal(index.Coverage())
	}
	snapshot := index.Snapshot()
	if len(snapshot.Origins) != 2 || snapshot.Origins[0].Fragment.PointPrefix != "B" || snapshot.Origins[0].CurrentPoints != 0 || snapshot.Origins[0].HighestIssued != nil {
		t.Fatal(snapshot)
	}
	origin, known := index.Origin(mustIdentity(t, "A-1000000"))
	if !known || origin.Fragment.Path != "a.yaml" || origin.CurrentPoints != 3 || origin.HighestIssued.Location.File != "b.yaml" || origin.HighestIssued.ID.String() != "A-1000000" || origin.CounterLocation.Field != "fragments[2].next_point_id" || origin.CounterLocation.Line < 1 {
		t.Fatal(origin, known)
	}
	if _, known := index.Origin(mustIdentity(t, "A-000002")); known {
		t.Fatal("fabricated issued point")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data := index.Snapshot()
			data.Origins[1].HighestIssued.Location.File = "changed.yaml"
			origin, _ := index.Origin(mustIdentity(t, "A-1000000"))
			origin.HighestIssued.ID = PointID{}
		}()
	}
	wg.Wait()
	if index.Snapshot().Origins[1].HighestIssued.Location.File != "b.yaml" {
		t.Fatal("origin snapshots alias validated facts")
	}
}

func TestWorkspaceOriginCounterBoundsEveryState(t *testing.T) {
	for _, state := range []string{"implemented", "partial", "remaining"} {
		for _, counter := range []string{"1", "99", "100"} {
			t.Run(state+"/"+counter, func(t *testing.T) {
				discovery := originDiscovery(t, originRegistration("a.yaml", "A", counter, "")+originRegistration("b.yaml", "B", "1", "library"), map[string]string{"a.yaml": discoverySource("2"), "b.yaml": identityFragment("b.integration", state, "A-000100", "")})
				index, err := ValidateWorkspaceOrigins(lockTestContext(t), discovery)
				var diagnostic *Diagnostic
				if index != nil || !errors.As(err, &diagnostic) || diagnostic.File != "index.yaml" || diagnostic.Line < 1 || diagnostic.Field != "fragments[1].next_point_id" || !strings.Contains(err.Error(), "A-000100 at b.yaml:") {
					t.Fatal(index, err)
				}
			})
		}
	}
}

func TestWorkspaceOriginExactUnboundedCounters(t *testing.T) {
	for _, suffix := range []string{"999999", "1000000", "18446744073709551616", strings.Repeat("9", 400)} {
		t.Run(suffix[:6], func(t *testing.T) {
			n, _ := new(big.Int).SetString(suffix, 10)
			next := new(big.Int).Add(n, big.NewInt(1)).String()
			source := identityFragment("a.integration", "remaining", "A-"+suffix, "")
			for _, counter := range []string{suffix, next} {
				discovery := originDiscovery(t, originRegistration("a.yaml", "A", counter, ""), map[string]string{"a.yaml": source})
				index, err := ValidateWorkspaceOrigins(lockTestContext(t), discovery)
				if counter == suffix {
					if index != nil || err == nil {
						t.Fatal(index, err)
					}
					continue
				}
				if err != nil || index.Snapshot().Origins[0].Fragment.NextPointID.String() != next {
					t.Fatal(index, err)
				}
			}
		})
	}
}

func TestWorkspaceOriginCoverageAndUnknownPrefix(t *testing.T) {
	discovery := originDiscovery(t, originRegistration("a.yaml", "A", "100", ""), map[string]string{"a.yaml": identityFragment("a.integration", "remaining", "UNKNOWN-000001", "")})
	index, err := ValidateWorkspaceOrigins(lockTestContext(t), discovery)
	var diagnostic *Diagnostic
	if index != nil || !errors.As(err, &diagnostic) || diagnostic.File != "a.yaml" || diagnostic.Field != "integrations[1].remaining[1].id" || !strings.Contains(err.Error(), "unregistered origin prefix UNKNOWN") {
		t.Fatal(index, err)
	}
	mixed := originDiscovery(t, originRegistration("a.yaml", "A", "1", ""), map[string]string{"a.yaml": discoverySource("1")})
	for _, discovery := range []*WorkspaceDiscovery{nil, {}, mixed} {
		if index, err := ValidateWorkspaceOrigins(lockTestContext(t), discovery); index != nil || !errors.Is(err, ErrIdentityCoverage) {
			t.Fatal(index, err)
		}
	}
	empty := originsFor(t, originRegistration("a.yaml", "A", "999999999999999999999999999999", ""), map[string]string{"a.yaml": discoverySource("2")})
	if empty.Snapshot().Origins[0].HighestIssued != nil {
		t.Fatal("invented historical maximum")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if index, err := ValidateWorkspaceOrigins(ctx, discovery); index != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(index, err)
	}
}

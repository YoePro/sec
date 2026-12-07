package testsupport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// MatrixPlan describes a concrete externally resolved plan, not an arbitrary
// Target x Variant product. Capability absence in the map means unknown, not false.
// Frontend-only cases may omit plans entirely, without borrowing host target facts.
// Rules: rules/compiler/compiler_testing.md §§44–49.
type MatrixPlan struct {
	ID           string            `json:"id"`
	Target       string            `json:"target"`
	Variant      string            `json:"variant"`
	ABI          string            `json:"abi"`
	Capabilities map[string]bool   `json:"capabilities,omitempty"`
	Facts        map[string]string `json:"facts,omitempty"`
}

type MatrixSpec struct {
	Plans        []MatrixPlan        `json:"plans,omitempty"`
	Requirements []MatrixRequirement `json:"requirements"`
}

// MatrixRequirement names the owning obligation and only its relevant mode
// classes. execute requires positive prerequisites; reject-unavailable covers
// compiler rejection on an explicitly unsupported capability. Unknown capability
// facts stay blocked, never skipped or guessed from the compiler host.
// Rules: rules/compiler/compiler_testing.md §§44–46,48,50–52.
type MatrixRequirement struct {
	ID           string              `json:"id"`
	Intent       string              `json:"intent"`
	Plans        []string            `json:"plans,omitempty"`
	Dimensions   map[string][]string `json:"dimensions,omitempty"`
	Capabilities []string            `json:"capabilities,omitempty"`
}

type MatrixCell struct {
	ID           string            `json:"id"`
	CaseID       string            `json:"case_id"`
	PlanID       string            `json:"plan_id"`
	Target       string            `json:"target"`
	Variant      string            `json:"variant"`
	ABI          string            `json:"abi"`
	Intent       string            `json:"intent"`
	Dimensions   map[string]string `json:"dimensions"`
	Capabilities map[string]string `json:"capabilities"`
	State        string            `json:"state"`
	Reason       string            `json:"reason"`
	Obligations  []string          `json:"obligations"`
}

// ExpandCompilerMatrix expands only contract-selected mode classes over known
// complete plans. Cells with missing prerequisites remain inspectable as blocked
// or not-applicable. Overlapping requirements merge reasons; irrelevant dimensions
// are never introduced. Output ordering/identity is independent of maps and input
// order. Bounds fail explicitly rather than dropping required cells.
// Rules: rules/compiler/compiler_testing.md §§44–52,53.
func ExpandCompilerMatrix(caseID string, spec MatrixSpec) ([]MatrixCell, error) {
	if strings.TrimSpace(caseID) == "" || len(spec.Requirements) == 0 || len(spec.Requirements) > 128 || len(spec.Plans) > 128 {
		return nil, fmt.Errorf("matrix needs case identity and bounded explicit obligations/plans")
	}
	plans := map[string]MatrixPlan{}
	for _, p := range spec.Plans {
		if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Target) == "" || strings.TrimSpace(p.Variant) == "" || strings.TrimSpace(p.ABI) == "" {
			return nil, fmt.Errorf("matrix plan needs exact plan, Target, Variant and ABI identities")
		}
		if _, ok := plans[p.ID]; ok {
			return nil, fmt.Errorf("duplicate matrix plan")
		}
		for capability := range p.Capabilities {
			if strings.TrimSpace(capability) == "" {
				return nil, fmt.Errorf("empty capability identity")
			}
		}
		for key, value := range p.Facts {
			if (key != "pointer-width" && key != "endianness") || strings.TrimSpace(value) == "" {
				return nil, fmt.Errorf("invalid fixed plan dimension %q", key)
			}
		}
		plans[p.ID] = p
	}
	planIDs := make([]string, 0, len(plans))
	for id := range plans {
		planIDs = append(planIDs, id)
	}
	sort.Strings(planIDs)
	if len(plans) == 0 {
		planIDs = []string{""}
		plans[""] = MatrixPlan{}
	}
	cells := map[string]MatrixCell{}
	requirements := map[string]bool{}
	attempts := 0
	for _, req := range spec.Requirements {
		if strings.TrimSpace(req.ID) == "" || requirements[req.ID] || (req.Intent != "execute" && req.Intent != "reject-unavailable") {
			return nil, fmt.Errorf("matrix needs unique obligation IDs and a known intent")
		}
		requirements[req.ID] = true
		if req.Intent == "reject-unavailable" && len(req.Capabilities) == 0 {
			return nil, fmt.Errorf("negative capability matrix needs an explicit capability")
		}
		filters := map[string]bool{}
		for _, id := range req.Plans {
			if _, ok := plans[id]; !ok || filters[id] || id == "" {
				return nil, fmt.Errorf("unknown/duplicate plan selector %q", id)
			}
			filters[id] = true
		}
		caps := append([]string{}, req.Capabilities...)
		sort.Strings(caps)
		for i, cap := range caps {
			if strings.TrimSpace(cap) == "" || (i > 0 && caps[i-1] == cap) {
				return nil, fmt.Errorf("capability prerequisites must be unique and nonempty")
			}
		}
		keys := make([]string, 0, len(req.Dimensions))
		for key, values := range req.Dimensions {
			if !compilerMatrixDimension(key) || len(values) == 0 || len(values) > 32 {
				return nil, fmt.Errorf("unsupported/empty/oversized matrix dimension %q", key)
			}
			seen := map[string]bool{}
			for _, v := range values {
				if strings.TrimSpace(v) == "" || seen[v] {
					return nil, fmt.Errorf("matrix dimension values must be nonempty and unique")
				}
				seen[v] = true
				if key == "debug" && v != "None" && v != "LineTables" && v != "Full" {
					return nil, fmt.Errorf("unknown debug class %q", v)
				}
			}
			keys = append(keys, key)
		}
		sort.Strings(keys)
		if len(keys) > 12 {
			return nil, fmt.Errorf("too many relevant matrix dimensions")
		}
		for _, planID := range planIDs {
			p := plans[planID]
			var expand func(int, map[string]string) error
			expand = func(index int, dimensions map[string]string) error {
				if index < len(keys) {
					key := keys[index]
					values := append([]string{}, req.Dimensions[key]...)
					sort.Strings(values)
					for _, v := range values {
						dimensions[key] = v
						if err := expand(index+1, dimensions); err != nil {
							return err
						}
					}
					delete(dimensions, key)
					return nil
				}
				attempts++
				if attempts > 4096 {
					return fmt.Errorf("matrix exceeds 4096 concrete obligation cells")
				}
				cell := MatrixCell{CaseID: caseID, PlanID: p.ID, Target: p.Target, Variant: p.Variant, ABI: p.ABI, Intent: req.Intent, Dimensions: map[string]string{}, Capabilities: map[string]string{}, State: "ready", Reason: "required by contract", Obligations: []string{req.ID}}
				for key, value := range dimensions {
					cell.Dimensions[key] = value
				}
				missing, unsupported := false, false
				for _, cap := range caps {
					value, known := p.Capabilities[cap]
					state := "unknown"
					if known {
						if value {
							state = "supported"
						} else {
							state = "unsupported"
							unsupported = true
						}
					} else {
						missing = true
					}
					cell.Capabilities[cap] = state
				}
				fixedReason := ""
				fixedUnknown := false
				for _, key := range []string{"pointer-width", "endianness"} {
					if requested, ok := dimensions[key]; ok {
						actual, known := p.Facts[key]
						if !known {
							fixedUnknown = true
						} else if requested != actual {
							fixedReason = "resolved plan " + key + "=" + actual + " excludes requested " + requested
						}
					}
				}
				switch {
				case len(filters) > 0 && !filters[planID]:
					cell.State = "not-applicable"
					cell.Reason = "plan excluded by obligation selector"
				case fixedReason != "":
					cell.State = "not-applicable"
					cell.Reason = fixedReason
				case fixedUnknown:
					cell.State = "blocked"
					cell.Reason = "required fixed plan dimension unavailable"
				case missing:
					cell.State = "blocked"
					cell.Reason = "capability facts unavailable"
				case req.Intent == "execute" && unsupported:
					cell.State = "not-applicable"
					cell.Reason = "required capability explicitly unsupported"
				case req.Intent == "reject-unavailable" && !unsupported:
					cell.State = "not-applicable"
					cell.Reason = "negative case requires an explicitly unsupported capability"
				}
				identity := cell
				identity.Obligations = nil
				encoded, _ := json.Marshal(identity)
				digest := sha256.Sum256(encoded)
				cell.ID = hex.EncodeToString(digest[:])
				if old, ok := cells[cell.ID]; ok {
					old.Obligations = append(old.Obligations, req.ID)
					cells[cell.ID] = old
				} else {
					cells[cell.ID] = cell
				}
				return nil
			}
			if err := expand(0, map[string]string{}); err != nil {
				return nil, err
			}
		}
	}
	out := make([]MatrixCell, 0, len(cells))
	for _, cell := range cells {
		sort.Strings(cell.Obligations)
		out = append(out, cell)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// compilerMatrixDimension recognizes inspectable verification dimensions. Their
// values come from the contract author and resolved plan producer, never host
// discovery. Target/Variant/ABI identities themselves belong to MatrixPlan.
// Rules: rules/compiler/compiler_testing.md §§44–48,52,61.
func compilerMatrixDimension(key string) bool {
	switch key {
	case "optimization", "debug", "implementation-path", "pointer-width", "endianness", "atomic-width", "alignment", "analysis-depth":
		return true
	}
	return strings.HasPrefix(key, "external-version/") && strings.TrimPrefix(key, "external-version/") != ""
}

package governance

import (
	"fmt"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const DefaultClaimLease = 2 * time.Hour
const ClaimsRelativePath = ".yamlstatus/claims.yaml"

// Claim is local operational state, never ledger evidence or historical completion.
// Contract: governance/governance-schema-v2.md §8.
type Claim struct {
	PointID   string `yaml:"point_id" json:"point_id" gov:"required"`
	Claimant  string `yaml:"claimant" json:"claimant" gov:"required"`
	ClaimedAt string `yaml:"claimed_at" json:"claimed_at" gov:"required"`
	ExpiresAt string `yaml:"expires_at" json:"expires_at" gov:"required"`
}
type claimDocument struct {
	SchemaVersion int     `yaml:"schema_version" gov:"required"`
	Claims        []Claim `yaml:"claims" gov:"required"`
}

// ClaimState is an immutable validated operational snapshot. An absent file is
// explicitly empty; a zero value cannot certify that claims were inspected.
type ClaimState struct {
	valid   bool
	records []Claim
}

func claimTime(value string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("expected UTC RFC3339 timestamp: %q", value)
	}
	_, offset := parsed.Zone()
	if offset != 0 || !(strings.HasSuffix(value, "Z") || strings.HasSuffix(value, "+00:00")) || parsed.Year() < 1 {
		return time.Time{}, fmt.Errorf("timestamp must use UTC Z or +00:00: %q", value)
	}
	return parsed, nil
}

// ParseClaims rejects malformed operational data instead of treating it as no
// reservations. Stale target identities remain listable/releasable after edits.
// Contract: governance/governance-schema-v2.md §§8–10,13.
func ParseClaims(file string, source []byte, present bool) (*ClaimState, error) {
	if !present {
		if len(source) != 0 {
			return nil, fmt.Errorf("absent claim store has contents")
		}
		return &ClaimState{valid: true, records: []Claim{}}, nil
	}
	doc, err := ParseYAML(file, source)
	if err != nil {
		return nil, err
	}
	// YAML timestamp tags are permitted here only; preserve the authored UTC text.
	list := mappingNodeValue(doc.Root, "claims")
	if list != nil {
		for _, record := range list.Content {
			for _, key := range []string{"claimed_at", "expires_at"} {
				node := mappingNodeValue(record, key)
				if node != nil && node.Tag == "!!timestamp" {
					node.Tag = "!!str"
				}
			}
		}
	}
	fields, err := closedObject(file, doc.Root, "", []string{"schema_version", "claims"}, []string{"schema_version", "claims"})
	if err != nil {
		return nil, err
	}
	version := fields["schema_version"]
	var number int
	if version.Kind != yaml.ScalarNode || version.ShortTag() != "!!int" || version.Decode(&number) != nil || number != 1 {
		return nil, nodeError(file, version, "schema_version", "claim store requires integer schema_version 1")
	}
	records, err := decodeRecord[[]Claim](file, fields["claims"], "claims")
	if err != nil {
		return nil, err
	}
	data := claimDocument{SchemaVersion: 1, Claims: records}
	seen := map[string]bool{}
	for i, c := range data.Claims {
		fail := func(err error) (*ClaimState, error) { return nil, fmt.Errorf("%s: claims[%d]: %w", file, i+1, err) }
		if _, err := ParsePointID(c.PointID); err != nil {
			return fail(err)
		}
		if strings.TrimSpace(c.Claimant) == "" {
			return fail(fmt.Errorf("claimant must be nonempty"))
		}
		if seen[c.PointID] {
			return fail(fmt.Errorf("duplicate claim for %s", c.PointID))
		}
		seen[c.PointID] = true
		start, err := claimTime(c.ClaimedAt)
		if err != nil {
			return fail(err)
		}
		end, err := claimTime(c.ExpiresAt)
		if err != nil {
			return fail(err)
		}
		if !end.After(start) {
			return fail(fmt.Errorf("expires_at must be after claimed_at"))
		}
	}
	return &ClaimState{valid: true, records: append([]Claim{}, data.Claims...)}, nil
}
func (state *ClaimState) Records() []Claim {
	if state == nil || !state.valid {
		return nil
	}
	return append([]Claim{}, state.records...)
}
func validClaimClock(now time.Time) error {
	if now.IsZero() || now.Year() < 1 || now.Year() > 9999 {
		return fmt.Errorf("a valid observation clock is required")
	}
	return nil
}
func claimActive(c Claim, now time.Time) bool {
	end, _ := claimTime(c.ExpiresAt)
	return now.Before(end)
}

// ClaimChangeRequest carries an explicit operator identity; Force is a visible
// local override, not authentication. Now is injected for reproducible clocks.
type ClaimChangeRequest struct {
	Operation, PointID, Claimant string
	Now                          time.Time
	Lease                        time.Duration
	Force                        bool
}
type ClaimChangePreview struct {
	Operation  string            `json:"operation"`
	ObservedAt string            `json:"observed_at"`
	Unchanged  bool              `json:"unchanged"`
	Before     []Claim           `json:"before"`
	After      []Claim           `json:"after"`
	Changes    []WorkspaceChange `json:"-"`
	Originals  []WorkspaceChange `json:"-"`
}

// previewClaimChange preserves real event timestamps, refuses live theft, and
// lets expired/crashed and completed/removed claims be cleaned without deleting
// live reservations accidentally. Claiming is explicit, not ready-work selection.
// Contract: governance/governance-schema-v2.md §§8–10.
func previewClaimChange(state *ClaimState, points map[string]readinessPoint, request ClaimChangeRequest) (ClaimChangePreview, error) {
	if state == nil || !state.valid {
		return ClaimChangePreview{}, fmt.Errorf("validated claim state required")
	}
	if err := validClaimClock(request.Now); err != nil {
		return ClaimChangePreview{}, err
	}
	p := ClaimChangePreview{Operation: request.Operation, ObservedAt: request.Now.UTC().Format(time.RFC3339Nano), Before: state.Records(), After: state.Records()}
	if request.Operation == "recover-expired" {
		if request.PointID != "" || request.Claimant != "" || request.Force || request.Lease != 0 {
			return p, fmt.Errorf("expiry recovery accepts no identity, lease or force override")
		}
		p.After = []Claim{}
		for _, c := range state.records {
			if claimActive(c, request.Now) {
				p.After = append(p.After, c)
			}
		}
	} else {
		if _, err := ParsePointID(request.PointID); err != nil {
			return p, err
		}
		if strings.TrimSpace(request.Claimant) == "" {
			return p, fmt.Errorf("explicit claimant identity is required")
		}
		index := -1
		var previous Claim
		for i, c := range state.records {
			if c.PointID == request.PointID {
				index = i
				previous = c
				break
			}
		}
		switch request.Operation {
		case "claim", "renew":
			point, exists := points[request.PointID]
			if !exists || point.state == "implemented" {
				return p, fmt.Errorf("claim requires an existing nonimplemented point: %s", request.PointID)
			}
			duration := request.Lease
			if duration == 0 {
				duration = DefaultClaimLease
			}
			if duration < 0 {
				return p, fmt.Errorf("lease duration must be positive")
			}
			end := request.Now.Add(duration)
			if err := validClaimClock(end); err != nil {
				return p, err
			}
			record := Claim{PointID: request.PointID, Claimant: request.Claimant, ClaimedAt: p.ObservedAt, ExpiresAt: end.UTC().Format(time.RFC3339Nano)}
			if request.Operation == "claim" {
				if index >= 0 && claimActive(previous, request.Now) && !request.Force {
					return p, fmt.Errorf("%s is reserved by %s until %s; renew or explicitly override", previous.PointID, previous.Claimant, previous.ExpiresAt)
				}
			} else {
				if request.Force {
					return p, fmt.Errorf("renew does not accept force; use an explicit claim override")
				}
				if index < 0 || !claimActive(previous, request.Now) {
					return p, fmt.Errorf("renew requires a live reservation; create a new claim after expiry")
				}
				if previous.Claimant != request.Claimant {
					return p, fmt.Errorf("renew requires the existing claimant %s", previous.Claimant)
				}
				start, _ := claimTime(previous.ClaimedAt)
				oldEnd, _ := claimTime(previous.ExpiresAt)
				if request.Now.Before(start) || end.Before(oldEnd) {
					return p, fmt.Errorf("renew cannot move the event clock backwards or shorten the live lease")
				}
				record.ClaimedAt = previous.ClaimedAt
			}
			if index < 0 {
				p.After = append(p.After, record)
			} else {
				p.After[index] = record
			}
		case "release":
			if request.Lease != 0 {
				return p, fmt.Errorf("release does not accept a lease duration")
			}
			if index < 0 {
				return p, fmt.Errorf("no reservation for %s", request.PointID)
			}
			if previous.Claimant != request.Claimant && !request.Force {
				return p, fmt.Errorf("release requires claimant %s or explicit force", previous.Claimant)
			}
			p.After = append(p.After[:index], p.After[index+1:]...)
		default:
			return p, fmt.Errorf("unknown claim operation %q", request.Operation)
		}
	}
	p.Unchanged = len(p.Before) == len(p.After)
	if p.Unchanged {
		for i := range p.Before {
			if p.Before[i] != p.After[i] {
				p.Unchanged = false
				break
			}
		}
	}
	return p, nil
}
func encodeClaims(records []Claim) ([]byte, error) {
	var node yaml.Node
	if err := node.Encode(claimDocument{SchemaVersion: 1, Claims: records}); err != nil {
		return nil, err
	}
	return encodeYAMLDocument(&node)
}

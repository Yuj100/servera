package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// variablesFingerprint hashes what a service's variables are made of: its own variables and
// the environment's shared ones, by key and raw value. Two equal fingerprints mean a deploy
// would see the same variables, so editing a value and putting it back counts as no change.
func variablesFingerprint(vars []Variable, serviceID uuid.UUID) string {
	return snapshotOf(vars, serviceID).fingerprint()
}

// fingerprint is variablesFingerprint of what a snapshot holds.
func (snap VariablesSnapshot) fingerprint() string {
	lines := make([]string, 0, len(snap.Own)+len(snap.Shared))
	for k, v := range snap.Shared {
		lines = append(lines, "shared\x00"+k+"\x00"+v)
	}
	for k, v := range snap.Own {
		lines = append(lines, "own\x00"+k+"\x00"+v)
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\x01")))
	return hex.EncodeToString(sum[:])
}

// variablesChangedSince says whether a service's variables differ from those its deployment
// was built with. Deployments made before fingerprints were kept fall back to timestamps,
// which miss deletions but catch edits.
func variablesChangedSince(vars []Variable, serviceID uuid.UUID, depHash string, depCreated time.Time) bool {
	if depHash != "" {
		return variablesFingerprint(vars, serviceID) != depHash
	}
	for _, v := range vars {
		if (v.ServiceID == nil || *v.ServiceID == serviceID) && v.UpdatedAt.After(depCreated) {
			return true
		}
	}
	return false
}

// snapshotOf returns the raw variables a deploy of the service sees.
func snapshotOf(vars []Variable, serviceID uuid.UUID) VariablesSnapshot {
	snap := VariablesSnapshot{Own: map[string]string{}, Shared: map[string]string{}}
	for _, v := range vars {
		switch {
		case v.ServiceID == nil:
			snap.Shared[v.Key] = v.Value
		case *v.ServiceID == serviceID:
			snap.Own[v.Key] = v.Value
			if v.Sealed {
				snap.Sealed = append(snap.Sealed, v.Key)
			}
		}
	}
	return snap
}

// recordVariables keeps the fingerprint and the raw snapshot of the variables a deployment is
// built with.
func (s *Server) recordVariables(ctx context.Context, dep Deployment) error {
	sv, err := s.store.GetService(ctx, dep.ServiceID)
	if err != nil {
		return err
	}
	return s.store.tx(ctx, func(tx pgx.Tx) error {
		if err := holdReferences(ctx, tx, sv.ProjectID); err != nil {
			return err
		}
		ctx := within(ctx, tx)
		vars, err := s.store.ListVariables(ctx, dep.EnvironmentID, nil, true)
		if err != nil {
			return err
		}
		added, err := s.store.extensionVariables(ctx, dep.EnvironmentID)
		if err != nil {
			return err
		}
		snap := snapshotOf(vars, dep.ServiceID)
		for _, v := range added[dep.ServiceID] {
			snap.Extensions = append(snap.Extensions, v.Key)
		}
		return s.store.SetDeploymentVariables(ctx, dep.ID, snap.fingerprint(), snap)
	})
}

// VariableChange is one difference between a deployment's variables and the current ones.
// A value is returned only where it is a reference and nothing else: it says where it leads, and is
// no secret.
type VariableChange struct {
	Key    string `json:"key"`
	Change string `json:"change" enum:"added,edited,removed"`
	// From and To: what an edited variable led to and leads to, where it is a reference both times.
	From string `json:"from,omitempty" description:"The reference it was, where both values are one: ${{Postgres.DATABASE_URL}}."`
	To   string `json:"to,omitempty" description:"The reference it is now."`
	// By and At: who changed it last and when, where the audit log says (ADR 0056).
	By string     `json:"by,omitempty"`
	At *time.Time `json:"at,omitempty"`
}

// diffVariables lists how `now` differs from `then`, by key.
func diffVariables(then, now map[string]string) []VariableChange {
	out := []VariableChange{}
	for k, v := range now {
		old, ok := then[k]
		switch {
		case !ok:
			out = append(out, VariableChange{Key: k, Change: "added"})
		case old != v:
			out = append(out, VariableChange{Key: k, Change: "edited"})
		}
	}
	for k := range then {
		if _, ok := now[k]; !ok {
			out = append(out, VariableChange{Key: k, Change: "removed"})
		}
	}
	slices.SortFunc(out, func(a, b VariableChange) int { return strings.Compare(a.Key, b.Key) })
	return out
}

// nameReferences says of the edited variables where they led and where they lead now, when both
// values are one reference and the variable is not sealed.
func nameReferences(changes []VariableChange, then, now map[string]string, sealed []string) {
	reference := func(v string) string {
		if v = strings.TrimSpace(v); refRe.FindString(v) == v {
			return v
		}
		return ""
	}
	for i, c := range changes {
		from, to := reference(then[c.Key]), reference(now[c.Key])
		if c.Change == "edited" && from != "" && to != "" && !slices.Contains(sealed, c.Key) {
			changes[i].From, changes[i].To = from, to
		}
	}
}

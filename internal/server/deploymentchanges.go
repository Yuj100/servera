package server

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
)

// DeploymentChanges is what a deployment brought that the one before it did not have: what tells it
// from its neighbours in a list (docs/design/experience.md, "Ship"). Names of variables, never values.
type DeploymentChanges struct {
	Code      bool             `json:"code" description:"Another commit, upload, function code or build of the image."`
	Settings  []SettingChange  `json:"settings" nullable:"false"`
	Variables []VariableChange `json:"variables,omitempty" description:"Its own and shared ones; only for those who may read variables."`
}

// codeOf is what a deployment ran, apart from its settings.
func (d Deployment) codeOf() [4]string {
	return [4]string{d.Source.Commit, d.Source.UploadSHA256, d.Source.Bundle, d.Source.Digest}
}

func deploymentChanges(d, before Deployment) *DeploymentChanges {
	out := &DeploymentChanges{Code: d.codeOf() != before.codeOf(), Settings: settingChanges(before.Settings, d.Settings)}
	// An image has its digest once it is pulled. Until then, and where that failed, its name tells.
	if d.Config.Source.Type == model.SourceImage && d.codeOf() == [4]string{} {
		out.Code = d.Config.Source.Image != before.Config.Source.Image
	}
	if d.sendsRequest() && d.codeOf() == [4]string{} { // what it sends is a setting
		out.Code = !before.sendsRequest()
	}
	return out
}

// tellChanges says of each deployment what it changed. deps are one service's in one environment, newest
// first; what the last of them changed is known only when it was the first there ever was, so a page
// brings the one before it along. variables also names the variables, for those who may see them.
func (s *Server) tellChanges(ctx context.Context, deps []Deployment, variables bool) error {
	ids := make([]uuid.UUID, len(deps))
	for i := range deps {
		ids[i] = deps[i].ID
		if i+1 < len(deps) {
			deps[i].Changes = deploymentChanges(deps[i], deps[i+1])
		}
	}
	if !variables {
		return nil
	}
	hashes, err := s.store.DeploymentVarsHashes(ctx, ids)
	if err != nil {
		return err
	}
	snaps := map[uuid.UUID]VariablesSnapshot{}
	snapshot := func(id uuid.UUID) (VariablesSnapshot, bool) {
		if snap, ok := snaps[id]; ok {
			return snap, true
		}
		snap, ok, err := s.store.DeploymentVariables(ctx, id)
		if err != nil || !ok {
			return snap, false
		}
		snaps[id] = snap
		return snap, true
	}
	// One that has only been asked for goes out with the variables of now.
	if len(deps) > 0 && deps[0].Changes != nil && hashes[deps[0].ID] == "" && slices.Contains(inProgressStatuses(), deps[0].Status) {
		vars, err := s.store.ListVariables(ctx, deps[0].EnvironmentID, nil, true)
		if err != nil {
			return err
		}
		snaps[deps[0].ID] = snapshotOf(vars, deps[0].ServiceID)
		hashes[deps[0].ID] = variablesFingerprint(vars, deps[0].ServiceID)
	}
	for i := range deps {
		if deps[i].Changes == nil || hashes[deps[i].ID] == "" {
			continue
		}
		// One that was cancelled before it began has no variables to compare with.
		j := i + 1
		for j < len(deps) && hashes[deps[j].ID] == "" {
			j++
		}
		if j == len(deps) || hashes[deps[j].ID] == hashes[deps[i].ID] {
			continue
		}
		now, ok := snapshot(deps[i].ID)
		then, ok2 := snapshot(deps[j].ID)
		if ok && ok2 {
			deps[i].Changes.Variables = append(diffVariables(then.Own, now.Own), diffVariables(then.Shared, now.Shared)...)
		}
	}
	return nil
}

// takenBack says whether the change the newest deployment failed with is gone again: the service is to
// run what already runs, so there is nothing left to mend. Put Back does that, and so does typing the old
// value.
func (s *Server) takenBack(ctx context.Context, serviceID, envID, failedID uuid.UUID) bool {
	failed, err := s.store.GetDeployment(ctx, failedID)
	if err != nil {
		return false
	}
	live, err := s.store.ActiveDeployment(ctx, serviceID, envID)
	if err != nil {
		return false
	}
	sv, err := s.store.GetService(ctx, serviceID)
	if err != nil {
		return false
	}
	inst, err := s.store.GetInstance(ctx, serviceID, envID)
	if err != nil {
		return false
	}
	vars, err := s.store.ListVariables(ctx, envID, nil, true)
	if err != nil {
		return false
	}
	hashes, err := s.store.DeploymentVarsHashes(ctx, []uuid.UUID{live.ID, failed.ID})
	if err != nil {
		return false
	}
	differs := func(d Deployment) bool {
		return len(changedSections(sv, inst.Config, d.Settings)) > 0 || variablesChangedSince(vars, serviceID, hashes[d.ID], d.CreatedAt)
	}
	// A failure of the newest code stands until newer code is live, whatever the settings are.
	return failed.codeOf() == live.codeOf() && !differs(live) && differs(failed)
}

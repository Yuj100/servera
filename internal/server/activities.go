package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
)

// Live Activities on paired phones (ADR 0077). A phone that starts a deploy shows it on its Lock
// Screen and in the Dynamic Island, and hands the installation the activity's own push token. The
// installation follows the deployment and sends each new phase through the relay the phone's
// notifications use; when the deployment ends it ends the activity and forgets it. Apple draws a
// Live Activity without the app, so its state cannot be sealed: it holds the phase and when it
// began, never a name, which the phone put in the activity itself.

const (
	activityPoll = 3 * time.Second
	// A deploy followed longer than this is let go: its activity ends where it stands.
	activityMaxAge = 3 * time.Hour
)

var activityTokenRe = regexp.MustCompile(`^[0-9a-fA-F]{32,256}$`)

type liveActivityRequest struct {
	DeploymentID uuid.UUID `json:"deploymentId"`
	Token        string    `json:"token" description:"The Live Activity's push token, in hex."`
}

// activityState is the activity's content-state, as the app decodes it.
type activityState struct {
	Phase string `json:"phase"`
	Since int64  `json:"since" description:"When the phase began, in Unix seconds."`
}

// followDeployment is called by a paired phone that started a Live Activity for a deployment.
func (s *Server) followDeployment(w http.ResponseWriter, r *http.Request) {
	id, ok := s.currentDevice(w, r)
	if !ok {
		return
	}
	var in liveActivityRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if !activityTokenRe.MatchString(in.Token) {
		writeError(w, http.StatusBadRequest, "token must be the Live Activity's push token, in hex")
		return
	}
	// Updates go through the relay the phone's notifications use.
	if _, err := s.store.phoneSubscription(r.Context(), id); errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusConflict, "turn on notifications on this phone first")
		return
	} else if err != nil {
		s.fail(w, err)
		return
	}
	dep, err := s.store.GetDeployment(r.Context(), in.DeploymentID)
	if err != nil {
		s.fail(w, err)
		return
	}
	sv, err := s.store.GetService(r.Context(), dep.ServiceID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if _, err := s.store.ProjectRole(r.Context(), principal(r.Context()).UserID, sv.ProjectID); err != nil {
		writeError(w, http.StatusNotFound, "This is not here any more")
		return
	}
	if _, err := s.store.db.Exec(r.Context(), `INSERT INTO live_activities (deployment_id,device_id,token) VALUES ($1,$2,$3)
		ON CONFLICT (deployment_id,device_id) DO UPDATE SET token=$3, phase=''`, dep.ID, id, in.Token); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type followedDeployment struct {
	deploymentID, deviceID uuid.UUID
	token, sent            string
	created                time.Time
	dep                    Deployment
}

// runLiveActivities follows the deployments phones show as Live Activities.
func (s *Server) runLiveActivities(ctx context.Context) {
	t := time.NewTicker(activityPoll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.updateLiveActivities(ctx)
		}
	}
}

func (s *Server) updateLiveActivities(ctx context.Context) {
	rows, err := s.store.db.Query(ctx, `SELECT deployment_id, device_id, token, phase, created_at FROM live_activities`)
	if err != nil {
		return
	}
	var list []followedDeployment
	for rows.Next() {
		var f followedDeployment
		if rows.Scan(&f.deploymentID, &f.deviceID, &f.token, &f.sent, &f.created) == nil {
			list = append(list, f)
		}
	}
	rows.Close()
	for _, f := range list {
		dep, err := s.store.GetDeployment(ctx, f.deploymentID)
		if errors.Is(err, ErrNotFound) {
			s.forgetActivity(ctx, f)
			continue
		} else if err != nil {
			continue
		}
		f.dep = dep
		state := deploymentActivityState(dep)
		ended := activityEnded(dep.Status) || time.Since(f.created) > activityMaxAge
		if state.Phase == f.sent && !ended {
			continue
		}
		s.sendActivity(ctx, f, state, ended)
	}
}

// activityEnded: the deployment went live or will not, so its activity ends. A live deployment is
// not "ended" for the deployer, but the deploy is.
func activityEnded(status DeploymentStatus) bool {
	return status == StatusActive || status == StatusSkipped || slices.Contains(endedStatuses(), status)
}

// deploymentActivityState is the phase a deployment is in and when that phase began.
func deploymentActivityState(dep Deployment) activityState {
	since, phase := dep.CreatedAt, dep.Status
	if phase == StatusBuilding && (dep.Config.Source.Type == model.SourceImage || dep.Config.Source.Type == model.SourceHTTP) && dep.Source.Upload == "" {
		phase = StatusDeploying // it is fetched, not built
	}
	if phase == StatusFailed && dep.Check != nil && dep.Check.Result == "held" {
		phase = "held" // it did not fail by itself (ADR 0105); an app that does not know the word shows it as it is
	}
	switch {
	case slices.Contains(endedStatuses(), dep.Status) && dep.FinishedAt != nil:
		since = *dep.FinishedAt
	case activityEnded(dep.Status):
		// Live, or skipped: no time is kept for it, and it is sent within a poll of happening.
		since = time.Now()
	case dep.Status == StatusDeploying && dep.StartedAt != nil:
		since = *dep.StartedAt
	case dep.Status == StatusBuilding && dep.BuildStartedAt != nil:
		since = *dep.BuildStartedAt
	}
	return activityState{Phase: string(phase), Since: since.Unix()}
}

func (s *Server) sendActivity(ctx context.Context, f followedDeployment, state activityState, ended bool) {
	sub, err := s.store.phoneSubscription(ctx, f.deviceID)
	if err != nil {
		// The phone turned notifications off or was unpaired: nothing carries the update.
		s.forgetActivity(ctx, f)
		return
	}
	in := map[string]any{"token": f.token, "event": "update", "state": state}
	if ended {
		in["event"] = "end"
		// A failure stays a while to be seen; a success leaves sooner.
		keep := 10 * time.Minute
		if f.dep.Status == StatusFailed || f.dep.Status == StatusCrashed {
			keep = 30 * time.Minute
		}
		in["dismissAt"] = time.Now().Add(keep).Unix()
	}
	body, _ := json.Marshal(in)
	status, err := s.relayCall(ctx, http.MethodPost, sub.RelayURL+"/v1/activity", sub.grant, body)
	switch {
	case status == http.StatusGone || ended && err == nil:
		s.forgetActivity(ctx, f)
	case err == nil:
		_, _ = s.store.db.Exec(ctx, `UPDATE live_activities SET phase=$3 WHERE deployment_id=$1 AND device_id=$2`,
			f.deploymentID, f.deviceID, state.Phase)
	case status >= 400 && status < 500 && status != http.StatusTooManyRequests:
		s.log.Warn("the relay refused a Live Activity update", "err", err)
		s.forgetActivity(ctx, f)
	}
}

func (s *Server) forgetActivity(ctx context.Context, f followedDeployment) {
	_, _ = s.store.db.Exec(ctx, `DELETE FROM live_activities WHERE deployment_id=$1 AND device_id=$2`, f.deploymentID, f.deviceID)
}

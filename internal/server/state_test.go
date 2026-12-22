package server

import "testing"

// Every mix of what serves, what ended last and what is on its way, and the one answer to it.
func TestServiceState(t *testing.T) {
	for name, c := range map[string]struct {
		in     stateInput
		want   ServiceState
		serves bool
		status string // for apps from before the state
	}{
		"never deployed":                    {stateInput{}, ServiceState{Is: "none"}, false, ""},
		"first build":                       {stateInput{doing: StatusBuilding}, ServiceState{Is: "none", Doing: "building"}, false, "building"},
		"first pull of an image":            {stateInput{doing: StatusBuilding, image: true}, ServiceState{Is: "none", Doing: "deploying"}, false, "deploying"},
		"an image waits its turn":           {stateInput{doing: StatusQueued, image: true}, ServiceState{Is: "none", Doing: "queued"}, false, "queued"},
		"online":                            {stateInput{live: true, settled: StatusActive}, ServiceState{Is: "online"}, true, "active"},
		"online, last deployment failed":    {stateInput{live: true, settled: StatusFailed}, ServiceState{Is: "online", LastFailed: true}, true, "active"},
		"online, last one held back":        {stateInput{live: true, settled: StatusFailed, held: true}, ServiceState{Is: "online", LastFailed: true, LastHeld: true}, true, "active"},
		"online, the next one builds":       {stateInput{live: true, settled: StatusActive, doing: StatusQueued}, ServiceState{Is: "online", Doing: "queued"}, true, "queued"},
		"online, failed, tried again":       {stateInput{live: true, settled: StatusFailed, doing: StatusDeploying}, ServiceState{Is: "online", Doing: "deploying", LastFailed: true}, true, "deploying"},
		"first deploy failed":               {stateInput{settled: StatusFailed}, ServiceState{Is: "down"}, false, "failed"},
		"crashed":                           {stateInput{settled: StatusCrashed}, ServiceState{Is: "down"}, false, "failed"},
		"crashed, a fix builds":             {stateInput{settled: StatusCrashed, doing: StatusBuilding}, ServiceState{Is: "down", Doing: "building"}, false, "building"},
		"stopped":                           {stateInput{settled: StatusRemoved}, ServiceState{Is: "stopped"}, false, "removed"},
		"scheduled":                         {stateInput{live: true, settled: StatusActive, cron: true}, ServiceState{Is: "scheduled"}, true, "active"},
		"a job that never went live":        {stateInput{settled: StatusFailed, cron: true}, ServiceState{Is: "down"}, false, "failed"},
		"asleep":                            {stateInput{live: true, settled: StatusActive, asleep: true}, ServiceState{Is: "asleep"}, true, "active"},
		"idle":                              {stateInput{live: true, settled: StatusActive, idle: true}, ServiceState{Is: "idle"}, true, "active"},
		"its server is away":                {stateInput{live: true, settled: StatusActive, lost: true}, ServiceState{Is: "unknown"}, false, "active"},
		"its server is away, and it failed": {stateInput{live: true, settled: StatusFailed, lost: true}, ServiceState{Is: "unknown", LastFailed: true}, false, "active"},
	} {
		t.Run(name, func(t *testing.T) {
			got := serviceState(c.in)
			if got != c.want {
				t.Errorf("state %+v, want %+v", got, c.want)
			}
			if got.serves() != c.serves || got.status() != c.status {
				t.Errorf("serves %v, status %q; want %v, %q", got.serves(), got.status(), c.serves, c.status)
			}
		})
	}
}

func TestFirstSentence(t *testing.T) {
	for in, want := range map[string]string{
		"":                                      "",
		"The build failed. See its logs.":       "The build failed",
		"exit code 1\nnpm ERR! missing script":  "exit code 1",
		"node 22.4 is not available":            "node 22.4 is not available",
		"  It did not listen on port 3000.  \n": "It did not listen on port 3000",
	} {
		if got := firstSentence(in); got != want {
			t.Errorf("firstSentence(%q) = %q, want %q", in, got, want)
		}
	}
}

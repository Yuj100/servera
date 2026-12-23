package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// What the control plane can name on this server (ADR 0117): the containers, volumes and networks of
// services, by the names the planner gives them. Servera's own, the host's folders and the host's
// network are not among them. Names are matched whole: Docker takes a container's id for its name, and a
// path for a volume's.

var (
	// workloadContainer is a replica of a deployment. The agent's own helpers have other names, and
	// some of them have the Docker socket.
	workloadContainer = regexp.MustCompile(`^srv-[A-Za-z0-9_.-]*-[0-9a-f]{32}-[0-9]+$`)
	// madeContainer is one the agent makes for the control plane under a name it is given.
	madeContainer  = regexp.MustCompile(`^srv-[A-Za-z0-9_.-]+$`)
	serviceVolume  = regexp.MustCompile(`^servera-vol-[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	serviceNetwork = regexp.MustCompile(`^servera-env-[0-9a-f]{32}$`)
)

// belongs refuses a name that is not one of those pattern allows. An empty one is nothing asked for.
func belongs(pattern *regexp.Regexp, what, name string) error {
	if name == "" || pattern.MatchString(name) {
		return nil
	}
	return fmt.Errorf("%q is not a service's %s", name, what)
}

func mountsBelong(mounts []protocol.Mount) error {
	for _, m := range mounts {
		if err := belongs(serviceVolume, "volume", m.Volume); err != nil {
			return err
		}
	}
	return nil
}

// named are the fields by which requests name something on this server, whatever their kind.
type named struct {
	Container       string           `json:"container"`
	SourceContainer string           `json:"sourceContainer"`
	Volume          string           `json:"volume"`
	Network         string           `json:"network"`
	Mounts          []protocol.Mount `json:"mounts"`
}

func (n named) check() error {
	return errors.Join(belongs(workloadContainer, "container", n.Container), belongs(workloadContainer, "container", n.SourceContainer),
		belongs(serviceVolume, "volume", n.Volume), belongs(serviceNetwork, "network", n.Network), mountsBelong(n.Mounts))
}

// controlPlaneDB is the one container of Servera's own the control plane asks something of: the nightly
// backup of its database.
const controlPlaneDB = "servera-db"

// checkRequest refuses a request that names what is not a service's.
func checkRequest(req protocol.Request) error {
	var in struct {
		named
		Name  string `json:"name"`
		Image string `json:"image"`
		Base  named  `json:"base"` // binlog_replay's dump
		Old   named  `json:"old"`  // check_pages' two versions
		New   named  `json:"new"`
	}
	if len(req.Payload) == 0 {
		return nil
	}
	if err := json.Unmarshal(req.Payload, &in); err != nil {
		return err
	}
	if req.Kind == protocol.RequestBackup && in.Container == controlPlaneDB {
		in.Container = ""
	}
	errs := []error{in.named.check(), in.Base.check(), in.Old.check(), in.New.check()}
	switch req.Kind {
	case protocol.RequestExec:
		errs = append(errs, belongs(madeContainer, "container", in.Name))
	case protocol.RequestBuild, protocol.RequestImageReceive:
		// Another name could be the image this agent starts its helpers from.
		if !builtTag(in.Image) {
			errs = append(errs, fmt.Errorf("%q is not the name of a service's build", in.Image))
		}
	}
	return errors.Join(errs...)
}

// checkDesired refuses a desired state that names what is not a service's.
func checkDesired(ds *protocol.DesiredState) error {
	var errs []error
	add := func(err error) { errs = append(errs, err) }
	for _, n := range ds.Networks {
		add(belongs(serviceNetwork, "network", n.Name))
	}
	for _, v := range ds.Volumes {
		add(belongs(serviceVolume, "volume", v.Name))
	}
	for _, w := range ds.Workloads {
		add(belongs(workloadContainer, "container", w.Name))
		add(belongs(serviceNetwork, "network", w.Network))
		add(mountsBelong(w.Mounts))
	}
	for _, a := range ds.Addresses {
		add(belongs(madeContainer, "container", a.Name))
		add(belongs(serviceNetwork, "network", a.Network))
	}
	for _, p := range ds.Proxies {
		add(belongs(madeContainer, "container", p.Name))
		add(belongs(serviceNetwork, "network", p.Network))
	}
	for _, p := range ds.Poolers {
		add(belongs(madeContainer, "container", p.Name))
		add(belongs(workloadContainer, "container", p.Workload))
	}
	if ds.Takeover != nil {
		for _, r := range ds.Takeover.Registers {
			add(belongs(workloadContainer, "container", r.Container))
		}
	}
	return errors.Join(errs...)
}

// needsProof are the requests that change Servera itself on this server.
func needsProof(kind string) bool {
	return kind == protocol.RequestStartUpgrade || kind == protocol.RequestStartHomeMove || kind == protocol.RequestStartHomeReceiver
}

var errNeedsProof = errors.New("this server's agent cannot tell that this is its control plane, which has not proven itself and is reached over plain ws://: update Servera on the control plane's server first, or run upgrade.sh here")

// certain reports whether what the agent is connected to at addr is its control plane for sure: it
// proved itself, or its address says who it is, or Docker does.
func certain(sealed bool, addr string) bool {
	if sealed || vouched(addr) {
		return true
	}
	u, err := url.Parse(addr)
	return err == nil && model.OwnContainer(strings.TrimSuffix(u.Hostname(), "."+systemNetwork))
}

// mayAsk says why a request is not carried out, if so.
func mayAsk(req protocol.Request, certain bool) error {
	if needsProof(req.Kind) && !certain {
		return errNeedsProof
	}
	return checkRequest(req)
}

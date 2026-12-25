package server

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// refRe matches variable references: ${{ Service.VAR }}, ${{ shared.VAR }} and ${{ VAR }}
// (a variable of the same service). Service names may contain dots and spaces
// (e.g. ${{api.example.com.PORT}}); the last dot separates the variable name.
var refRe = regexp.MustCompile(`\$\{\{\s*(?:([^{}]+?)\.)?([A-Za-z_][A-Za-z0-9_]*)\s*\}\}`)

// refScope is the service a reference names, without the spaces around it and without the quotes
// Railway uses for names with dots or spaces: ${{"api.example.com".URL}}, ${{'My App'.URL}}.
func refScope(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

// railwayAliases are the RAILWAY_* variables a project with Railway compatibility gets, each the
// value of the SERVERA_* one it names (ADR 0068).
var railwayAliases = map[string]string{
	"RAILWAY_SERVICE_ID": "SERVERA_SERVICE_ID", "RAILWAY_SERVICE_NAME": "SERVERA_SERVICE_NAME",
	"RAILWAY_PROJECT_ID": "SERVERA_PROJECT_ID", "RAILWAY_PROJECT_NAME": "SERVERA_PROJECT_NAME",
	"RAILWAY_ENVIRONMENT_ID": "SERVERA_ENVIRONMENT_ID", "RAILWAY_ENVIRONMENT_NAME": "SERVERA_ENVIRONMENT_NAME",
	"RAILWAY_ENVIRONMENT": "SERVERA_ENVIRONMENT_NAME", "RAILWAY_PUBLIC_DOMAIN": "SERVERA_PUBLIC_DOMAIN",
	"RAILWAY_TCP_PROXY_DOMAIN": "SERVERA_TCP_PROXY_DOMAIN", "RAILWAY_TCP_PROXY_PORT": "SERVERA_TCP_PROXY_PORT",
	"RAILWAY_TCP_APPLICATION_PORT": "SERVERA_TCP_APPLICATION_PORT",
}

// ResolvedEnv computes the final environment of a service in an environment:
//
//  1. Servera-provided variables (PORT, SERVERA_*, and with Railway compatibility RAILWAY_*)
//  2. shared variables of the environment
//  3. the service's own variables (win over shared ones)
//
// and adds, where a name is free still, those of extensions (ADR 0129),
//
// then expands ${{Service.VAR}} and ${{shared.VAR}} references, recursively, with cycle
// detection. References to unknown variables resolve to an empty string and are
// reported in the returned warnings.
func (s *Server) ResolvedEnv(ctx context.Context, projectID, envID, serviceID uuid.UUID, deploymentID *uuid.UUID) (map[string]string, []string, error) {
	resolve, err := s.envResolver(ctx, projectID, envID)
	if err != nil {
		return nil, nil, err
	}
	env, warnings := resolve(serviceID, deploymentID)
	return env, warnings, nil
}

// envResolver loads what resolving needs once for an environment and returns a function that
// resolves one service's environment from it, so a caller that needs every service (the canvas)
// reads the database once instead of once per service.
func (s *Server) envResolver(ctx context.Context, projectID, envID uuid.UUID) (func(serviceID uuid.UUID, deploymentID *uuid.UUID) (map[string]string, []string), error) {
	resolve, err := s.envResolverSealed(ctx, projectID, envID)
	if err != nil {
		return nil, err
	}
	return func(serviceID uuid.UUID, deploymentID *uuid.UUID) (map[string]string, []string) {
		env, warnings, _ := resolve(serviceID, deploymentID)
		return env, warnings
	}, nil
}

// envResolverSealed is envResolver that also says which of the resolved variables hold a sealed
// value (ADR 0051): a sealed variable itself, or one whose references reach one, at any depth.
// Whatever shows values (the API) leaves those out.
func (s *Server) envResolverSealed(ctx context.Context, projectID, envID uuid.UUID) (func(serviceID uuid.UUID, deploymentID *uuid.UUID) (map[string]string, []string, map[string]bool), error) {
	services, vars, err := s.store.servicesAndVariables(ctx, projectID, envID)
	if err != nil {
		return nil, err
	}
	project, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	env, err := s.store.GetEnvironment(ctx, envID)
	if err != nil {
		return nil, err
	}
	domains, err := s.store.EnvironmentDomains(ctx, envID)
	if err != nil {
		return nil, err
	}
	tcpProxies, err := s.store.EnvironmentTCPProxies(ctx, envID)
	if err != nil {
		return nil, err
	}

	buckets, err := s.store.EnvironmentBuckets(ctx, envID)
	if err != nil {
		return nil, err
	}
	pooled, err := s.store.PooledInstances(ctx)
	if err != nil {
		return nil, err
	}

	added, err := s.store.extensionVariables(ctx, envID)
	if err != nil {
		return nil, err
	}

	byID := map[uuid.UUID]Service{}
	for _, sv := range services {
		byID[sv.ID] = sv
	}
	bySlugOrName := servicesByScope(services)

	// scopes: "shared" and each service id → key → raw value
	shared := map[string]string{}
	perService := map[uuid.UUID]map[string]string{}
	sealed := map[string]bool{} // "shared.KEY" and "svc:<id>.KEY", as references are named below
	for _, v := range vars {
		if v.ServiceID == nil {
			shared[v.Key] = v.Value
			if v.Sealed {
				sealed["shared."+v.Key] = true
			}
			continue
		}
		if v.Sealed {
			sealed["svc:"+v.ServiceID.String()+"."+v.Key] = true
		}
		if perService[*v.ServiceID] == nil {
			perService[*v.ServiceID] = map[string]string{}
		}
		perService[*v.ServiceID][v.Key] = v.Value
	}

	// Provided variables for every service, so ${{api.SERVERA_PRIVATE_DOMAIN}} works.
	provided := func(sv Service) map[string]string {
		m := map[string]string{
			"SERVERA_SERVICE_ID":       sv.ID.String(),
			"SERVERA_SERVICE_NAME":     sv.Name,
			"SERVERA_PROJECT_ID":       project.ID.String(),
			"SERVERA_PROJECT_NAME":     project.Name,
			"SERVERA_ENVIRONMENT_ID":   env.ID.String(),
			"SERVERA_ENVIRONMENT_NAME": env.Name,
			"SERVERA_PRIVATE_DOMAIN":   sv.Slug + ".servera.internal",
		}
		for _, d := range domains {
			if d.ServiceID == sv.ID {
				if _, ok := m["SERVERA_PUBLIC_DOMAIN"]; !ok {
					m["SERVERA_PUBLIC_DOMAIN"] = d.Hostname
					m["SERVERA_PUBLIC_URL"] = s.openURL(d.Hostname)
				}
			}
		}
		for _, p := range tcpProxies {
			if p.ServiceID == sv.ID {
				if _, ok := m["SERVERA_TCP_PROXY_PORT"]; !ok {
					m["SERVERA_TCP_PROXY_DOMAIN"] = s.tcpProxyHost(ctx, sv.ID, envID)
					m["SERVERA_TCP_PROXY_PORT"] = strconv.Itoa(p.PublicPort)
					m["SERVERA_TCP_APPLICATION_PORT"] = strconv.Itoa(p.ApplicationPort)
				}
			}
		}
		// Compatibility for apps moved from Railway (ADR 0068).
		if project.RailwayCompat {
			for k, v := range railwayAliases {
				if val, ok := m[v]; ok {
					m[k] = val
				}
			}
			m["RAILWAY_PRIVATE_DOMAIN"] = sv.Slug + ".railway.internal"
		}
		// A Postgres database with its pooler on (ADR 0062).
		if pooled[[2]uuid.UUID{sv.ID, envID}].PoolOn() && engineOf(sv.Template) == "postgres" {
			m["DATABASE_POOL_URL"] = poolURL(sv.Slug)
		}
		if b, ok := buckets[sv.ID]; ok {
			for k, v := range s.bucketVariables(b) {
				m[k] = v
			}
		}
		return m
	}

	// lookupScope returns the variables visible under a scope name, or without one those of the service
	// the value belongs to, and a canonical key for cycle detection.
	lookupScope := func(scope string, owner Service) (map[string]string, string, bool) {
		if strings.EqualFold(scope, "shared") {
			return shared, "shared", true
		}
		sv, ok := owner, true
		if scope != "" {
			sv, ok = bySlugOrName[strings.ToLower(scope)]
		}
		if !ok {
			return nil, "", false
		}
		m := provided(sv)
		for k, v := range perService[sv.ID] {
			m[k] = v
		}
		return m, "svc:" + sv.ID.String(), true
	}

	return func(serviceID uuid.UUID, deploymentID *uuid.UUID) (map[string]string, []string, map[string]bool) {
		var warnings []string
		tainted := false // the value being expanded reached a sealed variable
		var expand func(val string, owner Service, depth int, seen map[string]bool) string
		expand = func(val string, owner Service, depth int, seen map[string]bool) string {
			if depth > 10 {
				warnings = append(warnings, "variable references nested too deeply")
				return val
			}
			return refRe.ReplaceAllStringFunc(val, func(m string) string {
				sub := refRe.FindStringSubmatch(m)
				scope, key := refScope(sub[1]), sub[2]
				vars, canon, ok := lookupScope(scope, owner)
				if scope == "" {
					scope = owner.Slug // ${{VAR}} refers to the same service
				}
				if !ok {
					warnings = append(warnings, fmt.Sprintf("reference to unknown service %q", scope))
					return ""
				}
				id := canon + "." + key
				if sealed[id] {
					tainted = true
				}
				if seen[id] {
					warnings = append(warnings, "circular variable reference: "+scope+"."+key)
					return ""
				}
				raw, ok := vars[key]
				if !ok {
					warnings = append(warnings, fmt.Sprintf("reference to unknown variable %s.%s", scope, key))
					return ""
				}
				next := map[string]bool{id: true}
				for k := range seen {
					next[k] = true
				}
				// A referenced variable's own ${{VAR}} references belong to its service.
				nextOwner := owner
				if canon != "shared" {
					nextOwner = byID[uuid.MustParse(strings.TrimPrefix(canon, "svc:"))]
				}
				return expand(raw, nextOwner, depth+1, next)
			})
		}

		self := byID[serviceID]
		out := provided(self)
		if deploymentID != nil {
			out["SERVERA_DEPLOYMENT_ID"] = deploymentID.String()
			if project.RailwayCompat {
				out["RAILWAY_DEPLOYMENT_ID"] = deploymentID.String()
			}
		}
		for k, v := range shared {
			// Shared variables are meant for apps. One that would run something in a database (PATH,
			// NODE_OPTIONS) does not reach it: there it is set on the database itself (ADR 0108).
			if self.Kind == "database" && runsFromVariables.MatchString(k) {
				continue
			}
			out[k] = v
		}
		for k, v := range perService[serviceID] {
			out[k] = v
		}
		hidden := map[string]bool{}
		for k, v := range out {
			// The service's own variable wins over a shared one of the same name.
			own := "svc:" + self.ID.String() + "." + k
			_, isOwn := perService[serviceID][k]
			tainted = isOwn && sealed[own] || !isOwn && sealed["shared."+k]
			out[k] = expand(v, self, 0, map[string]bool{own: true})
			if tainted {
				hidden[k] = true
			}
		}
		// Those of extensions come last and take no name that is there, so that a person who sets one
		// of the same name wins. Their values are as they are: a reference in one would read what the
		// extension may not. For the same reason no reference reaches them.
		for _, v := range added[serviceID] {
			if _, taken := out[v.Key]; !taken && v.givenTo(self) {
				out[v.Key], hidden[v.Key] = v.value, true
			}
		}
		return out, warnings, hidden
	}, nil
}

// servicePort decides the port a service listens on: the configured port, else PORT
// from its variables, else 8080 (and PORT=8080 is injected so frameworks pick it up).
func servicePort(cfgPort int, env map[string]string) int {
	if cfgPort > 0 {
		return cfgPort
	}
	if p, err := strconv.Atoi(env["PORT"]); err == nil && p > 0 {
		return p
	}
	return 8080
}

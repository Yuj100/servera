package server

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// ---- parsing a line (ADR 0020) ---------------------------------------------------------------

var (
	messageKeys = []string{"msg", "message", "event", "text", "@message"}
	levelKeys   = []string{"level", "severity", "lvl", "levelname", "@level", "log.level"}
)

// parseLogLine reads one line of output: a JSON object gives its message, level and fields;
// anything else is a message, whose level is the one it gives itself.
func parseLogLine(line string) (level, message string, attrs map[string]any) {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
		var obj map[string]any
		if json.Unmarshal([]byte(trimmed), &obj) == nil {
			for _, k := range messageKeys {
				if v, ok := obj[k]; ok {
					if s, ok := v.(string); ok {
						message = s
						delete(obj, k)
						break
					}
				}
			}
			for _, k := range levelKeys {
				if v, ok := obj[k]; ok {
					if l := normalizeLevel(v); l != "" {
						level = l
						delete(obj, k)
						break
					}
				}
			}
			if level == "" {
				level = mongoLevel(obj)
			}
			if message == "" {
				message = trimmed
			}
			if level == "" {
				level = levelOf(message)
			}
			if len(obj) == 0 {
				obj = nil
			}
			return level, message, obj
		}
	}
	return levelOf(line), line, nil
}

// mongoLevel reads MongoDB's severity, a letter under "s" ("I", "W", "D1").
func mongoLevel(obj map[string]any) string {
	s, ok := obj["s"].(string)
	if !ok || s == "" || obj["c"] == nil || obj["ctx"] == nil {
		return ""
	}
	delete(obj, "s")
	return levelLetters[s[:1]]
}

// ---- the query language ----------------------------------------------------------------------
//
//   timeout                     lines whose message contains "timeout"
//   "connection reset"          a phrase
//   @service:api                a service, by name
//   @level:error                a level (debug, info, warn, error)
//   @deployment:3f2a            a deployment, by id or its start
//   @replica:api-1              a replica (container), by name or its start
//   @stream:stderr              where it was written: stdout or stderr
//   @route:/api/*               a field of structured lines; * is a wildcard
//   -@level:info  -healthcheck  not
//   a b  /  a AND b             both
//   a OR b                      either (AND binds tighter)

// logTerm is one condition of a query.
type logTerm struct {
	Negate bool
	Key    string // "" for free text
	Value  string
}

// tokenize splits a query on spaces, keeping quoted phrases together.
func tokenize(q string) []string {
	var out []string
	var cur strings.Builder
	quoted := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range q {
		switch {
		case r == '"':
			quoted = !quoted
		case (r == ' ' || r == '\t') && !quoted:
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

// parseLogQuery turns a query into groups of terms: a line matches when every term of at least
// one group matches.
func parseLogQuery(q string) [][]logTerm {
	var groups [][]logTerm
	var cur []logTerm
	for _, tok := range tokenize(q) {
		switch strings.ToUpper(tok) {
		case "OR":
			if len(cur) > 0 {
				groups = append(groups, cur)
				cur = nil
			}
			continue
		case "AND":
			continue
		}
		t := logTerm{}
		if strings.HasPrefix(tok, "-") && len(tok) > 1 {
			t.Negate = true
			tok = tok[1:]
		}
		if strings.HasPrefix(tok, "@") {
			if k, v, ok := strings.Cut(tok[1:], ":"); ok && k != "" {
				t.Key, t.Value = k, v
			} else {
				t.Value = tok
			}
		} else {
			t.Value = tok
		}
		if t.Value == "" && t.Key == "" {
			continue
		}
		cur = append(cur, t)
	}
	if len(cur) > 0 {
		groups = append(groups, cur)
	}
	return groups
}

// likePattern turns a value with * wildcards into a LIKE pattern, escaping LIKE's own wildcards.
func likePattern(v string, contains bool) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	p := strings.ReplaceAll(r.Replace(v), "*", "%")
	if contains {
		return "%" + p + "%"
	}
	return p
}

var attrKeyRe = regexp.MustCompile(`^[A-Za-z0-9_.\-]{1,100}$`)

// sqlFilter builds a WHERE fragment for a parsed query. args already holds the query's other
// parameters; new ones are appended. serviceIDs resolves a service name to its ids.
func sqlFilter(groups [][]logTerm, args []any, serviceIDs func(name string) []string) (string, []any, error) {
	if len(groups) == 0 {
		return "TRUE", args, nil
	}
	param := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	var ors []string
	for _, g := range groups {
		var ands []string
		for _, t := range g {
			var cond string
			switch strings.ToLower(t.Key) {
			case "":
				cond = "message ILIKE " + param(likePattern(t.Value, true))
			case "service":
				ids := serviceIDs(t.Value)
				if len(ids) == 0 {
					cond = "FALSE"
				} else {
					cond = "service_id = ANY(" + param(ids) + "::uuid[])"
				}
			case "level":
				cond = "level = " + param(normalizeLevelQuery(t.Value))
			case "deployment":
				cond = "deployment_id::text LIKE " + param(likePattern(strings.ToLower(t.Value), false)+"%")
			case "replica":
				cond = "replica ILIKE " + param(likePattern(t.Value, false)+"%")
			case "stream":
				cond = "stream = " + param(strings.ToLower(t.Value))
			default:
				if !attrKeyRe.MatchString(t.Key) {
					return "", nil, validationError{fmt.Errorf("invalid field name %q", t.Key)}
				}
				if t.Value == "" || t.Value == "*" {
					cond = "attributes ? " + param(t.Key)
				} else {
					cond = "attributes->>" + param(t.Key) + " ILIKE " + param(likePattern(t.Value, false))
				}
			}
			if t.Negate {
				cond = "NOT COALESCE(" + cond + ", FALSE)"
			}
			ands = append(ands, cond)
		}
		ors = append(ors, "("+strings.Join(ands, " AND ")+")")
	}
	return "(" + strings.Join(ors, " OR ") + ")", args, nil
}

func normalizeLevelQuery(v string) string {
	if l := normalizeLevel(v); l != "" {
		return l
	}
	return strings.ToLower(v)
}

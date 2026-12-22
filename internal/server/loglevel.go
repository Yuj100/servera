package server

import (
	"regexp"
	"strconv"
	"strings"
)

// ---- a line's level --------------------------------------------------------------------------
//
// The level is what the line itself says: the level its logger wrote into it, or the name of a
// failure at its head. The stream says nothing, since most programs log everything to stderr.
// What is counted, searched and marked as an error follows from here and from nowhere else.

// Log levels a line can have, from calm to loud.
const (
	LevelDebug = "debug"
	LevelInfo  = "info"
	LevelWarn  = "warn"
	LevelError = "error"
)

// levelWords are the names loggers give their levels, with the short ones of logrus, zerolog,
// Serilog and .NET.
var levelWords = map[string]string{
	"error": LevelError, "err": LevelError, "erro": LevelError, "eror": LevelError, "fail": LevelError,
	"fatal": LevelError, "fata": LevelError, "ftl": LevelError, "severe": LevelError,
	"panic": LevelError, "pani": LevelError, "pnc": LevelError,
	"critical": LevelError, "crit": LevelError, "alert": LevelError, "emerg": LevelError, "emergency": LevelError,
	"warn": LevelWarn, "warning": LevelWarn, "wrn": LevelWarn,
	"info": LevelInfo, "inf": LevelInfo, "notice": LevelInfo, "log": LevelInfo,
	"debug": LevelDebug, "debu": LevelDebug, "dbg": LevelDebug, "dbug": LevelDebug, "verbose": LevelDebug,
	"trace": LevelDebug, "trac": LevelDebug, "trc": LevelDebug, "trce": LevelDebug,
}

var levelLetters = map[string]string{"D": LevelDebug, "I": LevelInfo, "W": LevelWarn, "E": LevelError, "F": LevelError}

// normalizeLevel maps a level written as a field onto the four; "" when there is none.
func normalizeLevel(v any) string {
	switch t := v.(type) {
	case string:
		s := strings.ToLower(strings.TrimSpace(t))
		if s == "" {
			return ""
		}
		if l := levelWords[s]; l != "" {
			return l
		}
		return LevelInfo
	case float64: // pino and bunyan: 10 trace … 60 fatal
		switch {
		case t >= 50:
			return LevelError
		case t >= 40:
			return LevelWarn
		case t >= 30:
			return LevelInfo
		}
		return LevelDebug
	}
	return ""
}

var (
	ansiCode = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	// level=error in logfmt, "level":"error" in JSON that is cut off or has something before it.
	levelField = regexp.MustCompile(`(?:^|[\s{,|])"?(?:level|lvl|severity|levelname)(?:=|"\s*:\s*)"?([A-Za-z]+|\d+)`)
	// One letter: klog (E1208 08:31:15), Ruby (E, [2026-…) and apt (E: Unable to …).
	levelLetter = regexp.MustCompile(`^(?:([IWEF])\d{4} \d\d:|([DIWEF]), \[|([WE]): )`)
	// The code of a compiler's message: "error TS2322:", "error[E0308]:".
	levelCode = regexp.MustCompile(`^[ \[][A-Z]+\d+\]?:`)
	// "error: null" in a printed object, "error: 0" in a summary.
	noError = regexp.MustCompile(`^:?\s*(?:null|undefined|none|nil|false|0|''|""|\[\]|\{\})\s*(?:[,;)}\]]|$)`)
	// "Error handler registered" is about errors and is none.
	aboutErrors = regexp.MustCompile(`(?i)^\s+(?:handl(?:er|ers|ing)|logg(?:er|ing)|track(?:er|ing)|report(?:er|ing)|monitoring|boundar(?:y|ies)|rates?|counts?|pages?|levels?|logs?|thresholds?)\b`)
)

// levelOf is the level a plain line gives itself. One that gives itself none is info.
func levelOf(line string) string {
	if strings.IndexByte(line, 0x1b) >= 0 {
		line = ansiCode.ReplaceAllString(line, "")
	}
	// The level stands near the start; what comes later is the message.
	if len(line) > 400 {
		line = line[:400]
	}
	text := strings.TrimLeft(line, " ")
	switch {
	case strings.HasPrefix(line, "\t"), strings.HasPrefix(text, "at "):
		// It carries on the line before: Postgres' statements after a tab, the frames of a stack.
		return LevelInfo
	case strings.HasPrefix(text, "✖ "), strings.HasPrefix(text, "✗ "), strings.HasPrefix(text, "✘ "):
		// A failed step, in Servera's own lines and those of many builders.
		return LevelError
	}
	if strings.Contains(line, "lvl") || strings.Contains(line, "level") || strings.Contains(line, "severity") {
		if m := levelField.FindStringSubmatch(line); m != nil {
			if n, err := strconv.ParseFloat(m[1], 64); err == nil {
				return normalizeLevel(n)
			}
			return normalizeLevel(m[1])
		}
	}
	if m := levelLetter.FindStringSubmatch(line); m != nil {
		return levelLetters[m[1]+m[2]+m[3]]
	}
	first, brackets := true, 0
	for i := 0; i < len(line); {
		if !wordByte(line[i]) {
			switch line[i] {
			case '[':
				brackets++
			case ']':
				brackets--
			}
			i++
			continue
		}
		start := i
		for i < len(line) && wordByte(line[i]) {
			i++
		}
		if l := wordLevel(line[:start], line[start:i], line[i:], first); l != "" {
			return l
		}
		// "[api] Error connecting": a name in brackets stands before the first word too.
		first = first && (brackets > 0 || preamble(line[start:i]))
	}
	return LevelInfo
}

// preamble says whether a word only leads up to the first one: a part of a time, the letter of a
// process, npm's name.
func preamble(word string) bool {
	switch word {
	case "Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec",
		"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun", "UTC", "GMT", "AM", "PM", "npm":
		return true
	}
	return len(word) == 1 || strings.ContainsAny(word, "0123456789")
}

func wordByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
}

// wordLevel is the level a word gives its line by the way it stands there: "ERROR", "[error]",
// "error:", or "Error" as the first word. In the middle of a sentence, in quotes or as part of a
// name it gives none.
func wordLevel(before, word, after string, first bool) string {
	prev, next := byte(' '), byte(' ')
	if before != "" {
		prev = before[len(before)-1]
	}
	if after != "" {
		next = after[0]
	}
	label := next == ':' && !strings.HasPrefix(after, "::") && !strings.HasPrefix(after, "://")
	upper := word == strings.ToUpper(word)

	switch {
	case strings.IndexByte("\"'`/-=@", prev) >= 0:
		return ""
	case word == "DETAIL" || word == "HINT" || word == "STATEMENT" || word == "CONTEXT" || word == "QUERY":
		// Postgres quotes what the error before was about: its words are not its level.
		if label {
			return LevelInfo
		}
	case word == "Traceback" && strings.HasPrefix(after, " (most recent call last)"),
		word == "panicked" && strings.HasPrefix(after, " at "),
		strings.HasPrefix(word, "ERR_PNPM_"):
		return LevelError
	case prev == '[' && next == ']' && len(word) == 1:
		return levelLetters[word]
	}

	level := levelWords[strings.ToLower(word)]
	loud := level == LevelWarn || level == LevelError
	switch {
	case level == "" || prev == '.' && !label || loud && noError.MatchString(after):
	case label && (loud || upper || first):
		return level
	case (prev == '[' || prev == ':') && next == ']' || prev == '<' && next == '>':
		return level
	case levelCode.MatchString(after):
		return level
	case strings.IndexByte("\"'`-=", next) >= 0 || next == '.' && len(after) > 1 && after[1] != ' ':
	case first && !aboutErrors.MatchString(after) && (word == "FAIL" || strings.EqualFold(word, "error") || strings.EqualFold(word, "fatal") ||
		strings.EqualFold(word, "warn") || strings.EqualFold(word, "warning")):
		return level
	case upper && word != "FAIL" && word != "ALERT" && !(loud && strings.Contains(strings.ToLower(before), "level")):
		return level
	}
	return failureLevel(word, after)
}

// failureLevel reads the name of a failure at the head of its message: "TypeError: …",
// "java.io.IOException", "ActionController::RoutingError (No route …", "DeprecationWarning: …".
func failureLevel(word, after string) string {
	heads := after == "" || after[0] == ':' && !strings.HasPrefix(after, "::") || after[0] == ')' ||
		strings.HasPrefix(after, " (") || strings.HasPrefix(after, " [")
	switch {
	case !heads || word[0] < 'A' || word[0] > 'Z' || noError.MatchString(after) && after != "":
	case strings.HasSuffix(word, "Error"), strings.HasSuffix(word, "Exception"):
		return LevelError
	case strings.HasSuffix(word, "Warning"):
		return LevelWarn
	}
	return ""
}

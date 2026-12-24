package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/servera-build/servera/internal/dbengine"
)

// Redis (Valkey) for the database browser. Keys are listed with SCAN, never KEYS (which blocks
// the server while it walks every key), inside one Lua script that also reads each key's type,
// TTL and size, so a page is one round trip. Keys and values travel hex-encoded: they are bytes,
// not text.

// redisCmd runs the image's CLI (valkey-cli, or redis-cli on Redis's own image) with the
// container's password; arguments follow.
func redisCmd(args ...string) []string {
	return append([]string{"sh", "-c", `REDISCLI_AUTH="$REDIS_PASSWORD" exec "` + dbengine.RedisClient + `" "$@"`, "sh"}, args...)
}

const luaHex = `local function hex(s) return (s:gsub('.', function(c) return string.format('%02x', string.byte(c)) end)) end
local function unhex(h) return (h:gsub('..', function(c) return string.char(tonumber(c, 16)) end)) end
`

const luaScan = luaHex + `
local pattern, cursor, limit = ARGV[1], ARGV[2], tonumber(ARGV[3])
local found, iter = {}, 0
repeat
  -- Steps of about the page's size: a step's keys are all kept (the cursor has moved past them).
  local r = redis.call('SCAN', cursor, 'MATCH', pattern, 'COUNT', limit)
  cursor = r[1]
  for _, k in ipairs(r[2]) do found[#found + 1] = k end
  iter = iter + 1
until cursor == '0' or #found >= limit or iter * limit >= 100000
local keys = {}
for i, k in ipairs(found) do
  local t = redis.call('TYPE', k)['ok']
  local n, p = 0, ''
  if t == 'string' then n = redis.call('STRLEN', k); p = redis.call('GETRANGE', k, 0, 159)
  elseif t == 'hash' then n = redis.call('HLEN', k)
  elseif t == 'list' then n = redis.call('LLEN', k)
  elseif t == 'set' then n = redis.call('SCARD', k)
  elseif t == 'zset' then n = redis.call('ZCARD', k)
  elseif t == 'stream' then n = redis.call('XLEN', k) end
  keys[i] = {hex(k), t, redis.call('PTTL', k), n, hex(p)}
end
return cjson.encode({cursor, redis.call('DBSIZE'), keys})
`

const luaKey = luaHex + `
local k = unhex(ARGV[1])
local t = redis.call('TYPE', k)['ok']
local size, items = 0, {}
local function scanAll(cmd)
  local c, out = '0', {}
  repeat
    local r = redis.call(cmd, k, c, 'COUNT', 200)
    c = r[1]
    for _, v in ipairs(r[2]) do out[#out + 1] = hex(v) end
  until c == '0' or #out >= 1000
  return out
end
if t == 'string' then size = redis.call('STRLEN', k); items = {hex(redis.call('GETRANGE', k, 0, 1048575))}
elseif t == 'hash' then size = redis.call('HLEN', k); items = scanAll('HSCAN')
elseif t == 'list' then size = redis.call('LLEN', k); for i, v in ipairs(redis.call('LRANGE', k, 0, 499)) do items[i] = hex(v) end
elseif t == 'set' then size = redis.call('SCARD', k); items = scanAll('SSCAN')
elseif t == 'zset' then size = redis.call('ZCARD', k); for i, v in ipairs(redis.call('ZRANGE', k, 0, 499, 'WITHSCORES')) do items[i] = hex(v) end
elseif t == 'stream' then
  size = redis.call('XLEN', k)
  for i, e in ipairs(redis.call('XREVRANGE', k, '+', '-', 'COUNT', 100)) do
    local f = {}
    for j, v in ipairs(e[2]) do f[j] = hex(v) end
    items[i] = {e[1], f}
  end
end
local mem = redis.pcall('MEMORY', 'USAGE', k)
if type(mem) ~= 'number' then mem = -1 end
return cjson.encode({t, redis.call('PTTL', k), size, items, mem})
`

// luaWrite answers with a number, or with why it refused. What an edit changes is looked at whole
// before any of it is written.
const luaWrite = luaHex + `
local op, k, how, value = ARGV[1], unhex(ARGV[2]), ARGV[3], ARGV[4] or ''
local function refuse(why) return redis.error_reply('ERR ' .. why) end
local there = redis.call('TYPE', k)['ok']
local kind, ttl = how, 0
if op == 'create' then
  if there ~= 'none' then return refuse('a key with this name exists') end
  kind, ttl = string.match(how, '^(%a+) (%d+)$')
  if kind == 'string' then redis.call('SET', k, value) end
elseif op == 'delete' then return redis.call('UNLINK', k)
elseif there == 'none' then return refuse('the key no longer exists')
elseif op == 'set' then
  redis.call('SET', k, value, 'KEEPTTL')
elseif op == 'expire' then
  if tonumber(how) <= 0 then return redis.call('PERSIST', k) end
  return redis.call('PEXPIRE', k, how)
elseif there ~= kind then return refuse('the key is of another type by now')
end
if op == 'edit' or op == 'create' and kind ~= 'string' then
  local t, changes = kind, cjson.decode(value)
  for _, c in ipairs(changes) do
    if t == 'list' and c.op ~= 'add' and redis.call('LINDEX', k, c.name) ~= c.was then
      return refuse('the list has changed since it was read: reload it')
    elseif t == 'hash' and c.op == 'add' and redis.call('HEXISTS', k, c.name) == 1 then
      return refuse('the field ' .. c.name .. ' exists already')
    elseif t == 'set' and c.op ~= 'remove' and redis.call('SISMEMBER', k, c.value) == 1
        or t == 'zset' and c.op == 'add' and redis.call('ZSCORE', k, c.name) then
      return refuse((t == 'set' and c.value or c.name) .. ' is in it already')
    end
  end
  -- An item is taken out of a list by its value: what goes gets one that nothing else has.
  local gone = 'gone:' .. redis.sha1hex(value)
  for _, c in ipairs(changes) do
    if t == 'hash' then
      if c.op == 'remove' then redis.call('HDEL', k, c.name) else redis.call('HSET', k, c.name, c.value) end
    elseif t == 'zset' then
      if c.op == 'remove' then redis.call('ZREM', k, c.name) else redis.call('ZADD', k, c.value, c.name) end
    elseif t == 'set' then
      if c.op ~= 'add' then redis.call('SREM', k, c.name) end
      if c.op ~= 'remove' then redis.call('SADD', k, c.value) end
    elseif c.op == 'add' then redis.call('RPUSH', k, c.value)
    else redis.call('LSET', k, c.name, c.op == 'remove' and gone or c.value) end
  end
  if t == 'list' then redis.call('LREM', k, 0, gone) end
end
if tonumber(ttl) > 0 then redis.call('PEXPIRE', k, ttl) end
return 1
`

// RedisValue is a value as the browser shows it: text when it is text, otherwise its kind and,
// for an image, the bytes to show it.
type RedisValue struct {
	Text   *string `json:"text,omitempty"`
	Kind   string  `json:"kind" enum:"text,binary,image"`
	Mime   string  `json:"mime,omitempty"`
	Base64 string  `json:"base64,omitempty"` // images only
	Bytes  int     `json:"bytes"`
}

func redisValue(h string, keepImage bool) RedisValue {
	b, err := hex.DecodeString(h)
	if err != nil {
		return RedisValue{Kind: "binary"}
	}
	v := RedisValue{Bytes: len(b), Kind: "binary"}
	if mime := sniff(b); mime != "" {
		v.Mime = mime
		if strings.HasPrefix(mime, "image/") {
			v.Kind = "image"
			if keepImage {
				v.Base64 = base64.StdEncoding.EncodeToString(b)
			}
		}
		return v
	}
	if utf8.Valid(b) && printable(b) {
		s := string(b)
		v.Text, v.Kind = &s, "text"
	}
	return v
}

func sniff(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}):
		return "image/jpeg"
	case bytes.HasPrefix(b, []byte("GIF8")):
		return "image/gif"
	case len(b) > 12 && bytes.Equal(b[:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")):
		return "image/webp"
	case bytes.HasPrefix(b, []byte{0x1f, 0x8b}):
		return "application/gzip"
	case bytes.HasPrefix(b, []byte("%PDF")):
		return "application/pdf"
	}
	return ""
}

func printable(b []byte) bool {
	for _, c := range b {
		if c < 0x20 && c != '\n' && c != '\r' && c != '\t' {
			return false
		}
	}
	return true
}

type RedisKey struct {
	Key     RedisValue `json:"key"`
	Hex     string     `json:"hex"` // the key's bytes, to ask for it again
	Type    string     `json:"type"`
	TTL     int64      `json:"ttl"`  // milliseconds; -1 never expires
	Size    int64      `json:"size"` // bytes of a string, items of anything else
	Preview RedisValue `json:"preview"`
}

type RedisKeys struct {
	Cursor string     `json:"cursor"` // "0" when the whole keyspace was walked
	Total  int64      `json:"total"`  // keys in the database
	Keys   []RedisKey `json:"keys" nullable:"false"`
}

// redisEval runs a script. What is in `value` is its last argument, and goes in as the CLI's input:
// a command line has room for 128 KB, and everyone on the server can read it.
func (s *Server) redisEval(ctx context.Context, t *dbTarget, script, value string, args ...string) (string, error) {
	cmd := append([]string{"EVAL", script, "0"}, args...)
	if value != "" {
		cmd = append([]string{"-x"}, cmd...)
	}
	res, err := s.dbExec(ctx, t, redisCmd(cmd...), nil, value, 30*time.Second)
	if err != nil {
		return "", err
	}
	// The scripts answer with a number or with JSON. Piped, the CLI writes a refusal like any other
	// reply and ends with 0: "OOM command not allowed …" is no value that was written.
	out := strings.TrimSpace(res.Stdout)
	if res.ExitCode != 0 || !json.Valid([]byte(out)) {
		return "", validationError{errors.New(redisWords(out + " " + res.Stderr))}
	}
	return out, nil
}

var (
	redisCode   = regexp.MustCompile(`^(\(error\) )?(ERR Error running script [^:]*: @user_script: ?\d+: -?)?([A-Z]{3,} )?`)
	redisScript = regexp.MustCompile(` script: [0-9a-f]{40}, on @user_script:\d+\.$`)
)

// redisWords is a refusal without its code and without where in our script it came up.
func redisWords(said string) string {
	return redisScript.ReplaceAllString(redisCode.ReplaceAllString(strings.TrimSpace(said), ""), "")
}

func (s *Server) redisKeys(ctx context.Context, t *dbTarget, pattern, cursor string, limit int) (*RedisKeys, error) {
	if pattern == "" {
		pattern = "*"
	}
	if cursor == "" {
		cursor = "0"
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	out, err := s.redisEval(ctx, t, luaScan, "", pattern, cursor, strconv.Itoa(limit))
	if err != nil {
		return nil, err
	}
	var top []json.RawMessage
	if err := json.Unmarshal([]byte(out), &top); err != nil || len(top) != 3 {
		return nil, fmt.Errorf("read the keys: %v", err)
	}
	res := &RedisKeys{Keys: []RedisKey{}}
	_ = json.Unmarshal(top[0], &res.Cursor)
	_ = json.Unmarshal(top[1], &res.Total)
	var rows [][]json.RawMessage
	_ = json.Unmarshal(top[2], &rows) // {} when empty
	for _, r := range rows {
		if len(r) != 5 {
			continue
		}
		var k RedisKey
		var p string
		_ = json.Unmarshal(r[0], &k.Hex)
		_ = json.Unmarshal(r[1], &k.Type)
		_ = json.Unmarshal(r[2], &k.TTL)
		_ = json.Unmarshal(r[3], &k.Size)
		_ = json.Unmarshal(r[4], &p)
		k.Key = redisValue(k.Hex, false)
		k.Preview = redisValue(p, false)
		res.Keys = append(res.Keys, k)
	}
	return res, nil
}

// RedisKeyDetail is one key with its value: the string, or the first items of a collection.
type RedisKeyDetail struct {
	Type   string `json:"type"`
	TTL    int64  `json:"ttl"`
	Size   int64  `json:"size"`
	Memory int64  `json:"memory"` // bytes, -1 when unknown
	// Value is a string's value; Items a list or set; Fields a hash's or a sorted set's pairs
	// (member and score); Entries a stream's latest entries.
	Value   *RedisValue     `json:"value,omitempty"`
	Items   []RedisValue    `json:"items,omitempty"`
	Fields  [][2]RedisValue `json:"fields,omitempty"`
	Entries []struct {
		ID     string          `json:"id"`
		Fields [][2]RedisValue `json:"fields"`
	} `json:"entries,omitempty"`
	Partial bool `json:"partial"` // only the first items are shown
}

func (s *Server) redisKey(ctx context.Context, t *dbTarget, keyHex string) (*RedisKeyDetail, error) {
	if _, err := hex.DecodeString(keyHex); err != nil || keyHex == "" {
		return nil, validationError{errors.New("key must be hex-encoded")}
	}
	out, err := s.redisEval(ctx, t, luaKey, "", keyHex)
	if err != nil {
		return nil, err
	}
	var top []json.RawMessage
	if err := json.Unmarshal([]byte(out), &top); err != nil || len(top) != 5 {
		return nil, fmt.Errorf("read the key: %v", err)
	}
	d := &RedisKeyDetail{}
	_ = json.Unmarshal(top[0], &d.Type)
	_ = json.Unmarshal(top[1], &d.TTL)
	_ = json.Unmarshal(top[2], &d.Size)
	_ = json.Unmarshal(top[4], &d.Memory)
	if d.Type == "none" {
		return nil, ErrNotFound
	}
	switch d.Type {
	case "stream":
		var entries [][]json.RawMessage
		_ = json.Unmarshal(top[3], &entries)
		for _, e := range entries {
			if len(e) != 2 {
				continue
			}
			var id string
			var fs []string
			_ = json.Unmarshal(e[0], &id)
			_ = json.Unmarshal(e[1], &fs)
			entry := struct {
				ID     string          `json:"id"`
				Fields [][2]RedisValue `json:"fields"`
			}{ID: id}
			for i := 0; i+1 < len(fs); i += 2 {
				entry.Fields = append(entry.Fields, [2]RedisValue{redisValue(fs[i], false), redisValue(fs[i+1], false)})
			}
			d.Entries = append(d.Entries, entry)
		}
		d.Partial = int64(len(d.Entries)) < d.Size
		return d, nil
	}
	var items []string
	_ = json.Unmarshal(top[3], &items)
	switch d.Type {
	case "string":
		if len(items) == 1 {
			v := redisValue(items[0], true)
			d.Value = &v
			d.Partial = int64(v.Bytes) < d.Size
		}
	case "hash", "zset":
		for i := 0; i+1 < len(items); i += 2 {
			d.Fields = append(d.Fields, [2]RedisValue{redisValue(items[i], false), redisValue(items[i+1], false)})
		}
		d.Partial = int64(len(d.Fields)) < d.Size
	default:
		for _, it := range items {
			d.Items = append(d.Items, redisValue(it, false))
		}
		d.Partial = int64(len(d.Items)) < d.Size
	}
	return d, nil
}

// RedisWrite is one change to a key: set a string's value (or create a key), delete it, set its
// expiry (ttl in milliseconds, 0 to keep it forever), or edit what a collection holds.
type RedisWrite struct {
	Op    string `json:"op" enum:"set,create,delete,expire,edit"`
	Key   string `json:"key"` // hex
	Value string `json:"value,omitempty"`
	TTL   int64  `json:"ttl,omitempty"`
	// Type is the collection the changes were made to, or the one to create with them; they are written
	// together, or none of them.
	Type    string        `json:"type,omitempty" enum:"hash,list,set,zset"`
	Changes []RedisChange `json:"changes,omitempty"`
}

// RedisChange is one change in a collection. Name is what it is about: a hash's field, a member, or
// a list's index, which also says what stood there. An item is added at the end of its list.
type RedisChange struct {
	Op    string `json:"op" enum:"set,add,remove"`
	Name  string `json:"name,omitempty"`
	Value string `json:"value,omitempty"` // a sorted set's: the score
	Was   string `json:"was,omitempty"`
}

// redisEdit checks changes and gives them as the script reads them.
func redisEdit(kind string, changes []RedisChange) (string, error) {
	if len(changes) == 0 || len(changes) > 500 {
		return "", validationError{errors.New("between 1 and 500 changes at once")}
	}
	list := make([]map[string]string, len(changes))
	for i, c := range changes {
		if c.Op != "set" && c.Op != "add" && c.Op != "remove" {
			return "", validationError{fmt.Errorf("unknown change %q", c.Op)}
		}
		switch kind {
		case "hash", "set":
		case "list":
			if n, err := strconv.Atoi(c.Name); c.Op != "add" && (err != nil || n < 0) {
				return "", validationError{fmt.Errorf("%q is no place in a list", c.Name)}
			}
		case "zset":
			if f, err := strconv.ParseFloat(c.Value, 64); c.Op != "remove" && (err != nil || math.IsNaN(f)) {
				return "", validationError{fmt.Errorf("the score of %s is not a number", c.Name)}
			}
		default:
			return "", validationError{fmt.Errorf("unknown type %q", kind)}
		}
		list[i] = map[string]string{"op": c.Op, "name": c.Name, "value": c.Value, "was": c.Was}
	}
	b, err := json.Marshal(list)
	return string(b), err
}

// script gives the change as luaWrite takes it: how, and the value.
func (w RedisWrite) script() (how, value string, err error) {
	if _, err := hex.DecodeString(w.Key); err != nil || w.Key == "" {
		return "", "", validationError{errors.New("key must be hex-encoded")}
	}
	value = w.Value
	if w.Op == "edit" || w.Op == "create" && w.Type != "" {
		if value, err = redisEdit(w.Type, w.Changes); err != nil {
			return "", "", err
		}
	}
	switch w.Op {
	case "set", "delete":
		return "", value, nil
	case "create":
		return fmt.Sprintf("%s %d", cmp.Or(w.Type, "string"), max(w.TTL, 0)), value, nil
	case "expire":
		return strconv.FormatInt(w.TTL, 10), "", nil
	case "edit":
		return w.Type, value, nil
	}
	return "", "", validationError{fmt.Errorf("unknown change %q", w.Op)}
}

func (s *Server) redisWrite(ctx context.Context, t *dbTarget, w RedisWrite) error {
	how, value, err := w.script()
	if err != nil {
		return err
	}
	_, err = s.redisEval(ctx, t, luaWrite, value, w.Op, w.Key, how)
	return err
}

// ---- console --------------------------------------------------------------------------------------

// splitArgs splits a command line like a shell: spaces separate, quotes group, \ escapes.
func splitArgs(line string) ([]string, error) {
	var args []string
	var cur strings.Builder
	in, quote, esc := false, byte(0), false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case esc:
			switch c {
			case 'n':
				cur.WriteByte('\n')
			case 't':
				cur.WriteByte('\t')
			default:
				cur.WriteByte(c)
			}
			esc, in = false, true
		case c == '\\' && quote != '\'':
			esc = true
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
		case c == '"' || c == '\'':
			quote, in = c, true
		case c == ' ' || c == '\t' || c == '\n':
			if in {
				args = append(args, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteByte(c)
			in = true
		}
	}
	if quote != 0 {
		return nil, validationError{errors.New("a quote is not closed")}
	}
	if in {
		args = append(args, cur.String())
	}
	return args, nil
}

// RedisReply is a command's reply as JSON (valkey-cli or redis-cli --json).
type RedisReply struct {
	Reply json.RawMessage `json:"reply"`
	Text  string          `json:"text,omitempty"` // when the reply is not JSON
}

// redisHarmless are commands that touch no key, which the server therefore does not mark as reading,
// and that only tell something.
var redisHarmless = wordSet("info ping echo time lastsave role select command command|count command|docs command|getkeys " +
	"command|getkeysandflags command|info command|list memory|stats memory|doctor memory|malloc-stats " +
	"client|id client|info client|getname client|trackinginfo acl|whoami acl|cat " +
	"pubsub|channels pubsub|numsub pubsub|numpat pubsub|shardchannels pubsub|shardnumsub " +
	"cluster|info cluster|nodes cluster|slots cluster|shards cluster|links cluster|myid cluster|myshardid " +
	"cluster|keyslot cluster|countkeysinslot cluster|getkeysinslot cluster|slot-stats")

// redisReads is whether a command only reads: the server marks it readonly, which it holds scripts and
// replicas to as well, or it is known to touch nothing. The marks of a container command (CONFIG, ACL,
// OBJECT) are its subcommands'. info is the answer to COMMAND INFO name name|sub, null for a sub that
// is none, or that a server before Redis 7 does not tell apart.
func redisReads(name, sub string, info [][]json.RawMessage) (reads, writes bool) {
	command, flags := info[0], []string{}
	isSub := len(info) > 1 && len(info[1]) > 2
	if isSub {
		command = info[1]
	}
	if json.Unmarshal(command[2], &flags) != nil || slices.Contains(flags, "write") || slices.Contains(flags, "admin") {
		return false, true
	}
	return slices.Contains(flags, "readonly") || redisHarmless[name+"|"+sub] || !isSub && redisHarmless[name] || isSub && sub == "help", false
}

// redisCommand runs one command. Without write, only what the server says reads is run.
func (s *Server) redisCommand(ctx context.Context, t *dbTarget, line string, write bool) (*RedisReply, error) {
	args, err := splitArgs(line)
	if err != nil {
		return nil, err
	}
	if len(args) == 0 {
		return nil, validationError{errors.New("type a command, e.g. GET key or SCAN 0 MATCH user:*")}
	}
	name := strings.ToLower(args[0])
	if slices.Contains([]string{"monitor", "subscribe", "psubscribe", "ssubscribe", "sync", "psync"}, name) {
		return nil, validationError{fmt.Errorf("%s streams without end; use the console in a terminal (servera connect)", strings.ToUpper(name))}
	}
	if !write && slices.Contains([]string{"eval", "evalsha", "fcall", "script", "function"}, name) {
		// Scripts carry no write flag but may write (EVAL_RO and FCALL_RO may not, and are allowed).
		return nil, validationError{fmt.Errorf("%s may change data: turn on Allow Writes to run it", strings.ToUpper(name))}
	}
	if !write {
		names, sub := []string{name}, ""
		if len(args) > 1 {
			sub = strings.ToLower(args[1])
			names = append(names, name+"|"+sub)
		}
		res, err := s.dbExec(ctx, t, redisCmd(append([]string{"--json", "COMMAND", "INFO"}, names...)...), nil, "", 15*time.Second)
		if err != nil {
			return nil, err
		}
		var info [][]json.RawMessage
		if json.Unmarshal([]byte(res.Stdout), &info) != nil || len(info) == 0 || len(info[0]) < 3 {
			return nil, validationError{fmt.Errorf("unknown command %q", args[0])}
		}
		if reads, writes := redisReads(name, sub, info); !reads {
			does := "does more than read"
			if writes {
				does = "changes data or the server"
			}
			return nil, validationError{fmt.Errorf("%s %s: turn on Allow Writes to run it", strings.ToUpper(name), does)}
		}
	}
	res, err := s.dbExec(ctx, t, redisCmd(append([]string{"--json"}, args...)...), nil, "", 30*time.Second)
	if err != nil {
		return nil, err
	}
	out := strings.TrimSpace(res.Stdout)
	if refused := redisRefusal(out); refused != "" {
		return nil, validationError{errors.New(refused)}
	}
	if res.ExitCode != 0 {
		return nil, validationError{errors.New(strings.TrimSpace(out + " " + res.Stderr))}
	}
	if json.Valid([]byte(out)) {
		return &RedisReply{Reply: json.RawMessage(out)}, nil
	}
	return &RedisReply{Text: out}, nil
}

// redisRefusal is what the server said when it refused a command, or "". The CLI ends with 0 then:
// it writes (error) ERR …, and with --json error:"ERR …", which is not JSON.
func redisRefusal(out string) string {
	if quoted, ok := strings.CutPrefix(out, "error:"); ok {
		var said string
		if json.Unmarshal([]byte(quoted), &said) == nil {
			return said
		}
	}
	if said, ok := strings.CutPrefix(out, "(error) "); ok {
		return said
	}
	if strings.HasPrefix(out, "ERR ") {
		return out
	}
	return ""
}

// ---- health --------------------------------------------------------------------------------------

type RedisHealth struct {
	// Info is INFO everything, by section and field.
	Info     map[string]map[string]string `json:"info" nullable:"false"`
	SlowLog  int64                        `json:"slowLog"`
	Findings []Finding                    `json:"findings" nullable:"false"`
}

func (s *Server) redisHealth(ctx context.Context, t *dbTarget) (*RedisHealth, error) {
	res, err := s.dbExec(ctx, t, redisCmd("INFO", "everything"), nil, "", 15*time.Second)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, validationError{errors.New(strings.TrimSpace(res.Stdout + " " + res.Stderr))}
	}
	h := &RedisHealth{Info: parseRedisInfo(res.Stdout)}
	if sl, err := s.dbExec(ctx, t, redisCmd("SLOWLOG", "LEN"), nil, "", 15*time.Second); err == nil {
		h.SlowLog, _ = strconv.ParseInt(strings.TrimSpace(sl.Stdout), 10, 64)
	}
	h.Findings = redisFindings(h)
	return h, nil
}

func parseRedisInfo(out string) map[string]map[string]string {
	info := map[string]map[string]string{}
	section := "server"
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			section = strings.ToLower(strings.TrimPrefix(line, "# "))
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if info[section] == nil {
			info[section] = map[string]string{}
		}
		info[section][k] = v
	}
	return info
}

func infoInt(h *RedisHealth, section, key string) int64 {
	n, _ := strconv.ParseInt(h.Info[section][key], 10, 64)
	return n
}

func redisFindings(h *RedisHealth) []Finding {
	out := []Finding{} // never null: the dashboard lists them
	if st := h.Info["persistence"]["rdb_last_bgsave_status"]; st != "" && st != "ok" {
		out = append(out, Finding{Level: "critical", Title: "The last snapshot failed",
			Detail: "It could not be written to disk; with a full disk, writes may stop too.", Place: "storage"})
	}
	if st := h.Info["persistence"]["aof_last_write_status"]; st != "" && st != "ok" {
		out = append(out, Finding{Level: "critical", Title: "Writing the append-only file failed", Detail: "What was written since then may be lost with a restart.", Place: "storage"})
	}
	maxmem, used := infoInt(h, "memory", "maxmemory"), infoInt(h, "memory", "used_memory")
	policy := h.Info["memory"]["maxmemory_policy"]
	if maxmem > 0 && used*100 >= maxmem*90 {
		what := "new writes fail (noeviction)"
		if policy != "noeviction" {
			what = "keys are evicted (" + policy + ")"
		}
		out = append(out, Finding{Level: "warning", Title: fmt.Sprintf("Memory is %d%% full", used*100/maxmem), Detail: "At the limit, " + what + "."})
	}
	if n := infoInt(h, "stats", "rejected_connections"); n > 0 {
		out = append(out, Finding{Level: "warning", Title: fmt.Sprintf("%s refused", plural(int(n), "connection")),
			Detail: "The client limit (maxclients) was reached since the last restart."})
	}
	if n := infoInt(h, "stats", "evicted_keys"); n > 0 {
		out = append(out, Finding{Level: "info", Title: fmt.Sprintf("%s evicted to make room", plural(int(n), "key")),
			Detail: "Fine for a cache; for data that must stay, give it more memory or set noeviction."})
	}
	hits, misses := infoInt(h, "stats", "keyspace_hits"), infoInt(h, "stats", "keyspace_misses")
	if hits+misses > 10000 {
		ratio := float64(hits) / float64(hits+misses) * 100
		level, detail := "good", ""
		if ratio < 80 {
			level, detail = "info", "Many reads ask for keys that do not exist: expected for some caches, a sign of short TTLs or wrong keys for others."
		}
		out = append(out, Finding{Level: level, Title: fmt.Sprintf("%.1f%% of key reads find the key", ratio), Detail: detail})
	}
	if frag, _ := strconv.ParseFloat(h.Info["memory"]["mem_fragmentation_ratio"], 64); frag > 1.5 && used > 64<<20 {
		out = append(out, Finding{Level: "info", Title: fmt.Sprintf("Memory fragmentation %.1f×", frag),
			Detail: "The process holds more memory than its data needs; a restart gives it back."})
	}
	if h.SlowLog > 0 {
		out = append(out, Finding{Level: "info", Title: fmt.Sprintf("%s in the slow log", plural(int(h.SlowLog), "command")),
			Detail: "They took longer than 10 ms, and everyone waited: Redis runs one command at a time.", Place: "slow-log"})
	}
	return out
}

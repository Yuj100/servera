package server

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"compress/gzip"
)

// A shop: users, orders with a key to them, payments with a key to orders, a view, a materialized view,
// a type, a serial and an identity; and audit, which stays, with a key to users.
const shopListing = `;
; Archive created at 2026-12-22 04:59:00 UTC
;     TOC Entries: 24
;
3477; 0 0 ENCODING - ENCODING 
3480; 1262 16384 DATABASE - app postgres
5; 2615 2200 SCHEMA - public postgres
850; 1247 16390 TYPE public state postgres
;	depends on: 5
220; 1259 16386 TABLE public users postgres
;	depends on: 5
219; 1259 16385 SEQUENCE public users_id_seq postgres
;	depends on: 220 5
3482; 0 0 SEQUENCE OWNED BY public users_id_seq postgres
;	depends on: 219
222; 1259 16399 TABLE public orders postgres
;	depends on: 850 5 850
224; 1259 16415 TABLE public payments postgres
;	depends on: 5
226; 1259 16436 VIEW public big_orders postgres
;	depends on: 222 222 220 5
227; 1259 16440 MATERIALIZED VIEW public totals postgres
;	depends on: 222 5
228; 1259 16450 TABLE public audit postgres
;	depends on: 5
229; 1259 16460 VIEW public audited postgres
;	depends on: 228 5
230; 1259 16470 TABLE public gone_later postgres
;	depends on: 5
231; 1259 16480 VIEW public both_gone postgres
;	depends on: 222 230 5
3483; 0 0 ACL public TABLE users postgres
;	depends on: 220
3311; 2604 16389 DEFAULT public users id postgres
;	depends on: 219 220 220
3320; 2606 16392 CONSTRAINT public users users_pkey postgres
;	depends on: 220
3322; 2606 16405 CONSTRAINT public orders orders_pkey postgres
;	depends on: 222
3330; 2606 16406 FK CONSTRAINT public orders orders_user_id_fkey postgres
;	depends on: 3320 222 220
3331; 2606 16456 FK CONSTRAINT public audit audit_user_id_fkey postgres
;	depends on: 3320 228 220
3332; 0 0 COMMENT public CONSTRAINT audit_user_id_fkey ON audit postgres
;	depends on: 3331
3333; 6104 16500 PUBLICATION - everything postgres
3334; 6106 16501 PUBLICATION TABLE public everything users postgres
;	depends on: 220 3333
`

func shopSide() backSide {
	o := func(class, oid int64, kind, identity string) backObject {
		return backObject{Class: class, OID: oid, Kind: kind, Schema: "public", Identity: identity}
	}
	return backSide{
		OID: 16384,
		Objects: []backObject{
			{Class: 2615, OID: 2200, Kind: "schema", Schema: "public", Identity: "public"},
			o(1247, 16390, "type", "public.state"), o(1259, 16386, "table", "public.users"), o(1259, 16385, "sequence", "public.users_id_seq"),
			o(1259, 16399, "table", "public.orders"), o(1259, 16415, "table", "public.payments"), o(1259, 16436, "view", "public.big_orders"),
			o(1259, 16440, "materialized view", "public.totals"), o(1259, 16450, "table", "public.audit"), o(1259, 16460, "view", "public.audited"),
			o(1259, 16470, "table", "public.gone_later"), o(1259, 16480, "view", "public.both_gone"),
			o(2604, 16389, "default value", "for public.users.id"), o(2606, 16392, "table constraint", "users_pkey on public.users"), o(2606, 16405, "table constraint", "orders_pkey on public.orders"),
			o(2606, 16406, "table constraint", "orders_user_id_fkey on public.orders"), o(2606, 16456, "table constraint", "audit_user_id_fkey on public.audit"),
			{Class: 6104, OID: 16500, Kind: "publication", Identity: "everything"}, {Class: 6106, OID: 16501, Kind: "publication relation", Identity: "public.users in publication everything"},
		},
		Tables: []backTableAt{
			{OID: 16386, Root: 16386, Schema: "public", Name: "users", Data: true, Bytes: 500},
			{OID: 16399, Root: 16399, Schema: "public", Name: "orders", Data: true, Bytes: 9000},
			{OID: 16415, Root: 16415, Schema: "public", Name: "payments", Data: true, Bytes: 700},
			{OID: 16450, Root: 16450, Schema: "public", Name: "audit", Data: true, Bytes: 10},
			{OID: 16470, Root: 16470, Schema: "public", Name: "gone_later", Data: true, Bytes: 10},
		},
		Schemas:   []backSchema{{Name: "public", OID: 2200, Owner: "pg_database_owner", Grants: []string{"GRANT USAGE ON SCHEMA public TO PUBLIC"}}},
		Keys:      []backKey{{OID: 16406, From: 16399, To: 16386, Table: "public.orders", Name: "orders_user_id_fkey", Def: "FOREIGN KEY (user_id) REFERENCES public.users(id)"}, {OID: 16456, From: 16450, To: 16386, Table: "public.audit", Name: "audit_user_id_fkey", Def: "FOREIGN KEY (user_id) REFERENCES public.users(id)"}},
		Sequences: []backSeq{{OID: 16385, Table: 16386, Schema: "public", Name: "users_id_seq"}},
		Views:     []backView{{OID: 16440, Schema: "public", Name: "totals"}},
	}
}

// without is the live database: the shop without these numbers.
func without(side backSide, oids ...int64) backSide {
	side.Objects = slices.DeleteFunc(slices.Clone(side.Objects), func(o backObject) bool { return slices.Contains(oids, o.OID) })
	side.Tables = slices.DeleteFunc(slices.Clone(side.Tables), func(t backTableAt) bool { return slices.Contains(oids, t.OID) })
	side.Schemas = slices.Clone(side.Schemas)
	return side
}

func shopInput(here backSide, lost ...string) backInput {
	in := backInput{name: "app", there: shopSide(), here: here, listing: shopListing, full: map[[2]string]bool{}, unfit: map[[2]string]string{}}
	for _, n := range lost {
		in.tables = append(in.tables, lostTable{Database: "app", Schema: "public", Name: n, Rows: 5, DatabaseID: 16384})
	}
	return in
}

func planned(tables []BackTable) string {
	var out []string
	for _, t := range tables {
		out = append(out, t.Action+" "+t.Name)
	}
	return strings.Join(out, ", ")
}

func (s backStep) list(name string) string { return strings.Join(strings.Fields(s.values[name]), " ") }

func TestBringBackWhatWasDropped(t *testing.T) {
	// DROP TABLE users, orders CASCADE. payments stayed, and so did audit, without its key.
	here := without(shopSide(), 16386, 16385, 16389, 16392, 16399, 16405, 16406, 16436, 16440, 16456, 16480, 16470, 16501)
	tables, others, step := shopInput(here, "users", "orders").decide()
	if got := planned(tables); got != "create users, create orders" {
		t.Errorf("tables: %s", got)
	}
	// The type stayed. The view on gone_later, which was dropped for another reason, is not made: it would
	// need that table.
	if got := step.list("ENTRIES"); got != "220 219 3482 222 226 227 3483 3311 3320 3322 3330 3334" {
		t.Errorf("entries: %s", got)
	}
	if got := step.list("LAST"); got != "3332" { // the comment on a key that is made in a block of its own
		t.Errorf("last: %s", got)
	}
	if got := fmt.Sprint(others); got != "[{view public.big_orders} {materialized view public.totals} {foreign key audit_user_id_fkey on public.audit} {publication relation public.users in publication everything}]" {
		t.Errorf("others: %s", got)
	}
	after := step.values["AFTER"]
	for _, want := range []string{"REFRESH MATERIALIZED VIEW \"public\".\"totals\";", "is back but empty", "ALTER TABLE public.audit ADD CONSTRAINT \"audit_user_id_fkey\" FOREIGN KEY (user_id) REFERENCES public.users(id) NOT VALID"} {
		if !strings.Contains(strings.ReplaceAll(after, "''", "'"), want) {
			t.Errorf("after it, %q is missing in:\n%s", want, after)
		}
	}
	if strings.Contains(after, "orders_user_id_fkey") {
		t.Error("a key between two tables that are made again is the dump's to make")
	}
	if step.list("DATA") != `"public"."users" "public"."orders"` || step.list("SEQUENCES") != `"public"."users_id_seq"` {
		t.Errorf("data: %s; sequences: %s", step.list("DATA"), step.list("SEQUENCES"))
	}
	if strings.TrimSpace(step.values["BEFORE"]) != "" {
		t.Errorf("before: %s", step.values["BEFORE"])
	}
}

func TestBringBackASchema(t *testing.T) {
	// DROP SCHEMA public CASCADE; CREATE SCHEMA public. Everything in it comes back, whatever was lost.
	here := backSide{OID: 16384, Schemas: []backSchema{{Name: "public", OID: 20000, Owner: "postgres"}},
		Objects: []backObject{{Class: 2615, OID: 20000, Kind: "schema", Schema: "public", Identity: "public"}, {Class: 6104, OID: 16500, Kind: "publication", Identity: "everything"}}}
	tables, _, step := shopInput(here, "users", "orders").decide()
	if got := planned(tables); got != "create users, create orders, create payments, create audit, create gone_later" {
		t.Errorf("tables: %s", got)
	}
	if got := step.list("ENTRIES"); got != "850 220 219 3482 222 224 226 227 228 229 230 231 3483 3311 3320 3322 3330 3331 3332 3334" {
		t.Errorf("entries: %s", got)
	}
	if got := strings.TrimSpace(step.values["BEFORE"]); got != "GRANT USAGE ON SCHEMA public TO PUBLIC;" {
		t.Errorf("before: %s", got)
	}
	here.Schemas, here.Objects = nil, nil
	_, _, step = shopInput(here, "users", "orders").decide()
	if got := strings.TrimSpace(step.values["BEFORE"]); got != "CREATE SCHEMA \"public\" AUTHORIZATION pg_database_owner;\nGRANT USAGE ON SCHEMA public TO PUBLIC;" {
		t.Errorf("before, without the schema: %s", got)
	}
	// The publication is gone too: it is not ours to make, and the table does not need it.
	if got := step.list("ENTRIES"); strings.Contains(got, "3334") || strings.Contains(got, "3333") {
		t.Errorf("a publication that is gone: %s", got)
	}
}

func TestBringBackIntoWhatIsThere(t *testing.T) {
	key := func(n string) [2]string { return [2]string{"public", n} }
	in := shopInput(shopSide(), "users", "orders", "payments", "audit", "unknown")
	in.full = map[[2]string]bool{key("users"): false, key("orders"): true, key("payments"): false, key("audit"): false}
	in.unfit = map[[2]string]string{key("payments"): "Its column amount is gone, so its rows do not fit."}
	in.tables = append(in.tables, lostTable{Database: "app", Schema: "public", Name: "gone_later", Empty: true})
	in.full[key("gone_later")] = true
	tables, others, step := in.decide()
	if got := planned(tables); got != "fill users, skip orders, skip payments, fill audit, skip unknown" {
		t.Errorf("tables: %s", got)
	}
	if tables[1].Why != "It has rows now, and is left alone." || tables[2].Why == "" || tables[4].Why != "It is not in the copy." {
		t.Errorf("why: %+v", tables)
	}
	if len(others) != 0 || step.list("ENTRIES") != "" {
		t.Errorf("nothing else is missing: %v, %s", others, step.list("ENTRIES"))
	}
	if !strings.Contains(step.values["BEFORE"], `LOCK TABLE "public"."users", "public"."audit" IN SHARE ROW EXCLUSIVE MODE;`) {
		t.Errorf("what is filled is not locked first: %s", step.values["BEFORE"])
	}
	// Nothing to do at all.
	in.full = map[[2]string]bool{key("users"): true, key("orders"): true, key("payments"): true, key("audit"): true}
	if _, _, step := in.decide(); step != nil {
		t.Error("tables with rows are left alone")
	}
	// Renamed since.
	here := shopSide()
	here.Tables = slices.Clone(here.Tables)
	here.Tables[0].Name = "people"
	tables, _, _ = shopInput(here, "users").decide()
	if len(tables) != 1 || tables[0].Why != "It is called people now, and is left alone." {
		t.Errorf("renamed: %+v", tables)
	}
}

func TestBringBackADatabase(t *testing.T) {
	tables, step := shopInput(backSide{}, "users").wholeDatabase()
	if got := planned(tables); got != "create users, create orders, create payments, create audit, create gone_later" || !step.whole {
		t.Errorf("tables: %s", got)
	}
}

// Names are data: nothing in them ends a string or starts a statement.
func TestBringBackNames(t *testing.T) {
	name := `x"; DROP TABLE users; --' $servera$ :'v' \! ls`
	side := backSide{OID: 1, Tables: []backTableAt{{OID: 9, Root: 9, Schema: "public", Name: name, Data: true}}}
	in := backInput{name: "app", there: side, here: side, tables: []lostTable{{Database: "app", Schema: "public", Name: name}}, full: map[[2]string]bool{{"public", name}: false}}
	_, _, step := in.decide()
	for part, v := range step.values {
		if part == "DATA" || part == "SEQUENCES" {
			continue
		}
		if statements, meta, open := scanSQL(v); meta || open >= 0 {
			t.Errorf("%s: psql would take a command out of it, or read on past its end: %s", part, v)
		} else {
			for _, st := range statements {
				if strings.HasPrefix(st, "DROP") {
					t.Errorf("%s: a name became a statement: %s", part, st)
				}
			}
		}
	}
}

func TestPacked(t *testing.T) {
	long := strings.Repeat("some of it\n", 1000)
	var b strings.Builder
	for i := range 200000 {
		fmt.Fprintf(&b, "%d;", i*7919%1000003)
	}
	for _, v := range []string{"x", long, b.String()} {
		pieces := packValue(v)
		for _, p := range pieces {
			if len(p) > 128<<10-100 {
				t.Errorf("a piece of %d bytes", len(p))
			}
		}
		raw := base64.NewDecoder(base64.StdEncoding, strings.NewReader(strings.Join(pieces, "")))
		z, err := gzip.NewReader(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := io.ReadAll(z); err != nil || string(got) != v {
			t.Errorf("%d bytes came back as %d: %v", len(v), len(got), err)
		}
	}
	if packValue("") != nil {
		t.Error("nothing is nothing")
	}
}

func TestBackError(t *testing.T) {
	for out, want := range map[string]string{
		"NOTICE: x\npsql:<stdin>:31: ERROR:  servera-error: \"public\".\"users\" has rows now\nCONTEXT: y": `"public"."users" has rows now`,
		"psql:<stdin>:9: ERROR:  canceling statement due to lock timeout":                                  "a table was in use for longer than 20 seconds",
		"servera-error: the copy does not answer":                                                          "the copy does not answer",
		"psql: error: connection to server at \"db\" failed: FATAL:  password authentication failed":       "password authentication failed",
		"": "it was cut off",
	} {
		if got := backError(out); got != want {
			t.Errorf("%q became %q, want %q", out, got, want)
		}
	}
}

// After an attempt that was cut off, the databases say what is so: each has all of its tables, or none.
func TestWhatIsBack(t *testing.T) {
	list := func(dbs ...string) (c tableCensus) {
		for i, d := range dbs {
			name, tables, _ := strings.Cut(d, ": ")
			db := round(0, strings.Split(tables, ", ")...).DBs[0]
			db.OID, db.Name = int64(10+i), name
			c.DBs = append(c.DBs, db)
		}
		return c
	}
	of := func(database string, tables ...string) (out []BackTable) {
		for _, n := range tables {
			out = append(out, BackTable{Database: database, Schema: "public", Name: n})
		}
		return out
	}
	there := list("app: users 5000, drafts 0", "shop: orders 90")
	both := append(of("app", "users", "drafts"), of("shop", "orders")...)
	for _, c := range []struct {
		what   string
		tables []BackTable
		here   tableCensus
		want   string
	}{
		{"it had committed", both, list("app: users 4990, drafts 0", "shop: orders 90"), ""},
		{"it had not", of("app", "users", "drafts"), list("app: users 0"), "cut. Nothing was changed"},
		{"the app wrote to the empty table since", of("app", "users"), list("app: users 3"), "cut. Nothing was changed"},
		{"one of two databases", both, list("app: users 5000, drafts 0"), "cut. The tables of app are back, those of shop are not, and nothing was changed there"},
	} {
		got := ""
		if err := whatIsBack(c.tables, there, c.here, errors.New("cut")); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.what, got, c.want)
		}
	}
}

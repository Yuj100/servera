package server

import (
	"fmt"
	"slices"
	"testing"
)

func TestLayeredLayout(t *testing.T) {
	// studio uses api, api and web use Postgres; Redis is used by nobody.
	nodes := []layoutNode{
		{ID: "pg", Name: "Postgres", Database: true},
		{ID: "redis", Name: "Redis", Database: true},
		{ID: "api", Name: "api"},
		{ID: "studio", Name: "studio"},
		{ID: "web", Name: "web"},
	}
	edges := [][2]string{{"studio", "api"}, {"api", "pg"}, {"web", "pg"}}
	p := layeredLayout(nodes, edges)
	y := func(id string) float64 { return p[id][1] }
	if !(y("studio") < y("api") && y("api") < y("pg")) {
		t.Fatalf("a used service must sit below its user: %v", p)
	}
	if y("web") != y("api") {
		t.Fatalf("a service nobody uses stands right above what it uses: %v", p)
	}
	if y("redis") != y("pg") {
		t.Fatalf("an unused database belongs on the bottom row: %v", p)
	}
	noOverlap(t, p)
	// A cycle must not loop forever.
	_ = layeredLayout([]layoutNode{{ID: "a"}, {ID: "b"}}, [][2]string{{"a", "b"}, {"b", "a"}})
}

// A large project with services that reference each other (the shape that used to push cards
// thousands of pixels down): eight front ends, an API gateway that calls back and forth with
// two services, shared services and two databases.
func TestLayeredLayoutCyclesAndWidth(t *testing.T) {
	var nodes []layoutNode
	add := func(id string, db bool) { nodes = append(nodes, layoutNode{ID: id, Name: id, Database: db}) }
	for i := 1; i <= 7; i++ {
		add(fmt.Sprintf("front-%d", i), false)
	}
	for _, id := range []string{"gateway", "engine", "wallet", "auth", "partner", "site", "lonely"} {
		add(id, false)
	}
	add("Postgres", true)
	add("Redis", true)
	e := [][2]string{
		{"auth", "Postgres"}, {"auth", "Redis"},
		{"engine", "Postgres"}, {"engine", "Redis"}, {"engine", "auth"}, {"engine", "site"}, {"engine", "gateway"},
		{"gateway", "Postgres"}, {"gateway", "Redis"}, {"gateway", "auth"}, {"gateway", "partner"}, {"gateway", "engine"}, {"gateway", "wallet"},
		{"partner", "gateway"},
		{"wallet", "Postgres"}, {"wallet", "Redis"}, {"wallet", "auth"},
		{"front-7", "Redis"},
	}
	for i := 1; i <= 6; i++ {
		e = append(e, [2]string{fmt.Sprintf("front-%d", i), "gateway"}, [2]string{fmt.Sprintf("front-%d", i), "auth"})
	}
	p := layeredLayout(nodes, e)
	noOverlap(t, p)

	rows := map[float64][]string{}
	for id, xy := range p {
		if id != "lonely" { // the column beside the graph
			rows[xy[1]] = append(rows[xy[1]], id)
		}
	}
	ys := make([]float64, 0, len(rows))
	for y, ids := range rows {
		ys = append(ys, y)
		if len(ids) > layoutMaxRow {
			t.Errorf("row %v has %d cards", y, len(ids))
		}
	}
	slices.Sort(ys)
	for i, y := range ys {
		if y != float64(i)*layoutRow {
			t.Fatalf("rows must follow one another without gaps: %v", ys)
		}
	}
	if len(ys) > 6 {
		t.Errorf("%d rows for 16 services in about four levels", len(ys))
	}
	last := ys[len(ys)-1]
	if p["Postgres"][1] != last || p["Redis"][1] != last {
		t.Errorf("the databases belong on the bottom row: %v", p)
	}
	for _, x := range e {
		if p[x[0]][1] >= p[x[1]][1] && !(x[0] == "partner" || x[0] == "engine" && x[1] == "gateway") {
			t.Errorf("%s uses %s but is not above it: %v / %v", x[0], x[1], p[x[0]], p[x[1]])
		}
	}
	if p["engine"][1] <= p["gateway"][1] {
		t.Errorf("the gateway the front ends call comes before what it calls: %v / %v", p["gateway"], p["engine"])
	}
	for id, xy := range p {
		if id != "lonely" && xy[0] >= p["lonely"][0] {
			t.Errorf("a service connected to nothing stands beside the graph, right of %s: %v / %v", id, p["lonely"], xy)
		}
	}
	if testing.Verbose() {
		for _, y := range ys {
			ids := rows[y]
			slices.SortFunc(ids, func(a, b string) int { return int(p[a][0] - p[b][0]) })
			t.Logf("%5.0f %v", y, ids)
		}
	}
	// The same input, the same picture.
	if q := layeredLayout(nodes, e); fmt.Sprint(q) != fmt.Sprint(p) {
		t.Error("the layout is not deterministic")
	}
}

func noOverlap(t *testing.T, p map[string][2]float64) {
	t.Helper()
	seen := map[[2]float64]string{}
	for id, xy := range p {
		if other, ok := seen[xy]; ok {
			t.Fatalf("%s and %s overlap at %v", id, other, xy)
		}
		seen[xy] = id
	}
}

func TestFreePlace(t *testing.T) {
	at := func(x, y float64) [2]float64 { return [2]float64{x, y} }
	db := at(360, 0)
	full := [][2]float64{at(0, 0), db, at(720, 0), at(1080, 0), at(0, 180), at(360, 180), at(720, 180), at(1080, 180)}
	for name, c := range map[string]struct {
		taken [][2]float64
		near  *[2]float64
		want  [2]float64
	}{
		"the first card":                         {nil, nil, at(0, 0)},
		"the next in the line":                   {[][2]float64{at(0, 0), db}, nil, at(720, 0)},
		"a line of its own after four":           {full[:4], nil, at(0, 180)},
		"a gap, never under a card":              {[][2]float64{at(-400, 60), at(-40, 60), at(900, 60), at(1500, 100)}, nil, at(320, 60)},
		"beside its database":                    {[][2]float64{at(0, 0), db}, &db, at(720, 0)},
		"on its other side":                      {[][2]float64{at(0, 180), db, at(720, 0)}, &db, at(0, 0)},
		"under it, before two cards away":        {[][2]float64{at(0, 0), db, at(720, 0)}, &db, at(360, 180)},
		"nearest where all around it is taken":   {full, &db, at(360, 360)},
		"not above or left of what is there":     {[][2]float64{at(0, 0), at(360, 0), at(0, 180)}, &[2]float64{0, 0}, at(360, 180)},
		"beside a card moved off the usual rows": {[][2]float64{at(20, 40)}, &[2]float64{20, 40}, at(380, 40)},
	} {
		if got := freePlace(c.taken, c.near); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

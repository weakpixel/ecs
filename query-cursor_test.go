package ecs_test

import (
	"slices"
	"testing"

	"github.com/weakpixel/ecs"
)

type (
	qcA struct{ N int }
	qcB struct{ N int }
	qcC struct{}
	qcD struct{}
)

func TestQueryWithout(t *testing.T) {
	a, b, c, d := ecs.RegisterComp[qcA](), ecs.RegisterComp[qcB](), ecs.RegisterComp[qcC](), ecs.RegisterComp[qcD]()
	w := ecs.NewWorld()
	keep := w.NewEntity(qcA{N: 1})
	w.NewEntity(qcA{N: 2}, qcC{})
	keepB := w.NewEntity(qcA{N: 3}, qcB{})
	q := w.Query(a)
	noC := q.Without(c)
	noCD := noC.Without(d)
	// Archetypes created after the query are filtered too.
	w.NewEntity(qcA{N: 4}, qcD{})
	w.NewEntity(qcA{N: 5}, qcC{}, qcD{})

	tests := []struct {
		name string
		q    ecs.Query
		want []int
	}{
		{"unfiltered", q, []int{1, 2, 3, 4, 5}},
		{"without C", noC, []int{1, 3, 4}},
		{"without C and D", noCD, []int{1, 3}},
		{"without B", w.Query(a).Without(b), []int{1, 2, 4, 5}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []int
			for _, comps := range tt.q.Each() {
				got = append(got, comps[0].(*qcA).N)
			}
			slices.Sort(got)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
	var ents []ecs.Entity
	for e := range noCD.Each() {
		ents = append(ents, e)
	}
	if !slices.Contains(ents, keep) || !slices.Contains(ents, keepB) {
		t.Fatalf("entities %v", ents)
	}
}

func TestQueryWithoutPanics(t *testing.T) {
	a, c := ecs.RegisterComp[qcA](), ecs.RegisterComp[qcC]()
	w := ecs.NewWorld()
	mustPanic(t, "ecs: not bound to a world", func() { ecs.Query{}.Without(c) })
	mustPanic(t, "ecs: component not registered: ComponentID(4000)", func() { w.Query(a).Without(4000) })
	mustPanic(t, "ecs: component both required and excluded", func() { w.Query(a).Without(a) })
	mustPanic(t, "ecs: duplicate component", func() { w.Query(a).Without(c, c) })
	mustPanic(t, "ecs: duplicate component", func() { w.Query(a).Without(c).Without(c) })
}

func TestQueryCursorMatchesEach(t *testing.T) {
	a, b := ecs.RegisterComp[qcA](), ecs.RegisterComp[qcB]()
	w := ecs.NewWorld()
	for i := range 10 {
		switch i % 3 {
		case 0:
			w.NewEntity(qcA{N: i}, qcB{N: -i})
		case 1:
			w.NewEntity(qcA{N: i}, qcB{N: -i}, qcC{})
		default:
			w.NewEntity(qcA{N: i}) // not matched
		}
	}
	empty := w.NewEntity(qcA{}, qcB{}, qcD{})
	w.DeleteEntity(empty) // leaves an empty matched archetype
	q := w.Query(b, a)

	var fromEach, fromCursor []ecs.Entity
	for e, comps := range q.Each() {
		if comps[0].(*qcB).N != -comps[1].(*qcA).N {
			t.Fatal("Each components")
		}
		fromEach = append(fromEach, e)
	}
	cur := q.Cursor()
	for cur.Next() {
		if cur.Comp(0).(*qcB).N != -cur.Comp(1).(*qcA).N {
			t.Fatal("cursor components")
		}
		cur.Comp(1).(*qcA).N += 100 // writes through are allowed
		fromCursor = append(fromCursor, cur.Entity())
	}
	if !slices.Equal(fromEach, fromCursor) || len(fromEach) != 7 {
		t.Fatalf("Each %v, cursor %v", fromEach, fromCursor)
	}
	if cur.Next() {
		t.Fatal("Next after the end")
	}
	var zero ecs.QueryCursor
	if zero.Next() {
		t.Fatal("zero cursor")
	}
}

func TestQueryCursorNested(t *testing.T) {
	a := ecs.RegisterComp[qcA]()
	w := ecs.NewWorld()
	for i := range 3 {
		w.NewEntity(qcA{N: i})
	}
	q := w.Query(a)
	pairs := 0
	outer := q.Cursor()
	for outer.Next() {
		inner := q.Cursor()
		for inner.Next() {
			pairs++
		}
		if outer.Comp(0).(*qcA).N > 2 {
			t.Fatal("outer cursor disturbed")
		}
	}
	if pairs != 9 {
		t.Fatalf("pairs = %d, want 9", pairs)
	}
}

func TestQueryCursorMutation(t *testing.T) {
	a := ecs.RegisterComp[qcA]()
	ecs.RegisterComp[qcC]()
	w := ecs.NewWorld()
	e := w.NewEntity(qcA{})
	w.NewEntity(qcA{})
	q := w.Query(a)

	cur := q.Cursor()
	cur.Next()
	w.SetComp(e, qcA{N: 9}) // replacing a value is not structural
	mustNotPanic(t, func() { cur.Next() })

	cur = q.Cursor()
	cur.Next()
	w.SetComp(e, qcC{}) // stopping right after a mutation is fine
	cur = q.Cursor()
	cur.Next()
	w.NewEntity(qcA{})
	mustPanic(t, "ecs: query invalidated by world mutation", func() { cur.Next() })
	mustPanic(t, "ecs: not bound to a world", func() { ecs.Query{}.Cursor() })
}

func TestAllocsQueryCursor(t *testing.T) {
	a, b := ecs.RegisterComp[qcA](), ecs.RegisterComp[qcB]()
	w := ecs.NewWorld()
	for range 8 {
		w.NewEntity(qcA{}, qcB{N: 1})
	}
	q := w.Query(a, b).Without(ecs.RegisterComp[qcC]())
	q.Cursor() // warm up the archetype-match cache
	if n := testing.AllocsPerRun(100, func() {
		cur := q.Cursor()
		for cur.Next() {
			cur.Comp(0).(*qcA).N += cur.Comp(1).(*qcB).N
			_ = cur.Entity()
		}
	}); n != 0 {
		t.Fatalf("QueryCursor allocs = %v, want 0", n)
	}
}

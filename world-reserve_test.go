package ecs_test

import (
	"testing"

	"github.com/weakpixel/ecs"
)

type (
	resPos struct{ X, Y int }
	resVel struct{ X, Y int }
)

func TestReserveEntity(t *testing.T) {
	posID := ecs.RegisterComp[resPos]()
	ecs.RegisterComp[resVel]()
	w := ecs.NewWorld()

	rev := w.Revision()
	e := w.ReserveEntity()
	if w.IsAlive(e) {
		t.Fatalf("IsAlive(reserved) = true, want false")
	}
	if !w.IsReserved(e) {
		t.Fatalf("IsReserved(reserved) = false, want true")
	}
	if w.Revision() != rev {
		t.Fatalf("ReserveEntity changed Revision")
	}
	other := w.NewEntity(resPos{X: 1})
	if other == e {
		t.Fatalf("NewEntity returned the reserved handle %+v", e)
	}

	w.SpawnReserved(e, resPos{X: 3, Y: 4}, resVel{X: 1})
	if !w.IsAlive(e) || w.IsReserved(e) {
		t.Fatalf("after SpawnReserved: IsAlive %v, IsReserved %v; want true, false", w.IsAlive(e), w.IsReserved(e))
	}
	if p := w.GetComp(e, posID).(*resPos); *p != (resPos{X: 3, Y: 4}) {
		t.Fatalf("Position = %+v, want {3 4}", *p)
	}
	if w.Revision() == rev {
		t.Fatalf("SpawnReserved left Revision unchanged")
	}
}

func TestReserveEntityDuringIteration(t *testing.T) {
	ecs.RegisterComp[resPos]()
	w := ecs.NewWorld()
	w.NewEntity(resPos{})
	view := ecs.NewView1[resPos](w)
	var got []ecs.Entity
	for range view.Each() {
		got = append(got, w.ReserveEntity())
	}
	for _, e := range got {
		w.SpawnReserved(e, resPos{X: 1})
	}
	n := 0
	for range view.Each() {
		n++
	}
	if n != 2 {
		t.Fatalf("entities = %d, want 2", n)
	}
}

func TestDeleteReservedEntity(t *testing.T) {
	w := ecs.NewWorld()
	e := w.ReserveEntity()
	rev := w.Revision()
	w.DeleteEntity(e)
	if w.IsReserved(e) || w.IsAlive(e) {
		t.Fatalf("released handle is still reserved or alive")
	}
	if w.Revision() != rev {
		t.Fatalf("releasing a reserved entity changed Revision")
	}
	mustPanic(t, "ecs: invalid or stale entity", func() { w.DeleteEntity(e) })
	if again := w.ReserveEntity(); again == e {
		t.Fatalf("reserved the released handle %+v again", e)
	}
}

func TestSpawnReservedPanics(t *testing.T) {
	ecs.RegisterComp[resPos]()
	w := ecs.NewWorld()
	live := w.NewEntity()
	spawned := w.ReserveEntity()
	w.SpawnReserved(spawned)
	tests := []struct {
		name string
		want string
		f    func()
	}{
		{"never reserved", "ecs: entity not reserved: {ID:7 Generation:1}", func() { w.SpawnReserved(ecs.Entity{ID: 7, Generation: 1}) }},
		{"zero", "ecs: entity not reserved", func() { w.SpawnReserved(ecs.Entity{}) }},
		{"alive", "ecs: entity not reserved", func() { w.SpawnReserved(live) }},
		{"spawned twice", "ecs: entity not reserved", func() { w.SpawnReserved(spawned) }},
		{"duplicate value", "ecs: duplicate component", func() { w.SpawnReserved(w.ReserveEntity(), resPos{}, resPos{}) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { mustPanic(t, tt.want, tt.f) })
	}
}

func TestAllocsReserveSpawn(t *testing.T) {
	ecs.RegisterComp[resPos]()
	w := ecs.NewWorld()
	w.DeleteEntity(w.NewEntity(resPos{}))
	if n := testing.AllocsPerRun(100, func() {
		e := w.ReserveEntity()
		w.SpawnReserved(e, resPos{X: 1})
		w.DeleteEntity(e)
	}); n != 0 {
		t.Fatalf("ReserveEntity+SpawnReserved allocs = %v, want 0", n)
	}
}

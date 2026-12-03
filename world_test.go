package ecs_test

import (
	"testing"

	"github.com/weakpixel/ecs"
)

type (
	wePos struct{ X, Y int }
	weVel struct{ X, Y int }
)

type weUnregistered struct{ N int }

func TestEntityZeroNeverAlive(t *testing.T) {
	w := ecs.NewWorld()
	if w.IsAlive(ecs.Entity{}) {
		t.Fatalf("IsAlive(Entity{}) = true, want false")
	}
}

func TestDeleteEntityStaleHandlePanics(t *testing.T) {
	w := ecs.NewWorld()
	e := w.NewEntity()
	w.DeleteEntity(e)
	if w.IsAlive(e) {
		t.Fatalf("IsAlive after delete = true, want false")
	}
	mustPanic(t, "ecs: invalid or stale entity", func() { w.DeleteEntity(e) })
}

func TestNewEntityPanicsOnPointerValue(t *testing.T) {
	w := ecs.NewWorld()
	mustPanic(t, "ecs: component must be a non-pointer struct", func() {
		w.NewEntity(&wePos{})
	})
}

func TestNewEntityPanicsOnNilValue(t *testing.T) {
	w := ecs.NewWorld()
	mustPanic(t, "ecs: component must be a non-pointer struct: <nil>", func() {
		w.NewEntity(nil)
	})
}

func TestNewEntityPanicsOnNonStructValue(t *testing.T) {
	w := ecs.NewWorld()
	mustPanic(t, "ecs: component must be a non-pointer struct: int", func() {
		w.NewEntity(42)
	})
}

func TestNewEntityPanicsOnUnregisteredType(t *testing.T) {
	w := ecs.NewWorld()
	mustPanic(t, "ecs: component not registered", func() {
		w.NewEntity(weUnregistered{})
	})
}

func TestNewEntityPanicsOnDuplicateType(t *testing.T) {
	ecs.RegisterComp[wePos]()
	w := ecs.NewWorld()
	mustPanic(t, "ecs: duplicate component", func() {
		w.NewEntity(wePos{X: 1}, wePos{X: 2})
	})
}

func TestNewEntityMultipleComponents(t *testing.T) {
	ecs.RegisterComp[wePos]()
	ecs.RegisterComp[weVel]()
	w := ecs.NewWorld()
	e := w.NewEntity(wePos{X: 1, Y: 2}, weVel{X: 3, Y: 4})
	if !w.IsAlive(e) {
		t.Fatalf("new entity not alive")
	}
}

func TestRevision(t *testing.T) {
	type weRes struct{ N int }
	ecs.RegisterComp[wePos]()
	ecs.RegisterComp[weVel]()
	tests := []struct {
		name    string
		do      func(w *ecs.World, e ecs.Entity)
		changes bool
	}{
		{"NewEntity", func(w *ecs.World, _ ecs.Entity) { w.NewEntity(wePos{}) }, true},
		{"DeleteEntity", func(w *ecs.World, e ecs.Entity) { w.DeleteEntity(e) }, true},
		{"SetComp adds", func(w *ecs.World, e ecs.Entity) { ecs.SetComp(w, e, weVel{X: 1}) }, true},
		{"RemoveComp removes", func(w *ecs.World, e ecs.Entity) { ecs.RemoveComp[wePos](w, e) }, true},
		{"SetComp in place", func(w *ecs.World, e ecs.Entity) { ecs.SetComp(w, e, wePos{X: 5}) }, false},
		{"write through pointer", func(w *ecs.World, e ecs.Entity) { ecs.GetComp[wePos](w, e).X = 7 }, false},
		{"RemoveComp absent", func(w *ecs.World, e ecs.Entity) { ecs.RemoveComp[weVel](w, e) }, false},
		{"SetResource", func(w *ecs.World, _ ecs.Entity) { ecs.SetResource(w, &weRes{N: 1}) }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := ecs.NewWorld()
			e := w.NewEntity(wePos{X: 1})
			before := w.Revision()
			tt.do(w, e)
			if got := w.Revision() != before; got != tt.changes {
				t.Errorf("revision changed = %v, want %v", got, tt.changes)
			}
		})
	}
}

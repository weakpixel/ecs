package ecs_test

import (
	"reflect"
	"testing"

	"github.com/weakpixel/ecs"
)

// structOf builds a struct type at run time from name/type pairs. The process
// registry is global, so each test uses field names of its own.
func structOf(fields ...any) reflect.Type {
	var fs []reflect.StructField
	for i := 0; i < len(fields); i += 2 {
		fs = append(fs, reflect.StructField{Name: fields[i].(string), Type: fields[i+1].(reflect.Type)})
	}
	return reflect.StructOf(fs)
}

// newValue returns a t value with field 0 set to v, boxed in any.
func newValue(t reflect.Type, v any) any {
	val := reflect.New(t).Elem()
	val.Field(0).Set(reflect.ValueOf(v))
	return val.Interface()
}

// field0 returns field 0 of the *t boxed in p.
func field0(p any) any { return reflect.ValueOf(p).Elem().Field(0).Interface() }

type (
	ctPos   struct{ X, Y int }
	ctLate  struct{ A int }
	ctEarly struct{ B int }
	ctUsed  struct{ C int }
)

func TestRegisterCompTypeLowLevel(t *testing.T) {
	health := structOf("RtHP", reflect.TypeFor[int](), "RtTags", reflect.TypeFor[[]string]())
	hpID := ecs.RegisterCompType(health)
	posID := ecs.RegisterComp[ctPos]()
	if again := ecs.RegisterCompType(health); again != hpID {
		t.Fatalf("RegisterCompType not idempotent: %d vs %d", again, hpID)
	}

	w := ecs.NewWorld()
	e := w.NewEntity(newValue(health, 10))
	if got := field0(w.GetComp(e, hpID)); got != 10 {
		t.Fatalf("GetComp after NewEntity = %v, want 10", got)
	}
	if reflect.TypeOf(w.GetComp(e, hpID)) != reflect.PointerTo(health) {
		t.Fatalf("GetComp returned %T, want *%v", w.GetComp(e, hpID), health)
	}

	t.Run("SetCompInPlace", func(t *testing.T) {
		w.SetComp(e, newValue(health, 20))
		if got := field0(w.GetComp(e, hpID)); got != 20 {
			t.Fatalf("after SetComp = %v, want 20", got)
		}
	})

	t.Run("WriteThroughPointer", func(t *testing.T) {
		reflect.ValueOf(w.GetComp(e, hpID)).Elem().Field(0).SetInt(25)
		if got := field0(w.GetComp(e, hpID)); got != 25 {
			t.Fatalf("after write = %v, want 25", got)
		}
	})

	t.Run("SetCompMoving", func(t *testing.T) {
		w.SetComp(e, ctPos{X: 1, Y: 2})
		if got := field0(w.GetComp(e, hpID)); got != 25 {
			t.Fatalf("runtime comp lost on move: %v", got)
		}
		if p := w.GetComp(e, posID).(*ctPos); *p != (ctPos{1, 2}) {
			t.Fatalf("pos = %+v", *p)
		}
	})

	t.Run("Query", func(t *testing.T) {
		other := w.NewEntity(newValue(health, 7))
		w.NewEntity(ctPos{})
		seen := map[ecs.Entity]any{}
		for qe, comps := range w.Query(hpID).Each() {
			seen[qe] = field0(comps[0])
		}
		if len(seen) != 2 || seen[e] != 25 || seen[other] != 7 {
			t.Fatalf("Query(hp) saw %v", seen)
		}
		n := 0
		for range w.Query(posID).Without(hpID).Each() {
			n++
		}
		if n != 1 {
			t.Fatalf("Query(pos).Without(hp) matched %d, want 1", n)
		}
	})

	t.Run("RemoveComp", func(t *testing.T) {
		w.RemoveComp(e, hpID)
		if w.HasComp(e, hpID) || w.GetCompOrNil(e, hpID) != nil {
			t.Fatal("runtime comp still present after RemoveComp")
		}
		if p := w.GetComp(e, posID).(*ctPos); *p != (ctPos{1, 2}) {
			t.Fatalf("pos after remove = %+v", *p)
		}
	})

	t.Run("DeleteEntity", func(t *testing.T) {
		w.DeleteEntity(e)
		if w.IsAlive(e) {
			t.Fatal("entity alive after DeleteEntity")
		}
	})
}

func TestRegisterCompTypeAgreesWithRegisterComp(t *testing.T) {
	t.Run("TypedFirst", func(t *testing.T) {
		id := ecs.RegisterComp[ctEarly]()
		if got := ecs.RegisterCompType(reflect.TypeFor[ctEarly]()); got != id {
			t.Fatalf("RegisterCompType = %d, want %d", got, id)
		}
	})
	t.Run("RuntimeFirst", func(t *testing.T) {
		id := ecs.RegisterCompType(reflect.TypeFor[ctLate]())
		if got := ecs.RegisterComp[ctLate](); got != id {
			t.Fatalf("RegisterComp = %d, want %d", got, id)
		}
		// Not stored before RegisterComp, so the generic API works.
		w := ecs.NewWorld()
		e := w.NewEntity(ctLate{A: 3})
		if got := ecs.GetComp[ctLate](w, e).A; got != 3 {
			t.Fatalf("GetComp[ctLate] = %d, want 3", got)
		}
	})
	t.Run("RuntimeFirstAlreadyStored", func(t *testing.T) {
		id := ecs.RegisterCompType(reflect.TypeFor[ctUsed]())
		w := ecs.NewWorld()
		e := w.NewEntity(ctUsed{C: 1})
		mustPanic(t, "ecs: component already stored in a runtime column: ecs_test.ctUsed", func() { ecs.GetComp[ctUsed](w, e) })
		// The low-level API keeps working.
		if got := w.GetComp(e, id).(*ctUsed).C; got != 1 {
			t.Fatalf("GetComp = %d, want 1", got)
		}
	})
}

func TestRegisterCompTypePanics(t *testing.T) {
	tests := []struct {
		name string
		typ  reflect.Type
		want string
	}{
		{"nil", nil, "ecs: component must be a non-pointer struct: <nil>"},
		{"int", reflect.TypeFor[int](), "ecs: component must be a non-pointer struct: int"},
		{"pointer", reflect.TypeFor[*ctPos](), "ecs: component must be a non-pointer struct: *ecs_test.ctPos"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mustPanic(t, tt.want, func() { ecs.RegisterCompType(tt.typ) })
		})
	}
	t.Run("WrongValueType", func(t *testing.T) {
		// An unregistered run-time type is rejected like any unregistered value.
		typ := structOf("RtNever", reflect.TypeFor[int]())
		w := ecs.NewWorld()
		mustPanic(t, "ecs: component not registered: struct { RtNever int }", func() { w.NewEntity(newValue(typ, 1)) })
	})
}

func TestAllocsRuntimeType(t *testing.T) {
	typ := structOf("RtAlloc", reflect.TypeFor[int](), "RtName", reflect.TypeFor[string]())
	id := ecs.RegisterCompType(typ)
	posID := ecs.RegisterComp[ctPos]()
	w := ecs.NewWorld()
	e := w.NewEntity(newValue(typ, 1))
	moving := w.NewEntity(ctPos{})
	v := newValue(typ, 2) // boxed once: a fresh conversion to any can allocate

	tests := []struct {
		name string
		f    func()
	}{
		{"GetComp", func() { w.GetComp(e, id) }},
		{"GetCompOrNil", func() { w.GetCompOrNil(e, id); w.GetCompOrNil(e, posID) }},
		{"HasComp", func() { w.HasComp(e, id) }},
		{"SetCompInPlace", func() { w.SetComp(e, v) }},
		{"RegisterCompType", func() { ecs.RegisterCompType(typ) }},
		// Not promised by the docs (column growth may allocate), but true in
		// steady state once the archetype edges and capacity exist.
		{"SetCompRemoveCompMoving", func() { w.SetComp(moving, v); w.RemoveComp(moving, id) }},
		{"NewEntityDeleteEntity", func() { w.DeleteEntity(w.NewEntity(v)) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for range 3 { // warm up: archetype edges, capacity
				tt.f()
			}
			if n := testing.AllocsPerRun(100, tt.f); n != 0 {
				t.Fatalf("allocs = %v, want 0", n)
			}
		})
	}
}

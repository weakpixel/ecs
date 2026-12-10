package registry

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/weakpixel/ecs/internal/storage"
)

type (
	posC  struct{ X, Y float32 }
	velC  struct{ DX, DY float32 }
	nameC struct{ Name string }
	c3    struct{ A int }
	c4    struct{ A int }
	c5    struct{ A int }
	c6    struct{ A int }
	c7    struct{ A int }
	iface interface{ M() }
)

func mustPanic(t *testing.T, want string, f func()) {
	t.Helper()
	defer func() {
		t.Helper()
		r := recover()
		if r == nil {
			t.Fatalf("expected panic containing %q, got none", want)
		}
		var msg string
		switch v := r.(type) {
		case string:
			msg = v
		case error:
			msg = v.Error()
		}
		if !strings.Contains(msg, want) {
			t.Fatalf("panic %q does not contain %q", msg, want)
		}
	}()
	f()
}

func TestRegisterDenseAndIdempotent(t *testing.T) {
	r := New(MaxComponents)
	if got := Register[posC](r); got != 0 {
		t.Fatalf("first ID = %d, want 0", got)
	}
	if got := Register[velC](r); got != 1 {
		t.Fatalf("second ID = %d, want 1", got)
	}
	if got := Register[posC](r); got != 0 {
		t.Fatalf("re-register = %d, want 0", got)
	}
	if r.Len() != 2 {
		t.Fatalf("Len = %d, want 2", r.Len())
	}
}

func TestRegisterRejectsNonStruct(t *testing.T) {
	r := New(MaxComponents)
	tests := []struct {
		name string
		f    func()
	}{
		{"int", func() { Register[int](r) }},
		{"string", func() { Register[string](r) }},
		{"pointer", func() { Register[*posC](r) }},
		{"slice", func() { Register[[]posC](r) }},
		{"interface", func() { Register[iface](r) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mustPanic(t, "ecs: component must be a non-pointer struct: ", tt.f)
		})
	}
	if r.Len() != 0 {
		t.Fatalf("rejected types were registered: Len = %d", r.Len())
	}
}

func TestRegisterCapacity(t *testing.T) {
	r := New(2)
	Register[posC](r)
	Register[velC](r)
	mustPanic(t, "ecs: component registry capacity exceeded: max 2", func() { Register[nameC](r) })
	// A pointer type panics with the struct message even when full (D6).
	mustPanic(t, "ecs: component must be a non-pointer struct", func() { Register[*posC](r) })
	// Existing types still resolve.
	if got := Register[velC](r); got != 1 {
		t.Fatalf("existing type after cap = %d, want 1", got)
	}
}

func TestInfo(t *testing.T) {
	r := New(MaxComponents)
	id := Register[nameC](r)
	info := r.Info(id)
	if info.ID != id || info.Type != reflect.TypeFor[nameC]() {
		t.Fatalf("Info = %+v", info)
	}
	col := info.NewColumn()
	col.AppendAny(nameC{"a"})
	if col.Len() != 1 {
		t.Fatalf("column Len = %d", col.Len())
	}
	if p := col.PtrAny(0).(*nameC); p.Name != "a" {
		t.Fatalf("column value = %+v", *p)
	}
	if info.NewColumn() == col {
		t.Fatal("NewColumn must return a fresh column")
	}
	mustPanic(t, "ecs: component not registered: ComponentID(7)", func() { r.Info(7) })
}

func TestLookup(t *testing.T) {
	r := New(MaxComponents)
	if _, ok := r.Lookup(reflect.TypeFor[posC]()); ok {
		t.Fatal("unregistered type reported present")
	}
	id := Register[posC](r)
	if got, ok := r.Lookup(reflect.TypeFor[posC]()); !ok || got != id {
		t.Fatalf("Lookup = %d, %v", got, ok)
	}
}

func TestConcurrentRegister(t *testing.T) {
	r := New(MaxComponents)
	regs := []func() storage.CompID{
		func() storage.CompID { return Register[posC](r) },
		func() storage.CompID { return Register[velC](r) },
		func() storage.CompID { return Register[nameC](r) },
		func() storage.CompID { return Register[c3](r) },
		func() storage.CompID { return Register[c4](r) },
		func() storage.CompID { return Register[c5](r) },
		func() storage.CompID { return Register[c6](r) },
		func() storage.CompID { return Register[c7](r) },
	}
	const workers = 64
	got := make([][]storage.CompID, workers)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			got[w] = make([]storage.CompID, len(regs))
			for _, i := range rand.Perm(len(regs)) {
				got[w][i] = regs[i]()
			}
		})
	}
	wg.Wait()

	seen := map[storage.CompID]bool{}
	for i := range regs {
		id := got[0][i]
		for w := range workers {
			if got[w][i] != id {
				t.Fatalf("type %d: worker %d got ID %d, worker 0 got %d", i, w, got[w][i], id)
			}
		}
		if id >= storage.CompID(len(regs)) || seen[id] {
			t.Fatalf("IDs not dense/unique: %d", id)
		}
		seen[id] = true
	}
	if r.Len() != len(regs) {
		t.Fatalf("Len = %d, want %d", r.Len(), len(regs))
	}
}

func TestAllocsRegisteredLookup(t *testing.T) {
	r := New(MaxComponents)
	Register[posC](r)
	typ := reflect.TypeFor[posC]()
	var sink storage.CompID
	if n := testing.AllocsPerRun(100, func() { sink = Register[posC](r) }); n != 0 {
		t.Errorf("Register of a registered type: %v allocs, want 0", n)
	}
	if n := testing.AllocsPerRun(100, func() { sink, _ = r.Lookup(typ) }); n != 0 {
		t.Errorf("Lookup: %v allocs, want 0", n)
	}
	_ = fmt.Sprint(sink)
}

// runtimeStruct is a struct type built at run time.
var runtimeStruct = reflect.StructOf([]reflect.StructField{
	{Name: "HP", Type: reflect.TypeFor[int]()},
	{Name: "Name", Type: reflect.TypeFor[string]()},
})

func TestRegisterType(t *testing.T) {
	t.Run("DenseAndIdempotent", func(t *testing.T) {
		r := New(MaxComponents)
		Register[posC](r)
		id := RegisterType(r, runtimeStruct)
		if id != 1 || RegisterType(r, runtimeStruct) != 1 {
			t.Fatalf("RegisterType = %d, want 1 twice", id)
		}
		if got, ok := r.Lookup(runtimeStruct); !ok || got != id {
			t.Fatalf("Lookup = %d, %v", got, ok)
		}
		info := r.Info(id)
		if info.Type != runtimeStruct {
			t.Fatalf("Info.Type = %v", info.Type)
		}
		if _, ok := info.NewColumn().(*storage.ReflectColumn); !ok {
			t.Fatalf("runtime type column is %T, want *storage.ReflectColumn", info.NewColumn())
		}
	})

	t.Run("TypedFirst", func(t *testing.T) {
		r := New(MaxComponents)
		id := Register[nameC](r)
		if got := RegisterType(r, reflect.TypeFor[nameC]()); got != id {
			t.Fatalf("RegisterType after Register = %d, want %d", got, id)
		}
		if _, ok := r.Info(id).NewColumn().(*storage.TypedColumn[nameC]); !ok {
			t.Fatal("a type registered by Register must keep its TypedColumn")
		}
	})

	t.Run("RuntimeFirstUpgrades", func(t *testing.T) {
		r := New(MaxComponents)
		id := RegisterType(r, reflect.TypeFor[nameC]())
		if got := Register[nameC](r); got != id {
			t.Fatalf("Register after RegisterType = %d, want %d", got, id)
		}
		if _, ok := r.Info(id).NewColumn().(*storage.TypedColumn[nameC]); !ok {
			t.Fatal("Register must upgrade an unused runtime entry to TypedColumn")
		}
		if r.Len() != 1 {
			t.Fatalf("Len = %d, want 1", r.Len())
		}
	})

	t.Run("RuntimeFirstStillWorksForOldFactory", func(t *testing.T) {
		// A factory read before the upgrade follows it instead of making a
		// ReflectColumn that typed code couldn't use.
		r := New(MaxComponents)
		id := RegisterType(r, reflect.TypeFor[nameC]())
		stale := r.Info(id).NewColumn
		Register[nameC](r)
		if _, ok := stale().(*storage.TypedColumn[nameC]); !ok {
			t.Fatal("stale runtime factory must build the typed column after an upgrade")
		}
	})

	t.Run("RuntimeColumnBlocksUpgrade", func(t *testing.T) {
		r := New(MaxComponents)
		id := RegisterType(r, reflect.TypeFor[nameC]())
		r.Info(id).NewColumn()
		mustPanic(t, "ecs: component already stored in a runtime column: registry.nameC", func() { Register[nameC](r) })
		if _, ok := r.Info(id).NewColumn().(*storage.ReflectColumn); !ok {
			t.Fatal("a failed upgrade must leave the runtime entry")
		}
	})

	t.Run("Panics", func(t *testing.T) {
		r := New(1)
		tests := []struct {
			name string
			typ  reflect.Type
			want string
		}{
			{"nil", nil, "ecs: component must be a non-pointer struct: <nil>"},
			{"int", reflect.TypeFor[int](), "ecs: component must be a non-pointer struct: int"},
			{"pointer", reflect.PointerTo(runtimeStruct), "ecs: component must be a non-pointer struct: *struct"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				mustPanic(t, tt.want, func() { RegisterType(r, tt.typ) })
			})
		}
		RegisterType(r, runtimeStruct)
		mustPanic(t, "ecs: component registry capacity exceeded: max 1", func() { RegisterType(r, reflect.TypeFor[posC]()) })
		if got := RegisterType(r, runtimeStruct); got != 0 {
			t.Fatalf("existing type after cap = %d, want 0", got)
		}
	})
}

func TestConcurrentRegisterBothWays(t *testing.T) {
	r := New(MaxComponents)
	regs := []func() storage.CompID{
		func() storage.CompID { return Register[posC](r) },
		func() storage.CompID { return RegisterType(r, reflect.TypeFor[posC]()) },
		func() storage.CompID { return Register[velC](r) },
		func() storage.CompID { return RegisterType(r, reflect.TypeFor[velC]()) },
		func() storage.CompID { return RegisterType(r, runtimeStruct) },
	}
	const workers = 64
	got := make([][]storage.CompID, workers)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			got[w] = make([]storage.CompID, len(regs))
			for _, i := range rand.Perm(len(regs)) {
				got[w][i] = regs[i]()
			}
		})
	}
	wg.Wait()
	for w := range workers {
		if got[w][0] != got[w][1] || got[w][2] != got[w][3] {
			t.Fatalf("worker %d: Register and RegisterType disagree: %v", w, got[w])
		}
		for i := range regs {
			if got[w][i] != got[0][i] {
				t.Fatalf("worker %d type %d: ID %d, worker 0 got %d", w, i, got[w][i], got[0][i])
			}
		}
	}
	if r.Len() != 3 {
		t.Fatalf("Len = %d, want 3", r.Len())
	}
	for _, typ := range []reflect.Type{reflect.TypeFor[posC](), reflect.TypeFor[velC]()} {
		id, _ := r.Lookup(typ)
		if _, ok := r.Info(id).NewColumn().(*storage.ReflectColumn); ok {
			t.Fatalf("%v: a type also registered by Register must end with a TypedColumn", typ)
		}
	}
}

func TestAllocsRegisterType(t *testing.T) {
	r := New(MaxComponents)
	RegisterType(r, runtimeStruct)
	var sink storage.CompID
	if n := testing.AllocsPerRun(100, func() { sink = RegisterType(r, runtimeStruct) }); n != 0 {
		t.Errorf("RegisterType of a registered type: %v allocs, want 0", n)
	}
	_ = fmt.Sprint(sink)
}

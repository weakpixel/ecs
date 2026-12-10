package storage

import (
	"reflect"
	"runtime"
	"strconv"
	"testing"
)

// runtimeType is a struct type built at run time, holding a string, a slice and
// a pointer so the GC tests have something to lose.
var runtimeType = reflect.StructOf([]reflect.StructField{
	{Name: "Name", Type: reflect.TypeFor[string]()},
	{Name: "Tags", Type: reflect.TypeFor[[]string]()},
	{Name: "Ref", Type: reflect.TypeFor[*int]()},
})

// runtimeValue returns a runtimeType value whose fields all derive from i.
func runtimeValue(i int) any {
	v := reflect.New(runtimeType).Elem()
	v.Field(0).SetString("n" + strconv.Itoa(i))
	v.Field(1).Set(reflect.ValueOf([]string{"t" + strconv.Itoa(i)}))
	ref := i
	v.Field(2).Set(reflect.ValueOf(&ref))
	return v.Interface()
}

// checkRow fails unless row of c holds runtimeValue(i).
func checkRow(t *testing.T, c *ReflectColumn, row, i int) {
	t.Helper()
	v := reflect.ValueOf(c.PtrAny(row)).Elem()
	name, tags, ref := v.Field(0).String(), v.Field(1).Interface().([]string), v.Field(2).Interface().(*int)
	if name != "n"+strconv.Itoa(i) || len(tags) != 1 || tags[0] != "t"+strconv.Itoa(i) || ref == nil || *ref != i {
		t.Fatalf("row %d = {%q %v %v}, want value %d", row, name, tags, ref, i)
	}
}

func isZeroRow(c *ReflectColumn, row int) bool {
	return reflect.ValueOf(c.PtrAny(row)).Elem().IsZero()
}

func TestReflectColumn(t *testing.T) {
	t.Run("AppendSetPtr", func(t *testing.T) {
		c := NewReflectColumn(runtimeType)
		c.AppendAny(runtimeValue(1))
		c.AppendZero()
		c.AppendAny(runtimeValue(3))
		if c.Len() != 3 {
			t.Fatalf("Len = %d, want 3", c.Len())
		}
		if !isZeroRow(c, 1) {
			t.Fatal("AppendZero row is not zero")
		}
		c.SetAny(1, runtimeValue(2))
		for row := range 3 {
			checkRow(t, c, row, row+1)
		}
		if got := reflect.TypeOf(c.PtrAny(0)); got != reflect.PointerTo(runtimeType) {
			t.Fatalf("PtrAny type = %v", got)
		}
		reflect.ValueOf(c.PtrAny(0)).Elem().Field(0).SetString("edited")
		if got := reflect.ValueOf(c.PtrAny(0)).Elem().Field(0).String(); got != "edited" {
			t.Fatalf("write through PtrAny lost: %q", got)
		}
	})

	t.Run("SwapRemove", func(t *testing.T) {
		tests := []struct {
			name string
			row  int
			want []int
		}{
			{"first", 0, []int{2, 1}},
			{"middle", 1, []int{0, 2}},
			{"last", 2, []int{0, 1}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				c := NewReflectColumn(runtimeType)
				for i := range 3 {
					c.AppendAny(runtimeValue(i))
				}
				c.SwapRemove(tt.row)
				if c.Len() != 2 {
					t.Fatalf("Len = %d, want 2", c.Len())
				}
				for row, i := range tt.want {
					checkRow(t, c, row, i)
				}
				// The vacated slot is zeroed, so the next append starts zero.
				c.AppendZero()
				if !isZeroRow(c, 2) {
					t.Fatal("slot vacated by SwapRemove is not zero")
				}
			})
		}
	})

	t.Run("MoveRowTo", func(t *testing.T) {
		src, dst := NewReflectColumn(runtimeType), NewReflectColumn(runtimeType)
		src.AppendAny(runtimeValue(7))
		src.MoveRowTo(dst, 0)
		if src.Len() != 1 || dst.Len() != 1 {
			t.Fatalf("Len src %d dst %d, want 1 and 1", src.Len(), dst.Len())
		}
		checkRow(t, dst, 0, 7)
	})

	t.Run("GCSeesPointers", func(t *testing.T) {
		c := NewReflectColumn(runtimeType)
		const n = 200 // several growths
		for i := range n {
			c.AppendAny(runtimeValue(i))
			if i%50 == 0 {
				runtime.GC()
			}
		}
		runtime.GC()
		for i := range n {
			checkRow(t, c, i, i)
		}
	})

	t.Run("Panics", func(t *testing.T) {
		other := NewReflectColumn(reflect.TypeFor[pos]())
		tests := []struct {
			name string
			want string
			f    func(c *ReflectColumn)
		}{
			{"AppendWrongType", "storage: value of type storage.pos in a column of struct", func(c *ReflectColumn) { c.AppendAny(pos{}) }},
			{"AppendNil", "storage: value of type <nil> in a column of", func(c *ReflectColumn) { c.AppendAny(nil) }},
			{"SetWrongType", "storage: value of type storage.pos", func(c *ReflectColumn) { c.SetAny(0, pos{}) }},
			{"MoveToOtherType", "storage: MoveRowTo between columns of different types", func(c *ReflectColumn) { c.MoveRowTo(other, 0) }},
			{"MoveToTypedColumn", "interface conversion", func(c *ReflectColumn) { c.MoveRowTo(NewTypedColumn[pos](), 0) }},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				c := NewReflectColumn(runtimeType)
				c.AppendZero()
				mustPanic(t, tt.want, func() { tt.f(c) })
				if c.Len() != 1 {
					t.Fatalf("Len after panic = %d, want 1", c.Len())
				}
			})
		}
	})
}

func TestReflectColumnAllocs(t *testing.T) {
	c := NewReflectColumn(runtimeType)
	c.AppendAny(runtimeValue(1))
	v := runtimeValue(2)
	tests := []struct {
		name string
		f    func()
	}{
		{"PtrAny", func() { _ = c.PtrAny(0) }},
		{"SetAny", func() { c.SetAny(0, v) }},
		{"Len", func() { _ = c.Len() }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := testing.AllocsPerRun(100, tt.f); got != 0 {
				t.Fatalf("allocs/op = %v, want 0", got)
			}
		})
	}
	// Steady-state append and remove within capacity allocates nothing either.
	c.AppendZero()
	c.SwapRemove(1)
	if got := testing.AllocsPerRun(100, func() { c.AppendAny(v); c.SwapRemove(1) }); got != 0 {
		t.Fatalf("append+remove allocs/op = %v, want 0", got)
	}
}

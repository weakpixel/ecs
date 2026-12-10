package storage

import "reflect"

// ReflectColumn stores the values of a component type known only as a
// reflect.Type, one per archetype row. It backs types registered at run time,
// for which no TypedColumn[T] can be instantiated.
//
// The rows live in a real slice of the type, made through reflect, rather than
// in raw bytes: the GC then sees the pointers, strings and slices inside the
// values, as it does for a TypedColumn.
//
// data is an addressable slice Value (the element of a *[]T made by
// reflect.New), so SetLen and Grow change it in place. reflect.Append would
// copy the slice header to the heap on every call.
type ReflectColumn struct {
	typ  reflect.Type
	data reflect.Value
}

// NewReflectColumn returns an empty column of t. Values passed as any must have
// exactly the dynamic type t; any other type panics with reflect's
// assignability error.
func NewReflectColumn(t reflect.Type) *ReflectColumn {
	return &ReflectColumn{typ: t, data: reflect.New(reflect.SliceOf(t)).Elem()}
}

// Type returns the element type of the column.
func (c *ReflectColumn) Type() reflect.Type { return c.typ }

// Len returns the number of rows.
func (c *ReflectColumn) Len() int { return c.data.Len() }

// grow appends one row and returns it. The row is zero: fresh capacity is
// zeroed memory, and SwapRemove zeroes every slot it vacates.
func (c *ReflectColumn) grow() reflect.Value {
	n := c.data.Len()
	if n == c.data.Cap() {
		c.data.Grow(1) // amortized like append
	}
	c.data.SetLen(n + 1)
	return c.data.Index(n)
}

// AppendZero appends a zero value row.
func (c *ReflectColumn) AppendZero() { c.grow() }

// AppendAny appends v, which must have the column's type. The type is checked
// before the column grows, so a bad value leaves it unchanged.
func (c *ReflectColumn) AppendAny(v any) {
	val := c.value(v)
	c.grow().Set(val)
}

// SetAny overwrites row with v, which must have the column's type.
func (c *ReflectColumn) SetAny(row int, v any) { c.data.Index(row).Set(c.value(v)) }

// PtrAny returns a pointer to row, as a *T boxed in any. It doesn't allocate:
// a pointer fits in the interface word. The pointer stays valid until the next
// append or swap-remove on this column.
func (c *ReflectColumn) PtrAny(row int) any { return c.data.Index(row).Addr().Interface() }

// SwapRemove removes row by moving the last row into it.
func (c *ReflectColumn) SwapRemove(row int) {
	last := c.data.Len() - 1
	if row != last {
		c.data.Index(row).Set(c.data.Index(last))
	}
	// Zero the vacated slot: it stays inside the backing array and would
	// otherwise keep whatever its pointers reference alive. grow relies on it.
	c.data.Index(last).SetZero()
	c.data.SetLen(last)
}

// MoveRowTo appends a copy of row to dst, which must be a *ReflectColumn of the
// same type.
func (c *ReflectColumn) MoveRowTo(dst Column, row int) {
	d := dst.(*ReflectColumn)
	if d.typ != c.typ {
		panic("storage: MoveRowTo between columns of different types: " + c.typ.String() + " to " + d.typ.String())
	}
	d.grow().Set(c.data.Index(row))
}

// value returns v as a reflect.Value after checking that its dynamic type is
// exactly the column's type. reflect's own assignability rules would also
// accept a named type for an unnamed one of the same underlying type, which
// TypedColumn's type assertion does not; the explicit check keeps the two
// columns alike.
func (c *ReflectColumn) value(v any) reflect.Value {
	val := reflect.ValueOf(v)
	if !val.IsValid() || val.Type() != c.typ {
		panic("storage: value of type " + typeName(val) + " in a column of " + c.typ.String())
	}
	return val
}

// typeName names val's type, or "<nil>" for the zero Value of a nil interface.
func typeName(val reflect.Value) string {
	if !val.IsValid() {
		return "<nil>"
	}
	return val.Type().String()
}

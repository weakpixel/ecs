package ecs

import (
	"reflect"

	"github.com/weakpixel/ecs/internal/registry"
	"github.com/weakpixel/ecs/internal/storage"
)

// ComponentID identifies a registered component type. IDs are dense, start at
// 0 and are assigned in registration order, so they are not stable across
// processes: don't persist them.
type ComponentID uint16

// componentRegistry is the process-global registry shared by all worlds. It is
// safe for concurrent use, so package inits and parallel tests may register.
var componentRegistry = registry.New(registry.MaxComponents)

// RegisterComp registers T if needed and returns its ID. It is idempotent, so
// it is also how to look up the ID of a type. It is safe for concurrent use and
// for package-level initializers (var id = ecs.RegisterComp[T]()).
//
// Cost: a registered type costs one atomic load and a map lookup, with no
// allocations. A new type copies the registry once (O(registered types)).
//
// It panics with "ecs: component must be a non-pointer struct: <type>" when T
// is not a struct (pointers included), and with "ecs: component registry
// capacity exceeded: max 4096" when the registry is full.
func RegisterComp[T any]() ComponentID {
	return ComponentID(registry.Register[T](componentRegistry))
}

// RegisterCompType registers the component type t if needed and returns its
// ID. It is RegisterComp for a type known only at run time, for example one
// built with reflect.StructOf from a schema, and has the same contract, cost
// and panics. The two agree: RegisterComp[T]() and
// RegisterCompType(reflect.TypeFor[T]()) return the same ID, whichever comes
// first.
//
// A type it registers first is stored in reflect-backed columns and is used
// through the low-level API: NewEntity, SetComp, GetComp, GetCompOrNil,
// HasComp, RemoveComp and Query take its values (as t values boxed in any) and
// return pointers to them (as *t boxed in any), with the costs of any other
// type. The generic API (views, GetComp[T] and the rest) needs typed columns:
// naming such a type there, which registers it through RegisterComp, switches
// it to typed columns if no world has stored it yet, and otherwise panics with
// "ecs: component already stored in a runtime column: <type>". Register a
// type that is also used statically with RegisterComp first.
//
// It panics with "ecs: component must be a non-pointer struct: <type>" when t
// is nil or not a struct (pointers included), and with "ecs: component
// registry capacity exceeded: max 4096" when the registry is full.
func RegisterCompType(t reflect.Type) ComponentID {
	return ComponentID(registry.RegisterType(componentRegistry, t))
}

// newColumn is the column factory handed to storage.NewIndex. It panics with
// "ecs: component not registered: ComponentID(<id>)" for an unknown ID.
func newColumn(id storage.CompID) storage.Column {
	return componentRegistry.Info(id).NewColumn()
}

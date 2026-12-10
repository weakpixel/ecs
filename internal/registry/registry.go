package registry

import (
	"fmt"
	"maps"
	"reflect"
	"sync"
	"sync/atomic"

	"github.com/weakpixel/ecs/internal/storage"
)

// MaxComponents is the capacity of a registry: IDs 0..MaxComponents-1. It stays
// far below the int16 limit of storage.Archetype's column index.
const MaxComponents = 4096

// Info describes one registered component.
type Info struct {
	ID   storage.CompID
	Type reflect.Type
	// NewColumn returns an empty column of the component type: a
	// *storage.TypedColumn[T] for a type registered through Register, a
	// *storage.ReflectColumn for one registered only through RegisterType. It
	// allocates, which is fine because it only runs when an archetype is
	// created.
	NewColumn func() storage.Column

	// use tracks the ReflectColumns of a runtime entry; nil for a typed one.
	use *runtimeUse
}

// entry is the value of snapshot.byType.
type entry struct {
	id storage.CompID
	// typed reports whether the factory builds TypedColumns. Register returns
	// at once only for typed entries; a runtime entry needs an upgrade.
	typed bool
}

// snapshot is an immutable view of the registry. Once published through
// Registry.snap it is never modified.
type snapshot struct {
	byType map[reflect.Type]entry
	infos  []Info // indexed by CompID
}

// Registry assigns dense IDs, starting at 0 in registration order and never
// reused, to component types.
//
// Reads use a copy-on-write snapshot behind an atomic pointer, so the steady
// state (an already registered type) costs one atomic load plus one map lookup
// and allocates nothing. Registering a new type takes a mutex and copies the
// map and slice: O(n) with n <= MaxComponents, paid once per type, mostly at
// package init.
type Registry struct {
	max  int
	mu   sync.Mutex // serializes writers
	snap atomic.Pointer[snapshot]
}

// New returns an empty registry holding at most max component types. Tests use
// a small max; package ecs uses MaxComponents.
func New(max int) *Registry {
	r := &Registry{max: max}
	r.snap.Store(&snapshot{byType: map[reflect.Type]entry{}})
	return r
}

// Register returns the ID of T, registering it on first use. It is idempotent,
// and agrees with RegisterType: both return one ID for one type, whichever
// comes first.
//
// When RegisterType registered T first, Register switches T's column factory
// to TypedColumn[T], which the generic fast paths need. That is only possible
// while no ReflectColumn of T exists yet; otherwise it panics with
// "ecs: component already stored in a runtime column: <type>".
//
// It panics with "ecs: component must be a non-pointer struct: <type>" when T is
// not a struct (pointers included), and with "ecs: component registry capacity
// exceeded: max <n>" when the registry is full. A registered type is returned
// before either check, so a full registry still resolves its existing types.
func Register[T any](r *Registry) storage.CompID {
	t := reflect.TypeFor[T]()
	if e, ok := r.snap.Load().byType[t]; ok && e.typed {
		return e.id
	}
	checkStruct(t)
	return r.add(t, true, func(id storage.CompID) Info {
		// The factory is built here because T is only known statically here.
		return Info{ID: id, Type: t, NewColumn: func() storage.Column { return storage.NewTypedColumn[T]() }}
	})
}

// RegisterType returns the ID of t, registering it on first use. It is the
// run-time twin of Register, for types that exist only as a reflect.Type (for
// example made by reflect.StructOf): same IDs, same panics. A type it registers
// first gets ReflectColumns, since no TypedColumn can be built without T.
func RegisterType(r *Registry, t reflect.Type) storage.CompID {
	if id, ok := r.Lookup(t); ok {
		return id
	}
	checkStruct(t)
	return r.add(t, false, func(id storage.CompID) Info {
		use := &runtimeUse{}
		newColumn := func() storage.Column {
			if use.claim() {
				return storage.NewReflectColumn(t)
			}
			// Register upgraded the type to TypedColumns: wait until it has
			// published the new factory (it holds mu meanwhile) and use that.
			r.mu.Lock()
			r.mu.Unlock()
			return r.Info(id).NewColumn()
		}
		return Info{ID: id, Type: t, NewColumn: newColumn, use: use}
	})
}

// checkStruct panics unless t is a non-pointer struct type.
func checkStruct(t reflect.Type) {
	if t == nil || t.Kind() != reflect.Struct {
		panic(fmt.Sprintf("ecs: component must be a non-pointer struct: %v", t))
	}
}

// add registers t, or upgrades a runtime entry of t when typed is set, and
// returns its ID. info builds the entry for the type's ID.
func (r *Registry) add(t reflect.Type, typed bool, info func(storage.CompID) Info) storage.CompID {
	r.mu.Lock()
	defer r.mu.Unlock()
	old := r.snap.Load()
	e, ok := old.byType[t]
	if ok && (e.typed || !typed) { // lost a race with another writer
		return e.id
	}
	if ok {
		r.upgrade(old, t, info(e.id))
		return e.id
	}
	if len(old.infos) >= r.max {
		panic(fmt.Sprintf("ecs: component registry capacity exceeded: max %d", r.max))
	}

	id := storage.CompID(len(old.infos))
	next := old.clone(1)
	next.byType[t] = entry{id: id, typed: typed}
	next.infos = append(next.infos, info(id))
	r.snap.Store(next)
	return id
}

// upgrade replaces the runtime entry of t with the typed info. r.mu must be
// held. It panics when a ReflectColumn of t already exists, because the
// generic fast paths would then find a column they can't use.
func (r *Registry) upgrade(old *snapshot, t reflect.Type, info Info) {
	if !old.infos[info.ID].use.seal() {
		panic(fmt.Sprintf("ecs: component already stored in a runtime column: %v", t))
	}
	next := old.clone(0)
	next.byType[t] = entry{id: info.ID, typed: true}
	next.infos[info.ID] = info
	r.snap.Store(next)
}

// runtimeUse records whether ReflectColumns of a runtime entry exist, so that
// Register can upgrade the entry to TypedColumns only while none do. Columns
// are made from any goroutine (each World on its own), hence the atomic.
type runtimeUse struct {
	state atomic.Int32 // useNone, useReflect or useSealed
}

const (
	useNone    = iota // no column made yet
	useReflect        // ReflectColumns exist; the entry stays a runtime one
	useSealed         // Register upgraded the entry; no ReflectColumn ever
)

// claim reports whether a ReflectColumn may be made, marking the entry as
// using them. It returns false once the entry was sealed.
func (u *runtimeUse) claim() bool {
	return u.state.CompareAndSwap(useNone, useReflect) || u.state.Load() == useReflect
}

// seal reports whether the entry can switch to TypedColumns, which it can
// while no ReflectColumn was made. A true result is final: claim then fails.
func (u *runtimeUse) seal() bool {
	return u.state.CompareAndSwap(useNone, useSealed)
}

// clone returns a writable copy of s with room for extra more types.
func (s *snapshot) clone(extra int) *snapshot {
	next := &snapshot{
		byType: make(map[reflect.Type]entry, len(s.byType)+extra),
		infos:  make([]Info, len(s.infos), len(s.infos)+extra),
	}
	maps.Copy(next.byType, s.byType)
	copy(next.infos, s.infos)
	return next
}

// Lookup returns the ID of t and whether t is registered. It never registers
// and allocates nothing.
func (r *Registry) Lookup(t reflect.Type) (storage.CompID, bool) {
	e, ok := r.snap.Load().byType[t]
	return e.id, ok
}

// Info returns the entry for id. It panics with "ecs: component not registered:
// ComponentID(<id>)" for an unknown ID.
func (r *Registry) Info(id storage.CompID) Info {
	infos := r.snap.Load().infos
	if int(id) >= len(infos) {
		panic(fmt.Sprintf("ecs: component not registered: ComponentID(%d)", id))
	}
	return infos[id]
}

// Len returns the number of registered components.
func (r *Registry) Len() int { return len(r.snap.Load().infos) }

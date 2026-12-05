package ecs

import "fmt"

// ReserveEntity returns a new handle with no components and no archetype
// yet: IsAlive reports false for it until SpawnReserved creates the entity,
// and IsReserved reports true. The slot stays taken until then, or until
// DeleteEntity releases it.
//
// Reserving touches no archetype and leaves Revision unchanged, so it is
// allowed while a view iterates or between two QueryCursor.Next calls. That
// is what lets a system hand out the entity of a spawn it queues. O(1), and
// 0 allocs once the entity table has grown to fit.
func (w *World) ReserveEntity() Entity {
	return entityFromStorage(w.entities.Reserve())
}

// IsReserved reports whether e came from ReserveEntity and has been neither
// spawned nor deleted. It never panics.
func (w *World) IsReserved(e Entity) bool {
	return w.entities.Reserved(e.toStorage())
}

// SpawnReserved creates the reserved entity e holding values, like
// NewEntity does for a new handle. Afterwards e is alive and no longer
// reserved.
//
// Panics with "ecs: entity not reserved: <e>" if e is not a reserved
// handle (never reserved, already spawned or deleted), and with the panics
// of NewEntity for bad values. Validation happens before e is created.
func (w *World) SpawnReserved(e Entity, values ...any) {
	if !w.IsReserved(e) {
		panic(fmt.Sprintf("%s: %+v", panicNotReservedMsg, e))
	}
	ids := w.validateValues(values)

	arch := w.index.Empty()
	if sorted := w.scratch.sorted; len(sorted) > 0 {
		arch = w.index.Get(sorted)
	}

	se := e.toStorage()
	row := placeIn(se, w.entities.Fill(se), arch)
	for i, v := range values {
		arch.Column(arch.ColumnIndex(ids[i])).SetAny(row, v)
	}
	w.revision++
}

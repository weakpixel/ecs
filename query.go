package ecs

import (
	"iter"
	"slices"

	"github.com/weakpixel/ecs/internal/storage"
)

// Query is a reusable view over every entity whose archetype contains all of
// a fixed set of components. Copies of a Query share the same underlying
// state (the archetype-match cache), so it is cheap to pass around and
// store; build one per World and iterate it as many times as needed.
//
// The zero Query is not bound to any world; calling Each on it panics.
type Query struct {
	state *queryState
}

// queryState is the mutable state shared by every copy of a Query. Kept
// behind a pointer so copies of the small Query value all see the same
// archetype-match cache.
type queryState struct {
	world   *World
	ids     []storage.CompID // request order; also Each's output order
	without []storage.CompID // excluded components, sorted; nil for none
	matched []*storage.Archetype
	scanned int // len(world.index.Archetypes()) already scanned for matches

	// buf and cols are sized len(ids) once, at construction, and reused by
	// every non-nested Each call: ids never changes for this Query's life, so
	// neither buffer ever needs to grow.
	buf  []any
	cols []storage.Column

	iterating bool // true while a non-nested Each is yielding
}

// Query returns a Query over every entity whose archetype contains all of
// ids. Order matters: it is the order Each's []any slice uses. Query() with
// no ids matches every archetype.
//
// Panics with "ecs: component not registered: ComponentID(<id>)" if any id
// is unknown, and with "ecs: duplicate component: <type>" if the same id is
// given twice.
func (w *World) Query(ids ...ComponentID) Query {
	cids := make([]storage.CompID, len(ids))
	for i, id := range ids {
		cid := storage.CompID(id)
		w.checkRegistered(cid)
		cids[i] = cid
	}

	// Duplicate check via a sorted scratch copy, mirroring validateValues.
	// cids itself (request order) is what the Query keeps.
	sorted := append(w.scratch.sorted[:0], cids...)
	slices.Sort(sorted)
	w.scratch.sorted = sorted
	for i := 1; i < len(sorted); i++ {
		if sorted[i-1] == sorted[i] {
			panicDuplicateComp(sorted[i])
		}
	}

	return Query{state: &queryState{
		world: w,
		ids:   cids,
		buf:   make([]any, len(cids)),
		cols:  make([]storage.Column, len(cids)),
	}}
}

// archMatches reports whether arch has every component in ids.
func archMatches(arch *storage.Archetype, ids []storage.CompID) bool {
	for _, id := range ids {
		if !arch.Has(id) {
			return false
		}
	}
	return true
}

// Without returns a new Query over the same components that also drops every
// entity having any of ids. The exclusion is decided once per archetype,
// when the match cache takes the archetype in, so it costs nothing per
// entity. The receiver is unchanged; the new Query has its own match cache.
// Calls chain: q.Without(a).Without(b) excludes both.
//
// Panics with "ecs: not bound to a world" on the zero Query, "ecs: component
// not registered: ComponentID(<id>)" for an unknown id, "ecs: duplicate
// component: <type>" for an id given twice or already excluded, and "ecs:
// component both required and excluded: <type>" for an id the query
// requires.
func (q Query) Without(ids ...ComponentID) Query {
	st := q.state
	if st == nil {
		panicNotBound()
	}
	without := slices.Clone(st.without)
	for _, id := range ids {
		cid := storage.CompID(id)
		st.world.checkRegistered(cid)
		if slices.Contains(st.ids, cid) {
			panicRequiredAndExcluded(cid)
		}
		if slices.Contains(without, cid) {
			panicDuplicateComp(cid)
		}
		without = append(without, cid)
	}
	slices.Sort(without)
	return Query{state: &queryState{
		world:   st.world,
		ids:     st.ids, // never modified, so the new state may share it
		without: without,
		buf:     make([]any, len(st.ids)),
		cols:    make([]storage.Column, len(st.ids)),
	}}
}

// scan extends matched with every archetype created since the last scan that
// has every component in ids. It never rescans from the start, so a Query
// built before new archetypes appear still sees entities created in them
// later.
func (st *queryState) scan() {
	archetypes := st.world.index.Archetypes()
	for _, arch := range archetypes[st.scanned:] {
		if archMatches(arch, st.ids) && archHasNone(arch, st.without) {
			st.matched = append(st.matched, arch)
		}
	}
	st.scanned = len(archetypes)
}

// Each yields every entity currently matching the query and, for each, a
// []any holding one pointer per requested component, in request order.
//
// Do not retain the []any past the loop body; it is reused between
// iterations (nested iteration of the same Query gets its own, freshly
// allocated). Replacing a component's value, or writing through a yielded
// pointer, is safe during iteration. A structural change (NewEntity,
// DeleteEntity, or SetComp/RemoveComp that adds or removes a component)
// panics with "ecs: query invalidated by world mutation" once the loop body
// that caused it returns true to continue; breaking out of the loop (the
// body returning false) is always safe, even right after such a mutation.
//
// Panics with "ecs: not bound to a world" if Query is the zero value.
func (q Query) Each() iter.Seq2[Entity, []any] {
	st := q.state
	if st == nil {
		panicNotBound()
	}
	return func(yield func(Entity, []any) bool) {
		st.scan()

		buf, cols := st.buf, st.cols
		if st.iterating {
			// A nested iteration of this same Query: the shared buffers are
			// already in use by the outer loop. This is the one allocation
			// Each can make, kept off the (far more common) non-nested path.
			buf = make([]any, len(st.ids))
			cols = make([]storage.Column, len(st.ids))
		} else {
			st.iterating = true
			defer func() { st.iterating = false }()
		}

		rev := st.world.revision
		for _, arch := range st.matched {
			n := arch.Len()
			if n == 0 {
				continue
			}
			for i, id := range st.ids {
				cols[i] = arch.Column(arch.ColumnIndex(id))
			}
			for row := range n {
				for i, c := range cols {
					buf[i] = c.PtrAny(row)
				}
				e := entityFromStorage(arch.Entity(row))
				if !yield(e, buf) {
					return
				}
				if st.world.revision != rev {
					panicQueryInvalidated()
				}
			}
		}
	}
}

// QueryCursor iterates a [Query] one entity at a time, for callers that
// cannot use a range loop over [Query.Each], such as an interpreter that
// runs one loop step per instruction. Get one with [Query.Cursor].
//
// It is a small value: copy it freely, but each copy advances on its own.
// Any number of cursors over the same or different queries may be active at
// once. The zero QueryCursor is exhausted: Next reports false.
type QueryCursor struct {
	st   *queryState
	arch int    // index in st.matched of the current archetype
	row  int    // current row in that archetype; -1 before the first Next
	rev  uint64 // world revision when the cursor last moved
}

// Cursor returns a cursor positioned before the first entity matching q.
// Like Each, it first takes in the archetypes created since the last scan.
// It does not allocate once the match cache is up to date.
//
// Panics with "ecs: not bound to a world" if q is the zero Query.
func (q Query) Cursor() QueryCursor {
	st := q.state
	if st == nil {
		panicNotBound()
	}
	st.scan()
	return QueryCursor{st: st, row: -1, rev: st.world.revision}
}

// Next advances to the next matching entity and reports whether there is
// one. Entities come in the same order as from [Query.Each]. Archetypes
// created after Cursor are not visited.
//
// Replacing a component's value, or writing through a pointer from Comp,
// is safe between calls. A structural change (NewEntity, DeleteEntity, or
// SetComp/RemoveComp that adds or removes a component) since the previous
// call makes Next panic with "ecs: query invalidated by world mutation";
// stopping without calling Next again is always safe.
func (c *QueryCursor) Next() bool {
	st := c.st
	if st == nil {
		return false
	}
	if st.world.revision != c.rev {
		panicQueryInvalidated()
	}
	c.row++
	for c.arch < len(st.matched) {
		if c.row < st.matched[c.arch].Len() {
			return true
		}
		c.arch++
		c.row = 0
	}
	c.st = nil // exhausted: later calls report false without a check
	return false
}

// Entity returns the current entity. It panics with an index error unless
// the last Next reported true.
func (c *QueryCursor) Entity() Entity {
	return entityFromStorage(c.st.matched[c.arch].Entity(c.row))
}

// Comp returns a pointer to the current entity's i-th component, in the
// order the Query was built with, boxed in an any (*T for a component T).
// It does not allocate. The pointer is valid until the next structural
// change, like the pointers Each yields. It panics with an index error
// unless the last Next reported true and 0 <= i < the number of components.
func (c *QueryCursor) Comp(i int) any {
	arch := c.st.matched[c.arch]
	return arch.Column(arch.ColumnIndex(c.st.ids[i])).PtrAny(c.row)
}

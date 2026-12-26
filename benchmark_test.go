package ecs_test

import (
	"fmt"
	"testing"

	"github.com/weakpixel/ecs"
)

// benchSink keeps the compiler from dropping the lookups under measurement.
var (
	benchSinkPtr  *genComp1
	benchSinkBool bool
)

// BenchmarkLookup compares one-component lookups by entity: the generic
// functions resolve the component type on every call (a registry lookup
// keyed by reflect.Type), a view resolved it at construction. The entity
// has the component, so every variant takes the same path through storage.
func BenchmarkLookup(b *testing.B) {
	w := ecs.NewWorld()
	v := ecs.NewView1[genComp1](w)
	e := v.NewEntity(genComp1{V: 1})

	b.Run("GetCompOrNil", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchSinkPtr = ecs.GetCompOrNil[genComp1](w, e)
		}
	})
	b.Run("HasComp", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchSinkBool = ecs.HasComp[genComp1](w, e)
		}
	})
	b.Run("View1.Get", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchSinkPtr = v.Get(e)
		}
	})
	b.Run("View1.GetOrNil", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchSinkPtr = v.GetOrNil(e)
		}
	})
	b.Run("View1.Has", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchSinkBool = v.Has(e)
		}
	})
}

// BenchmarkView2Each runs a small movement loop over 10,000 entities, stored
// in one archetype or spread evenly over 64. One op is one pass over all of
// them. The loop body is tiny on purpose, so the cost of Each itself shows.
func BenchmarkView2Each(b *testing.B) {
	const entities = 10_000
	for _, archetypes := range []int{1, 64} {
		b.Run(fmt.Sprintf("archetypes=%d", archetypes), func(b *testing.B) {
			w := ecs.NewWorld()
			v := ecs.NewView2[genComp1, genComp2](w)
			for i := range entities {
				addTags(w, v.NewEntity(genComp1{}, genComp2{V: 1}), i%archetypes)
			}
			b.ReportAllocs()
			for b.Loop() {
				for _, c := range v.Each() {
					c.Comp1.V += c.Comp2.V
				}
			}
		})
	}
}

// addTags adds one component for each of the low six bits set in tags, so the
// 64 values of tags lead to 64 archetypes.
func addTags(w *ecs.World, e ecs.Entity, tags int) {
	if tags&1 != 0 {
		ecs.SetComp(w, e, genComp3{})
	}
	if tags&2 != 0 {
		ecs.SetComp(w, e, genComp4{})
	}
	if tags&4 != 0 {
		ecs.SetComp(w, e, genComp5{})
	}
	if tags&8 != 0 {
		ecs.SetComp(w, e, genComp6{})
	}
	if tags&16 != 0 {
		ecs.SetComp(w, e, genComp7{})
	}
	if tags&32 != 0 {
		ecs.SetComp(w, e, genComp8{})
	}
}

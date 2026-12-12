// Package vectorbridge adapts the existing validated embedding providers to
// the new Core VectorEmbedder Port without importing legacy types into Core.
package vectorbridge

import (
	"context"
	"errors"
	"fmt"

	"hippora/internal/core/ports"
	legacy "hippora/internal/storage"
)

type legacyEmbedder interface {
	ID() string
	Embed(context.Context,string) (legacy.Vector,error)
	MarshalVector(legacy.Vector) ([]byte,error)
	UnmarshalVector([]byte) (legacy.Vector,error)
}

type Bridge struct { provider legacyEmbedder }

type vectorValue struct {
	modelID string
	value legacy.Vector
}

func New(provider legacyEmbedder)(*Bridge,error) {
	if provider==nil { return nil,errors.New("legacy embedding provider is required") }
	if provider.ID()=="" { return nil,errors.New("legacy embedding provider ID is required") }
	return &Bridge{provider:provider},nil
}

func (b *Bridge) ID()string {
	if b==nil || b.provider==nil { return "" }
	return b.provider.ID()
}

func (b *Bridge) Embed(ctx context.Context,input string)(ports.Vector,error) {
	if b==nil || b.provider==nil { return nil,errors.New("Vector provider bridge is not configured") }
	vector,err:=b.provider.Embed(ctx,input)
	if err!=nil { return nil,fmt.Errorf("legacy embedding provider %q: %w",b.ID(),err) }
	if vector==nil { return nil,fmt.Errorf("legacy embedding provider %q returned nil",b.ID()) }
	return vectorValue{modelID:b.ID(),value:vector},nil
}

func (b *Bridge) MarshalVector(vector ports.Vector)([]byte,error) {
	if b==nil || b.provider==nil { return nil,errors.New("Vector provider bridge is not configured") }
	wrapped,ok:=vector.(vectorValue)
	if !ok || wrapped.modelID!=b.ID() || wrapped.value==nil {
		return nil,fmt.Errorf("vector does not belong to embedding model %q",b.ID())
	}
	return b.provider.MarshalVector(wrapped.value)
}

func (b *Bridge) UnmarshalVector(payload []byte)(ports.Vector,error) {
	if b==nil || b.provider==nil { return nil,errors.New("Vector provider bridge is not configured") }
	vector,err:=b.provider.UnmarshalVector(payload)
	if err!=nil { return nil,fmt.Errorf("decode embedding model %q vector: %w",b.ID(),err) }
	if vector==nil { return nil,errors.New("legacy embedding provider decoded a nil vector") }
	return vectorValue{modelID:b.ID(),value:vector},nil
}

func (v vectorValue) Similarity(other ports.Vector)float64 {
	converted,ok:=other.(vectorValue)
	if !ok || v.modelID!=converted.modelID || v.value==nil || converted.value==nil { return 0 }
	return v.value.Similarity(converted.value)
}

func (v vectorValue) Dimension()int {
	if v.value==nil { return 0 }
	if dimensional,ok:=v.value.(legacy.DimensionalVector);ok { return dimensional.Dimension() }
	return 0
}

// Float32Values forwards the optional dense coordinate view when supported.
func (v vectorValue) Float32Values() []float32 {
	if v.value==nil { return nil }
	dense,ok:=v.value.(interface{ Float32Values() []float32 })
	if !ok { return nil }
	return append([]float32(nil),dense.Float32Values()...)
}

var _ ports.VectorEmbedder = (*Bridge)(nil)
var _ ports.Vector = vectorValue{}

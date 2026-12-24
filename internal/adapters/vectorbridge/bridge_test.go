package vectorbridge

import (
	"context"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/core/ports"
)

func TestBridgeAdaptsLegacyLexicalEmbedderAndCodec(t *testing.T) {
	legacy:=lexvec.NewEmbedder()
	bridge,err:=New(legacy)
	if err!=nil { t.Fatalf("create embedding bridge: %v",err) }
	left,err:=bridge.Embed(context.Background(),"Hippora cognitive memory retrieval")
	if err!=nil { t.Fatalf("embed query: %v",err) }
	right,err:=bridge.Embed(context.Background(),"cognitive memory retrieval engine")
	if err!=nil { t.Fatalf("embed candidate: %v",err) }
	if left.Similarity(right)<=0 { t.Fatal("expected overlapping lexical vectors to have positive similarity") }

	payload,err:=bridge.MarshalVector(left)
	if err!=nil { t.Fatalf("marshal vector: %v",err) }
	roundTrip,err:=bridge.UnmarshalVector(payload)
	if err!=nil { t.Fatalf("unmarshal vector: %v",err) }
	if got:=left.Similarity(roundTrip);got<0.999999 {
		t.Fatalf("round-trip similarity = %f, want approximately 1",got)
	}
	if dimensional,ok:=roundTrip.(ports.DimensionalVector);!ok || dimensional.Dimension()<=0 {
		t.Fatal("wrapped lexical vector should retain its dimensional capability")
	}
}

type differentModelEmbedder struct {
	*lexvec.Embedder
	modelID string
}
func (e differentModelEmbedder) ID() string { return e.modelID }

func TestBridgeRejectsVectorsFromAnotherModelNamespace(t *testing.T) {
	first,_:=New(lexvec.NewEmbedder())
	second,_:=New(differentModelEmbedder{Embedder:lexvec.NewEmbedder(),modelID:"different-embedding-model"})
	vector,err:=first.Embed(context.Background(),"same model text")
	if err!=nil { t.Fatal(err) }
	if _,err:=second.MarshalVector(vector);err==nil {
		t.Fatal("another provider bridge must not serialize a foreign wrapped vector")
	}
}

func TestBridgeRejectsNilProvider(t *testing.T) {
	if _,err:=New(nil);err==nil { t.Fatal("nil legacy provider should fail") }
}

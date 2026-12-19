// Package llmadjudicator adapts the repository's Flowrig-compatible LLM
// client to the provider-neutral consolidation adjudication contract.
package llmadjudicator

import (
	"context"
	"errors"

	llmclient "hippora/internal/adapters/llm"
)

type LLMProvider struct { client *llmclient.Client }

func NewLLMProvider(client *llmclient.Client) (*LLMProvider,error) {
	if client==nil { return nil,errors.New("LLM client is required") }
	return &LLMProvider{client:client},nil
}

func (p *LLMProvider) Complete(ctx context.Context, system string, messages []Message, maxTokens int) (*Completion,error) {
	if p==nil || p.client==nil { return nil,errors.New("LLM provider is not configured") }
	input:=make([]llmclient.Message,0,len(messages))
	for _,message:=range messages { input=append(input,llmclient.Message{Role:message.Role,Content:message.Content}) }
	result,err:=p.client.CompleteNoThinking(ctx,system,input,maxTokens)
	if err!=nil { return nil,err }
	if result==nil { return nil,nil }
	return &Completion{Text:result.Text},nil
}

var _ Provider = (*LLMProvider)(nil)

package application

import (
	"context"
	"errors"
	"time"

	"seanime/internal/modules/subtranslate/domain"
)

// LLM is the language model, a separate service with the GPU that speaks the OpenAI API
// (llama-server behind llama-swap). infrastructure/llm implements it; tests use a fake.
type LLM interface {
	// TranslateBatch sends one batch with a JSON schema that pins the ids and their count.
	TranslateBatch(ctx context.Context, req BatchRequest) (BatchReply, error)
	// TranslateLine sends one line as plain text (models that don't do JSON, and the last
	// rungs of the retry ladder).
	TranslateLine(ctx context.Context, req LineRequest) (LineReply, error)
	// Models lists the models the server announces (/v1/models).
	Models(ctx context.Context) ([]string, error)
	// Warm asks the server to load a model (a one-token request), so the first chunk of an
	// episode doesn't wait for the load.
	Warm(ctx context.Context, model string) error
}

// ErrLLMUnavailable wraps the errors of a server that doesn't answer (connection refused,
// timeout): the jobs wait, nothing falls back.
var ErrLLMUnavailable = errors.New("the translation server is not available")

// ErrModelFailed wraps a server that answers but whose model couldn't run the request: llama-swap
// answers 502 (with its start error) when llama-server failed to start or its health check (out
// of GPU memory, a wrong path or flag). The jobs wait, nothing falls back, and the settings page
// says so.
var ErrModelFailed = errors.New("the translation model couldn't start")

// MsgModelFailed is what the settings page shows for ErrModelFailed.
const MsgModelFailed = "the translation model couldn't start (check its memory and settings)"

// MsgUnavailable is what the settings page shows when the server doesn't answer.
const MsgUnavailable = "the translation server does not answer"

// ContextPair is a source line before the batch and its translation (empty when it is not
// translated yet: a parallel slot gets only the source).
type ContextPair struct {
	Src string
	Tgt string
}

// BatchLine is a line of a batch: its id, the speaker, its duration and the text with
// placeholders.
type BatchLine struct {
	ID   int
	Who  string
	Sec  float64
	Text string
}

// BatchRequest is one request to the model.
type BatchRequest struct {
	Model         string
	System        string
	RequestID     string
	Source        string
	Target        string
	ContextBefore []ContextPair
	Lines         []BatchLine
	ContextAfter  []string
	// RetryNote tells the model what was wrong with its previous answer (issue codes, no
	// text).
	RetryNote   string
	Temperature float64
	TopP        float64
	Seed        int
	MaxTokens   int
	NoThink     bool
	// Proposals allows the optional "g" field (glossary proposals, at most 3).
	Proposals bool
}

// Usage is what a request cost.
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	PromptMS         float64
	PredictedMS      float64
	Wall             time.Duration
}

// BatchReply is the model's answer: id → text with placeholders.
type BatchReply struct {
	RequestID string
	Texts     map[int]string
	Proposals []domain.GlossaryProposal
	Usage     Usage
}

// LineRequest is one plain-text line request.
type LineRequest struct {
	Model       string
	Prompt      string
	RawPrompt   string // already in the model's turn format (llama-server /completion)
	Temperature float64
	TopP        float64
	Seed        int
	MaxTokens   int
	NoThink     bool
}

// LineReply is the answer of a line request.
type LineReply struct {
	Text  string
	Usage Usage
}

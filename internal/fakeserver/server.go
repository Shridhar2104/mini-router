// Package fakeserver simulates an LLM model-serving pod with a prefix KV cache.
// See docs/stages/00-fake-model-server.md for the spec.
package fakeserver

import (
	"net/http"
	"time"
)

// Config controls how the fake pod behaves.
type Config struct {
	// Name identifies the pod in responses, e.g. "pod-a".
	Name string
	// BlockSize is the number of prompt characters per cache block.
	BlockSize int
	// PerBlockCost is the simulated compute time for one uncached block.
	PerBlockCost time.Duration
}

// CompletionRequest is the body of POST /v1/completions.
type CompletionRequest struct {
	Model     string `json:"model"`
	Prompt    string `json:"prompt"`
	MaxTokens int    `json:"max_tokens"`
}

// CompletionResponse is the body returned by POST /v1/completions.
type CompletionResponse struct {
	Pod          string `json:"pod"`
	PromptBlocks int    `json:"prompt_blocks"`
	CachedBlocks int    `json:"cached_blocks"`
	Text         string `json:"text"`
}

// Server is a fake model-serving pod. It implements http.Handler.
type Server struct {
	cfg Config
	// TODO: add the cache, its lock, the running counter, and the router (mux).
}

// New returns a Server ready to serve requests.
func New(cfg Config) *Server {
	// TODO: build the mux and register the two routes.
	return &Server{cfg: cfg}
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// TODO: delegate to the mux.
	http.Error(w, "not implemented", http.StatusNotImplemented)
}

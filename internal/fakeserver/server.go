// Package fakeserver simulates an LLM model-serving pod with a prefix KV cache.
// See docs/stages/00-fake-model-server.md for the spec.
package fakeserver

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/http"
	"sync"
	"sync/atomic"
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
	mux *http.ServeMux // the router

	// mu guards cache. Many requests run at the same time, each in its own
	// goroutine; without a lock, two of them writing the map at once crash.
	mu    sync.Mutex
	cache map[uint64]struct{} // set of block keys; struct{} takes no memory

	// running counts requests in progress. atomic.Int64 is safe to change
	// from many goroutines without a lock.
	running atomic.Int64
}

// New returns a Server ready to serve requests.
func New(cfg Config) *Server {
	s := &Server{
		cfg:   cfg,
		mux:   http.NewServeMux(),
		cache: make(map[uint64]struct{}),
	}

	s.mux.HandleFunc("POST /v1/completions", s.handleCompletions)
	s.mux.HandleFunc("GET /metrics", s.handleMetrics)

	return s
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleCompletions(w http.ResponseWriter, r *http.Request) {
	// Step 2: read and validate the request.
	var req CompletionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if req.Prompt == "" {
		http.Error(w, "prompt is required", http.StatusBadRequest)
		return
	}

	// Step 5: this request is now running. defer runs the decrement when the
	// function returns, however it returns.
	s.running.Add(1)
	defer s.running.Add(-1)

	// Step 3: look up the prompt's blocks in the cache.
	keys := s.blockKeys(req.Prompt)
	cached := s.lookup(keys)

	// Step 4: pretend to compute the blocks that were not cached. The lock is
	// not held here, so other requests are not blocked while this one waits.
	uncached := len(keys) - cached
	time.Sleep(time.Duration(uncached) * s.cfg.PerBlockCost)

	// The blocks exist only once they are computed, so store them afterwards.
	s.store(keys)

	resp := CompletionResponse{
		Pod:          s.cfg.Name,
		PromptBlocks: len(keys),
		CachedBlocks: cached,
		Text:         "fake completion from " + s.cfg.Name,
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// blockKeys returns one key per full block of the prompt. Key i is the hash
// of the prompt from the start through the end of block i, so two prompts
// share a key only when everything before it matches too.
func (s *Server) blockKeys(prompt string) []uint64 {
	n := len(prompt) / s.cfg.BlockSize // integer division drops the partial block
	keys := make([]uint64, n)
	for i := range n {
		end := (i + 1) * s.cfg.BlockSize
		h := fnv.New64a()
		h.Write([]byte(prompt[:end]))
		keys[i] = h.Sum64()
	}
	return keys
}

// lookup returns how many leading keys are already in the cache.
func (s *Server) lookup(keys []uint64) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	cached := 0
	for _, k := range keys {
		if _, ok := s.cache[k]; !ok {
			break // first miss: the rest of the prefix cannot be reused
		}
		cached++
	}
	return cached
}

// store adds keys to the cache.
func (s *Server) store(keys []uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, k := range keys {
		s.cache[k] = struct{}{}
	}
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cachedBlocks := len(s.cache)
	s.mu.Unlock()

	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	fmt.Fprintf(w, "vllm:num_requests_running %d\n", s.running.Load())
	fmt.Fprintf(w, "vllm:num_cached_blocks %d\n", cachedBlocks)
}

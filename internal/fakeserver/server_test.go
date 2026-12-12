package fakeserver

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func newTestServer(perBlock time.Duration) *Server {
	return New(Config{Name: "pod-a", BlockSize: 4, PerBlockCost: perBlock})
}

func complete(t *testing.T, s *Server, prompt string) CompletionResponse {
	t.Helper()
	body, _ := json.Marshal(CompletionRequest{Model: "fake-model", Prompt: prompt})
	req := httptest.NewRequest(http.MethodPost, "/v1/completions", strings.NewReader(string(body)))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /v1/completions %q: status %d, body %q", prompt, rec.Code, rec.Body.String())
	}
	var resp CompletionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return resp
}

// metric returns the value of a metric from GET /metrics, failing if absent.
func metric(t *testing.T, s *Server, name string) float64 {
	t.Helper()
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics: status %d", rec.Code)
	}
	sc := bufio.NewScanner(rec.Body)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && fields[0] == name {
			v, err := strconv.ParseFloat(fields[1], 64)
			if err != nil {
				t.Fatalf("metric %s: bad value %q", name, fields[1])
			}
			return v
		}
	}
	t.Fatalf("metric %s not found in /metrics output", name)
	return 0
}

func TestCompletionsResponse(t *testing.T) {
	s := newTestServer(0)
	body := `{"model":"fake-model","prompt":"hello world"}`
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/completions", strings.NewReader(body)))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var resp CompletionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Pod != "pod-a" {
		t.Errorf("pod = %q, want pod-a", resp.Pod)
	}
	if resp.Text == "" {
		t.Error("text is empty")
	}
}

func TestCompletionsErrors(t *testing.T) {
	tests := []struct {
		name   string
		method string
		body   string
		want   int
	}{
		{name: "wrong_method", method: http.MethodGet, body: "", want: http.StatusMethodNotAllowed},
		{name: "invalid_json", method: http.MethodPost, body: "{not json", want: http.StatusBadRequest},
		{name: "empty_prompt", method: http.MethodPost, body: `{"prompt":""}`, want: http.StatusBadRequest},
		{name: "missing_prompt", method: http.MethodPost, body: `{"model":"fake-model"}`, want: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestServer(0)
			rec := httptest.NewRecorder()
			s.ServeHTTP(rec, httptest.NewRequest(tt.method, "/v1/completions", strings.NewReader(tt.body)))
			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
		})
	}
}

// The steps run in order against one server, so each depends on the cache
// state the previous steps left behind. BlockSize is 4.
func TestCompletionsPrefixCache(t *testing.T) {
	s := newTestServer(0)
	steps := []struct {
		prompt     string
		wantBlocks int
		wantCached int
	}{
		{prompt: "aaaabbbbcc", wantBlocks: 2, wantCached: 0},   // "cc" is a partial block
		{prompt: "aaaabbbbcc", wantBlocks: 2, wantCached: 2},   // exact repeat
		{prompt: "aaaabbbbdddd", wantBlocks: 3, wantCached: 2}, // shares two leading blocks
		{prompt: "aaaaXbbbdddd", wantBlocks: 3, wantCached: 1}, // diverges in block 2
		{prompt: "zzzzbbbb", wantBlocks: 2, wantCached: 0},     // "bbbb" matches text but not prefix
		{prompt: "abc", wantBlocks: 0, wantCached: 0},          // shorter than one block
	}
	for i, st := range steps {
		got := complete(t, s, st.prompt)
		if got.PromptBlocks != st.wantBlocks || got.CachedBlocks != st.wantCached {
			t.Errorf("step %d %q: prompt_blocks=%d cached_blocks=%d, want %d and %d",
				i, st.prompt, got.PromptBlocks, got.CachedBlocks, st.wantBlocks, st.wantCached)
		}
	}
}

func TestMetricsCachedBlocks(t *testing.T) {
	s := newTestServer(0)
	if got := metric(t, s, "vllm:num_cached_blocks"); got != 0 {
		t.Errorf("before any request: num_cached_blocks = %v, want 0", got)
	}
	complete(t, s, "aaaabbbbcccc")
	complete(t, s, "aaaabbbbcccc") // a repeat adds nothing new
	if got := metric(t, s, "vllm:num_cached_blocks"); got != 3 {
		t.Errorf("num_cached_blocks = %v, want 3", got)
	}
	if got := metric(t, s, "vllm:num_requests_running"); got != 0 {
		t.Errorf("num_requests_running = %v, want 0 when idle", got)
	}
}

// synctest runs the test with a fake clock: time.Sleep inside the server
// returns as soon as every goroutine is blocked, and time.Since reports the
// simulated duration.
func TestComputeTimeSkipsCachedBlocks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newTestServer(time.Second)

		start := time.Now()
		complete(t, s, "aaaabbbbcccc")
		if got := time.Since(start); got != 3*time.Second {
			t.Errorf("cold request took %v, want 3s (3 uncached blocks)", got)
		}

		start = time.Now()
		complete(t, s, "aaaabbbbdddd")
		if got := time.Since(start); got != time.Second {
			t.Errorf("partly cached request took %v, want 1s (1 uncached block)", got)
		}
	})
}

func TestMetricsRunningDuringRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newTestServer(time.Second)

		done := make(chan struct{}, 2)
		for range 2 {
			go func() {
				rec := httptest.NewRecorder()
				body := `{"prompt":"aaaabbbb"}`
				s.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/completions", strings.NewReader(body)))
				done <- struct{}{}
			}()
		}
		synctest.Wait() // both requests are now sleeping inside the server

		if got := metric(t, s, "vllm:num_requests_running"); got != 2 {
			t.Errorf("during requests: num_requests_running = %v, want 2", got)
		}
		<-done
		<-done
		if got := metric(t, s, "vllm:num_requests_running"); got != 0 {
			t.Errorf("after requests: num_requests_running = %v, want 0", got)
		}
	})
}

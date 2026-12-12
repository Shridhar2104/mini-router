# Stage 0: Fake model server

## Why

A router needs pods to route to. Real vLLM pods need GPUs, so this stage
builds a fake one that behaves like a real pod in the ways a router cares
about:

- Processing a prompt takes time proportional to its length.
- A pod remembers prompt prefixes it has already processed (its KV cache),
  and reuses them, so a repeated prefix is cheaper the second time.
- It reports how busy it is on `/metrics`.

In llm-d-router, tests use `llm-d-inference-sim` for the same purpose.

## What to build

Implement `internal/fakeserver/server.go`. `cmd/fakeserver/main.go` is
already wired up.

### `POST /v1/completions`

Request body:

```json
{"model": "fake-model", "prompt": "some text", "max_tokens": 16}
```

Response body (`200`, `Content-Type: application/json`):

```json
{
  "pod": "pod-a",
  "prompt_blocks": 3,
  "cached_blocks": 2,
  "text": "fake completion from pod-a"
}
```

Errors:

- Any method other than POST: `405`.
- Body is not valid JSON, or `prompt` is empty: `400`.

### The KV cache

1. Split the prompt into blocks of `Config.BlockSize` characters. Only full
   blocks count; a trailing partial block is never cached.
   `prompt_blocks` is the number of full blocks.
2. A block's key is the hash of the prompt text **from the start up to the
   end of that block**. Two prompts share block 2 only if their first three
   blocks are identical. This is how real prefix caches work: KV values for a
   token depend on every token before it.
3. `cached_blocks` is the number of **leading** blocks already in the cache.
   Stop counting at the first miss.
4. Simulate compute: sleep `(prompt_blocks - cached_blocks) * Config.PerBlockCost`.
5. Store every full block of this prompt in the cache.

### `GET /metrics`

Prometheus text format, using names real vLLM pods expose:

```
vllm:num_requests_running 1
vllm:num_cached_blocks 42
```

- `vllm:num_requests_running`: completions in progress right now.
- `vllm:num_cached_blocks`: number of blocks in the cache.

### Concurrency

Many requests arrive at once. Shared state (the cache and the running count)
must be safe under concurrent access. `go test -race ./...` must pass.

## Done when

```
go test -race ./internal/fakeserver/
```

passes, and you can run three pods and see the cache work:

```
go run ./cmd/fakeserver -port 8001 -name pod-a
curl -s -X POST localhost:8001/v1/completions -d "{\"prompt\":\"...a long prompt...\"}"
curl -s localhost:8001/metrics
```

Send the same long prompt twice: the second response shows `cached_blocks`
equal to `prompt_blocks` and returns faster.

## Hints (read only if stuck)

- `crypto/sha256` or `hash/fnv` for block keys; a `map[uint64]struct{}` or
  `map[string]struct{}` for the cache.
- `sync.Mutex` for the cache; `sync/atomic` for the running counter.
- Do not hold the mutex while sleeping.
- `http.NewServeMux()` with patterns like `"POST /v1/completions"` handles the
  405 for you.

## Stretch goals

- Cap the cache at `N` blocks and evict the least recently used block.
- Add `vllm:num_requests_waiting` with a limit on concurrent requests.
- Make output length (`max_tokens`) add decode time.

# mini-router

A small LLM inference router written in Go, built step by step to learn how
[llm-d-router](https://github.com/llm-d/llm-d-router) works. Each stage is a
working program; each one maps to a real component of llm-d-router.

## Stages

| # | Stage | llm-d-router counterpart | Status |
|---|---|---|---|
| 0 | [Fake model server](docs/stages/00-fake-model-server.md) | `llm-d-inference-sim` | in progress |
| 1 | Round-robin proxy + load generator | Envoy without an EPP | |
| 2 | `Picker` interface | `pkg/epp/scheduling` | |
| 3 | Metrics scraping data layer, least-queue picker | `pkg/epp/datalayer`, `pkg/epp/datastore` | |
| 4 | Plugin framework: filters, scorers, weights, YAML config | `pkg/epp/framework` | |
| 5 | Prefix-cache-aware scorer | `scheduling/scorer`, `pkg/kvcache` | |
| 6 | Flow control: priority queues and load shedding | `pkg/epp/flowcontrol` | |
| 7 | Real Envoy + gRPC ext-proc | `pkg/epp/handlers`, `pkg/epp/server` | |
| 8 | Kubernetes pod discovery on kind | `pkg/epp/controller` | |
| 9 | Prefill/decode disaggregation sidecar | `pkg/sidecar` | |

## Layout

```
cmd/<binary>/main.go     entry points (flags, wiring only)
internal/<component>/    the logic, with tests next to it
docs/stages/             the spec for each stage
```

## Working on a stage

```
go test ./...            # run all tests; a stage is done when its tests pass
go test -race ./...      # also check for data races
go vet ./...
```

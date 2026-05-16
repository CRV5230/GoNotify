# Capacity Profile - v0.9.0

- date: 2026-05-16
- scope: repo-native deterministic pressure/fault baseline
- toolchain: Go test/benchmark only; no external pressure tool

## Local benchmark evidence

Command:

```bash
make pressure
```

Observed output in this environment:

```text
goos: linux
goarch: amd64
pkg: gonotify/tests/pressure
cpu: Intel(R) Core(TM) i7-14700K
BenchmarkBatchCreatePressureBaseline-16             100      72840 ns/op      65318 B/op      669 allocs/op
PASS
```

## Covered pressure/fault drills

| Drill | Signal |
| --- | --- |
| Batch create pressure | 120 item batch creates all accepted items with stable per-item result |
| Duplicate storm | 64 concurrent creates with one `dedupe_key` produce one durable task |
| Hot target | local guard returns `ErrBackpressure` on repeated same-target pressure |
| Redis unavailable | Redis connection failure does not block durable create |
| Redis state loss | Fresh guard still returns existing durable task via MySQL/memory dedupe truth |
| Worker restart recovery | stale processing delivery is recovered to pending |
| MySQL readiness | readiness flips failed -> ok as dependency state changes |

## Capacity interpretation

This is not a production throughput claim. It is a deterministic baseline showing that key high-pressure and fault contracts are executable inside the repository:

- ingress remains bounded under configured hot-target pressure;
- duplicate storms preserve durable uniqueness;
- Redis remains an acceleration layer, not the source of business truth;
- stale worker claims are recoverable;
- readiness reflects dependency failure and recovery.

## How to refresh

```bash
make pressure
make race
make verify
```

Record new numbers in release evidence when hardware, Go version, or pressure suite changes materially.

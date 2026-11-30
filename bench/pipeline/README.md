# ETL pipeline benchmark

Reproducible benchmark harness for the Pipeline platform (issue
[#29](https://github.com/maousan/go-datax/issues/29), spec
[#14](https://github.com/maousan/go-datax/issues/14)).

It measures the same 12-column deterministic dataset used by the DataX
reference baseline and reports **rows/s**, **peak worker RSS**, **CPU** and
**failure-to-rerun recovery** for targets A, B and C. The targets come from
[#12](https://github.com/maousan/go-datax/issues/12) and are design goals, not
external commitments.

The harness only adds files under `bench/pipeline/`; it does not change
production code or behaviour.

## Scenarios

| ID | Target | Path | Rows | Transforms |
|---|---|---|---:|---|
| `a10k` | A small/frequent | CSV → CSV | 10,000 | 0 |
| `a100k` | A small/frequent | CSV → CSV | 100,000 | 0 |
| `b` | B bulk | MySQL → PostgreSQL, `splitPk=id` | 1,000,000 | 0 |
| `c0` | C reference | CSV → SQLite | 1,000,000 | 0 |
| `c` | C transform-heavy | CSV → SQLite | 1,000,000 | 5 |

A uses a CSV sink because target A is about short end-to-end latency; SQLite's
single-writer transaction cost would measure the connector, not the pipeline
startup/transfer path. C uses the same SQLite sink for both `c0` and `c`, so
the transform overhead comparison stays sink-relative.

The five C steps are `filter` (regex), `project` (`substr`, `replace`, digest),
`cast`, and two `rename` steps that restore the original schema. The output
schema therefore matches `c0` exactly.

B is skipped with an explicit gap when `BENCH_MYSQL_JDBC` or
`BENCH_POSTGRES_JDBC` is unset or the database is unreachable. The optional
Docker setup is described below. The 10M-row sustained-load part of target B
is not covered by this harness and is recorded as a gap.

### Scope and gaps

- A uses CSV→CSV; the DataX baseline has no CSV-sink scenario, so there is no
  direct DataX number for A.
- C measures five transforms against a SQLite sink. SQLite is single-writer;
  if it caps throughput, the DB-sink C target cannot be validated until B's
  databases are available.
- B/10M is not implemented. B is skipped entirely without DSNs.
- Targets are design goals from #12 and are not external commitments.

## Dataset and hardware

Rows are a pure function of the row number, so every machine generates the
same CSV bytes:

```
id,name,email,age,score,status,city,payload,created_at,updated_at,flag,note
1,user_00000001,user00000001@example.com,19,0.01,inactive,Shanghai,payload-0000000001-xxxx...,2025-01-01 00:00:01,2025-01-01 00:00:07,1,note-1
```

- 12 columns; `note` is `\N` every seventh row (SQL `NULL` / CSV null format).
- 1,000,000 rows: 172,837,467 bytes generated.
- 100,000 rows: 17,183,757 bytes; 10,000 rows: 1,708,384 bytes.
- Files live in `bench/pipeline/data/` (gitignored).
- The report records the host CPU, RAM, OS, Go version and commit. The
  reference run used an Intel i5-9600KF (6 cores), 48 GiB RAM, Windows 11 and
  Go 1.26 (the module minimum is Go 1.25), matching the DataX baseline
  machine.

## Commands

Run from the repository root:

```bash
# A + C locally; B is skipped and recorded as a gap.
go run ./bench/pipeline

# Only target A, or A/C with 3 measured runs and no recovery.
go run ./bench/pipeline -scenarios a
go run ./bench/pipeline -scenarios a,c -warmup 1 -runs 3 -recovery=false

# Regenerate deterministic datasets, or only generate them.
go run ./bench/pipeline -regenerate
go run ./bench/pipeline -generate-only -scenarios a,c
```

Optional target B databases (Docker daemon required):

```bash
bash bench/pipeline/setup-db.sh
export BENCH_MYSQL_JDBC='jdbc:mysql://127.0.0.1:23306/datax_bench'
export BENCH_MYSQL_USER=root
export BENCH_MYSQL_PASSWORD=benchpass
export BENCH_POSTGRES_JDBC='jdbc:postgresql://127.0.0.1:25432/datax_bench'
export BENCH_POSTGRES_USER=postgres
export BENCH_POSTGRES_PASSWORD=benchpass
go run ./bench/pipeline -scenarios b

bash bench/pipeline/teardown-db.sh
```

`setup-db.sh` creates only `go-datax-etl-bench-mysql` and
`go-datax-etl-bench-pg` on ports 23306/25432, loads the 1M-row CSV into
`bench_source`, and creates `bench_dest` in PostgreSQL. It never touches a
default MySQL/PostgreSQL port or an existing container. Each database gets
4 GiB and 6 CPUs, matching the DataX baseline container settings; B's numbers
are only comparable when those limits are unchanged.

## What a run measures

The harness starts a real `etl-worker` as an external process and an
`etl-server` in-process (HTTP through `httptest`). It creates DataSources,
Sources/Sinks and a Pipeline through the public API, publishes a version, and
starts runs through the same API a user would use.

Each scenario runs one warm-up (recorded, excluded from statistics) and three
measured runs by default.

- **Wall clock**: from `POST /pipelines/{id}/runs` until the run reaches a
  terminal status, including HTTP, queueing and worker dispatch.
- **Run duration**: `PipelineRun.finishedAt - startedAt`.
- **rows/s**: `writeRecords / wall-clock seconds`; the headline number.
- **Peak worker RSS**: working set sampled every 10 ms during the run. A
  long-lived worker has no per-run OS high-water mark, so sampling is required.
  Server RSS is reported separately and includes the benchmark process.
- **CPU**: OS process CPU time for `etl-worker` before and after the run.
  `transform CPU share` is `(c.cpu - c0.cpu) / c.cpu`.
- **Recovery**: temporarily disables the source (rename CSV file or
  `bench_source`), waits for a failed run, restores the source, starts a rerun,
  and measures from failure detection to rerun success. The restore step and
  the full rerun are included; the JSON also records the rerun wall time and
  the derived recovery overhead.
- **Verification**: every measured run counts destination rows and fails the
  scenario if the count differs from the input row count.
- **Startup**: `etl-worker` from process start to its `listening on` line. A
  freshly built binary gets one untimed launch first so Windows image scanning
  is not reported as runtime startup.

Raw results are written to `bench/pipeline/results/raw/<file>.json` and `.csv`.

## Reference results

The committed run is
[`results/2026-11-30-pipeline.md`](results/2026-11-30-pipeline.md), with raw
records in [`results/raw/2026-11-30.json`](results/raw/2026-11-30.json) and
`.csv`.

- A 10k/100k: all targets pass (0.059 s / 0.409 s, 244,591 rows/s at 100k,
  19–20 MiB worker RSS, 81 ms startup).
- B: gap, no MySQL/PostgreSQL DSN on the reference machine. The DataX baseline
  for MySQL → PostgreSQL is 21,347 rows/s at 180.3 MB.
- C: transform regression 6.1% and CPU share 8.6% pass; 13,118 rows/s on
  SQLite misses the 25k target. A DB-sink C run is blocked by B's gap.

The DataX reference baseline is
[`bench/results/2026-11-24-baseline.md`](https://github.com/maousan/go-datax/blob/bench/perf-baseline/bench/results/2026-11-24-baseline.md).

## Modules

```
bench/pipeline/
  main.go            orchestration, flags, scenarios
  harness.go         etl-server + external etl-worker + HTTP API client
  scenario.go        file/SQLite and optional MySQL/PostgreSQL scenario setup
  dataset.go         deterministic CSV and SQLite target helpers
  measure.go         run sampling, recovery, targets
  report.go          environment capture, JSON/CSV/console output
  sampler.go         per-run RSS sampling
  stats.go           shared process-stat type
  stats_windows.go   Windows RSS/CPU probe
  stats_linux.go     Linux /proc RSS/CPU probe
  stats_other.go     ps fallback (RSS only)
  main_test.go       dataset/selection/median tests
  setup-db.sh        optional target-B containers
  teardown-db.sh     remove the target-B containers
  sql/               MySQL source and PostgreSQL target DDL
```

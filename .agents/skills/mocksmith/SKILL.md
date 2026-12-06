---
name: mocksmith
description: >
  Generate reproducible fake test data (SQL, CSV, JSONL) with the mocksmith CLI:
  seeded output, foreign keys, nested JSON, multi-table templates, and data-quality
  flags. Use when the user asks to generate test/mock/fake data, seed a database,
  build ETL input, or mentions mocksmith.
user-invocable: true
disable-model-invocation: true
---

# Mocksmith

A single-binary CLI that streams fake rows to SQL / CSV / JSONL. The mental model:
**a reproducible source, not a narrative.** Same `--seed` = byte-identical output,
so a verifier can regenerate the data and recompute the expected result instead of
trusting a snapshot. Reach for an LLM when you need semantic realism; reach for
mocksmith when you need volume, determinism, and measurable defects.

## When to use it

- Reproducible test fixtures, database seeding, ETL input, API payloads.
- Quality-gate tests: exact, repeatable rates of NULLs / corruption / outliers / duplicates.
- Multi-table datasets with foreign keys and a clear grain.

**Not for:** narrative or cross-table meaning — an order dated after the customer's
signup, a product name matching its category, a story that reads real. Intra-row
arithmetic (`total = quantity × price`) **is** supported via `calc:` (rule 9);
anything that spans rows or tables, or needs semantic realism, is an LLM's job —
see "The recipe pattern" below.

## Get the binary

```bash
brew install soyomarvaldezg/tap/mocksmith   # macOS
go install github.com/soyomarvaldezg/mocksmith@latest
# or build from a checkout:
go build -o mocksmith .
```

## Core commands

```bash
# SQL: <table> <rows> <name=generator>...
mocksmith sql users 100 id=uuid name=firstname email=email --seed 42 -o users.sql

# CSV / JSONL: no table argument
mocksmith csv 100 id=uuid name=firstname --seed 42 -o users.csv
mocksmith jsonl 100 id=uuid name=firstname --seed 42 -o users.jsonl

# Quality flags (all formats): exact fractions, 0–1
mocksmith csv 1000 id=uuid email=email --seed 42 \
  --null 0.05 --corrupt 0.02 --outlier 0.01 --duplicate-rate 0.10 -o dirty.csv
```

`--seed 0` (default) = crypto-random; any other seed = reproducible. `-o` writes a
file; without it, output streams to stdout.

## Rules that prevent the usual mistakes

1. **Categoricals use `weighted:`, never `randomstring:`.** Through the template
   engine `randomstring:a,b,c` returns a constant. Use
   `status=weighted:placed:1,shipped:1,cancelled:1`. Weights are integers; a
   zero-weight item is excluded.
2. **`--rows` matches exact table names.** `template ecommerce --rows orders:8`
   only changes the table literally named `orders`. An unknown name is an error
   listing the valid tables — it is not silently ignored.
3. **NULL renders differently per format:** SQL `NULL` (unquoted), CSV empty
   string, JSONL `null`. Empty string ≠ NULL.
4. **Quality transform order is null → outlier → corrupt → raw.** A value is not
   both outlier and corrupt. Treat the flags as ground truth you can assert against.
5. **Generator names are case-sensitive** (`uuid` works, `UUID` errors). Unknown
   generators return an error, not a silent fallback.
6. **SQL is type-aware:** numeric values unquoted, strings quoted with `'`
   escaped as `''`. Use `--dialect mysql` to also escape backslashes/NUL.
7. **Foreign keys:** `customer_id=ref:customers.sql.id` picks random values from a
   previously generated file (`.csv`, `.jsonl`, `.sql` all work, cross-format too).
   Sampling is **with replacement** — it does not guarantee every parent is used,
   and you cannot carve a deterministic subset from it.
8. **Nested JSON:** dot notation nests (`address.city=city`); `orders[].id=uuid`
   builds arrays (1–5 items). JSONL auto-detects flat vs nested.
9. **Derived columns use `calc:` for intra-row arithmetic.**
   `total=calc:quantity*price` computes one `+ - * /` operation between two numeric
   columns in the same row. Constraints: both operands must be plain column names
   that appear **earlier** in the column list; values must be numeric; division by
   zero is an error. It is a single operation, not an expression language. Quality
   flags (`--null`, `--corrupt`, …) are applied per column *after* the calc, so they
   can intentionally break the relationship — that is the point of defect injection.
   `calc:` cannot reference another table (see `ref:` limits in rule 7).

## Templates

```bash
mocksmith template ecommerce -o ./data/
mocksmith template ecommerce --rows customers:10000,orders:50000 -o ./data/
```

| Template | Tables (rows) | Formats |
|---|---|---|
| `ecommerce` | customers (100), products (50), orders (500) | SQL |
| `weblogs` | access_logs (1000), api_errors (50) | CSV + JSONL |
| `iot` | devices (20), sensor_readings (5000), alerts (30) | SQL + CSV + JSONL |

`ecommerce` orders carry `quantity`, `price`, and `total=calc:quantity*price`, so
order revenue is reconcilable against the seeded source. (The order's `price` is
its own unit price, not looked up from `products` — cross-table correlation is out
of scope.) Likewise in `iot`, `device_type` lives on `devices` while `value`/`unit`
are generated independently on `sensor_readings`, so the unit is not matched to the
device type — the same cross-table/conditional limit.

In templates, `ref:` paths resolve relative to `--output`; on the CLI they are
CWD-relative. Adding a template requires a YAML file **plus** a `//go:embed` var
and a `switch` case in `cmd/template.go` — it is not auto-discovered.

## What it does NOT simulate (and how to approximate)

- **Schema drift:** run twice with different column sets and treat each file as a
  batch. There is no DDL; you apply the schema change at load time.
- **Late / out-of-order data:** rows already arrive unordered (random timestamps).
  True lateness vs a watermark needs correlated `event_time`/`ingest_time`, which
  independent columns cannot express.
- **Physical deletes:** post-process with SQL after load. `ref:` samples with
  replacement, so you cannot deterministically produce `batch2 ⊂ batch1`.
- **Uneven volume:** loop runs with a varying row count to skew partitions. There
  is no per-key distribution inside a single file.

## The recipe pattern

Use an LLM to **design the recipe** — the template YAML, generator choices,
weights, and defect rates — then let mocksmith **execute it** deterministically at
scale. The recipe is reviewed once and versioned; the output is auditable and
regenerable. Because the seed is an oracle, acceptance checks can regenerate the
source and recompute the expected number rather than trusting the builder.
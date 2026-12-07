> **[中文](Wiki-System.md) | [English](Wiki-System.en.md)**

# Wiki System

Hybrid Wiki + RAG knowledge management. Wiki pages are compiled deterministically from RAG document chunks, mechanically verified against their sources, and routed by confidence at query time.

## System Architecture

```
User queries / Document ingestion
    │
    ├── WikiService (orchestration layer)
    │     ├── Ingest() ──── source document → WikiPage
    │     │     ├── Load RAG chunks for the source_uri
    │     │     ├── Create one direct_quote statement per chunk
    │     │     ├── Mechanically verify all statements (Jaccard + cosine)
    │     │     ├── Compute page confidence
    │     │     ├── Store in SQLite (wiki_pages, wiki_statements, ...)
    │     │     └── OnRAGIngest() triggers chunk → Wiki re-verification
    │     │
    │     ├── Query() ──── confidence-routed query
    │     │     ├── SearchPages() keyword search over pages/statements
    │     │     ├── route() selects the response strategy
    │     │     └── Four decisions: use_wiki / with_sources / with_disclaimer / RAG fallback
    │     │
    │     ├── Lint() ──── health checks
    │     │     ├── Definition conflict detection
    │     │     ├── Semantic drift detection
    │     │     └── Coverage detection
    │     │
    │     ├── Backfill() ──── delete namespace pages and rebuild from RAG documents
    │     └── Calibrate() ──── threshold grid search
    │
    ├── Mechanical verification (service.go)
    │     ├── jaccardSimilarity() ──── string overlap (fast filter)
    │     ├── cosineSimilarity() ──── embedding semantic similarity
    │     └── verifyStatement() ──── verify and correct synthesis_level
    │
    ├── Confidence routing (service.go)
    │     ├── computeConfidence() ──── rule-tree page confidence
    │     └── route() ──── decide query routing
    │
    ├── PropagationEngine
    │     ├── PropagateDegradation() ──── cascade with min inheritance (depth 3)
    │     ├── PropagateRecovery() ──── re-verify dependents, no auto-recovery
    │     └── OnChunkUpdate() ──── RAG → Wiki reverse trigger
    │
    └── WikiStore ── SQLite (shares rag_catalog.db with the RAG catalog)
```

## Core Concepts

### Page

| Field | Type | Description |
|------|------|-------------|
| `page_id` | string | Unique ID (`page_{hex}`) |
| `title` | string | Page title; defaults to the source URI file name |
| `page_type` | string | `entity` / `concept` / `overview` / `source_summary` |
| `content` | string | Page body (source text truncated to 2000 chars) |
| `statements` | []Statement | Statement list |
| `canonical_definitions` | map[string]CanonicalDefinition | Normalized term definitions |
| `confidence` | string | `high` / `medium` / `low` / `untrusted` |
| `flags` | []string | Propagation flags such as `depends_on_degraded_page:xxx` |
| `source_namespace` | string | Bound RAG namespace |

### Statement

| Field | Type | Description |
|------|------|-------------|
| `statement_id` | string | Unique ID (`stmt_{hex}`) |
| `page_id` | string | Owning page |
| `text` | string | Statement text (chunk truncated to 500 chars) |
| `synthesis_level` | string | Initial level; current ingestion writes `direct_quote` |
| `source_chunk_ids` | []string | Related RAG chunk IDs |
| `canonical_term` | *string | Related canonical term |
| `verified_synthesis_level` | *string | Level after mechanical verification (nil = unverified) |

### CanonicalDefinition

| Field | Type | Description |
|------|------|-------------|
| `definitions` | []map | Definitions from different sources |
| `consensus` | *string | Consensus definition |
| `divergence` | float | Divergence between definitions |
| `last_recalculated` | string | Last recalculation time |

The current ingestion flow does not create canonical definitions; the table supports imported or future data.

### SynthesisLevel

| Level | Trust rank | Description |
|------|----------|-------------|
| `direct_quote` | 3 | High Jaccard overlap with one source chunk |
| `paraphrase` | 2 | High cosine similarity with one source chunk |
| `cross_reference` | 1 | Multiple source chunks, each verified relevant |
| `synthesis` | 0 | No single source; cross-document conclusion |

### ConfidenceLevel

| Level | Routing decision | Rule |
|------|----------|----------|
| `high` | `use_wiki` | 80%+ statements are direct_quote or paraphrase |
| `medium` | `use_wiki_with_sources` | 50%+ are high-trust |
| `low` | `use_wiki_with_disclaimer` | Contains a synthesis statement |
| `untrusted` | `fallback_to_rag` | Supported by route(); computeConfidence does not emit it |

### QueryDecision

| Decision | Behavior |
|------|------|
| `use_wiki` | Use the Wiki answer directly |
| `use_wiki_with_sources` | Wiki answer + source chunk references |
| `use_wiki_with_disclaimer` | Wiki answer + disclaimer |
| `fallback_to_rag` | Fall back to RAG search |

## Mechanical Verification

`verifyStatement()` deterministically corrects the annotated synthesis level. It makes no LLM calls.

```
Statement
    │
    ├── No source_chunk_ids → synthesis
    │
    ├── Single-source verification
    │     ├── Jaccard >= jaccard_direct_quote (0.6) → direct_quote
    │     ├── Jaccard >= jaccard_paraphrase (0.4)
    │     │     └── cosine >= cosine_paraphrase (0.7) → paraphrase
    │     │     └── cosine < 0.7 → cross_reference
    │     ├── Jaccard < 0.4, cosine >= 0.7 → paraphrase
    │     └── Both low → multi-source check
    │
    ├── Multi-source verification
    │     ├── Compute cosine against each source chunk
    │     ├── cosine >= cosine_source (0.35) counts as valid
    │     ├── More than one valid chunk → cross_reference
    │     └── Otherwise → synthesis
    │
    └── No valid source → synthesis
```

**Important**: cosine thresholds are calibrated for the current embedding model (default BAAI/bge-small-zh-v1.5). Re-run `nexus wiki calibrate` after changing models.

## Confidence Routing

`computeConfidence()` is a rule tree, not a formula:

1. No statements → `high`
2. 80%+ are direct_quote or paraphrase → `high`
3. 50%+ are high-trust → `medium`
4. Contains synthesis → `low`
5. Default → `medium`

| Page confidence | Routing decision |
|-----------|----------|
| `untrusted` | `fallback_to_rag` |
| `high` | `use_wiki` |
| `medium` | `use_wiki_with_sources` |
| `low` | `use_wiki_with_disclaimer` |

### Disclaimer

When the decision is `use_wiki_with_disclaimer`, the service generates:

> "This answer is based on synthesized wiki content. X/Y statements are cross-document syntheses without direct source verification. Use 'nexus wiki query --rag-fallback' for source-grounded answers."

## Trust Propagation

`PropagationEngine` propagates trust between pages, with a fixed depth of 3.

### Degradation

When a page confidence drops, dependents cascade with min inheritance: `dependent_confidence = min(own, source)`.

```
Degraded source page
    ├── Dependent A → min(conf_A, conf_source) → update confidence + flag
    │     ├── A's dependents → recurse (depth < 3)
    │     └── ...
    └── Dependent B → ...
```

### Recovery

When a page confidence rises, dependents are re-verified rather than automatically restored. They may have accumulated their own issues during degradation.

### RAG → Wiki Reverse Trigger

When RAG chunks update, all Wiki statements referencing them are re-verified.

```
RAG chunk update
    ├── FindStatementsByChunks() → affected statements
    ├── Re-verify each statement
    ├── Detect degradation/recovery direction
    │     ├── Degradation → PropagateDegradation()
    │     └── Recovery → PropagateRecovery()
    └── Recompute affected page confidence
```

## Lint and Review Queue

`Lint()` runs health checks and enqueues ReviewItems.

| Check | Priority | Default SLA | Description |
|------|--------|-----|------|
| Definition conflict | P1 | 7 days | Same term with consensus cosine < 0.4 across pages |
| Semantic drift | P2 | 14 days | Statement deviates from its canonical definition (cosine < `wiki_drift_threshold`) |
| Coverage | P3 | 30 days | RAG chunk not referenced by any statement (at most 20 reported) |
| Low confidence page | P2 | 14 days | Page confidence is low/untrusted |

### ReviewItem lifecycle

```
Created (pending)
    ├── Manual resolve → resolved
    └── Overdue → resolved (action=auto_resolved)
```

`nexus wiki review process` only marks overdue items resolved; the current code does not alter page confidence or roll back definitions.

### Queue order

Priority order (P1 > P2 > P3), then creation time within a priority.

## Calibration

`Calibrate()` performs a grid search:

1. Read human-labeled samples `{statement_id, text, source_texts, human_label}`
2. Enumerate `jaccard_direct_quote`, `jaccard_paraphrase`, `cosine_paraphrase` combinations (`cosine_source` fixed at 0.35)
3. Pick the thresholds with the lowest rank-weighted error (210 combinations)
4. Compute a confusion matrix and store it in `wiki_calibration`
5. Return thresholds, `false_degradation_rate`, `miss_rate`, `misclassified`

`wiki_calibration_retrigger_pct` is currently only a config field; the code never triggers recalibration automatically.

## RAG Integration

| Integration point | Direction | Description |
|--------|------|------|
| Source document → Wiki | RAG → Wiki | Wiki ingestion reads RAG chunks for the source URI |
| Wiki query → RAG | Wiki → RAG | Falls back to RAG search when confidence is insufficient |
| RAG chunk update → Wiki | RAG → Wiki | Chunk update re-verifies related statements |
| Shared database | Both ways | Wiki tables live in `rag_catalog.db` alongside the RAG catalog |

## Database Tables

| Table | Purpose |
|------|------|
| `wiki_pages` | Wiki pages |
| `wiki_statements` | Statements (FK to wiki_pages) |
| `wiki_canonical_definitions` | Canonical definitions (PK page_id + term) |
| `wiki_dependency_graph` | Page dependency graph |
| `wiki_review_queue` | Review queue |
| `wiki_calibration` | Calibration history |

## CLI Reference

### wiki init

```bash
nexus wiki init <namespace>
```

### wiki ingest

```bash
nexus wiki ingest <source_path> --namespace <ns> --type <page_type>
```

- `--namespace` / `-n`: RAG namespace (default `default`)
- `--type` / `-t`: page type (`entity` / `concept` / `overview` / `source_summary`)

### wiki query

```bash
nexus wiki query "<question>" --namespace <ns> --rag-fallback
```

- `--namespace` / `-n`: RAG namespace
- `--rag-fallback` / `-r`: force RAG fallback
- `--top-k` / `-k`: result count (default 5)

### wiki lint

```bash
nexus wiki lint --namespace <ns>
```

### wiki review list / resolve / process

```bash
nexus wiki review list --status pending --limit 20
nexus wiki review resolve <item_id>
nexus wiki review process
```

### wiki stats / backfill / full-check

```bash
nexus wiki stats --namespace <ns>
nexus wiki backfill --namespace <ns>
nexus wiki full-check --namespace <ns>
```

### wiki calibrate

```bash
nexus wiki calibrate <sample_file.json>
```

Sample format:

```json
[
  {
    "statement_id": "stmt_001",
    "text": "Statement text...",
    "source_texts": ["Source chunk text..."],
    "human_label": "direct_quote"
  }
]
```

## API Endpoints

Base path: `/api/wiki`

| Method | Endpoint | Description |
|------|------|-------------|
| `GET` | `/stats?namespace=<ns>` | Wiki health stats |
| `GET` | `/pages?namespace=<ns>&limit=100` | List wiki pages |
| `GET` | `/pages/{page_id}` | Get a page with statements |
| `DELETE` | `/pages/{page_id}` | Delete a wiki page |
| `POST` | `/query` | Query wiki (body: `{question, namespace, force_rag}`) |
| `POST` | `/ingest` | Ingest text (body: `{source_text, source_uri, namespace, page_type}`) |
| `POST` | `/ingest/file` | Upload and ingest a file (multipart form) |
| `POST` | `/lint?namespace=<ns>` | Run health checks |
| `GET` | `/review?status=<status>&limit=50` | List review queue |
| `POST` | `/review/resolve` | Resolve an item (body: `{item_id}`) |
| `POST` | `/review/process` | Process overdue items |
| `POST` | `/backfill` | Rebuild wiki from RAG documents |
| `GET` | `/calibration` | Latest calibration status |

## Related Documentation

- [RAG System](RAG-System.en.md) - underlying RAG infrastructure
- [Memory System](Memory-System.en.md) - conversation memory
- [Configuration](Configuration.md) - Wiki configuration

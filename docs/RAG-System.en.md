> **[中文](RAG-System.md) | [English](RAG-System.en.md)**

# 📚 RAG Retrieval System

## Retrieval Pipeline

```
User query
    │
    ▼
1. Query Enhancement
    ├── [Optional] Query rewrite: conversational→search terms (default on)
    ├── [Optional] Multi-query expansion: N=3 variants (default on)
    └── [Optional] HyDE: hypothetical document as an extra query (default off)
    │
    ▼
2. Dual-path Retrieval
    ├── Dense: local BERT embeddings → SQLite go_vectors cosine
    └── Sparse: Go BM25 (Chinese unigrams/bigrams + English words)
    │
    ▼
3. RRF Fusion: score = Σ 1/(k + rank), k=60
    │
    ▼
4. Structure Score Boost
    ├── Code blocks (code-related query terms→+0.02)
    ├── List blocks (+0.015)
    └── Heading blocks (+0.01, depth-weighted)
    │
    ▼
5. [Optional] Local CrossEncoder reranking: BAAI/bge-reranker-v2-m3
    │
    ▼
6. Context Expansion: include one neighboring chunk on each side
```

In multi-query mode each variant runs its own dual-path retrieval and the ranked lists are fused with RRF; the HyDE document joins the fusion with weight 0.5.

## Storage and Vectors

| Data | Storage |
|------|---------|
| Catalog | `rag_catalog.db`: `knowledge_bases`, `source_documents`, `document_chunks` |
| Vectors | `go_vectors` table in the same database: `collection`, `id`, `embedding BLOB`, `document`, `metadata_json` |
| Memory vectors | `memory_embeddings` in `memory.db` |

- Collection name = `rag_collection_prefix` (default `kb_`) + sanitized namespace; the default namespace is `default`.
- Vector search computes cosine similarity in the Go process; no external vector database is used.
- Legacy vector-store data is not read; re-ingest documents with `nexus kb add` after upgrading.

## Document Ingestion

```
nexus kb add <path>
    │
    ▼
LoadDocument(path) → loader selected by extension
    PDF / Markdown / TXT / source code / HTML / JSON / DOCX / XLSX
    │
    ▼
ChunkDocument()
    Strategy: recursive (default) / fixed / semantic
    Size: 512 chars, overlap 50
    │
    ▼
Persist: source_documents + document_chunks
    │
    ▼
Per-chunk embedding → go_vectors upsert
```

Chunk metadata: `block_type`, `has_code`, `has_list`, `heading_depth`, `section_id`, `section_index`, `page_number` — used for filtering and structure boost.

## Query Enhancement

| Stage | Behavior | Default |
|------|------|------|
| Query rewrite | Conversational→search terms | On |
| Multi-query | N variants each retrieved then RRF fused | On (N=3) |
| HyDE | Hypothetical document encoded and searched (weight 0.5) | Off |
| HyDE question-only | Generate the hypothetical document only for questions | On |

Config keys: `enable_query_rewrite`, `enable_multi_query`, `rag_multi_query_count`, `enable_hyde`, `hyde_question_only`.

## Models and Degradation

- Default embedding model: `BAAI/bge-small-zh-v1.5`; default reranker: `BAAI/bge-reranker-v2-m3`.
- Models are cached under `~/.agentnexus/models/<model name with / replaced by _>`.
- Without the embedding model, a deterministic 512-dimension hash embedder is used; retrieval still works but semantic quality drops.
- Without the reranker, RRF hybrid ordering is kept and results are labeled as hybrid ranking.

## RAG Evaluation

```bash
# Run the built-in 60-question retrieval eval
nexus eval rag --top-k 3

# List benchmark suites
nexus eval benchmark list

# Run a retrieval benchmark (beir-lite / multihop)
nexus eval benchmark run beir-lite

# CI gate: exit 1 when the latest report metric is below the floor
nexus eval benchmark gate --suite multihop --metric ndcg@10 --min 0.66
```

The built-in dataset is `go/internal/eval/rag_eval.json`, with knowledge-base texts and 60 labeled samples (including negatives). `RunRAGEval` ingests the knowledge base into a temporary namespace, retrieves per question, and records:

| Metric | Meaning |
|------|------|
| `hit_rate` | Share of questions where at least one reference context appears in top-k |
| `mrr` | Mean reciprocal rank of the first hit |
| `avg_latency_ms` | Mean retrieval latency per question |
| `ndcg@10` | Compatibility field filled with `hit_rate` in benchmark reports |

`nexus eval benchmark run` runs the same built-in eval and writes results to `traces/evals/benchmark-*.json`; `gate` reads the latest report and compares `--metric` against `--min`.

## Maintenance

```bash
# Check and repair catalog/vector consistency
nexus kb reconcile

# Report only, change nothing
nexus kb reconcile --dry-run
```

`reconcile` deletes orphan vectors and re-embeds missing chunks by default; `--dry-run` reports `orphans_deleted` and `vectors_reembedded` without modifying data.

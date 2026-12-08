# Prepare knowledge base models

The desktop installer excludes model weights. The default embedding model is about 95,827,648 bytes (about 91 MiB) on first download. The optional reranker is about 2,271,071,852 bytes (about 2.12 GiB).

## Start using the knowledge base

1. Connect to the internet, open **Settings → Knowledge**, and upload a document. The UI prompts you to prepare the embedding model.
2. Wait for ingestion to finish before searching. The page shows the current stage while downloading.
3. To enable reranking, click **Download model**. Until it is ready, search uses hybrid ranking and results identify that mode.

If downloading fails, check your connection and free disk space. Click **Retry** for the embedding model (**Retry preparation** for the reranker), then upload the failed document again.

## Prepare for offline use

With the CLI, prepare the embedding model while online:

```bash
nexus kb prepare
```

To prepare the reranker too, run:

```bash
nexus kb prepare --reranker
```

After preparation, cached models work offline. Models are cached under `~/.agentnexus/models/`; each directory name is the model repository with `/` replaced by `_`, for example:

```
~/.agentnexus/models/BAAI_bge-small-zh-v1.5
~/.agentnexus/models/BAAI_bge-reranker-v2-m3
```

`AGENTNEXUS_HOME` changes this root. When moving to an offline machine, retain both the model cache and AgentNexus application data.

Missing models do not block retrieval: the embedding side falls back to deterministic 512-dimension hash vectors, and the reranker side falls back to hybrid ranking. Hash vectors are a degraded mode; run `nexus kb prepare` when semantic quality matters.

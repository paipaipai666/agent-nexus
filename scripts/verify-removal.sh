#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

go -C "$root/go" test ./guard ./internal/config -count=1

if go -C "$root/go" list -deps ./... | grep -iE 'sugarme|gosentencepiece|chroma|onnx|faiss|hnsw|weaviate|qdrant|pinecone|milvus'; then
  echo "forbidden dependency detected in the Go module graph" >&2
  exit 1
fi

echo "removed stack verification passed"

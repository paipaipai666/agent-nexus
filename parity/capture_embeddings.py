"""Capture the deterministic fallback embedding vectors used by the Python RAG layer."""

from __future__ import annotations

import json
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))

from agentnexus.rag.embeddings import _FallbackEmbeddingModel  # noqa: E402

FIXTURES = Path(__file__).resolve().parent / "fixtures"

TEXTS = [
    "",
    "hello world",
    "Hello, World!",
    "用户喜欢周杰伦的音乐",
    "混合 mixed 文本 123_test",
    "Go 语言实现 RAG 检索",
    "a",
    "   ",
    "符号：！@#￥%……&*（）",
    "line one\nline two",
]


def main() -> None:
    model = _FallbackEmbeddingModel()
    rows = []
    for text in TEXTS:
        vector = model.encode(text, normalize_embeddings=True)
        rows.append({"text": text, "vector": [round(value, 9) for value in vector]})
    FIXTURES.mkdir(parents=True, exist_ok=True)
    (FIXTURES / "embeddings.json").write_text(
        json.dumps(rows, ensure_ascii=False, indent=2), encoding="utf-8")
    print("wrote", len(rows), "embedding cases")


if __name__ == "__main__":
    main()

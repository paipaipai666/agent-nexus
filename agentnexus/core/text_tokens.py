"""Shared token encoding and bounded-cost counting for text budgets."""

from functools import lru_cache

from agentnexus.core.tiktoken_bootstrap import ensure_token_encoding_ready

_TOKEN_CHUNK_CHARS = 256


@lru_cache(maxsize=1)
def get_token_encoding():
    """Load the shared cl100k_base encoder on first use."""
    import tiktoken

    ensure_token_encoding_ready()
    return tiktoken.get_encoding("cl100k_base")


def count_tokens(
    text: str,
    *,
    encoding=None,
    chunk_chars: int = _TOKEN_CHUNK_CHARS,
    allow_special: bool = False,
) -> int:
    """Count tokens without letting one long run trigger superlinear BPE work.

    tiktoken 0.14 spends seconds on unbroken or CJK runs longer than a few
    thousand characters because its pre-tokenizer regex scans the whole run.
    Counting bounded chunks keeps the work linear. Each chunk boundary can
    change the count by at most one merge, so the result stays within one
    token per boundary of the exact count and is exact for short text.
    """
    if not text:
        return 0
    enc = encoding or get_token_encoding()
    text = str(text)
    if len(text) <= chunk_chars:
        return len(enc.encode(text, disallowed_special=())) if allow_special else len(enc.encode(text))
    total = 0
    for start in range(0, len(text), chunk_chars):
        chunk = text[start:start + chunk_chars]
        total += len(enc.encode(chunk, disallowed_special=())) if allow_special else len(enc.encode(chunk))
    return total

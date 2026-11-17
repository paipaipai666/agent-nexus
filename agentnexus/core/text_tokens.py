"""Shared token encoding for text budgets independent of memory implementations."""

from functools import lru_cache

from agentnexus.core.tiktoken_bootstrap import ensure_token_encoding_ready


@lru_cache(maxsize=1)
def get_token_encoding():
    """Load the shared cl100k_base encoder on first use."""
    import tiktoken

    ensure_token_encoding_ready()
    return tiktoken.get_encoding("cl100k_base")

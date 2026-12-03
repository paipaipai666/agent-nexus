import time

import pytest

from agentnexus.core.text_tokens import count_tokens

CJK_16000_MAX_SECONDS = 0.25


@pytest.mark.perf
def test_long_cjk_count_stays_linear():
    text = "你好世界" * 4000
    started = time.perf_counter()
    tokens = count_tokens(text)
    elapsed = time.perf_counter() - started
    assert tokens > 0
    assert elapsed < CJK_16000_MAX_SECONDS, f"16k CJK count took {elapsed:.3f}s"

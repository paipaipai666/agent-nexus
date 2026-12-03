from hypothesis import given, settings
from hypothesis import strategies as st

from agentnexus.core.text_tokens import count_tokens, get_token_encoding


@given(st.text(max_size=256))
@settings(max_examples=200)
def test_short_text_is_counted_exactly(text):
    encoding = get_token_encoding()
    expected = len(encoding.encode(text, disallowed_special=())) if text else 0
    assert count_tokens(text, allow_special=True) == expected


@given(st.text(min_size=257, max_size=2000))
@settings(max_examples=100, deadline=None)
def test_long_text_changes_by_at_most_one_token_per_boundary(text):
    encoding = get_token_encoding()
    exact = len(encoding.encode(text, disallowed_special=()))
    counted = count_tokens(text, allow_special=True)
    boundary = len(text) // 256 + 1
    assert exact - boundary <= counted <= exact + boundary


@given(st.tuples(st.integers(100, 400), st.sampled_from(["x", "你", "a b", "。"])))
@settings(max_examples=30, deadline=None)
def test_homogeneous_runs_are_counted_exactly(pair):
    repetitions, unit = pair
    text = unit * repetitions
    exact = len(get_token_encoding().encode(text, disallowed_special=()))
    counted = count_tokens(text, allow_special=True)
    if unit in {"x", "你", "。"}:
        assert counted == exact
    else:
        assert abs(counted - exact) <= len(text) // 256 + 1


def test_empty_text_costs_nothing():
    assert count_tokens("") == 0

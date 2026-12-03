from hypothesis import given, settings
from hypothesis import strategies as st

from agentnexus.rag.ranking import reciprocal_rank_fusion


@given(
    st.lists(st.tuples(st.text(min_size=1, max_size=8), st.floats(allow_nan=False, allow_infinity=False)), max_size=20),
    st.lists(st.tuples(st.text(min_size=1, max_size=8), st.floats(allow_nan=False, allow_infinity=False)), max_size=20),
    st.integers(min_value=1, max_value=100),
)
@settings(max_examples=150)
def test_fusion_covers_the_union_with_positive_scores(dense, sparse, k):
    dense_unique = list({item[0]: item for item in reversed(dense)}.values())
    sparse_unique = list({item[0]: item for item in reversed(sparse)}.values())
    fused = reciprocal_rank_fusion(dense_unique, sparse_unique, k=k)
    assert set(fused) == {item[0] for item in dense_unique} | {item[0] for item in sparse_unique}
    assert all(score > 0 for score in fused.values())
    assert fused == reciprocal_rank_fusion(dense_unique, sparse_unique, k=k)


@given(st.integers(max_value=0))
@settings(max_examples=20)
def test_invalid_rrf_k_is_rejected(k):
    try:
        reciprocal_rank_fusion([], [], k=k)
    except ValueError:
        return
    raise AssertionError("invalid k was accepted")


@given(st.text(max_size=50))
@settings(max_examples=100)
def test_empty_bm25_never_returns_hits(query):
    from agentnexus.rag.ranking import BM25Index

    assert BM25Index().search(query) == []

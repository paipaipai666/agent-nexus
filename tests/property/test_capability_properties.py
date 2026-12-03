from hypothesis import given, settings
from hypothesis import strategies as st

from agentnexus.core.capability_discovery import CapabilityDiscovery

FEATURES = ["tool_calling", "json_mode", "parallel_tool_calls"]


@given(st.lists(st.tuples(st.sampled_from(FEATURES), st.booleans()), max_size=10))
@settings(max_examples=100)
def test_recorded_evidence_round_trips_per_feature(evidence):
    discovery = CapabilityDiscovery("model-a", "http://127.0.0.1:1", "key-a", {})
    for feature, supported in evidence:
        discovery.record(feature, supported)
    snapshot = discovery.snapshot()
    expected = {feature: supported for feature, supported in evidence}
    assert snapshot.status in {"ready", "unknown"}
    for feature, supported in expected.items():
        assert snapshot.result is not None
        assert snapshot.result[feature] is supported


@given(st.text(min_size=1, max_size=20), st.text(min_size=1, max_size=20))
@settings(max_examples=50)
def test_cache_identity_separates_credentials(first_key, second_key):
    if first_key == second_key:
        return
    first = CapabilityDiscovery("model", "http://127.0.0.1:1", first_key, {})
    second = CapabilityDiscovery("model", "http://127.0.0.1:1", second_key, {})
    assert first.path != second.path
    first.record("tool_calling", True)
    assert second.snapshot().result is None

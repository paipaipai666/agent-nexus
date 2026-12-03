from hypothesis import given, settings
from hypothesis import strategies as st

from agentnexus.memory.circuit_breaker import CircuitBreaker, CircuitState


class FakeClock:
    def __init__(self):
        self.now = 1000.0

    def time(self):
        return self.now

    def advance(self, seconds):
        self.now += seconds


@given(
    st.lists(
        st.tuples(
            st.sampled_from(["allow", "success", "failure", "reset"]),
            st.floats(min_value=0, max_value=120, allow_nan=False, allow_infinity=False),
        ),
        max_size=50,
    )
)
@settings(max_examples=150)
def test_state_and_failure_count_stay_inside_the_model(operations):
    clock = FakeClock()
    breaker = CircuitBreaker(
        failure_threshold=2, recovery_seconds=5, exponential_backoff=True,
        backoff_base=5, backoff_max=20,
    )
    import agentnexus.memory.circuit_breaker as module
    original = module.time.time
    module.time.time = clock.time
    try:
        for operation, elapsed in operations:
            clock.advance(elapsed)
            if operation == "allow":
                breaker.should_allow()
            elif operation == "success":
                breaker.record_success()
                assert breaker.state is CircuitState.CLOSED
                assert breaker.failure_count == 0
            elif operation == "failure":
                breaker.record_failure()
            else:
                breaker.reset()
                assert breaker.state is CircuitState.CLOSED
            assert breaker.state in CircuitState
            assert breaker.failure_count >= 0
            if breaker.state is CircuitState.CLOSED:
                assert breaker._probe_in_flight is False
            if breaker.state is CircuitState.HALF_OPEN:
                assert breaker._probe_in_flight is True
    finally:
        module.time.time = original


@given(
    st.floats(min_value=0, max_value=30, allow_nan=False, allow_infinity=False),
    st.integers(min_value=1, max_value=5),
)
@settings(max_examples=100)
def test_expired_open_admits_exactly_one_probe(elapsed, threshold):
    clock = FakeClock()
    breaker = CircuitBreaker(failure_threshold=threshold, recovery_seconds=1)
    import agentnexus.memory.circuit_breaker as module
    original = module.time.time
    module.time.time = clock.time
    try:
        for _ in range(threshold):
            breaker.record_failure()
        clock.advance(1 + elapsed)
        assert breaker.should_allow() is True
        assert breaker.should_allow() is False
        assert breaker.should_allow() is False
        breaker.record_success()
        assert breaker.state is CircuitState.CLOSED
    finally:
        module.time.time = original

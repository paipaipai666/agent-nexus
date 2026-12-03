"""Circuit breaker pattern for memory compaction and LLM gate.

Extracted from MemoryManager to isolate the state machine logic
from the memory lifecycle orchestration.
"""

from __future__ import annotations

import logging
import threading
import time
from collections.abc import Callable
from contextlib import contextmanager
from enum import Enum

logger = logging.getLogger(__name__)


class CircuitOpenError(Exception):
    """Raised by CircuitBreaker.protect() when the circuit rejects a call."""


class CircuitState(Enum):
    """Three-state circuit breaker."""
    CLOSED = "closed"
    OPEN = "open"
    HALF_OPEN = "half_open"


class CircuitBreaker:
    """Generic circuit breaker with configurable thresholds and backoff.

    Usage::

        cb = CircuitBreaker(failure_threshold=3, recovery_seconds=20.0)
        if cb.should_allow():
            try:
                result = do_work()
                cb.record_success()
            except Exception:
                cb.record_failure()
        else:
            # in cooldown — skip or fallback
    """

    def __init__(
        self,
        failure_threshold: int = 3,
        recovery_seconds: float = 20.0,
        exponential_backoff: bool = False,
        backoff_base: float = 30.0,
        backoff_max: float = 120.0,
    ):
        self._failure_threshold = failure_threshold
        self._recovery_seconds = recovery_seconds
        self._exponential_backoff = exponential_backoff
        self._backoff_base = backoff_base
        self._backoff_max = backoff_max

        self._state = CircuitState.CLOSED
        self._failure_count: int = 0
        self._opened_at: float = 0.0
        self._probe_in_flight = False
        self._lock = threading.RLock()

    @property
    def state(self) -> CircuitState:
        return self._state

    @property
    def failure_count(self) -> int:
        return self._failure_count

    @property
    def is_open(self) -> bool:
        return self._state is CircuitState.OPEN

    @property
    def is_half_open(self) -> bool:
        return self._state is CircuitState.HALF_OPEN

    @property
    def is_closed(self) -> bool:
        return self._state is CircuitState.CLOSED

    def _get_backoff_seconds(self) -> float:
        """Compute backoff duration. Exponential if enabled, else fixed."""
        if self._exponential_backoff:
            exponent = min(self._failure_count - self._failure_threshold, 2)
            return min(self._backoff_base * (2 ** exponent), self._backoff_max)
        return self._recovery_seconds

    def backoff_remaining(self) -> float:
        """Return seconds remaining in cooldown, or 0 if expired."""
        with self._lock:
            if self._state is not CircuitState.OPEN:
                return 0.0
            elapsed = time.time() - self._opened_at
            backoff = self._get_backoff_seconds()
            return max(0.0, backoff - elapsed)

    def _admit(self) -> tuple[bool, bool]:
        """Return (allowed, admitted_as_half_open_probe)."""
        with self._lock:
            if self._state is CircuitState.CLOSED:
                return True, False
            if self._state is CircuitState.HALF_OPEN:
                if self._probe_in_flight:
                    return False, True
                self._probe_in_flight = True
                return True, True
            if self.backoff_remaining() <= 0:
                self._state = CircuitState.HALF_OPEN
                self._probe_in_flight = True
                return True, True
            return False, False

    def should_allow(self) -> bool:
        """Check if a call should be allowed.

        Returns True if CLOSED, or if OPEN has expired and this caller wins
        the single half-open probe. Other callers are rejected until
        ``record_success`` or ``record_failure`` settles that probe.
        """
        return self._admit()[0]

    def record_success(self) -> None:
        """Record a successful call. Resets to CLOSED."""
        with self._lock:
            self._state = CircuitState.CLOSED
            self._failure_count = 0
            self._probe_in_flight = False

    def record_failure(self) -> None:
        """Record a failed call. May trip to OPEN."""
        with self._lock:
            if self._state is CircuitState.HALF_OPEN:
                self._state = CircuitState.OPEN
                self._opened_at = time.time()
                self._probe_in_flight = False
                return
            self._failure_count += 1
            if self._failure_count >= self._failure_threshold:
                self._state = CircuitState.OPEN
                self._opened_at = time.time()
                self._probe_in_flight = False

    def reset(self) -> None:
        """Force reset to CLOSED state."""
        with self._lock:
            self._state = CircuitState.CLOSED
            self._failure_count = 0
            self._opened_at = 0.0
            self._probe_in_flight = False

    @contextmanager
    def protect(self, on_open: Callable[[], None] | None = None):
        """Gate + record around a protected call.

        Admission: raises CircuitOpenError if the call is rejected (caller
        runs its own rejection path). Admission-time half-open state is
        exposed on the yielded probe. Normal exit records success; exceptional
        exit records failure, then invokes on_open.
        """
        allowed, half_open = self._admit()
        if not allowed:
            raise CircuitOpenError("circuit breaker open")
        try:
            yield _CircuitProbe(half_open)
        except BaseException:
            self.record_failure()
            if on_open is not None:
                on_open()
            raise
        else:
            self.record_success()


class _CircuitProbe:
    """Handle yielded by protect(); reports admission-time state."""

    __slots__ = ("is_half_open",)

    def __init__(self, is_half_open: bool):
        self.is_half_open = is_half_open

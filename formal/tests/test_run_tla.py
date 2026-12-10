"""Regression checks for TLC configuration coverage and verdicts."""

import contextlib
import io
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from formal.scripts import run_tla


class TlcRunnerTests(unittest.TestCase):
    def evaluate(self, case, returncode, output):
        result = subprocess.CompletedProcess([], returncode, output, "")
        with patch.object(run_tla.subprocess, "run", return_value=result):
            matched, _, _ = run_tla.run_case(case)
        return matched

    def test_rejects_violation_with_a_similar_invariant_name(self):
        case = run_tla.Case("CircuitBreaker", "CircuitBreakerProbeRacy.cfg", "AtMostOneProbe")
        self.assertTrue(self.evaluate(case, 12, "Error: Invariant AtMostOneProbe is violated."))
        self.assertFalse(self.evaluate(case, 12, "Error: Invariant AtMostOneProbeShadow is violated."))

    def test_rejects_success_message_from_failed_process(self):
        case = run_tla.Case("ReAct", "ReAct.cfg", run_tla.PASS)
        output = "Model checking completed. No error has been found."
        self.assertTrue(self.evaluate(case, 0, output))
        self.assertFalse(self.evaluate(case, 1, output))

    def test_liveness_counterexample_requires_the_named_property_alone(self):
        case = run_tla.Case("CircuitBreaker", "CircuitBreakerStalled.cfg", "EventuallyLeavesOpen", liveness=True)
        with tempfile.TemporaryDirectory() as scratch:
            directory = Path(scratch)
            config = directory / case.cfg
            diagnostic = "Error: Temporal properties were violated."
            with patch.object(run_tla, "TLA_DIR", directory):
                config.write_text("PROPERTY EventuallyLeavesOpen\n", encoding="utf-8")
                self.assertTrue(self.evaluate(case, 13, diagnostic))
                config.write_text("PROPERTY EventuallyLeavesOpen OtherProperty\n", encoding="utf-8")
                self.assertFalse(self.evaluate(case, 13, diagnostic))

    def test_rejects_unregistered_configuration(self):
        with tempfile.TemporaryDirectory() as scratch:
            directory = Path(scratch)
            config = directory / "ReAct.cfg"
            config.touch()
            (directory / "Unregistered.cfg").touch()
            jar = directory / "tla2tools.jar"
            jar.touch()
            case = run_tla.Case("ReAct", config.name, run_tla.PASS)
            result = subprocess.CompletedProcess([], 0, "Model checking completed. No error has been found.", "")
            with (
                patch.object(run_tla, "TLA_DIR", directory),
                patch.object(run_tla, "JAR", jar),
                patch.object(run_tla, "CASES", (case,)),
                patch.object(run_tla.subprocess, "run", return_value=result),
                contextlib.redirect_stderr(io.StringIO()) as output,
            ):
                self.assertEqual(run_tla.main(), 1)
                self.assertIn("Unregistered.cfg", output.getvalue())

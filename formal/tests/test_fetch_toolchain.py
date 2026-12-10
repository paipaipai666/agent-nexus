"""Check recovery from an invalid cached TLC jar."""

import contextlib
import hashlib
import io
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from formal.scripts import fetch_toolchain


class FetchToolchainTests(unittest.TestCase):
    def test_replaces_invalid_cache_of_expected_size(self):
        content = b"known TLC bytes"
        with tempfile.TemporaryDirectory() as scratch:
            jar = Path(scratch) / "tla2tools.jar"
            jar.write_bytes(b"x" * len(content))
            with (
                patch.object(fetch_toolchain, "TLA_JAR", jar),
                patch.dict(fetch_toolchain.TLA, size=len(content), sha256=hashlib.sha256(content).hexdigest()),
                patch.object(fetch_toolchain.urllib.request, "urlopen", return_value=io.BytesIO(content)),
                contextlib.redirect_stdout(io.StringIO()),
            ):
                fetch_toolchain.ensure_tla()
            self.assertEqual(jar.read_bytes(), content)

    def test_invalid_download_is_never_published(self):
        with tempfile.TemporaryDirectory() as scratch:
            jar = Path(scratch) / "tla2tools.jar"
            with (
                patch.object(fetch_toolchain, "TLA_JAR", jar),
                patch.object(fetch_toolchain.urllib.request, "urlopen", return_value=io.BytesIO(b"truncated")),
                self.assertRaises(OSError),
            ):
                fetch_toolchain.ensure_tla()
            self.assertFalse(jar.exists())

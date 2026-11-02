"""Separate provisional model text from completed control envelopes."""

import json
import re
from dataclasses import dataclass, field

from agentnexus.core import json_helpers


def is_protocol_json(text: str) -> bool:
    """Identify control fields without treating arbitrary JSON as a protocol."""
    parsed = json_helpers.try_fix_json(text)
    if isinstance(parsed, dict):
        return "answer" in parsed or {"tool", "params"}.issubset(parsed)
    normalized = json_helpers.normalize_jsonish_text(text)
    return re.search(r'\{\s*"(?:thought|answer|tool|params)"\s*:', normalized) is not None


def partial_protocol_answer(text: str) -> str:
    """Decode a completed or truncated answer string, excluding its envelope."""
    output = ResponseOutput(buffered=True)
    return output.feed(text)


@dataclass
class _AnswerDecoder:
    """Read only a root answer string from an incremental control object."""

    depth: int = 0
    role: str = ""
    key: str = ""
    reading_key: bool = False
    escape: str = ""
    quote: str = '"'
    high_surrogate: str = ""
    blocked: bool = False
    captured: bool = False
    invalid: bool = False

    def feed(self, text: str) -> str:
        result = []
        for char in text:
            if self.invalid:
                break
            if self.role:
                if self.escape:
                    self.escape += char
                    if self.escape == "\\u" or self.escape.startswith("\\u") and len(self.escape) < 6:
                        continue
                    try:
                        value = json.loads('"' + self.escape + '"')
                    except json.JSONDecodeError:
                        self.invalid = True
                        break
                    self.escape = ""
                elif char == "\\":
                    self.escape = char
                    continue
                elif char == self.quote or self.quote == "“" and char == "”":
                    if self.role == "key":
                        self.blocked |= self.key in {"tool", "params"}
                        self.reading_key = False
                    self.role = ""
                    continue
                else:
                    value = char
                if self.role == "key":
                    self.key += value
                elif self.role == "answer":
                    for unit in value:
                        if 0xD800 <= ord(unit) <= 0xDBFF:
                            self.high_surrogate = unit
                        elif self.high_surrogate and 0xDC00 <= ord(unit) <= 0xDFFF:
                            result.append(chr(0x10000 + (ord(self.high_surrogate) - 0xD800) * 0x400 + ord(unit) - 0xDC00))
                            self.high_surrogate = ""
                        elif not self.high_surrogate and not 0xDC00 <= ord(unit) <= 0xDFFF:
                            result.append(unit)
                continue
            if char in {'"', "“"}:
                self.quote = char
                if self.depth == 1 and self.reading_key:
                    self.key, self.role = "", "key"
                elif self.depth == 1 and self.key == "answer" and not self.blocked and not self.captured:
                    self.role, self.captured = "answer", True
                else:
                    self.role = "other"
            elif char in "{｛[［":
                self.depth += 1
                if self.depth == 1:
                    self.reading_key = True
            elif char in "}｝]］":
                self.depth -= 1
            elif char in ",，" and self.depth == 1:
                self.reading_key = True
                self.key = ""
        return "".join(result)


@dataclass
class ResponseOutput:
    """Classify a response prefix, then stream prose or decoded answer content."""

    buffered: bool = False
    published_chars: int = 0
    _mode: str = "detect"
    _pending: str = ""
    _published: str = ""
    _decoder: _AnswerDecoder = field(default_factory=_AnswerDecoder)

    def feed(self, token: str) -> str:
        """Publish content while withholding protocol fields and partial escapes."""
        if self._mode == "plain":
            visible = token
        elif self._mode == "protocol":
            visible = self._decoder.feed(token)
        else:
            self._pending += token
            candidate = self._pending.lstrip()
            if not candidate:
                return ""
            if candidate.startswith("`"):
                if "```".startswith(candidate):
                    return ""
                if candidate.startswith("```"):
                    heading, separator, body = candidate.partition("\n")
                    if not separator and "json".startswith(heading[3:].strip()):
                        return ""
                    if heading[3:].strip() in {"", "json"}:
                        if not separator or not body.strip():
                            return ""
                        candidate = body.lstrip()
                    else:
                        candidate = ""
                else:
                    candidate = ""
            normalized = json_helpers.normalize_jsonish_text(candidate)
            if normalized.startswith("{"):
                match = re.match(r'^\{\s*"([^"\\]*)"', normalized)
                if match is None:
                    return ""
                if self.buffered or match[1] in {"answer", "thought", "tool", "params"}:
                    self._mode = "protocol"
                    visible = self._decoder.feed(candidate)
                else:
                    self._mode, visible = "plain", self._pending
            elif self.buffered:
                return ""
            else:
                self._mode, visible = "plain", self._pending
            self._pending = ""
        self._published += visible
        self.published_chars += len(visible)
        return visible

    def finish(self, response: str, text: str, *, protocol: bool) -> str:
        """Publish only the final content that has not already been streamed."""
        return text[len(self._published):] if text.startswith(self._published) else ""

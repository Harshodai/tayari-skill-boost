"""Context Window Token Compressor.

Skill patterns:
  Chapter 1, §2.2 — Sliding Window & Hierarchical Summarization.

Original: Truncates long prompt text or job description strings (head/tail truncation).
Enhanced: Adds SlidingWindowCompressor and HierarchicalCompressor for conversation history.

Three compressor classes are provided:
  1. TokenCompressor.compress_text()   — original head/tail truncation for single strings.
  2. SlidingWindowCompressor           — drops oldest conversation turns on token overflow.
  3. HierarchicalCompressor            — calls cheap LLM tier to summarize dropped turns.

ponytail: the existing compress_text() is preserved unchanged because it is used by
llm_complete() as an inbound prompt-size cap and many services call it directly.
The new compressors extend, not replace, the existing behaviour.
"""

from __future__ import annotations

import logging
from typing import Any, Dict, List, Optional, Tuple

logger = logging.getLogger(__name__)

SEPARATOR = "\n\n[... Context Compressed ...]\n\n"


class TokenCompressor:
    """Compresses long context strings to fit LLM context bounds."""

    @staticmethod
    def compress_text(text: str, max_chars: int = 2000) -> Dict[str, Any]:
        """Truncate text to max_chars preserving beginning and end context."""
        if not text or len(text) <= max_chars:
            return {"compressed_text": text, "is_compressed": False, "original_length": len(text), "compressed_length": len(text)}

        budget = max_chars - len(SEPARATOR)
        if budget <= 0:
            # ponytail: max_chars smaller than the separator — plain truncation, no separator
            return {
                "compressed_text": text[:max_chars],
                "is_compressed": True,
                "original_length": len(text),
                "compressed_length": max_chars,
            }

        head_len = int(budget * 0.6)
        tail_len = budget - head_len

        head = text[:head_len]
        tail = text[-tail_len:]

        compressed = f"{head}{SEPARATOR}{tail}"
        return {
            "compressed_text": compressed,
            "is_compressed": True,
            "original_length": len(text),
            "compressed_length": len(compressed)
        }


def _token_estimate(text: str) -> int:
    """1 token ≈ 4 chars heuristic (matches llm_service.py fallback)."""
    return max(1, len(text) // 4) if text else 0


class _Turn:
    """Minimal conversation turn for compressor use."""
    __slots__ = ("role", "content", "turn_index")

    def __init__(self, role: str, content: str, turn_index: int = 0) -> None:
        self.role = role
        self.content = content
        self.turn_index = turn_index


class SlidingWindowCompressor:
    """Drops oldest conversation turns when the token budget is exceeded.

    Returns (kept_turns, evicted_turns) — the caller decides what to do with
    evicted turns (discard or pass to HierarchicalCompressor).

    ponytail: the FIRST turn (turn_index==0) is never evicted because it
    typically contains the task description / user intent that scopes the
    entire session.  Evicting it would cause the model to lose context of
    what the user originally asked.
    """

    def __init__(self, max_tokens: int = 8000) -> None:
        self._max_tokens = max_tokens

    def compress(
        self,
        turns: List[_Turn],
        max_tokens: Optional[int] = None,
    ) -> Tuple[List[_Turn], List[_Turn]]:
        """Return (kept_turns, evicted_turns) within the token budget.

        kept_turns is ordered oldest-to-newest to preserve narrative order.
        """
        budget = max_tokens or self._max_tokens
        kept_indices = []
        token_used = 0

        for i, turn in enumerate(reversed(turns)):
            t = _token_estimate(turn.content)
            if token_used + t <= budget:
                kept_indices.append(len(turns) - 1 - i)
                token_used += t
            elif turn.turn_index == 0:
                # ponytail: always keep turn_index==0 even if it blows the budget
                kept_indices.append(len(turns) - 1 - i)

        kept_set = set(kept_indices)
        kept = [turns[i] for i in range(len(turns)) if i in kept_set]
        evicted = [turns[i] for i in range(len(turns)) if i not in kept_set]
        return kept, evicted


class HierarchicalCompressor:
    """Calls the cheap LLM tier to summarize evicted conversation segments.

    ponytail: this class is async because it calls llm_complete().  Sync
    callers should use SlidingWindowCompressor alone and discard evicted turns,
    or run this in an asyncio task.
    """

    @staticmethod
    async def summarize_evicted(
        evicted_turns: List[_Turn],
        user_id: Optional[str] = None,
    ) -> Optional[str]:
        """Return a compact 2-4 sentence summary of evicted turns, or None.

        Uses the cheap tier at T=0.0 for deterministic, cost-efficient output.
        """
        if not evicted_turns:
            return None

        ordered = sorted(evicted_turns, key=lambda t: t.turn_index)
        transcript = "\n".join(f"{t.role.upper()}: {t.content}" for t in ordered)

        try:
            from app.services.llm_service import llm_complete

            summary = await llm_complete(
                system_message=(
                    "You are a precise conversation summarizer. Produce a concise 2-4 sentence "
                    "factual summary of the following dialogue, preserving all key decisions, "
                    "named entities, and action items. Omit pleasantries and filler."
                ),
                user_message=f"Dialogue to summarize:\n{transcript}",
                tier="cheap",
                max_tokens=180,
                temperature=0.0,  # ponytail: deterministic summarization — T=0.0 mandatory
                _user_id=user_id,
                _resource="hierarchical_compressor.summarize",
            )
            logger.info(
                "token_compressor: hierarchical summary of %d evicted turns → %d chars",
                len(evicted_turns), len(summary),
            )
            return summary
        except Exception as exc:
            logger.warning("token_compressor: hierarchical summarization failed (silenced): %s", exc)
            return None

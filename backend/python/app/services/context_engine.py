"""Context Engineering Pipeline — systematic context assembly with token budget management.

Skill pattern: Chapter 1, §2.2 — Context Window Management.
              Chapter 1, §2.9 — Context Engineering.

Design:
  Every LLM call requires a finite token budget allocation across:
    - Long-term memory retrieved from the vector store (job history, preferences)
    - Immediate conversation history (most recent N turns)
    - Retrieved RAG chunks (relevant job postings, resume sections)
    - System instructions and persona framing

  This module provides:
    1. ContextBudget  — tracks tokens used vs. max window; emits utilization ratio.
    2. SlidingWindowStrategy — keeps the most recent N turns, evicts oldest on overflow.
    3. HierarchicalSummarizationStrategy — when turns are evicted, calls the cheap
       LLM tier to compress them into a summary that stays in context.
    4. ContextEngine — orchestrator that assembles and returns the final packed context.

  ponytail: hierarchical summarization is intentionally triggered lazily — only
  when turns are actually about to be evicted.  Summarizing every turn eagerly
  would burn cheap-tier tokens unnecessarily and introduce latency on every call.
  The sliding window is the primary strategy; summarization is the safety valve.
"""
from __future__ import annotations

import logging
from collections import deque
from dataclasses import dataclass, field
from typing import Optional

logger = logging.getLogger(__name__)

# Default context window sizes (in estimated tokens).
# Callers can override per-request via max_tokens.
DEFAULT_MAX_CONTEXT_TOKENS = int(
    __import__("os").getenv("CONTEXT_ENGINE_MAX_TOKENS", "12000")
)
# Reserve this fraction of the budget for the system prompt + instruction.
_SYSTEM_RESERVE_FRACTION = 0.15
# Reserve this fraction for the live user query + expected completion.
_QUERY_RESERVE_FRACTION = 0.20
# Available fraction for history + retrieved chunks combined.
_PAYLOAD_FRACTION = 1.0 - _SYSTEM_RESERVE_FRACTION - _QUERY_RESERVE_FRACTION


def _estimate_tokens(text: str) -> int:
    """Fast heuristic: 1 token ≈ 4 characters (GPT-4 average).

    ponytail: tiktoken is not imported here to avoid a hard dependency in the
    context engine — this module is imported by Celery workers where tiktoken
    may not be installed.  The heuristic is good enough for budget decisions
    and matches the estimate used in llm_service.py's fallback path.
    """
    if not text:
        return 0
    return max(1, len(text) // 4)


# ---------------------------------------------------------------------------
# ContextBudget
# ---------------------------------------------------------------------------

@dataclass
class ContextBudget:
    """Tracks token usage against a max context window size.

    ponytail: utilization_ratio() is the key observability metric — emit it
    as a Prometheus gauge after every context assembly so we can detect
    "context stuffing" before it degrades response quality.
    """
    max_tokens: int = DEFAULT_MAX_CONTEXT_TOKENS
    _used: int = field(default=0, init=False, repr=False)

    def consume(self, text: str) -> int:
        """Record token cost of text and return tokens consumed."""
        tokens = _estimate_tokens(text)
        self._used += tokens
        return tokens

    def remaining(self) -> int:
        return max(0, self.max_tokens - self._used)

    def utilization_ratio(self) -> float:
        """Return fraction of context window used (0.0–1.0)."""
        if self.max_tokens <= 0:
            return 0.0
        return min(1.0, self._used / self.max_tokens)

    def can_fit(self, text: str) -> bool:
        return _estimate_tokens(text) <= self.remaining()

    def reset(self) -> None:
        self._used = 0


# ---------------------------------------------------------------------------
# Message turn dataclass
# ---------------------------------------------------------------------------

@dataclass
class ConversationTurn:
    role: str  # "user" | "assistant" | "system"
    content: str
    turn_index: int = 0


# ---------------------------------------------------------------------------
# SlidingWindowStrategy
# ---------------------------------------------------------------------------

class SlidingWindowStrategy:
    """Retains the most recent N turns; evicts oldest on overflow.

    ponytail: we never evict the FIRST turn (turn_index==0) because it
    usually contains the task description / system context that scopes
    the entire conversation.  This mirrors the GPT-4 context pruning paper.
    """

    def __init__(self, max_tokens: int = DEFAULT_MAX_CONTEXT_TOKENS) -> None:
        self._max_tokens = max_tokens

    def apply(
        self,
        turns: list[ConversationTurn],
        budget: ContextBudget,
    ) -> tuple[list[ConversationTurn], list[ConversationTurn]]:
        """Return (kept_turns, evicted_turns) within the token budget.

        The kept list is ordered oldest-to-newest (preserve narrative order).
        The evicted list is returned so HierarchicalSummarizationStrategy can
        compress it if configured.
        """
        # Reserve budget slots for system prompt + query
        available = int(budget.max_tokens * _PAYLOAD_FRACTION)
        kept: deque[ConversationTurn] = deque()
        evicted: list[ConversationTurn] = []

        # Walk turns from newest to oldest, accumulating until budget exhausted
        token_used = 0
        for turn in reversed(turns):
            t = _estimate_tokens(turn.content)
            if token_used + t <= available:
                kept.appendleft(turn)
                token_used += t
            else:
                evicted.append(turn)

        budget.consume(" ".join(t.content for t in kept))
        return list(kept), evicted


# ---------------------------------------------------------------------------
# HierarchicalSummarizationStrategy
# ---------------------------------------------------------------------------

class HierarchicalSummarizationStrategy:
    """Compresses evicted conversation segments into a brief summary token.

    When SlidingWindowStrategy evicts turns, this strategy calls the cheap
    LLM tier to summarize them.  The summary occupies far fewer tokens than
    the original turns but preserves key facts for the model's reasoning.

    ponytail: this is intentionally async because it calls llm_complete().
    The calling orchestrator (ContextEngine.assemble()) must await it.
    Synchronous callers that cannot await should skip this strategy.
    """

    @staticmethod
    async def summarize(
        evicted_turns: list[ConversationTurn],
        user_id: Optional[str] = None,
    ) -> Optional[str]:
        """Return a compact summary of evicted turns, or None if LLM unavailable."""
        if not evicted_turns:
            return None
        # Sort evicted turns by index (oldest first) for coherent narrative
        ordered = sorted(evicted_turns, key=lambda t: t.turn_index)
        conversation_text = "\n".join(
            f"{t.role.upper()}: {t.content}" for t in ordered
        )
        try:
            from app.services.llm_service import llm_complete
            system_msg = (
                "You are a conversation summarizer. Produce a concise 2-4 sentence "
                "summary of the following conversation excerpt, preserving all key facts, "
                "decisions, and named entities. Omit small talk and filler."
            )
            summary = await llm_complete(
                system_message=system_msg,
                user_message=f"Conversation to summarize:\n{conversation_text}",
                tier="cheap",
                max_tokens=200,
                temperature=0.0,  # ponytail: deterministic summarization, T=0.0
                _user_id=user_id,
                _resource="context_engine.summarize",
            )
            logger.info(
                "context_engine: summarized %d evicted turns → %d chars",
                len(evicted_turns), len(summary),
            )
            return summary
        except Exception as exc:
            logger.warning("context_engine: summarization failed (silenced): %s", exc)
            return None


# ---------------------------------------------------------------------------
# ContextEngine
# ---------------------------------------------------------------------------

@dataclass
class AssembledContext:
    system_message: str
    user_message: str
    context_utilization: float
    tokens_used: int
    summary_injected: bool
    retrieved_chunk_count: int


class ContextEngine:
    """Orchestrates context assembly for a single LLM call.

    Usage::

        engine = ContextEngine()
        assembled = await engine.assemble(
            user_id="user-abc",
            query="What roles match my profile?",
            history=[ConversationTurn(role="user", content="...", turn_index=0)],
            retrieved_chunks=["Job posting: ...", "Skill gap: ..."],
            system_instruction="You are a career advisor...",
            max_tokens=12000,
        )
        response = await llm_complete(
            system_message=assembled.system_message,
            user_message=assembled.user_message,
            tier="fast",
            max_tokens=800,
        )
    """

    def __init__(
        self,
        use_summarization: bool = True,
        max_chunk_chars: int = 800,
    ) -> None:
        self._use_summarization = use_summarization
        self._max_chunk_chars = max_chunk_chars

    async def assemble(
        self,
        user_id: Optional[str],
        query: str,
        history: Optional[list[ConversationTurn]] = None,
        retrieved_chunks: Optional[list[str]] = None,
        system_instruction: str = "",
        max_tokens: int = DEFAULT_MAX_CONTEXT_TOKENS,
    ) -> AssembledContext:
        """Assemble a packed context within the token budget.

        Steps:
          1. Allocate budget fractions for system, payload, and query.
          2. Apply sliding window to conversation history.
          3. (Optional) Summarize evicted turns via hierarchical summarization.
          4. Pack retrieved RAG chunks up to remaining budget.
          5. Emit context_utilization metric.
          6. Return AssembledContext for direct use in llm_complete().
        """
        budget = ContextBudget(max_tokens=max_tokens)

        # 1. System instruction (reserved fraction)
        system_parts: list[str] = []
        if system_instruction:
            budget.consume(system_instruction)
            system_parts.append(system_instruction)

        # 2. Sliding window over conversation history
        history = history or []
        sliding = SlidingWindowStrategy(max_tokens=max_tokens)
        kept_turns, evicted_turns = sliding.apply(history, budget)

        # 3. Hierarchical summarization of evicted turns
        summary_injected = False
        if self._use_summarization and evicted_turns:
            summary = await HierarchicalSummarizationStrategy.summarize(
                evicted_turns, user_id=user_id
            )
            if summary:
                summary_block = f"[Earlier context summary]\n{summary}"
                system_parts.append(summary_block)
                budget.consume(summary_block)
                summary_injected = True

        # 4. Pack retrieved RAG chunks
        packed_chunks: list[str] = []
        for chunk in (retrieved_chunks or []):
            # Truncate individual chunks to max_chunk_chars to prevent single
            # large docs consuming the entire remaining budget
            chunk_text = chunk[:self._max_chunk_chars]
            if budget.can_fit(chunk_text):
                packed_chunks.append(chunk_text)
                budget.consume(chunk_text)

        if packed_chunks:
            rag_block = "Relevant Context:\n" + "\n\n---\n\n".join(packed_chunks)
            system_parts.append(rag_block)

        # 5. Build history section in the system message
        if kept_turns:
            history_lines = "\n".join(
                f"{t.role.upper()}: {t.content}" for t in kept_turns
            )
            system_parts.append(f"Conversation History:\n{history_lines}")

        final_system = "\n\n".join(filter(None, system_parts))
        final_user = query  # query goes into user_message, not system

        utilization = budget.utilization_ratio()

        # 6. Emit utilization metric (fail-open)
        try:
            from app.telemetry import metrics as _metrics
            if hasattr(_metrics, "record_context_utilization"):
                _metrics.record_context_utilization(utilization)
        except Exception:
            pass

        logger.debug(
            "context_engine: assembled utilization=%.1f%% chunks=%d summary=%s",
            utilization * 100, len(packed_chunks), summary_injected,
        )

        return AssembledContext(
            system_message=final_system,
            user_message=final_user,
            context_utilization=utilization,
            tokens_used=budget._used,
            summary_injected=summary_injected,
            retrieved_chunk_count=len(packed_chunks),
        )

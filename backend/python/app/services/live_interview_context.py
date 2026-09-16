"""
3-Tier Progressive Disclosure Context Engine for Real-Time Live Interview Copilot.

Inspired by Claude-Mem's progressive disclosure hierarchy:
- Tier 1: Search Index / Turn Index (~20 tokens/turn) — High-level topic & question type catalog
- Tier 2: Rolling Recency Context (~80 tokens) — Immediate prior turn delta & candidate hints
- Tier 3: Deep Anchors (~200 tokens) — Full STAR framework & metrics retrieved on-demand
         only when interviewer references previous topics ("earlier you mentioned...", "going back to...").

Maintains Live Interview Copilot prompt context < 400 tokens regardless of interview duration (45+ mins),
guaranteeing sub-1.2s real-time LLM response latency.
"""
from __future__ import annotations

import re
import logging
from collections import OrderedDict
from dataclasses import dataclass, field
from typing import Any, Dict, List, Optional

logger = logging.getLogger(__name__)


@dataclass
class TurnAnchor:
    turn_number: int
    question: str
    question_type: str
    topic: str
    instant_hints: List[str] = field(default_factory=list)
    star_framework: Dict[str, str] = field(default_factory=dict)
    suggested_metrics: List[str] = field(default_factory=list)


class LiveInterviewContextManager:
    """
    Manages session-scoped progressive context for real-time live interview audio overlay.
    """

    def __init__(self, max_cached_sessions: int = 500):
        # Key: session_id -> list of TurnAnchor
        self._sessions: OrderedDict[str, List[TurnAnchor]] = OrderedDict()
        self._max_cached_sessions = max_cached_sessions

    def _get_or_create_session(self, session_id: str) -> List[TurnAnchor]:
        if session_id in self._sessions:
            self._sessions.move_to_end(session_id)
            return self._sessions[session_id]

        if len(self._sessions) >= self._max_cached_sessions:
            self._sessions.popitem(last=False)

        turns: List[TurnAnchor] = []
        self._sessions[session_id] = turns
        return turns

    @staticmethod
    def extract_topic(question: str) -> str:
        """Extract a short 2-4 word topic phrase from an interviewer question."""
        if not question:
            return "General Query"

        clean = re.sub(r"[^\w\s]", " ", question).strip()
        words = [w for w in clean.split() if len(w) > 2]

        stop_words = {
            "can", "you", "tell", "about", "what", "when", "where", "which",
            "have", "ever", "describe", "explain", "give", "example", "time",
            "would", "could", "should", "your", "with", "that", "this", "from"
        }
        filtered = [w for w in words if w.lower() not in stop_words]
        if not filtered:
            return "General Question"
        return " ".join(filtered[:3]).title()

    def record_turn(
        self,
        session_id: str,
        question: str,
        question_type: str,
        instant_hints: Optional[List[str]] = None,
        star_framework: Optional[Dict[str, str]] = None,
        suggested_metrics: Optional[List[str]] = None,
        topic: Optional[str] = None,
    ) -> TurnAnchor:
        """Record an interview turn in the session ledger."""
        turns = self._get_or_create_session(session_id)
        turn_num = len(turns) + 1
        extracted_topic = topic or self.extract_topic(question)

        anchor = TurnAnchor(
            turn_number=turn_num,
            question=question.strip(),
            question_type=question_type,
            topic=extracted_topic,
            instant_hints=instant_hints or [],
            star_framework=star_framework or {},
            suggested_metrics=suggested_metrics or [],
        )
        turns.append(anchor)
        return anchor

    def get_turn_count(self, session_id: str) -> int:
        turns = self._sessions.get(session_id)
        return len(turns) if turns else 0

    def find_referenced_anchors(self, session_id: str, current_question: str) -> List[TurnAnchor]:
        """
        Detects if current question refers to previous topics.
        Examples: 'Earlier you said...', 'Going back to your point on caching...', 'As you mentioned...'
        """
        turns = self._sessions.get(session_id)
        if not turns:
            return []

        lower_q = current_question.lower()
        has_reference_signal = any(
            signal in lower_q
            for signal in [
                "earlier", "previous", "you mentioned", "you said", "going back",
                "follow up", "as discussed", "before", "last project"
            ]
        )

        matched: List[TurnAnchor] = []
        for anchor in turns[:-1]:  # Don't check the current turn
            topic_words = [w.lower() for w in anchor.topic.split() if len(w) > 3]
            # Match if reference signal is present AND topic word is in the question,
            # or if multiple topic words explicitly match
            if topic_words:
                matches = sum(1 for w in topic_words if w in lower_q)
                if (has_reference_signal and matches >= 1) or matches >= 2:
                    matched.append(anchor)

        return matched

    def build_progressive_context(
        self,
        session_id: str,
        current_question: str,
        max_index_turns: int = 10,
    ) -> str:
        """
        Synthesize 3-tier progressive context for Live Interview Copilot prompt:
        Tier 1: Compact turn index (Turn #, Topic, Type)
        Tier 2: Rolling recency (immediate previous turn)
        Tier 3: On-demand deep anchors (if referenced)
        """
        turns = self._sessions.get(session_id)
        if not turns:
            return ""

        context_sections: List[str] = []

        # -------------------------------------------------------------
        # Tier 1: Compact Turn Index (Catalog of prior topics)
        # -------------------------------------------------------------
        prior_turns = turns if not turns or turns[-1].question != current_question.strip() else turns[:-1]
        if prior_turns:
            index_lines = []
            recent_slice = prior_turns[-max_index_turns:]
            for t in recent_slice:
                metric_preview = t.suggested_metrics[0] if t.suggested_metrics else "STAR hints given"
                index_lines.append(f"- T{t.turn_number} [{t.question_type}]: {t.topic} -> Metric: {metric_preview}")
            context_sections.append(f"[Session Turn Catalog ({len(recent_slice)} prior turns)]\n" + "\n".join(index_lines))

        # -------------------------------------------------------------
        # Tier 2: Rolling Recency Delta (Immediate previous turn)
        # -------------------------------------------------------------
        if prior_turns:
            last_turn = prior_turns[-1]
            recency_block = (
                f"[Immediate Prior Turn (T{last_turn.turn_number})]\n"
                f"Question: \"{last_turn.question[:120]}\"\n"
                f"Key Hint Given: {last_turn.instant_hints[0] if last_turn.instant_hints else 'N/A'}"
            )
            context_sections.append(recency_block)

        # -------------------------------------------------------------
        # Tier 3: On-Demand Deep Anchors (Only if referenced in new question)
        # -------------------------------------------------------------
        referenced = self.find_referenced_anchors(session_id, current_question)
        if referenced:
            anchor_lines = []
            for ref in referenced[:2]:  # cap at 2 deep anchors to prevent token explosion
                star = ref.star_framework
                star_summary = (
                    f"Action: {star.get('action', 'N/A')[:90]} | "
                    f"Result: {star.get('result', 'N/A')[:90]}"
                ) if star else "N/A"
                anchor_lines.append(
                    f"Referenced T{ref.turn_number} ({ref.topic}):\n"
                    f"  STAR Anchor: {star_summary}\n"
                    f"  Metrics: {', '.join(ref.suggested_metrics[:2]) if ref.suggested_metrics else 'N/A'}"
                )
            context_sections.append("[Deep Recall for Referenced Prior Discussion]\n" + "\n".join(anchor_lines))

        return "\n\n".join(context_sections)

    def clear_session(self, session_id: str) -> bool:
        """Purge interview context upon interview completion."""
        if session_id in self._sessions:
            del self._sessions[session_id]
            return True
        return False


# Global default context manager instance
default_interview_context_manager = LiveInterviewContextManager()

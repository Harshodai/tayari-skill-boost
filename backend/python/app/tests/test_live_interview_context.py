"""
Unit tests for 3-Tier Progressive Disclosure Context Engine.
"""
import pytest
from app.services.live_interview_context import (
    LiveInterviewContextManager,
    TurnAnchor,
)


class TestLiveInterviewContextManager:
    def test_topic_extraction(self):
        topic1 = LiveInterviewContextManager.extract_topic("Can you describe how you handled database sharding at scale?")
        assert "Database Sharding" in topic1 or "Handled Database" in topic1

        topic2 = LiveInterviewContextManager.extract_topic("Tell me about a conflict you had with a product manager.")
        assert "Conflict" in topic2 or "Product Manager" in topic2

        topic3 = LiveInterviewContextManager.extract_topic("")
        assert topic3 == "General Query"

    def test_record_and_progressive_disclosure(self):
        manager = LiveInterviewContextManager()
        session_id = "test-session-001"

        # Turn 1: System Design
        manager.record_turn(
            session_id=session_id,
            question="How did you architect your distributed caching layer?",
            question_type="System Design",
            topic="Distributed Caching Layer",
            instant_hints=["Use Redis cluster with write-through caching", "Implement exponential backoff"],
            star_framework={
                "situation": "High database read latency during black friday spike",
                "task": "Design a resilient caching architecture",
                "action": "Implemented Redis cluster with consistent hashing and bloom filters",
                "result": "Reduced read latency from 450ms to 8ms and handled 50k QPS",
            },
            suggested_metrics=["450ms to 8ms latency", "50k QPS throughput"],
        )

        assert manager.get_turn_count(session_id) == 1

        # Turn 2: Behavioral
        manager.record_turn(
            session_id=session_id,
            question="Tell me about a time you disagreed with an engineering lead.",
            question_type="Behavioral",
            topic="Tech Lead Disagreement",
            instant_hints=["Focus on objective data rather than emotion", "Explain how consensus was reached"],
            star_framework={
                "situation": "Lead wanted to rewrite service in Rust while deadline was 2 weeks away",
                "task": "Evaluate trade-offs responsibly",
                "action": "Created benchmark proof-of-concept showing Go was sufficient",
                "result": "Shipped on time, saving 3 weeks of re-architecture",
            },
            suggested_metrics=["Saved 3 weeks", "Zero downtime deploy"],
        )

        assert manager.get_turn_count(session_id) == 2

        # Check Progressive Context for Turn 3 (standard question without back-reference)
        q3 = "What are your preferred methods for unit testing asynchronous code?"
        context = manager.build_progressive_context(session_id, q3)

        # Tier 1 catalog must be present
        assert "[Session Turn Catalog (2 prior turns)]" in context
        assert "Distributed Caching Layer" in context
        assert "Tech Lead Disagreement" in context

        # Tier 2 rolling recency of last turn must be present
        assert "[Immediate Prior Turn (T2)]" in context
        assert "disagreed with an engineering lead" in context

        # Tier 3 deep anchors should NOT be triggered for unreferenced topic
        assert "[Deep Recall for Referenced Prior Discussion]" not in context

    def test_deep_anchor_trigger_on_reference(self):
        manager = LiveInterviewContextManager()
        session_id = "test-session-002"

        # Record Turn 1
        manager.record_turn(
            session_id=session_id,
            question="How did you architect your distributed caching layer?",
            question_type="System Design",
            topic="Distributed Caching Layer",
            instant_hints=["Use Redis cluster with write-through"],
            star_framework={
                "action": "Implemented Redis cluster with consistent hashing",
                "result": "Reduced read latency from 450ms to 8ms",
            },
            suggested_metrics=["450ms to 8ms latency"],
        )

        # Record Turn 2
        manager.record_turn(
            session_id=session_id,
            question="How do you handle CI/CD pipelines?",
            question_type="Technical",
            topic="CI/CD Pipelines",
            instant_hints=["GitHub actions with lint and test gates"],
        )

        # Turn 3 explicitly references Turn 1
        q_ref = "Earlier you mentioned distributed caching, how did you handle cache invalidation stampedes?"
        context = manager.build_progressive_context(session_id, q_ref)

        # Tier 3 deep anchor must be triggered!
        assert "[Deep Recall for Referenced Prior Discussion]" in context
        assert "Referenced T1 (Distributed Caching Layer)" in context
        assert "Redis cluster with consistent hashing" in context
        assert "450ms to 8ms latency" in context

    def test_bounded_token_size_after_twenty_turns(self):
        manager = LiveInterviewContextManager()
        session_id = "test-session-long"

        # Simulate 20 consecutive interview turns
        for i in range(1, 21):
            manager.record_turn(
                session_id=session_id,
                question=f"Question number {i} regarding topic {i} architecture?",
                question_type="Technical" if i % 2 == 0 else "Behavioral",
                topic=f"System Architecture Component {i}",
                instant_hints=[f"Hint {i}A", f"Hint {i}B"],
                suggested_metrics=[f"Metric {i}: improved {i * 5}%"],
            )

        # Build progressive context for Turn 21
        context = manager.build_progressive_context(session_id, "How do you evaluate performance?")

        # Total characters should be well within bounds (< 2000 chars, ~400 tokens)
        assert len(context) < 2000
        # Catalog should only show capped recent turns (default max 10)
        assert "[Session Turn Catalog (10 prior turns)]" in context

    def test_clear_session(self):
        manager = LiveInterviewContextManager()
        session_id = "temp-session"
        manager.record_turn(session_id, "Test Q", "General")
        assert manager.get_turn_count(session_id) == 1
        assert manager.clear_session(session_id) is True
        assert manager.get_turn_count(session_id) == 0

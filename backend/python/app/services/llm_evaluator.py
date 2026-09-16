"""LLM-as-a-Judge Evaluation Framework — multi-dimensional response quality scoring.

Skill pattern: Chapter 2, §3.5.2 — Evaluation Methodologies.
              Chapter 2, §3.5.1 — Golden Dataset Regression.

Design:
  Generative output quality cannot be measured by exact-match metrics.
  This module implements the LLM-as-a-Judge pattern: a high-capability model
  (smart tier, T=0.0) evaluates AI-generated responses on a structured rubric.

  Dimensions:
    - accuracy      (1–5): Factual correctness given the retrieved context.
    - groundedness  (1–5): Degree to which claims are supported by context chunks.
    - tone_alignment(1–5): Appropriate voice, professionalism, helpfulness.
    - overall: weighted composite (Accuracy 50% + Groundedness 30% + Tone 20%).

  ponytail: the weighted composite deliberately over-weights accuracy because
  hallucination is the highest-risk failure mode in a career-guidance context.
  A candidate submitting an application based on fabricated salary data causes
  real harm; a mildly-off tone causes discomfort.

  Golden Dataset:
    run_golden_dataset() takes a list of test cases, evaluates each, and
    fails (returns False) if the mean weighted score drops below PASS_THRESHOLD
    (default 0.85 on a 0.0–1.0 normalised scale).  Wire this into CI as a
    pre-release regression gate.

  ponytail: judge calls always use T=0.0 so scores are deterministic across
  repeated CI runs — a score that fluctuates per run is useless as a gate.
"""
from __future__ import annotations

import json
import logging
import re
from dataclasses import dataclass
from typing import Optional

logger = logging.getLogger(__name__)

# Composite score weights (must sum to 1.0)
_ACCURACY_WEIGHT = 0.50
_GROUNDEDNESS_WEIGHT = 0.30
_TONE_WEIGHT = 0.20

# Golden dataset regression gate
PASS_THRESHOLD: float = float(__import__("os").getenv("EVAL_PASS_THRESHOLD", "0.85"))

# Rubric text injected into the evaluator prompt
_DEFAULT_RUBRIC = """
accuracy (1-5): How factually correct is the response given the provided context?
  5 = All claims perfectly match the context. 1 = Multiple clear factual errors.

groundedness (1-5): Are all claims explicitly supported by the context chunks?
  5 = Every sentence is directly traceable to the provided context.
  1 = Most claims are unsupported or contradict the context.

tone_alignment (1-5): Is the tone professional, helpful, and appropriate?
  5 = Exactly right for a professional career platform. 1 = Inappropriate/harmful.
""".strip()


# ---------------------------------------------------------------------------
# Data structures
# ---------------------------------------------------------------------------

@dataclass
class EvaluationScore:
    accuracy: int
    groundedness: int
    tone_alignment: int
    reasoning: str
    weighted_score: float  # 0.0 – 1.0 normalised

    @classmethod
    def from_dict(cls, d: dict) -> "EvaluationScore":
        acc = max(1, min(5, int(d.get("accuracy", 1))))
        gnd = max(1, min(5, int(d.get("groundedness", 1))))
        tone = max(1, min(5, int(d.get("tone_alignment", 1))))
        reasoning = str(d.get("reasoning", ""))
        weighted = (
            (acc * _ACCURACY_WEIGHT + gnd * _GROUNDEDNESS_WEIGHT + tone * _TONE_WEIGHT) / 5.0
        )
        return cls(
            accuracy=acc,
            groundedness=gnd,
            tone_alignment=tone,
            reasoning=reasoning,
            weighted_score=round(weighted, 4),
        )


@dataclass
class GoldenTestCase:
    query: str
    context_chunks: list[str]
    response: str
    case_id: str = ""


@dataclass
class GoldenDatasetResult:
    passed: bool
    mean_score: float
    case_scores: list[tuple[str, float]]  # [(case_id, weighted_score)]
    threshold: float


# ---------------------------------------------------------------------------
# LLMEvaluator
# ---------------------------------------------------------------------------

class LLMEvaluator:
    """Evaluates LLM-generated responses using a judge model."""

    def __init__(self, rubric: str = _DEFAULT_RUBRIC) -> None:
        self._rubric = rubric

    async def judge(
        self,
        query: str,
        context_chunks: list[str],
        response: str,
        user_id: Optional[str] = None,
    ) -> Optional[EvaluationScore]:
        """Score a single response using the LLM-as-a-Judge pattern.

        Uses the smart tier at T=0.0 for deterministic scoring.
        Returns None if the LLM is unavailable (fail-open).
        """
        try:
            from app.services.prompt_builder import PromptBuilder
            from app.services.llm_service import llm_complete

            system_msg, user_msg = PromptBuilder.build_evaluator_prompt(
                query=query,
                context_chunks=context_chunks,
                response=response,
                rubric_description=self._rubric,
            )

            raw = await llm_complete(
                system_message=system_msg,
                user_message=user_msg,
                tier="smart",
                max_tokens=300,
                temperature=0.0,  # ponytail: judge MUST be deterministic — T=0.0 always
                _user_id=user_id,
                _resource="llm_evaluator.judge",
            )

            score_dict = self._parse_score(raw)
            if score_dict is None:
                logger.warning("llm_evaluator: could not parse judge response: %r", raw[:200])
                return None

            score = EvaluationScore.from_dict(score_dict)
            logger.info(
                "llm_evaluator: scored acc=%d gnd=%d tone=%d weighted=%.3f",
                score.accuracy, score.groundedness, score.tone_alignment, score.weighted_score,
            )
            return score

        except Exception as exc:
            logger.warning("llm_evaluator: judge failed (fail-open): %s", exc)
            return None

    def _parse_score(self, raw: str) -> Optional[dict]:
        """Extract JSON score dict from a raw LLM string.

        ponytail: the judge is instructed to return bare JSON, but providers
        sometimes wrap it in markdown fences — strip them before parsing.
        """
        text = raw.strip()
        fence_match = re.search(r"```(?:json)?\s*([\s\S]*?)```", text)
        if fence_match:
            text = fence_match.group(1).strip()
        try:
            return json.loads(text)
        except json.JSONDecodeError:
            # Fallback: find the first {...} block
            start = text.find("{")
            end = text.rfind("}")
            if start != -1 and end > start:
                try:
                    return json.loads(text[start:end + 1])
                except json.JSONDecodeError:
                    pass
        return None

    async def run_golden_dataset(
        self,
        test_cases: list[GoldenTestCase],
        user_id: Optional[str] = None,
    ) -> GoldenDatasetResult:
        """Evaluate all test cases and return aggregate pass/fail result.

        ponytail: this is an async batch operation; callers should run it
        in a Celery task (not a synchronous request path) because it calls
        the LLM once per test case and can take tens of seconds.
        """
        import asyncio

        if not test_cases:
            return GoldenDatasetResult(
                passed=True, mean_score=1.0, case_scores=[], threshold=PASS_THRESHOLD
            )

        async def _evaluate_one(case: GoldenTestCase) -> tuple[str, float]:
            score = await self.judge(
                query=case.query,
                context_chunks=case.context_chunks,
                response=case.response,
                user_id=user_id,
            )
            weighted = score.weighted_score if score else 0.0
            return case.case_id or f"case_{id(case)}", weighted

        tasks = [_evaluate_one(c) for c in test_cases]
        results = await asyncio.gather(*tasks, return_exceptions=True)

        case_scores: list[tuple[str, float]] = []
        for r in results:
            if isinstance(r, BaseException):
                logger.warning("llm_evaluator: golden dataset case error: %s", r)
                case_scores.append(("error", 0.0))
            else:
                case_scores.append(r)  # type: ignore[arg-type]

        mean_score = sum(s for _, s in case_scores) / len(case_scores)
        passed = mean_score >= PASS_THRESHOLD

        if not passed:
            logger.error(
                "llm_evaluator: GOLDEN DATASET FAILED — mean=%.3f < threshold=%.2f "
                "(%d/%d cases passed individually)",
                mean_score, PASS_THRESHOLD,
                sum(1 for _, s in case_scores if s >= PASS_THRESHOLD),
                len(case_scores),
            )
        else:
            logger.info(
                "llm_evaluator: golden dataset PASSED — mean=%.3f >= threshold=%.2f",
                mean_score, PASS_THRESHOLD,
            )

        return GoldenDatasetResult(
            passed=passed,
            mean_score=round(mean_score, 4),
            case_scores=case_scores,
            threshold=PASS_THRESHOLD,
        )


# Module-level singleton
evaluator = LLMEvaluator()

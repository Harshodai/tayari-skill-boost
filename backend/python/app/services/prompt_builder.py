"""Structured Prompt Builder — enforces 4-component production prompt structure.

Skill pattern: Chapter 1, §2.5 — Prompt Engineering Primitives.
              Chapter 1, §2.7 — Managing Non-Determinism via Temperature.

Design:
  All LLM calls in Tayari must go through PromptBuilder.build() to produce a
  (system_message, user_message) tuple.  This ensures:

  1. Instruction — clear imperative task definition in the system message.
  2. Context     — factual grounding injected into the system message.
  3. Persona     — operational identity framing the model's vocabulary/focus.
  4. Format      — explicit output constraints (JSON schema, character limits).

  Five prompting strategies are enforced as opt-in fields:
    a) Context Enrichment  — domain artifact injection (AST, schema, profile).
    b) Role Assumption     — prescribed persona for vocabulary constraint.
    c) Few-Shot Exemplars  — canonical input/output pairs for structural stability.
    d) Negative Guardrails — explicit forbidden actions.
    e) Chain-of-Thought    — step-by-step reasoning prefix.

  Temperature is resolved by task_kind to eliminate the ad-hoc T=0.3 that was
  common across the codebase for deterministic extraction tasks.

  ponytail: user-controlled text is always wrapped in XML delimiters via
  wrap_untrusted() to maintain strict instruction/data separation — even if the
  caller forgets, the system prompt and user turn are structurally distinct.
"""
from __future__ import annotations

import textwrap
from dataclasses import dataclass, field
from typing import Optional

# ---------------------------------------------------------------------------
# Temperature strategy (Chapter 1, §2.7)
# ---------------------------------------------------------------------------

# Tasks that produce structured/deterministic output must use T=0.0.
_DETERMINISTIC_TASKS = frozenset({
    "classification",
    "tagging",
    "bulk_extract",
    "json_generation",
    "json_extraction",
    "sql_generation",
    "code_generation",
    "grading",
    "scoring",
    "entity_extraction",
    "schema_validation",
    "evaluation",
    "judge",
    "safety_review",
})

# Tasks that benefit from creative variance use T=0.7.
_CREATIVE_TASKS = frozenset({
    "ideation",
    "brainstorm",
    "synthetic_data",
    "cover_letter_draft",
    "creative_writing",
    "variation_generation",
})


def temperature_for_task(task_kind: str, default: float = 0.3) -> float:
    """Return the canonical temperature for a named task kind.

    ponytail: callers should prefer this over hard-coding a float so that
    changing the policy in one place propagates everywhere automatically.
    Returns the explicit default only for interactive/conversational tasks
    that are neither deterministic nor creative (e.g. 'chat', 'summarize').
    """
    k = (task_kind or "").strip().lower()
    if k in _DETERMINISTIC_TASKS:
        return 0.0
    if k in _CREATIVE_TASKS:
        return 0.7
    return default


# ---------------------------------------------------------------------------
# Instruction/Data Separation (Chapter 3, §3.4.1)
# ---------------------------------------------------------------------------

_UNTRUSTED_OPEN = "<user_input>"
_UNTRUSTED_CLOSE = "</user_input>"


def wrap_untrusted(text: str) -> str:
    """Wrap any user-controlled text in XML delimiters for strict separation.

    ponytail: the model's safety training already distinguishes <user_input>
    from instruction context, making prompt-injection attacks significantly
    harder.  This is applied at the boundary closest to user input — never
    strip these tags downstream.
    """
    return f"{_UNTRUSTED_OPEN}\n{text}\n{_UNTRUSTED_CLOSE}"


# ---------------------------------------------------------------------------
# Prompt specification dataclass
# ---------------------------------------------------------------------------

@dataclass
class PromptSpec:
    """Complete specification for a structured production prompt.

    All fields are optional except `instruction`; the builder composes
    them into a coherent (system_message, user_message) pair.
    """
    # Core 4-component structure
    instruction: str
    persona: str = "You are a precise AI assistant for Tayari, a professional career platform."
    context: str = ""
    output_format: str = ""

    # Strategy: Negative Guardrails
    guardrails: list[str] = field(default_factory=list)

    # Strategy: Few-Shot Exemplars
    few_shot_examples: list[dict] = field(default_factory=list)
    # Each example dict: {"input": str, "output": str}

    # Strategy: Chain-of-Thought
    chain_of_thought: bool = False

    # User query (goes into user_message)
    user_query: str = ""

    # Whether to wrap user_query in untrusted delimiters
    untrusted_user_input: bool = True

    # Task kind for temperature resolution
    task_kind: str = "general"


# ---------------------------------------------------------------------------
# Builder
# ---------------------------------------------------------------------------

class PromptBuilder:
    """Assembles a (system_message, user_message) tuple from a PromptSpec."""

    @staticmethod
    def build(spec: PromptSpec) -> tuple[str, str]:
        """Return (system_message, user_message) ready to pass to llm_complete().

        ponytail: the system message carries all structural instructions and
        grounding context; the user message carries only the immediate query
        (optionally wrapped in untrusted delimiters).  This mirrors the OpenAI
        roles model and makes injection analysis straightforward — anything
        outside <user_input> tags is instruction-space.
        """
        system_parts: list[str] = []

        # 1. Persona
        if spec.persona:
            system_parts.append(spec.persona.strip())

        # 2. Instruction
        system_parts.append(f"\nTask:\n{spec.instruction.strip()}")

        # 3. Context enrichment
        if spec.context:
            system_parts.append(f"\nContext:\n{spec.context.strip()}")

        # 4. Few-shot exemplars (Strategy c)
        if spec.few_shot_examples:
            examples_text = "\n".join(
                f"Input: {ex.get('input', '')}\nOutput: {ex.get('output', '')}"
                for ex in spec.few_shot_examples
            )
            system_parts.append(f"\nExamples:\n{examples_text}")

        # 5. Chain-of-Thought prefix (Strategy e)
        if spec.chain_of_thought:
            system_parts.append(
                "\nThink step-by-step before giving your final answer. "
                "Show your reasoning explicitly."
            )

        # 6. Output format constraints
        if spec.output_format:
            system_parts.append(f"\nOutput format:\n{spec.output_format.strip()}")

        # 7. Negative guardrails (Strategy d)
        if spec.guardrails:
            guardrail_lines = "\n".join(f"- {g}" for g in spec.guardrails)
            system_parts.append(f"\nNEVER do the following:\n{guardrail_lines}")

        system_message = "\n".join(system_parts)

        # User message
        if spec.user_query:
            user_body = (
                wrap_untrusted(spec.user_query)
                if spec.untrusted_user_input
                else spec.user_query
            )
        else:
            user_body = ""

        return system_message, user_body

    @staticmethod
    def build_json_extractor(
        instruction: str,
        context: str,
        user_query: str,
        json_schema_description: str,
        guardrails: Optional[list[str]] = None,
    ) -> tuple[str, str]:
        """Convenience builder for deterministic JSON extraction prompts (T=0.0).

        ponytail: structured extraction always uses T=0.0 — callers must not
        override temperature when using this builder.  See temperature_for_task().
        """
        spec = PromptSpec(
            instruction=instruction,
            persona=(
                "You are a precise structured-data extractor. "
                "Output ONLY valid JSON matching the specified schema. "
                "Do not add explanation, markdown fences, or commentary."
            ),
            context=context,
            output_format=f"Return a JSON object matching this schema:\n{json_schema_description}",
            guardrails=guardrails or [
                "Do not include keys not in the schema.",
                "Do not return markdown fences or code blocks.",
                "Do not fabricate values — use null for unknown fields.",
            ],
            user_query=user_query,
            task_kind="json_extraction",
        )
        return PromptBuilder.build(spec)

    @staticmethod
    def build_evaluator_prompt(
        query: str,
        context_chunks: list[str],
        response: str,
        rubric_description: str,
    ) -> tuple[str, str]:
        """Build the LLM-as-a-Judge evaluation prompt (Chapter 2, §3.5.2)."""
        chunks_text = "\n\n---\n\n".join(context_chunks) if context_chunks else "(no context provided)"
        spec = PromptSpec(
            instruction=textwrap.dedent(f"""
                You are an expert AI evaluator assessing the quality of an AI-generated response.
                Evaluate the response against the rubric below. Return a JSON object with integer
                scores (1-5) for each dimension and a brief reasoning string.

                Rubric:
                {rubric_description}
            """).strip(),
            persona="You are an impartial, strict AI quality judge.",
            context=f"User Query:\n{query}\n\nKnowledge Context:\n{chunks_text}",
            output_format=(
                '{"accuracy": <1-5>, "groundedness": <1-5>, "tone_alignment": <1-5>, '
                '"reasoning": "<brief explanation>"}'
            ),
            guardrails=[
                "Score only what is present in the provided context — do not supplement with external knowledge.",
                "Do not award full marks unless the response is genuinely excellent.",
                "Return only the JSON object, no markdown fences.",
            ],
            user_query=f"Response to evaluate:\n{response}",
            untrusted_user_input=False,  # response is AI-generated, not raw user input
            task_kind="judge",
        )
        return PromptBuilder.build(spec)

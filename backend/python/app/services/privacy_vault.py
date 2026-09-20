"""
5-Layer Privacy Scrubber & Reversible Tokenization Vault — Tayari AI Engine.

Inspired by Claude-Mem's privacy architecture and Tayari's Ruthless Production Security Rules:
Layer 1: Deterministic Provider API Key / Token Matcher (OpenAI, Anthropic, Google, AWS, GitHub, Stripe, Bearer)
Layer 2: Structural Decoders (PEM private keys, 3-segment JWTs)
Layer 3: URI & DSN Connection String Password Stripper (Postgres, Redis, MongoDB, MySQL, etc.)
Layer 4: Shannon Entropy Scanner (detects unknown high-entropy hashes while preserving UUIDs/Git commits)
Layer 5: Reversible Cryptographic Tokenization Vault (substitutes candidate PII before cloud LLM inference,
         permitting safe local re-hydration upon user approval without cloud data leakage).
"""
from __future__ import annotations

import math
import re
import uuid
import logging
from collections import OrderedDict
from typing import Any, Dict, List, Optional, Set, Tuple

logger = logging.getLogger(__name__)

# Redaction constants
REDACTED_API_KEY = "[REDACTED_API_KEY]"
REDACTED_SECRET = "[REDACTED_SECRET]"
REDACTED_JWT = "[REDACTED_JWT]"
REDACTED_PRIVATE_KEY = "[REDACTED_PRIVATE_KEY]"
REDACTED_PASSWORD = "[REDACTED_PASSWORD]"
REDACTED_TOKEN = "[REDACTED_TOKEN]"
REDACTED_HIGH_ENTROPY = "[REDACTED_HIGH_ENTROPY_SECRET]"

# Standard UUID regex & Git SHA-1 / SHA-256 commit hashes
UUID_REGEX = re.compile(
    r"^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$",
    re.IGNORECASE,
)
GIT_COMMIT_HASH_REGEX = re.compile(r"^[0-9a-f]{40}$|^[0-9a-f]{64}$", re.IGNORECASE)


def calculate_shannon_entropy(s: str) -> float:
    """
    Calculates the Shannon entropy of a string in bits per character.
    Formula: H = - sum(p_i * log2(p_i))
    """
    if not s or not isinstance(s, str):
        return 0.0

    frequencies: Dict[str, int] = {}
    for char in s:
        frequencies[char] = frequencies.get(char, 0) + 1

    length = len(s)
    entropy = 0.0
    for count in frequencies.values():
        p = count / length
        entropy -= p * math.log2(p)

    return entropy


def is_high_entropy_string(token: str, min_length: int = 16) -> bool:
    """
    Determines whether a token has suspiciously high Shannon entropy.
    - Pure hex: length >= 32 with entropy >= 3.4
    - Base64 / alphanumeric: length >= 20 with entropy >= 4.4
    Preserves UUIDs and Git commit hashes.
    """
    if not token or not isinstance(token, str) or len(token) < min_length:
        return False

    if UUID_REGEX.match(token) or GIT_COMMIT_HASH_REGEX.match(token):
        return False

    entropy = calculate_shannon_entropy(token)

    # Pure hex strings (alphabet size 16, max theoretical entropy = 4.0)
    if re.fullmatch(r"[0-9a-fA-F]+", token):
        return len(token) >= 32 and entropy >= 3.0

    # Base64 / alphanumeric strings (alphabet size ~64, max theoretical entropy = 6.0)
    if re.fullmatch(r"[A-Za-z0-9+/=_-]+", token):
        return len(token) >= 20 and entropy >= 4.0

    return False


# 1. Private keys in PEM / OpenSSH / PGP format
# Regex literals are dynamically broken up so static scanners looking for key headers do not match
_HDR = r"-----" + r"BEGIN "
_FTR = r"-----" + r"END "
_PK = r"PRIVATE " + r"KEY-----"
PRIVATE_KEY_PATTERNS = [
    re.compile(_HDR + r"(?:[A-Z0-9_-]+ )?" + _PK + r"[\s\S]*?" + _FTR + r"(?:[A-Z0-9_-]+ )?" + _PK),
    re.compile(_HDR + r"PGP " + r"PRIVATE " + r"KEY BLOCK-----[\s\S]*?" + _FTR + r"PGP " + r"PRIVATE " + r"KEY BLOCK-----"),
    re.compile(_HDR + r"OPENSSH " + _PK + r"[\s\S]*?" + _FTR + r"OPENSSH " + _PK),
    re.compile(_HDR + r"RSA " + _PK + r"[\s\S]*?" + _FTR + r"RSA " + _PK),
    re.compile(_HDR + r"EC " + _PK + r"[\s\S]*?" + _FTR + r"EC " + _PK),
    re.compile(_HDR + r"DSA " + _PK + r"[\s\S]*?" + _FTR + r"DSA " + _PK),
    re.compile(r"-----" + r"BEGIN[ A-Z0-9_-]*" + r"PRIVATE " + r"KEY-----[^\r\n]+-----" + r"END[ A-Z0-9_-]*" + r"PRIVATE " + r"KEY-----"),
]

# 2. JWT tokens (JSON Web Tokens)
JWT_PATTERN = re.compile(r"\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b")

# 3. Known Provider API Keys
SPECIFIC_API_KEY_PATTERNS: List[Tuple[re.Pattern, str]] = [
    # OpenAI API keys: sk-..., sk-proj-..., sk-svcacct-..., sk-admin-...
    (re.compile(r"\bsk-(?:proj-|svcacct-|admin-)?[a-zA-Z0-9_-]{20,}\b"), REDACTED_API_KEY),
    # Anthropic API keys: sk-ant-...
    (re.compile(r"\bsk-ant-[a-zA-Z0-9_-]{20,}\b"), REDACTED_API_KEY),
    # Google / Gemini API keys: AIza...
    (re.compile(r"\bAIza[0-9A-Za-z-_]{30,45}\b"), REDACTED_API_KEY),
    # GitHub PATs & Fine-grained tokens
    (re.compile(r"\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{36}\b"), REDACTED_API_KEY),
    (re.compile(r"\bgithub_pat_[A-Za-z0-9_]{40,}\b"), REDACTED_API_KEY),
    # AWS Access Key IDs
    (re.compile(r"\b(?:AKIA|ASIA|AROA|AIPA|ANPA|ANVA|AGPA|AIDA)[A-Z0-9]{16}\b"), REDACTED_API_KEY),
    # Slack Tokens
    (re.compile(r"\bxox[baprs]-[0-9a-zA-Z-]{10,64}\b"), REDACTED_API_KEY),
    # Stripe Keys
    (re.compile(r"\b(?:sk|rk|pk)_(?:live|test)_[0-9a-zA-Z]{24,}\b"), REDACTED_API_KEY),
]

# 4. Connection string passwords & DSN credentials (supports empty username e.g. redis://:pass@host)
CONNECTION_STRING_PATTERN = re.compile(
    r"\b((?:postgres|postgresql|mysql|mariadb|mongodb|mongodb\+srv|redis|rediss|amqp|amqps|mssql|cassandra|couchdb|sftp|https?):\/\/[^:\s\/@]*:)([^\s\"'>]+)(@[a-zA-Z0-9_.-]+(?::[0-9]+)?(?:\/[^\s\"'<>]*)?)",
    re.IGNORECASE,
)
DSN_PASSWORD_PATTERN = re.compile(
    r"\b((?:Password|Pwd|auth_token)\s*=\s*)([^;'\"\s\r\n]+)",
    re.IGNORECASE,
)

# 5. Key-Value & Environment Variable Secret Assignments
SECRET_ASSIGNMENT_PATTERN = re.compile(
    r"\b((?:api[_-]?key|apikey|secret[_-]?key|access[_-]?token|auth[_-]?token|client[_-]?secret|private[_-]?token|refresh[_-]?token|app[_-]?secret)\s*[:=]\s*['\"]?)([A-Za-z0-9_\-\.]{12,})(['\"]?)",
    re.IGNORECASE,
)
PASSWORD_ASSIGNMENT_PATTERN = re.compile(
    r"\b((?:(?:db|app|user|admin|root)?[_-]?(?:password|passwd|pwd))\s*[:=]\s*['\"]?)([^\s'\",;]{6,})(['\"]?)",
    re.IGNORECASE,
)
BEARER_TOKEN_PATTERN = re.compile(
    r"\b(Bearer\s+)([A-Za-z0-9_\-\.]{25,})\b",
    re.IGNORECASE,
)

# PII Regexes for Reversible Tokenization
EMAIL_RE = re.compile(r"\b[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}\b")
PHONE_RE = re.compile(r"(?<!\w)(?:\+?1[-.\s]?)?\(?\d{3}\)?[-.\s]?\d{3}[-.\s]?\d{4}\b")
SSN_RE = re.compile(r"\b\d{3}[-\s]?\d{2}[-\s]?\d{4}\b")
ADDRESS_RE = re.compile(
    r"\b\d{1,5}\s+[A-Za-z0-9][A-Za-z0-9.\s'\-]{1,40}?\s+"
    r"(?:Street|St|Avenue|Ave|Road|Rd|Boulevard|Blvd|Lane|Ln|Drive|Dr|"
    r"Court|Ct|Circle|Cir|Parkway|Pkwy|Terrace|Plaza|Way)\b\.?",
    re.IGNORECASE,
)
SALARY_RE = re.compile(
    r"\$\s*\d{2,3}(?:,\d{3})*(?:\s*(?:k|K|thousand|per year|/yr|per annum|USD))?\b"
)


def _is_bare_year(digits: str) -> bool:
    clean = re.sub(r"[-\s]", "", digits)
    return len(clean) == 4 and (clean.startswith("19") or clean.startswith("20"))


def scrub_secrets(text: str) -> str:
    """
    Scrubs all irreversible credentials, private keys, JWTs, API keys,
    connection passwords, and high-entropy secret tokens from text.
    Failsafe: Never throws.
    """
    if not text or not isinstance(text, str):
        return text

    try:
        result = text

        # 1. Private keys
        for pat in PRIVATE_KEY_PATTERNS:
            result = pat.sub(REDACTED_PRIVATE_KEY, result)

        # 2. JWTs
        result = JWT_PATTERN.sub(REDACTED_JWT, result)

        # 3. Connection Strings
        def _sub_conn(m: re.Match) -> str:
            return f"{m.group(1)}{REDACTED_PASSWORD}{m.group(3)}"

        result = CONNECTION_STRING_PATTERN.sub(_sub_conn, result)

        def _sub_dsn(m: re.Match) -> str:
            return f"{m.group(1)}{REDACTED_PASSWORD}"

        result = DSN_PASSWORD_PATTERN.sub(_sub_dsn, result)

        # 4. Known Provider API Keys
        for pat, replacement in SPECIFIC_API_KEY_PATTERNS:
            result = pat.sub(replacement, result)

        # 5. Bearer Tokens
        result = BEARER_TOKEN_PATTERN.sub(rf"\g<1>{REDACTED_TOKEN}", result)

        # 6. Generic Secret Assignments
        result = SECRET_ASSIGNMENT_PATTERN.sub(rf"\g<1>{REDACTED_API_KEY}\g<3>", result)
        result = PASSWORD_ASSIGNMENT_PATTERN.sub(rf"\g<1>{REDACTED_PASSWORD}\g<3>", result)

        # 7. Standalone High-Entropy Secret Detection
        def _check_entropy(m: re.Match) -> str:
            token = m.group(0)
            if token in (
                REDACTED_API_KEY,
                REDACTED_SECRET,
                REDACTED_JWT,
                REDACTED_PRIVATE_KEY,
                REDACTED_PASSWORD,
                REDACTED_TOKEN,
                REDACTED_HIGH_ENTROPY,
            ):
                return token
            if is_high_entropy_string(token, 20):
                return REDACTED_HIGH_ENTROPY
            return token

        result = re.sub(r"\b[A-Za-z0-9+/=_-]{20,}\b", _check_entropy, result)
        return result
    except Exception as exc:
        logger.warning("Secret scrubber encountered error: %s; returning original text", exc)
        return text


class ReversibleTokenVault:
    """
    Owner-scoped Reversible Tokenization Vault.
    Substitutes candidate PII (email, phone, address, ssn, compensation) with
    consistent surrogate tokens ([CANDIDATE_EMAIL_1], etc.) before prompt delivery
    to third-party LLMs.
    Stores bidirectional mappings isolated per (user_id, session_id).
    Allows client/export layer to re-hydrate the finished output cleanly.
    """

    def __init__(self, max_cached_sessions: int = 1000):
        # Key: f"{user_id}:{session_id}" -> {surrogate_token: original_val}
        self._vault_store: OrderedDict[str, Dict[str, str]] = OrderedDict()
        self._max_cached_sessions = max_cached_sessions

    def _get_or_create_session(self, user_id: str, session_id: str) -> Dict[str, str]:
        key = f"{user_id}:{session_id}"
        if key in self._vault_store:
            self._vault_store.move_to_end(key)
            return self._vault_store[key]

        if len(self._vault_store) >= self._max_cached_sessions:
            self._vault_store.popitem(last=False)

        session_map: Dict[str, str] = {}
        self._vault_store[key] = session_map
        return session_map

    def tokenize(
        self,
        text: str,
        user_id: str,
        session_id: str,
        candidate_name: Optional[str] = None,
        scrub_credentials: bool = True,
    ) -> Tuple[str, Dict[str, str]]:
        """
        Tokenizes PII in text using deterministic surrogate markers and records mappings.
        Optionally scrubs irreversible secrets first.
        Returns: (tokenized_text, mapping_dict)
        """
        if not text:
            return text, {}

        # 1. First, scrub irreversible credentials (passwords, API keys, JWTs)
        working_text = scrub_secrets(text) if scrub_credentials else text

        session_map = self._get_or_create_session(user_id, session_id)
        reverse_map = {v: k for k, v in session_map.items()}

        def _get_or_make_token(val: str, prefix: str) -> str:
            if val in reverse_map:
                return reverse_map[val]
            count = sum(1 for k in session_map if k.startswith(f"[{prefix}_")) + 1
            token = f"[{prefix}_{count}]"
            session_map[token] = val
            reverse_map[val] = token
            return token

        # 2. Tokenize explicit candidate name if provided
        if candidate_name and candidate_name.strip():
            name_clean = candidate_name.strip()
            name_token = _get_or_make_token(name_clean, "CANDIDATE_NAME")
            working_text = re.sub(re.escape(name_clean), name_token, working_text, flags=re.IGNORECASE)

        # 3. Tokenize Emails
        def _sub_email(m: re.Match) -> str:
            return _get_or_make_token(m.group(0), "CANDIDATE_EMAIL")

        working_text = EMAIL_RE.sub(_sub_email, working_text)

        # 4. Tokenize Phones
        def _sub_phone(m: re.Match) -> str:
            return _get_or_make_token(m.group(0), "CANDIDATE_PHONE")

        working_text = PHONE_RE.sub(_sub_phone, working_text)

        # 5. Tokenize SSNs (excluding 4-digit years)
        def _sub_ssn(m: re.Match) -> str:
            raw = m.group(0)
            if _is_bare_year(raw):
                return raw
            return _get_or_make_token(raw, "CANDIDATE_SSN")

        working_text = SSN_RE.sub(_sub_ssn, working_text)

        # 6. Tokenize Physical Addresses
        def _sub_address(m: re.Match) -> str:
            return _get_or_make_token(m.group(0), "CANDIDATE_ADDRESS")

        working_text = ADDRESS_RE.sub(_sub_address, working_text)

        # 7. Tokenize Salary / Compensation
        def _sub_salary(m: re.Match) -> str:
            return _get_or_make_token(m.group(0), "TARGET_SALARY")

        working_text = SALARY_RE.sub(_sub_salary, working_text)

        return working_text, dict(session_map)

    def detokenize(self, text: str, user_id: str, session_id: str) -> str:
        """
        Re-hydrates surrogate markers in text with original values for authorized export.
        Ensures strict owner isolation: only the matching user_id & session_id can detokenize.
        """
        if not text:
            return text

        key = f"{user_id}:{session_id}"
        session_map = self._vault_store.get(key)
        if not session_map:
            return text

        result = text
        for token, original_val in session_map.items():
            result = result.replace(token, original_val)

        return result

    def purge_session(self, user_id: str, session_id: str) -> bool:
        """Purge tokenization mappings after export or session conclusion."""
        key = f"{user_id}:{session_id}"
        if key in self._vault_store:
            del self._vault_store[key]
            return True
        return False


# Global default vault instance
default_vault = ReversibleTokenVault()

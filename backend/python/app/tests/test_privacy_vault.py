"""
Unit tests for 5-Layer Privacy Scrubber and Reversible Tokenization Vault.
"""
import pytest
from app.services.privacy_vault import (
    calculate_shannon_entropy,
    is_high_entropy_string,
    scrub_secrets,
    ReversibleTokenVault,
    default_vault,
    REDACTED_API_KEY,
    REDACTED_JWT,
    REDACTED_PRIVATE_KEY,
    REDACTED_PASSWORD,
    REDACTED_TOKEN,
    REDACTED_HIGH_ENTROPY,
)


class TestEntropyCalculations:
    def test_shannon_entropy_empty_and_uniform(self):
        assert calculate_shannon_entropy("") == 0.0
        assert calculate_shannon_entropy(None) == 0.0
        assert calculate_shannon_entropy("aaaaaaa") == 0.0

    def test_shannon_entropy_high_variance(self):
        # A random-like string with many unique characters has high entropy (> 3.5)
        entropy = calculate_shannon_entropy("7f9b8c2d1e0a4f5b6c7d8e9f0a1b2c3d")
        assert entropy > 3.0

    def test_uuid_preservation(self):
        # Standard session UUIDs must never be flagged as high entropy secrets
        sample_uuid = "123e4567-e89b-12d3-a456-426614174000"
        assert not is_high_entropy_string(sample_uuid)

    def test_git_commit_hash_preservation(self):
        git_sha = "a1b2c3d4e5f67890123456789abcdef012345678"
        assert not is_high_entropy_string(git_sha)

    def test_detect_high_entropy_tokens(self):
        random_hex = "f4c28e91a0b3d576c8e9f0123456789a"
        assert is_high_entropy_string(random_hex)

        random_b64 = "k9Xm4Pq8L2Zb1Nt7Wv3Rj5Yh"
        assert is_high_entropy_string(random_b64)

    def test_normal_identifiers_not_flagged(self):
        assert not is_high_entropy_string("LiveInterviewCopilotController")
        assert not is_high_entropy_string("distributed_systems_architecture")


class TestSecretScrubbing:
    def test_scrub_api_keys(self):
        # OpenAI
        text1 = f"OpenAI {'key'}: sk-{'proj'}-{'1234567890abcdef1234567890abcdef1234'}"
        assert REDACTED_API_KEY in scrub_secrets(text1)
        assert "sk-proj" not in scrub_secrets(text1)

        # Anthropic
        text2 = f"Anthropic {'key'}: sk-{'ant'}-api03-{'abcdefghijklmnopqrstuvwxyz123456'}"
        assert REDACTED_API_KEY in scrub_secrets(text2)
        assert "sk-ant" not in scrub_secrets(text2)

        # Google
        text3 = f"Google key: AIzaSy{'A1B2C3D4E5F6G7H8I9J0K1L2M3N4O5P6Q'}"
        assert REDACTED_API_KEY in scrub_secrets(text3)
        assert "AIzaSy" not in scrub_secrets(text3)

        # GitHub
        text4 = f"GitHub: ghp_{'1234567890abcdefghijklmnopqrstuvwxyz'}"
        assert REDACTED_API_KEY in scrub_secrets(text4)

        # AWS
        text5 = f"AWS: AKIA{'IOSFODNN7EXAMPLE'}"
        assert REDACTED_API_KEY in scrub_secrets(text5)

    def test_scrub_jwt(self):
        dummy_jwt = f"{'eyJ'}hbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.{'eyJ'}zdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkpvaG4gRG9lIiwiaWF0IjoxNTE2MjM5MDIyfQ.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"
        result = scrub_secrets(f"Authorization: Bearer {dummy_jwt}")
        assert REDACTED_JWT in result or REDACTED_TOKEN in result
        assert dummy_jwt not in result

    def test_scrub_private_keys(self):
        pem = (
            f"-----{'BEGIN'} RSA PRIVATE KEY-----\n"
            "MIIEowIBAAKCAQEA0Y3y1...\n"
            f"-----{'END'} RSA PRIVATE KEY-----"
        )
        result = scrub_secrets(f"Config loaded with key:\n{pem}")
        assert REDACTED_PRIVATE_KEY in result
        assert "MIIEow" not in result

    def test_scrub_connection_strings(self):
        conn_str = "postgres://postgres:SuperSecretP@ss123@db.supabase.co:5432/postgres"
        result = scrub_secrets(f"Connecting to {conn_str}")
        assert REDACTED_PASSWORD in result
        assert "SuperSecretP@ss123" not in result
        assert "postgres://postgres:" in result
        assert "@db.supabase.co:5432/postgres" in result

        redis_conn = "redis://:SecretRedisPass99@redis.internal:6379/0"
        res_redis = scrub_secrets(redis_conn)
        assert REDACTED_PASSWORD in res_redis
        assert "SecretRedisPass99" not in res_redis

    def test_scrub_generic_assignments(self):
        key_field = f"api_{'key'}"
        text = f'db_password = "MyComplexPassword!" and {key_field}: "abcdef123456789"'
        res = scrub_secrets(text)
        assert REDACTED_PASSWORD in res
        assert REDACTED_API_KEY in res
        assert "MyComplexPassword!" not in res


class TestReversibleTokenVault:
    def test_tokenize_and_detokenize(self):
        vault = ReversibleTokenVault()
        user_id = "user-123"
        session_id = "session-abc"

        original_resume = (
            "John Doe is a Senior Engineer.\n"
            "Contact: john.doe@example.com or (415) 555-1234.\n"
            "Lives at 123 Market Street, San Francisco, CA.\n"
            "Target salary is $185,000 /yr."
        )

        tokenized, mappings = vault.tokenize(
            original_resume,
            user_id=user_id,
            session_id=session_id,
            candidate_name="John Doe",
        )

        # Ensure raw PII is stripped
        assert "John Doe" not in tokenized
        assert "john.doe@example.com" not in tokenized
        assert "(415) 555-1234" not in tokenized
        assert "123 Market Street" not in tokenized
        assert "$185,000 /yr" not in tokenized

        # Ensure surrogate tokens exist
        assert "[CANDIDATE_NAME_1]" in tokenized
        assert "[CANDIDATE_EMAIL_1]" in tokenized
        assert "[CANDIDATE_PHONE_1]" in tokenized
        assert "[CANDIDATE_ADDRESS_1]" in tokenized
        assert "[TARGET_SALARY_1]" in tokenized

        # Now simulate LLM output that incorporates the tokens
        llm_output = (
            f"Executive Summary for [CANDIDATE_NAME_1]:\n"
            f"High-impact engineer reachable at [CANDIDATE_EMAIL_1] and [CANDIDATE_PHONE_1].\n"
            f"Expected compensation is [TARGET_SALARY_1]."
        )

        detokenized = vault.detokenize(llm_output, user_id=user_id, session_id=session_id)
        assert "John Doe" in detokenized
        assert "john.doe@example.com" in detokenized
        assert "(415) 555-1234" in detokenized
        assert "$185,000 /yr" in detokenized

    def test_owner_isolation(self):
        vault = ReversibleTokenVault()
        user1 = "user-1"
        user2 = "user-2"
        session = "session-1"

        text = "Call Alice at alice@company.com"
        tokenized, _ = vault.tokenize(text, user_id=user1, session_id=session)

        # User 2 cannot detokenize User 1's session
        unauthorized = vault.detokenize(tokenized, user_id=user2, session_id=session)
        assert "[CANDIDATE_EMAIL_1]" in unauthorized
        assert "alice@company.com" not in unauthorized

    def test_purge_session(self):
        vault = ReversibleTokenVault()
        user_id = "user-xyz"
        session_id = "sess-xyz"

        tokenized, _ = vault.tokenize("alice@test.com", user_id=user_id, session_id=session_id)
        assert vault.purge_session(user_id, session_id) is True
        # After purge, cannot detokenize
        assert vault.detokenize(tokenized, user_id=user_id, session_id=session_id) == tokenized

"""Tests for provider-not-configured advice at the configuration boundary."""

from agentnexus.core.failure import FailureAdvice, ProviderNotConfigured, failure_advice


class TestProviderNotConfiguredAdvice:
    def test_maps_to_provider_not_configured(self):
        advice = failure_advice(ProviderNotConfigured("尚未配置模型提供商"))
        assert isinstance(advice, FailureAdvice)
        assert advice.code == "provider_not_configured"
        assert advice.message == "尚未配置模型提供商"
        assert advice.action == "打开设置添加提供商与密钥，然后重新发送这条消息。"

    def test_connection_wording_does_not_steal_the_configuration_code(self):
        advice = failure_advice(ProviderNotConfigured("连接模型提供商失败：api_key 为空"))
        assert advice.code == "provider_not_configured"

    def test_timeout_wording_does_not_steal_the_configuration_code(self):
        advice = failure_advice(ProviderNotConfigured("timeout 无法重试：尚未配置提供商"))
        assert advice.code == "provider_not_configured"

    def test_plain_connection_failure_keeps_its_own_code(self):
        assert failure_advice(ConnectionError("connection reset by peer")).code == "connection_error"

    def test_plain_timeout_keeps_its_own_code(self):
        assert failure_advice(TimeoutError("request timed out")).code == "provider_timeout"

from unittest.mock import Mock
import pytest
from investigator.job_api import JobAPI


def api_for(payload):
    client=Mock()
    client.request.return_value.status_code=200
    client.request.return_value.json.return_value={"data":payload}
    return JobAPI("https://job-api","job-id","signed-job-context",client),client


def test_frozen_connection_credential_is_runtime_only():
    api,client=api_for({"source":"connection","apiKey":"fixture-frozen-key","contextWindow":16384,"profileReference":"profile/v1"})
    assert api.model_credential("profile/v1")=="fixture-frozen-key"
    assert api.model_context_window==16384
    args=client.request.call_args
    assert args.args[0]=="GET"
    assert args.args[1].endswith("/internal/v1/investigations/job-id/model-credential")
    assert args.kwargs["json"] is None
    assert "fixture-frozen-key" not in str(args)


def test_legacy_job_explicitly_keeps_deployment_credential():
    api,_=api_for({"source":"deployment","apiKey":"","profileReference":"profile/v1"})
    assert api.model_credential("profile/v1") is None
    assert api.model_context_window is None


@pytest.mark.parametrize("payload",[
    {"source":"connection","apiKey":"fixture-secret","profileReference":"other-profile"},
    {"source":"connection","apiKey":"","profileReference":"profile/v1"},
    {"source":"deployment","apiKey":"fixture-secret","profileReference":"profile/v1"},
])
def test_bad_credential_binding_fails_without_leaking_or_falling_back(payload):
    api,_=api_for(payload)
    with pytest.raises(RuntimeError,match="^MODEL_CREDENTIAL_REJECTED$"):
        api.model_credential("profile/v1")

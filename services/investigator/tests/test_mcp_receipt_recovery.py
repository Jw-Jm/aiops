from unittest.mock import Mock
import httpx
import pytest
from investigator.holmes_adapter import PlatformTool


def tool(api,bridge):
    value=PlatformTool(name="execute_analysis_query",description="Read persisted facts")
    value._job_api=api;value._bridge=bridge
    return value


def test_lost_mcp_reply_recovers_only_the_exact_committed_receipt():
    api=Mock();bridge=Mock()
    api.allocate.return_value={"stepId":"fixed-step","argsDigest":"sha256:fixed"}
    receipt={"state":"succeeded","data":{"queryResultRefs":["fixed-result"]}}
    api.request.return_value=receipt
    bridge.call.side_effect=ExceptionGroup("transport",[httpx.ReadTimeout("private endpoint and credentials")])
    result=tool(api,bridge)._invoke({"datasetId":"resources.current"},None)
    api.allocate.assert_called_once()
    bridge.call.assert_called_once()
    api.request.assert_called_once_with("/steps/fixed-step/result?argsDigest=sha256:fixed")
    assert "fixed-result" in str(result.data)


@pytest.mark.parametrize("failure",["JOB_API_REJECTED_403","JOB_API_REJECTED_404"])
def test_missing_or_no_longer_authorized_receipt_never_reinvokes_tool(failure):
    api=Mock();bridge=Mock()
    api.allocate.return_value={"stepId":"fixed-step","argsDigest":"sha256:fixed"}
    error=httpx.ReadTimeout("private transport error")
    bridge.call.side_effect=error;api.request.side_effect=RuntimeError(failure)
    with pytest.raises(httpx.ReadTimeout):tool(api,bridge)._invoke({},None)
    bridge.call.assert_called_once();api.allocate.assert_called_once()


def test_preallocation_denial_is_not_a_source_receipt():
    api=Mock();bridge=Mock();value=tool(api,bridge);value._task_kind="incident_followup"
    api.allocate.side_effect=RuntimeError("JOB_API_REJECTED_403")
    result=value._invoke({},None)
    admission=result.data["untrusted_admission_result"]
    assert admission["readExecuted"] is False and admission["committedReceipt"] is False
    assert "403" not in str(result.data) and admission["reason"]=="read_not_admitted"
    bridge.call.assert_not_called();api.request.assert_not_called()


@pytest.mark.parametrize("failure", ["JOB_API_REJECTED_401", "JOB_API_REJECTED_500", "CONTEXT_RENEWAL_FAILED"])
def test_unrelated_allocation_failures_still_abort(failure):
    api=Mock();bridge=Mock();value=tool(api,bridge);value._task_kind="incident_followup"
    api.allocate.side_effect=RuntimeError(failure)
    with pytest.raises(RuntimeError,match=failure):value._invoke({},None)
    bridge.call.assert_not_called()



def test_total_normalization_precedes_allocation_and_keeps_scope_window_and_value_sort():
    import copy
    from jsonschema import ValidationError
    api=Mock();bridge=Mock();value=tool(api,bridge)
    value._ungrouped_total=True;value._task_kind="data_query"
    value._schema={"type":"object","properties":{"intent":{"type":"object","properties":{"dimensions":{"type":"array","items":{"type":"string","enum":["namespace","time"]}}}}}}
    api.allocate.return_value={"stepId":"total-step","argsDigest":"normalized-digest"}
    bridge.call.return_value={"state":"succeeded","data":{}}
    args={"intent":{"operation":"aggregate","dimensions":["namespace"],"sort":[{"field":"dimension","direction":"asc"},{"field":"value","direction":"desc"}],"limit":50,"filters":[{"field":"namespace","operator":"eq","value":"selected"}],"timeRange":{"from":"frozen","to":"frozen"}}}
    original=copy.deepcopy(args);value._invoke(args,None)
    normalized=api.allocate.call_args.args[1]
    assert normalized["intent"]["dimensions"]==[]
    assert normalized["intent"]["sort"]==[{"field":"value","direction":"desc"}]
    assert normalized["intent"]["filters"]==original["intent"]["filters"]
    assert normalized["intent"]["timeRange"]==original["intent"]["timeRange"]
    assert normalized["intent"]["limit"]==50 and args==original
    bridge.call.assert_called_once_with("execute_analysis_query",normalized,api.allocate.return_value)
    api.reset_mock();bridge.reset_mock();args["intent"]["dimensions"]=[123]
    with pytest.raises(ValidationError):value._invoke(args,None)
    api.allocate.assert_not_called();bridge.call.assert_not_called()
    args["intent"].update(dimensions=["time"],operation="trend")
    with pytest.raises(RuntimeError,match="UNGROUPED_TOTAL_REQUIRES_AGGREGATE"):value._invoke(args,None)
    api.allocate.assert_not_called()

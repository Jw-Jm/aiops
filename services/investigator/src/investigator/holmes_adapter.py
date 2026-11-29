import asyncio
import copy
import json
from jsonschema import Draft202012Validator, ValidationError
from pydantic import PrivateAttr
from mcp import ClientSession
from mcp.client.streamable_http import streamable_http_client
from holmes.core.tools import Tool, Toolset, ToolsetStatusEnum, StructuredToolResult, StructuredToolResultStatus
from holmes.core.tools_utils.tool_executor import ToolExecutor
from holmes.core.tool_calling_llm import ToolCallingLLM
from holmes.core.truncation.input_context_window_limiter import CompactionInsufficientError
from .budget import BudgetedLLM, ModelCallError
from .prompt_binding import messages, OUTPUT_JSON_SCHEMA, OUTPUT_SCHEMA_INSTRUCTION
from .redaction import sanitize

class PlatformTool(Tool):
    _schema: dict = PrivateAttr()
    _job_api: object = PrivateAttr()
    _bridge: object = PrivateAttr()
    _task_kind: str = PrivateAttr(default="")
    _window_roles: list[str] | None = PrivateAttr(default=None)
    _ungrouped_total: bool = PrivateAttr(default=False)

    def get_openai_format(self):
        parameters={key:value for key,value in self._schema.items() if key not in ("$id","$schema","x-tool-contract")}
        if self._task_kind=="data_query" and self.name=="execute_analysis_query":
            # Query scope is already frozen; resource overrides belong to investigations.
            parameters["properties"]={key:value for key,value in parameters.get("properties",{}).items() if key not in ("canonicalId","windowRole")}
            if self._ungrouped_total:
                intent = copy.deepcopy(parameters["properties"]["intent"])
                intent["properties"]["dimensions"] = {"type": "array", "items": {"type": "string"}, "maxItems": 0}
                intent["properties"]["operation"] = {"type": "string", "enum": ["aggregate"]}
                parameters["properties"]["intent"] = intent
        elif self.name in ("execute_analysis_query", "resource_history", "resource_changes", "resource_findings") and self._window_roles is not None:
            parameters["properties"]=dict(parameters.get("properties",{}))
            if self._window_roles:
                parameters["properties"]["windowRole"]={"enum":self._window_roles}
            else:
                parameters["properties"].pop("windowRole",None)
        # Legacy output metadata references private contracts, not tool inputs.
        if "x-tool-contract" in self._schema and "$defs" in parameters:
            definitions={key:value for key,value in parameters["$defs"].items() if key!="output"}
            if definitions:parameters["$defs"]=definitions
            else:parameters.pop("$defs")
        return {"type":"function","function":{"name":self.name,"description":self.description,"parameters":parameters}}

    def get_parameterized_one_liner(self, params):
        return self.name

    def _invoke(self, params, context):
        if self._ungrouped_total and self.name == "execute_analysis_query" and isinstance(params, dict) and isinstance(params.get("intent"), dict):
            Draft202012Validator(self._schema).validate(params)
            intent = params["intent"]
            if intent.get("operation") != "aggregate":
                raise RuntimeError("UNGROUPED_TOTAL_REQUIRES_AGGREGATE")
            if isinstance(intent.get("dimensions"), list):
                # Normalize before allocation so argsDigest, execution and receipt agree.
                params = copy.deepcopy(params)
                params["intent"]["dimensions"] = []
                if isinstance(intent.get("sort"), list):
                    params["intent"]["sort"] = [item for item in intent["sort"] if not isinstance(item, dict) or item.get("field") != "dimension"]
        try:
            allocation=self._job_api.allocate(self.name,params)
        except RuntimeError as error:
            if not self._task_kind or str(error) != "JOB_API_REJECTED_403": raise
            # No Step exists: this is admission, never a source-read receipt.
            return StructuredToolResult(status=StructuredToolResultStatus.ERROR, data={"untrusted_admission_result": {
                "tool": self.name, "readExecuted": False, "committedReceipt": False,
                "reason": "read_not_admitted", "instruction": "未准入，未执行来源读取；没有持久回执，不能声称日志来源返回失败或HTTP错误。"}})
        if allocation.get("committed"):
            result=self._job_api.request("/steps/"+allocation["stepId"]+"/result?argsDigest="+allocation["argsDigest"])
        else:
            try:
                result=self._bridge.call(self.name,params,allocation)
            except Exception as transport_error:
                # A lost MCP reply may follow a durable settlement. Re-read that
                # exact authorized receipt; never allocate or invoke a second call.
                try:
                    result=self._job_api.request("/steps/"+allocation["stepId"]+"/result?argsDigest="+allocation["argsDigest"])
                except Exception:
                    raise transport_error
        from .assistant_binding import model_tool_result
        return StructuredToolResult(status=StructuredToolResultStatus.ERROR if result.get("state")=="failed" else StructuredToolResultStatus.SUCCESS,
                                    data={"untrusted_tool_result":model_tool_result(self.name, result)})

def investigate(job, model, job_api, bridge, api_key_file="/run/secrets/model-api-key"):
    tools=[]
    for definition in bridge.catalog():
        if definition.name=="query_kubevirt":continue
        tool=PlatformTool(name=definition.name,description=definition.description or definition.name)
        tool._schema=definition.inputSchema
        tool._job_api=job_api
        tool._bridge=bridge
        tool._task_kind=job.get("assistant",{}).get("taskKind","")
        tools.append(tool)
    toolset=Toolset(name="platform",description="Platform read-only semantic MCP",tools=tools,
                    enabled=True,status=ToolsetStatusEnum.ENABLED)
    from .assistant_binding import is_assistant, messages as assistant_messages, output_schema as assistant_schema, output_schema_for_steps, committed_reads, query_required, required_query_tool, evidence_reads_required, model_tool_names
    assistant=is_assistant(job)
    steps=job_api.request("/steps")
    if assistant and not any(step["state"] == "succeeded" and step["toolName"] == "get_assistant_context" for step in steps):
        # The model may ignore named tool_choice; ground it through the same
        # admitted MCP/Step path before asking it to interpret the request.
        context_tool=next((tool for tool in tools if tool.name == "get_assistant_context"), None)
        if context_tool is None: raise RuntimeError("INITIAL_CONTEXT_TOOL_UNAVAILABLE")
        result=context_tool._invoke({}, None)
        if result.status != StructuredToolResultStatus.SUCCESS: raise RuntimeError("ASSISTANT_CONTEXT_UNAVAILABLE")
        steps=job_api.request("/steps")
        if not any(step["state"] == "succeeded" and step["toolName"] == "get_assistant_context" for step in steps):
            raise RuntimeError("ASSISTANT_CONTEXT_UNAVAILABLE")
    if assistant:
        context=next(step["result"].get("data",{}) for step in steps if step["state"]=="succeeded" and step["toolName"]=="get_assistant_context")
        from .assistant_binding import ungrouped_total_requested
        windows=context.get("faultChainEvaluationRequest") or {}
        for tool in tools:
            tool._window_roles=[role for role in ("fault","baseline","recovery") if windows.get(role)]
            tool._ungrouped_total = job["assistant"]["taskKind"] == "data_query" and ungrouped_total_requested(context)
        if context.get("truncated"):
            raise ModelCallError("MODEL_CONTEXT_LIMIT")
        reads=[]
        if evidence_reads_required(context) and job["assistant"]["taskKind"]=="incident_followup":
            reads=[("get_incident_context",{"incidentId":job["incidentId"]}),("get_formal_references",{})]
        request=context.get("faultChainEvaluationRequest")
        if evidence_reads_required(context) and request and job["assistant"].get("catalogVersion")=="assistant-tools/v2":
            from .fault_chain import primary_resource_requests
            reads.append(("get_resource_context", {"canonicalId": request["targetCanonicalId"], "depth": 1}))
            reads.extend(primary_resource_requests(request["targetCanonicalId"]))
        for name,args in reads:
            tool=next((tool for tool in tools if tool.name==name),None)
            if tool is None:raise RuntimeError("REQUIRED_READ_TOOL_UNAVAILABLE")
            # Allocation reuses committed reads on takeover; a new turn has a new Job.
            tool._invoke(args,None)
        steps=job_api.request("/steps")
        if evidence_reads_required(context) and not request and job["assistant"]["taskKind"] == "incident_followup":
            incident = next((s.get("result", {}).get("data", {}).get("incident", {}) for s in steps if s["toolName"] == "get_incident_context" and s["state"] == "succeeded"), {})
            target = incident.get("resourceCanonicalId")
            if isinstance(target, str) and target:
                tool = next((t for t in tools if t.name == "get_resource_context"), None)
                if tool is None: raise RuntimeError("REQUIRED_READ_TOOL_UNAVAILABLE")
                tool._invoke({"canonicalId": target, "depth": 1}, None)
                steps=job_api.request("/steps")
        if job["assistant"]["taskKind"] in ("resource_troubleshooting", "incident_followup"):
            visible = model_tool_names(context, (tool.name for tool in tools))
            toolset.tools = [tool for tool in tools if tool.name in visible]
    prior=committed_reads(steps) if assistant else [step["result"] for step in steps if step["state"]=="succeeded" and step["toolName"]!="model"]
    if assistant:
        key=job_api.model_credential(job["assistant"]["modelProfileVersion"])
        limit=job_api.model_context_window
        if type(limit) is int:
            if limit>model.contextWindow:raise RuntimeError("MODEL_CREDENTIAL_REJECTED")
            # The admitted profile is the ceiling; the job's user limit may
            # only tighten it. Keep the signed material reference unchanged.
            model=model.model_copy(update={"contextWindow":limit,"outputTokenLimit":min(model.outputTokenLimit,limit-1)})
        llm=model.provider(BudgetedLLM,api_key_file=api_key_file,api_key=key)
        key=None
    else:
        llm=model.provider(BudgetedLLM,api_key_file=api_key_file)
    llm.job_api=job_api
    agent=ToolCallingLLM(tool_executor=ToolExecutor([toolset]),max_steps=8,llm=llm,tool_results_dir=None)
    llm.needs_initial_tools=not bool(prior)
    llm.assistant_task=assistant
    llm.requires_query=assistant and query_required(context,job["assistant"]["taskKind"])
    if assistant:llm.assistant_task_kind=job["assistant"]["taskKind"]
    prompt=assistant_messages(job,prior) if assistant else messages(job,prior)
    schema=assistant_schema() if assistant else OUTPUT_JSON_SCHEMA
    # JSON-mode providers do not receive the schema through response_format.
    # The message must carry the exact dynamic schema the platform validates
    # against: a static copy would let the model fill reference fields the
    # committed-steps schema pins to empty enums.
    def schema_for_validation():
        if not assistant:
            return OUTPUT_JSON_SCHEMA
        return output_schema_for_steps(job_api.request("/steps"), job["assistant"]["taskKind"])
    def current_schema_message():
        return {"role":"system","content":OUTPUT_SCHEMA_INSTRUCTION+json.dumps(schema_for_validation(),separators=(",",":"))}
    schema_message=current_schema_message() if getattr(llm,"structured_output_mode","json_schema")=="json_object" else None
    if schema_message:prompt.append(schema_message)
    response_format={"type":"json_schema","json_schema":{"name":"AssistantAnswer" if assistant else "InvestigationResult","strict":True,"schema":schema}}
    try:
        result=agent.call(messages=prompt,response_format=response_format)
    except CompactionInsufficientError:
        raise ModelCallError("MODEL_CONTEXT_LIMIT") from None
    def decode(text):
        proposal=json.loads(text)
        if assistant:
            from .assistant_binding import ground_observation_summary, ground_read_plan, validate_proposal
            committed = job_api.request("/steps")
            proposal = ground_observation_summary(proposal, committed, job["assistant"]["taskKind"])
            proposal = ground_read_plan(proposal, committed, job["assistant"]["taskKind"])
            validate_proposal(proposal,committed,job["assistant"]["taskKind"])
        return proposal
    try:
        proposal=decode(result.result)
    except (ValueError,TypeError,ValidationError):
        if not assistant:raise RuntimeError("INVALID_MODEL_JSON") from None
        # At most one repair, charged by the same BudgetedLLM/Job admissions.
        # The invalid model text is not promoted into trusted context.
        repair_steps=job_api.request("/steps")
        repair_prior=committed_reads(repair_steps)
        repair_prompt=assistant_messages(job,repair_prior)+[{"role":"user","content":"The previous response was invalid JSON or violated the output/reference schema. Return one object matching the required schema. resourceSourceSteps must be [], faultChainContextRef must be null: the platform attaches its own references. Use only permitted committed references. Historical checks are not checks executed in this Job. Do not copy platform-owned fields from prior answers. Read/source failure codes must come from this Job's failed committed Steps; a preallocation rejection is not an executed source read. If no receipt exists, say the read has no committed receipt, never invent an HTTP or source error."}]
        if schema_message:repair_prompt.append(current_schema_message())
        try:
            repaired=agent.call(messages=repair_prompt,response_format=response_format)
        except CompactionInsufficientError:
            raise ModelCallError("MODEL_CONTEXT_LIMIT") from None
        try:proposal=decode(repaired.result)
        except (ValueError,TypeError,ValidationError):raise ModelCallError("MODEL_OUTPUT_INVALID") from None
    if llm.requires_query and required_query_tool(job_api.request("/steps")):
        proposal["partial"]=True
        proposal["warnings"]=list(dict.fromkeys([*proposal.get("warnings",[]),"query_not_executed"]))
    return sanitize(proposal)

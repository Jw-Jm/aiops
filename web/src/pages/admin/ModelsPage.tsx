import { useEffect, useMemo, useState, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, Button, Input, InputNumber, Select } from "antd";
import {
  createModelConnection,
  getModelConnections,
  testModelConnection,
  updateModelConnection,
} from "../../api/generated/platform";
import type { ModelConnectionViewV1 } from "../../api/generated/models";
import { checked, requestOptions, ApiError } from "../../api/client";
import {
  administrativeWrite,
  useNativeWriteProof,
} from "../../auth/useNativeWriteProof";
import { Note, PageHeader, Surface } from "../../components/v12/primitives";
import { QueryState } from "../../components/QueryState";
import { ConfirmDialog, V12Modal } from "../../components/v12/Layer";
import { list, record, text } from "../../components/data";

const LIMIT = 50;

const taskNames: Record<string, string> = {
  data_query: "AI 问数",
  resource_troubleshooting: "资源排障",
  incident_followup: "故障追问",
};

const failureTexts: Record<string, string> = {
  unreachable: "服务连接失败",
  authentication_failed: "鉴权未通过",
  model_missing: "服务未提供该模型 ID",
  protocol_unsupported: "对话接口不可用",
  timeout: "测试超时",
  context_exceeded: "上下文长度超过实际能力",
};

function formatTokens(value: number | null | undefined): string {
  if (value == null) return "未识别";
  return value.toLocaleString("en-US") + " 词元";
}

type Connection = ModelConnectionViewV1 & Record<string, unknown>;

function connectionTag(connection: Connection): ReactNode {
  const state = text(record(connection.connection).state);
  if (state === "passed")
    return (
      <span className="v12-tag" data-tone="green">
        <i />已连接
      </span>
    );
  if (state === "failed")
    return (
      <span className="v12-tag" data-tone="red">
        <i />连接失败
      </span>
    );
  if (state === "unknown")
    return (
      <span className="v12-tag" data-tone="amber">
        <i />连接未知
      </span>
    );
  return (
    <span className="v12-tag">
      <i />未测试
    </span>
  );
}

function admissionTag(connection: Connection): ReactNode {
  if (text(record(connection.admission).state) === "admitted")
    return (
      <span className="v12-tag" data-tone="purple">
        <i />已准入
      </span>
    );
  return (
    <span className="v12-tag" data-tone="amber">
      <i />未准入
    </span>
  );
}

// The client repeats the frozen server address rule only to give immediate
// feedback; the server validates the same rule again before any request.
function validBaseURL(value: string): boolean {
  if (value.trim() === "https://api.deepseek.com/v1") return true;
  try {
    const u = new URL(value.trim());
    const host = u.hostname;
    const parts = host.split(".").map(Number);
    const private4 =
      parts.length === 4 &&
      parts.every((n) => Number.isInteger(n) && n >= 0 && n <= 255) &&
      (parts[0] === 10 ||
        parts[0] === 127 ||
        (parts[0] === 192 && parts[1] === 168) ||
        (parts[0] === 172 && parts[1] >= 16 && parts[1] <= 31));
    const private6 =
      host === "[::1]" || /^\[(fc|fd)[a-f0-9:]+\]$/i.test(host);
    return (
      ["http:", "https:"].includes(u.protocol) &&
      !u.username &&
      !u.password &&
      !u.search &&
      !u.hash &&
      u.pathname === "/v1" &&
      (private4 || private6 || host.endsWith(".svc.cluster.local"))
    );
  } catch {
    return false;
  }
}

const validModelID = (value: string) =>
  /^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,127}$/.test(value.trim());

type DialogState =
  | { kind: "closed" }
  | { kind: "create" }
  | { kind: "edit"; connection: Connection }
  | { kind: "test"; connection: Connection }
  | { kind: "toggle"; connection: Connection }
  | { kind: "success"; connection: Connection };

export function ModelsPage() {
  const client = useQueryClient();
  const [cursor, setCursor] = useState<string | undefined>();
  const [filter, setFilter] = useState("");
  const [applied, setApplied] = useState("");
  const [dialog, setDialog] = useState<DialogState>({ kind: "closed" });
  const q = useQuery({
    queryKey: ["admin-models", cursor],
    queryFn: ({ signal }) =>
      checked(
        getModelConnections({ limit: LIMIT, cursor }, requestOptions(signal)),
      ),
  });
  const connections = list(record(q.data).data).map(
    (r) => record(r) as unknown as Connection,
  );
  const filtered = useMemo(() => {
    const needle = applied.trim().toLowerCase();
    if (!needle) return connections;
    return connections.filter(
      (c) =>
        text(c.modelID).toLowerCase().includes(needle) ||
        text(c.baseURL).toLowerCase().includes(needle),
    );
  }, [connections, applied]);
  const meta = record(q.data).meta;
  const refresh = () =>
    void client.invalidateQueries({ queryKey: ["admin-models"] });
  const close = () => setDialog({ kind: "closed" });
  return (
    <>
      <PageHeader
        title="模型服务"
        description="配置模型连接并核验状态；完成运行准入后可用于新任务。"
        actions={
          <Button
            type="primary"
            onClick={() => setDialog({ kind: "create" })}
          >
            ＋ 接入模型
          </Button>
        }
      />
      <QueryState
        loading={q.isPending}
        error={q.error}
        retry={() => void q.refetch()}
      >
        <Surface>
          <form
            className="v12-toolbar v12-model-toolbar"
            style={{ marginBottom: 0 }}
            onSubmit={(e) => {
              e.preventDefault();
              setApplied(filter);
            }}
          >
            <Input
              type="search"
              aria-label="搜索模型"
              placeholder="模型 ID 或服务地址"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              style={{ width: 235 }}
            />
            <Button htmlType="submit">搜索</Button>
            <Button type="text" onClick={() => { setFilter(""); setApplied(""); }}>
              重置
            </Button>
          </form>
        </Surface>
        <div className="v12-model-grid">
          {filtered.map((c) => (
            <section key={text(c.connectionId)} className="v12-surface v12-model-card" style={{ marginBottom: 0, padding: 0 }}>
              <div className="v12-card-head">
                <h2>{text(c.modelID)}</h2>
              </div>
              <div className="v12-card-body">
                <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
                  <span className="v12-model-avatar">
                    <svg
                      aria-hidden="true"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="1.55"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      width="16"
                      height="16"
                    >
                      <path d="m12 3 2.6 6.4L21 12l-6.4 2.6L12 21l-2.6-6.4L3 12l6.4-2.6z" />
                    </svg>
                  </span>
                  <span style={{ display: "inline-flex", gap: 6 }}>
                    {connectionTag(c)}
                    {admissionTag(c)}
                  </span>
                </div>
                <hr className="v12-model-rule" />
                <dl className="v12-key-values">
                  <div>
                    <dt>服务地址</dt>
                    <dd>
                      <span className="v12-mono">{text(c.baseURL)}</span>
                    </dd>
                  </div>
                  <div>
                    <dt>模型 ID</dt>
                    <dd>{text(c.modelID)}</dd>
                  </div>
                  <div>
                    <dt>访问凭据</dt>
                    <dd>已配置 · 内容不显示</dd>
                  </div>
                  <div>
                    <dt>上下文长度</dt>
                    <dd>
                      {formatTokens(
                        record(c.contextWindow).value as number | null,
                      )}
                    </dd>
                  </div>
                </dl>
                <p style={{ margin: "14px 0 0", color: "var(--v12-muted)", fontSize: 12 }}>
                  可用于：
                  {text(record(c.admission).state) === "admitted"
                    ? ((record(c.admission).taskKinds as string[] | null) ?? [])
                        .map((t) => taskNames[t] ?? t)
                        .join("、")
                    : "未获运行准入；连接测试不改变准入"}
                </p>
              </div>
              <div className="v12-card-foot">
                <div style={{ display: "flex", gap: 10 }}>
                  <Button size="small" onClick={() => setDialog({ kind: "edit", connection: c })}>
                    编辑配置
                  </Button>
                  <Button size="small" onClick={() => setDialog({ kind: "test", connection: c })}>
                    {c.enabled ? "重新测试" : "测试并启用"}
                  </Button>
                  <Button size="small" type="text" onClick={() => setDialog({ kind: "toggle", connection: c })}>
                    {c.enabled ? "停用" : "启用"}
                  </Button>
                </div>
              </div>
            </section>
          ))}
        </div>
        {filtered.length === 0 && q.isSuccess ? (
          <Surface>
            <div className="v12-empty">
              <h3>暂无匹配模型</h3>
              <p>调整搜索条件，或接入一个模型服务。</p>
            </div>
          </Surface>
        ) : null}
        <details className="v12-implementation">
          <summary>功能实现范围说明</summary>
          <p>
            本页由后端执行真实的连通、鉴权、模型可用性、上下文与任务协议检查；API
            Key 仅保存到受控加密后端，不回显原文。连接通过不等于运行准入：只有与平台已准入材料一致的连接才会用于新任务，已有任务保留创建时固定的配置版本。
          </p>
        </details>
        {cursor || record(meta).nextCursor ? <div className="pagination">
          <Button disabled={!cursor} onClick={() => setCursor(undefined)}>
            回到第一页
          </Button>{" "}
          <Button
            disabled={!record(meta).nextCursor}
            onClick={() => setCursor(text(record(meta).nextCursor))}
          >
            下一页
          </Button>
        </div> : null}
      </QueryState>
      {dialog.kind === "create" || dialog.kind === "edit" ? (
        <ModelForm
          key={dialog.kind === "create" ? "create" : text(dialog.connection.connectionId)}
          connection={dialog.kind === "edit" ? dialog.connection : undefined}
          close={close}
          refresh={refresh}
          onCreated={(created) => setDialog({ kind: "success", connection: created })}
        />
      ) : null}
      {dialog.kind === "test" ? (
        <ModelRetest
          connection={dialog.connection}
          close={close}
          refresh={refresh}
        />
      ) : null}
      {dialog.kind === "toggle" ? (
        <ModelToggle
          connection={dialog.connection}
          close={close}
          refresh={refresh}
        />
      ) : null}
      {dialog.kind === "success" ? (
        <ModelSuccess connection={dialog.connection} close={close} />
      ) : null}
    </>
  );
}

type FormOperation = "create" | "edit";

function ModelForm({
  connection,
  close,
  refresh,
  onCreated,
}: {
  connection?: Connection;
  close: () => void;
  refresh: () => void;
  onCreated: (created: Connection) => void;
}) {
  const operation: FormOperation = connection ? "edit" : "create";
  const [endpoint, setEndpoint] = useState(
    connection ? text(connection.baseURL) : "",
  );
  const [name, setName] = useState(connection ? text(connection.modelID) : "");
  const [credential, setCredential] = useState(
    operation === "edit" ? "keep" : "replace",
  );
  const [apiKey, setApiKey] = useState("");
  const [context, setContext] = useState<number | null>(
    (record(connection?.contextWindow).value as number | null) ?? null,
  );
  const contextTouched = connection
    ? context !== (record(connection.contextWindow).value as number | null)
    : context != null;
  const valid =
    validBaseURL(endpoint) &&
    validModelID(name) &&
    (endpoint.trim() !== "https://api.deepseek.com/v1" || name.trim() === "deepseek-flash") &&
    (credential === "keep" || (apiKey.length >= 8 && apiKey.length <= 4096)) &&
    (context == null || (context >= 1024 && context <= 1000000));
  const credentialValue =
    credential === "replace"
      ? ({ action: "replace", apiKey } as const)
      : ({ action: "keep" } as const);
  const body = {
    baseURL: endpoint.trim(),
    modelID: name.trim(),
    contextWindow: contextTouched || !connection ? context : null,
    credential: credentialValue,
    expectedRevision: connection ? connection.revision : null,
  };
  const path = connection
    ? `/api/v1/admin/model-connections/${text(connection.connectionId)}`
    : "/api/v1/admin/model-connections";
  const proof = useNativeWriteProof(
    valid
      ? administrativeWrite(
          "model_administration",
          operation === "edit" ? "PATCH" : "POST",
          path,
          body,
        )
      : undefined,
    false,
  );
  const submit = useMutation({
    mutationFn: async () => {
      if (operation === "edit")
        return checked(
          updateModelConnection(text(connection!.connectionId), body, {
            ...proof.options(),
          }),
        );
      return checked(createModelConnection(body, proof.options()));
    },
    onSuccess: (result) => {
      refresh();
      if (operation === "create")
        onCreated(record(result).data as Connection);
      else close();
    },
  });
  const testing = submit.isPending;
  const failure = submit.error instanceof ApiError ? submit.error : undefined;
  const failureChecks = failure?.details as
    | { checks?: { name: string; state: string; detail?: string }[] }
    | undefined;
  return (
    <V12Modal
      rootClassName="v12-model-layer"
      open
      title={operation === "edit" ? "编辑模型连接" : "接入模型"}
      onClose={() => close()}
      closeDisabled={testing}
      footer={
        <div className="v12-layer-footer">
          <Button onClick={() => close()} disabled={testing}>
            取消
          </Button>
          <Button
            type="primary"
            data-autofocus
            disabled={!valid || !proof.ready}
            loading={testing}
            onClick={() => submit.mutate()}
          >
            {operation === "edit" ? "测试并保存" : "测试并接入"}
          </Button>
        </div>
      }
    >
      <div
        className="v12-layer-form"
        role="group"
        aria-label="模型连接配置"
        aria-busy={testing}
        style={{ display: "grid", gap: 18 }}
      >
        <div className="v12-field">
          <label htmlFor="modal-f-endpoint">服务地址</label>
          <Input
            id="modal-f-endpoint"
            value={endpoint}
            onChange={(e) => setEndpoint(e.target.value)}
            disabled={testing}
            placeholder="http://127.0.0.1:18081/v1"
          />
          <span className="v12-hint">{endpoint.trim() === "https://api.deepseek.com/v1" ? "当前后端使用受信 DeepSeek 官方 OpenAI 兼容 /v1 服务。" : "当前后端使用内网 OpenAI 兼容 /v1 服务。"}</span>
        </div>
        <div className="v12-field">
          <label htmlFor="modal-f-name">模型 ID</label>
          <Input
            id="modal-f-name"
            value={name}
            onChange={(e) => setName(e.target.value)}
            disabled={testing}
          />
          <span className="v12-hint">填写该服务实际提供的模型名称。</span>
        </div>
        <div style={{ display: "grid", gap: 18 }}>
          <div className="v12-field">
          <label htmlFor="modal-f-credential">访问凭据</label>
            <Select
              id="modal-f-credential"
              value={credential}
              onChange={setCredential}
              disabled={testing}
              options={
                operation === "edit"
                  ? [
                      { value: "keep", label: "当前凭据（已配置）" },
                      { value: "replace", label: "输入新的 API Key" },
                    ]
                  : [{ value: "replace", label: "输入新的 API Key" }]
              }
            />
          </div>
          {credential === "replace" ? (
            <div className="v12-field">
              <label htmlFor="modal-f-apiKey">新的 API Key</label>
              <Input.Password
                id="modal-f-apiKey"
                value={apiKey}
                onChange={(e) => setApiKey(e.target.value)}
                disabled={testing}
                autoComplete="new-password"
                maxLength={4096}
              />
              <span className="v12-hint">仅保存到受控加密后端；不回显原文、不写入审计。</span>
            </div>
          ) : null}
        </div>
        <div className="v12-field">
          <label htmlFor="modal-f-context">上下文长度（词元）</label>
          <InputNumber
            id="modal-f-context"
            value={context}
            onChange={(v) => setContext(v == null ? null : Number(v))}
            disabled={testing}
            min={1024}
            max={1000000}
            step={1}
            placeholder="自动识别"
            style={{ width: "100%" }}
          />
          <span className="v12-hint">留空自动识别；无法识别时需填写，且不能超过服务实际支持的上限。</span>
        </div>
        <div role="status" aria-live="polite">
          {testing ? (
            <Note>正在检查服务连接、访问凭据、模型 ID、上下文与可用任务…</Note>
          ) : null}
          {!testing && failure && failure.status === 409 && failureChecks ? (
            <Alert
              type="warning"
              showIcon
              title="测试未通过，尚未保存本次配置。"
              description={
                <ul style={{ margin: 0, paddingLeft: 18 }}>
                  {(failureChecks.checks ?? [])
                    .filter((c) => c.state === "failed")
                    .map((c) => (
                      <li key={c.name}>
                        {c.detail || "该项检查未通过"}
                      </li>
                    ))}
                </ul>
              }
            />
          ) : null}
          {!testing && failure && failure.status !== 409 ? (
            <QueryState loading={false} error={failure} />
          ) : null}
          {!testing && !failure && !valid && (endpoint || name) ? (
            <Alert
              type="warning"
              showIcon
              title={
                !validBaseURL(endpoint)
                  ? "请输入内网或 .svc.cluster.local 的 /v1 地址；地址不能包含账号、密钥或查询参数。"
                  : !validModelID(name)
                    ? "请输入有效的模型 ID。"
                    : endpoint.trim() === "https://api.deepseek.com/v1" && name.trim() !== "deepseek-flash"
                      ? "受信 DeepSeek 地址仅支持 deepseek-flash。"
                    : credential === "replace" && !(apiKey.length >= 8)
                      ? "请输入新的 API Key。"
                      : "上下文长度应为 1,024 至 1,000,000 的整数，或留空自动识别。"
              }
            />
          ) : null}
        </div>
        {!testing ? proof.verification : null}
        <Note>
          保存前由服务端执行真实连通、鉴权、模型与上下文检查；测试通过不代表运行准入。
        </Note>
      </div>
    </V12Modal>
  );
}

function ModelRetest({
  connection,
  close,
  refresh,
}: {
  connection: Connection;
  close: () => void;
  refresh: () => void;
}) {
  const body = { expectedRevision: connection.revision };
  const proof = useNativeWriteProof(
    administrativeWrite(
      "model_administration",
      "POST",
      `/api/v1/admin/model-connections/${text(connection.connectionId)}:test`,
      body,
    ),
    false,
  );
  const submit = useMutation({
    mutationFn: async () =>
      checked(
        testModelConnection(text(connection.connectionId), body, {
          ...proof.options(),
        }),
      ),
    onSuccess: () => {
      refresh();
    },
  });
  const testResult = record(record(submit.data).data);
  const checks = (testResult.checks ?? []) as unknown as {
    name: string;
    state: string;
    detail?: string;
  }[];
  return (
    <V12Modal
      rootClassName="v12-model-layer"
      open
      title="重新测试"
      onClose={() => close()}
      closeDisabled={submit.isPending}
      footer={
        <div className="v12-layer-footer">
          <Button onClick={() => close()} disabled={submit.isPending}>
            取消
          </Button>
          <Button
            type="primary"
            data-autofocus
            disabled={!proof.ready}
            loading={submit.isPending}
            onClick={() => submit.mutate()}
          >
            开始测试
          </Button>
        </div>
      }
    >
      <dl className="v12-key-values" style={{ marginBottom: 18 }}>
        <div>
          <dt>服务地址</dt>
          <dd>
            <span className="v12-mono">{text(connection.baseURL)}</span>
          </dd>
        </div>
        <div>
          <dt>模型 ID</dt>
          <dd>{text(connection.modelID)}</dd>
        </div>
        <div>
          <dt>访问凭据</dt>
          <dd>已配置 · 内容不显示</dd>
        </div>
      </dl>
      {submit.isPending ? (
        <div role="status" aria-live="polite">
          <Note>正在检查服务连接、访问凭据、模型 ID、上下文与可用任务…</Note>
        </div>
      ) : null}
      {submit.isSuccess ? (
        <div role="status" style={{ display: "grid", gap: 10 }}>
          <Alert
            type={testResult.connectionState === "passed" ? "success" : "warning"}
            showIcon
            title={
              testResult.connectionState === "passed"
                ? "测试通过"
                : "测试未通过"
            }
            description={
              <ul style={{ margin: 0, paddingLeft: 18 }}>
                {checks.map((c) => (
                  <li key={c.name}>
                    {c.name}：{c.state === "passed" ? "通过" : c.state === "failed" ? "未通过" : "未知"}
                    {c.detail ? ` · ${c.detail}` : ""}
                  </li>
                ))}
              </ul>
            }
          />
        </div>
      ) : null}
      {submit.error ? <QueryState loading={false} error={submit.error} /> : null}
      {!submit.isPending ? proof.verification : null}
      <Note>测试只观察连通与协议，不改变启用状态，也不改变运行准入。</Note>
    </V12Modal>
  );
}

function ModelToggle({
  connection,
  close,
  refresh,
}: {
  connection: Connection;
  close: () => void;
  refresh: () => void;
}) {
  const disabling = !!connection.enabled;
  const body = {
    baseURL: text(connection.baseURL),
    modelID: text(connection.modelID),
    contextWindow: (record(connection.contextWindow).value as number | null) ?? null,
    credential: { action: "keep" } as const,
    expectedRevision: connection.revision,
    enabled: !disabling,
  };
  const proof = useNativeWriteProof(
    administrativeWrite(
      "model_administration",
      "PATCH",
      `/api/v1/admin/model-connections/${text(connection.connectionId)}`,
      body,
    ),
    false,
  );
  const submit = useMutation({
    mutationFn: async () =>
      checked(
        updateModelConnection(text(connection.connectionId), body, {
          ...proof.options(),
        }),
      ),
    onSuccess: () => {
      refresh();
      close();
    },
  });
  if (!proof.ready)
    return (
      <V12Modal rootClassName="v12-model-layer" open title={disabling ? "停用此模型？" : "启用此模型？"} onClose={close}>
        <p style={{ margin: "0 0 14px" }}>变更只影响新建会话，已有会话保留原配置。</p>
        {proof.verification}
        {submit.error ? <QueryState loading={false} error={submit.error} /> : null}
      </V12Modal>
    );
  return (
    <ConfirmDialog
      rootClassName="v12-model-layer"
      open
      title={disabling ? "停用此模型？" : "启用此模型？"}
      description="变更只影响新建会话，已有会话保留原配置。"
      confirmLabel={disabling ? "停用" : "启用"}
      loading={submit.isPending}
      onConfirm={() => submit.mutate()}
      onCancel={close}
    />
  );
}

function ModelSuccess({
  connection,
  close,
}: {
  connection: Connection;
  close: () => void;
}) {
  const taskKinds =
    (record(connection.admission).taskKinds as string[] | null) ?? [];
  return (
    <V12Modal
      rootClassName="v12-model-layer"
      open
      title="模型已接入"
      onClose={close}
      footer={
        <div className="v12-layer-footer">
          <Button type="primary" data-autofocus onClick={close}>
            完成
          </Button>
        </div>
      }
    >
      <div style={{ display: "flex", gap: 10, alignItems: "center", marginBottom: 16 }}>
        <span className="v12-tag" data-tone="green">
          <i />测试通过
        </span>
        <strong>{text(connection.modelID)}</strong>
      </div>
      <dl className="v12-key-values" style={{ marginBottom: 16 }}>
        <div>
          <dt>服务地址</dt>
          <dd>{text(connection.baseURL)}</dd>
        </div>
        <div>
          <dt>访问凭据</dt>
          <dd>已配置，不显示原文</dd>
        </div>
        <div>
          <dt>上下文长度</dt>
          <dd>
            {formatTokens(record(connection.contextWindow).value as number | null)}
          </dd>
        </div>
        <div>
          <dt>可用任务</dt>
          <dd>
            {text(record(connection.admission).state) === "admitted"
              ? taskKinds.map((t) => taskNames[t] ?? t).join("、")
              : "未获运行准入；连接测试不改变准入"}
          </dd>
        </div>
      </dl>
      <Note>
        {text(record(connection.admission).state) === "admitted"
          ? "连接测试通过，可供已获授权的新任务使用。"
          : "连接已保存；完成运行准入后才能用于新任务。"}
      </Note>
    </V12Modal>
  );
}

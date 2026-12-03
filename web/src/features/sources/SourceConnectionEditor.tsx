import { useState } from "react";
import { useAuth } from "../../auth/AuthProvider";
import { useMutation } from "@tanstack/react-query";
import { Alert, Button, Input, Select, Space } from "antd";
import { saveSourceConnection } from "../../api/generated/platform";
import type { SourceConnectionRequest } from "../../api/generated/models";
import { checked } from "../../api/client";
import {
  administrativeWrite,
  useNativeWriteProof,
} from "../../auth/useNativeWriteProof";
import { Field, Surface } from "../../components/v12/primitives";
import { record, text } from "../../components/data";
import { QueryState } from "../../components/QueryState";

export function SourceConnectionEditor({
  source,
  done,
  cancel,
  inLayer = false,
  onBusy,
}: {
  source: Record<string, unknown>;
  done: () => void;
  cancel: () => void;
  inLayer?: boolean;
  onBusy?: (value: boolean) => void;
}) {
  const native = useAuth().authMode === "native";
  const kind = String(source.sourceType ?? "");
  const [showValidation, setShowValidation] = useState(false);
  const [endpoint, setEndpoint] = useState(
    String(record(source.connection).endpoint ?? ""),
  );
  const [caPem, setCA] = useState("");
  const [mode, setMode] = useState<"basic" | "bearer">(
    record(source.connection).mode === "bearer"
      ? "bearer"
      : record(source.connection).mode === "basic"
        ? "basic"
        : kind === "kubernetes" || kind === "deepflow"
          ? "bearer"
          : "basic",
  );
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [token, setToken] = useState("");
  const [leaseNamespace, setLeaseNamespace] = useState("");
  const [leaseName, setLeaseName] = useState("ops-source-graph");
  const [controllerEndpoint, setControllerEndpoint] = useState("");
  const [domainId, setDomainId] = useState("");
  const supported = [
    "kubernetes",
    "victoriametrics",
    "victorialogs",
    "deepflow",
    "redfish",
  ].includes(kind);
  const body: SourceConnectionRequest = {
    expectedRevision: Number(source.revision),
    endpoint: endpoint.trim(),
    caPem,
    mode,
    username: mode === "basic" ? username : "",
    password: mode === "basic" ? password : "",
    token: mode === "bearer" ? token : "",
    leaseNamespace: kind === "kubernetes" ? leaseNamespace.trim() : "",
    leaseName: kind === "kubernetes" ? leaseName.trim() : "",
    controllerEndpoint: kind === "deepflow" ? controllerEndpoint.trim() : "",
    domainId: kind === "deepflow" ? domainId.trim() : "",
  };
  const valid =
    native &&
    supported &&
    /^https:\/\//.test(body.endpoint) &&
    (mode === "basic"
      ? username.length > 0 && password.length > 0
      : token.length > 0) &&
    (kind !== "kubernetes" ||
      (caPem.length > 0 &&
        leaseNamespace.length > 0 &&
        leaseName.length > 0)) &&
    (kind !== "deepflow" ||
      (/^https:\/\//.test(body.controllerEndpoint) &&
        body.domainId.length === 36));
  const id = text(source.sourceId ?? source.sourceRegistrationId);
  const path = `/api/v1/admin/source-registrations/${id}/connection`;
  const proof = useNativeWriteProof(
    valid
      ? administrativeWrite("source_administration", "POST", path, body)
      : undefined,
    false,
  );
  const save = useMutation({
    onMutate: () => onBusy?.(true),
    onSettled: () => onBusy?.(false),
    mutationFn: () => checked(saveSourceConnection(id, body, proof.options())),
    onSuccess: () => {
      setPassword("");
      setToken("");
      done();
    },
  });
  return (
    <Surface title={inLayer ? undefined : "配置来源连接与凭据"}>
      <Alert
        type="info"
        showIcon
        title="凭据仅用于本来源的只读连接"
        description="提交前执行有界连接检查，凭据密封保存且不会回显。保存后由运行端自动装载；权限核验和首次采集通过后，来源才具备对应能力。"
      />
      {!native && (
        <Alert type="warning" title="请使用原生管理员账号验证并提交来源凭据" />
      )}
      {!supported ? (
        <Alert
          type="warning"
          showIcon
          title="此类型暂不支持动态连接"
          description="请使用对应模块的专用接入流程；登记信息不代表采集器已实现。"
        />
      ) : (
        <>
          <p>
            {text(source.instanceKey) +
              " · 已读取修订 " +
              text(source.revision)}
          </p>
          <Field label="来源 HTTPS 地址" htmlFor="connection-endpoint">
            <Input
              disabled={save.isPending}
              id="connection-endpoint"
              value={endpoint}
              onBlur={() => setShowValidation(true)}
              onChange={(e) => setEndpoint(e.target.value)}
            />
          </Field>
          <Field label="来源 CA 证书" htmlFor="connection-ca">
            <Input.TextArea
              disabled={save.isPending}
              id="connection-ca"
              rows={4}
              value={caPem}
              onChange={(e) => setCA(e.target.value)}
              placeholder="PEM 格式；Kubernetes 必填，其他来源留空使用系统信任。"
            />
          </Field>
          {kind !== "kubernetes" &&
            kind !== "deepflow" &&
            kind !== "redfish" && (
              <Field label="认证方式" htmlFor="connection-mode">
                <Select
                  disabled={save.isPending}
                  id="connection-mode"
                  value={mode}
                  onChange={(value) => {
                    setMode(value);
                    setPassword("");
                    setToken("");
                  }}
                  options={[
                    { value: "basic", label: "用户名与密码" },
                    { value: "bearer", label: "访问令牌" },
                  ]}
                />
              </Field>
            )}
          {mode === "basic" ? (
            <>
              <Field label="来源用户名" htmlFor="connection-user">
                <Input
                  disabled={save.isPending}
                  id="connection-user"
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  autoComplete="off"
                />
              </Field>
              <Field label="来源密码" htmlFor="connection-password">
                <Input.Password
                  disabled={save.isPending}
                  id="connection-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  autoComplete="new-password"
                />
              </Field>
            </>
          ) : (
            <Field label="来源访问令牌" htmlFor="connection-token">
              <Input.Password
                disabled={save.isPending}
                id="connection-token"
                value={token}
                onChange={(e) => setToken(e.target.value)}
                autoComplete="new-password"
              />
            </Field>
          )}
          {kind === "kubernetes" && (
            <>
              <Field
                label="采集协调命名空间"
                htmlFor="connection-lease-namespace"
              >
                <Input
                  disabled={save.isPending}
                  id="connection-lease-namespace"
                  value={leaseNamespace}
                  onChange={(e) => setLeaseNamespace(e.target.value)}
                />
              </Field>
              <Field label="采集协调对象名称" htmlFor="connection-lease-name">
                <Input
                  disabled={save.isPending}
                  id="connection-lease-name"
                  value={leaseName}
                  onChange={(e) => setLeaseName(e.target.value)}
                />
              </Field>
              <p className="muted">
                令牌应具有已声明资源的只读权限，以及上述既有 Lease 的 get/update
                权限；协调命名空间须在来源登记范围内。
              </p>
            </>
          )}
          {kind === "deepflow" && (
            <>
              <Field
                label="DeepFlow 控制器 HTTPS 地址"
                htmlFor="connection-controller"
              >
                <Input
                  disabled={save.isPending}
                  id="connection-controller"
                  value={controllerEndpoint}
                  onChange={(e) => setControllerEndpoint(e.target.value)}
                />
              </Field>
              <Field label="DeepFlow Domain UUID" htmlFor="connection-domain">
                <Input
                  disabled={save.isPending}
                  id="connection-domain"
                  value={domainId}
                  onChange={(e) => setDomainId(e.target.value)}
                />
              </Field>
              <p className="muted">
                需先接入并通过同集群的 Kubernetes
                来源核验，并在来源范围中声明一个组织和明确命名空间。
              </p>
            </>
          )}
          {showValidation && !valid && (
            <div role="alert" className="v12-access-validation">
              请填写 HTTPS 地址和当前认证材料；Kubernetes 还需提供 CA
              证书及采集协调范围。
            </div>
          )}
          {save.error && <QueryState loading={false} error={save.error} />}
          {proof.verification}
          <Button
            type="primary"
            disabled={!valid || !proof.ready}
            loading={save.isPending}
            onClick={() => save.mutate()}
          >
            验证并保存连接
          </Button>
        </>
      )}
      <Space>
        <Button disabled={save.isPending} onClick={cancel}>
          取消连接配置
        </Button>
      </Space>
    </Surface>
  );
}

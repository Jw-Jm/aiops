import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Alert, Button, Input, Select, Space } from "antd";
import {
  createSourceRegistration,
  updateSourceRegistration,
} from "../../api/generated/platform";
import type {
  SourceRegistrationRequest,
  SourceRegistrationRequestSourceType,
  SourceDataScopeMapping,
} from "../../api/generated/models";
import { checked } from "../../api/client";
import {
  administrativeWrite,
  useNativeWriteProof,
} from "../../auth/useNativeWriteProof";
import { Field, Surface } from "../../components/v12/primitives";
import { record, text, list } from "../../components/data";
import { QueryState } from "../../components/QueryState";

const dimensions = {
  namespace: "命名空间",
  account: "账号范围",
  project: "项目范围",
  organization: "组织范围",
  team: "团队范围",
} as const;
const parseValues = (value: string) =>
  value
    .split(",")
    .map((v) => v.trim())
    .filter(Boolean);
const literal = (value: string) =>
  value.length <= 512 && !/[*|~\[\]{}()^$\\\t\r\n]/.test(value);

// Scope declarations never confer query permission or provision credentials.
export function SourceRegistrationEditor({
  cluster,
  existing,
  done,
  cancel,
  inLayer = false,
  onBusy,
}: {
  cluster: { clusterId: string; clusterUid: string };
  existing?: Record<string, unknown>;
  done: (saved: Record<string, unknown>) => void;
  cancel: () => void;
  inLayer?: boolean;
  onBusy?: (value: boolean) => void;
}) {
  const mapping = record(existing?.dataScopeMapping);
  const [showValidation, setShowValidation] = useState(false);
  const [sourceType, setSourceType] =
    useState<SourceRegistrationRequestSourceType>(
      existing
        ? (text(existing.sourceType) as SourceRegistrationRequestSourceType)
        : "kubernetes",
    );
  const [instanceKey, setInstanceKey] = useState(
    existing ? text(existing.instanceKey) : "",
  );
  const [authRef, setAuthRef] = useState(
    existing ? text(existing.authRef) : "",
  );
  const [backend, setBackend] = useState(
    existing ? text(existing.backendLogicalId) : "",
  );
  const [nativeTenant, setNativeTenant] = useState(
    String(mapping.nativeTenant ?? ""),
  );
  const [scope, setScope] = useState<Record<string, string>>(
    Object.fromEntries(
      Object.keys(dimensions).map((key) => [
        key,
        list(record(mapping.scopes)[key]).map(text).join(","),
      ]),
    ),
  );
  const [labels, setLabels] = useState(
    Object.entries(record(mapping.requiredLabels))
      .map(([key, value]) => `${key}=${value}`)
      .join(","),
  );
  const [schemas, setSchemas] = useState<
    SourceRegistrationRequest["allowedSchemas"]
  >(
    existing
      ? (list(
          existing.allowedSchemas,
        ) as SourceRegistrationRequest["allowedSchemas"])
      : ["finding-envelope/v2"],
  );
  const namespaces = parseValues(scope.namespace || "");
  const parts = parseValues(labels).map((pair) => {
    const pos = pair.indexOf("=");
    return pos > 0
      ? [pair.slice(0, pos).trim(), pair.slice(pos + 1).trim()]
      : [];
  });
  const valid =
    instanceKey.trim().length > 0 &&
    instanceKey.trim().length <= 512 &&
    backend.trim().length > 0 &&
    literal(backend.trim()) &&
    /^openbao:\/\/[A-Za-z0-9_./-]+$/.test(authRef.trim()) &&
    schemas.length > 0 &&
    Object.values(scope).every((value) => {
      const values = parseValues(value);
      return (
        values.length <= 128 &&
        new Set(values).size === values.length &&
        values.every(literal)
      );
    }) &&
    parts.length <= 32 &&
    parts.every(
      (pair) => pair.length === 2 && pair[0] && pair[1] && pair.every(literal),
    ) &&
    new Set(parts.map((pair) => pair[0])).size === parts.length &&
    (sourceType !== "kubernetes" || namespaces.length > 0) &&
    literal(nativeTenant.trim());
  const dataScopeMapping: SourceDataScopeMapping =
    sourceType === "kubernetes"
      ? { scopes: { cluster: [cluster.clusterUid], namespace: namespaces } }
      : {
          ...(nativeTenant.trim() ? { nativeTenant: nativeTenant.trim() } : {}),
          scopes: {
            cluster: existing
              ? list(record(mapping.scopes).cluster).map(text)
              : [cluster.clusterUid],
            ...Object.fromEntries(
              Object.entries(scope)
                .filter(([, value]) => parseValues(value).length > 0)
                .map(([key, value]) => [key, parseValues(value)]),
            ),
          },
          requiredLabels: Object.fromEntries(parts),
        };
  const sourceId = text(existing?.sourceRegistrationId ?? existing?.sourceId);
  const body: SourceRegistrationRequest = {
    sourceType,
    instanceKey: instanceKey.trim(),
    clusterId: cluster.clusterId,
    authRef: authRef.trim(),
    backendLogicalId: backend.trim(),
    dataScopeMapping,
    allowedSchemas: schemas,
  };
  const patch = {
    expectedRevision: Number(existing?.revision),
    allowedSchemas: schemas,
    dataScopeMapping,
  };
  const path =
    "/api/v1/admin/source-registrations" + (existing ? "/" + sourceId : "");
  const proof = useNativeWriteProof(
    valid
      ? administrativeWrite(
          "source_administration",
          existing ? "PATCH" : "POST",
          path,
          existing ? patch : body,
        )
      : undefined,
    false,
  );
  const save = useMutation({
    onMutate: () => onBusy?.(true),
    onSettled: () => onBusy?.(false),
    mutationFn: () =>
      existing
        ? checked(updateSourceRegistration(sourceId, patch, proof.options()))
        : checked(createSourceRegistration(body, proof.options())),
    onSuccess: (response) => done(record(record(response).data)),
  });
  return (
    <Surface
      title={inLayer ? undefined : existing ? "编辑来源范围" : "登记数据来源"}
    >
      <Alert
        type="info"
        showIcon
        title="登记后等待运行验证"
        description="仅保存登记与范围声明。凭据、只读权限和首次采集分别核验；保存成功不代表来源可用。"
      />
      <Field label="来源类型" htmlFor="source-type">
        <Select
          id="source-type"
          value={sourceType}
          disabled={!!existing || save.isPending}
          onChange={setSourceType}
          options={Object.entries({
            kubernetes: "Kubernetes",
            victoriametrics: "VictoriaMetrics",
            victorialogs: "VictoriaLogs",
            deepflow: "DeepFlow",
            redfish: "Redfish",
            ipmi: "IPMI",
            smart: "SMART",
            object_storage: "对象存储",
            model: "模型来源",
          }).map(([value, label]) => ({ value, label }))}
        />
      </Field>
      <Field label="来源标识" htmlFor="source-instance">
        <Input
          id="source-instance"
          value={instanceKey}
          disabled={!!existing || save.isPending}
          onBlur={() => setShowValidation(true)}
          onChange={(e) => setInstanceKey(e.target.value)}
        />
      </Field>
      <Field label="后端稳定标识" htmlFor="source-backend">
        <Input
          id="source-backend"
          value={backend}
          disabled={!!existing || save.isPending}
          onChange={(e) => setBackend(e.target.value)}
        />
      </Field>
      {!existing && (
        <Field label="凭据引用" htmlFor="source-auth">
          <Input
            disabled={save.isPending}
            id="source-auth"
            value={authRef}
            onChange={(e) => setAuthRef(e.target.value)}
            placeholder="openbao://sources/readonly"
          />
        </Field>
      )}
      <p>
        集群：{cluster.clusterUid}
        {existing ? ` · 已读取修订 ${text(existing.revision)}` : ""}
      </p>
      {Object.entries(dimensions)
        .filter(([key]) => sourceType !== "kubernetes" || key === "namespace")
        .map(([key, label]) => (
          <Field
            key={key}
            label={label + "（逗号分隔）"}
            htmlFor={"source-scope-" + key}
          >
            <Input
              disabled={save.isPending}
              id={"source-scope-" + key}
              value={scope[key]}
              onChange={(e) => setScope({ ...scope, [key]: e.target.value })}
            />
          </Field>
        ))}
      {sourceType !== "kubernetes" && (
        <>
          <Field label="后端租户" htmlFor="source-native">
            <Input
              disabled={save.isPending}
              id="source-native"
              value={nativeTenant}
              onChange={(e) => setNativeTenant(e.target.value)}
            />
          </Field>
          <Field label="必需隔离标签" htmlFor="source-labels">
            <Input
              disabled={save.isPending}
              id="source-labels"
              placeholder="名称=值，多个标签用逗号分隔"
              value={labels}
              onChange={(e) => setLabels(e.target.value)}
            />
          </Field>
        </>
      )}
      <Field label="接收协议版本" htmlFor="source-schemas">
        <Select
          disabled={save.isPending}
          id="source-schemas"
          mode="multiple"
          value={schemas}
          onChange={setSchemas}
          options={["finding-envelope/v1", "finding-envelope/v2"].map(
            (value) => ({ value, label: value }),
          )}
        />
      </Field>
      {showValidation && !valid && (
        <div role="alert" className="v12-access-validation">
          请填写来源标识、后端稳定标识、有效凭据引用与明确范围；范围不能包含通配符或重复项。
        </div>
      )}
      {save.error && <QueryState loading={false} error={save.error} />}
      {proof.verification}
      <Space>
        <Button
          type="primary"
          disabled={!valid || !proof.ready}
          loading={save.isPending}
          onClick={() => save.mutate()}
        >
          {existing ? "保存来源范围" : "登记来源"}
        </Button>
        <Button disabled={save.isPending} onClick={cancel}>
          取消
        </Button>
      </Space>
    </Surface>
  );
}

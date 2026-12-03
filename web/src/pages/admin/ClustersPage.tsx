import { useAuth } from "../../auth/AuthProvider";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, Button, Input, Space } from "antd";
import { Link } from "react-router-dom";
import { PlusOutlined } from "@ant-design/icons";
import { V12Modal } from "../../components/v12/Layer";
import "./access-pages.css";
import { getClusters, createCluster } from "../../api/generated/platform";
import { checked, requestOptions } from "../../api/client";
import {
  administrativeWrite,
  useNativeWriteProof,
} from "../../auth/useNativeWriteProof";
import {
  PageHeader,
  Surface,
  Field,
  DataTable,
} from "../../components/v12/primitives";
import { QueryState } from "../../components/QueryState";
import { EnvelopeMeta } from "../../components/EnvelopeMeta";
import { record, list, text } from "../../components/data";

const LIMIT = 50;

function RegisterCluster({
  done,
  existing,
  busy,
}: {
  done: () => void;
  existing?: Record<string, unknown>;
  busy: (value: boolean) => void;
}) {
  const [showValidation, setShowValidation] = useState(false);
  const [hasChanged, setHasChanged] = useState(false);
  const [clusterUid, setClusterUid] = useState(
    existing ? text(existing.clusterUid) : "",
  );
  const [displayName, setDisplayName] = useState(
    existing ? text(existing.displayName) : "",
  );
  const [distribution, setDistribution] = useState(
    existing ? text(existing.distribution) : "",
  );
  const [apiEndpointRef, setApiEndpointRef] = useState(
    existing ? text(existing.apiEndpointRef) : "",
  );
  const [kubernetes, setKubernetes] = useState(
    existing ? text(record(existing.actualVersions).kubernetes) : "",
  );
  const [capabilityKeys, setCapabilityKeys] = useState(
    existing
      ? Object.entries(record(existing.capabilities))
          .filter(([, enabled]) => enabled === true)
          .map(([key]) => key)
          .join(",")
      : "kubernetes",
  );
  const valid =
    clusterUid.trim().length > 0 &&
    displayName.trim().length > 0 &&
    distribution.trim().length > 0 &&
    /^openbao:\/\/[A-Za-z0-9_./-]+$/.test(apiEndpointRef.trim()) &&
    kubernetes.trim().length > 0 &&
    capabilityKeys.split(",").some((k) => k.trim().length > 0);
  const body = {
    clusterUid: clusterUid.trim(),
    displayName: displayName.trim(),
    distribution: distribution.trim(),
    apiEndpointRef: apiEndpointRef.trim(),
    actualVersions: {
      ...(record(existing?.actualVersions) as Record<string, string>),
      kubernetes: kubernetes.trim(),
    },
    ...(existing ? { expectedRevision: Number(existing.revision) } : {}),
    capabilities: existing
      ? (record(existing.capabilities) as Record<string, boolean>)
      : Object.fromEntries(
          capabilityKeys
            .split(",")
            .map((k) => k.trim())
            .filter(Boolean)
            .map((k) => [k, true]),
        ),
  };
  const proof = useNativeWriteProof(
    valid
      ? administrativeWrite(
          "cluster_administration",
          "POST",
          "/api/v1/admin/clusters",
          body,
        )
      : undefined,
    false,
  );
  const submit = useMutation({
    mutationFn: () => checked(createCluster(body, proof.options())),
    onSuccess: done,
    onSettled: () => busy(false),
  });
  return (
    <div
      className="v12-access-form"
      onChangeCapture={() => setHasChanged(true)}
      onBlur={() => {
        if (hasChanged) setShowValidation(true);
      }}
    >
      <Field label="集群 UID" htmlFor="cluster-uid">
        <Input
          id="cluster-uid"
          disabled={!!existing || submit.isPending}
          value={clusterUid}
          onChange={(e) => setClusterUid(e.target.value)}
        />
      </Field>
      <Field label="显示名称" htmlFor="cluster-name">
        <Input
          id="cluster-name"
          disabled={submit.isPending}
          value={displayName}
          onChange={(e) => setDisplayName(e.target.value)}
        />
      </Field>
      <Field label="发行版" htmlFor="cluster-distribution">
        <Input
          id="cluster-distribution"
          disabled={submit.isPending}
          placeholder="如 kubeadm / openshift"
          value={distribution}
          onChange={(e) => setDistribution(e.target.value)}
        />
      </Field>
      <Field label="API 凭据引用" htmlFor="cluster-ref">
        <Input
          id="cluster-ref"
          disabled={submit.isPending}
          placeholder="openbao://clusters/<name>/api"
          value={apiEndpointRef}
          onChange={(e) => setApiEndpointRef(e.target.value)}
        />
      </Field>
      <Field label="Kubernetes 版本" htmlFor="cluster-k8s">
        <Input
          id="cluster-k8s"
          disabled={submit.isPending}
          placeholder="如 v1.31.2"
          value={kubernetes}
          onChange={(e) => setKubernetes(e.target.value)}
        />
      </Field>
      <Field label="能力键（逗号分隔）" htmlFor="cluster-caps">
        <Input
          id="cluster-caps"
          disabled={!!existing || submit.isPending}
          value={capabilityKeys}
          onChange={(e) => setCapabilityKeys(e.target.value)}
        />
      </Field>
      {showValidation && !valid && (
        <div role="alert" className="v12-access-validation">
          请填写集群 UID、显示名称、发行版、有效的 API 凭据引用和 Kubernetes
          版本。
        </div>
      )}
      {submit.error && <QueryState loading={false} error={submit.error} />}
      {proof.verification}
      <Button
        type="primary"
        disabled={!valid || !proof.ready}
        loading={submit.isPending}
        onClick={() => {
          busy(true);
          submit.mutate();
        }}
      >
        {existing ? "保存集群登记" : "登记集群"}
      </Button>
      {submit.isSuccess && (
        <Alert
          type="success"
          title={existing ? "集群登记已更新。" : "集群已登记。"}
          showIcon
        />
      )}
    </div>
  );
}

export function ClustersPage() {
  const auth = useAuth();
  const client = useQueryClient();
  const [editor, setEditor] = useState<{
    existing?: Record<string, unknown>;
  }>();
  const [busy, setBusy] = useState(false);
  const [cursor, setCursor] = useState<string>();
  const [search, setSearch] = useState("");
  const [filter, setFilter] = useState("");
  const q = useQuery({
    queryKey: ["admin-clusters", cursor],
    queryFn: ({ signal }) =>
      checked(getClusters({ limit: LIMIT, cursor }, requestOptions(signal))),
  });
  const rows = list(record(q.data).data).map(record);
  const visible = rows.filter((r) =>
    (text(r.displayName) + " " + text(r.clusterUid))
      .toLowerCase()
      .includes(filter.toLowerCase()),
  );
  const meta = record(record(q.data).meta);
  const close = () => {
    if (!busy) setEditor(undefined);
  };
  return (
    <div className="v12-access-page">
      <PageHeader
        title="集群接入"
        description="维护集群登记与来源接入；连接、权限和采集状态分别核对。"
        actions={
          <Button
            type="primary"
            icon={<PlusOutlined aria-hidden="true" />}
            onClick={() => setEditor({})}
          >
            添加集群
          </Button>
        }
      />
      <Surface title="集群列表">
        <form
          className="v12-access-toolbar"
          onSubmit={(e) => {
            e.preventDefault();
            setFilter(search.trim());
          }}
        >
          <Input
            type="search"
            aria-label="搜索集群"
            placeholder="集群名称或标识"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
          <Button htmlType="submit">筛选</Button>
          <Button
            type="text"
            onClick={() => {
              setSearch("");
              setFilter("");
            }}
          >
            重置
          </Button>
        </form>
        <QueryState
          loading={q.isPending}
          error={q.error}
          retry={() => void q.refetch()}
        >
          <DataTable
            rowKey={(r) => text(r.clusterId)}
            dataSource={visible}
            pagination={false}
            locale={{
              emptyText: filter ? "没有匹配的集群" : "当前范围暂无登记集群",
            }}
            columns={[
              {
                title: "集群",
                render: (_, r) => (
                  <div>
                    <strong>{text(r.displayName)}</strong>
                    <div className="v12-access-secondary">
                      {text(r.clusterUid)}
                    </div>
                  </div>
                ),
              },
              {
                title: "连接登记",
                render: (_, r) =>
                  r.apiEndpointRef ? "凭据引用已登记" : "连接信息未提供",
              },
              {
                title: "Kubernetes 版本",
                render: (_, r) =>
                  text(record(r.actualVersions).kubernetes) || "未提供",
              },
              {
                title: "登记状态",
                render: (_, r) =>
                  r.status === "active"
                    ? "已启用"
                    : r.status === "disabled"
                      ? "已停用"
                      : "状态未提供",
              },
              {
                title: "操作",
                render: (_, r) => (
                  <Space size={8} wrap>
                    <Button
                      size="small"
                      type="text"
                      onClick={() => setEditor({ existing: r })}
                    >
                      编辑登记
                    </Button>
                    <Link
                      to={
                        "/access/readiness?" +
                        new URLSearchParams({
                          configClusterUid: text(r.clusterUid),
                        })
                      }
                    >
                      接入状态
                    </Link>
                    <Link
                      to={
                        "/access/sources?" +
                        new URLSearchParams({
                          configClusterUid: text(r.clusterUid),
                          action: "new",
                        })
                      }
                    >
                      添加数据来源
                    </Link>
                  </Space>
                ),
              },
            ]}
          />
          {(!!cursor || !!meta.nextCursor) && (
            <div className="v12-access-pagination">
              <Button disabled={!cursor} onClick={() => setCursor(undefined)}>
                回到第一页
              </Button>
              <Button
                disabled={!meta.nextCursor}
                onClick={() => setCursor(text(meta.nextCursor))}
              >
                下一页
              </Button>
            </div>
          )}
          {[
            "partial",
            "freshness",
            "collectedAt",
            "graphGeneration",
            "warnings",
            "degradedSources",
          ].some((key) => key in meta) && <EnvelopeMeta value={meta} />}
        </QueryState>
      </Surface>
      <p className="v12-access-note">
        登记不代表连接或采集已通过。筛选仅作用于当前页；来源的权限、凭据和采集观测请在数据来源中核对。
      </p>
      {editor && (
        <V12Modal
          open
          title={editor.existing ? "编辑集群登记" : "添加集群"}
          onClose={close}
          closeDisabled={busy}
          rootClassName="v12-access-layer"
        >
          <RegisterCluster
            key={
              editor.existing
                ? text(editor.existing.clusterId) +
                  ":" +
                  text(editor.existing.revision)
                : "new"
            }
            existing={editor.existing}
            busy={setBusy}
            done={() => {
              setBusy(false);
              setEditor(undefined);
              void client.invalidateQueries({ queryKey: ["admin-clusters"] });
              void client.invalidateQueries({ queryKey: ["config-clusters"] });
              void auth.refresh();
            }}
          />
        </V12Modal>
      )}
    </div>
  );
}

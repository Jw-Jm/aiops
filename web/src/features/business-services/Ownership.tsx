import "./ownership.css";
import { useEffect, useId, useRef, useState } from "react";
import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import {
  Alert,
  Button,
  Checkbox,
  Empty,
  Form,
  Input,
  Select,
  Skeleton,
  Space,
} from "antd";
import { Link } from "react-router-dom";
import {
  createBusinessService,
  getBusinessService,
  getBusinessServices,
  getBusinessServiceMemberCandidates,
  getIncidents,
  getResources,
  updateBusinessService,
} from "../../api/generated/platform";
import type {
  BusinessServiceCreateV1,
  BusinessServiceViewV1,
  ResourceEntityV2,
} from "../../api/generated/models";
import { ApiError, checked, requestOptions } from "../../api/client";
import {
  useClusterDraft,
  useOperationalCluster,
} from "../../app/ClusterContext";
import { V12Drawer, V12Modal } from "../../components/v12/Layer";
import { DataTable, Note } from "../../components/v12/primitives";
import { Status } from "../../components/Status";
import { displayTime } from "../../components/data";

const resourceHref = (cluster: string, canonicalId: string) =>
  "/resources/detail?" +
  new URLSearchParams({ clusterUid: cluster, canonicalId });
const memberText = (service: BusinessServiceViewV1) =>
  service.responsibleMembers
    .map(
      (member) =>
        member.displayName +
        (member.state === "eligible" ? "" : "（当前不可用）"),
    )
    .join("、");

function identityOptions<T extends { value: string; label: string }>(
  options: T[],
) {
  return options.map((option) => ({
    ...option,
    title: option.value,
    label: options.some(
      (other) => other.value !== option.value && other.label === option.label,
    )
      ? `${option.label} · ${option.value.slice(-8)}`
      : option.label,
  }));
}

function OwnershipError({
  error,
  retry,
}: {
  error: unknown;
  retry?: () => void;
}) {
  const message =
    error instanceof ApiError && error.status === 409
      ? "归属或查询版本已变化，请刷新后重新核对。"
      : error instanceof ApiError && [401, 403, 404].includes(error.status)
        ? "资源或授权范围已变化，请刷新后重新核对。"
        : "暂时无法读取或保存业务归属，请稍后重试。";
  return (
    <Alert
      type="error"
      showIcon
      title={message}
      action={retry && <Button onClick={retry}>重新读取</Button>}
    />
  );
}

function useServices(canonicalId?: string) {
  const { clusterUid, invalid } = useOperationalCluster();
  return useInfiniteQuery({
    queryKey: ["business-services", clusterUid, canonicalId],
    initialPageParam: undefined as string | undefined,
    enabled: !!clusterUid && !invalid,
    refetchOnWindowFocus: false,
    queryFn: ({ signal, pageParam }) =>
      checked(
        getBusinessServices(
          { clusterUid, canonicalId, cursor: pageParam, limit: 20 },
          requestOptions(signal),
        ),
      ),
    getNextPageParam: (page) => page.meta.nextCursor ?? undefined,
  });
}

export function BusinessServicesEntry({
  resource,
}: {
  resource?: ResourceEntityV2;
}) {
  const { clusterUid, invalid, scopeKey } = useOperationalCluster();
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button disabled={!clusterUid || invalid} onClick={() => setOpen(true)}>
        服务与责任归属
      </Button>
      {open && (
        <OwnershipDrawer
          key={scopeKey}
          resource={resource}
          close={() => setOpen(false)}
        />
      )}
    </>
  );
}

export function ResourceServiceSummary({
  resource,
}: {
  resource: ResourceEntityV2;
}) {
  const services = useServices(resource.canonicalId);
  if (services.isError)
    return (
      <OwnershipError
        error={services.error}
        retry={() => void services.refetch()}
      />
    );
  if (services.isPending || services.isRefetching)
    return <span>正在核对业务归属…</span>;
  const rows = services.data?.pages.flatMap((page) => page.data) ?? [];
  return (
    <Space orientation="vertical" align="start">
      {rows.length ? (
        rows.map((service) => (
          <span key={service.serviceId}>
            {service.name} / {service.environment} · {service.team} /{" "}
            {memberText(service)}
          </span>
        ))
      ) : (
        <span>当前资源未关联业务服务</span>
      )}
      {services.hasNextPage && (
        <Button
          loading={services.isFetchingNextPage}
          onClick={() => void services.fetchNextPage()}
        >
          加载更多归属
        </Button>
      )}
      <BusinessServicesEntry resource={resource} />
    </Space>
  );
}

function OwnershipDrawer({
  resource,
  close,
}: {
  resource?: ResourceEntityV2;
  close: () => void;
}) {
  const { clusterUid: cluster } = useOperationalCluster();
  const services = useServices(resource?.canonicalId);
  const [editor, setEditor] = useState<{ id?: string }>();
  const [incidentService, setIncidentService] = useState<string>();
  const rows = services.data?.pages.flatMap((page) => page.data) ?? [];
  return (
    <>
      <V12Drawer
        rootClassName="v12-ownership-layer"
        open
        title={incidentService ? "服务相关故障" : "服务与资源归属"}
        onClose={close}
        footer={
          incidentService ? (
            <Button onClick={() => setIncidentService(undefined)}>
              返回服务归属
            </Button>
          ) : (
            <Button type="primary" onClick={() => setEditor({})}>
              登记服务
            </Button>
          )
        }
      >
        {incidentService ? (
          <ServiceIncidents serviceId={incidentService} />
        ) : services.isError ? (
          <OwnershipError
            error={services.error}
            retry={() => void services.refetch()}
          />
        ) : services.isPending || services.isRefetching ? (
          <Skeleton active />
        ) : (
          <>
            <DataTable<BusinessServiceViewV1>
              rowKey="serviceId"
              pagination={false}
              dataSource={rows}
              locale={{ emptyText: "当前范围暂无业务服务" }}
              columns={[
                {
                  title: "服务 / 环境",
                  render: (_, service) =>
                    `${service.name} / ${service.environment}`,
                },
                {
                  title: "责任团队 / 人员",
                  render: (_, service) =>
                    `${service.team} / ${memberText(service)}`,
                },
                {
                  title: "资源",
                  render: (_, service) =>
                    service.resources.length
                      ? service.resources.map((ref) => (
                          <div key={ref.canonicalId}>
                            <Link to={resourceHref(cluster, ref.canonicalId)}>
                              {ref.name}
                            </Link>
                            {ref.state !== "observed" && (
                              <span className="muted">
                                {" "}
                                ·{" "}
                                {ref.state === "retired"
                                  ? "已删除"
                                  : "当前不可观测"}
                              </span>
                            )}
                          </div>
                        ))
                      : "未关联资源",
                },
                {
                  title: "操作",
                  render: (_, service) => (
                    <Space orientation="vertical" align="start" size={0}>
                      <Button
                        size="small"
                        type="text"
                        onClick={() => setEditor({ id: service.serviceId })}
                      >
                        编辑归属
                      </Button>
                      <Button
                        size="small"
                        type="text"
                        onClick={() => setIncidentService(service.serviceId)}
                      >
                        相关故障
                      </Button>
                    </Space>
                  ),
                },
              ]}
            />
            {services.hasNextPage && (
              <Button
                loading={services.isFetchingNextPage}
                onClick={() => void services.fetchNextPage()}
              >
                加载更多服务
              </Button>
            )}
          </>
        )}
      </V12Drawer>
      {editor && (
        <ServiceEditorLoader
          serviceId={editor.id}
          resource={resource}
          close={() => setEditor(undefined)}
        />
      )}
    </>
  );
}

function ServiceEditorLoader({
  serviceId,
  resource,
  close,
}: {
  serviceId?: string;
  resource?: ResourceEntityV2;
  close: () => void;
}) {
  const { clusterUid: cluster } = useOperationalCluster();
  const current = useQuery({
    queryKey: ["business-service", cluster, serviceId],
    enabled: !!serviceId,
    refetchOnWindowFocus: false,
    queryFn: ({ signal }) =>
      checked(getBusinessService(serviceId!, requestOptions(signal))),
  });
  if (serviceId && (current.isPending || current.isFetching || current.isError))
    return (
      <V12Modal open title="编辑服务归属" onClose={close}>
        {current.isError ? (
          <OwnershipError
            error={current.error}
            retry={() => void current.refetch()}
          />
        ) : (
          <Skeleton active />
        )}
      </V12Modal>
    );
  return (
    <ServiceEditor
      key={serviceId ? `${serviceId}:${current.data?.data.revision}` : "create"}
      initial={current.data?.data}
      resource={resource}
      close={close}
      reload={() => void current.refetch()}
    />
  );
}

export function ServiceEditor({
  initial,
  resource,
  close,
  reload,
}: {
  initial?: BusinessServiceViewV1;
  resource?: ResourceEntityV2;
  close: () => void;
  reload: () => void;
}) {
  const { clusterUid: cluster, invalid } = useOperationalCluster();
  const client = useQueryClient();
  const formId = useId();
  const [name, setName] = useState(initial?.name ?? "");
  const [environment, setEnvironment] = useState(initial?.environment ?? "");
  const [team, setTeam] = useState(initial?.team ?? "");
  const [resourceIds, setResourceIds] = useState(
    initial?.resources.map((ref) => ref.canonicalId) ??
      (resource ? [resource.canonicalId] : []),
  );
  const [users, setUsers] = useState(
    initial?.responsibleMembers.map((member) => member.userId) ?? [],
  );
  const [reviewed, setReviewed] = useState(false);
  const [attempted, setAttempted] = useState(false);
  const [dirty, setDirty] = useState(false);
  const attempt = useRef<{ body: string; key: string } | undefined>(undefined);
  const controller = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => controller.current?.abort(), []);
  useClusterDraft(dirty);
  const resources = useInfiniteQuery({
    queryKey: ["business-service-resources", cluster],
    initialPageParam: undefined as string | undefined,
    enabled: !!cluster && !invalid,
    refetchOnWindowFocus: false,
    queryFn: ({ signal, pageParam }) =>
      checked(
        getResources(
          { clusterUid: cluster, cursor: pageParam, limit: 50 },
          requestOptions(signal),
        ),
      ),
    getNextPageParam: (page) =>
      typeof page.meta.nextCursor === "string"
        ? page.meta.nextCursor
        : undefined,
  });
  const memberCandidates = useInfiniteQuery({
    queryKey: [
      "business-service-members",
      cluster,
      initial?.serviceId,
      [...resourceIds].sort(),
    ],
    initialPageParam: undefined as string | undefined,
    enabled: !!cluster && !invalid && (resourceIds.length > 0 || !!initial),
    refetchOnWindowFocus: false,
    queryFn: ({ signal, pageParam }) =>
      checked(
        getBusinessServiceMemberCandidates(
          {
            clusterUid: cluster,
            canonicalIds: resourceIds,
            serviceId: initial?.serviceId,
            cursor: pageParam,
            limit: 50,
          },
          requestOptions(signal),
        ),
      ),
    getNextPageParam: (page) => page.meta.nextCursor ?? undefined,
  });
  const availableResources =
    resources.data?.pages.flatMap((page) => page.data) ?? [];
  const knownResources = new Map(
    (initial?.resources ?? []).map((ref) => [
      ref.canonicalId,
      {
        value: ref.canonicalId,
        label: `${ref.name}（${ref.kind} / ${ref.namespace || "集群级资源"}${ref.state === "observed" ? "" : " · 不可观测"}）`,
      },
    ]),
  );
  for (const ref of availableResources)
    knownResources.set(ref.canonicalId, {
      value: ref.canonicalId,
      label: `${ref.name}（${ref.kind} / ${ref.namespace || "集群级资源"}）`,
    });
  if (resource && !knownResources.has(resource.canonicalId))
    knownResources.set(resource.canonicalId, {
      value: resource.canonicalId,
      label: `${resource.name}（${resource.kind} / ${resource.namespace || "集群级资源"}）`,
    });
  const candidates =
    memberCandidates.data?.pages.flatMap((page) => page.data) ?? [];
  const sameResources =
    JSON.stringify([...resourceIds].sort()) ===
    JSON.stringify(
      (initial?.resources.map((ref) => ref.canonicalId) ?? []).sort(),
    );
  const eligible = new Set(candidates.map((member) => member.userId));
  if (sameResources)
    for (const member of initial?.responsibleMembers ?? [])
      if (member.state === "eligible") eligible.add(member.userId);
  const memberOptions = new Map(
    (initial?.responsibleMembers ?? []).map((member) => [
      member.userId,
      {
        value: member.userId,
        label:
          member.displayName +
          (eligible.has(member.userId) ? "" : "（当前不可选）"),
        disabled: !eligible.has(member.userId),
      },
    ]),
  );
  for (const member of candidates)
    memberOptions.set(member.userId, {
      value: member.userId,
      label: member.displayName,
      disabled: false,
    });
  const fieldsValid =
    !!cluster &&
    !invalid &&
    !!name.trim() &&
    !!environment.trim() &&
    !!team.trim() &&
    (resourceIds.length > 0 || !!initial) &&
    resourceIds.length <= 100 &&
    users.length > 0 &&
    users.length <= 20 &&
    users.every((id) => eligible.has(id)) &&
    memberCandidates.isSuccess &&
    !memberCandidates.isFetching &&
    resourceIds.every((id) => knownResources.has(id));
  const valid = fieldsValid && reviewed;
  const changed = () => {
    setDirty(true);
    setReviewed(false);
  };
  const submit = useMutation({
    retry: false,
    mutationFn: async () => {
      const body: BusinessServiceCreateV1 = {
        clusterUid: cluster,
        name: name.trim(),
        environment: environment.trim(),
        team: team.trim(),
        resourceCanonicalIds: resourceIds,
        responsibleUserIds: users,
      };
      const payload = initial
        ? { ...body, expectedRevision: initial.revision }
        : body;
      const encoded = JSON.stringify(payload);
      if (attempt.current?.body !== encoded)
        attempt.current = { body: encoded, key: crypto.randomUUID() };
      controller.current = new AbortController();
      const options = requestOptions(
        controller.current.signal,
        true,
        attempt.current!.key,
      );
      return initial
        ? checked(
            updateBusinessService(
              initial.serviceId,
              { ...body, expectedRevision: initial.revision },
              options,
            ),
          )
        : checked(createBusinessService(body, options));
    },
    onSuccess: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey: ["business-services"] }),
        client.invalidateQueries({ queryKey: ["business-service"] }),
        client.invalidateQueries({ queryKey: ["service-incidents"] }),
      ]);
      close();
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status < 500) setReviewed(false);
    },
  });
  const uncertain =
    submit.isError &&
    (!(submit.error instanceof ApiError) || submit.error.status >= 500);
  const locked = submit.isPending || uncertain;
  const save = () => {
    setAttempted(true);
    if (valid && !submit.isPending) submit.mutate();
  };
  return (
    <V12Modal
      open
      rootClassName="v12-business-layer"
      title={initial ? "编辑服务归属" : "登记业务服务"}
      onClose={close}
      closeDisabled={submit.isPending}
      footer={
        <>
          <Button disabled={submit.isPending} onClick={close}>
            取消
          </Button>
          <Button type="primary" loading={submit.isPending} onClick={save}>
            {uncertain ? "核对保存结果" : "保存归属"}
          </Button>
        </>
      }
    >
      <Form
        id={formId}
        layout="vertical"
        onFinish={save}
        className="v12-business-form"
      >
        <Form.Item label="服务名称" htmlFor={`${formId}-name`}>
          <Input
            id={`${formId}-name`}
            value={name}
            maxLength={128}
            disabled={locked}
            onChange={(e) => {
              setName(e.target.value);
              changed();
            }}
          />
        </Form.Item>
        <Form.Item label="环境" htmlFor={`${formId}-environment`}>
          <Input
            id={`${formId}-environment`}
            value={environment}
            maxLength={128}
            disabled={locked}
            onChange={(e) => {
              setEnvironment(e.target.value);
              changed();
            }}
          />
        </Form.Item>
        <Form.Item label="责任团队" htmlFor={`${formId}-team`}>
          <Input
            id={`${formId}-team`}
            value={team}
            maxLength={128}
            disabled={locked}
            onChange={(e) => {
              setTeam(e.target.value);
              changed();
            }}
          />
        </Form.Item>
        <Form.Item label="负责人" htmlFor={`${formId}-owner`}>
          <Select
            id={`${formId}-owner`}
            mode="multiple"
            value={users}
            options={identityOptions([...memberOptions.values()])}
            optionFilterProp="label"
            disabled={locked || memberCandidates.isError}
            loading={memberCandidates.isFetching}
            onChange={(ids) => {
              setUsers(ids);
              changed();
            }}
          />
        </Form.Item>
        {memberCandidates.isError && (
          <OwnershipError
            error={memberCandidates.error}
            retry={() => void memberCandidates.refetch()}
          />
        )}
        {memberCandidates.hasNextPage && (
          <Button
            loading={memberCandidates.isFetchingNextPage}
            onClick={() => void memberCandidates.fetchNextPage()}
          >
            加载更多可选负责人
          </Button>
        )}
        <Form.Item label="关联资源" htmlFor={`${formId}-resources`}>
          <Select
            id={`${formId}-resources`}
            mode="multiple"
            value={resourceIds}
            options={identityOptions([...knownResources.values()])}
            optionFilterProp="label"
            disabled={locked}
            loading={resources.isFetching}
            onChange={(ids) => {
              setResourceIds(ids);
              setUsers([]);
              changed();
            }}
          />
        </Form.Item>
        {resources.isError && (
          <OwnershipError
            error={resources.error}
            retry={() => void resources.refetch()}
          />
        )}
        {resources.hasNextPage && (
          <Button
            loading={resources.isFetchingNextPage}
            onClick={() => void resources.fetchNextPage()}
          >
            加载更多授权资源
          </Button>
        )}
        <Note>
          仅维护业务归属，不改变资源访问权限；技术关系与实测网络关系分别查看。
        </Note>
        <Checkbox
          checked={reviewed}
          disabled={locked}
          onChange={(e) => setReviewed(e.target.checked)}
        >
          已核对目标、范围和变更内容。
        </Checkbox>
        {attempted && !valid && !uncertain && (
          <Alert
            type="error"
            showIcon
            title={
              fieldsValid && !reviewed
                ? "请核对范围并勾选确认。"
                : "请填写服务、环境、责任团队和有效资源/负责人，并核对变更。"
            }
          />
        )}
        {uncertain ? (
          <Alert
            type="warning"
            showIcon
            title="保存结果尚未确认，请保留内容并核对同一请求。关闭编辑不代表保存已取消，请刷新列表核对。"
          />
        ) : (
          submit.isError && (
            <OwnershipError
              error={submit.error}
              retry={initial ? reload : undefined}
            />
          )
        )}
      </Form>
    </V12Modal>
  );
}

function ServiceIncidents({ serviceId }: { serviceId: string }) {
  const { clusterUid: cluster } = useOperationalCluster();
  const incidents = useInfiniteQuery({
    queryKey: ["service-incidents", cluster, serviceId],
    initialPageParam: undefined as string | undefined,
    refetchOnWindowFocus: false,
    queryFn: ({ signal, pageParam }) =>
      checked(
        getIncidents(
          {
            clusterUid: cluster,
            businessServiceId: serviceId,
            cursor: pageParam,
            limit: 20,
          },
          requestOptions(signal),
        ),
      ),
    getNextPageParam: (page) => page.meta.nextCursor ?? undefined,
  });
  if (incidents.isError)
    return (
      <OwnershipError
        error={incidents.error}
        retry={() => void incidents.refetch()}
      />
    );
  if (incidents.isPending || incidents.isRefetching) return <Skeleton active />;
  const rows = incidents.data.pages.flatMap((page) => page.data);
  return (
    <>
      <Note>按当前服务归属读取已授权故障；归属变化不会改写原故障事实。</Note>
      {!rows.length ? (
        <Empty description="当前关联资源暂无可见故障" />
      ) : (
        <DataTable
          rowKey="incidentId"
          pagination={false}
          dataSource={rows}
          columns={[
            {
              title: "故障",
              render: (_, incident) => (
                <Link
                  to={`/events/incidents/${encodeURIComponent(incident.incidentId)}?${new URLSearchParams({ clusterUid: cluster })}`}
                >
                  {incident.incidentId}
                </Link>
              ),
            },
            {
              title: "严重度",
              dataIndex: "severity",
              render: (value) =>
                value === undefined || value === null ? (
                  "未提供"
                ) : (
                  <Status value={value} />
                ),
            },
            {
              title: "状态",
              dataIndex: "state",
              render: (value) => <Status value={value} />,
            },
            {
              title: "最近更新",
              dataIndex: "updatedAt",
              render: (value) => displayTime(value),
            },
            {
              title: "操作",
              render: (_, incident) => (
                <Link
                  to={`/events/incidents/${encodeURIComponent(incident.incidentId)}?${new URLSearchParams({ clusterUid: cluster })}`}
                >
                  进入处理 →
                </Link>
              ),
            },
          ]}
        />
      )}
      {incidents.hasNextPage && (
        <Button
          loading={incidents.isFetchingNextPage}
          onClick={() => void incidents.fetchNextPage()}
        >
          加载更多故障
        </Button>
      )}
    </>
  );
}

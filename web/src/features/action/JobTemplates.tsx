// 受控作业模板（L12）：保存、修订、校验与预览。模板只产出"预览草稿"，
// 不自动填入、不自动执行；实际命令仍须在故障工作台由操作者亲自提交并完成
// 风险评估与二次验证。服务端是唯一的校验与授权来源。
import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Alert,
  Button,
  Checkbox,
  Drawer,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
} from "antd";
import {
  createJobTemplate,
  listJobTemplates,
  previewJobTemplate,
  reviseJobTemplate,
  getResources,
} from "../../api/generated/platform";
import type {
  JobTemplateV1,
  JobTemplatePreviewV1,
  JobTemplateReviseRequestV1Kind,
} from "../../api/generated/models";
import { ApiError, checked, requestOptions } from "../../api/client";
import { list, record, text } from "../../components/data";
import { Status } from "../../components/Status";
import { useOperationalCluster } from "../../app/ClusterContext";

const KINDS = [
  { value: "logs", label: "查看容器日志" },
  { value: "describe", label: "查看资源详情" },
];
// 与服务端一致的名称字符集；真正的校验以服务端为准。
const NAME_PATTERN = /^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$/;

export function errorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 409) return "模板版本已变化，请刷新后重试。";
    if (error.status === 403) return "没有执行该操作的权限。";
    return error.message;
  }
  return "请求失败，请稍后重试";
}

function QueryError({ error }: { error: unknown }) {
  return <Alert type="error" title={errorMessage(error)} />;
}

type FormValue = {
  name: string;
  kind: JobTemplateReviseRequestV1Kind;
  namespace: string;
  publish: boolean;
};

// 预览结果的纯展示：目标、范围、参数、适用风险与"仅草稿"警示。
export function PreviewResult({ result }: { result: JobTemplatePreviewV1 }) {
  const risk = record(result.risk);
  return (
    <Space direction="vertical" style={{ width: "100%" }} size="small">
      <p>
        目标：{text(record(result.target).name)}（
        {text(record(result.target).canonicalId)}）
      </p>
      <p>
        范围：集群 {text(record(result.scope).cluster)} · 命名空间{" "}
        {text(record(result.scope).namespace)}
      </p>
      <p>参数：{JSON.stringify(result.params)}</p>
      <p>
        适用风险：操作 {text(risk.operationRisk)} · 数据{" "}
        {text(risk.dataRisk)}
        {risk.requiresStepUp ? " · 执行需要二次验证" : ""}
      </p>
      <Alert
        type="warning"
        title="模板预览不会自动成为待执行命令。"
        description="请在命令输入区人工填写实际命令，再评估和确认；服务端会按实际命令重新核对目标、版本、权限与确认。"
      />
      <pre style={{ whiteSpace: "pre-wrap" }}>{result.command}</pre>
    </Space>
  );
}

function TemplateForm({
  initial,
  submitting,
  error,
  reviewed,
  onReview,
  onSubmit,
}: {
  initial?: JobTemplateV1;
  submitting: boolean;
  error: unknown;
  reviewed: boolean;
  onReview: (v: boolean) => void;
  onSubmit: (value: FormValue) => void;
}) {
  const [name, setName] = useState(initial?.name ?? "");
  const [kind, setKind] = useState<JobTemplateReviseRequestV1Kind>(initial?.kind ?? "logs");
  const [namespace, setNamespace] = useState(initial?.namespace ?? "");
  const [publish, setPublish] = useState(initial?.status === "published");
  const invalid = !name.trim() || name.length > 128 || !NAME_PATTERN.test(namespace);
  return (
    <Space direction="vertical" style={{ width: "100%" }} size="middle">
      <div className="filter">
        <label>模板名称</label>
        <Input
          value={name}
          maxLength={128}
          onChange={(e) => setName(e.target.value)}
          placeholder="例如：查看容器日志"
        />
      </div>
      <div className="filter">
        <label>允许的受控操作</label>
        <Select value={kind} options={KINDS} onChange={(v) => setKind(v)} />
      </div>
      <div className="filter">
        <label>适用命名空间</label>
        <Input
          value={namespace}
          maxLength={63}
          onChange={(e) => setNamespace(e.target.value)}
          placeholder="DNS 标签，例如 commerce"
        />
      </div>
      <Checkbox checked={publish} onChange={(e) => setPublish(e.target.checked)}>
        已审核，发布供人工使用（不勾选保存为草稿）
      </Checkbox>
      <Checkbox checked={reviewed} onChange={(e) => onReview(e.target.checked)}>
        已核对目标、范围和变更内容，确认模板只用于受控人工执行
      </Checkbox>
      {error ? <QueryError error={error} /> : null}
      <Button
        type="primary"
        loading={submitting}
        disabled={!reviewed || invalid}
        onClick={() =>
          onSubmit({ name: name.trim(), kind, namespace: namespace.trim(), publish })
        }
      >
        保存模板
      </Button>
    </Space>
  );
}

function UseTemplateDialog({
  template,
  clusterUid,
  close,
}: {
  template: JobTemplateV1;
  clusterUid: string;
  close: () => void;
}) {
  const [pod, setPod] = useState("");
  const [lines, setLines] = useState<number | null>(100);
  const [reviewed, setReviewed] = useState(false);
  const pods = useQuery({
    queryKey: ["template-target-pods", clusterUid, template.namespace],
    queryFn: ({ signal }) =>
      checked(
        getResources(
          { clusterUid, kind: "Pod", namespace: template.namespace, limit: 50 },
          requestOptions(signal),
        ),
      ),
  });
  const options = list(record(pods.data).data).map(record);
  const preview = useMutation({
    mutationFn: () =>
      checked(
        previewJobTemplate(
          template.templateId,
          {
            version: template.latestVersion,
            target: { namespace: template.namespace, name: pod },
            params: template.kind === "logs" ? { name: pod, lines } : { name: pod },
          },
          requestOptions(undefined, true),
        ),
      ),
  });
  const result = record(preview.data).data as unknown as
    | JobTemplatePreviewV1
    | undefined;
  if (result) {
    return (
      <Modal
        title={`命令预览 · ${template.name} v${result.version}`}
        open
        onCancel={close}
        footer={
          <Button type="primary" onClick={close}>
            完成
          </Button>
        }
      >
        <PreviewResult result={result} />
      </Modal>
    );
  }
  const linesInvalid =
    template.kind === "logs" &&
    (lines === null || lines < 10 || lines > 500);
  return (
    <Modal
      title={`填写模板参数 · ${template.name}`}
      open
      onCancel={close}
      footer={null}
    >
      <Space direction="vertical" style={{ width: "100%" }} size="middle">
        <div className="filter">
          <label>目标资源（{template.namespace} 命名空间内的 Pod）</label>
          <Select
            showSearch
            value={pod || undefined}
            placeholder="选择目标 Pod"
            options={options.map((p) => ({ value: text(p.name), label: text(p.name) }))}
            onChange={(v) => setPod(v)}
          />
        </div>
        {template.kind === "logs" && (
          <div className="filter">
            <label>返回行数（10–500）</label>
            <InputNumber
              min={10}
              max={500}
              value={lines ?? undefined}
              onChange={(v) => setLines(v)}
            />
          </div>
        )}
        <Checkbox checked={reviewed} onChange={(e) => setReviewed(e.target.checked)}>
          已核对目标、范围和变更内容，确认仅生成命令预览
        </Checkbox>
        {preview.error && <QueryError error={preview.error} />}
        <Button
          type="primary"
          loading={preview.isPending}
          disabled={!reviewed || !pod || linesInvalid}
          onClick={() => preview.mutate()}
        >
          生成命令预览
        </Button>
      </Space>
    </Modal>
  );
}

export function JobTemplateDrawer({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const client = useQueryClient();
  const { clusterUid, invalid } = useOperationalCluster();
  const [use, setUse] = useState<JobTemplateV1 | null>(null);
  const [revise, setRevise] = useState<JobTemplateV1 | null>(null);
  const [create, setCreate] = useState(false);
  const [reviewed, setReviewed] = useState(false);
  const templates = useQuery({
    queryKey: ["job-templates", clusterUid],
    enabled: open && !!clusterUid && !invalid,
    queryFn: ({ signal }) =>
      checked(
        listJobTemplates({ clusterUid, limit: 100 }, requestOptions(signal)),
      ),
  });
  useEffect(() => {
    if (!open) {
      setUse(null);
      setRevise(null);
      setCreate(false);
      setReviewed(false);
    }
  }, [open]);
  const rows = list(record(templates.data).data).map(
    (r) => r as unknown as JobTemplateV1,
  );
  const refresh = () => void client.invalidateQueries({ queryKey: ["job-templates"] });
  const reviseMutation = useMutation({
    mutationFn: (value: FormValue) =>
      checked(
        reviseJobTemplate(
          revise!.templateId,
          {
            expectedRevision: revise!.revision,
            name: value.name,
            kind: value.kind,
            namespace: value.namespace,
            status: value.publish ? "published" : "draft",
          },
          requestOptions(undefined, true),
        ),
      ),
    onSuccess: () => {
      Modal.success({ title: "已保存新模板版本，旧版本保持不变。" });
      setRevise(null);
      refresh();
    },
  });
  const createMutation = useMutation({
    mutationFn: (value: FormValue) =>
      checked(
        createJobTemplate(
          {
            clusterUid,
            name: value.name,
            kind: value.kind,
            namespace: value.namespace,
            status: value.publish ? "published" : "draft",
          },
          requestOptions(undefined, true),
        ),
      ),
    onSuccess: () => {
      setCreate(false);
      refresh();
    },
  });
  return (
    <Drawer
      title="参数化作业模板"
      open={open}
      onClose={onClose}
      width={760}
      footer={
        <Button disabled={!clusterUid || invalid} onClick={() => setCreate(true)}>
          新建受控模板
        </Button>
      }
    >
      {invalid || !clusterUid ? (
        <Alert type="warning" title="请先选择当前集群。" />
      ) : (
        <>
          {templates.error && <QueryError error={templates.error} />}
          <table className="data-table" style={{ width: "100%" }}>
            <thead>
              <tr>
                <th>模板</th>
                <th>版本</th>
                <th>状态</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((t) => (
                <tr key={t.templateId}>
                  <td>{t.name}</td>
                  <td>v{t.latestVersion}</td>
                  <td>
                    <Status value={t.status} />
                  </td>
                  <td>
                    <Space>
                      <Button
                        size="small"
                        disabled={t.status !== "published"}
                        title={
                          t.status !== "published" ? "只能使用已发布模板。" : undefined
                        }
                        onClick={() => setUse(t)}
                      >
                        使用模板
                      </Button>
                      <Button size="small" onClick={() => setRevise(t)}>
                        修订模板
                      </Button>
                    </Space>
                  </td>
                </tr>
              ))}
              {rows.length === 0 && !templates.isPending && (
                <tr>
                  <td colSpan={4}>当前集群暂无模板。</td>
                </tr>
              )}
            </tbody>
          </table>
        </>
      )}
      {use && (
        <UseTemplateDialog
          template={use}
          clusterUid={clusterUid}
          close={() => setUse(null)}
        />
      )}
      {revise && (
        <Modal
          title="修订模板（新版本）"
          open
          onCancel={() => setRevise(null)}
          footer={null}
        >
          <TemplateForm
            initial={revise}
            submitting={reviseMutation.isPending}
            error={reviseMutation.error}
            reviewed={reviewed}
            onReview={setReviewed}
            onSubmit={(value) => reviseMutation.mutate(value)}
          />
        </Modal>
      )}
      {create && (
        <Modal
          title="新建受控模板"
          open
          onCancel={() => setCreate(false)}
          footer={null}
        >
          <TemplateForm
            submitting={createMutation.isPending}
            error={createMutation.error}
            reviewed={reviewed}
            onReview={setReviewed}
            onSubmit={(value) => createMutation.mutate(value)}
          />
        </Modal>
      )}
    </Drawer>
  );
}

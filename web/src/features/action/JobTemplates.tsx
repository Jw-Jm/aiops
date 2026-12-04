// 受控作业模板（L12）：保存、修订、校验与预览。模板只产出"预览草稿"，
// 不自动填入、不自动执行；实际命令仍须在故障工作台由操作者亲自提交并完成
// 风险评估与二次验证。服务端是唯一的校验与授权来源。
import { useEffect, useId, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, Button, Modal, Space } from "antd";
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
import { V12Drawer, V12Modal } from "../../components/v12/Layer";
import { Note } from "../../components/v12/primitives";
import "./job-templates.css";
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
        适用风险：操作 {text(risk.operationRisk)} · 数据 {text(risk.dataRisk)}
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
  formId,
  error,
  reviewed,
  onReview,
  onSubmit,
}: {
  initial?: JobTemplateV1;
  formId: string;
  error: unknown;
  reviewed: boolean;
  onReview: (value: boolean) => void;
  onSubmit: (value: FormValue) => void;
}) {
  const [name, setName] = useState(initial?.name ?? "");
  const [kind, setKind] = useState<JobTemplateReviseRequestV1Kind>(
    initial?.kind ?? "logs",
  );
  const [namespace, setNamespace] = useState(initial?.namespace ?? "");
  const [publish, setPublish] = useState(initial?.status === "published");
  const [validation, setValidation] = useState("");
  return (
    <form
      id={formId}
      className="v12-template-form"
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        if (!reviewed) {
          setValidation("请核对范围并勾选确认。");
          return;
        }
        if (
          !name.trim() ||
          name.length > 128 ||
          !NAME_PATTERN.test(namespace)
        ) {
          setValidation("请填写模板名称和有效的命名空间。");
          return;
        }
        setValidation("");
        onSubmit({
          name: name.trim(),
          kind,
          namespace: namespace.trim(),
          publish,
        });
      }}
    >
      <div className="v12-template-field">
        <label htmlFor={formId + "-name"}>模板名称</label>
        <input
          id={formId + "-name"}
          type="text"
          value={name}
          maxLength={128}
          onChange={(e) => setName(e.target.value)}
        />
      </div>
      <div className="v12-template-field">
        <label htmlFor={formId + "-kind"}>允许的受控操作</label>
        <select
          id={formId + "-kind"}
          value={kind}
          onChange={(e) =>
            setKind(e.target.value as JobTemplateReviseRequestV1Kind)
          }
        >
          {KINDS.map((k) => (
            <option key={k.value} value={k.value}>
              {k.label}
            </option>
          ))}
        </select>
      </div>
      <div className="v12-template-field">
        <label htmlFor={formId + "-namespace"}>适用命名空间</label>
        <input
          id={formId + "-namespace"}
          type="text"
          value={namespace}
          maxLength={63}
          onChange={(e) => setNamespace(e.target.value)}
          placeholder="DNS 标签，例如 commerce"
        />
      </div>
      <label className="v12-template-check">
        <input
          type="checkbox"
          checked={publish}
          onChange={(e) => setPublish(e.target.checked)}
        />
        已审核，发布供人工使用（不勾选保存为草稿）
      </label>
      <label className="v12-template-check">
        <input
          type="checkbox"
          checked={reviewed}
          onChange={(e) => onReview(e.target.checked)}
        />
        已核对目标、范围和变更内容，确认模板只用于受控人工执行
      </label>
      {validation && (
        <div role="alert" className="v12-template-validation">
          {validation}
        </div>
      )}
      {error ? <QueryError error={error} /> : null}
    </form>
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
  const formId = useId();
  const [validation, setValidation] = useState("");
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
            params:
              template.kind === "logs" ? { name: pod, lines } : { name: pod },
          },
          requestOptions(undefined, true),
        ),
      ),
  });
  const result = record(preview.data).data as unknown as
    | JobTemplatePreviewV1
    | undefined;
  if (result)
    return (
      <V12Modal
        open
        title={`命令预览 · ${template.name} v${result.version}`}
        onClose={close}
        rootClassName="v12-template-layer"
        footer={
          <Button type="primary" onClick={close}>
            完成
          </Button>
        }
      >
        <PreviewResult result={result} />
      </V12Modal>
    );
  return (
    <V12Modal
      open
      title={`填写模板参数 · ${template.name}`}
      onClose={close}
      rootClassName="v12-template-layer"
      footer={
        <>
          <Button onClick={close}>取消</Button>
          <Button
            type="primary"
            htmlType="submit"
            form={formId}
            loading={preview.isPending}
          >
            生成命令预览
          </Button>
        </>
      }
    >
      <form
        id={formId}
        className="v12-template-form"
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          if (!reviewed) {
            setValidation("请核对范围并勾选确认。");
            return;
          }
          if (
            !pod ||
            !options.some((p) => text(p.name) === pod) ||
            pods.isError ||
            (template.kind === "logs" &&
              (lines === null ||
                !Number.isInteger(lines) ||
                lines < 10 ||
                lines > 500))
          ) {
            setValidation("请选择当前授权目标，并填写10–500的整数行数。");
            return;
          }
          setValidation("");
          preview.mutate();
        }}
      >
        <div className="v12-template-field">
          <label
            htmlFor={formId + "-target"}
          >{`目标资源（${template.namespace} 命名空间内的 Pod）`}</label>
          <select
            id={formId + "-target"}
            value={pod}
            disabled={pods.isPending || pods.isError}
            onChange={(e) => setPod(e.target.value)}
          >
            <option value="">选择目标 Pod</option>
            {options.map((p) => (
              <option key={text(p.canonicalId)} value={text(p.name)}>
                {text(p.name)}
              </option>
            ))}
          </select>
        </div>
        {template.kind === "logs" && (
          <>
            <div className="v12-template-field">
              <label htmlFor={formId + "-lines"}>返回行数（10–500）</label>
              <input
                id={formId + "-lines"}
                type="number"
                min={10}
                max={500}
                step={1}
                value={lines ?? ""}
                onChange={(e) =>
                  setLines(
                    e.target.value === "" ? null : Number(e.target.value),
                  )
                }
              />
              <span className="hint">10–500 的整数。</span>
            </div>
            <Note>
              固定模板：kubectl logs 目标 -n 命名空间 --tail
              行数；仅允许字面量参数。
            </Note>
          </>
        )}
        <label className="v12-template-check">
          <input
            type="checkbox"
            checked={reviewed}
            onChange={(e) => setReviewed(e.target.checked)}
          />
          已核对目标、范围和变更内容，确认仅生成命令预览
        </label>
        {validation && (
          <div className="v12-template-validation" role="alert">
            {validation}
          </div>
        )}
        {pods.error && <QueryError error={pods.error} />}{" "}
        {preview.error && <QueryError error={preview.error} />}
      </form>
    </V12Modal>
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
  const reviseForm = useId(),
    createForm = useId();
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
  const rows = list(templates.isError ? [] : record(templates.data).data).map(
    (r) => r as unknown as JobTemplateV1,
  );
  const refresh = () =>
    void client.invalidateQueries({ queryKey: ["job-templates"] });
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
    <V12Drawer
      title="参数化作业模板"
      open={open}
      onClose={onClose}
      width={540}
      rootClassName="v12-template-layer"
      footer={
        <Button
          type="primary"
          disabled={!clusterUid || invalid}
          onClick={() => {
            setReviewed(false);
            createMutation.reset();
            setCreate(true);
          }}
        >
          新建受控模板
        </Button>
      }
    >
      {invalid || !clusterUid ? (
        <Alert type="warning" title="请先选择当前集群。" />
      ) : (
        <>
          {templates.error && <QueryError error={templates.error} />}
          <div style={{ overflowX: "auto" }}>
            <table className="v12-template-table">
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
                      <span className="v12-template-status">
                        <i aria-hidden />
                        {t.status === "published" ? "已发布" : "草稿"}
                      </span>
                    </td>
                    <td>
                      <div className="v12-template-table-actions">
                        <Button
                          size="small"
                          type="primary"
                          disabled={t.status !== "published"}
                          title={
                            t.status !== "published"
                              ? "只能使用已发布模板。"
                              : undefined
                          }
                          onClick={() => setUse(t)}
                        >
                          使用模板
                        </Button>
                        <Button
                          size="small"
                          type="text"
                          onClick={() => {
                            setReviewed(false);
                            reviseMutation.reset();
                            setRevise(t);
                          }}
                        >
                          修订模板
                        </Button>
                      </div>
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
          </div>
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
        <V12Modal
          title="修订模板（新版本）"
          open
          onClose={() => setRevise(null)}
          rootClassName="v12-template-layer"
          footer={
            <>
              <Button onClick={() => setRevise(null)}>取消</Button>
              <Button
                type="primary"
                htmlType="submit"
                form={reviseForm}
                loading={reviseMutation.isPending}
              >
                保存模板
              </Button>
            </>
          }
        >
          <TemplateForm
            initial={revise}
            formId={reviseForm}
            error={reviseMutation.error}
            reviewed={reviewed}
            onReview={setReviewed}
            onSubmit={(value) => reviseMutation.mutate(value)}
          />
        </V12Modal>
      )}
      {create && (
        <V12Modal
          title="新建受控模板"
          open
          onClose={() => setCreate(false)}
          rootClassName="v12-template-layer"
          footer={
            <>
              <Button onClick={() => setCreate(false)}>取消</Button>
              <Button
                type="primary"
                htmlType="submit"
                form={createForm}
                loading={createMutation.isPending}
              >
                保存模板
              </Button>
            </>
          }
        >
          <TemplateForm
            formId={createForm}
            error={createMutation.error}
            reviewed={reviewed}
            onReview={setReviewed}
            onSubmit={(value) => createMutation.mutate(value)}
          />
        </V12Modal>
      )}
    </V12Drawer>
  );
}

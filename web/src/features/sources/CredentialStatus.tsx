import { Tag } from "antd";
import { record, text, displayTime } from "../../components/data";

const labels: Record<string, string> = {
  effective: "运行凭据与登记引用一致",
  pending: "轮换已登记，运行材料待生效",
  undeclared: "凭据文件未声明绑定",
  unavailable: "运行凭据文件不可用",
  stale: "运行凭据证明已过期",
  disabled: "来源或集群已停用",
};
const reasons: Record<string, string> = {
  managed_material_unavailable:
    "已保存的连接材料不可用，或与当前引用、凭据修订、范围不匹配；采集保持停止",
  readonly_check_unavailable: "当前凭据尚无有效的只读核验证明",
  runtime_material_unobserved: "尚无运行端材料证明，保存成功不代表凭据已生效",
  registration_disabled: "来源或集群已停用",
  rotation_recorded_runtime_pending:
    "登记修订已前进；运行端核对当前凭据材料前，采集保持停止",
  credential_binding_matched: "凭据文件声明的引用与登记一致，材料按修订绑定",
  credential_binding_undeclared:
    "旧版凭据文件未声明引用；无法证明与登记一致，仅表示未发现不一致",
  credential_file_unreadable: "采集器当前读不到凭据文件",
  credential_observation_stale: "运行端最近未刷新材料证明，按未证实处理",
  readonly_check_material_bound: "以当前修订通过只读核验的凭据为运行材料证明",
};

export function CredentialStatus({
  value,
  credentialRevision,
}: {
  value: unknown;
  credentialRevision?: unknown;
}) {
  const proof = record(value);
  const state = text(proof.state);
  const running = Number(proof.credentialRevision ?? 0);
  const registered = Number(credentialRevision ?? 0);
  return (
    <div>
      <Tag
        color={
          state === "effective"
            ? "green"
            : state === "pending" || state === "stale"
              ? "orange"
              : state === "unavailable"
                ? "red"
                : "default"
        }
      >
        {text(proof.reason) === "readonly_check_unavailable"
          ? "运行凭据暂无有效核验证明"
          : text(proof.reason) === "managed_material_unavailable"
            ? "管理凭据材料尚不可用"
            : (labels[state] ?? "尚未读取凭据状态")}
      </Tag>
      {state && (
        <div className="muted">
          <span>{reasons[text(proof.reason)] ?? "凭据状态原因未知"}</span>
          <br />
          登记凭据修订 {text(credentialRevision) || "未知"}
          {running > 0 && <> · 运行生效修订 {running}</>}
          {registered > 0 && running > 0 && running < registered && (
            <span className="status-note">
              新凭据尚未生效，采集在此期间保持停止
            </span>
          )}
          {Boolean(proof.observedAt) && (
            <>
              <br />
              核对于 {displayTime(proof.observedAt)}
            </>
          )}
          {Boolean(proof.materialDigest) && (
            <>
              <br />
              材料摘要 {text(proof.materialDigest)}
            </>
          )}
        </div>
      )}
    </div>
  );
}

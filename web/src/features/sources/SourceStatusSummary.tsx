import { record } from "../../components/data";
import { Status } from "../../components/Status";

// Registration is not a connection/permission/collection success claim.
export function SourceStatusSummary({
  source,
}: {
  source: Record<string, unknown>;
}) {
  const credential = record(source.credential),
    permission = record(source.permission),
    collection = record(source.collection);
  const problem =
    source.status !== "active"
      ? ""
      : permission.state === "failed"
        ? "只读权限未通过"
        : credential.state === "unavailable"
          ? "凭据材料不可用"
          : collection.state === "incompatible"
            ? "范围不兼容"
            : collection.state === "degraded"
              ? "采集证明不完整"
              : permission.state === "expired" || credential.state === "stale"
                ? "核验证明已过期"
                : collection.state === "observing"
                  ? "核心资源正在观测"
                  : record(source.queryCapability).verification === "verified"
                    ? "只读查询已准入"
                    : "采集与准入待核验";
  return (
    <div className="v12-source-status-summary">
      <Status
        value={source.status ?? "unknown"}
        label={
          source.status === "active"
            ? "已启用"
            : source.status === "disabled"
              ? "已停用"
              : "登记状态未知"
        }
      />
      {problem && (
        <div
          className={
            ["只读权限未通过", "凭据材料不可用", "范围不兼容"].includes(problem)
              ? "v12-access-problem"
              : "v12-access-secondary"
          }
        >
          {problem}
        </div>
      )}
    </div>
  );
}

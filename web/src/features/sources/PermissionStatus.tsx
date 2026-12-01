import { Tag } from "antd";
import { record, text, displayTime } from "../../components/data";

const labels: Record<string, string> = {
  passed: "核心资源只读权限已核验",
  failed: "只读权限核验未通过",
  unknown: "无法证明只读权限",
  pending: "当前修订待核验",
  expired: "只读权限回执已过期",
  disabled: "来源或集群已停用",
};
const reasons: Record<string, string> = {
  readonly_scope_verified:
    "仅证明声明范围内的核心资源权限，允许固定控制租约操作",
  unsupported_source_type: "此类来源尚无适用的只读权限核验证据",
  invalid_scope: "声明范围无效",
  review_unavailable: "权限检查服务不可用",
  invalid_review: "权限检查响应无效",
  review_incomplete: "权限检查结果不完整",
  excess_permission: "凭据具有超出只读边界的权限",
  read_permission_missing: "缺少核心资源读取权限",
  authentication_failed: "凭据认证失败",
  review_denied: "无权检查当前凭据的权限",
  credential_invalid: "凭据不可用或有效期不足",
  not_checked: "尚无当前修订的权限回执",
  registration_disabled: "来源或集群已停用",
  check_expired: "需要重新核验当前凭据",
};

export function PermissionStatus({ value }: { value: unknown }) {
  const proof = record(value);
  const state = text(proof.state);
  return (
    <div>
      <Tag
        color={
          state === "passed" ? "green" : state === "failed" ? "red" : "default"
        }
      >
        {labels[state] ?? "尚未读取权限回执"}
      </Tag>
      {state && (
        <div className="muted">
          <span>{reasons[text(proof.reason)] ?? "权限核验原因未知"}</span>
          <br />
          修订 {text(proof.sourceRevision)}
          {Boolean(proof.checkedAt) && (
            <> · 核验于 {displayTime(proof.checkedAt)}</>
          )}
          {Boolean(proof.validUntil) && (
            <>
              <br />
              回执有效至 {displayTime(proof.validUntil)}
            </>
          )}
        </div>
      )}
    </div>
  );
}

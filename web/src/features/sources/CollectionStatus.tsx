import { Tag } from "antd";
import { record, text, displayTime } from "../../components/data";

const labels: Record<string, string> = {
  unknown: "暂无此类来源的采集证明",
  pending: "当前修订待采集",
  observing: "核心资源正在观测",
  degraded: "核心采集证明不完整",
  disabled: "来源或集群已停用",
  incompatible: "范围声明与采集器不兼容",
};

export function CollectionStatus({ value }: { value: unknown }) {
  const proof = record(value);
  const state = text(proof.state);
  return (
    <div>
      <Tag
        color={
          state === "observing"
            ? "green"
            : state === "degraded"
              ? "orange"
              : "default"
        }
      >
        {labels[state] ?? "尚未读取采集证明"}
      </Tag>
      {state && (
        <div className="muted">
          修订 {text(proof.sourceRevision)} · 核心资源类型{" "}
          {text(proof.healthyKinds)}/{text(proof.requiredKinds)}
          <br />
          核对于 {displayTime(proof.checkedAt)}
        </div>
      )}
    </div>
  );
}

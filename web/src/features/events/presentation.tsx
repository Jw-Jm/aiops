import { text } from "../../components/data";
export const eventLabels: Record<string, string> = {
  firing: "触发中",
  resolved: "已恢复",
  critical: "严重",
  warning: "警告",
  info: "提示",
  open: "未确认",
  acknowledged: "已确认",
  investigating: "调查中",
  mitigating: "处置中",
  suppressed: "已抑制",
  closed: "已关闭",
  confirmed: "已确认根因",
  probable: "可能根因",
  unresolved: "尚无定论",
  inconclusive: "尚无定论",
  unverified: "待验证",
  unknown: "未知",
};
export function EventTag({ value }: { value: string }) {
  const tone = ["critical", "firing"].includes(value)
    ? "red"
    : value === "warning"
      ? "amber"
      : ["resolved", "confirmed", "closed"].includes(value)
        ? "green"
        : ["info", "probable"].includes(value)
          ? "blue"
          : undefined;
  return (
    <span className="v12-event-tag" data-tone={tone}>
      <i aria-hidden />
      {eventLabels[value] || value || "未知"}
    </span>
  );
}
export function eventTime(value: unknown) {
  const raw = text(value);
  return Number.isFinite(Date.parse(raw))
    ? new Intl.DateTimeFormat("zh-CN", {
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
        hour12: false,
        timeZone: "Asia/Shanghai",
      }).format(new Date(raw))
    : "未知";
}
export function eventDate(value: unknown) {
  const raw = text(value);
  return Number.isFinite(Date.parse(raw))
    ? new Intl.DateTimeFormat("zh-CN", {
        year: "numeric",
        month: "2-digit",
        day: "2-digit",
        timeZone: "Asia/Shanghai",
      })
        .format(new Date(raw))
        .replaceAll("/", "-")
    : "未知";
}
export function eventTitle(row: Record<string, unknown>, name: string) {
  return (
    [
      name || text(row.resourceCanonicalId),
      text(row.normalizedSymptom || row.title || row.ruleId),
    ]
      .filter(Boolean)
      .join(" ") || "（无标题）"
  );
}

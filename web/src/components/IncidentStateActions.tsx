import { useEffect, useRef, useState } from "react";
import { Button, Input } from "antd";
import { useMutation } from "@tanstack/react-query";
import { transitionIncident } from "../api/generated/platform";
import { checked, requestOptions } from "../api/client";
import { QueryState } from "./QueryState";
import { V12Modal } from "./v12/Layer";
import { Field, Note } from "./v12/primitives";

export function IncidentStateActions({
  incidentId,
  state,
  revision,
  onChanged,
}: {
  incidentId: string;
  state: string;
  revision: number;
  onChanged: () => void | Promise<void>;
}) {
  const [reason, setReason] = useState(""),
    [open, setOpen] = useState(false),
    [target, setTarget] = useState(""),
    [invalid, setInvalid] = useState(false);
  const active = useRef(true),
    controller = useRef(new AbortController());
  useEffect(() => {
    active.current = true;
    controller.current = new AbortController();
    return () => {
      active.current = false;
      controller.current.abort();
    };
  }, []);
  const change = useMutation({
    mutationFn: (targetState: string) =>
      checked(
        transitionIncident(
          incidentId,
          { expectedRevision: revision, targetState, reason: reason.trim() },
          requestOptions(controller.current.signal, true),
        ),
        false,
        () => active.current,
      ),
    onSuccess: async () => {
      if (active.current) {
        setReason("");
        await onChanged();
        if (active.current) setOpen(false);
      }
    },
  });
  const actions = [
    ...(state === "open" ? [["acknowledged", "确认受理"]] : []),
    ...(["open", "acknowledged"].includes(state)
      ? [["mitigating", "开始处置"]]
      : []),
    ...(state === "resolved" ? [["closed", "关闭故障"]] : []),
  ];
  return (
    <>
      <Button
        type="primary"
        disabled={!actions.length || change.isPending}
        onClick={() => {
          setReason("");
          setTarget(actions[0]?.[0] ?? "");
          setInvalid(false);
          change.reset();
          setOpen(true);
        }}
      >
        更新处理状态
      </Button>
      <V12Modal
        open={open}
        title="更新故障处理状态"
        onClose={() => {
          if (!change.isPending) setOpen(false);
        }}
        closeDisabled={change.isPending}
        footer={
          <>
            <Button disabled={change.isPending} onClick={() => setOpen(false)}>
              取消
            </Button>
            <Button
              type="primary"
              loading={change.isPending}
              disabled={change.isPending}
              onClick={() => {
                if (
                  !reason.trim() ||
                  !actions.some(([value]) => value === target)
                ) {
                  setInvalid(true);
                  return;
                }
                change.mutate(target);
              }}
            >
              保存状态
            </Button>
          </>
        }
      >
        <Field label="目标状态">
          <select
            aria-label="目标状态"
            value={target}
            disabled={change.isPending}
            onChange={(e) => setTarget(e.target.value)}
          >
            {actions.map(([value, label]) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </select>
        </Field>
        <Field label="处理说明">
          <Input.TextArea
            aria-label="处理说明"
            placeholder="填写本次状态变更的处理说明"
            maxLength={1000}
            value={reason}
            disabled={change.isPending}
            onChange={(e) => setReason(e.target.value)}
            rows={3}
          />
        </Field>
        <Note>
          告警恢复由来源观测决定。仅在已恢复后关闭故障；本次变更绑定当前记录版本。
        </Note>
        {invalid && (
          <p role="alert" className="v12-error">
            请选择允许的目标状态并填写处理说明。
          </p>
        )}
        {change.error && (
          <QueryState loading={false} error={change.error} retry={onChanged} />
        )}
      </V12Modal>
    </>
  );
}

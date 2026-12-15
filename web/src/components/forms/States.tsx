/**
 * DuckOS V1 — typed state panels.
 *
 * Every page renders one of these instead of inventing a state.
 * They share the same vocabulary across the dashboard so a
 * "loading" pill in one place behaves identically to a "loading"
 * panel elsewhere.
 */
import { type ReactNode } from "react";
import { useLocale } from "../../i18n/useLocale";
import { v4t } from "../../i18n/v4-strings";

export type State =
  | "loading"
  | "empty"
  | "error"
  | "degraded"
  | "permission"
  | "missing-contract"
  | "stale"
  | "unsupported"
  | "intentionally-disabled";

interface StatePanelProps {
  state: State;
  title?: string;
  body?: ReactNode;
  actions?: ReactNode;
  detail?: ReactNode;
}

export function StatePanel({
  state,
  title,
  body,
  actions,
  detail,
}: StatePanelProps) {
  const locale = useLocale();
  return (
    <div className="v1-state" data-state={state}>
      <div className="state-head">
        <span className="v1-dot" data-state={dotFor(state)} />
        <h3>{title ?? v4t(locale, `state.${state}.title`)}</h3>
      </div>
      <div className="state-body">
        {body ?? v4t(locale, `state.${state}.body`)}
      </div>
      {detail && <div className="state-detail">{detail}</div>}
      {actions && <div className="state-actions">{actions}</div>}
    </div>
  );
}

function dotFor(state: State): "good" | "warn" | "bad" | "unknown" {
  switch (state) {
    case "loading":
      return "unknown";
    case "empty":
      return "unknown";
    case "error":
      return "bad";
    case "degraded":
      return "warn";
    case "permission":
      return "bad";
    case "missing-contract":
      return "warn";
    case "stale":
      return "warn";
    case "unsupported":
      return "warn";
    case "intentionally-disabled":
      return "unknown";
  }
}

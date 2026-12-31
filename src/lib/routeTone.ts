import { tr } from "../i18n/index.ts";
import type { LiveFlow } from "../types/network";

export type RouteTone = "direct" | "proxy" | "mixed" | "blocked" | "unknown";

const NEUTRAL = "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]";

export const ROUTE_BADGE: Record<RouteTone, string> = {
  direct: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]",
  proxy: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]",
  mixed: NEUTRAL,
  blocked: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]",
  unknown: NEUTRAL,
};

export const ROUTE_COLOR: Record<RouteTone, string> = {
  direct: "var(--u5-ok)",
  proxy: "var(--u5-blue)",
  mixed: "var(--u5-ink-2)",
  blocked: "var(--u5-bad)",
  unknown: "var(--u5-ink-3)",
};

export const ROUTE_NAME: Record<RouteTone, string> = {
  direct: tr("直连"),
  proxy: tr("代理"),
  mixed: tr("混合"),
  blocked: tr("已拦截"),
  unknown: tr("未确定"),
};

export const FLOW_TONE: Record<LiveFlow["action"], RouteTone> = {
  allow: "direct",
  proxy: "proxy",
  block: "blocked",
  unknown: "unknown",
};

interface RoutedRow {
  egress?: string;
  isProxy: boolean;
  mixed?: boolean;
}

export function routeTone(row: RoutedRow): RouteTone {
  if (row.mixed) return "mixed";
  if (row.egress === "UNKNOWN") return "unknown";
  if (row.egress === "REJECT" || row.egress === "REJECT-DROP") return "blocked";
  return row.isProxy ? "proxy" : "direct";
}

/** The exit of a row, or what stands in for it when the row has no single exit. */
export function routeLabel(row: RoutedRow): string {
  const tone = routeTone(row);
  return tone === "mixed" || tone === "unknown" ? ROUTE_NAME[tone] : row.egress || ROUTE_NAME[tone];
}

/** Direct plus proxy is mixed. Blocked and undetermined traffic gives way to a known route. */
export function mergeTone(a: RouteTone, b: RouteTone): RouteTone {
  const known = (tone: RouteTone) => tone !== "blocked" && tone !== "unknown";
  if (a === b || !known(b)) return a;
  return known(a) ? "mixed" : b;
}

/** Names the agent's own entries in a ranking. Rules and nodes of the user stay as they are. */
export function rankLabel(row: { key: string; label?: string }): string {
  const label = row.label || row.key;
  if (label.startsWith("GatewayDirect") || label.startsWith("网关直连")) return tr("绕过 OpenClash（内核转发）");
  if (label.startsWith("Undetermined")) return tr("来源未确定");
  return label === "UNKNOWN" ? tr("未确定") : label;
}

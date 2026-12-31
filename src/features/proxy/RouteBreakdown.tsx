import { tr } from "../../i18n/index.ts";
import type { LiveRouteRow, LiveTrafficAnalyticsResponse } from "../../engine/liveAdapter";
import { fmtBytes, fmtCount } from "../../lib/format";
import { ROUTE_COLOR, type RouteTone } from "../../lib/routeTone";
import { cleanPolicyGroupName } from "./ProxyHelpers";

const MAX_EXITS = 8;

const KINDS: Record<string, [tone: RouteTone, label: string]> = {
  clash: ["direct", tr("OpenClash 直连（DIRECT）")],
  bypass: ["direct", tr("绕过 OpenClash（内核转发）")],
  direct: ["direct", tr("直连（未细分）")],
  proxy: ["proxy", tr("代理（未细分）")],
  blocked: ["blocked", tr("已拦截")],
  undetermined: ["unknown", tr("未确定")],
  unsourced: ["unknown", tr("来源未确定")],
  shortlived: ["unknown", tr("未归属的短时流量")],
};

interface Line extends Pick<LiveRouteRow, "down" | "up" | "total" | "conns"> {
  key: string;
  label: string;
  tone?: RouteTone;
}

function exitLines(exits: LiveRouteRow[]): Line[] {
  const lines = exits.slice(0, MAX_EXITS).map((r): Line => ({
    ...r, key: `exit:${r.group}`, tone: "proxy", label: tr("代理：{0}", cleanPolicyGroupName(r.group ?? "")),
  }));
  const more = exits.slice(MAX_EXITS);
  if (more.length === 0) return lines;
  const sum = (key: "down" | "up" | "total") => more.reduce((n, r) => n + r[key], 0);
  const conns = more.every((r) => r.conns !== undefined) ? more.reduce((n, r) => n + (r.conns ?? 0), 0) : undefined;
  return [...lines, { key: "exits", tone: "proxy", label: tr("其他 {0} 个出口组", more.length), down: sum("down"), up: sum("up"), total: sum("total"), conns }];
}

/** Where the bytes of the period finally went. The lines add up to the period total. */
export function RouteBreakdown({ data }: { data: Pick<LiveTrafficAnalyticsResponse, "routes" | "summary"> }) {
  const routes = data.routes ?? [];
  if (routes.length === 0) return null;
  const firstExit = routes.findIndex((r) => r.id === "exit");
  const lines = routes.flatMap((r, i): Line[] => {
    if (r.id === "exit") return i === firstExit ? exitLines(routes.filter((x) => x.id === "exit")) : [];
    const [tone, label] = KINDS[r.id] ?? ["unknown", r.id];
    return [{ ...r, key: r.id, tone, label }];
  });
  const { totalDown: down, totalUp: up, totalConns: conns } = data.summary;
  const total = down + up;
  const row = (line: Line) => {
    const pct = total > 0 ? (line.total / total) * 100 : 0;
    return (
      <tr key={line.key} className="whitespace-nowrap [&>*]:py-1.5">
        <th scope="row" className="text-left font-normal text-[var(--u5-ink)]" title={line.label}>
          <span className="flex min-w-0 items-center gap-1.5">
            {line.tone && <i aria-hidden="true" className="h-2 w-2 shrink-0 rounded-full" style={{ background: ROUTE_COLOR[line.tone] }} />}
            <span className="truncate">{line.label}</span>
          </span>
        </th>
        <td className="hidden @[600px]:table-cell">
          <span className="text-[var(--rate-up)]">↑{fmtBytes(line.up)}</span>{" "}
          <span className="text-[var(--rate-down)]">↓{fmtBytes(line.down)}</span>
        </td>
        <td className="text-[var(--u5-ink)]" title={`${line.total.toLocaleString()} B`}>{fmtBytes(line.total)}</td>
        <td>{line.total > 0 && pct < 0.1 ? "<0.1%" : `${pct.toFixed(1)}%`}</td>
        <td title={line.conns?.toLocaleString()}>{fmtCount(line.conns)}</td>
      </tr>
    );
  };
  return (
    <section className="@container min-w-0" aria-label={tr("最终去向")}>
      <h3 className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{tr("最终去向")}</h3>
      <table className="mt-1.5 w-full table-fixed text-right u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
        <thead>
          <tr className="border-b border-[var(--u5-hairline)] align-bottom text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] [&>th]:py-1.5 [&>th]:font-medium">
            <th className="w-[42%] text-left @[600px]:w-[34%]">{tr("路由方式")}</th>
            <th className="hidden @[600px]:table-cell">{tr("上传 / 下载")}</th>
            <th>{tr("流量")}</th>
            <th>{tr("占比")}</th>
            <th className="pl-1 leading-tight">{tr("本期新增连接")}</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-[var(--u5-hairline)]">{lines.map(row)}</tbody>
        <tfoot className="border-t border-[var(--u5-hairline)] [&>tr>*]:font-semibold">{row({ key: "total", label: tr("合计"), down, up, total, conns })}</tfoot>
      </table>
    </section>
  );
}

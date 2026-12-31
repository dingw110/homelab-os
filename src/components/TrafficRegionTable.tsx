import { tr } from "../i18n/index.ts";
import { fmtBytes, fmtCount, type RegionSum, type RegionTrafficRow } from "../engine/regionTraffic";
import { ROUTE_COLOR } from "../lib/routeTone";

const ROUTES = ["direct", "proxy"] as const;

export const REGION_NOTES = {
  region: tr("地区按目标服务器判定，直连与代理按最终出口判定"),
  direct: tr("直连包含 Apple、区域与本地服务、其他直连流量，以及绕过 OpenClash 由内核转发的流量"),
  proxy: tr("代理指经代理节点转发的流量"),
};

function ShareCell({ sum, located }: { sum: RegionSum; located: boolean }) {
  const direct = sum.total > 0 ? Math.round((sum.direct / sum.total) * 100) : 0;
  return (
    <td className="pl-2">
      <div className="flex flex-col items-end gap-1">
        <span className="text-[length:var(--u5-fs-xs)] leading-none text-[var(--u5-ink-2)]">
          {sum.total > 0 && sum.sharePct < 0.1 ? "<0.1%" : `${sum.sharePct.toFixed(1)}%`}
        </span>
        <div className="h-[4px] w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
          <div
            className="flex h-full overflow-hidden rounded-full bg-[var(--u5-ink-3)]"
            style={{ width: `${Math.min(100, sum.sharePct)}%`, minWidth: sum.total > 0 ? "2px" : undefined }}
          >
            {located && direct > 0 && <div className="h-full bg-[var(--u5-ok)]" style={{ width: `${direct}%` }} />}
            {located && direct < 100 && <div className="h-full bg-[var(--u5-blue)]" style={{ width: `${100 - direct}%` }} />}
          </div>
        </div>
      </div>
    </td>
  );
}

/** Everything right of the region name. All rows of the table share these cells. */
function SumCells({ sum, expandable, located = false }: { sum: RegionSum; expandable: boolean; located?: boolean }) {
  const { conns, directConns, proxyConns } = sum;
  const split = directConns !== undefined && proxyConns !== undefined
    ? tr("直连 {0} / 代理 {1}", directConns.toLocaleString(), proxyConns.toLocaleString())
    : conns?.toLocaleString();
  return (
    <>
      {ROUTES.map((route) => (
        <td key={route} style={{ color: sum[route] ? ROUTE_COLOR[route] : "var(--u5-ink-3)" }} title={`${sum[route].toLocaleString()} B`}>
          {fmtBytes(sum[route])}
        </td>
      ))}
      {expandable && <ShareCell sum={sum} located={located} />}
      <td className="truncate text-[var(--u5-ink-2)]" title={split}>
        {expandable ? fmtCount(conns) : conns?.toLocaleString() ?? "—"}
      </td>
    </>
  );
}

function SumRow({ label, sum, expandable }: { label: string; sum: RegionSum; expandable: boolean }) {
  return (
    <tr className="whitespace-nowrap [&>*]:py-1.5">
      <th scope="row" className="truncate text-left font-normal">{label}</th>
      <SumCells sum={sum} expandable={expandable} />
    </tr>
  );
}

export function TrafficRegionTable({ rows, unknown, totals, expandable, active, onPick, onHover, onBlur }: {
  rows: RegionTrafficRow[];
  unknown: RegionSum;
  totals: RegionSum;
  expandable: boolean;
  active: string;
  onPick: (code: string) => void;
  onHover: (code: string) => void;
  onBlur?: () => void;
}) {
  const widths = expandable ? ["25%", "18%", "18%", "18%", "21%"] : ["24%", "26%", "26%", "24%"];
  return (
    <table className="w-full table-fixed text-right u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)] @[360px]:text-[length:var(--u5-fs-sm)]">
      <colgroup>{widths.map((width, i) => <col key={i} style={{ width }} />)}</colgroup>
      <thead>
        <tr className="border-b border-[var(--u5-hairline)] align-bottom text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] [&>th]:py-1.5 [&>th]:font-medium">
          <th className="text-left" title={REGION_NOTES.region}>{tr("服务器地区")}</th>
          <th title={REGION_NOTES.direct}>{tr("直连")}</th>
          <th title={REGION_NOTES.proxy}>{tr("代理")}</th>
          {expandable && <th>{tr("占比")}</th>}
          <th className="pl-1 leading-tight">{tr("本期新增连接")}</th>
        </tr>
      </thead>
      <tbody className="divide-y divide-[var(--u5-hairline)]">
        {rows.map((r) => {
          const isActive = active === r.code;
          return (
            <tr
              key={r.code}
              className={`whitespace-nowrap transition-colors [&>*]:py-1.5 ${isActive ? "bg-[var(--u5-selected)]" : "hover:bg-[var(--u5-hover)]"}`}
              onPointerEnter={(e) => { if (e.pointerType === "mouse") onHover(r.code); }}
              onPointerLeave={(e) => { if (e.pointerType === "mouse") onHover(""); }}
            >
              <th scope="row" className="text-left font-normal">
                <button
                  type="button"
                  className={`flex w-full items-center gap-1.5 text-left leading-[18px] ${isActive ? "text-[var(--u5-blue)]" : "text-[var(--u5-ink)]"}`}
                  title={r.label}
                  aria-pressed={isActive}
                  onClick={() => onPick(isActive ? "" : r.code)}
                  onBlur={onBlur}
                >
                  <span aria-hidden="true" className="shrink-0 text-[length:var(--u5-fs-md)] leading-none">{r.flag}</span>
                  <span className="truncate">{r.label}</span>
                </button>
              </th>
              <SumCells sum={r} expandable={expandable} located />
            </tr>
          );
        })}
      </tbody>
      <tfoot className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] [&>tr:last-child>*]:font-semibold">
        <SumRow label={tr("未知地区")} sum={unknown} expandable={expandable} />
        <SumRow label={tr("合计")} sum={totals} expandable={expandable} />
      </tfoot>
    </table>
  );
}

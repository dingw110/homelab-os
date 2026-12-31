import { tr } from "../i18n/index.ts";
import {
  IconChevronLeft as ChevronLeft,
  IconChevronRight as ChevronRight,
} from "./v5/KubaiIcons";
import { memo, useState, type ReactNode } from "react";
import { world } from "../data/trafficMap";
import { fmtBytes, routeCount, trafficByRegion } from "../engine/regionTraffic";
import type { LiveTrafficAnalyticsResponse } from "../engine/liveAdapter";
import { fmtTime } from "../lib/format";
import { ROUTE_COLOR } from "../lib/routeTone";
import { REGION_NOTES, TrafficRegionTable } from "./TrafficRegionTable";

type Region = ReturnType<typeof trafficByRegion>["rows"][number];
// Fixed display point for this installation, derived from HA at whole-degree
// precision. Neither the address nor precise coordinates enter the bundle.
const home = [406, 150];
const routes = ["direct", "proxy"] as const;
const land = Object.values(world).map(([, , d]) => d).join("");
const BaseMap = memo(function BaseMap() {
  return <path d={land} fill="var(--u5-hairline)" stroke="var(--u5-surface)" strokeWidth="1" />;
});

function RouteBundle({row, peak}: {row: Region; peak: number}) {
  const [x,y] = world[row.code], [hx,hy] = home;
  const dx = x - hx, dy = y - hy, dist = Math.max(1, Math.hypot(dx,dy));
  const lift = Math.min(175, 36 + dist * .27);
  const both = row.direct > 0 && row.proxy > 0;
  return (
    <g>
      <title>{tr("{0} / 直连 {1} / 代理 {2}", row.label, fmtBytes(row.direct), fmtBytes(row.proxy))}</title>
      {routes.map(route => {
        const count = routeCount(row[route], peak);
        // Fan out normal to the route. With both modes, use a separate lane
        // even when one of them weighs much less than the other.
        const shift = both && route === "proxy" ? (dist < 150 ? -1 : .46) : 1;
        return Array.from({length: count}, (_,i) => {
          const offset = lift * shift + (i - (count-1)/2) * 12;
          const cx = (x + hx)/2 + (dx < 0 ? -dy : dy) / dist * offset;
          const cy = (y + hy)/2 - Math.abs(dx) / dist * offset;
          return <path key={route+i} data-route={route} d={`M${hx} ${hy} Q${cx.toFixed(1)} ${cy.toFixed(1)} ${x} ${y}`}
            fill="none" stroke={ROUTE_COLOR[route]} strokeWidth="1" vectorEffect="non-scaling-stroke" opacity=".8" />;
        });
      })}
      <circle cx={x} cy={y} r="6" stroke="var(--u5-surface)" strokeWidth="2.5"
        fill={row.direct >= row.proxy ? ROUTE_COLOR.direct : ROUTE_COLOR.proxy} />
    </g>
  );
}

export const TrafficRegions = memo(function TrafficRegions({
  data,
  headerAction,
  subHeader,
  hideWindowBadge = false,
  bare = false,
  expandable = false,
  busy = false,
  activeCode,
  onSelectCode,
}: {
  data: Pick<LiveTrafficAnalyticsResponse, "summary" | "countries" | "countryRates" | "countryRatesAt" | "window" | "dataUpdatedAt">;
  headerAction?: ReactNode;
  subHeader?: ReactNode;
  hideWindowBadge?: boolean;
  bare?: boolean;
  expandable?: boolean;
  /** Another period is loading; keep showing this one meanwhile. */
  busy?: boolean;
  activeCode?: string;
  onSelectCode?: (code: string) => void;
}) {
  const {rows, peak, unknown, totals} = trafficByRegion(data);
  const [highlight, setHighlight] = useState("");
  const [hover, setHover] = useState("");
  const [page, setPage] = useState(0);
  const [showAll, setShowAll] = useState(false);

  const pageSize = expandable ? 8 : 5;
  const lastPage = expandable ? 0 : Math.max(0, Math.ceil(rows.length / pageSize) - 1);
  const current = Math.min(page, lastPage);
  const visibleRows = expandable
    ? (showAll ? rows : rows.slice(0, pageSize))
    : rows.slice(current * pageSize, current * pageSize + pageSize);
  const canExpand = expandable && rows.length > pageSize;

  const controlled = onSelectCode !== undefined;
  const activeSelection = controlled ? (activeCode ?? "") : highlight;
  const effective = hover || activeSelection;
  const selected = rows.some(r => r.code === effective) ? effective : "";
  return (
    <section
      className={
        bare
          ? "@container min-w-0"
          : "ui-panel @container min-w-0 px-4 py-3"
      }
      aria-label={tr("目标服务器所在地区")}
    >
      <header className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <h2 className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]" title={REGION_NOTES.region}>
            {tr("目标服务器所在地区")}{" "}<span className="u5-mono text-[length:var(--u5-fs-sm)] font-normal text-[var(--u5-ink-3)]">{rows.length}</span>
          </h2>
          <div className="flex items-center gap-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
            <span className="inline-flex items-center gap-1" title={REGION_NOTES.direct}><i className="h-0.5 w-3 rounded-full bg-[var(--u5-ok)]" />{tr("直连")}</span>
            <span className="inline-flex items-center gap-1" title={REGION_NOTES.proxy}><i className="h-0.5 w-3 rounded-full bg-[var(--u5-blue)]" />{tr("代理")}</span>
            {!headerAction && !hideWindowBadge && <span>{data.window}</span>}
          </div>
        </div>
        {headerAction && <div className="flex shrink-0 items-center">{headerAction}</div>}
      </header>

      {subHeader && <div className="mt-2.5 flex flex-col gap-2.5">{subHeader}</div>}

      <div aria-busy={busy} className={`u5-swap mt-2.5 grid min-w-0 grid-cols-1 items-center gap-x-6 gap-y-3 ${expandable ? "@[740px]:grid-cols-[minmax(0,1.22fr)_minmax(360px,1fr)]" : "@[690px]:grid-cols-[minmax(0,1.25fr)_minmax(304px,1fr)]"}`}>
        <svg className={`mx-auto block w-full self-center overflow-hidden ${expandable ? "max-w-[740px]" : "max-w-[540px]"}`} viewBox="0 0 1000 402"
          role="img" aria-label={tr("从家庭网关到全部访问地区。每种颜色的线越多，当前时段流量越大")}>
          <BaseMap />
          {rows.map(r => <path key={r.code} d={world[r.code][2]} fill="var(--u5-blue)"
            opacity={(selected && r.code !== selected ? .06 : .13 + .33*Math.sqrt(r.total / rows[0].total))} />)}
          {rows.map(row => <g key={row.code} opacity={selected && selected !== row.code ? .1 : 1}>
            <RouteBundle row={row} peak={peak} />
          </g>)}
          <g transform={`translate(${home.join(" ")})`} fill="var(--u5-ink)">
            <title>{tr("家庭网关")}</title>
            <circle r="20" opacity=".12" />
            <circle r="12" stroke="var(--u5-surface)" strokeWidth="3" />
            <path d="M-6 0 0-6 6 0V5H2V1H-2V5H-6Z" fill="var(--u5-surface)" />
          </g>
        </svg>

        {totals.total > 0 ? (
          <div className="min-w-0 self-start">
            <TrafficRegionTable
              rows={visibleRows}
              unknown={unknown}
              totals={totals}
              expandable={expandable}
              active={activeSelection}
              onPick={controlled ? onSelectCode : setHighlight}
              onHover={setHover}
              onBlur={controlled ? undefined : () => setHighlight("")}
            />
          </div>
        ) : (
          <div className="py-8 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("暂无可定位流量")}</div>
        )}
      </div>

      <footer className="mt-2 flex flex-wrap items-start justify-between gap-x-4 gap-y-1 pt-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)] ui-hairline-t">
        <details className="min-w-0 open:w-full">
          <summary className="cursor-pointer py-1">{tr("统计口径")}</summary>
          <ul className="flex flex-col gap-1 pb-1 leading-relaxed">
            <li>{REGION_NOTES.region}</li>
            <li>{REGION_NOTES.direct}</li>
            <li>{REGION_NOTES.proxy}</li>
          </ul>
        </details>
        <span className="u5-mono py-1 text-[var(--u5-ink-3)]">{tr("数据更新于 {0}", fmtTime(data.dataUpdatedAt))}</span>
        {canExpand && (
          <button
            type="button"
            onClick={() => setShowAll((v) => !v)}
            className="py-1 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)] hover:underline"
          >
            {showAll ? tr("收起部分地区") : tr("展开全部 {0} 个地区", rows.length)}
          </button>
        )}
        {lastPage > 0 && (
          <div className="flex items-center gap-1">
            <button type="button" aria-label={tr("上一页地区")} className="grid size-8 place-items-center disabled:opacity-35"
              disabled={!current} onClick={() => setPage(current-1)}><ChevronLeft size={15} /></button>
            {current+1} / {lastPage+1}
            <button type="button" aria-label={tr("下一页地区")} className="grid size-8 place-items-center disabled:opacity-35"
              disabled={current === lastPage} onClick={() => setPage(current+1)}><ChevronRight size={15} /></button>
          </div>
        )}
      </footer>
    </section>
  );
});

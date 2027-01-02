import { localeTag, tr } from "../i18n/index.ts";
import type { LiveCountryTraffic, LiveTrafficAnalyticsResponse } from "./liveAdapter";
import { world } from "../data/trafficMap";
import { fmtBpsRate, fmtBytes, fmtCount } from "../lib/format";

export { fmtBpsRate, fmtBytes, fmtCount };

const regionNames = new Intl.DisplayNames(localeTag(), { type: "region" });
const shortNames: Record<string, string> = { HK: tr("香港"), MO: tr("澳门"), TW: tr("台湾") };

export function regionLabel(code: string): string {
  const cc = (code || "").toUpperCase();
  if (!/^[A-Z]{2}$/.test(cc)) return cc;
  return shortNames[cc] ?? regionNames.of(cc) ?? cc;
}

export function regionFlag(code: string): string {
  const cc = (code || "").toUpperCase();
  if (!/^[A-Z]{2}$/.test(cc)) return "";
  return String.fromCodePoint(...Array.from(cc, (c) => 0x1f1e6 + c.charCodeAt(0) - 65));
}

// Per-series volume bands, relative to the largest direction in this window.
// Count and route thickness do not depend on the number of TCP/UDP flows.
export function routeCount(bytes: number, peak: number) {
  return bytes > 0 && peak > 0 ? Math.min(5, Math.ceil(5 * Math.sqrt(bytes / peak))) : 0;
}

export interface RegionTrafficRow {
  code: string;
  label: string;
  flag: string;
  direct: number;
  proxy: number;
  down: number;
  up: number;
  hasDirSplit: boolean;
  conns: number;
  directConns?: number;
  proxyConns?: number;
  total: number;
  sharePct: number;
  liveDownBps: number;
  liveUpBps: number;
  liveTotalBps: number;
  activeConns: number;
}

export interface RegionSum {
  direct: number;
  proxy: number;
  total: number;
  sharePct: number;
  conns?: number;
  directConns?: number;
  proxyConns?: number;
}

const measured = (v: number | undefined): number | undefined =>
  typeof v === "number" && Number.isFinite(v) && v >= 0 ? v : undefined;

/** The agent omits a zero side, so the split counts only when it covers every connection. */
function connSplit(stats: LiveCountryTraffic): { directConns?: number; proxyConns?: number } {
  const directConns = measured(stats.directConns) ?? 0, proxyConns = measured(stats.proxyConns) ?? 0;
  return directConns + proxyConns === stats.conns ? { directConns, proxyConns } : {};
}

/** What the period holds beyond the located rows, or nothing when either side is unmeasured. */
function rest(period: number | undefined, located: Array<number | undefined>): number | undefined {
  if (period === undefined || located.some((v) => v === undefined)) return undefined;
  return Math.max(0, period - located.reduce<number>((sum, v) => sum + (v ?? 0), 0));
}

export function trafficByRegion(
  data: Pick<LiveTrafficAnalyticsResponse, "summary" | "countries" | "countryRates" | "countryRatesAt">,
) {
  const freshLive =
    !data.countryRatesAt ||
    (Number.isFinite(data.countryRatesAt) && Date.now() - data.countryRatesAt <= 15_000);
  const liveRates = freshLive ? (data.countryRates ?? {}) : {};
  const rawRows = Object.entries(data.countries ?? {})
    .flatMap(([code, stats]) => {
      if (!/^[A-Z]{2}$/.test(code) || !world[code] || !stats) return [];
      const { direct, proxy, conns } = stats;
      if (![direct, proxy, conns].every((v) => Number.isFinite(v) && v >= 0) || direct + proxy <= 0) return [];
      const total = direct + proxy;
      const down = typeof stats.down === "number" && Number.isFinite(stats.down) && stats.down >= 0 ? stats.down : 0;
      const up = typeof stats.up === "number" && Number.isFinite(stats.up) && stats.up >= 0 ? stats.up : 0;
      // Only claim down/up split when directional bytes cover the full total (avoids
      // under-counting during the 24h transition window where legacy buckets lack down/up).
      const hasDirSplit = down + up > 0 && Math.abs(down + up - total) <= Math.max(1, total * 0.001);
      const lr = liveRates[code];
      const liveDownBps = lr && Number.isFinite(lr.downBps) && lr.downBps > 0 ? lr.downBps : 0;
      const liveUpBps = lr && Number.isFinite(lr.upBps) && lr.upBps > 0 ? lr.upBps : 0;
      const activeConns = lr && Number.isFinite(lr.activeConns) && lr.activeConns > 0 ? lr.activeConns : 0;
      return [
        {
          code,
          label: regionLabel(code),
          flag: regionFlag(code),
          direct,
          proxy,
          down,
          up,
          hasDirSplit,
          conns,
          ...connSplit(stats),
          total,
          sharePct: 0,
          liveDownBps,
          liveUpBps,
          liveTotalBps: liveDownBps + liveUpBps,
          activeConns,
        },
      ];
    })
    .sort((a, b) => b.total - a.total || a.code.localeCompare(b.code));

  const s = data.summary;
  const located = (key: "direct" | "proxy") => rawRows.reduce((sum, r) => sum + r[key], 0);
  const direct = Math.max(located("direct"), (measured(s.directDown) ?? 0) + (measured(s.directUp) ?? 0));
  const proxy = Math.max(located("proxy"), (measured(s.proxyDown) ?? 0) + (measured(s.proxyUp) ?? 0));
  const total = direct + proxy;
  const share = (bytes: number) => (total > 0 ? Math.round((bytes / total) * 1000) / 10 : 0);
  // Blocked and undetermined connections have no region and are not part of this table.
  const conns = rest(measured(s.totalConns), [measured(s.otherConns) ?? 0]);
  const totals: RegionSum = {
    direct, proxy, total, sharePct: share(total),
    conns, directConns: measured(s.directConns), proxyConns: measured(s.proxyConns),
  };
  const unknownDirect = direct - located("direct"), unknownProxy = proxy - located("proxy");
  const unknown: RegionSum = {
    direct: unknownDirect,
    proxy: unknownProxy,
    total: unknownDirect + unknownProxy,
    sharePct: share(unknownDirect + unknownProxy),
    conns: rest(conns, rawRows.map((r) => r.conns)),
    directConns: rest(totals.directConns, rawRows.map((r) => r.directConns)),
    proxyConns: rest(totals.proxyConns, rawRows.map((r) => r.proxyConns)),
  };
  const rows: RegionTrafficRow[] = rawRows.map((r) => ({ ...r, sharePct: share(r.total) }));
  const peak = rows.reduce((max, r) => Math.max(max, r.direct, r.proxy), 0);
  return { rows, peak, unknown, totals };
}

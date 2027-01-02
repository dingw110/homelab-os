import { LiveRefresh, pollVisible } from "../../engine/visiblePolling";
import { useContext, useEffect, useState } from "react";
import { DeviceIcon } from "../../components/DeviceIcon";
import { tr } from "../../i18n/index.ts";
import { httpRaw } from "../../lib/http";
import { fmtBytes } from "../../lib/format";
import type { ClientDevice } from "../../types/network";

type Lease = { mac: string; ip: string; name: string };
type Radio = { radio: string; iface: string; enabled: boolean };
export type ModemStatus = {
  manufacturer?: string; name?: string; revision?: string; imeiTail?: string; temperature?: number;
  carriers: { technology?: string; ca?: boolean; signal: Record<string, string> }[];
  bands: Record<string, string[]>;
  prefer: string[] | null; running: boolean | null; rx: number | null; tx: number | null; failed: string[] | null;
};
type Status = {
  modem?: ModemStatus;
  wifi: Radio[] | null;
  dhcp: { enabled: boolean | null; start: string; limit: string; leaseTime: string; active: Lease[] | null; static: Lease[] | null };
};

const card = "u5-m-card min-w-0 p-4 text-[13px] tabular-nums [overflow-wrap:anywhere]";
const grid = "mt-3 grid grid-cols-2 gap-3 sm:grid-cols-4";
function Value({ label, value }: { label: string; value?: string | number | null }) {
  return <div className="text-center"><dt className="text-xs text-[var(--u5-ink-3)]">{label}</dt><dd className="mt-1 font-medium">{value === "" ? "—" : value ?? "—"}</dd></div>;
}

export function RouterCards({ data, clients }: { data: Status; clients: ClientDevice[] }) {
  const { modem, wifi, dhcp } = data;
  const labels = new Map([["NETWORK_MODE", tr("网络模式")], ["BAND", tr("频段")]]);
  return <>
    {modem && <section className={card}>
      <h2 className="u5-sec-title">{tr("蜂窝网络")}</h2>
      {modem.failed?.length ? <p role="status">{tr("部分数据不可用")}</p> : null}
      <dl className={grid}>
        <Value label={tr("拨号状态")} value={modem.running == null ? null : modem.running ? tr("已连接") : tr("未连接")} />
        <Value label={tr("首选网络")} value={modem.prefer?.join(" / ")} />
        <Value label={tr("上传")} value={fmtBytes(modem.tx)} />
        <Value label={tr("下载")} value={fmtBytes(modem.rx)} />
      </dl>
      {modem.carriers.map(({ technology, ca, signal }, index) => (
        <div key={index} className="mt-3 border-t border-[var(--u5-hairline)] pt-3">
          {(technology || ca) && <h3>{[technology, ca && "CA"].filter(Boolean).join(" ")}</h3>}
          <dl className={grid}>
            {Object.entries(signal).map(([key, value]) => {
              const unit = /RSRP|RSSI/.test(key) ? " dBm" : /RSRQ|SINR/.test(key) ? " dB" : "";
              return <Value key={key} label={labels.get(key) ?? key} value={/^-?\d+(\.\d+)?$/.test(value) ? value + unit : value} />;
            })}
          </dl>
        </div>
      ))}
      <details className="mt-3"><summary className="cursor-pointer py-2">{tr("锁频配置")}</summary>
        {Object.keys(modem.bands).length ? Object.entries(modem.bands).map(([name,bands]) =>
          <p key={name} className="py-1">{name} {bands.join(", ") || "—"}</p>) : "—"}
      </details>
    </section>}
    <section className={card}>
      <h2 className="u5-sec-title">{tr("本机无线网络")}</h2>
      {wifi?.length ? wifi.map(r => <div key={r.iface} className="mt-3 border-t border-[var(--u5-hairline)] pt-3">
        <div className="flex flex-wrap justify-between gap-2">
          <span>{r.radio} / {r.iface}</span><span>{r.enabled ? tr("已启用") : tr("已停用")}</span>
        </div>
      </div>) : "—"}
    </section>
    <section className={card}>
      <h2 className="u5-sec-title">LAN DHCP {dhcp.enabled == null ? "—" : dhcp.enabled ? tr("已启用") : tr("已停用")}</h2>
      <dl className="my-3 grid grid-cols-3 gap-2"><Value label={tr("起始偏移")} value={dhcp.start} /><Value label={tr("地址数量")} value={dhcp.limit} /><Value label={tr("租期")} value={dhcp.leaseTime} /></dl>
      {([["active", tr("活跃租约")], ["static", tr("静态租约")]] as const).map(([k,title]) =>
        <details key={k}><summary className="cursor-pointer py-3">{title} {dhcp[k]?.length ?? "—"}</summary>
          {dhcp[k]?.map(l => {
            const c = clients.find(v => v.mac.toUpperCase() === l.mac);
            return <div key={l.mac + l.ip} className="flex items-center gap-2 border-t border-[var(--u5-hairline)] py-2">
              <DeviceIcon kind={c?.kind} mac={l.mac} ip={l.ip} name={l.name} />
              <div>{c?.alias || l.name || c?.name || "—"}<div className="text-xs text-[var(--u5-ink-3)]">{l.mac}</div></div>
              <span className="ml-auto">{l.ip || "—"}</span>
            </div>;
          })}
        </details>)}
    </section>
  </>;
}

export function useRouterStatus(enabled = true) {
  const live = useContext(LiveRefresh);
  const [data, setData] = useState<Status>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (!enabled) return;
    let current: AbortController | undefined;
    return pollVisible(async () => {
      const ctrl = new AbortController();
      current = ctrl;
      try {
        const res = await httpRaw("/api/v1/router/status", { signal: ctrl.signal, timeoutMs: 15000, cache: "no-store" });
        const next = res.ok ? await res.json() : null;
        if (!next?.dhcp || (next.modem && !Array.isArray(next.modem.carriers))) throw new Error();
        if (!ctrl.signal.aborted) {
          setData(next);
          setFailed(false);
        }
      } catch (error) {
        if (!ctrl.signal.aborted && !(error instanceof DOMException && error.name === "AbortError")) setFailed(true);
      }
    }, () => current?.abort(), 15000, live);
  }, [enabled, live]);
  return { data, failed };
}

export function RouterStatus({ clients }: { clients: ClientDevice[] }) {
  const { data, failed } = useRouterStatus();
  return <>
    {failed && <p role="status">{tr("路由状态不可用")}</p>}
    {data && <RouterCards data={data} clients={clients} />}
  </>;
}

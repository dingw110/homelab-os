import { tr } from "../../i18n/index.ts";
import { MAX_BARS, signalBars, signalSummary } from "./cellularSignal";
import type { ModemStatus } from "./RouterStatus";

const color = (bars: number) => (bars >= 3 ? "var(--u5-ok)" : bars === 2 ? "var(--u5-warn)" : "var(--u5-bad)");

/** The WWAN counterpart of PortSocketSvg, in the same frame. It is a status icon, not a picture of the antennas. */
export function CellularSignalIcon({ up, modem, selected }: { up: boolean; modem?: ModemStatus; selected?: boolean }) {
  const carriers = up ? modem?.carriers ?? [] : [];
  const { bars, nr } = signalBars(carriers);
  const label = bars === undefined ? tr("蜂窝信号未知") : tr("蜂窝信号 {0}/{1} 格", bars, MAX_BARS);
  const mast = up ? "var(--u5-ink)" : "var(--u5-ink-3)";
  return (
    <svg viewBox="0 0 48 34" width="40" height="28" fill="none" role="img" aria-label={label} data-bars={bars} className="block">
      <title>{[label, signalSummary(carriers)].filter(Boolean).join(" ")}</title>
      <rect x="1" y="1" width="46" height="32" rx="4" stroke={selected ? "var(--u5-blue)" : up ? "var(--u5-ink-3)" : "var(--u5-border)"} strokeWidth="1.5" fill={selected ? "var(--u5-selected)" : "var(--u5-subtle)"} />
      <g stroke={mast} strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
        <path d="M13 13 9.5 28M13 13l3.5 15M10.9 22h4.2" />
        <path d="M9.6 14.6a4.6 4.6 0 0 1 0-5.2M16.4 14.6a4.6 4.6 0 0 0 0-5.2M6.9 16.6a8 8 0 0 1 0-9.2M19.1 16.6a8 8 0 0 0 0-9.2" />
        {nr && <path data-part="5g" strokeWidth="1.4" d="M27.4 6H24v2.8h1.7a1.8 1.8 0 0 1 0 3.6H24M34 7a3 3.2 0 1 0 .3 3h-2" />}
      </g>
      <circle cx="13" cy="12" r="1.8" fill={mast} />
      {Array.from({ length: MAX_BARS }, (_, i) => {
        const height = 5 + i * 5;
        const lit = bars !== undefined && i < bars;
        return <rect key={i} x={23.5 + i * 5} y={28 - height} width="3.4" height={height} rx="1" fill={lit ? color(bars) : "var(--u5-border)"} />;
      })}
    </svg>
  );
}

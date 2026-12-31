import type { ModemStatus } from "./RouterStatus";

type Carriers = ModemStatus["carriers"];
type Metric = "RSRP" | "SINR";

/**
 * Lowest reading for 4, 3, 2 and 1 bars. RSRP (dBm) is how strong the cell is, SINR (dB)
 * how clean. The weaker of the two decides, so a strong but noisy cell does not look good.
 * Keep agent/SITE_CONFIG.md in step.
 */
export const SIGNAL_BARS: Record<Metric, readonly number[]> = {
  RSRP: [-85, -95, -105, -115],
  SINR: [20, 13, 5, 0],
};
export const MAX_BARS = 4;

const measured = /^-?\d+(\.\d+)?$/;
const isNR = (technology = "") => /NR|5G|SA/.test(technology);

function reading(signal: Record<string, string>, metric: Metric) {
  const value = signal[metric] ?? signal["SS-" + metric];
  return value && measured.test(value) ? Number(value) : undefined;
}

/** RSRP and SINR of the serving cell. A 5G carrier wins over its LTE anchor. */
function servingCell(carriers: Carriers) {
  const usable = carriers
    .map(({ technology, signal }) => ({ nr: isNR(technology), rsrp: reading(signal, "RSRP"), sinr: reading(signal, "SINR") }))
    .filter(({ rsrp, sinr }) => rsrp !== undefined || sinr !== undefined);
  return usable.find(({ nr }) => nr) ?? usable[0];
}

export function signalSummary(carriers: Carriers): string {
  const { rsrp, sinr } = servingCell(carriers) ?? {};
  return [rsrp !== undefined && `RSRP ${rsrp} dBm`, sinr !== undefined && `SINR ${sinr} dB`].filter(Boolean).join(" / ");
}

function barsFor(metric: Metric, value: number) {
  const step = SIGNAL_BARS[metric].findIndex((lowest) => value >= lowest);
  return step < 0 ? 0 : MAX_BARS - step;
}

/** 0 to 4 bars, or undefined when the modem reported neither value. */
export function signalBars(carriers: Carriers): { bars?: number; nr: boolean } {
  const { rsrp, sinr, nr = false } = servingCell(carriers) ?? {};
  const levels = [rsrp !== undefined && barsFor("RSRP", rsrp), sinr !== undefined && barsFor("SINR", sinr)]
    .filter((level) => level !== false);
  return { bars: levels.length ? Math.min(...levels) : undefined, nr };
}

/** The kernel names cellular data interfaces wwan0, wwan0_1 or rmnet_mhi0. */
export function isCellularPort(id: string) {
  return /^(wwan|rmnet)/i.test(id);
}

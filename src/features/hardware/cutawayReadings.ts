import { h5000m } from "../../components/chassisModels.ts";
import { tr } from "../../i18n/index.ts";
import type { NetworkSnapshot } from "../../types/network";
import { signalSummary } from "./cellularSignal.ts";
import type { ModemStatus } from "./RouterStatus";

type Router = NetworkSnapshot["router"];
export type CutawayReading = { id: keyof typeof h5000m.sensors; label: string; value: string };

/** Only sensors that reported something get a place on the drawing. */
export function cutawayReadings(router: Router, modem?: ModemStatus): CutawayReading[] {
  const { tempC, fanPwmPercent, memUsedGb, memTotalGb } = router;
  const rows: CutawayReading[] = [];
  if (fanPwmPercent !== undefined) rows.push({ id: "fan", label: tr("风扇"), value: `${fanPwmPercent}%` });
  if (modem?.temperature !== undefined) rows.push({ id: "modem", label: tr("模组"), value: `${modem.temperature}°C` });
  if (memUsedGb !== undefined && memTotalGb) {
    rows.push({ id: "memory", label: tr("内存"), value: `${Math.min(100, Math.round((memUsedGb / memTotalGb) * 100))}%` });
  }
  const signal = signalSummary(modem?.carriers ?? []);
  if (signal) rows.push({ id: "signal", label: "", value: signal });
  if (tempC !== undefined) rows.push({ id: "cpu", label: "CPU", value: `${tempC}°C` });
  return rows;
}

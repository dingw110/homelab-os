import { h5000m } from "../../components/chassisModels";
import { H5000Art } from "../../components/H5000Art";
import { tr } from "../../i18n/index.ts";
import type { NetworkSnapshot } from "../../types/network";
import { cutawayReadings } from "./cutawayReadings";
import { ModemLabel } from "./ModemLabel";
import type { ModemStatus } from "./RouterStatus";

type Router = NetworkSnapshot["router"];

/** A failed refresh keeps the known module on the drawing but drops its old readings. */
export function H5000Cutaway({ router, modem, stale }: { router: Router; modem?: ModemStatus; stale?: boolean }) {
  const { width, height } = h5000m.view;
  return (
    <div className="mx-auto flex w-full max-w-[520px] flex-col gap-3">
      <div className="relative" role="group" aria-label={tr("{0} 内部结构", h5000m.name)}>
        <H5000Art modem={modem ?? {}} fanLevel={router.fanPwmPercent} />
        {cutawayReadings(router, stale ? undefined : modem).map(({ id, label, value }) => {
          const { x, y } = h5000m.sensors[id];
          return (
            <span
              key={id}
              data-sensor={id}
              className="u5-mono absolute -translate-x-1/2 -translate-y-1/2 whitespace-nowrap rounded-[var(--u5-r-ctrl)] bg-black/75 px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] font-medium leading-tight text-white"
              style={{ left: `${(x / width) * 100}%`, top: `${(y / height) * 100}%` }}
            >
              {label && <span className="mr-1 opacity-75">{label}</span>}
              {value}
            </span>
          );
        })}
      </div>
      {modem && <ModemLabel modem={modem} />}
    </div>
  );
}
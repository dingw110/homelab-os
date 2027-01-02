import { useEffect, useRef, useState } from "react";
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
  const frame = useRef<HTMLIFrameElement>(null);
  const [view, setView] = useState<"loading" | "3d" | "2d">("loading");
  const model = modem?.name ?? "";
  const pwm = router.fanPwmPercent;
  useEffect(() => {
    if (view !== "loading") return;
    const timer = window.setTimeout(() => setView("2d"), 45000);
    return () => window.clearTimeout(timer);
  }, [view]);
  useEffect(() => {
    if (view === "2d") return;
    const sync = () => frame.current?.contentWindow?.postMessage(
      { type: "h5-data", model, pwm, live: !stale }, window.location.origin,
    );
    const receive = (e: MessageEvent) => {
      if (e.origin !== window.location.origin || e.source !== frame.current?.contentWindow) return;
      if (e.data?.type === "h5-init") sync();
      if (e.data?.type === "h5-ready") setView("3d");
      if (e.data?.type === "h5-error") setView("2d");
    };
    window.addEventListener("message", receive);
    sync();
    return () => window.removeEventListener("message", receive);
  }, [model, pwm, stale, view]);
  return (
    <div className="mx-auto flex w-full max-w-[520px] flex-col gap-3">
      <div className="relative" role="group" aria-label={tr("{0} 内部结构", h5000m.name)}>
        {view !== "2d" && (
          <iframe
            title={tr("{0} 内部结构", h5000m.name) + " 3D"}
            ref={frame}
            src="/h5-viewer.html"
            className="block aspect-[5/4] min-h-[270px] w-full border-0"
            onError={() => setView("2d")}
          />
        )}
        {view === "loading" && <span className="pointer-events-none absolute inset-0 grid place-items-center">3D…</span>}
        {view === "2d" && <H5000Art modem={modem ?? {}} fanLevel={stale ? undefined : pwm} />}
        <div className="mt-2 flex flex-wrap items-center justify-center gap-2">
          <button type="button" className="px-2 py-1 text-xs underline" onClick={() => setView(view === "2d" ? "loading" : "2d")}>
            {view === "2d" ? "3D" : "2D"}
          </button>
          {cutawayReadings(router, stale ? undefined : modem).map(({ id, label, value }) => (
            <span key={id} data-sensor={id} className="u5-mono whitespace-nowrap text-[length:var(--u5-fs-xs)]">
              {label && <span className="mr-1 opacity-75">{label}</span>}
              {value}
            </span>
          ))}
        </div>
      </div>
      {modem && <ModemLabel modem={modem} />}
    </div>
  );
}

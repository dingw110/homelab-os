import { useEffect, useRef, useState, type ReactNode } from "react";
import { IconEye, IconEyeOff } from "../../components/v5/KubaiIcons";
import { tr } from "../../i18n/index.ts";
import { HttpError, httpGet } from "../../lib/http";
import type { ModemStatus } from "./RouterStatus";

function parseIMEI(raw: unknown): string {
  const imei = (raw as { imei?: unknown } | null)?.imei;
  if (typeof imei !== "string" || !/^\d{15}$/.test(imei)) throw new Error("invalid IMEI reply");
  return imei;
}

/** Masked until clicked. The full number lives only in this component and goes when it is hidden. */
function ModemIMEI({ tail = "" }: { tail?: string }) {
  const [imei, setImei] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const request = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => request.current?.abort(), []);

  async function toggle() {
    setError("");
    if (imei) {
      setImei("");
      return;
    }
    const ctrl = new AbortController();
    request.current = ctrl;
    setBusy(true);
    try {
      const full = await httpGet("/api/v1/router/imei", { cache: "no-store", signal: ctrl.signal, parse: parseIMEI });
      if (!ctrl.signal.aborted) setImei(full);
    } catch (err) {
      if (ctrl.signal.aborted) return;
      setError(err instanceof HttpError && err.status === 403 ? tr("设置管理密码后可查看") : tr("读取失败"));
    } finally {
      if (!ctrl.signal.aborted) setBusy(false);
    }
  }

  const action = imei ? tr("隐藏 IMEI") : tr("显示 IMEI");
  return (
    <>
      <span className="u5-mono">{imei || tail.padStart(15, "•")}</span>
      <button type="button" className="u5-btn u5-btn-ghost u5-btn-icon" aria-label={action} title={action} disabled={busy} onClick={toggle}>
        {imei ? <IconEyeOff size={15} /> : <IconEye size={15} />}
      </button>
      {error && <span role="status" className="text-[var(--u5-warn)]">{error}</span>}
    </>
  );
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-h-9 flex-wrap items-center justify-between gap-x-3">
      <dt className="text-[var(--u5-ink-3)]">{label}</dt>
      <dd className="flex min-w-0 flex-wrap items-center justify-end gap-x-1.5 font-medium text-[var(--u5-ink)] [overflow-wrap:anywhere]">{children}</dd>
    </div>
  );
}

export function ModemLabel({ modem }: { modem: ModemStatus }) {
  const { manufacturer = "", name = "", revision, imeiTail } = modem;
  const model = name.toLowerCase().startsWith(manufacturer.toLowerCase()) ? name : `${manufacturer} ${name}`;
  return (
    <dl className="divide-y divide-[var(--u5-hairline)] text-[length:var(--u5-fs-sm)]">
      <Row label={tr("5G 模组")}>{model.trim() || "—"}</Row>
      <Row label={tr("固件版本")}><span className="u5-mono">{revision || "—"}</span></Row>
      {/* Another module or SIM slot starts masked again. */}
      <Row label="IMEI"><ModemIMEI key={[model, revision, imeiTail].join("|")} tail={imeiTail} /></Row>
    </dl>
  );
}

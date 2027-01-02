import { isCellularPort } from "../../features/hardware/cellularSignal";
import { RouterStatus, useRouterStatus } from "../../features/hardware/RouterStatus";
import { tr } from "../../i18n/index.ts";
import { useContext, useEffect, useMemo, useState } from "react";
import {
  IconCpu as Cpu,
  IconRadio as Radio,
  IconSearch as Search,
} from "./KubaiIcons";
import type { EthernetPort, NetworkSnapshot } from "../../types/network";
import {
  createLiveBaseSnapshot,
  fetchLivePortHistory,
  type LivePortHistoryResponse,
} from "../../engine/liveAdapter";
import { LiveRefresh, pollVisible } from "../../engine/visiblePolling";
import { useCompactLayout } from "../../hooks/useCompactLayout";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { chassisModel } from "../chassisModels";
import "../n150.css";
import { MobileGlassHeader, OutlineSeg } from "./UniFiPrimitives";
import {
  HardwarePortsSection,
  PortLinkTableSection,
  portDirections,
} from "../../features/hardware/HardwarePortsSection";
import { HardwareThermalSection } from "../../features/hardware/HardwareThermalSection";
import { HardwareSpecsCard } from "../../features/hardware/HardwareSpecsCard";
import { HardwareRadioSection } from "../../features/hardware/HardwareRadioSection";
import { HostServicesCard } from "../services/HostServicesCard";

export { portDirections };

export type HardwareSubTab = "ports" | "radio";

interface HardwareRadioV5Props {
  snap?: NetworkSnapshot;
  subTab: HardwareSubTab;
  onSubTabChange: (tab: HardwareSubTab) => void;
  onSelectClient: (id: string) => void;
  onNavigateMobileHub?: (dest: "radio" | "speed" | "docker" | "drive" | "settings") => void;
}

const BASE_SNAP = createLiveBaseSnapshot();

const selectHardwareSlice = (s: TelemetryState) => ({
  router: s.snap.router,
  ports: s.snap.ports,
  apNodes: s.snap.apNodes,
  clients: s.snap.clients,
  storage: s.snap.storage,
  freshness: s.snap.freshness,
});

export function HardwareRadioV5({
  snap: snapProp,
  subTab,
  onSubTabChange,
  onSelectClient,
}: HardwareRadioV5Props) {
  const storeSlice = useTelemetrySlice(selectHardwareSlice, shallowEqual);
  const snap = useMemo<NetworkSnapshot>(
    () => snapProp ?? { ...BASE_SNAP, ...storeSlice },
    [snapProp, storeSlice],
  );
  const compact = useCompactLayout();
  const [selectedPortId, setSelectedPortId] = useState<string>("eth0");
  const live = useContext(LiveRefresh);
  const [history, setHistory] = useState<LivePortHistoryResponse | null>(null);

  useEffect(() => {
    if (subTab !== "ports") return;
    let current: AbortController | undefined;
    return pollVisible(async () => {
      const ctrl = new AbortController();
      current = ctrl;
      const res = await fetchLivePortHistory(ctrl.signal);
      // updatedAt is the bucket start. Its byte counts keep changing for five minutes.
      if (!ctrl.signal.aborted && res?.ok) setHistory(res);
    }, () => current?.abort(), 15_000, live);
  }, [subTab, live]);

  const ports: EthernetPort[] = snap.ports.length > 0 ? snap.ports : [];
  const activePort = ports.find((p) => p.id.toLowerCase() === selectedPortId.toLowerCase()) || ports[0];

  const portId = activePort?.id.toLowerCase();
  const portRole = activePort?.role;
  const activePortChart = useMemo(() => {
    const s = history?.ports.find((item) => item.id.toLowerCase() === portId);
    if (!portRole || !s || s.points.length < 2) {
      return { down: [] as number[], up: [] as number[], labels: [] as string[], hasHistory: false };
    }
    const portStepSec = history?.stepSec || 300;
    const rx = s.points.map((p) => +((p.rxBytes * 8) / 1e6 / Math.max(1, portStepSec)).toFixed(2));
    const tx = s.points.map((p) => +((p.txBytes * 8) / 1e6 / Math.max(1, portStepSec)).toFixed(2));
    const firstLbl = s.points[0]?.label?.trim();
    const midLbl = s.points[Math.floor(s.points.length / 2)]?.label?.trim();
    const totalMin = Math.round(((s.points.length - 1) * portStepSec) / 60);
    const fallbackStart = totalMin >= 120 ? `-${Math.round(totalMin / 60)}h` : `-${Math.max(2, totalMin)}m`;
    const fallbackMid = totalMin >= 120 ? `-${Math.round(totalMin / 120)}h` : `-${Math.max(1, Math.round(totalMin / 2))}m`;
    const labels = [firstLbl || fallbackStart, midLbl || fallbackMid, tr("现在")];
    return { ...portDirections(portRole, rx, tx), labels, hasHistory: true };
  }, [history, portId, portRole]);

  const nvmeDrive = snap.storage.find((d) => d.interface.toLowerCase().includes("nvme")) || snap.storage[0];
  const fan = snap.router.fan;
  const { boardPanels, modemBay } = chassisModel(snap.router.deviceModel);
  // One read serves the drawing and the port cells. The radio tab has its own.
  const { data: routerStatus, failed: modemStale } = useRouterStatus(
    subTab === "ports" && (modemBay || ports.some((p) => isCellularPort(p.id))),
  );
  const modem = routerStatus?.modem;

  const mobileHeader = compact && (
    <div className="flex flex-col gap-3">
      <MobileGlassHeader
        title={tr("网关与射频")}
        right={
          <button
            type="button"
            onClick={() => window.dispatchEvent(new CustomEvent("homelab:open-search"))}
            aria-label={tr("全局搜索")}
            className="u5-glass-btn"
          >
            <Search size={17} strokeWidth={1.9} />
          </button>
        }
      />
      <OutlineSeg
        ariaLabel={tr("硬件与射频切换")}
        value={subTab}
        onChange={onSubTabChange}
        options={[
          { id: "ports", label: tr("网关与网口"), icon: <Cpu size={15} /> },
          { id: "radio", label: tr("无线与射频"), icon: <Radio size={15} /> },
        ]}
      />
    </div>
  );

  if (subTab === "radio") {
    return (
      <div className="mx-auto flex w-full max-w-[1440px] flex-col gap-4 px-4 py-4 lg:gap-6 lg:px-8 lg:py-6">
        {mobileHeader}
        <div role="tabpanel" aria-label={tr("射频与信道")} className="u5-radio-panel flex flex-col gap-4 lg:gap-6">
          <RouterStatus clients={snap.clients} />
          <HardwareRadioSection snap={snap} compact={compact} onSelectClient={onSelectClient} />
        </div>
      </div>
    );
  }

  return (
    <div className="mx-auto flex w-full max-w-[1440px] flex-col gap-4 px-4 py-4 lg:gap-6 lg:px-8 lg:py-6">
      {mobileHeader}
      <div role="tabpanel" aria-label={tr("端口与硬件")} className="flex flex-col gap-4 lg:gap-6">
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-12 lg:gap-8">
          <div className="lg:col-span-5">
            <HardwarePortsSection
              snap={snap}
              modem={modem}
              modemStale={modemStale}
              ports={ports}
              activePort={activePort}
              activePortChart={activePortChart}
              compact={compact}
              onSelectPort={setSelectedPortId}
            />
          </div>

          <div className="flex flex-col gap-6 lg:col-span-7">
            <PortLinkTableSection
              snap={snap}
              modem={modemStale ? undefined : modem}
              ports={ports}
              activePort={activePort}
              compact={compact}
              onSelectPort={setSelectedPortId}
            />
            {boardPanels && <HardwareThermalSection snap={snap} fan={fan} nvmeDrive={nvmeDrive} compact={compact} />}
          </div>
        </div>

        {boardPanels && <HardwareSpecsCard snap={snap} fan={fan} nvmeDrive={nvmeDrive} compact={compact} />}

        <HostServicesCard
          hostKind="gateway"
          defaultIp={snap.router.gatewayIp}
          compact={compact}
          clients={snap.clients}
        />
      </div>
    </div>
  );
}

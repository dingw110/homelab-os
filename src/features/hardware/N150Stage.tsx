import { N150Chassis, type Perspective } from "../../components/N150Chassis";
import type { EthernetPort, NetworkSnapshot } from "../../types/network";
import type { ModemStatus } from "./RouterStatus";

export type ChassisStageProps = {
  router: NetworkSnapshot["router"];
  modem?: ModemStatus;
  stale?: boolean;
  ports: EthernetPort[];
  view: Perspective;
  manual: boolean;
  onCamera: (view: Perspective, manual: boolean) => void;
  onSelect: (id: string) => void;
};

export function N150Stage({ router, ports, view, manual, onCamera, onSelect }: ChassisStageProps) {
  return (
    <div className="u5-n150-stage relative flex h-[210px] w-full items-center justify-center overflow-hidden sm:h-[250px] lg:h-[260px] [&_.bk-drawing]:!my-0 [&_.bk-drawing]:shrink-0">
      <N150Chassis
        view={view}
        manual={manual}
        artPrefix="hw-front"
        onCamera={onCamera}
        select={onSelect}
        ports={ports}
        io={router.hardwareIo}
        online={true}
        rpm={router.fan?.rpm ?? router.fanRpm}
      />
    </div>
  );
}

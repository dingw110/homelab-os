/** What the agent reports about the active uplink, in system telemetry. */
interface UplinkTelemetry {
  wanInterface?: string;
  wanCellular?: boolean;
  wanProto?: string;
}

/** Short name of the uplink: "WAN", "wan2", or "5G (USB)" for a cellular link. */
export function uplinkName({ wanInterface, wanCellular }: UplinkTelemetry): string {
  const name = wanInterface?.trim() || "wan";
  const shown = name === "wan" ? "WAN" : name;
  return wanCellular ? `5G (${shown})` : shown;
}

/** The uplink with its protocol: "WAN (PPPoE)" or "5G (USB) DHCP". */
export function uplinkLabel(uplink: UplinkTelemetry): string {
  const name = uplinkName(uplink);
  const proto = uplink.wanProto?.trim();
  if (!proto) return name;
  const shown = proto === "pppoe" ? "PPPoE" : proto.toUpperCase();
  return uplink.wanCellular ? `${name} ${shown}` : `${name} (${shown})`;
}

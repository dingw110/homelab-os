// Coordinates in each chassis artwork's own viewBox. The N150 LEDs are relative to a socket.
export const n150 = {
  id: "n150",
  name: "BKHD H31XF-N150",
  // Front I/O, drives and the fan controller of the PC board have their own panels.
  boardPanels: true,
  modemBay: false,
  power: { x: 204, y: 326 },
  ports: Array.from({ length: 6 }, (_, i) => ({ id: "ETH" + i, x: 280 + i * 92, y: 334 })),
  leds: [{ x: -30, y: 20 }, { x: 30, y: 20 }],
  sensors: { fan: { x: 480, y: 253 } },
} as const;

export const h5000m = {
  id: "h5000m",
  name: "Hiveton H5000M",
  boardPanels: false,
  modemBay: true,
  view: { width: 420, height: 324 },
  power: { x: 356, y: 285 },
  ports: [{ x: 142, y: 285 }, { x: 218, y: 285 }],
  leds: [262, 277, 292, 307, 322].map((x) => ({ x, y: 232 })),
  modem: { x: 36, y: 38 },
  logo: { x: 210, y: 211 },
  sensors: {
    fan: { x: 306, y: 98 },
    modem: { x: 72, y: 140 },
    memory: { x: 188, y: 140 },
    signal: { x: 126, y: 167 },
    cpu: { x: 318, y: 167 },
  },
} as const;

export function chassisModel(id?: string) {
  return id === h5000m.id ? h5000m : n150;
}

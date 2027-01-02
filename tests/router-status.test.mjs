import test from "node:test";
import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
const render = (type, props) => renderToStaticMarkup(createElement(type, props));

test.before(async () => {
  vite = await createServer({
    configFile: false, appType: "custom", optimizeDeps: { noDiscovery: true }, esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
});
test.after(() => vite.close());

test("router status hides unset modem and distinguishes missing readings from zero", async () => {
  const { RouterCards } = await vite.ssrLoadModule("/src/features/hardware/RouterStatus.tsx");
  const data = {
    wifi: [{ radio: "radio0", iface: "phy0-ap0", ssid: "example-ssid-1", enabled: true, clients: 0 }],
    dhcp: { start: "100", limit: "150", leaseTime: "12h", active: [{ name: "device-1", mac: "02:00:00:00:00:01", ip: "192.0.2.1" }] },
  };
  const html = render(RouterCards, { data, clients: [] });
  const { DeviceIcon } = await vite.ssrLoadModule("/src/components/DeviceIcon.tsx");
  assert.ok(html.includes(render(DeviceIcon, data.dhcp.active[0])));
  assert.doesNotMatch(html, /RSRP|example-ssid-1/);
  for (const value of ["phy0-ap0", "device-1", "12h"]) assert.ok(html.includes(value));
  data.modem = { carriers: [{ signal: { RSRP: "-87" } }], bands: { LTE: ["41"] }, running: null, rx: 0 };
  const modem = render(RouterCards, { data, clients: [] });
  for (const value of ["-87 dBm", "—", "0 B", "LTE"]) assert.ok(modem.includes(value));
});

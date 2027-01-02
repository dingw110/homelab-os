import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { Window } from "happy-dom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";
import { createLiveBaseSnapshot, mergeLiveTelemetry } from "../src/engine/liveAdapter.ts";
import { SIGNAL_BARS, isCellularPort, signalBars, signalSummary } from "../src/features/hardware/cellularSignal.ts";

globalThis.IS_REACT_ACT_ENVIRONMENT = true;
const IMEI = "000000000001234"; // synthetic

let vite;
let win;
const load = (file) => vite.ssrLoadModule(file);
const markup = (type, props) => renderToStaticMarkup(createElement(type, props));
const snapshot = (system) => mergeLiveTelemetry(createLiveBaseSnapshot(), { system });

const modem = (over = {}) => ({
  manufacturer: "Quectel", name: "RM551E-GL", revision: "RM551EGL00AAR01A01M8G", imeiTail: "1234", temperature: 43.5,
  carriers: [{ technology: "NR5G-SA", signal: { RSRP: "-87", SINR: "8" } }],
  bands: {}, prefer: null, running: null, rx: null, tx: null, failed: null, ...over,
});

test.before(async () => {
  win = new Window({ url: "http://192.0.2.1/" });
  for (const key of ["document", "HTMLElement", "Node", "Event", "MouseEvent", "CustomEvent"]) globalThis[key] = win[key];
  globalThis.window = win;
  globalThis.ResizeObserver = globalThis.IntersectionObserver = class { observe() {} unobserve() {} disconnect() {} };
  globalThis.requestAnimationFrame = (run) => setTimeout(() => run(Date.now()), 0);
  globalThis.cancelAnimationFrame = clearTimeout;
  vite = await createServer({
    configFile: false, appType: "custom", optimizeDeps: { noDiscovery: true }, esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
});
test.after(async () => {
  await vite.close();
  await win.happyDOM.close();
});

test("the gateway page picks its chassis from the reported device model", async () => {
  const { chassisIllustration } = await load("/src/features/hardware/chassisRegistry.ts");
  for (const [reported, id] of [["h5000m", "h5000m"], ["n150", "n150"], [undefined, "n150"], ["other", "n150"], ["toString", "n150"]]) {
    const { router } = snapshot({ deviceModel: reported });
    assert.equal(router.deviceModel, id);
    assert.equal(chassisIllustration(reported).model.id, id);
  }
  assert.notEqual(chassisIllustration("h5000m").Stage, chassisIllustration("n150").Stage);

  const { HardwareRadioV5 } = await load("/src/components/v5/HardwareRadioV5.tsx");
  const page = (deviceModel) => markup(HardwareRadioV5, { snap: snapshot({ deviceModel }), subTab: "ports", onSubTabChange() {}, onSelectClient() {} });
  const original = page(undefined);
  assert.equal(original, page("n150"));
  assert.match(original, /BKHD H31XF-N150.*bk-orbit/s);
  const h5000 = page("h5000m");
  assert.match(h5000, /Hiveton H5000M.*data-part="heatsink"/s);
  assert.doesNotMatch(h5000, /bk-orbit|N150|I226|IT8784E/);
});

test("the H5000M drawing shows its parts, no antennas, and only measured sensors", async () => {
  const { H5000Cutaway } = await load("/src/features/hardware/H5000Cutaway.tsx");
  const { h5000m } = await load("/src/components/chassisModels.ts");
  const sensors = (html) => [...html.matchAll(/data-sensor="(\w+)"/g)].map((m) => m[1]).sort();
  const { router } = snapshot({ deviceModel: "h5000m", tempC: 41.7, fanPwmPercent: 50, memUsedGb: 0.3, memTotalGb: 0.5 });

  const full = markup(H5000Cutaway, { router, modem: modem() });
  const count = (part) => full.split(`data-part="${part}"`).length - 1;
  assert.deepEqual(["rj45", "power", "led", "logo", "fan", "heatsink"].map(count), [2, 1, 5, 1, 1, 1]);
  assert.doesNotMatch(full, /antenna|sma|rpm/i);
  assert.deepEqual(sensors(full), Object.keys(h5000m.sensors).sort());
  for (const value of ["41.7°C", "43.5°C", "50%", "60%", "RSRP -87 dBm / SINR 8 dB"]) assert.ok(full.includes(value), value);

  assert.deepEqual(sensors(markup(H5000Cutaway, { router, modem: modem(), stale: true })), ["cpu", "fan", "memory"]);
  const bare = markup(H5000Cutaway, { router: snapshot({ deviceModel: "h5000m" }).router });
  assert.deepEqual(sensors(bare), []);
  assert.doesNotMatch(bare, /data-fan-level|IMEI/);
  // A stopped fan is a reading.
  const stopped = markup(H5000Cutaway, { router: snapshot({ deviceModel: "h5000m", fanPwmPercent: 0 }).router });
  assert.deepEqual(sensors(stopped), ["fan"]);
});

test("the signal summary prefers the 5G carrier and drops placeholders", () => {
  const lte = { technology: "LTE", signal: { RSRP: "-90", SINR: "3" } };
  assert.equal(signalSummary([lte, { technology: "NR5G-NSA", signal: { "SS-RSRP": "-98" } }]), "RSRP -98 dBm");
  assert.equal(signalSummary([lte, { technology: "NR5G-NSA", signal: { RSRP: "n/a" } }]), "RSRP -90 dBm / SINR 3 dB");
  assert.equal(signalSummary([]), "");
});

test("the signal bars change exactly at the documented thresholds", () => {
  const nr = (signal) => [{ technology: "NR5G-SA", signal }];
  assert.deepEqual(SIGNAL_BARS, { RSRP: [-85, -95, -105, -115], SINR: [20, 13, 5, 0] });
  for (const [metric, steps] of Object.entries(SIGNAL_BARS)) {
    steps.forEach((lowest, i) => {
      assert.equal(signalBars(nr({ [metric]: String(lowest) })).bars, 4 - i, `${metric} ${lowest}`);
      assert.equal(signalBars(nr({ [metric]: String(lowest - 0.1) })).bars, 3 - i, `${metric} just below ${lowest}`);
    });
  }
  // The weaker reading decides, in both directions.
  assert.equal(signalBars(nr({ RSRP: "-70", SINR: "2" })).bars, 1);
  assert.equal(signalBars(nr({ RSRP: "-110", SINR: "25" })).bars, 1);
  assert.equal(signalBars(nr({ "SS-RSRP": "-90", "SS-SINR": "15" })).bars, 3);
  // Zero bars is a reading. No reading is not.
  assert.equal(signalBars(nr({ RSRP: "-130" })).bars, 0);
  for (const none of [[], nr({}), nr({ RSRP: "n/a", SINR: "-" })]) assert.equal(signalBars(none).bars, undefined);

  const lte = { technology: "LTE", signal: { RSRP: "-80", SINR: "22" } };
  assert.deepEqual(signalBars([lte]), { bars: 4, nr: false });
  assert.deepEqual(signalBars([lte, ...nr({ RSRP: "-100" })]), { bars: 2, nr: true });

  assert.deepEqual(["wwan0", "wwan0_1", "WWAN0", "rmnet_mhi0", "eth0", "usb0", "lan1"].map(isCellularPort),
    [true, true, true, true, false, false, false]);
});

test("only the WWAN port shows signal bars, fed by one modem read for the whole page", async (t) => {
  const { HardwareRadioV5 } = await load("/src/components/v5/HardwareRadioV5.tsx");
  const { LiveRefresh } = await load("/src/engine/visiblePolling.ts");
  const eth = { id: "eth0", status: "up-2.5g", speedMbps: 2500 };
  const wwan = { id: "wwan0_1", wan: true, status: "up", speedMbps: 0 };
  let status = () => Response.json({ modem: modem(), wifi: [], dhcp: {} });
  let reads = 0;
  t.mock.method(globalThis, "fetch", async (url) => {
    if (url !== "/api/v1/router/status") return Response.json({ ok: true, ports: [], items: [] });
    reads++;
    return status();
  });
  const open = async (ports, deviceModel) => {
    reads = 0;
    const snap = mergeLiveTelemetry(createLiveBaseSnapshot(), { system: { deviceModel }, ports });
    const box = document.createElement("div");
    document.body.appendChild(box);
    const root = createRoot(box);
    await act(async () => root.render(createElement(LiveRefresh.Provider, { value: true },
      createElement(HardwareRadioV5, { snap, subTab: "ports", onSubTabChange() {}, onSelectClient() {} }))));
    await act(async () => new Promise((resolve) => setTimeout(resolve, 20)));
    const icons = [...box.querySelectorAll("svg[aria-label^='蜂窝信号']")].map((el) => ({
      bars: el.getAttribute("data-bars"), text: el.querySelector("title").textContent, nr: Boolean(el.querySelector("[data-part='5g']")),
    }));
    await act(async () => root.unmount());
    box.remove();
    return icons;
  };

  for (const deviceModel of ["h5000m", "n150"]) {
    const icons = await open([eth, wwan], deviceModel);
    assert.equal(reads, 1, deviceModel);
    assert.ok(icons.length > 0, deviceModel);
    for (const icon of icons) assert.deepEqual(icon, { bars: "2", text: "蜂窝信号 2/4 格 RSRP -87 dBm / SINR 8 dB", nr: true });
  }
  const unknown = { bars: null, text: "蜂窝信号未知", nr: false };
  for (const icon of await open([eth, { ...wwan, status: "down" }], "h5000m")) assert.deepEqual(icon, unknown);
  status = () => new Response(null, { status: 503 });
  for (const icon of await open([eth, wwan], "h5000m")) assert.deepEqual(icon, unknown);

  assert.deepEqual(await open([eth], "n150"), []);
  assert.equal(reads, 0, "a gateway without a modem is never asked for one");
});

test("the modem artwork and label follow the reported vendor and model", async () => {
  const { modemModel } = await load("/src/components/ModemArt.tsx");
  for (const [manufacturer, name, id] of [
    ["Quectel", "RM551E-GL", "rm551e-gl"],
    ["QUECTEL", "rm551e-gl", "rm551e-gl"],
    [undefined, "RM551E-GL", "rm551e-gl"],
    ["TD Tech Ltd", "MT5700M-CN", "mt5700m-cn"],
    ["TD-TECH", "MT5700M-CN", "mt5700m-cn"],
    ["Quectel", "MT5700M-CN", "generic"],
    ["Quectel", "RM520N-GL", "generic"],
    ["Example", "X1-5G", "generic"],
    [undefined, undefined, "generic"],
  ]) assert.equal(modemModel({ manufacturer, name }).id, id, `${manufacturer} ${name}`);

  const { H5000Cutaway } = await load("/src/features/hardware/H5000Cutaway.tsx");
  const { router } = snapshot({ deviceModel: "h5000m" });
  const swapped = markup(H5000Cutaway, { router, modem: modem({ manufacturer: "Example", name: "X1-5G", revision: "X1.02" }) });
  assert.match(swapped, /data-modem="generic".*>X1-5G<\/text>/s);
  assert.match(swapped, /Example X1-5G.*X1\.02/s);
  assert.doesNotMatch(swapped, /RM551E/);
});

test("the IMEI stays masked until a click, and is forgotten when hidden or swapped", async (t) => {
  const { ModemLabel } = await load("/src/features/hardware/ModemLabel.tsx");
  const calls = [];
  let reply = () => Response.json({ imei: IMEI });
  t.mock.method(globalThis, "fetch", async (url, init) => {
    calls.push([url, init.method, init.cache]);
    return reply();
  });
  const box = document.createElement("div");
  document.body.appendChild(box);
  const root = createRoot(box);
  t.after(() => act(async () => root.unmount()));
  const show = (over) => act(async () => root.render(createElement(ModemLabel, { modem: modem(over) })));
  const click = () => act(async () => box.querySelector("button").click());

  await show();
  assert.match(box.textContent, /•{11}1234/);
  assert.equal(box.innerHTML.includes(IMEI), false);
  assert.equal(calls.length, 0, "nothing is requested before a click");

  await click();
  assert.deepEqual(calls, [["/api/v1/router/imei", "GET", "no-store"]]);
  assert.ok(box.textContent.includes(IMEI));
  await click();
  assert.equal(box.innerHTML.includes(IMEI), false);
  await click();
  assert.equal(calls.length, 2, "every reveal asks again");

  await show({ manufacturer: "TD Tech", name: "MT5700M-CN", imeiTail: "5678" });
  assert.equal(box.innerHTML.includes(IMEI), false);
  assert.match(box.textContent, /•{11}5678/);

  reply = () => Response.json({ ok: false, error: "authentication required" }, { status: 403 });
  await click();
  assert.match(box.querySelector('[role="status"]').textContent, /设置管理密码后可查看/);
  reply = () => Response.json({ imei: "not a number" });
  await click();
  assert.match(box.querySelector('[role="status"]').textContent, /读取失败/);

  await show({ imeiTail: undefined });
  assert.match(box.textContent, /•{15}/);
});

test("the gateway illustration has no write path", () => {
  for (const file of ["H5000Cutaway.tsx", "ModemLabel.tsx", "RouterStatus.tsx", "cutawayReadings.ts", "chassisRegistry.ts", "cellularSignal.ts", "CellularSignalIcon.tsx"]) {
    const code = readFileSync(new URL(`../src/features/hardware/${file}`, import.meta.url), "utf8");
    assert.doesNotMatch(code, /httpPost|httpDelete|method:|confirmToken|localStorage|sessionStorage|console\./, file);
  }
});

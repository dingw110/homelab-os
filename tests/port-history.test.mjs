import test from "node:test";
import assert from "node:assert/strict";
import { Window } from "happy-dom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { createServer } from "vite";

test("port traffic refreshes the current bucket, pauses offscreen and discards late responses", async (t) => {
  const win = new Window({ url: "http://192.0.2.1/hardware" });
  Object.assign(globalThis, {
    window: win, document: win.document, HTMLElement: win.HTMLElement, Node: win.Node,
    ResizeObserver: win.ResizeObserver, IntersectionObserver: win.IntersectionObserver, IS_REACT_ACT_ENVIRONMENT: true,
    requestAnimationFrame: (fn) => setTimeout(() => fn(Date.now()), 0), cancelAnimationFrame: clearTimeout,
  });
  const vite = await createServer({
    configFile: false, appType: "custom", optimizeDeps: { noDiscovery: true }, esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
  const root = createRoot(document.body.appendChild(document.createElement("div")));
  t.after(async () => {
    await act(async () => root.unmount());
    await vite.close();
    await win.happyDOM.close();
  });
  const { HardwareRadioV5 } = await vite.ssrLoadModule("/src/components/v5/HardwareRadioV5.tsx");
  const { LiveRefresh } = await vite.ssrLoadModule("/src/engine/visiblePolling.ts");
  const { createLiveBaseSnapshot, mergeLiveTelemetry } = await vite.ssrLoadModule("/src/engine/liveAdapter.ts");
  const snap = mergeLiveTelemetry(createLiveBaseSnapshot(), {
    timestamp: 1000, ports: [{ id: "eth0", wan: true, status: "up-2.5g", speedMbps: 2500, ratesValid: true, rxMbps: 1, txMbps: 2 }],
  });
  const render = (live, subTab = "ports") => act(async () => root.render(
    createElement(LiveRefresh.Provider, { value: live }, createElement(HardwareRadioV5, { snap, subTab })),
  ));
  const timers = new Set();
  const schedule = win.setTimeout.bind(win);
  t.mock.method(win, "setTimeout", (fn, ms, ...args) => {
    if (ms !== 15_000) return schedule(fn, ms, ...args);
    timers.add(fn);
    return fn;
  });
  const cancel = win.clearTimeout.bind(win);
  t.mock.method(win, "clearTimeout", (id) => { if (!timers.delete(id)) cancel(id); });
  const tick = async () => {
    assert.equal(timers.size, 1, "one refresh scheduled after the previous read completes");
    const [fn] = timers;
    timers.delete(fn);
    await act(async () => fn());
  };
  const reads = [];
  let routerReads = 0;
  t.mock.method(globalThis, "fetch", async (url, init) => {
    if (url === "/api/v1/router/status") {
      routerReads++;
      return routerReads === 1
        ? Response.json({ wifi: [], dhcp: { leaseTime: "12h" } })
        : new Response(null, { status: 503 });
    }
    if (url !== "/api/v1/ports/history") return Response.json({ ok: true, items: [], radios: [] });
    return new Promise((resolve) => reads.push({ signal: init.signal, resolve }));
  });
  // 288 five-minute buckets exceed the default 240 columns. A higher preceding
  // peak must not hide changes in the last bucket, even with the same updatedAt.
  const reply = (mbps, read = reads.at(-1)) => act(async () => {
    const points = Array.from({ length: 288 }, (_, i) => ({
      ts: i * 300, rxBytes: (i === 287 ? mbps : 50) * 37_500_000, txBytes: 0,
    }));
    read.resolve(Response.json({ ok: true, stepSec: 300, updatedAt: 287 * 300, ports: [{ id: "eth0", points }] }));
  });
  const line = () => document.querySelector('svg[role="img"] path[stroke="var(--rate-down)"]')?.getAttribute("d");
  await render(true);
  assert.equal(reads.length, 1);
  assert.equal(timers.size, 0);
  await reply(1);
  const initial = line();
  assert.ok(initial);
  await tick();
  assert.equal(timers.size, 0);
  await reply(20);
  assert.notEqual(line(), initial);
  const latest = line();
  await tick();
  await act(async () => reads.at(-1).resolve(new Response(null, { status: 503 })));
  assert.equal(line(), latest);
  await tick();
  const stale = reads.at(-1);
  await act(async () => win.dispatchEvent(new win.Event("pagehide")));
  assert.equal(stale.signal.aborted, true);
  assert.equal(timers.size, 0);
  await act(async () => win.dispatchEvent(new win.Event("pageshow")));
  assert.equal(reads.length, 5);
  await reply(1);
  await reply(20, stale);
  assert.equal(line(), initial);
  await render(false);
  await reply(1);
  assert.equal(timers.size, 0);
  await render(true);
  await reply(20);
  assert.equal(line(), latest);
  const portReads = reads.length;
  await render(true, "radio");
  assert.equal(routerReads, 1);
  await tick();
  assert.equal(routerReads, 2);
  assert.equal(reads.length, portReads);
  assert.match(document.body.textContent, /12h/);
  await render(false, "radio");
  assert.equal(timers.size, 0);
});

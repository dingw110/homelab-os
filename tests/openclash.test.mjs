import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createServer } from "vite";
import { createLiveBaseSnapshot } from "../src/engine/liveAdapter.ts";

let vite;
const read = path => readFileSync(new URL("../" + path, import.meta.url), "utf8");

test.before(async () => {
  vite = await createServer({
    configFile: false, appType: "custom", optimizeDeps: { noDiscovery: true }, esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
});
test.after(() => vite.close());

test("OpenClash keeps fixed and fallback groups visible and preserves small byte counts", async () => {
  const { mergeLiveTelemetry } = await vite.ssrLoadModule("/src/engine/liveAdapter.ts");
  const { isHiddenPolicyGroup } = await vite.ssrLoadModule("/src/engine/monitor.ts");
  const { fmtBytes, unknownSharePercent } = await vite.ssrLoadModule("/src/engine/regionTraffic.ts");
  const fixture = name => JSON.parse(read("agent/testdata/openclash/mihomo-" + name + ".json"));
  const snap = mergeLiveTelemetry(createLiveBaseSnapshot(), {
    timestamp: 125000, system: {}, ports: [], clients: [], docker: [], disks: [],
    mihomo: { online: true, ...fixture("proxies"), ruleProviders: Object.values(fixture("providers-rules").providers) },
  }, true);
  const groups = snap.proxyGroups.filter(g => !isHiddenPolicyGroup(g));
  assert.deepEqual(groups.map(g => g.name).sort(), ["Exit-A", "Group-A", "Group-B"]);
  assert.equal(snap.ruleProviders[0].behavior, "classical");
  assert.equal(snap.ruleProviders[0].sourceLabel, "HTTP / TextRule");
  assert.deepEqual([1,1024,1048576,1073741824].map(fmtBytes), ["1 B","1.0 KB","1.0 MB","1.0 GB"]);
  assert.equal(unknownSharePercent(1,3), 75);
  assert.equal(unknownSharePercent(0,0), null);
});

test("flow identity prefers the MAC and falls back to the IP for a missing MAC", async () => {
  const { mergeLiveTelemetry } = await vite.ssrLoadModule("/src/engine/liveAdapter.ts");
  const clients = [
    { mac: "02:00:00:00:00:01", ip: "192.0.2.1", hostname: "first" },
    { mac: "02:00:00:00:00:02", ip: "192.0.2.2", hostname: "second" },
  ];
  const flows = [clients[1].mac, "02:00:00:00:00:03"].map((sourceMac, i) => ({
    id: String(i), sourceIp: clients[0].ip, sourceMac,
  }));
  const snap = mergeLiveTelemetry(createLiveBaseSnapshot(), {
    timestamp: 125000, clients, mihomo: { online: true, flows, ruleProviders: [{ name: "Provider-A" }] },
  }, true);
  assert.equal(snap.ruleProviders[0].behavior, undefined);
  assert.equal("target" in snap.ruleProviders[0], false);
  assert.deepEqual(snap.flows.map(f => f.clientName), ["second", "first"]);
});

test("main rules recover after a failed read and use the shared filter", async (t) => {
  const { Window } = await import("happy-dom");
  const { act, createElement } = await import("react");
  const win = new Window({ url: "http://example.test/" });
  Object.assign(globalThis, { window: win, document: win.document, IS_REACT_ACT_ENVIRONMENT: true });
  const { createRoot } = await import("react-dom/client");
  const { MainRules } = await vite.ssrLoadModule("/src/features/proxy/MainRules.tsx");
  const root = createRoot(document.body.appendChild(document.createElement("div")));
  t.after(async () => {
    await act(async () => root.unmount());
    await win.happyDOM.close();
    delete globalThis.window;
    delete globalThis.document;
    delete globalThis.IS_REACT_ACT_ENVIRONMENT;
  });
  let attempts = 0;
  t.mock.method(globalThis, "fetch", async (url, init) => {
    assert.equal(url, "/api/v1/mihomo/rules");
    assert.equal(init.method ?? "GET", "GET");
    if (++attempts === 1) return new Response(null, { status: 503 });
    return Response.json({ rules: [{ type: "Domain", payload: "example.test", proxy: "DIRECT" }] });
  });
  await act(async () => root.render(createElement(MainRules)));
  await act(async () => document.querySelector("button").click());
  assert.equal(attempts, 2);
  assert.match(document.body.textContent, /example\.test/);
  assert.equal(document.querySelector("select"), null);
  assert.ok(document.querySelector("button"));
});

test("flow sources collapse on phones and remain visible on desktop", async () => {
  const { createElement } = await import("react");
  const { renderToStaticMarkup } = await import("react-dom/server");
  const { ProxyFlowsTab } = await vite.ssrLoadModule("/src/features/proxy/ProxyFlowsTab.tsx");
  const snap = createLiveBaseSnapshot();
  snap.mihomo = { ...snap.mihomo, online: true, core: "OpenClash (mihomo)", activeConnections: 12, mihomoConnections: 7 };
  const render = compact => renderToStaticMarkup(createElement(ProxyFlowsTab, { snap, compact, flowQuery: "", onFlowQueryChange() {} }));
  assert.match(render(true), /<details class="text-xs"><summary[^>]*>.*?<\/summary>.*?mihomo 7.*?<\/details>/s);
  const desktop = render(false);
  assert.match(desktop, /mihomo 7/);
  assert.ok(desktop.includes("OpenClash (mihomo)"));
  assert.doesNotMatch(desktop, /<details[^>]*>.*?mihomo 7/s);
});

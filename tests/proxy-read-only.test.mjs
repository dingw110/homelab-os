import test from "node:test";
import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { Window } from "happy-dom";
import { createServer } from "vite";
import { telemetryStore } from "../src/store/telemetryStore.ts";
import * as actions from "../src/engine/api/gatewayActionsApi.ts";

test("proxy actions require explicit writable telemetry before sending any request", async (t) => {
  let flag;
  const calls = [];
  t.mock.method(globalThis, "fetch", async (path) => {
    calls.push(path);
    return Response.json(path.startsWith("/api/v1/telemetry")
      ? { mode: "live", timestamp: Date.now(), system: {}, proxyReadOnly: flag, proxyDelayTest: flag === true ? "leaf" : undefined }
      : { ok: true, rules: [] });
  });
  assert.equal(telemetryStore.getSnapshot().proxyReadOnly, true);
  for (flag of [true, false, undefined, "false"]) {
    await telemetryStore.refreshNow();
    assert.equal(telemetryStore.getSnapshot().proxyReadOnly, flag !== false);
    assert.equal(telemetryStore.getSnapshot().proxyDelayTest, flag === true ? "leaf" : "off");
    calls.length = 0;
    if (flag === false) {
      assert.equal(await actions.sendLiveMihomoSelect("group", "next"), true);
      assert.deepEqual(calls, ["/api/v1/mihomo/select"]);
      continue;
    }
    for (const write of [
      () => actions.sendLiveMihomoMode("rule"),
      () => actions.sendLiveMihomoSelect("group", "next"),
      () => actions.closeLiveMihomoConnection(),
      () => actions.updateLiveMihomoRules(),
      () => actions.sendLiveServiceAction("nikki", "restart"),
    ]) assert.equal(await write(), false);
    assert.deepEqual(await actions.sendLiveNikkiAction("restart"), { ok: false });
    assert.deepEqual(await actions.saveLiveNikkiRules([]), { ok: false, status: 403, error: "代理处于只读模式" });
    assert.deepEqual(calls, []);
    assert.equal(await actions.sendLiveMihomoDelay("group"), "failed");
    assert.equal((await actions.fetchLiveNikkiRules()).ok, true);
    assert.deepEqual(calls, ["/api/v1/nikki/rules"]);
  }
});

test("policy controls gate delay tests, mode, rules and selection", async (t) => {
  const vite = await createServer({
    configFile: false, appType: "custom", optimizeDeps: { noDiscovery: true },
    esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
  t.after(() => vite.close());
  const { ProxyPolicyTab } = await vite.ssrLoadModule("/src/features/proxy/ProxyPolicyTab.tsx");
  const win = new Window();
  t.after(() => win.close());
  for (const proxyReadOnly of [true, false]) {
    const snap = {
      ...telemetryStore.getSnapshot(), proxyReadOnly,
      proxyGroups: [{ id: "group", name: "Group", mode: "select", selected: "First", options: ["First", "Next"] }],
    };
    const root = win.document.createElement("div");
    root.innerHTML = renderToStaticMarkup(createElement(ProxyPolicyTab, {
      snap, compact: false, busyAction: null, totalRules: 0,
    }));
    const buttons = [...root.querySelectorAll("button")];
    const button = (text) => buttons.find((b) => b.textContent.includes(text));
    assert.equal(root.textContent.includes("只读"), proxyReadOnly);
    assert.equal(button("更新规则").disabled, proxyReadOnly);
    assert.equal(button("Next").disabled, proxyReadOnly);
    assert.equal(button("本组测延迟").disabled, proxyReadOnly);
    assert.equal(button("全部测延迟").disabled, proxyReadOnly);
  }
});

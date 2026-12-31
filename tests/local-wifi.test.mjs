import { promisify } from "node:util";
import test from "node:test";
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { normalizeClients, normalizePorts } from "../src/engine/normalize/clientsAndPorts.ts";

test("local Wi-Fi parser bands survive client normalization", async () => {
  const { stdout: output } = await promisify(execFile)("go", ["test", "-count=1", "-run", "^TestLocalClientBands$", "-v", "."], {
    cwd: new URL("../agent/", import.meta.url), encoding: "utf8",
  });
  const clients = JSON.parse(output.match(/localClients=(.+)/)[1]);
  const normalized = normalizeClients({ clients: [] }, { clients });
  for (const c of normalized) {
    assert.equal(c.uplinkNodeId, "local-ap");
    assert.equal(c.uplinkLabel, "无线 AP");
    for (const key of ["rxMbps", "txMbps", "totalRxGb", "totalTxGb"]) assert.equal(c[key], undefined);
  }
  assert.deepEqual(normalized.map((c) => c.band), ["2.4g", "5g", "5g"]);
});

test("WAN stays connected when negotiation speed is unknown", () => {
  const [port] = normalizePorts({ ports: [{ id: "wwan0", wan: true, status: "up", speedMbps: null }] }, [], {});
  assert.equal(port.status, "up");
});

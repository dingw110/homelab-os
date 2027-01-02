import test from "node:test";
import assert from "node:assert/strict";
import { chmodSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const script = fileURLToPath(new URL("../scripts/check-h5000m.sh", import.meta.url));

function run(t, { response = 401, proxy = true, cpu = "41354", pwm = "0", cooling = false, url = "http://router.example:4180" } = {}) {
  const root = mkdtempSync(join(tmpdir(), "h5000m-smoke-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const bin = join(root, "bin");
  mkdirSync(bin);
  const executable = (name, source) => {
    const path = join(bin, name);
    writeFileSync(path, source);
    chmodSync(path, 0o755);
  };
  executable("uname", "#!/bin/sh\necho aarch64\n");
  executable("curl", [
    "#!/bin/sh",
    'case "$*" in',
    '  */api/v1/health) printf \'%s\' "$MOCK_HEALTH" ;;',
    '  */api/v1/telemetry) printf \'%s\' "$MOCK_HTTP" ;;',
    "  *) exit 1 ;;",
    "esac",
  ].join("\n"));
  executable("jsonfilter", [
    "#!/usr/bin/env node",
    'const data = JSON.parse(require("node:fs").readFileSync(0, "utf8"));',
    'const key = process.argv[3].slice(2);',
    'if (data[key] !== undefined) process.stdout.write(String(data[key]));',
  ].join("\n"));
  const put = (relative, value) => {
    const path = join(root, relative);
    mkdirSync(join(path, ".."), { recursive: true });
    writeFileSync(path, value);
  };
  put("class/hwmon/hwmon3/name", "cpu_thermal");
  put("class/hwmon/hwmon3/temp1_input", cpu);
  if (cooling) {
    put("class/thermal/cooling_device4/type", "pwm-fan");
    put("class/thermal/cooling_device4/max_state", "4");
    put("class/thermal/cooling_device4/cur_state", "2");
  } else {
    put("class/hwmon/hwmon9/name", "pwmfan");
    put("class/hwmon/hwmon9/pwm1", pwm);
  }
  mkdirSync(join(root, "class/net/wwan0_1"), { recursive: true });
  return spawnSync("sh", [script, url], {
    encoding: "utf8",
    env: {
      ...process.env,
      PATH: bin + ":" + process.env.PATH,
      HOMELAB_SYSFS_ROOT: root,
      MOCK_HEALTH: JSON.stringify({ ok: true, mode: "live", proxyReadOnly: proxy }),
      MOCK_HTTP: String(response),
    },
  });
}

test("H5000M smoke check accepts real zero PWM and protected telemetry", (t) => {
  const result = run(t);
  assert.equal(result.status, 0, result.stderr);
  assert.match(result.stdout, /CPU temperature: 41\.3 C/);
  assert.match(result.stdout, /fan PWM: 0\/255 \(0%\)/);
  assert.match(result.stdout, /read-only mode/);
  assert.match(result.stdout, /denied \(HTTP 401\)/);
  assert.match(result.stdout, /0 failure\(s\), 0 warning\(s\)/);
});

test("H5000M smoke check reports cooling steps without inventing RPM", (t) => {
  const result = run(t, { cooling: true, response: 403 });
  assert.equal(result.status, 0);
  assert.match(result.stdout, /fan cooling level: 2\/4 \(step-based; RPM not measured\)/);
});

test("H5000M smoke check fails closed on unprotected telemetry and writable proxy", (t) => {
  const result = run(t, { response: 200, proxy: false });
  assert.equal(result.status, 1);
  assert.match(result.stdout, /FAIL  proxy read-only mode not confirmed/);
  assert.match(result.stdout, /FAIL  telemetry is accessible without authentication/);
});

test("H5000M smoke check handles invalid sensor readings as unknown", (t) => {
  const result = run(t, { cpu: "NaN", pwm: "256" });
  assert.equal(result.status, 0);
  assert.match(result.stdout, /WARN  CPU temperature unavailable/);
  assert.match(result.stdout, /WARN  fan PWM\/cooling level unavailable/);
  assert.match(result.stdout, /0 failure\(s\), 2 warning\(s\)/);
});

test("H5000M smoke check rejects URL credentials", (t) => {
  const result = run(t, { url: "http://user:pass@router.example:4180" });
  assert.equal(result.status, 2);
  assert.doesNotMatch(result.stdout + result.stderr, /user:pass/);
});

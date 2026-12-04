import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { readdirSync } from "node:fs";
import { get } from "node:http";
import { parseArgs } from "node:util";

const { values } = parseArgs({
  options: {
    project: { type: "string" },
    port: { type: "string", default: "8080" },
    restart: { type: "boolean", default: false },
  },
});

assert(values.project && /^[a-z0-9][a-z0-9_-]*$/.test(values.project), "Specify a development Compose project with --project");
const port = Number(values.port);
assert(Number.isInteger(port) && port > 0 && port <= 65535, "Invalid loopback port");
const origin = `http://127.0.0.1:${port}`;
const exec = (command, args) => execFileSync(command, args, { encoding: "utf8", timeout: 180_000 }).trim();
const compose = (...args) => exec("docker", ["compose", "--project-name", values.project, ...args]);
const inService = (service, ...args) => compose("exec", "-T", service, ...args);
const api = (path, options = {}) => fetch(`${origin}/api/v1${path}`, { signal: AbortSignal.timeout(35_000), ...options });

async function probeWebSocket() {
  const socket = new WebSocket(`ws://127.0.0.1:${port}/api/v1/_foundation/ws`);
  try {
    await new Promise((resolve, reject) => {
      const timeout = setTimeout(() => reject(new Error("WebSocket smoke timed out")), 10_000);
      socket.addEventListener("open", () => socket.send("foundation-fixture"), { once: true });
      socket.addEventListener("error", () => {
        clearTimeout(timeout);
        reject(new Error("WebSocket upgrade failed"));
      }, { once: true });
      socket.addEventListener("message", (event) => {
        clearTimeout(timeout);
        if (event.data === "foundation-fixture") resolve();
        else reject(new Error("Unexpected WebSocket response"));
      }, { once: true });
    });
  } finally {
    socket.close();
  }
}

function fetchHost(host, path = "/en") {
  return new Promise((resolve, reject) => {
    const request = get(`${origin}${path}`, { headers: { Host: host }, timeout: 10_000 }, (response) => {
      response.setEncoding("utf8");
      let text = "";
      response.on("data", (chunk) => { text += chunk; });
      response.on("end", () => resolve({ status: response.statusCode, location: response.headers.location, text }));
      response.on("error", reject);
    });
    request.on("timeout", () => request.destroy(new Error(`HTTP timeout for ${host}`)));
    request.on("error", reject);
  });
}

async function verifyGateway() {
  const site = await fetchHost("bita.localhost");
  assert.equal(site.status, 200);
  assert(site.text.includes(">BITA Endodontics</h1>"), "Public host served the wrong shell");
  const staff = await fetchHost("panel.bita.localhost");
  assert.equal(staff.status, 307);
  assert.equal(staff.location, "/en/login");
  const staffLogin = await fetchHost("panel.bita.localhost", "/en/login");
  assert.equal(staffLogin.status, 200);
  assert(staffLogin.text.includes(">Staff sign in</h1>"), "Staff host served the wrong login");
  assert.deepEqual(await (await api("")).json(), { status: "ok" });
  await probeWebSocket();
}

function verifyContainers() {
  const planned = JSON.parse(compose("config", "--format", "json"));
  assert.equal(planned.networks.private.internal, true);
  const services = Object.entries(planned.services);
  assert.deepEqual(services.filter(([, service]) => service.ports?.length).map(([name]) => name), ["nginx"]);
  for (const [name, service] of services) {
    if (name !== "nginx") assert.deepEqual(Object.keys(service.networks), ["private"]);
  }
  const ids = compose("ps", "--all", "--quiet").split("\n");
  const containers = JSON.parse(exec("docker", ["inspect", ...ids]));
  const byService = Object.fromEntries(containers.map((container) => [
    container.Config.Labels["com.docker.compose.service"], container,
  ]));
  assert.deepEqual(Object.keys(byService).sort(), ["api", "bootstrap", "minio", "nginx", "postgres", "redis", "site", "staff", "worker"]);
  for (const [name, container] of Object.entries(byService)) {
    const ports = Object.values(container.HostConfig.PortBindings ?? {}).flat();
    if (name === "bootstrap") {
      assert.equal(container.State.ExitCode, 0);
      assert.equal(container.State.Status, "exited");
    } else {
      assert.equal(container.State.Health.Status, "healthy", name);
    }
    const expected = name === "nginx" ? [{ HostIp: "127.0.0.1", HostPort: String(port) }] : [];
    assert.deepEqual(ports, expected, name);
  }
  assert.equal(byService.api.Image, byService.worker.Image);
  assert.notDeepEqual(byService.api.Config.Cmd, byService.worker.Config.Cmd);
  for (const name of ["site", "staff", "api", "minio"]) {
    assert(!["", "0", "root"].includes(byService[name].Config.User), name);
    const [image] = JSON.parse(exec("docker", ["image", "inspect", byService[name].Image]));
    assert(!(image.Config.Env ?? []).some((value) => /^(BITA_DATABASE_URL|BITA_S3_SECRET_KEY|MINIO_ROOT_PASSWORD|POSTGRES_PASSWORD)=/.test(value)));
  }
}

function verifySchema() {
  const migrations = readdirSync(new URL("../apps/api/internal/database/migrations/", import.meta.url));
  const version = Math.max(...migrations.filter((file) => file.endsWith(".sql")).map((file) => Number(file.split("_")[0])));
  assert.equal(inService("api", "/app/bita-db", "status"), `schema version: ${version}`);
  const count = inService("postgres", "psql", "-XAt", "-U", "bita_dev", "-d", "bita_dev", "-c",
    "SELECT count(*) FROM outbox_events WHERE dedupe_key='foundation-fixture-v1' AND payload->>'synthetic'='true'");
  assert.equal(count, "1");
}

verifyContainers();
verifySchema();
await verifyGateway();

const ceiling = 50_000_000;
const body = Buffer.alloc(ceiling + 1);
Buffer.from([0x89, 80, 78, 71, 13, 10, 26, 10]).copy(body);
const upload = (payload) => api("/_foundation/upload", { method: "POST", body: payload });
assert.equal((await upload(Buffer.from("synthetic-non-image"))).status, 415);
assert.equal((await upload(body.subarray(0, ceiling))).status, 201);
assert.equal((await upload(body)).status, 413);
assert.deepEqual(await (await api("/_foundation/upload")).json(), { bytes: ceiling });
console.log("Healthy Compose stack, published port checks, migration, HTTP, WebSocket and private upload boundary passed.");

if (values.restart) {
  assert.equal(inService("redis", "redis-cli", "SET", "bita:smoke:persistence", "synthetic"), "OK");
  assert.equal(inService("redis", "redis-cli", "WAITAOF", "1", "0", "5000").split("\n")[0], "1");
  compose("restart", "postgres", "redis", "minio", "api", "worker", "site", "staff", "nginx");
  compose("up", "--wait", "--wait-timeout", "120", "--no-build");
  verifyContainers();
  verifySchema();
  await verifyGateway();
  assert.equal(inService("redis", "redis-cli", "GET", "bita:smoke:persistence"), "synthetic");
  assert.deepEqual(await (await api("/_foundation/upload")).json(), { bytes: ceiling });
  console.log("Restart and persistence of PostgreSQL, Redis and MinIO passed.");
}

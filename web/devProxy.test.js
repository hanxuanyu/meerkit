import assert from "node:assert/strict";
import { once } from "node:events";
import http from "node:http";
import net from "node:net";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { createServer } from "vite";
import { configureWebSocketProxy } from "./devProxy.js";

const ping = Buffer.from([0x89, 0x00]);
const close = Buffer.from([0x88, 0x00]);
const clientFrame = Buffer.from([0x89, 0x80, 0, 0, 0, 0]);

async function fixture(t, { configure = configureWebSocketProxy, upgrade, queuedFrame = false, refuse = false } = {}) {
  const errors = [];
  const sockets = new Set();
  const track = (socket) => {
    sockets.add(socket);
    socket.once("close", () => sockets.delete(socket));
    return socket;
  };
  const backend = http.createServer();
  backend.on("connection", track);
  backend.on("upgrade", (request, socket) => {
    socket.on("error", () => {});
    if (upgrade) return upgrade(request, socket);
    socket.write("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n");
    socket.end(close);
  });
  backend.listen(0, "127.0.0.1");
  await once(backend, "listening");
  const target = `http://127.0.0.1:${backend.address().port}`;
  if (refuse) await new Promise((resolve) => backend.close(resolve));
  const server = await createServer({
    configFile: false,
    root: fileURLToPath(new URL(".", import.meta.url)),
    optimizeDeps: { noDiscovery: true, include: [] },
    customLogger: {
      info() {}, warn() {}, warnOnce() {}, clearScreen() {},
      error(message, details) { errors.push({ message, code: details?.error?.code }); },
      hasErrorLogged() { return false; }, hasWarned: false
    },
    server: {
      host: "127.0.0.1", port: 0, strictPort: true, watch: null, hmr: false,
      proxy: {
        "/api": {
          target, ws: true,
          configure(proxy) {
            configure?.(proxy);
            proxy.on("proxyReqWs", (request, _incoming, client) => {
              track(client);
              if (queuedFrame) {
                request.once("upgrade", (_response, upstream) => {
                  // Deliver an already queued client frame while the upstream
                  // writable finishes, before http-proxy's pipe cleanup runs.
                  upstream.once("finish", () => client.emit("data", clientFrame));
                });
              }
            });
            proxy.on("open", track);
          }
        }
      }
    }
  });
  t.after(async () => {
    for (const socket of sockets) socket.destroy();
    await server.close();
    if (backend.listening) await new Promise((resolve) => backend.close(resolve));
  });
  await server.listen();
  const connect = () => {
    const client = track(net.connect({ host: "127.0.0.1", port: server.httpServer.address().port }));
    const chunks = [];
    client.on("data", (chunk) => chunks.push(chunk));
    client.write("GET /api/test HTTP/1.1\r\nHost: localhost\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n");
    return { client, chunks };
  };
  return { connect, errors };
}

test("unmodified Vite proxy reproduces writeAfterFIN with a queued frame", { timeout: 10000 }, async (t) => {
  const { connect, errors } = await fixture(t, { configure: null, queuedFrame: true });
  const { client } = connect();
  await once(client, "close");
  assert.equal(errors.length, 1);
  assert.equal(errors[0].code, "EPIPE");
  assert.match(errors[0].message, /This socket has been ended by the other party/);
});

test("upstream FIN detaches the reverse pipe and preserves the close frame", { timeout: 10000 }, async (t) => {
  const { connect, errors } = await fixture(t, { queuedFrame: true });
  for (let index = 0; index < 20; index++) {
    const { client, chunks } = connect();
    await once(client, "close");
    const response = Buffer.concat(chunks);
    assert.match(response.toString(), /^HTTP\/1.1 101/);
    assert.ok(response.subarray(-close.length).equals(close));
  }
  assert.deepEqual(errors, []);
});

test("open tunnel forwards data in both directions", { timeout: 10000 }, async (t) => {
  const { connect, errors } = await fixture(t, {
    upgrade(_request, socket) {
      socket.write("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n");
      socket.once("data", (frame) => {
        assert.ok(frame.equals(clientFrame));
        socket.end(ping);
      });
    }
  });
  const { client, chunks } = connect();
  client.once("data", () => client.write(clientFrame));
  await once(client, "close");
  assert.ok(Buffer.concat(chunks).subarray(-ping.length).equals(ping));
  assert.deepEqual(errors, []);
});

test("client FIN closes the backend tunnel", { timeout: 10000 }, async (t) => {
  let backendClosed;
  const closed = new Promise((resolve) => { backendClosed = resolve; });
  const { connect, errors } = await fixture(t, {
    upgrade(_request, socket) {
      socket.once("end", backendClosed);
      socket.write("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n");
      socket.resume();
    }
  });
  const { client } = connect();
  client.once("data", () => client.end());
  await Promise.all([closed, once(client, "close")]);
  assert.deepEqual(errors, []);
});

test("client abort after Upgrade releases the backend connection", { timeout: 10000 }, async (t) => {
  let backendClosed;
  const closed = new Promise((resolve) => { backendClosed = resolve; });
  const { connect, errors } = await fixture(t, {
    upgrade(_request, socket) {
      socket.once("end", backendClosed);
      socket.write("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n");
      socket.resume();
    }
  });
  const { client } = connect();
  client.once("data", () => client.destroy());
  await Promise.all([closed, once(client, "close")]);
  assert.deepEqual(errors, []);
});

test("rejected Upgrade response reaches the client", { timeout: 10000 }, async (t) => {
  const { connect, errors } = await fixture(t, {
    upgrade(_request, socket) {
      socket.end("HTTP/1.1 401 Unauthorized\r\nConnection: close\r\nContent-Length: 0\r\n\r\n");
    }
  });
  const { client, chunks } = connect();
  await once(client, "close");
  assert.match(Buffer.concat(chunks).toString(), /^HTTP\/1.1 401/);
  assert.deepEqual(errors, []);
});

test("connection failures remain visible in the Vite error log", { timeout: 10000 }, async (t) => {
  const { connect, errors } = await fixture(t, { refuse: true });
  const { client } = connect();
  await once(client, "close");
  assert.ok(errors.some((error) => error.code === "ECONNREFUSED"));
});

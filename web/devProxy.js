// A WebSocket tunnel cannot keep forwarding after either TCP peer has ended.
// http-proxy otherwise leaves the reverse pipe attached until writable finish,
// allowing an in-flight frame to be written after FIN during that interval.
export function configureWebSocketProxy(proxy) {
  proxy.on("proxyReqWs", (request, _incoming, client) => {
    client.once("close", () => request.destroy());
    request.once("upgrade", (_response, upstream) => {
      const end = () => {
        client.unpipe(upstream);
        upstream.unpipe(client);
        if (!client.destroyed) client.destroySoon();
        if (!upstream.destroyed) upstream.destroySoon();
      };
      client.once("end", end);
      upstream.once("end", end);
      client.once("close", () => upstream.destroy());
      upstream.once("close", () => client.destroySoon());
      if (client.destroyed) upstream.destroy();
    });
  });
}

import { createServer } from "node:http";
import { setTimeout as wait } from "node:timers/promises";

const replyTo = (raw) => {
  const reply = {
    raw,
    header: (name, value) => (raw.setHeader(name, value), reply),
    send: (body) => (raw.end(body), reply),
    status: (status) => ((raw.statusCode = status), reply),
    type: (value) => reply.header("content-type", value),
  };

  return reply;
};

export default function Fastify() {
  const hooks = {};
  const routes = {};

  const server = createServer(async (request, response) => {
    const reply = replyTo(response);
    const handler = routes[request.url];

    hooks.onRequest(request, reply, () => undefined);

    if (handler === undefined) {
      reply.status(404).send("Not Found");
      return;
    }

    try {
      await handler(request, reply);
    } catch (error) {
      hooks.onError(request, reply, error, () => undefined);
      reply.status(500).send("Internal Server Error");
    }
  });

  return {
    server,
    addHook: (name, hook) => (hooks[name] = hook),
    route: ({ url, handler }) => (routes[url] = handler),
    listen: async ({ host, port }) => {
      await wait(1000);
      await new Promise((resolve) => server.listen(port, host, resolve));
    },
    close: () => new Promise((resolve) => server.close(resolve)),
  };
}

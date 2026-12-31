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

export default function Fastify({ clientErrorHandler, http, requestTimeout }) {
  const hooks = {};
  const routes = [];
  let notFound;

  const server = createServer({ ...http, requestTimeout }, (request, response) => {
    Object.assign(request, { raw: request });

    const reply = replyTo(response);
    const found = routes
      .filter(({ methods }) => methods.includes(request.method))
      .map(({ pattern, handler }) => ({ handler, params: pattern.exec(request.url)?.groups }))
      .find(({ params }) => params !== undefined);

    hooks.onRequest(request, reply, () => undefined);

    if (found === undefined) {
      notFound(request, reply);
    } else {
      found.handler(Object.assign(request, { params: found.params }), reply);
    }
  });

  server.on("clientError", clientErrorHandler ?? ((_, socket) => socket.destroy()));

  return {
    server,
    addHook: (name, hook) => (hooks[name] = hook),
    route: ({ method, url, handler }) => {
      const pattern = new RegExp(`^${url.replace(/:(\w+)/g, "(?<$1>[^/]+)")}$(?<end>)`);

      routes.push({ handler, methods: [method].flat(), pattern });
    },
    setErrorHandler: () => undefined,
    setNotFoundHandler: (handler) => (notFound = handler),
    listen: async ({ host, port }) => {
      await wait(1000);
      await new Promise((resolve) => server.listen(port, host, resolve));
    },
    close: () => new Promise((resolve) => server.close(resolve)),
  };
}

import { createServer } from "node:http";
import { setTimeout as wait } from "node:timers/promises";

const replyTo = (response) => {
  const reply = {
    header: (name, value) => (response.setHeader(name, value), reply),
    send: (body) => (response.end(body), reply),
    status: (status) => ((response.statusCode = status), reply),
    type: (value) => reply.header("content-type", value),
  };

  return reply;
};

export default function Fastify({ clientErrorHandler }) {
  const routes = [];
  let notFound;

  const server = createServer((request, response) => {
    const found = routes
      .filter(({ methods }) => methods.includes(request.method))
      .map(({ pattern, handler }) => ({ handler, params: pattern.exec(request.url)?.groups }))
      .find(({ params }) => params !== undefined);

    if (found === undefined) {
      notFound(request, replyTo(response));
    } else {
      found.handler({ params: found.params }, replyTo(response));
    }
  });

  server.on("clientError", clientErrorHandler ?? ((_, socket) => socket.destroy()));

  return {
    server,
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

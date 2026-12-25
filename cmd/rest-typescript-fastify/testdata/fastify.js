import { createServer } from "node:http";
import { setTimeout as wait } from "node:timers/promises";

export default function Fastify() {
  const server = createServer();

  return {
    server,
    route: () => undefined,
    listen: async ({ host, port }) => {
      await wait(1000);
      await new Promise((resolve) => server.listen(port, host, resolve));
    },
    close: () => new Promise((resolve) => server.close(resolve)),
  };
}

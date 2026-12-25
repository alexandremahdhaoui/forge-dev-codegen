import { execFileSync } from "node:child_process";

const connect = `
const [host, port] = process.env.WORDS_HEALTH_ADDR.split(":");
require("node:net").connect(Number(port), host).on("connect", () => process.exit(0)).on("error", () => process.exit(1));
`;

export const newRESTHandlers = () => {
  execFileSync(process.execPath, ["-e", connect]);

  return { Words: () => ({ status: 200, body: "words" }) };
};

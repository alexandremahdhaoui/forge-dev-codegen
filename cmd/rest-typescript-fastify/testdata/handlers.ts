import { execFileSync } from "node:child_process";

const connect = `
const [host, port] = process.env.WORDS_HEALTH_ADDR.split(":");
require("node:net").connect(Number(port), host).on("connect", () => process.exit(0)).on("error", () => process.exit(1));
`;

const findWord = ({ status }: Record<string, string>) => {
  if (status === "a-crash") {
    throw new Error("the reason of the crash");
  }

  return { status: Number(status), body: 'the status "\\\n\u0001ü🎉' };
};

export const newRESTHandlers = () => {
  execFileSync(process.execPath, ["-e", connect]);

  return {
    AddWord: ({ status }: Record<string, string>) => ({ status: Number(status), body: "" }),
    Crash: () => {
      throw new Error("the first line\n" + '"é'.repeat(20_000));
    },
    FindWord: findWord,
    Words: () => ({ status: 200, body: "words" }),
  };
};

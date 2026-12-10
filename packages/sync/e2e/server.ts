// A tiny static server for the test page. IndexedDB needs a real origin, not about:blank.
import { readFileSync } from "node:fs";
import { createServer, type Server } from "node:http";
import { join } from "node:path";

const HTML =
  '<!doctype html><meta charset="utf-8"><title>sync</title><script type="module" src="/main.js"></script>';

export function startServer(port: number): Promise<Server> {
  const server = createServer((req, res) => {
    if (req.url === "/main.js") {
      res.writeHead(200, { "content-type": "text/javascript" });
      res.end(readFileSync(join(import.meta.dirname, ".build", "main.js")));
    } else {
      res.writeHead(200, { "content-type": "text/html" });
      res.end(HTML);
    }
  });
  return new Promise((resolve) => server.listen(port, "127.0.0.1", () => resolve(server)));
}

// One tiny server for both services of the route fixture: answers HTTP with
// who it is, accepts a WebSocket upgrade and sends who it is as the first
// message, and /upstream fetches API_UPSTREAM (what `pv wire` changes).
import http from "node:http";
import crypto from "node:crypto";

const who = `${process.env.ROLE} of ${process.env.PREVIEW_ID}`;
const server = http.createServer(async (req, res) => {
  if (req.url === "/upstream") {
    try {
      const r = await fetch(process.env.API_UPSTREAM);
      res.end(`${who} -> ${await r.text()}`);
    } catch (e) {
      res.writeHead(502).end(`${who} -> ${e.message}`);
    }
    return;
  }
  res.end(`${who} path=${req.url}`);
});
server.on("upgrade", (req, socket) => {
  const accept = crypto.createHash("sha1")
    .update(req.headers["sec-websocket-key"] + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest("base64");
  socket.write("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
    `Sec-WebSocket-Accept: ${accept}\r\n\r\n`);
  const msg = Buffer.from(`ws ${who}`);
  socket.end(Buffer.concat([Buffer.from([0x81, msg.length]), msg]));
});
server.listen(8080);

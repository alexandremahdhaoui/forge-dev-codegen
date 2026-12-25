# echo

The demo server `echo` shows that one OpenAPI document gives a Go program its
config loader and its Helm chart. `configgen-gen` writes the loader, and
`chart-gen` writes the chart in `demo/echo/chart`.

```sh
ECHO_ROOM_KEY=open-the-room echo serve --game-addr=:7777
```

The server waits for UDP datagrams on `gameAddr`. A datagram that starts with
the room key gets an answer with the greeting. The unit stage renders the chart
with Helm, starts `echo serve` with the environment variables of the rendered
container, and sends a datagram to the port of the rendered container. The stage
also asks `/healthz` and `/readyz` on the port that the chart names. The chart
does not name the command `serve`, so an image of `echo` needs the entry point
`["echo", "serve"]`.

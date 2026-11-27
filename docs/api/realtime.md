# Real-time auction updates

`GET /api/auctions/{id}/ws` upgrades to WebSocket and subscribes to one published English auction. Send a canonical positive decimal auction ID. Guests, buyers and sellers use the same public endpoint. The handler ignores session cookies and relies on the same visibility predicate as the public detail and bid history routes. [Auctions API](auctions.md)

| Upgrade result | Meaning |
| --- | --- |
| `101 Switching Protocols` | The auction is public and persisted as active. Expired auctions awaiting the finalizer are eligible. |
| `403 Forbidden` | The request lacked a single trusted Origin. |
| `404 Not Found` | The ID is invalid or the auction is missing, unpublished, hidden, or terminal. Public terminal results remain available through REST. |
| `503 Service Unavailable` | The hub is at capacity or shutting down. |

After registering the subscription and confirming visibility, the server sends a `subscribed` text frame.

```json
{"type":"subscribed","auction_id":"42"}
```

The `auction.changed` frame signals a committed auction change.

```json
{"type":"auction.changed","auction_id":"42"}
```

Both frames carry only the event type and string auction ID. Clients refresh `GET /api/auctions/{id}` and the displayed page of `GET /api/auctions/{id}/bids` as needed. Invalidation frames can be coalesced, duplicated, delayed or missed, and their ordering does not establish database commit order. Use the bid POST response and its existing idempotent retry to confirm a specific bid. The public subscription has no application-level client messages. Sending one closes the connection, and subscribing to a different ID requires a new connection.

## Server lifecycle

The Go backend uses Coder WebSocket v1.8.15. Gorilla WebSocket also integrates with `net/http` and provides control-frame handlers and connection deadlines. Coder exposes context-bound writes and a ping operation that waits for the matching pong while a reader handles control frames, which fits the endpoint's cancellation and heartbeat model. [Coder release](https://github.com/coder/websocket/releases/tag/v1.8.15) · [Gorilla WebSocket](https://github.com/gorilla/websocket)

The auction service calls the hub after PostgreSQL confirms a newly accepted bid, publication, cancellation or finalization. Rejected bids, commit errors, same-key bid replays and lifecycle no-ops leave the hub alone. The callback marks the room under a mutex and wakes the dispatcher through a bounded channel. The dispatcher leaves the mutex before reading PostgreSQL, checks visibility for the affected rooms in a single query, and offers each visible subscriber one pending invalidation. Repeated changes can share the same pending slot. Each connection writes independently with a five-second deadline.

The hub permits 500 subscriptions per process and 100 per auction, including pending handshakes. Empty rooms are removed. The server runs a 25-second ping interval with a five-second pong timeout. Client applications have no payload to send. The reader has a 1 KiB message limit and rejects application messages. The periodic 25-second visibility sweep disconnects rooms that become hidden even when they receive no changes. A visibility lookup failure suppresses that dispatch. With a confirmed terminal update, existing clients receive an invalidation and the server closes their sockets. If the dispatcher discovers a terminal auction on a sweep without a pending change, it closes the sockets so clients reconcile through REST.

During process shutdown, the server stops admitting requests and subscriptions. The hub cancels and joins its visibility worker, socket handlers and readers. The auth cleanup and finalizer workers are also cancelled and joined.

Ordinary HTTP requests have five seconds to finish gracefully. If graceful shutdown fails, the server force-closes the remaining HTTP connections and cancels their request contexts. After joining the hub and workers, it allows any remaining HTTP handlers up to five seconds to exit. The PostgreSQL pool and local image storage close after their callers have stopped. If a handler stays blocked past the cleanup deadline, the process exits with an error and lets the operating system reclaim those resources.

## Origin and proxy

Set `APP_BASE_URL` to the origin users actually visit, such as `https://auction.example`. This setting also supplies the origin for Mailpit or SMTP verification links. The WebSocket handler requires the browser's original Origin to match this configured origin exactly after normalizing the configuration to browser form. With an unset value, the default development origins are `http://localhost:5173`, `http://127.0.0.1:5173` and `http://[::1]:5173`. A configured value replaces those defaults. HTTP configuration is restricted to loopback.

Vite forwards upgrades through its existing `API_PROXY_TARGET` rule with `ws: true`, preserving the incoming Origin. Compose supplies this target. A standalone Vite server can use `API_PROXY_TARGET=http://localhost:8080 npm run dev` when Go is listening locally. With a different Vite address or port, set the backend's `APP_BASE_URL` to that browser origin.

For HTTPS, use an edge proxy that forwards `/api` routes and WebSocket upgrades and preserves the original Origin. The browser selects `wss://` for HTTPS and `ws://` for HTTP using its current page URL. Set the proxy's upgraded connection idle timeout above the ping interval and pong timeout. The backend bases origin trust on its configured value independently of Host or forwarded headers. The URL carries only the auction ID.

## Browser reconciliation

The auction detail always fetches REST state on entry. It displays **Live updates** only after `subscribed` and immediately fetches again to cover changes between the initial REST read and registration. An invalidation schedules a coalesced refresh. Detail requests run one at a time, and an event arriving during a request can queue a follow-up. The bid count triggers reloading the displayed page of the immutable public bid history. Bid submission and business-rule conflicts retain their immediate REST refresh.

The page polls about every four seconds while disconnected or awaiting acknowledgement and about every 30 seconds while live. Window focus, network restoration and the displayed deadline also trigger reconciliation. The hook keeps reconciling while an expired auction awaits finalization. It retries socket connection with jittered exponential backoff from roughly one second to at most 30 seconds. A terminal detail response or detail `404` stops scheduling and closes the subscription. A bid-history `404` triggers an immediate detail check. Navigation and unmount abort stale REST requests and close their sockets.

## Deployment boundary

A hub serves one Go process. Multiple backend replicas can still transact safely through PostgreSQL. A process only emits invalidations to subscribers attached to that process, so the 30-second REST reconciliation also covers changes committed through another replica. A later shared Pub/Sub transport can carry auction IDs from the same post-commit callback to every replica's hub. Each replica can retain its local visibility check, bounded fanout and client protocol. This feature requires no schema change.

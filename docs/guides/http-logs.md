# HTTP logs and request metrics

Every request that reaches a service through the edge proxy (Caddy) is recorded: method, path,
status, response time, size, client IP, user agent and a request ID. From that, Servera shows
request counts, the 5xx error rate and response-time percentiles per service, the equivalent of
Railway's HTTP logs and HTTP metrics.

## Where to see them

- **Dashboard:** service → Logs → **Requests**: every request that is still kept, the newest last,
  with a search over method, path, status (`404`, `5xx`), domain and address; `-` before a word
  leaves it out. Pressing one shows all of it and what the service wrote meanwhile; its address can be
  shared. The requests and
  response times of all services are on the project's [Health](observability.md).
- **CLI:** `servera logs --http`, with Railway's filters:

  ```bash
  servera logs --http                         # stream requests as they happen
  servera logs --http -n 50                   # the last 50, then exit
  servera logs --http --status 5xx -S 1h      # server errors in the last hour
  servera logs --http --method POST --path /api/orders
  servera logs --http --request-id 6f1c…      # one request
  servera logs --http --json                  # one JSON object per request
  ```

  `--status` accepts `404`, `5xx`, `>=400`, `<500` and `500..599`.
- **MCP:** `get-logs` with `type: "http"` (same filters), `http-requests`, `http-error-rate`,
  `http-response-time`.
- **API:** `GET /api/v1/services/{id}/http-logs?environment=…&status=&method=&path=&requestId=&since=&until=&limit=`
  and `GET /api/v1/services/{id}/http-metrics?environment=…&since=1h&step=1m`.

## Request IDs

The edge gives every request an `X-Request-Id` header (a UUID). The app receives it on the
request, and the client gets it back on the response, so a user's error report or your app's
own log line leads straight to the request: `servera logs --http --request-id <id>`. An
`X-Request-Id` sent by the client is replaced, so IDs are always unique.

## How it works and what is kept

Caddy writes its access log as JSON to a unix socket shared with the server's agent
(`/run/servera-edge/access.sock`); it is not written to the proxy's container log. The agent
attributes each request to a service through the routes it configured and keeps:

| Data | Kept |
|---|---|
| Individual requests | the last 5,000 per service and environment, per server, **in memory** |
| Per-minute counts by status class and a latency histogram | 24 hours, also in `/var/lib/servera/requests.json.gz` |
| How often each page was opened | 24 hours, in memory |

The pages opened most, by path and count, are also saved in the control plane's database for 30 days:
[the first visitor](first-visitor.md) of the next deployment opens them.

The control plane asks every online server and merges the answers, because any server's edge
can serve a domain. Percentiles are estimated from histogram buckets (5, 10, 25, 50, 100, 250, 500 ms,
1, 2.5, 5, 10 s) with linear interpolation, which is precise enough for alerting and trends.

Restarting an agent, as an update of Servera does, clears the individual requests of its server. The
counts go on: they are written every five minutes and when the agent stops. Nothing is archived.
Caddy's `soft_start` keeps the proxy serving if the agent is down; requests during that time are
simply not recorded.

## Privacy

Paths with query strings, client IPs and user agents are personal data in many jurisdictions. They
stay on your servers, in memory, for at most 24 hours (metrics carry no personal data, and a page is
saved without its query or anybody's address, once three different addresses opened it). Caddy
redacts `Cookie` and `Authorization` headers, and Servera records no request headers other than
the user agent.

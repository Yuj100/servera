# Health

**Health** in a project shows how the services of the selected environment do over time: requests,
response time, CPU and memory, a line per service, always live. A chart that nothing was
measured for is left out: without a domain nobody requests anything, so such an environment has CPU
and memory only. The range, 1 hour to 7 days, is for the
whole page and stands in its address, so a link opens on the same one.

- **Point at a chart**, or go through it with ← and →, for every value of that moment, highest
  first. The other charts mark the same moment.
- **The names above the charts** light their lines when pointed at. Press one to see that service
  alone, and others to see them with it.
- **Errors** stand above the charts when the range has any: for each service the requests that
  failed and the last error it wrote. A row leads to those lines in [Logs](logs.md).
- **Activity**, below, is what changed in the environment and who changed it: deployments, and
  changes [deployed together](changes.md#deploy). Press one to open its deployment; where its line
  cannot say all that was changed, it lists the changes first.

A service keeps its colour in every chart, by its place in the project. Beyond the eighth, lines are
grey until their service is chosen.

## Other charts

**Edit** at the end of the page's bar puts other things there, for everyone in the workspace who opens the
environment. **Add** has them all; drag one to where it belongs. The ⋯ of each has **Edit…** (its
name, what it shows and for which services), **Full Width**, **Move Up**, **Move Down** and
**Remove**. Every step is saved as it is made. **Default Charts**, there while editing,
puts the first four back.

| | What it shows | Source |
|---|---|---|
| Requests | requests through the services' domains | edge access logs, 24 hours |
| Response time | the time 95 of 100 requests stayed under | edge access logs, 24 hours |
| Failed requests | the share answered with a server error (5xx) | edge access logs, 24 hours |
| CPU | 100 % is all of one core | samples each minute, 7 days |
| Memory | without the page cache, which the system takes back when it needs it | samples each minute, 7 days |
| Disk | the space used on each volume | measured every 5 minutes, 7 days |
| Data sent, Data received | what a service moved over the network | samples each minute, 7 days |
| Usage | how many services are online, and what they use together | the ones above |
| Logs | the newest lines, all or only errors, or those a [search](logs.md#search) finds | [the log store](logs.md) |
| Latest requests | the newest requests, all or only 2xx, 4xx or 5xx | edge access logs |

What is counted (requests, data sent and received) is counted over each step of its chart, which
says so beside its name: per minute for the last hour, per hour for 7 days.

Requests are counted by the servers' proxies in memory: 24 hours of them, and none from before a
server's agent restarted. A server that cannot be asked is named above the charts, since its
requests are missing from them.

## API

```
GET /api/v1/projects/{id}/observability?environment=&metric=cpu|memory|egress|ingress|disk|requests|errors|latency&since=1h&services=id,id
GET /api/v1/projects/{id}/observability/usage?environment=&since=1h
GET /api/v1/projects/{id}/observability/http-logs?environment=&services=&status=5xx&since=1h&limit=200
GET /api/v1/projects/{id}/activity?environment=&before=
GET /api/v1/projects/{id}/dashboard?environment=
PUT /api/v1/projects/{id}/dashboard?environment=   {"blocks": [...]}
```

A series answer holds the steps' start times and, per service (or volume), one value per step;
`null` means nothing was measured then (the service was not running). Steps are one minute up to
3 hours, 5 minutes up to 12 hours, 15 minutes up to 48 hours, and one hour beyond. CPU is in cores.
`warnings` names the servers that could not be asked.

Activity comes 30 at a time, newest first; `before` is the `at` of the last one. Each is a
`changeSet` or a `deployment` that belongs to none. A dashboard without blocks is one nobody
arranged: Health draws its own charts then.

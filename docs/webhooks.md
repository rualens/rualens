# Webhooks

A webhook channel delivers notifications as signed HTTP `POST` requests with a JSON body. Admins and owners create channels in the organization settings, or with `POST /api/v1/orgs/{orgID}/notification-channels`.

## Payload

```json
{
  "version": 1,
  "id": "5c1d3f0e-8a9b-4f6e-9d2c-1b7a4e3f2c10",
  "type": "test",
  "created_at": "2026-11-12T09:30:00Z",
  "org": { "id": "0b6f2c8e-3d4a-4c1b-9e5f-7a8d2c1b0e9f", "name": "Acme" },
  "data": { "channel": "Ops webhook" }
}
```

| Field | Description |
|---|---|
| `version` | Payload format version. It changes only when the format changes incompatibly; new fields and new event types can be added within a version. |
| `id` | Event id. Retries of the same event carry the same id, so receivers can drop duplicates. |
| `type` | Event type. `data` depends on it. |
| `created_at` | When the event was created (UTC). |
| `org` | Organization the event belongs to. |
| `data` | Event-specific details. |

Event types:

| Type | Sent when | `data` |
|---|---|---|
| `test` | "Send test" is used on the channel | `channel`: channel name |
| `alert.opened` | An alert opens | `alert`, `url` |
| `alert.resolved` | An alert resolves | `alert`, `url` |

For alert events, `url` links to the alerts page of the organization and `alert` has these fields:

| Field | Description |
|---|---|
| `id` | Alert id. An alert opens and resolves once; if the same subject fires again later, a new alert with a new id opens. |
| `type` | Alert type, as listed below. |
| `subject` | What the alert is about within its type, such as a domain id or an IP. |
| `summary` | One-line description. |
| `details` | Type-specific values, listed below. |
| `state` | `open` or `resolved`. |
| `opened_at`, `resolved_at` | When the alert opened and resolved (`null` while open). |

### Alert types

Thresholds are set on the organization's rule for each type (`PATCH /api/v1/orgs/{orgID}/alert-rules/{type}` with `params`).

| Type | Fires when | Subject | Thresholds (default) |
|---|---|---|---|
| `new_failing_sender` | An IP sent mail failing both DKIM and SPF alignment on the last complete UTC day, and sent nothing for the organization in the lookback period before. Mail for a domain the IP is approved for (by provider, IP range or reverse DNS domain) does not count. Resolves once that day leaves the window. | IP | `min_messages` (10), `lookback_days` (30) |
| `pass_rate_drop` | A domain's DMARC pass rate on the last complete UTC day is lower than its rate over the 7 days before by at least `drop_points`, and both periods have at least `min_messages`. With less volume, as while the day's reports are still arriving, an open alert stays open unchanged. | Domain id | `drop_points` (10), `min_messages` (100) |
| `missing_reports` | The latest aggregate report of a domain covers a period that ended more than `days` ago. Domains that never received a report are ignored. Resolves when a newer report arrives. | Domain id | `days` (3) |
| `source_failure` | An enabled report source's last fetch failed and it has not fetched successfully for `hours` (counted from its creation if it never did). Resolves after the next successful fetch. | Source id | `hours` (24) |
| `dns_change` | A periodic check (every `RUALENS_DNS_CHECK_INTERVAL`, 6 hours by default) finds that a tracked DNS record of a domain (DMARC, SPF and the records of later checks) changed, was published or was removed. Lookup errors such as timeouts are not changes. The alert resolves `hours` after the change, or when the record changes again, which opens a new alert. | `<domain id>:<record type>:<change id>` | `hours` (24) |
| `tls_failures` | At least `failure_percent` of the TLS sessions to a domain's MX hosts failed on the last complete UTC day, according to SMTP TLS reports (RFC 8460), with at least `min_sessions` sessions reported. With less volume, an open alert stays open unchanged. | Domain id | `failure_percent` (5), `min_sessions` (10) |
| `rollout_ready` | A domain meets the criteria for the next step of its DMARC policy rollout (`none`, `quarantine` at `pct` 25, 50 and 100, `reject`): at least 14 days at the current step, approved senders passing for at least 98% of their mail over the last 30 days, and failures of unapproved senders that look legitimate under 1% of the mail. Resolves when the next step is published. | `<domain id>:<next step>` | none |

`details` by type:

- `new_failing_sender`: `ip`, `day`, `messages` (failing messages that day, for domains the IP is not approved for), `domains`, and `ptr`, `asn`, `as_org`, `country` when known. `dkim` and `spf` list the results receivers reported for those messages, each with `domain`, `result`, `aligned` (the domain matches the From domain under the policy's alignment mode, whatever the result) and `messages`; alerts raised before RuaLens recorded them lack both fields.
- `dns_change`: `domain_id`, `domain`, `record_type` (e.g. `dmarc` or `spf`), `name` (only for records with several names per domain, such as DKIM selectors), `previous` and `current` (lists of records, empty when none is published), `changed_at`.
- `rollout_ready`: `domain_id`, `domain`, `step` (index of the current step), `next` (`policy` and `pct`), `record` (the DMARC record to publish: `type`, `name`, `value`).
- `tls_failures`: `domain_id`, `domain`, `day`, `sessions`, `failed`, `failure_rate` (percent), `results` (failed sessions by `result_type`, such as `certificate-expired` or `starttls-not-supported`, largest first; `unspecified` counts failures reported without details).
- `missing_reports`: `domain_id`, `domain`, `last_report_end` (end of the period covered by the latest report).
- `source_failure`: `source_id`, `name`, `kind`, `last_error`, `last_run_at`, `last_success_at` (`null` if it never succeeded).
- `pass_rate_drop`: `domain_id`, `domain`, `day`, `messages`, `pass_rate`, `baseline_messages`, `baseline_rate` (rates in percent, the baseline weighted by volume).

## Headers

| Header | Value |
|---|---|
| `Content-Type` | `application/json` |
| `User-Agent` | `RuaLens/<version>` |
| `X-RuaLens-Event` | Event type, same as `type` in the body |
| `X-RuaLens-Timestamp` | Unix time (seconds) when the request was signed |
| `X-RuaLens-Signature` | `sha256=` followed by the hex HMAC-SHA256 of `<timestamp>.<body>`, keyed with the channel signing secret |

## Verifying the signature

1. Read the raw request body, before any JSON parsing.
2. Compute HMAC-SHA256 over the timestamp header, a `.` and the body, using the signing secret as the key.
3. Compare `sha256=<hex digest>` with `X-RuaLens-Signature` in constant time.
4. Reject requests whose timestamp is more than a few minutes away from the current time, to prevent replays.

Python:

```python
import hashlib, hmac, time

def verify(secret: str, timestamp: str, body: bytes, signature: str, tolerance: int = 300) -> bool:
    if abs(time.time() - int(timestamp)) > tolerance:
        return False
    mac = hmac.new(secret.encode(), timestamp.encode() + b"." + body, hashlib.sha256)
    return hmac.compare_digest("sha256=" + mac.hexdigest(), signature)
```

Node.js:

```js
import { createHmac, timingSafeEqual } from 'node:crypto'

function verify(secret, timestamp, body, signature, tolerance = 300) {
  if (Math.abs(Date.now() / 1000 - Number(timestamp)) > tolerance) return false
  const expected = 'sha256=' + createHmac('sha256', secret).update(`${timestamp}.`).update(body).digest('hex')
  return expected.length === signature.length && timingSafeEqual(Buffer.from(expected), Buffer.from(signature))
}
```

## Signing secret

When a webhook channel is created without a secret, RuaLens generates a random one and returns it once, in the `signing_secret` field of the response. It cannot be read again: to replace it, update the channel with `{"rotate_secret": true}`, which returns the new secret once, or with `{"secret": {"signing_secret": "..."}}` to set your own (16 to 256 characters).

## Delivery and retries

- A delivery succeeds when the receiver replies with a `2xx` status within 15 seconds. Respond quickly and process the event asynchronously if needed.
- Redirects are not followed: a `3xx` reply counts as a failure.
- Network errors, timeouts, `408`, `425`, `429` and `5xx` replies are retried up to 8 times, with exponential backoff starting at 30 seconds and capped at one hour (about 2 hours in total).
- Other `4xx` replies are not retried, since they point to a configuration problem such as a wrong URL or secret.
- The outcome of the last attempt is shown on the channel (`last_delivery_at`, `last_delivery_status`, `last_delivery_error`). Test notifications are sent immediately, are not retried and do not change it.

## Private addresses

By default RuaLens refuses to deliver to private, loopback, link-local and other non-public addresses, so that webhooks cannot be used to reach internal services. The check runs on the address the host name resolves to, when the connection is made, which also covers names that change resolution after the channel is saved. Proxy settings from the environment are ignored for the same reason.

To deliver to a receiver on your own network, set `RUALENS_WEBHOOK_ALLOW_PRIVATE=true` (see [deployment.md](deployment.md)).

# Provider catalog

`catalog.json` lists the services that send mail on behalf of domains. RuaLens uses it to name the senders in reports, to tell legitimate senders from spoofing, and to suggest DNS fixes. Each entry has:

| Field | Required | Meaning |
|---|---|---|
| `key` | yes | Stable identifier, lowercase with dashes (e.g. `amazon-ses`). Organizations approve senders by key, so never rename one. |
| `name` | yes | Name shown in the UI. |
| `website` | yes | The provider's home page. |
| `forwards` | no | `true` for mailbox providers and gateways, which also relay mail they received (forwarding rules, mailing lists). |
| `ptr` | no | Reverse DNS domains of the provider's outbound servers. A server matches when its reverse DNS name is the domain or a subdomain of it. |
| `asn` | no | Autonomous systems used **only** by the provider's mail servers. Leave out networks shared with other customers, such as cloud hosting (AWS, Azure), or every server hosted there would match. |
| `dkim` | no | Domains the provider signs with (`d=`) when the customer has not set up DKIM for their own domain. |
| `spf_include` | no | The `include:` customers add to their SPF record. |
| `dkim_guide` | no | Link to the provider's instructions for setting up DKIM. |

Reverse DNS takes precedence over the ASN when matching. Only add values you can confirm from the provider's documentation or from real reports; a wrong match is worse than none.

After a change, run `go test ./internal/providers`. Stored matches are refreshed when the worker starts with a new catalog.

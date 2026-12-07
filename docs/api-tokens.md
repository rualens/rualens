# API tokens

An API token lets a script or another tool call the RuaLens API of one organization without an interactive sign-in, for example to export data on a schedule.

## Creating a token

Admins and owners create tokens in the organization settings, or with `POST /api/v1/orgs/{orgID}/api-tokens` while signed in:

```json
{ "name": "Nightly export", "role": "viewer", "expires_at": "2027-06-30T00:00:00Z" }
```

- `role` is `viewer` (read only) or `admin` (can also change domains, sources, channels, alert rules and approved senders, and upload reports).
- `expires_at` is optional; a token without it is valid until revoked.

The response contains the token in `token`, for example `rl_mfrggzdfmztwq_9tY…`. It is shown only once: RuaLens stores only its SHA-256 hash. `GET /api-tokens` lists the tokens with their prefix, creator, expiry and last use, and `DELETE /api-tokens/{tokenID}` revokes one.

## Using a token

Send the token as a bearer token:

```sh
curl -H "Authorization: Bearer $RUALENS_TOKEN" \
  "https://dmarc.example.com/api/v1/orgs/$ORG_ID/reports?format=csv&from=2026-11-01&to=2026-11-30" \
  -o records.csv
```

List and statistics endpoints share the same filters: `from` and `to` (`YYYY-MM-DD`, inclusive, 30 days up to today by default) and `domain_id`, which can repeat or list several IDs separated by commas (`domain_id=ID1,ID2`); without it every domain is included.

A token:

- reaches only the organization it was created in; other organizations answer 404;
- acts with its own role, whoever created it;
- cannot use the endpoints that manage people, tokens or the organization itself: `/me`, creating organizations, changing or deleting the organization, members, invitations, group mappings, API tokens, settings changes and the OAuth connection of mailboxes. They answer 403 with the code `token_forbidden`.

Requests with an unknown, revoked or expired token answer 401.

## API reference

Every instance serves the OpenAPI 3.1 description of its API at `/api/v1/openapi.yaml`, without authentication. It lists each operation with its parameters, bodies and responses, the minimum role it needs (`x-rualens-min-role`), and whether API tokens may call it: operations reserved to signed-in users list only the `oidc` security scheme.

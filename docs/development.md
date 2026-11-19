# Development

Use Go 1.24 or newer and Node 24 LTS. See the [local setup](../README.md#run-the-backend-locally)
for starting the backend and frontend.

## Checks

```sh
go test ./...
go vet ./...
(cd web && npm ci && npm run api:types && npm test && npm run build)
```

When changing HTTP shapes, update [OpenAPI](openapi.yaml) and regenerate the
TypeScript declarations with `npm run api:types`. Use synthetic accounts,
tracks, and playback history for tests.

To exercise the integration manually, sign into a test Viewer account, generate
an API key in Preferences, and link it in a local Navidrome user's settings.
Play a synthetic track through Navidrome. Confirm that playing now leaves
history unchanged and a completed scrobble appears in Recent listens. Rotate the
key, verify that the old key fails validation, then revoke the new key and
check that its subsequent submissions fail. The existing history stays visible
after revocation.

The [receiver contract](listenbrainz.md) describes request bodies, timestamp
and duration handling, and retry behavior. See [statistics](statistics.md)
for the shared synthetic dataset and expected aggregates.

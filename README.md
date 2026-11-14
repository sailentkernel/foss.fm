# Maloja Viewer

A planned self-hosted dashboard for exploring Maloja listening history. The
planned stack is Go, SQLite, React, TypeScript, and Docker.

This repository currently contains a scaffold. The app is not runnable yet.

See [CONTRIBUTING.md](CONTRIBUTING.md) for the team Git workflow. The variables
in [.env.example](.env.example) describe planned configuration.

Start with the [architecture](docs/architecture.md) and the
[four-person implementation plan](docs/development.md). The
[dashboard API contract](docs/openapi.yaml) defines the wire format for Go and
TypeScript. The [Maloja API notes](docs/maloja-api.md), [sync plan](docs/sync.md),
and [statistics rules](docs/statistics.md) define how data reaches that API.

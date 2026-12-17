# Allmend

The family workbench: start page with links to the home network's services,
plus modules for cycling (Velo), finances, commutes, places, shared expenses,
shared pages and a game of battleships. Self-hosted, one small container, SQLite.

[Demo](https://tiliavir.github.io/allmend/) with made-up data.

## Run

```sh
docker run -d -p 8080:8080 -v allmend:/app/data \
  -e ALLMEND_ADMIN_EMAIL=you@example.org \
  -e ALLMEND_BASE_URL=https://allmend.example.org \
  -e ALLMEND_GOOGLE_CLIENT_ID=… -e ALLMEND_GOOGLE_CLIENT_SECRET=… \
  ghcr.io/tiliavir/allmend
```

Configuration, Google login setup and upgrades: [deployment](docs/arc42/07-deployment.md).

## Develop

Go 1.26 and Node 24 (front-end libraries are built by `make vendor`, not
checked in), `make check` (lint, tests, W3C validation and html-validate; needs Java for the
validator). Architecture and decisions: [docs/arc42](docs/arc42/).
Releasing: [CONTRIBUTING.md](CONTRIBUTING.md#releasing).

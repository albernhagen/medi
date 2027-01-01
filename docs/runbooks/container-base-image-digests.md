# Update the container base image digests

The Dockerfiles pin each base image by tag and digest (`image:tag@sha256:...`), so a rebuild uses the exact image that was reviewed. Docker uses the digest and ignores the tag; the tag is there for people.

| Dockerfile            | Image                                       | Stages         |
| --------------------- | ------------------------------------------- | -------------- |
| `apps/api/Dockerfile` | `golang:1.26-alpine`                        | build          |
| `apps/api/Dockerfile` | `gcr.io/distroless/static-debian12:nonroot` | runtime        |
| `apps/web/Dockerfile` | `node:24-alpine`                            | build, runtime |

`apps/api/cmd/mockproviders/Dockerfile`, the test tools' image ([mock-data.md](../features/mock-data.md)), has the same two images as `apps/api/Dockerfile`. Change both files together.

`compose.yaml` pins two third-party images the same way, in its `image:` lines:

| Service              | Image                                            |
| -------------------- | ------------------------------------------------ |
| `firebase-emulators` | `andreysenov/firebase-tools:16.0.1-node-24-slim` |
| `mailpit`            | `axllent/mailpit:v1.35.1`                        |

The emulator image comes from one community maintainer (R-MEDI-19 in `docs/security/local-emulators.md`). Before moving it to a new tag, read what changed in its source repository since the pinned one.

## What Dependabot updates

Dependabot (`.github/dependabot.yml`) checks the three Dockerfiles weekly and opens one grouped PR, so the two Go Dockerfiles get the same images. It waits 7 days after a release.

| Update                                                                     | Who                                      |
| -------------------------------------------------------------------------- | ---------------------------------------- |
| New digests for `golang`, `distroless` and `node` in the three Dockerfiles | Dependabot                               |
| A new Go minor or major version (such as `golang:1.26` to `1.27`)          | By hand, together with `apps/api/go.mod` |
| A new Node major version (such as `node:24` to `26`)                       | By hand, together with `.nvmrc`          |
| `andreysenov/firebase-tools` and `axllent/mailpit` in `compose.yaml`       | By hand                                  |

Review a Dependabot PR with a new `golang` digest as a trust change before it merges: it changes which certificate authorities production trusts. After the deploy, look for `x509:` errors (next section). Nothing enforces this review (`docs/security/risks/R-MEDI-471.md`).

## Trusted certificate authorities

The API image and the test tools' image take `/etc/ssl/certs/ca-certificates.crt`, the list of certificate authorities Go trusts, from their build stage (`golang:1.26-alpine`), not from distroless ([ADR-0366](../architecture/adr/0366-api-trusts-the-build-images-certificate-list.md)).

Why: distroless carries Debian's list, which can be months behind. The newest `static-debian12` and `static-debian13` images lacked the root "SwissSign RSA TLS Root CA 2022 - 1" (MEDI-917). The certificate of `www.env.gov.bc.ca`, British Columbia's snow readings, leads to that root, so every reading failed in production. Tests and laptops use their own, newer list and don't show this.

- A new `golang` digest is how the list gets newer. A new distroless digest doesn't change it.
- A newer list can also drop roots. After deploying a new `golang` digest, look in the API's and jobs' logs for `x509:` errors.
- `apps/api/cmd/rootcheck` runs in the build stage and stops the image build when the list lacks that root (SHA-256 fingerprint `193144F431E0FDDB740717D4DE926A571133884B4360D30E272913CBE660CE41`). If it fails, pick a `golang` digest whose list has the root. If the province has moved to another root, change the name and fingerprint in `apps/api/cmd/rootcheck/main.go`.
- A source that fails with `x509: certificate signed by unknown authority` may need a newer `golang` digest. Never turn certificate checks off or add an exception for one host.

## When

- The Go or Node version moves (`apps/api/go.mod`, `.nvmrc`).
- A `compose.yaml` image needs an update.
- A base image has a security fix, or the API needs a newer list of certificate authorities (above), and you can't wait for Dependabot's weekly PR.

## Steps

1. Look up each multi-platform index digest:

   ```sh
   docker buildx imagetools inspect golang:1.26-alpine --format '{{json .Manifest.Digest}}'
   docker buildx imagetools inspect gcr.io/distroless/static-debian12:nonroot --format '{{json .Manifest.Digest}}'
   docker buildx imagetools inspect node:24-alpine --format '{{json .Manifest.Digest}}'
   docker buildx imagetools inspect andreysenov/firebase-tools:16.0.1-node-24-slim --format '{{json .Manifest.Digest}}'
   docker buildx imagetools inspect axllent/mailpit:v1.35.1 --format '{{json .Manifest.Digest}}'
   ```

2. Replace the `sha256:...` part of each matching `FROM` line (or `image:` line in `compose.yaml`) with the digest. The web Dockerfile uses `node:24-alpine` twice; both lines get the same digest.
3. Check: `docker compose up --build`, then `docker compose ps` shows every service as `healthy`, http://localhost:4000 shows the emulator UI, http://localhost:8025 shows Mailpit, `curl -i http://localhost:8080/health` returns 200 and http://localhost:3000 serves the page.
4. Open a PR with the changes. The `compose-smoke` CI job builds the images and runs the stack again, then the one with made-up data.

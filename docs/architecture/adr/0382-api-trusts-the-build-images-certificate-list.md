---
title: The API images trust the build image's list of certificate authorities
status: proposed
date: 2027-01-01
---

# ADR-0382: The API images trust the build image's list of certificate authorities

## Context

Every TLS call from the API and its jobs is checked against `/etc/ssl/certs/ca-certificates.crt` in the runtime image. That file came with distroless ([ADR-0018](0018-container-images.md)) and is Debian's list. The pinned image's list (ca-certificates `20250419~deb12u1`) and those of the newest `static-debian12` and `static-debian13` images lack the root "SwissSign RSA TLS Root CA 2022 - 1". The certificate of `www.env.gov.bc.ca` leads to it, so every British Columbia snow reading failed in production (MEDI-917). The build image, `golang:1.26-alpine`, has ca-certificates `20261020`, which holds that root.

## Decision

- `apps/api/Dockerfile` and `apps/api/cmd/mockproviders/Dockerfile` copy the build stage's list over distroless's, at the same path.
- The build stage runs `apps/api/cmd/rootcheck`, which fails the image build when the list lacks that root.
- Certificate checks stay on, with no exception for any host.

## Consequences

- The `golang` digest now decides which authorities production trusts. A new distroless digest no longer changes that. Review a `golang` bump as a trust change too ([runbook](../../runbooks/container-base-image-digests.md)).
- The list is replaced, not added to, so roots that only Debian's list had are no longer trusted. The two images' lists were not compared: the build could not download them. As a stand-in, Mozilla's list from May 2025 has 42 roots that its December 2026 list lacks, among them DigiCert Global Root CA, DigiCert Assured ID Root CA, DigiCert High Assurance EV Root CA and GTS Root R2. Which root each outside host leads to was not checked either. A host that leads only to a dropped root fails with `x509: certificate signed by unknown authority`.
- `rootcheck` looks for one root only.

## Options not taken

- **A newer distroless digest.** The newest ones lack the root too.
- **Add only the SwissSign root to Debian's list.** The repo would hold a certificate that someone has to keep up by hand, and the next missing root would need the same work.
- **Trust both lists.** Production would keep trusting roots that Mozilla has removed.
- **Skip the check, or make an exception for the host.** Anyone between the API and the province could then send false readings.

# syntax=docker/dockerfile:1
# Next.js web portal image. Build context: the repo root, because the pnpm workspace (lockfile,
# root package.json) lives there (see compose.yaml).
# Base images are pinned by digest; docs/runbooks/container-base-image-digests.md shows how to
# fill in and update the digests.

FROM node:24-alpine@sha256:REPLACE_WITH_DIGEST AS build
ENV NEXT_TELEMETRY_DISABLED=1 \
    COREPACK_ENABLE_DOWNLOAD_PROMPT=0
# Corepack runs the pnpm version pinned in the root package.json (packageManager).
RUN corepack enable
WORKDIR /repo
# Install from the lockfile in its own layer so source changes don't reinstall.
# --ignore-scripts: the root `prepare` script installs git hooks, which an image doesn't need.
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY apps/web/package.json apps/web/
RUN pnpm install --frozen-lockfile --ignore-scripts
COPY tsconfig.json tsconfig.strict.json ./
COPY apps/web apps/web
RUN pnpm --filter web build

FROM node:24-alpine@sha256:REPLACE_WITH_DIGEST AS runtime
ENV NODE_ENV=production \
    NEXT_TELEMETRY_DISABLED=1 \
    PORT=3000 \
    HOSTNAME=0.0.0.0
WORKDIR /app
# output: "standalone" (next.config.ts) holds the server and only the packages it uses.
# Files stay owned by root, so the app user can read but not change them.
COPY --from=build /repo/apps/web/.next/standalone ./
COPY --from=build /repo/apps/web/.next/static ./apps/web/.next/static
# The node image's built-in unprivileged user (uid 1000).
USER node
EXPOSE 3000
CMD ["node", "apps/web/server.js"]

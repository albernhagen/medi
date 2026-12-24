# Next.js web portal image. Build context: the repo root, because the pnpm workspace (lockfile,
# root package.json) lives there (see compose.yaml).
# Base images are pinned by digest; docs/runbooks/container-base-image-digests.md shows how to update
# them.

FROM node:24-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS build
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
# mkdir: the app has no public/ yet, and the runtime stage's COPY fails on a missing directory.
RUN mkdir -p apps/web/public && pnpm --filter web build

FROM node:24-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS runtime
ENV NODE_ENV=production \
    NEXT_TELEMETRY_DISABLED=1 \
    PORT=3000 \
    HOSTNAME=0.0.0.0
WORKDIR /app
# output: "standalone" (next.config.ts) holds the server and only the packages it uses.
# Files stay owned by root, so the app user can read but not change them.
COPY --from=build /repo/apps/web/.next/standalone ./
COPY --from=build /repo/apps/web/.next/static ./apps/web/.next/static
# Standalone output leaves public/ out, so copy it as well.
COPY --from=build /repo/apps/web/public ./apps/web/public
# The node image's built-in unprivileged user (uid 1000).
USER node
EXPOSE 3000
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=5 \
  CMD ["node", "-e", "fetch('http://127.0.0.1:3000/').then((r) => process.exit(r.ok ? 0 : 1), () => process.exit(1))"]
CMD ["node", "apps/web/server.js"]

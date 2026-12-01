FROM public.ecr.aws/docker/library/node:24.23.0-bookworm-slim@sha256:f3690d9da7fcdea20facb2f14f08cbd0f6e442164d8b4bae44f11e850597b48f AS build
WORKDIR /workspace
ENV NEXT_TELEMETRY_DISABLED=1
COPY package.json package-lock.json tsconfig.base.json ./
COPY apps/site/package.json apps/site/package.json
COPY apps/staff/package.json apps/staff/package.json
COPY packages/ui/package.json packages/ui/package.json
RUN --mount=type=cache,target=/root/.npm npm ci --no-audit --no-fund
COPY packages/ui packages/ui
COPY apps/staff apps/staff
RUN npm run build --workspace @bita/staff

FROM public.ecr.aws/docker/library/node:24.23.0-bookworm-slim@sha256:f3690d9da7fcdea20facb2f14f08cbd0f6e442164d8b4bae44f11e850597b48f
WORKDIR /app
ENV NODE_ENV=production HOSTNAME=0.0.0.0 PORT=3000 NEXT_TELEMETRY_DISABLED=1
COPY --from=build --chown=node:node /workspace/apps/staff/.next/standalone ./
COPY --from=build --chown=node:node /workspace/apps/staff/.next/static ./apps/staff/.next/static
USER node
CMD ["node", "apps/staff/server.js"]

# syntax=docker/dockerfile:1

FROM node:22-alpine AS build

WORKDIR /app

# Manifests first, so the dependency layer stays cached across source edits.
COPY package.json package-lock.json* ./
# `npm ci` when there is a lockfile, `npm install` when there is not — the image
# should build from a fresh checkout either way.
RUN if [ -f package-lock.json ]; then npm ci; else npm install; fi

COPY . .

# `npm run build` runs tsc --noEmit first, so a type error fails the image build
# rather than shipping broken JavaScript.
RUN npm run build

FROM nginxinc/nginx-unprivileged:1.27-alpine

# The unprivileged image already runs as uid 101 and listens above 1024, so no
# root is involved at any point.
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY proxy-headers.inc /etc/nginx/conf.d/proxy-headers.inc
COPY --from=build /app/dist /usr/share/nginx/html

EXPOSE 8080

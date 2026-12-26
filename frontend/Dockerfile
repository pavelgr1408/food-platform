# web-app / web-app-staff: сборка Vite → nginx (unprivileged). Контекст — корень репозитория:
#   docker build -f frontend/Dockerfile -t food/web-app:dev .
#   docker build -f frontend/Dockerfile --build-arg APP=web-app-staff -t food/web-app-staff:dev .
# NGINX периметра направляет /api и запросы к SPA на разные upstream.
FROM node:22-alpine AS build
ARG APP=web-app
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
COPY frontend/packages/api/package.json packages/api/package.json
COPY frontend/packages/shared/package.json packages/shared/package.json
COPY frontend/packages/design-tokens/package.json packages/design-tokens/package.json
COPY frontend/packages/ui/package.json packages/ui/package.json
COPY frontend/packages/mocks/package.json packages/mocks/package.json
COPY frontend/apps/web-app/package.json apps/web-app/package.json
COPY frontend/apps/web-app-staff/package.json apps/web-app-staff/package.json
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
ARG VITE_BRAND_NAME
ARG VITE_API_MODE=real
ARG VITE_PAYMENT_MODE=redirect
ARG VITE_YANDEX_TILES_API_KEY
ARG VITE_YANDEX_GEOCODER_API_KEY
ENV VITE_BRAND_NAME=$VITE_BRAND_NAME VITE_API_MODE=$VITE_API_MODE VITE_PAYMENT_MODE=$VITE_PAYMENT_MODE VITE_API_BASE_URL=/api \
    VITE_YANDEX_TILES_API_KEY=$VITE_YANDEX_TILES_API_KEY \
    VITE_YANDEX_GEOCODER_API_KEY=$VITE_YANDEX_GEOCODER_API_KEY
RUN npm run build --workspace ${APP}

FROM nginxinc/nginx-unprivileged:1.27-alpine
# Хосты фото каталога для CSP img-src (dev/demo seed — picsum.photos; в облаке заменить на хост CDN)
ENV IMG_SRC_HOSTS="https://picsum.photos https://fastly.picsum.photos"
COPY frontend/nginx.conf.template /etc/nginx/templates/default.conf.template
ARG APP=web-app
COPY --from=build /src/frontend/apps/${APP}/dist /usr/share/nginx/html
EXPOSE 3000

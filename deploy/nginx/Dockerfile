FROM nginx:1.30-alpine

COPY deploy/nginx/nginx.conf /etc/nginx/nginx.conf
COPY deploy/nginx/default.conf.template /etc/nginx/templates/default.conf.template
COPY deploy/nginx/proxy.conf deploy/nginx/perimeter.js deploy/nginx/resilience.js deploy/nginx/routes.json /etc/nginx/
RUN rm /etc/nginx/conf.d/default.conf && chown nginx:nginx /etc/nginx/conf.d
ENV NGINX_ENVSUBST_FILTER="^EDGE_" \
    EDGE_MAX_UPSTREAM_CONNS=48 EDGE_BREAKER_FAILURES=5 EDGE_BREAKER_WINDOW_MS=10000 EDGE_BREAKER_OPEN_MS=10000 \
    EDGE_RESOLVER=127.0.0.11 \
    EDGE_AUTH_ADDR=auth:8081 EDGE_RESTAURANT_ADDR=restaurant:8082 EDGE_MENU_ADDR=menu:8083 \
    EDGE_ORDERS_ADDR=orders:8084 EDGE_PAYMENT_ADDR=payment:8085 EDGE_LOYALTY_ADDR=loyalty:8086 \
    EDGE_DELIVERY_ADDR=delivery:8087 EDGE_NOTIFICATION_ADDR=notification:8088 \
    EDGE_BUYER_ADDR=web-app:3000 EDGE_STAFF_ADDR=web-app-staff:3000 \
    EDGE_API_HOST=localhost EDGE_BUYER_HOST=food.localhost EDGE_STAFF_HOST=staff.food.localhost
USER nginx
EXPOSE 8080 3080 3081 9113

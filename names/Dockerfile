# servera.run's page: what the names are, their terms, and where to report abuse (ADR 0094).
FROM nginx:1.27-alpine
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY site/ /usr/share/nginx/html/
EXPOSE 8080

FROM busybox:1.37
WORKDIR /www
COPY index.html .
EXPOSE 80
CMD ["httpd", "-f", "-p", "80"]

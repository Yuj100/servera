FROM busybox:1.37
WORKDIR /www
RUN echo "Hello from the API" > index.html
EXPOSE 8000
CMD ["httpd", "-f", "-p", "8000"]

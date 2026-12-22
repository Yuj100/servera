FROM docker.io/library/ruby:3.4-slim
WORKDIR /rails
COPY . .
ENTRYPOINT ["/rails/bin/docker-entrypoint"]
EXPOSE 80
CMD ["./bin/thrust", "./bin/rails", "server"]

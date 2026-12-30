# What this stage makes stays in the build cache, which Images shows.
FROM alpine:3.20 AS build
WORKDIR /src
COPY serve.sh .
RUN head -c 48000000 /dev/urandom > dependencies

FROM alpine:3.20
WORKDIR /app
COPY --from=build /src/serve.sh .
EXPOSE 3000
CMD ["sh", "serve.sh"]

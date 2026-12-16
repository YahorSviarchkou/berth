# Test Dockerfile app for Berth: built and run as the compose project
# berth-dev-app-* by the integration tests and manual checks, never under
# another name (see .claude/rules/tests.md).
ARG ALPINE=3.20

FROM alpine:${ALPINE} AS base
ARG GREETING=hello
ENV GREETING=${GREETING}
EXPOSE 8080

FROM base AS final
EXPOSE 9000/udp
# A shell loop that exits on SIGTERM, so stop does not wait 10 s.
CMD ["sh", "-c", "trap 'exit 0' TERM; echo \"$GREETING from berth-dev\"; while true; do sleep 1; done"]

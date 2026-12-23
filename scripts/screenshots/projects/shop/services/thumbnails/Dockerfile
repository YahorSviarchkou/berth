# Runs as a Dockerfile app and uses all the CPU it gets.
FROM alpine:3.20
WORKDIR /images
EXPOSE 8080
CMD ["sh", "-c", "trap 'exit 0' TERM; echo resizing images; while true; do :; done"]

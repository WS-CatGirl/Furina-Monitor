FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata
ENV TZ=Asia/Shanghai

WORKDIR /app
COPY monitor /app/monitor
COPY web /app/web

EXPOSE 9000
ENTRYPOINT ["/app/monitor"]

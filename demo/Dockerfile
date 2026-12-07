# Image dùng cho demo nhiều relay: chứa croc (bản multi-relay), slowproxy
# (giả lập một đường mạng có giới hạn băng thông) và relaybench (tự đo).
FROM golang:1.25-alpine AS build
WORKDIR /out
WORKDIR /src
COPY . .
ENV CGO_ENABLED=0
RUN go build -o /out/croc . && \
    go build -o /out/slowproxy ./tools/slowproxy && \
    go build -o /out/relaybench ./tools/relaybench

FROM alpine:3.22
COPY --from=build /out/ /usr/local/bin/
ENTRYPOINT ["croc"]
CMD ["relay"]

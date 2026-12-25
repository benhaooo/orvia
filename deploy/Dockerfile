# 由 `make image` 构建：先编译出内嵌前端的二进制，这里只把它放进镜像。
FROM alpine:3
COPY orvia-linux-amd64 /usr/local/bin/orvia
ENV APP_ENV=production
USER nobody
EXPOSE 8790
ENTRYPOINT ["orvia"]

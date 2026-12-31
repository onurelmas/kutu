FROM docker.io/library/debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends python3 python3-libtorrent ca-certificates && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY app.py index.html ./
CMD ["python3", "-u", "app.py"]

FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
    kitty xvfb ffmpeg libgl1-mesa-dri fonts-jetbrains-mono fonts-noto-color-emoji fonts-dejavu-core ca-certificates dbus-x11 \
    && rm -rf /var/lib/apt/lists/*

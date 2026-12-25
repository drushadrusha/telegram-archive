#!/bin/bash

docker build --platform linux/amd64 -t ghcr.io/drushadrusha/telegram-archive:latest .
docker push ghcr.io/drushadrusha/telegram-archive:latest

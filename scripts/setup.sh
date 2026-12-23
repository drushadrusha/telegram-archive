#!/bin/sh
set -eu
umask 077
mkdir -p secrets data media
echo 'Run docker compose up -d --build and complete setup in the browser.'

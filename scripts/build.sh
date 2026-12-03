#!/bin/bash
set -euo pipefail

export CGO_ENABLED="${CGO_ENABLED:-1}"
export GOOS="${GOOS:-linux}"
export GOARCH="${GOARCH:-amd64}"

if [ "${CGO_ENABLED}" != "1" ]; then
    echo "Ошибка: проект использует github.com/mattn/go-sqlite3, ему нужен CGO_ENABLED=1" >&2
    exit 1
fi

ldflags="-s -w"
if [ -n "${RELEASE_TAG:-}" ]; then
    if ! [[ "$RELEASE_TAG" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
        echo "Ошибка: RELEASE_TAG должен быть в формате vX.Y.Z" >&2
        exit 1
    fi
    ldflags+=" -X main.releaseTag=$RELEASE_TAG"
fi

rm -f bot

go build -ldflags="$ldflags" -o bot .
echo "Скомпилировано успешно (CGO_ENABLED=${CGO_ENABLED})"

if command -v upx >/dev/null; then
    upx --best bot
    echo "Бинарный файл успешно сжат"
else
    echo "upx не найден, пропускаю сжатие"
fi

#!/bin/sh
# A clang that can refuse a Variant and edit the manifest during the link.
set -eu
output=
previous=
for argument do
    case "$argument" in --version | -print-*) exec clang "$@" ;; esac
    [ "$previous" = "-o" ] && output=$argument
    previous=$argument
done
case "$output" in
    */reject/*) exit 1 ;;
esac
if [ -f "$0.edit" ]; then
    printf '\n# external editor\n' >> "$(cat "$0.edit")"
fi
exec clang "$@"

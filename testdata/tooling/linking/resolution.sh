#!/bin/sh
for argument do
    case "$argument" in --version | -print-*) exec clang "$@" ;; esac
done
echo 'undefined native symbol (test linker)' >&2
exit 7

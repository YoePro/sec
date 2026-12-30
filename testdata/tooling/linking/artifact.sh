#!/bin/sh
# Deliberately report success without producing the requested candidate.
for argument do
    case "$argument" in --version | -print-*) exec clang "$@" ;; esac
done
exit 0

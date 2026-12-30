package main

import (
	"sec/internal/project"
)

// cliBuildInvocation is the `sec build` invocation whose resolved build
// number BuildInfo.Current() reflects; nil for `sec check` and other
// analysis-only commands, which use the stored build number.
var cliBuildInvocation *project.BuildInvocation

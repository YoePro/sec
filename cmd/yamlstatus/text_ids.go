package main

import (
	"regexp"
	"sec/internal/governance"
)

type textIDOccurrence = governance.TextIDOccurrence

func textIDOccurrences(text string, pattern *regexp.Regexp) []textIDOccurrence {
	return governance.TextIDOccurrences(text, pattern)
}
